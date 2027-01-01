package sound

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/mcp"
)

type fakeTokens struct{}

func (fakeTokens) Token(context.Context) (string, string, error) { return "tok", "acct", nil }
func (fakeTokens) Refresh(context.Context) error                 { return nil }

func mockServer(t *testing.T, handler func(name string, args map[string]any) any) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			ID     int64 `json:"id"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("bad rpc body: %v", err)
		}
		result := handler(req.Params.Name, req.Params.Arguments)
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	mc := mcp.New(srv.URL, fakeTokens{}, srv.Client())
	c := New(mc, nil)
	c.PollInterval = 1
	return c
}

func audioResult(taskID, wavName string) map[string]any {
	return map[string]any{
		"content": []map[string]any{
			{"type": "resource_link", "uri": "sediment://file_a", "name": wavName, "mimeType": "audio/wav", "size": 576044,
				"_meta": map[string]any{"openai/downloadUrl": "https://sdmnt.example/wav"}},
			{"type": "resource_link", "uri": "sediment://file_b", "name": "music-3s-abc.dat", "mimeType": "application/octet-stream", "size": 41289,
				"_meta": map[string]any{"openai/downloadUrl": "https://sdmnt.example/dat"}},
			{"type": "text", "text": "Task ID: " + taskID},
		},
		"isError": false,
	}
}

func TestGenerateParsesReceipt(t *testing.T) {
	const taskID = "audiogen_0123456789abcdef0123456789abcdef"
	c := mockServer(t, func(name string, args map[string]any) any {
		if name != ToolGenerate {
			t.Errorf("tool = %s", name)
		}
		return audioResult(taskID, "music-3s-deadbeef1234.wav")
	})
	g, err := c.Generate(context.Background(), CreateInput{
		Tool:   ToolGenerate,
		Args:   map[string]any{"caption": map[string]any{"description": "x"}, "seconds": 3.0},
		Type:   "sfx",
		Prompt: "x",
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if g.ID != taskID || g.Status != "succeeded" || g.Type != "sfx" {
		t.Fatalf("generation = %+v", g)
	}
	if len(g.Files) != 2 || g.Files[0].Kind != "wav" || g.Files[1].Kind != "dat" {
		t.Fatalf("files = %+v", g.Files)
	}
	if g.DurationSeconds == nil || *g.DurationSeconds != 3 {
		t.Errorf("duration = %v", g.DurationSeconds)
	}
	if g.Files[0].DownloadURL != "https://sdmnt.example/wav" || g.Files[0].Bytes != 576044 {
		t.Errorf("wav file = %+v", g.Files[0])
	}
}

func TestGenerateMapsNotFound(t *testing.T) {
	c := mockServer(t, func(string, map[string]any) any {
		return map[string]any{
			"content": []map[string]any{{"type": "text", "text": "Sound couldn't retrieve this task"}},
			"structuredContent": map[string]any{
				"error": map[string]any{"message": "Sound couldn't retrieve this task"}, "error_code": "NOT_FOUND",
			},
			"isError": true,
			"_meta": map[string]any{"openai/sheep_error": map[string]any{
				"category": "not_found", "message": "Sound couldn't retrieve this task", "retryable": false, "upstream_status": 404,
			}},
		}
	})
	_, err := c.Get(context.Background(), "audiogen_00000000000000000000000000000000")
	if err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Fatalf("err = %v", err)
	}
}

func TestGenerateMapsVoiceRequired(t *testing.T) {
	c := mockServer(t, func(string, map[string]any) any {
		return map[string]any{
			"content": []map[string]any{{"type": "text", "text": "speech needs a voice"}},
			"isError": true,
			"_meta": map[string]any{"openai/sheep_error": map[string]any{
				"category": "invalid_argument", "message": "voice_required for speech", "retryable": false,
				"code": "voice_required", "upstream_status": 400,
			}},
		}
	})
	_, err := c.Generate(context.Background(), CreateInput{Tool: ToolGenerate, Args: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), "generation_failed") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "--voice") {
		t.Errorf("expected a --voice hint, got %v", err)
	}
}

func TestSanitizeParamsMasksSignedURL(t *testing.T) {
	args := map[string]any{
		"source_state": map[string]any{
			"download_url": "https://sdmnt.example/secret?sig=x",
			"file_id":      "file_1",
		},
		"seconds": 2.0,
	}
	out := sanitizeParams(args)
	ss := out["source_state"].(map[string]any)
	if ss["download_url"] == "https://sdmnt.example/secret?sig=x" {
		t.Fatalf("signed url was not masked: %v", ss)
	}
	if ss["file_id"] != "file_1" {
		t.Errorf("file_id lost: %v", ss)
	}
	if args["source_state"].(map[string]any)["download_url"] == "" {
		t.Error("sanitizeParams mutated the input")
	}
}

func TestHistoryAndVoicesParsing(t *testing.T) {
	c := mockServer(t, func(name string, args map[string]any) any {
		switch name {
		case ToolListHistory:
			return map[string]any{
				"content": []map[string]any{{"type": "text", "text": "{\"generations\":[],\"next_cursor\":null}"}},
				"structuredContent": map[string]any{
					"generations": []map[string]any{
						{"task_id": "audiogen_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "created_at": "2027-01-01T18:00:00Z", "prompt_preview": "warm piano"},
					},
					"next_cursor": "audiogen_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				},
				"isError": false,
			}
		case ToolListVoices:
			if args["source"] == "voicecaster" {
				return map[string]any{
					"content": []map[string]any{{"type": "text", "text": `{"source":"voicecaster","total":1,"voices":[{"voice_id":"voice_vc_1","description":"A warm narrator"}]}`}},
					"isError": false,
				}
			}
			return map[string]any{
				"content":           []map[string]any{{"type": "text", "text": `{"voices":[],"next_after":null}`}},
				"structuredContent": map[string]any{"voices": []any{}, "next_after": nil},
				"isError":           false,
			}
		case ToolCreateVoice:
			return map[string]any{
				"content":           []map[string]any{{"type": "text", "text": `{"voice_id":"voice_abc"}`}},
				"structuredContent": map[string]any{"voice_id": "voice_abc"},
				"isError":           false,
			}
		}
		t.Errorf("unexpected tool %s", name)
		return map[string]any{}
	})

	page, err := c.History(context.Background(), "", 5)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "audiogen_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || page.Items[0].Prompt != "warm piano" {
		t.Fatalf("history page = %+v", page)
	}
	if page.NextCursor == nil || *page.NextCursor == "" {
		t.Errorf("next cursor missing")
	}

	svc, err := c.ListVoices(context.Background(), "voicecaster", "", 0)
	if err != nil {
		t.Fatalf("list voices: %v", err)
	}
	if len(svc.Items) != 1 || svc.Items[0].ID != "voice_vc_1" || svc.Items[0].Source != "service" {
		t.Fatalf("voices = %+v", svc)
	}

	design, err := c.CreateVoice(context.Background(), "desc", "script")
	if err != nil || design.VoiceID != "voice_abc" {
		t.Fatalf("create voice: %v %+v", err, design)
	}
}

func TestSectionsAndTranscriptAbsent(t *testing.T) {
	c := mockServer(t, func(string, map[string]any) any {
		return audioResult("audiogen_0123456789abcdef0123456789abcdef", "music-1s-abc.wav")
	})
	secs, err := c.Sections(context.Background(), "audiogen_0123456789abcdef0123456789abcdef")
	if err != nil || secs != nil {
		t.Fatalf("sections = %+v, %v", secs, err)
	}
	tr, err := c.Transcript(context.Background(), "audiogen_0123456789abcdef0123456789abcdef", false)
	if err != nil || tr != nil {
		t.Fatalf("transcript = %+v, %v", tr, err)
	}
}

func TestGetMergesPersistedGeneration(t *testing.T) {
	const taskID = "audiogen_0123456789abcdef0123456789abcdef"
	result := audioResult(taskID, "music-3s-deadbeef1234.wav")
	c := mockServer(t, func(name string, args map[string]any) any {
		switch name {
		case ToolGenerate, ToolGetResult:
			return result
		}
		t.Errorf("unexpected tool %s", name)
		return map[string]any{}
	})
	c.Store = NewStore(t.TempDir())

	args := map[string]any{"caption": map[string]any{"description": "calm piano"}, "seconds": 3.0}
	if _, err := c.Generate(context.Background(), CreateInput{
		Tool:   ToolGenerate,
		Args:   args,
		Type:   "music",
		Prompt: "calm piano",
	}); err != nil {
		t.Fatalf("generate: %v", err)
	}

	g, err := c.Get(context.Background(), taskID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if g.Type != "music" || g.Prompt != "calm piano" {
		t.Errorf("merged record lost type/prompt: %+v", g)
	}
	if g.Params["seconds"] != 3.0 {
		t.Errorf("params = %v", g.Params)
	}
	if g.CreatedAt == "" || g.CompletedAt == "" {
		t.Errorf("timestamps missing: %+v", g)
	}
	if len(g.Files) != 2 || g.Status != "succeeded" {
		t.Errorf("service fields missing: %+v", g)
	}
	home := c.Store.Path[:len(c.Store.Path)-len("/generations.json")]
	if local, ok := LookupGeneration(home, taskID); !ok || local.Type != "music" {
		t.Errorf("LookupGeneration = %+v, %v", local, ok)
	}

	unknown, err := c.Get(context.Background(), "audiogen_ffffffffffffffffffffffffffffffff")
	if err != nil {
		t.Fatalf("get unknown: %v", err)
	}
	if unknown.Type != "" || unknown.Prompt != "" || unknown.Params != nil || unknown.CreatedAt != "" {
		t.Errorf("unknown id must not invent metadata: %+v", unknown)
	}
}

func TestContinuePersistsParentAndType(t *testing.T) {
	const parentID = "audiogen_0123456789abcdef0123456789abcdef"
	const childID = "audiogen_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	c := mockServer(t, func(name string, args map[string]any) any {
		if name == ToolExtend {
			return audioResult(childID, "music-4s-cafebabe.wav")
		}
		return audioResult(parentID, "music-4s-deadbeef.wav")
	})
	c.Store = NewStore(t.TempDir())
	g, err := c.Generate(context.Background(), CreateInput{
		Tool:     ToolExtend,
		Args:     map[string]any{"seconds": 4.0},
		Type:     "ambience",
		Prompt:   "keep the rain",
		ParentID: parentID,
	})
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	got, err := c.Get(context.Background(), childID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ParentID != parentID || got.Type != "ambience" || got.Prompt != "keep the rain" {
		t.Errorf("continue result did not round-trip: %+v", got)
	}
	if g.ParentID != parentID {
		t.Errorf("generate result parent = %q", g.ParentID)
	}
}

func TestOutputNameUsesTypePrefix(t *testing.T) {
	cases := map[string]string{
		outputName("music-1.5s-0123456789ab.wav", "sfx"):      "sfx-1.5s-0123456789ab.wav",
		outputName("music-1.5s-0123456789ab.dat", "speech"):   "speech-1.5s-0123456789ab.dat",
		outputName("music-1.5s-0123456789ab.wav", "ambience"): "ambience-1.5s-0123456789ab.wav",
		outputName("music-1.5s-0123456789ab.wav", ""):         "music-1.5s-0123456789ab.wav",
		outputName("sfx-1.5s-0123456789ab.wav", "sfx"):        "sfx-1.5s-0123456789ab.wav",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestSaveGenerationWritesTypePrefixedFiles(t *testing.T) {
	const taskID = "audiogen_0123456789abcdef0123456789abcdef"
	fileSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".dat") {
			_, _ = w.Write([]byte("DAT"))
			return
		}
		_, _ = w.Write(make([]byte, 100))
	}))
	defer fileSrv.Close()
	c := mockServer(t, func(name string, args map[string]any) any {
		return map[string]any{
			"content": []map[string]any{
				{"type": "resource_link", "uri": "sediment://file_a", "name": "music-3s-abc123.wav", "mimeType": "audio/wav", "size": 100,
					"_meta": map[string]any{"openai/downloadUrl": fileSrv.URL + "/wav"}},
				{"type": "resource_link", "uri": "sediment://file_b", "name": "music-3s-abc123.dat", "mimeType": "application/octet-stream", "size": 3,
					"_meta": map[string]any{"openai/downloadUrl": fileSrv.URL + "/state.dat"}},
				{"type": "text", "text": "Task ID: " + taskID},
			},
			"isError": false,
		}
	})
	g, err := c.Generate(context.Background(), CreateInput{
		Tool:   ToolGenerate,
		Args:   map[string]any{"seconds": 3.0},
		Type:   "ambience",
		Prompt: "forest",
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	dir := t.TempDir()
	res, err := c.SaveGeneration(context.Background(), g.ID, g, dir, false, false)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if filepath.Base(res.Path) != "ambience-3s-abc123.wav" {
		t.Errorf("wav path = %s", res.Path)
	}
	if _, err := os.Stat(filepath.Join(dir, "ambience-3s-abc123.dat")); err != nil {
		t.Errorf("continuation file missing: %v", err)
	}
}

func TestGetVoiceReportsSource(t *testing.T) {
	c := mockServer(t, func(name string, args map[string]any) any {
		return map[string]any{
			"content": []map[string]any{{"type": "text", "text": `{"voice_id":"` + args["voice_id"].(string) + `","description":"warm narrator"}`}},
			"isError": false,
		}
	})
	svc, _, err := c.GetVoice(context.Background(), "voice_vc_1", false)
	if err != nil {
		t.Fatalf("get voice: %v", err)
	}
	if svc.Source != "service" {
		t.Errorf("service voice source = %q", svc.Source)
	}
	personal, _, err := c.GetVoice(context.Background(), "voice_abc123", false)
	if err != nil {
		t.Fatalf("get voice: %v", err)
	}
	if personal.Source != "custom" {
		t.Errorf("personal voice source = %q", personal.Source)
	}
}
