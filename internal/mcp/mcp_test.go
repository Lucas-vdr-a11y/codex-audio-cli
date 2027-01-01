package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type staticTokens struct {
	token     string
	account   string
	refreshed int
}

func (s *staticTokens) Token(context.Context) (string, string, error) { return s.token, s.account, nil }
func (s *staticTokens) Refresh(context.Context) error {
	s.refreshed++
	return nil
}

func TestToolsCallJSONAndHeaders(t *testing.T) {
	var gotAuth, gotAccount, gotSku, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAccount = r.Header.Get("chatgpt-account-id")
		gotSku = r.Header.Get("X-OpenAI-Product-Sku")
		gotAccept = r.Header.Get("Accept")
		body, _ := io.ReadAll(r.Body)
		var req struct {
			ID     int64          `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("bad request body: %v", err)
		}
		if req.Method != "tools/call" || req.Params["name"] != "sound.generate_audio" {
			t.Errorf("unexpected request: %+v", req)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": req.ID,
			"result": map[string]any{
				"content": []map[string]any{
					{"type": "resource_link", "uri": "sediment://file_1", "name": "music-1s-abc.wav", "mimeType": "audio/wav", "size": 192044,
						"_meta": map[string]any{"openai/downloadUrl": "https://sdmnt.example/x"}},
					{"type": "text", "text": "Task ID: audiogen_0123456789abcdef0123456789abcdef"},
				},
				"isError": false,
			},
		})
	}))
	defer srv.Close()

	c := New(srv.URL, &staticTokens{token: "tok", account: "acct"}, srv.Client())
	res, err := c.ToolsCall(context.Background(), "sound.generate_audio", map[string]any{"seconds": 1})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if len(res.Content) != 2 || res.Content[0].DownloadURL() != "https://sdmnt.example/x" {
		t.Fatalf("unexpected result: %+v", res.Content)
	}
	if !strings.Contains(res.Text(), "audiogen_0123456789abcdef") {
		t.Errorf("text = %q", res.Text())
	}
	if gotAuth != "Bearer tok" || gotAccount != "acct" || gotSku != "codex" || !strings.Contains(gotAccept, "text/event-stream") {
		t.Errorf("headers auth=%q account=%q sku=%q accept=%q", gotAuth, gotAccount, gotSku, gotAccept)
	}
}

func TestParseSSEResponse(t *testing.T) {
	var id int64 = 7
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = w.Write([]byte("event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":7,\"result\":{\"tools\":[{\"name\":\"sound.list_voices\"}]}}\n\n"))
	}))
	defer srv.Close()
	c := New(srv.URL, &staticTokens{token: "t", account: "a"}, srv.Client())
	tools, err := c.ToolsList(context.Background())
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "sound.list_voices" {
		t.Fatalf("tools = %+v (id %d)", tools, id)
	}
}

func Test401RefreshesOnce(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":"Unauthorized"}`))
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`))
	}))
	defer srv.Close()
	tp := &staticTokens{token: "t", account: "a"}
	c := New(srv.URL, tp, srv.Client())
	if _, err := c.ToolsList(context.Background()); err != nil {
		t.Fatalf("tools/list after refresh: %v", err)
	}
	if calls != 2 || tp.refreshed != 1 {
		t.Fatalf("calls=%d refreshed=%d", calls, tp.refreshed)
	}
}

func TestHTTPErrorMapping(t *testing.T) {
	cases := []struct {
		status int
		code   string
	}{
		{http.StatusForbidden, "permission_denied"},
		{http.StatusNotFound, "not_found"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "service_error"},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`oops`))
		}))
		c := New(srv.URL, &staticTokens{token: "t", account: "a"}, srv.Client())
		_, err := c.ToolsList(context.Background())
		if err == nil || !strings.Contains(err.Error(), tc.code) {
			t.Errorf("status %d: err = %v, want %s", tc.status, err, tc.code)
		}
		srv.Close()
	}
}

func TestRPCErrorIsProtocolError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"Method not found"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, &staticTokens{token: "t", account: "a"}, srv.Client())
	_, err := c.ToolsList(context.Background())
	if err == nil || !strings.Contains(err.Error(), "protocol_error") {
		t.Fatalf("err = %v", err)
	}
}
