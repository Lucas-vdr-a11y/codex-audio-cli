package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func makeJWT(claims map[string]any) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	body, _ := json.Marshal(claims)
	return header + "." + base64.RawURLEncoding.EncodeToString(body) + ".sig"
}

func writeAuthFile(t *testing.T, dir string, tokens map[string]any, issuer string) string {
	t.Helper()
	prov := map[string]any{}
	if issuer != "" {
		prov = map[string]any{"issuer": issuer, "client_id": "client_test"}
	}
	doc := map[string]any{
		"auth_mode":      "chatgpt",
		"OPENAI_API_KEY": nil,
		"tokens": map[string]any{
			"access_token":     tokens["access_token"],
			"refresh_token":    tokens["refresh_token"],
			"id_token":         tokens["id_token"],
			"account_id":       tokens["account_id"],
			"oauth_provenance": prov,
		},
	}
	raw, _ := json.Marshal(doc)
	path := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadAndInspectRedacts(t *testing.T) {
	dir := t.TempDir()
	exp := time.Now().Add(2 * time.Hour).Unix()
	access := makeJWT(map[string]any{
		"exp": exp,
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct-123", "chatgpt_plan_type": "pro",
		},
	})
	idToken := makeJWT(map[string]any{"email": "user@example.com", "exp": exp})
	path := writeAuthFile(t, dir, map[string]any{
		"access_token": access, "refresh_token": "rt-secret-value", "id_token": idToken, "account_id": "",
	}, "")

	tok, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if tok.AccountID != "acct-123" {
		t.Errorf("account id = %q, want derived acct-123", tok.AccountID)
	}
	if tok.Plan != "pro" || tok.Email != "user@example.com" {
		t.Errorf("plan/email = %q/%q", tok.Plan, tok.Email)
	}
	if !tok.ExpiresAt.Equal(time.Unix(exp, 0).UTC()) {
		t.Errorf("expiry = %v", tok.ExpiresAt)
	}

	st := Inspect(path, time.Now())
	if !st.Authenticated || !st.Refreshable || st.Expired == nil || *st.Expired {
		t.Errorf("unexpected status: %+v", st)
	}
	raw, _ := json.Marshal(st)
	for _, secret := range []string{access, "rt-secret-value", idToken} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("status leaked a secret value")
		}
	}
	if !strings.Contains(string(raw), "user@example.com") {
		t.Errorf("status should include the account email: %s", raw)
	}
}

func TestMissingAndExpired(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected auth_missing")
	} else if !strings.Contains(err.Error(), "auth_missing") {
		t.Fatalf("error = %v", err)
	}

	expired := makeJWT(map[string]any{"exp": time.Now().Add(-time.Hour).Unix()})
	path := writeAuthFile(t, dir, map[string]any{
		"access_token": expired, "refresh_token": "", "id_token": "", "account_id": "acct",
	}, "")
	client := New(path, filepath.Join(dir, "cache.json"), nil)
	if _, _, err := client.Token(context.Background()); err == nil || !strings.Contains(err.Error(), "auth_expired") {
		t.Fatalf("expected auth_expired, got %v", err)
	}
	st := Inspect(path, time.Now())
	if st.Expired == nil || !*st.Expired || st.Refreshable {
		t.Errorf("status = %+v", st)
	}
}

func TestRefreshCachesWithoutTouchingAuthFile(t *testing.T) {
	dir := t.TempDir()
	oldAccess := makeJWT(map[string]any{"exp": time.Now().Add(-time.Minute).Unix()})
	newAccess := makeJWT(map[string]any{"exp": time.Now().Add(10 * time.Hour).Unix()})

	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Method != http.MethodPost || r.URL.Path != "/oauth/token" {
			http.NotFound(w, r)
			return
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["grant_type"] != "refresh_token" || body["refresh_token"] != "rt-old" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"refresh_token_invalidated"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": newAccess, "refresh_token": "rt-new", "token_type": "Bearer",
		})
	}))
	defer srv.Close()

	path := writeAuthFile(t, dir, map[string]any{
		"access_token": oldAccess, "refresh_token": "rt-old", "id_token": "", "account_id": "acct",
	}, srv.URL)
	before, _ := os.ReadFile(path)

	cache := CachePath(dir)
	client := New(path, cache, srv.Client())
	token, account, err := client.Token(context.Background())
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if token != newAccess || account != "acct" {
		t.Fatalf("token/account = %q/%q", token[:10], account)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("auth.json was modified")
	}
	info, err := os.Stat(cache)
	if err != nil {
		t.Fatalf("cache missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("cache mode = %o, want 600", info.Mode().Perm())
	}
	// A second call must reuse the cached token without hitting the endpoint.
	token2, _, err := client.Token(context.Background())
	if err != nil || token2 != newAccess {
		t.Fatalf("cached token: %v", err)
	}
	if hits != 1 {
		t.Errorf("token endpoint hit %d times, want 1", hits)
	}
}

func TestRefreshRejectedIsPermanentFailure(t *testing.T) {
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"nope","code":"refresh_token_reused"}}`))
	}))
	defer srv.Close()
	expired := makeJWT(map[string]any{"exp": time.Now().Add(-time.Minute).Unix()})
	path := writeAuthFile(t, dir, map[string]any{
		"access_token": expired, "refresh_token": "rt-old", "id_token": "", "account_id": "acct",
	}, srv.URL)
	client := New(path, CachePath(dir), srv.Client())
	_, _, err := client.Token(context.Background())
	if err == nil || !strings.Contains(err.Error(), "auth_refresh_failed") {
		t.Fatalf("error = %v", err)
	}
	if _, statErr := os.Stat(CachePath(dir)); statErr == nil {
		t.Error("no cache entry should be written for a rejected refresh")
	}
}
