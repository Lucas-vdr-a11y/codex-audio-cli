package files

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDownloadWritesVerifiedFile(t *testing.T) {
	payload := []byte("0123456789")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	res, err := Download(context.Background(), Request{
		URL: srv.URL + "/file.wav", Dest: dir, Name: "clip.wav", ExpectedSize: int64(len(payload)), Format: "wav",
	})
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if res.Bytes != int64(len(payload)) || res.Path != filepath.Join(dir, "clip.wav") {
		t.Fatalf("result = %+v", res)
	}
	info, err := os.Stat(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}
	// Without --force an existing file is a conflict.
	if _, err := Download(context.Background(), Request{URL: srv.URL, Dest: dir, Name: "clip.wav"}); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, err := Download(context.Background(), Request{URL: srv.URL, Dest: dir, Name: "clip.wav", Force: true}); err != nil {
		t.Fatalf("force download: %v", err)
	}
}

func TestDownloadRejectsSizeMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("short"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	_, err := Download(context.Background(), Request{URL: srv.URL, Dest: dir, Name: "x.wav", ExpectedSize: 999})
	if err == nil || !strings.Contains(err.Error(), "protocol_error") {
		t.Fatalf("err = %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("leftover files after mismatch: %v", entries)
	}
}

func TestDownloadRefusesRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("data"))
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()
	dir := t.TempDir()
	_, err := Download(context.Background(), Request{URL: srv.URL, Dest: dir, Name: "x.wav"})
	if err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("err = %v", err)
	}
}

func TestSaveBytes(t *testing.T) {
	dir := t.TempDir()
	res, err := SaveBytes(dir, "preview.wav", []byte("RIFF"), false)
	if err != nil || res.Bytes != 4 {
		t.Fatalf("save: %v %+v", err, res)
	}
	if _, err := SaveBytes(dir, "preview.wav", []byte("RIFF"), false); err == nil {
		t.Fatal("expected conflict without force")
	}
	res, err = SaveBytes(dir, "preview.wav", []byte("RIFFxx"), true)
	if err != nil || !res.Overwritten {
		t.Fatalf("force save: %v %+v", err, res)
	}
}

type fakeTokens struct{}

func (fakeTokens) Token(context.Context) (string, string, error) { return "tok", "acct", nil }

func TestUploadFlow(t *testing.T) {
	var steps []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/files":
			steps = append(steps, "create")
			if r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("missing auth header")
			}
			_, _ = w.Write([]byte(`{"file_id":"file_1","upload_url":"` + srv.URL + `/blob","upload_headers":{"x-test":"1"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/blob":
			steps = append(steps, "put")
			if r.Header.Get("x-ms-blob-type") != "BlockBlob" || r.Header.Get("x-test") != "1" {
				t.Errorf("unexpected blob headers: %v", r.Header)
			}
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPost && r.URL.Path == "/files/file_1/uploaded":
			steps = append(steps, "finalize")
			_, _ = w.Write([]byte(`{"status":"success","download_url":"https://sdmnt.example/f","file_name":"clip.dat","mime_type":"application/octet-stream","file_size_bytes":5}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "clip.dat")
	if err := os.WriteFile(path, []byte("state"), 0o600); err != nil {
		t.Fatal(err)
	}
	up := NewUploader(srv.URL, fakeTokens{}, srv.Client())
	got, err := up.Upload(context.Background(), path, "")
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if got.FileID != "file_1" || got.DownloadURL != "https://sdmnt.example/f" || got.FileName != "clip.dat" {
		t.Fatalf("uploaded = %+v", got)
	}
	if strings.Join(steps, ",") != "create,put,finalize" {
		t.Errorf("steps = %v", steps)
	}
}
