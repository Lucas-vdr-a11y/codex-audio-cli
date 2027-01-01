package sound

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/files"
	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/mcp"
)

// MCP tool names served by the ChatGPT-hosted Sound app connector.
const (
	ToolGenerate      = "sound.generate_audio"
	ToolExtend        = "sound.extend_audio"
	ToolGetResult     = "sound.get_audio_result"
	ToolListVoices    = "sound.list_voices"
	ToolGetVoice      = "sound.get_voice"
	ToolCreateVoice   = "sound.create_voice"
	ToolListHistory   = "sound.list_generations"
	maxPollIterations = 400
)

// Client wraps the MCP client and the file uploader.
type Client struct {
	MCP          *mcp.Client
	Files        *files.Uploader
	Store        *Store
	PollInterval time.Duration
	Now          func() time.Time
}

// New builds a Sound client.
func New(mcpClient *mcp.Client, uploader *files.Uploader) *Client {
	return &Client{MCP: mcpClient, Files: uploader, PollInterval: 4 * time.Second, Now: time.Now}
}

func (c *Client) callTool(ctx context.Context, name string, args map[string]any) (*mcp.CallResult, error) {
	res, err := c.MCP.ToolsCall(ctx, name, args)
	if err != nil {
		return nil, err
	}
	if res.IsError || res.SheepError() != nil {
		return nil, mapToolError(res)
	}
	if sc := res.StructuredContent; sc != nil {
		if em, ok := sc["error"].(map[string]any); ok && len(em) > 0 {
			return nil, mapToolError(res)
		}
	}
	return res, nil
}

// mapToolError converts a Sound tool error result into a CLI error.
func mapToolError(res *mcp.CallResult) *errs.Error {
	se := res.SheepError()
	msg := ""
	code := ""
	upstream := 0
	retryable := false
	if se != nil {
		msg = se.Message
		code = se.Code
		upstream = se.UpstreamStatus
		retryable = se.Retryable
		category := strings.ToLower(se.Category)
		switch category {
		case "not_found":
			e := errs.New(errs.NotFound, cleanMessage(msg, "the Sound service could not find that task or file"))
			e.Details = map[string]any{"upstream_status": upstream}
			return e
		case "permission_denied", "forbidden", "unauthorized":
			e := errs.New(errs.PermissionDenied, cleanMessage(msg, "the Sound service refused the request"))
			e.Details = map[string]any{"upstream_status": upstream}
			return e
		case "rate_limited", "rate_limit", "resource_exhausted", "too_many_requests":
			e := errs.New(errs.RateLimited, cleanMessage(msg, "the Sound service is rate limiting requests"))
			e.Details = map[string]any{"upstream_status": upstream}
			return e
		}
		if category == "invalid_argument" || category == "invalid_request" {
			e := errs.New(errs.GenerationFailed, cleanMessage(msg, "the Sound service rejected the request"))
			e.Details = map[string]any{"upstream_code": code, "upstream_status": upstream}
			if h := hintForToolCode(strings.ToLower(code)); h != "" {
				e.Hint = h
			}
			return e
		}
		if retryable {
			e := errs.New(errs.Service, cleanMessage(msg, "the Sound service failed"))
			e.Details = map[string]any{"upstream_code": code, "upstream_status": upstream}
			return e
		}
		e := errs.New(errs.GenerationFailed, cleanMessage(msg, "the Sound generation failed"))
		e.Details = map[string]any{"upstream_code": code, "upstream_status": upstream}
		if h := hintForToolCode(strings.ToLower(code)); h != "" {
			e.Hint = h
		}
		return e
	}
	if sc := res.StructuredContent; sc != nil {
		if em, ok := sc["error"].(map[string]any); ok {
			if m, ok := em["message"].(string); ok {
				msg = m
			}
			if cd, ok := em["code"].(string); ok {
				code = cd
			}
		}
		if ec, ok := sc["error_code"].(string); ok && code == "" {
			code = ec
		}
	}
	if msg == "" {
		msg = res.Text()
	}
	msg = cleanMessage(msg, "the Sound service reported an error")
	lc := strings.ToLower(code)
	switch {
	case strings.Contains(lc, "not_found"):
		return errs.New(errs.NotFound, msg)
	case strings.Contains(lc, "policy") || strings.Contains(lc, "moderation"):
		e := errs.New(errs.GenerationFailed, msg)
		e.Details = map[string]any{"upstream_code": code}
		return e
	case strings.Contains(lc, "rate") || strings.Contains(lc, "exhausted") || strings.Contains(lc, "quota"):
		e := errs.New(errs.RateLimited, msg)
		e.Details = map[string]any{"upstream_code": code}
		return e
	}
	e := errs.New(errs.GenerationFailed, msg)
	e.Details = map[string]any{"upstream_code": code}
	if h := hintForToolCode(lc); h != "" {
		e.Hint = h
	}
	return e
}

func hintForToolCode(code string) string {
	switch {
	case strings.Contains(code, "voice_required"):
		return "speech needs a voice: pass --voice <voice_id>; list castable voices with `codex-audio voices list --json`"
	case strings.Contains(code, "duration_exceeded"):
		return "shorten --duration so the reference plus the new audio stays within 180 seconds"
	case strings.Contains(code, "script_hint_too_short"):
		return "pass a longer --sample-text of about 25-30 spoken words (at least 6 seconds of speech)"
	case strings.Contains(code, "content_policy") || strings.Contains(code, "moderation"):
		return "the request was blocked by Sound's content policy; rephrase the prompt"
	default:
		return ""
	}
}

func cleanMessage(msg, fallback string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return fallback
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if len(msg) > 600 {
		msg = msg[:600] + "…"
	}
	return msg
}

// Receipt is the parsed result of one audio tool call.
type Receipt struct {
	TaskID  string
	Files   []File
	Notes   []string
	Pending bool
}

func parseReceipt(res *mcp.CallResult) *Receipt {
	r := &Receipt{}
	for _, b := range res.Content {
		switch b.Type {
		case "resource_link":
			f := File{
				Name:        b.Name,
				URI:         b.URI,
				MimeType:    b.MimeType,
				Bytes:       b.Size,
				DownloadURL: b.DownloadURL(),
			}
			f.Kind, f.Format = kindForFile(b.Name, b.MimeType)
			if f.Kind == "wav" {
				f.MimeType = b.MimeType
			}
			r.Files = append(r.Files, f)
		case "text":
			txt := strings.TrimSpace(b.Text)
			if txt == "" {
				continue
			}
			if m := taskIDPattern.FindString(txt); m != "" && r.TaskID == "" {
				r.TaskID = m
			}
			// Strip the bare task id line from the notes.
			cleaned := strings.TrimSpace(strings.ReplaceAll(txt, "Task ID: "+r.TaskID, ""))
			if cleaned != "" {
				r.Notes = append(r.Notes, cleaned)
			}
		}
	}
	if len(r.Files) == 0 {
		r.Pending = true
	}
	return r
}

func kindForFile(name, mime string) (kind, format string) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".wav") || strings.Contains(strings.ToLower(mime), "audio/wav"):
		return "wav", "wav"
	case strings.HasSuffix(lower, ".dat"):
		return "dat", "dat"
	case strings.HasSuffix(lower, ".latents"):
		return "dat", "latents"
	case strings.HasPrefix(strings.ToLower(mime), "audio/"):
		ext := strings.TrimPrefix(filepath.Ext(lower), ".")
		if ext == "" {
			ext = "audio"
		}
		return "wav", ext
	}
	ext := strings.TrimPrefix(filepath.Ext(lower), ".")
	if ext == "" {
		ext = "bin"
	}
	return "other", ext
}

func (r *Receipt) primaryAudio() *File {
	for i := range r.Files {
		if r.Files[i].Kind == "wav" {
			return &r.Files[i]
		}
	}
	return nil
}

func (r *Receipt) continuation() *File {
	for i := range r.Files {
		if r.Files[i].Kind == "dat" {
			return &r.Files[i]
		}
	}
	return nil
}

// CreateInput describes one generate or extend request.
type CreateInput struct {
	Tool         string
	Args         map[string]any
	Type         string
	Prompt       string
	ParentID     string
	Voice        string
	NoWait       bool
	Instrumental *bool
	Language     string
	Seed         *int64
}

func generationFromReceipt(id string, r *Receipt, in CreateInput) *Generation {
	g := &Generation{
		ID:           id,
		Type:         in.Type,
		Status:       "succeeded",
		Prompt:       in.Prompt,
		ParentID:     in.ParentID,
		Voice:        in.Voice,
		Instrumental: in.Instrumental,
		Language:     in.Language,
		Seed:         in.Seed,
		Params:       sanitizeParams(in.Args),
		Files:        r.Files,
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	if g.Type == "" {
		g.Type = deriveType(r.Files)
	}
	g.Format = "wav"
	if pa := r.primaryAudio(); pa != nil {
		g.Format = pa.Format
		if pa.Bytes > 0 {
			pa.DurationSeconds = durationFromFiles([]File{*pa})
		}
	}
	g.DurationSeconds = durationFromFiles(r.Files)
	g.CompletedAt = g.CreatedAt
	return g
}

// Generate calls generate_audio or extend_audio and (unless NoWait) polls the
// result until the audio files are ready.
func (c *Client) Generate(ctx context.Context, in CreateInput) (*Generation, error) {
	tool := in.Tool
	if tool == "" {
		tool = ToolGenerate
	}
	res, err := c.callTool(ctx, tool, in.Args)
	if err != nil {
		return nil, err
	}
	r := parseReceipt(res)
	if r.TaskID == "" {
		return nil, errs.New(errs.Protocol, "the Sound service returned a result without a task id")
	}
	g := generationFromReceipt(r.TaskID, r, in)
	if len(r.Files) > 0 {
		c.remember(g)
		return g, nil
	}
	g.Status = "queued"
	if in.NoWait {
		c.remember(g)
		return g, nil
	}
	done, err := c.poll(ctx, g, in, r.Notes)
	if done != nil {
		c.remember(done)
	}
	return done, err
}

// remember persists the metadata of a CLI-made generation for `sound get`.
func (c *Client) remember(g *Generation) {
	if c.Store == nil || g == nil {
		return
	}
	_ = c.Store.Remember(g)
}

func (c *Client) poll(ctx context.Context, g *Generation, in CreateInput, notes []string) (*Generation, error) {
	interval := c.PollInterval
	if interval <= 0 {
		interval = 4 * time.Second
	}
	g.Status = "running"
	for i := 0; i < maxPollIterations; i++ {
		select {
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				return nil, errs.New(errs.Timeout, fmt.Sprintf("generation %s did not finish before the timeout", g.ID)).
					WithHint("check it later with `codex-audio sound get " + g.ID + " --json`").
					WithDetails(map[string]any{"task_id": g.ID})
			}
			return nil, errs.Wrap(errs.Interrupted, "the wait for the generation was interrupted", ctx.Err())
		case <-time.After(interval):
		}
		res, err := c.callTool(ctx, ToolGetResult, map[string]any{"task_id": g.ID})
		if err != nil {
			if se, ok := err.(*errs.Error); ok && se.Code == errs.NotFound {
				return nil, se
			}
			if se, ok := err.(*errs.Error); ok && (se.Code == errs.GenerationFailed || se.Code == errs.Service) {
				g.Status = "failed"
				g.Error = &GenerationError{Code: codeFromError(se), Message: se.Message, Retryable: se.Retryable}
				return g, se
			}
			return nil, err
		}
		r := parseReceipt(res)
		if len(r.Files) > 0 {
			g.Files = r.Files
			g.Status = "succeeded"
			g.Format = "wav"
			if pa := r.primaryAudio(); pa != nil {
				g.Format = pa.Format
			}
			g.DurationSeconds = durationFromFiles(r.Files)
			g.CompletedAt = time.Now().UTC().Format(time.RFC3339)
			return g, nil
		}
		g.Status = "running"
	}
	return nil, errs.New(errs.Timeout, fmt.Sprintf("generation %s did not finish within the polling budget", g.ID)).
		WithHint("check it later with `codex-audio sound get " + g.ID + " --json`").
		WithDetails(map[string]any{"task_id": g.ID})
}

// sanitizeParams copies the provider arguments and masks signed download URLs
// so they are never echoed in output.
func sanitizeParams(args map[string]any) map[string]any {
	if args == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range args {
		if m, ok := v.(map[string]any); ok {
			cloned := sanitizeParams(m)
			if k == "source_state" {
				if _, has := cloned["download_url"]; has {
					cloned["download_url"] = "<signed url omitted>"
				}
			}
			out[k] = cloned
			continue
		}
		out[k] = v
	}
	return out
}

func codeFromError(e *errs.Error) string {
	if e.Details != nil {
		if c, ok := e.Details["upstream_code"].(string); ok && c != "" {
			return c
		}
	}
	return string(e.Code)
}

// GetResult fetches the receipt of one task id.
func (c *Client) GetResult(ctx context.Context, id string) (*Receipt, error) {
	res, err := c.callTool(ctx, ToolGetResult, map[string]any{"task_id": id})
	if err != nil {
		return nil, err
	}
	r := parseReceipt(res)
	if r.TaskID == "" {
		r.TaskID = id
	}
	return r, nil
}

// Get returns the normalised generation record for an id. Fields the service
// receipt does not report are filled in from the locally remembered record when
// this CLI created the generation; nothing is guessed for unknown ids.
func (c *Client) Get(ctx context.Context, id string) (*Generation, error) {
	r, err := c.GetResult(ctx, id)
	if err != nil {
		return nil, err
	}
	g := generationFromReceipt(id, r, CreateInput{})
	g.CreatedAt = ""
	g.CompletedAt = ""
	if len(r.Files) == 0 {
		g.Status = "running"
		g.Files = nil
		g.DurationSeconds = nil
		g.Format = ""
	}
	if local, ok := c.Store.Load(id); ok {
		mergeLocal(g, local)
	}
	return g, nil
}

// Status returns the short state of one task id.
func (c *Client) Status(ctx context.Context, id string) (*JobStatus, error) {
	r, err := c.GetResult(ctx, id)
	if err != nil {
		if se, ok := err.(*errs.Error); ok && se.Code == errs.NotFound {
			return nil, se
		}
		if se, ok := err.(*errs.Error); ok && (se.Code == errs.GenerationFailed || se.Code == errs.Service) {
			return &JobStatus{ID: id, Status: "failed", Error: map[string]any{
				"code": codeFromError(se), "message": se.Message, "retryable": se.Retryable,
			}}, nil
		}
		return nil, err
	}
	if len(r.Files) > 0 {
		return &JobStatus{ID: id, Status: "succeeded"}, nil
	}
	return &JobStatus{ID: id, Status: "running"}, nil
}

// History lists past generations newest first.
func (c *Client) History(ctx context.Context, after string, limit int) (*HistoryPage, error) {
	args := map[string]any{}
	if limit > 0 {
		if limit > 20 {
			limit = 20
		}
		args["limit"] = limit
	}
	if after != "" {
		args["after"] = after
	}
	res, err := c.callTool(ctx, ToolListHistory, args)
	if err != nil {
		return nil, err
	}
	payload := extractPayload(res)
	var raw struct {
		Generations []struct {
			TaskID        string `json:"task_id"`
			CreatedAt     string `json:"created_at"`
			PromptPreview string `json:"prompt_preview"`
			Prompt        string `json:"prompt"`
			Status        string `json:"status"`
		} `json:"generations"`
		NextCursor *string `json:"next_cursor"`
	}
	if payload != nil {
		_ = json.Unmarshal(payload, &raw)
	}
	page := &HistoryPage{Items: make([]Generation, 0, len(raw.Generations)), NextCursor: raw.NextCursor}
	for _, item := range raw.Generations {
		prompt := item.PromptPreview
		if prompt == "" {
			prompt = item.Prompt
		}
		status := normalizeStatus(item.Status)
		if status == "" {
			status = "succeeded"
		}
		page.Items = append(page.Items, Generation{
			ID:        item.TaskID,
			Status:    status,
			Prompt:    prompt,
			CreatedAt: item.CreatedAt,
		})
	}
	return page, nil
}

func normalizeStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "completed", "complete", "succeeded", "success", "done":
		return "succeeded"
	case "pending", "queued", "waiting":
		return "queued"
	case "running", "in_progress", "processing":
		return "running"
	case "failed", "error":
		return "failed"
	case "cancelled", "canceled":
		return "cancelled"
	}
	return ""
}

// SaveGeneration downloads the audio (and its .dat continuation beside it).
func (c *Client) SaveGeneration(ctx context.Context, id string, g *Generation, out string, force bool, audioOnly bool) (*DownloadResult, error) {
	pa := pickAudio(g.Files)
	if pa == nil {
		if g.Status != "succeeded" {
			return nil, errs.New(errs.Conflict, fmt.Sprintf("generation %s has no audio yet (status %s)", id, g.Status)).
				WithHint("wait for it with `codex-audio sound status " + id + " --json`")
		}
		return nil, errs.New(errs.Protocol, fmt.Sprintf("generation %s reported %s but returned no audio file", id, g.Status))
	}
	res, err := files.Download(ctx, files.Request{
		URL:          pa.DownloadURL,
		Dest:         out,
		Name:         outputName(pa.Name, g.Type),
		ExpectedSize: pa.Bytes,
		Force:        force,
		Format:       pa.Format,
	})
	if err != nil {
		return nil, err
	}
	for i := range g.Files {
		if g.Files[i].Name == pa.Name {
			g.Files[i].Path = res.Path
		}
	}
	if !audioOnly {
		if dat := g.Files; dat != nil {
			for i := range g.Files {
				if g.Files[i].Kind != "dat" || g.Files[i].DownloadURL == "" {
					continue
				}
				datPath := strings.TrimSuffix(res.Path, filepath.Ext(res.Path)) + ".dat"
				dr, derr := files.Download(ctx, files.Request{
					URL:          g.Files[i].DownloadURL,
					Dest:         datPath,
					Name:         g.Files[i].Name,
					ExpectedSize: g.Files[i].Bytes,
					Force:        force,
					Format:       g.Files[i].Format,
				})
				if derr != nil {
					return nil, derr
				}
				g.Files[i].Path = dr.Path
			}
		}
	}
	dur := durationFromFiles(g.Files)
	if dur == nil {
		dur = g.DurationSeconds
	}
	return &DownloadResult{
		ID:              id,
		Path:            res.Path,
		Bytes:           res.Bytes,
		Format:          pa.Format,
		DurationSeconds: dur,
		Overwritten:     res.Overwritten,
	}, nil
}

func pickAudio(fs []File) *File {
	for i := range fs {
		if fs[i].Kind == "wav" {
			return &fs[i]
		}
	}
	return nil
}

// outputName rewrites the service's generic clip name to the requested type so
// downloaded files are named <type>-<seconds>s-<hex>.wav/.dat.
func outputName(name, typ string) string {
	if name == "" || typ == "" {
		return name
	}
	base := filepath.Base(name)
	for _, prefix := range []string{"music-", "sound-"} {
		if strings.HasPrefix(base, prefix) {
			return typ + "-" + strings.TrimPrefix(base, prefix)
		}
	}
	return name
}

func extractPayload(res *mcp.CallResult) json.RawMessage {
	if len(res.StructuredContent) > 0 {
		if b, err := json.Marshal(res.StructuredContent); err == nil {
			return b
		}
	}
	txt := res.Text()
	if txt == "" {
		return nil
	}
	txt = strings.TrimSpace(txt)
	if strings.HasPrefix(txt, "{") || strings.HasPrefix(txt, "[") {
		if json.Valid([]byte(txt)) {
			return json.RawMessage(txt)
		}
	}
	return nil
}

// UploadState uploads a local continuation file and returns the source_state
// payload accepted by extend_audio.
func (c *Client) UploadState(ctx context.Context, path string) (*files.UploadedFile, error) {
	if c.Files == nil {
		return nil, errs.New(errs.Internal, "the uploader is not configured")
	}
	return c.Files.Upload(ctx, path, "application/octet-stream")
}

// EnsureFileExists checks a local path for a hint before uploading.
func EnsureFileExists(path string) error {
	if _, err := os.Stat(path); err != nil {
		return errs.New(errs.Usage, fmt.Sprintf("cannot read %s", path)).
			WithHint("check the path of the continuation file")
	}
	return nil
}
