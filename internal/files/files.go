// Package files downloads signed Sound result files and uploads local files
// (the continuation .dat) through the Codex backend file flow.
package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
)

const (
	// maxDownloadBytes is a safety ceiling for one signed result file.
	maxDownloadBytes = 256 << 20
	// maxUploadBytes mirrors the Codex upload limit.
	maxUploadBytes = 512 << 20
	// connectorID is the Sound app connector the MCP endpoint routes to.
	connectorID = "connector_openai_audiogen"
	// actionName is the tool action that consumes the uploaded file.
	actionName = "extend_audio"
)

// TokenSource yields the bearer token and account id.
type TokenSource interface {
	Token(ctx context.Context) (accessToken, accountID string, err error)
}

// Request describes one signed-URL download.
type Request struct {
	URL          string
	Dest         string // file path, or a directory when Dest is an existing directory
	Name         string // file name used when Dest is a directory
	ExpectedSize int64
	Force        bool
	Format       string
}

// Result reports what was written.
type Result struct {
	Path        string
	Bytes       int64
	Overwritten bool
	Format      string
}

// Download fetches a signed URL without following redirects, verifies the byte
// size when the service reported one, and writes the file atomically (0600).
func Download(ctx context.Context, req Request) (*Result, error) {
	if req.URL == "" {
		return nil, errs.New(errs.Protocol, "the Sound result has no download URL")
	}
	u, err := url.Parse(req.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errs.New(errs.Protocol, "the Sound result carried an unusable download URL")
	}
	dest, err := resolveDest(req.Dest, req.Name)
	if err != nil {
		return nil, err
	}
	overwritten := false
	if _, statErr := os.Stat(dest); statErr == nil {
		if !req.Force {
			return nil, errs.New(errs.Conflict, fmt.Sprintf("file %s already exists", dest)).
				WithHint("pass --force to overwrite it, or choose another --out path")
		}
		overwritten = true
	}
	client := &http.Client{
		Timeout: 10 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return nil, errs.Wrap(errs.Internal, "cannot build the download request", err)
	}
	httpReq.Header.Set("User-Agent", "codex_cli_rs/0.179.0 (Mac OS 15.6.0; arm64) codex-audio-cli")
	resp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, errs.Wrap(errs.Timeout, "the download did not finish before the timeout", ctx.Err())
		}
		if ctx.Err() != nil {
			return nil, errs.Wrap(errs.Interrupted, "the download was interrupted", ctx.Err())
		}
		return nil, errs.Wrap(errs.Network, "cannot reach the signed download URL", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, errs.New(errs.Protocol, "the signed download URL redirected, which is not expected").
			WithDetails(map[string]any{"http_status": resp.StatusCode})
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return nil, errs.New(errs.NotFound, "the signed download URL has expired or the file is gone").
			WithHint("re-run the command to fetch a fresh result")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errs.New(errs.Protocol, fmt.Sprintf("the signed download URL answered HTTP %d", resp.StatusCode)).
			WithDetails(map[string]any{"http_status": resp.StatusCode})
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return nil, errs.Wrap(errs.Internal, "cannot create the output directory", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".codex-audio-*.part")
	if err != nil {
		return nil, errs.Wrap(errs.Internal, "cannot create the output file", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil && !os.IsPermission(err) {
		cleanup()
		return nil, errs.Wrap(errs.Internal, "cannot set output file permissions", err)
	}
	limit := int64(maxDownloadBytes)
	if req.ExpectedSize > 0 && req.ExpectedSize+1 < limit {
		limit = req.ExpectedSize + 1
	}
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		cleanup()
		if ctx.Err() == context.DeadlineExceeded {
			return nil, errs.Wrap(errs.Timeout, "the download did not finish before the timeout", ctx.Err())
		}
		return nil, errs.Wrap(errs.Network, "the download was interrupted", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return nil, errs.Wrap(errs.Internal, "cannot finish writing the output file", err)
	}
	if n > maxDownloadBytes {
		_ = os.Remove(tmpName)
		return nil, errs.New(errs.Protocol, "the downloaded file exceeds the size limit")
	}
	if req.ExpectedSize > 0 && n != req.ExpectedSize {
		_ = os.Remove(tmpName)
		return nil, errs.New(errs.Protocol, fmt.Sprintf("downloaded %d bytes but the service reported %d", n, req.ExpectedSize)).
			WithDetails(map[string]any{"expected_bytes": req.ExpectedSize, "actual_bytes": n})
	}
	if err := os.Rename(tmpName, dest); err != nil {
		_ = os.Remove(tmpName)
		return nil, errs.Wrap(errs.Internal, "cannot move the downloaded file into place", err)
	}
	return &Result{Path: dest, Bytes: n, Overwritten: overwritten, Format: req.Format}, nil
}

// SaveBytes writes in-memory bytes to dest (file or directory) atomically with
// mode 0600, honouring the force flag.
func SaveBytes(dest, name string, data []byte, force bool) (*Result, error) {
	path, err := resolveDest(dest, name)
	if err != nil {
		return nil, err
	}
	overwritten := false
	if _, statErr := os.Stat(path); statErr == nil {
		if !force {
			return nil, errs.New(errs.Conflict, fmt.Sprintf("file %s already exists", path)).
				WithHint("pass --force to overwrite it, or choose another --out path")
		}
		overwritten = true
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, errs.Wrap(errs.Internal, "cannot create the output directory", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".codex-audio-*.part")
	if err != nil {
		return nil, errs.Wrap(errs.Internal, "cannot create the output file", err)
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil && !os.IsPermission(err) {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return nil, errs.Wrap(errs.Internal, "cannot set output file permissions", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return nil, errs.Wrap(errs.Internal, "cannot write the output file", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return nil, errs.Wrap(errs.Internal, "cannot finish writing the output file", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return nil, errs.Wrap(errs.Internal, "cannot move the output file into place", err)
	}
	return &Result{Path: path, Bytes: int64(len(data)), Overwritten: overwritten, Format: "wav"}, nil
}

func resolveDest(dest, name string) (string, error) {
	if name == "" {
		name = "audio.wav"
	}
	name = filepath.Base(name)
	if dest == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", errs.Wrap(errs.Internal, "cannot determine the working directory", err)
		}
		dest = wd
	}
	abs, err := filepath.Abs(dest)
	if err != nil {
		return "", errs.Wrap(errs.Internal, "cannot resolve the output path", err)
	}
	if info, err := os.Stat(abs); err == nil {
		if info.IsDir() {
			return filepath.Join(abs, name), nil
		}
		return abs, nil
	}
	if strings.HasSuffix(dest, string(os.PathSeparator)) || strings.HasSuffix(dest, "/") {
		return filepath.Join(abs, name), nil
	}
	return abs, nil
}

// UploadedFile is the payload the Sound service accepts as source_state.
type UploadedFile struct {
	FileID      string `json:"file_id"`
	DownloadURL string `json:"download_url"`
	FileName    string `json:"file_name"`
	MimeType    string `json:"mime_type"`
	Size        int64  `json:"-"`
}

// Uploader uploads local files through the Codex backend file flow.
type Uploader struct {
	BaseURL string
	Tokens  TokenSource
	HTTP    *http.Client
}

// NewUploader builds an uploader for the given backend base URL.
func NewUploader(baseURL string, tokens TokenSource, httpClient *http.Client) *Uploader {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Minute}
	}
	return &Uploader{BaseURL: strings.TrimRight(baseURL, "/"), Tokens: tokens, HTTP: httpClient}
}

type createResponse struct {
	FileID        string            `json:"file_id"`
	UploadURL     string            `json:"upload_url"`
	UploadHeaders map[string]string `json:"upload_headers"`
}

type finalizeResponse struct {
	Status        string `json:"status"`
	DownloadURL   string `json:"download_url"`
	FileName      string `json:"file_name"`
	MimeType      string `json:"mime_type"`
	FileSizeBytes int64  `json:"file_size_bytes"`
	ErrorMessage  string `json:"error_message"`
}

// Upload reads the file at path and publishes it to the backend, returning the
// payload used as extend_audio source_state.
func (u *Uploader) Upload(ctx context.Context, path, mimeType string) (*UploadedFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errs.New(errs.Usage, fmt.Sprintf("cannot read %s", path)).
			WithHint("check the path of the continuation file")
	}
	if len(data) == 0 {
		return nil, errs.New(errs.Usage, fmt.Sprintf("%s is empty", path))
	}
	if int64(len(data)) > maxUploadBytes {
		return nil, errs.New(errs.Usage, fmt.Sprintf("%s exceeds the upload size limit", path))
	}
	name := filepath.Base(path)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	createBody := map[string]any{
		"file_name":          name,
		"file_size":          len(data),
		"use_case":           "codex",
		"codex_connector_id": connectorID,
		"codex_action_name":  actionName,
	}
	raw, err := u.authedJSON(ctx, http.MethodPost, u.BaseURL+"/files", createBody)
	if err != nil {
		return nil, err
	}
	var cr createResponse
	if err := json.Unmarshal(raw, &cr); err != nil || cr.FileID == "" || cr.UploadURL == "" {
		return nil, errs.New(errs.Protocol, "the file service returned an unexpected create response")
	}
	if err := u.putBlob(ctx, cr, data); err != nil {
		return nil, err
	}
	fin, err := u.finalize(ctx, cr.FileID)
	if err != nil {
		return nil, err
	}
	return &UploadedFile{
		FileID:      cr.FileID,
		DownloadURL: fin.DownloadURL,
		FileName:    firstNonEmpty(fin.FileName, name),
		MimeType:    firstNonEmpty(fin.MimeType, mimeType),
		Size:        fin.FileSizeBytes,
	}, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (u *Uploader) putBlob(ctx context.Context, cr createResponse, data []byte) error {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, cr.UploadURL, bytes.NewReader(data))
		if err != nil {
			return errs.Wrap(errs.Internal, "cannot build the upload request", err)
		}
		req.ContentLength = int64(len(data))
		req.Header.Set("x-ms-blob-type", "BlockBlob")
		req.Header.Set("x-ms-client-request-id", newUUID())
		req.Header.Set("User-Agent", "codex_cli_rs/0.179.0 (Mac OS 15.6.0; arm64) codex-audio-cli")
		for k, v := range cr.UploadHeaders {
			req.Header.Set(k, v)
		}
		resp, err := u.HTTP.Do(req)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
			lastErr = errs.New(errs.Protocol, fmt.Sprintf("the file upload answered HTTP %d", resp.StatusCode)).
				WithDetails(map[string]any{"http_status": resp.StatusCode, "body": strings.TrimSpace(string(body))})
			if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				return lastErr
			}
		} else {
			lastErr = errs.Wrap(errs.Network, "cannot reach the upload URL", err)
		}
		select {
		case <-ctx.Done():
			return errs.Wrap(errs.Timeout, "the file upload timed out", ctx.Err())
		case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
		}
	}
	return lastErr
}

func (u *Uploader) finalize(ctx context.Context, fileID string) (*finalizeResponse, error) {
	deadline := time.Now().Add(2 * time.Minute)
	for {
		raw, err := u.authedJSON(ctx, http.MethodPost, u.BaseURL+"/files/"+url.PathEscape(fileID)+"/uploaded", map[string]any{})
		if err != nil {
			return nil, err
		}
		var fr finalizeResponse
		if err := json.Unmarshal(raw, &fr); err != nil {
			return nil, errs.New(errs.Protocol, "the file service returned an unexpected finalize response")
		}
		switch fr.Status {
		case "success":
			if fr.DownloadURL == "" {
				return nil, errs.New(errs.Protocol, "the file service finalized the upload without a download URL")
			}
			return &fr, nil
		case "retry":
			if time.Now().After(deadline) {
				return nil, errs.New(errs.Service, "the file upload did not finish finalizing in time")
			}
			select {
			case <-ctx.Done():
				return nil, errs.Wrap(errs.Timeout, "the file upload timed out while finalizing", ctx.Err())
			case <-time.After(2 * time.Second):
			}
		default:
			msg := fr.ErrorMessage
			if msg == "" {
				msg = "the file service rejected the upload"
			}
			return nil, errs.New(errs.Service, msg)
		}
	}
}

func (u *Uploader) authedJSON(ctx context.Context, method, endpoint string, body any) ([]byte, error) {
	token, accountID, err := u.Tokens.Token(ctx)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, errs.Wrap(errs.Internal, "cannot encode the upload request", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, errs.Wrap(errs.Internal, "cannot build the upload request", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if accountID != "" {
		req.Header.Set("chatgpt-account-id", accountID)
	}
	req.Header.Set("originator", "codex_cli_rs")
	req.Header.Set("User-Agent", "codex_cli_rs/0.179.0 (Mac OS 15.6.0; arm64) codex-audio-cli")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := u.HTTP.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, errs.Wrap(errs.Timeout, "the file service did not answer before the timeout", ctx.Err())
		}
		return nil, errs.Wrap(errs.Network, "cannot reach the file service", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errs.New(errs.AuthInvalid, "the file service rejected the access token").
			WithHint("run `codex login` to sign in again")
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, errs.New(errs.PermissionDenied, "the file service refused the request (HTTP 403)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errs.New(errs.Service, fmt.Sprintf("the file service answered HTTP %d", resp.StatusCode)).
			WithDetails(map[string]any{"http_status": resp.StatusCode})
	}
	return raw, nil
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
