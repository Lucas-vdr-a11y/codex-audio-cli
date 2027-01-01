// Package auth reads the local Codex credentials (read-only), computes token
// expiry from the JWT payload, and refreshes the access token through
// auth.openai.com when needed, caching the refreshed token in a private file.
// It never writes ~/.codex/auth.json and never prints secret values.
package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
)

const (
	// DefaultTokenURL is the OAuth token endpoint used to refresh Codex tokens.
	DefaultTokenURL = "https://auth.openai.com/oauth/token"
	// DefaultClientID is the public OAuth client id baked into the Codex CLI.
	DefaultClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
	// Originator is the first-party Codex client identifier.
	Originator = "codex_cli_rs"
	// UserAgent is a Codex-shaped user agent.
	UserAgent = "codex_cli_rs/0.179.0 (Mac OS 15.6.0; arm64) codex-audio-cli"
)

// Token is the credential bundle parsed from auth.json.
type Token struct {
	AccessToken  string
	RefreshToken string
	IDToken      string
	AccountID    string
	Plan         string
	Email        string
	ExpiresAt    time.Time
	HasExpiry    bool
	TokenURL     string
	ClientID     string
	AuthMode     string
	HasAPIKey    bool
	LastRefresh  string
}

type rawAuth struct {
	AuthMode     string `json:"auth_mode"`
	OpenAIAPIKey any    `json:"OPENAI_API_KEY"`
	LastRefresh  string `json:"last_refresh"`
	Tokens       *struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
		AccountID    string `json:"account_id"`
		Provenance   *struct {
			Issuer   string `json:"issuer"`
			ClientID string `json:"client_id"`
		} `json:"oauth_provenance"`
	} `json:"tokens"`
}

// Load reads and validates auth.json without modifying it.
func Load(path string) (*Token, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errs.New(errs.AuthMissing, fmt.Sprintf("no Codex credentials file at %s", path)).
				WithHint("run `codex login` (or `codex login --device-auth` on a headless machine)")
		}
		return nil, errs.Wrap(errs.AuthMissing, fmt.Sprintf("cannot read the Codex credentials file at %s", path), err).
			WithHint("check the file permissions or pass --auth-file")
	}
	var ra rawAuth
	if err := json.Unmarshal(raw, &ra); err != nil {
		return nil, errs.New(errs.AuthInvalid, fmt.Sprintf("the Codex credentials file at %s is not valid JSON", path)).
			WithHint("run `codex login` to regenerate it")
	}
	if ra.AuthMode != "" && ra.AuthMode != "chatgpt" {
		return nil, errs.New(errs.AuthInvalid, fmt.Sprintf("the Codex credentials file uses auth_mode %q, but Sound requires a ChatGPT login", ra.AuthMode)).
			WithHint("run `codex login` and sign in with your ChatGPT account")
	}
	if ra.Tokens == nil || ra.Tokens.AccessToken == "" {
		hint := "run `codex login` and sign in with your ChatGPT account"
		if ra.OpenAIAPIKey != nil && ra.OpenAIAPIKey != "" {
			hint = "the file only holds an OpenAI API key, which the Codex Sound service does not accept; run `codex login` with your ChatGPT account"
		}
		return nil, errs.New(errs.AuthMissing, "the Codex credentials file has no ChatGPT access token").WithHint(hint)
	}
	t := &Token{
		AccessToken:  ra.Tokens.AccessToken,
		RefreshToken: ra.Tokens.RefreshToken,
		IDToken:      ra.Tokens.IDToken,
		AccountID:    ra.Tokens.AccountID,
		AuthMode:     ra.AuthMode,
		LastRefresh:  ra.LastRefresh,
		HasAPIKey:    ra.OpenAIAPIKey != nil && ra.OpenAIAPIKey != "",
		TokenURL:     DefaultTokenURL,
		ClientID:     DefaultClientID,
	}
	if ra.Tokens.Provenance != nil {
		if ra.Tokens.Provenance.Issuer != "" {
			t.TokenURL = strings.TrimRight(ra.Tokens.Provenance.Issuer, "/") + "/oauth/token"
		}
		if ra.Tokens.Provenance.ClientID != "" {
			t.ClientID = ra.Tokens.Provenance.ClientID
		}
	}
	if c := DecodeJWT(t.AccessToken); c != nil {
		if exp, ok := c["exp"].(float64); ok {
			t.ExpiresAt = time.Unix(int64(exp), 0).UTC()
			t.HasExpiry = true
		}
		if ac := authClaims(c); ac != nil {
			if p, ok := ac["chatgpt_plan_type"].(string); ok {
				t.Plan = p
			}
			if t.AccountID == "" {
				if a, ok := ac["chatgpt_account_id"].(string); ok {
					t.AccountID = a
				}
			}
		}
	}
	if c := DecodeJWT(t.IDToken); c != nil {
		if e, ok := c["email"].(string); ok {
			t.Email = e
		}
		if ac := authClaims(c); ac != nil {
			if t.AccountID == "" {
				if a, ok := ac["chatgpt_account_id"].(string); ok {
					t.AccountID = a
				}
			}
			if t.Plan == "" {
				if p, ok := ac["chatgpt_plan_type"].(string); ok {
					t.Plan = p
				}
			}
		}
	}
	return t, nil
}

func authClaims(c map[string]any) map[string]any {
	if v, ok := c["https://api.openai.com/auth"].(map[string]any); ok {
		return v
	}
	return nil
}

// DecodeJWT returns the payload claims of a JWT, or nil when it is not a JWT.
func DecodeJWT(tok string) map[string]any {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil
	}
	seg := parts[1]
	if m := len(seg) % 4; m != 0 {
		seg += strings.Repeat("=", 4-m)
	}
	raw, err := base64.URLEncoding.DecodeString(seg)
	if err != nil {
		raw, err = base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			return nil
		}
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil
	}
	return claims
}

// Expired reports whether the access token is expired (or about to expire
// within the given skew).
func (t *Token) Expired(now time.Time, skew time.Duration) bool {
	if !t.HasExpiry {
		return false
	}
	return !now.Add(skew).Before(t.ExpiresAt)
}

// Status is the redacted credential summary returned by `auth status`.
type Status struct {
	Authenticated  bool        `json:"authenticated"`
	AuthFile       string      `json:"auth_file"`
	AuthFileExists bool        `json:"auth_file_exists"`
	Account        AccountInfo `json:"account"`
	TokenPresent   bool        `json:"token_present"`
	ExpiresAt      string      `json:"expires_at,omitempty"`
	Expired        *bool       `json:"expired,omitempty"`
	Refreshable    bool        `json:"refreshable"`
	CanGenerate    bool        `json:"can_generate"`
	Message        string      `json:"message,omitempty"`
}

// AccountInfo is the non-secret account metadata.
type AccountInfo struct {
	Email     string `json:"email,omitempty"`
	Plan      string `json:"plan,omitempty"`
	AccountID string `json:"account_id,omitempty"`
}

// Inspect builds the redacted status for an auth file. It returns an error only
// for unexpected I/O problems; missing or malformed files are reported through
// the boolean fields.
func Inspect(path string, now time.Time) *Status {
	st := &Status{AuthFile: path}
	if _, err := os.Stat(path); err == nil {
		st.AuthFileExists = true
	}
	t, err := Load(path)
	if err != nil {
		var se *errs.Error
		if asErr(err, &se) {
			st.Message = se.Message
		}
		return st
	}
	st.TokenPresent = true
	st.Account = AccountInfo{Email: t.Email, Plan: t.Plan, AccountID: t.AccountID}
	if t.HasExpiry {
		st.ExpiresAt = t.ExpiresAt.Format(time.RFC3339)
	}
	expired := t.Expired(now, 0)
	st.Expired = &expired
	st.Refreshable = t.RefreshToken != ""
	st.Authenticated = !expired || st.Refreshable
	st.CanGenerate = !expired || st.Refreshable
	return st
}

func asErr(err error, target **errs.Error) bool {
	if se, ok := err.(*errs.Error); ok {
		*target = se
		return true
	}
	return false
}

// CacheEntry is one refreshed token stored in the CLI's own cache file.
type CacheEntry struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	IDToken      string `json:"id_token,omitempty"`
	AccountID    string `json:"account_id,omitempty"`
	ExpiresAt    string `json:"expires_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
}

// CachePath returns the path of the CLI's private token cache.
func CachePath(configHome string) string {
	return filepath.Join(configHome, "token-cache.json")
}

func cacheKey(refreshToken string) string {
	sum := sha256.Sum256([]byte(refreshToken))
	return hex.EncodeToString(sum[:8])
}

func readCache(path string) map[string]CacheEntry {
	out := map[string]CacheEntry{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func writeCache(path string, entries map[string]CacheEntry) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	body, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "token-cache-*.tmp")
	if err != nil {
		return
	}
	name := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil && !os.IsPermission(err) {
		_ = tmp.Close()
		_ = os.Remove(name)
		return
	}
	if _, err := tmp.Write(append(body, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return
	}
	_ = tmp.Close()
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
	}
}

// Client resolves a usable bearer token for backend requests and can refresh
// it once via the OAuth token endpoint.
type Client struct {
	AuthFile  string
	CachePath string
	HTTP      *http.Client
	Now       func() time.Time
}

// New builds a Client for the given auth file and token cache location.
func New(authFile, cachePath string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 45 * time.Second}
	}
	return &Client{AuthFile: authFile, CachePath: cachePath, HTTP: httpClient, Now: time.Now}
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Token returns a usable access token and the account id. It prefers a fresh
// refreshed token from the CLI cache, then the auth file's token, and only
// refreshes when the access token is expired or missing.
func (c *Client) Token(ctx context.Context) (accessToken, accountID string, err error) {
	t, err := Load(c.AuthFile)
	if err != nil {
		return "", "", err
	}
	now := c.now()
	cache := readCache(c.CachePath)
	if t.RefreshToken != "" {
		if entry, ok := cache[cacheKey(t.RefreshToken)]; ok && entry.AccessToken != "" {
			cached := &Token{AccessToken: entry.AccessToken, RefreshToken: t.RefreshToken}
			if exp := DecodeJWT(entry.AccessToken); exp != nil {
				if v, ok := exp["exp"].(float64); ok {
					cached.ExpiresAt = time.Unix(int64(v), 0).UTC()
					cached.HasExpiry = true
				}
			}
			if !cached.Expired(now, 0) {
				account := accountIDFor(entry.AccountID, t.AccountID)
				return entry.AccessToken, account, nil
			}
		}
	}
	if !t.Expired(now, 0) {
		return t.AccessToken, t.AccountID, nil
	}
	if t.RefreshToken == "" {
		return "", "", errs.New(errs.AuthExpired, "the Codex access token has expired and no refresh token is available").
			WithHint("run `codex login` to sign in again")
	}
	if err := c.refresh(ctx, t); err != nil {
		return "", "", err
	}
	t2, err := Load(c.AuthFile)
	if err != nil {
		return "", "", err
	}
	cache = readCache(c.CachePath)
	if entry, ok := cache[cacheKey(t2.RefreshToken)]; ok && entry.AccessToken != "" {
		return entry.AccessToken, accountIDFor(entry.AccountID, t2.AccountID), nil
	}
	// The auth file may have been rotated by Codex itself in the meantime.
	if !t2.Expired(now, 0) {
		return t2.AccessToken, t2.AccountID, nil
	}
	return "", "", errs.New(errs.AuthRefreshFailed, "the access token is still expired after a refresh").
		WithHint("run `codex login` to sign in again")
}

func accountIDFor(cached, fromFile string) string {
	if fromFile != "" {
		return fromFile
	}
	return cached
}

// Refresh forces a token refresh (used after a 401 from the backend).
func (c *Client) Refresh(ctx context.Context) error {
	t, err := Load(c.AuthFile)
	if err != nil {
		return err
	}
	if t.RefreshToken == "" {
		return errs.New(errs.AuthExpired, "the Codex access token is expired and no refresh token is available").
			WithHint("run `codex login` to sign in again")
	}
	return c.refresh(ctx, t)
}

type refreshResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	TokenType    string `json:"token_type"`
	Error        *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error"`
}

func (c *Client) refresh(ctx context.Context, t *Token) error {
	body := map[string]string{
		"grant_type":     "refresh_token",
		"client_id":      t.ClientID,
		"refresh_token":  t.RefreshToken,
		"refresh_reason": "proactive_expiry",
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.TokenURL, bytes.NewReader(payload))
	if err != nil {
		return errs.Wrap(errs.AuthRefreshFailed, "cannot build the token refresh request", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("originator", Originator)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return errs.Wrap(errs.AuthRefreshFailed, "the token refresh endpoint is unreachable", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var rr refreshResponse
	_ = json.Unmarshal(raw, &rr)
	if resp.StatusCode != http.StatusOK {
		code := ""
		if rr.Error != nil {
			code = rr.Error.Code
		}
		switch strings.ToLower(code) {
		case "refresh_token_expired", "refresh_token_reused", "refresh_token_invalidated", "invalid_grant", "invalid_client":
			return errs.New(errs.AuthRefreshFailed, "the refresh token was rejected by the token endpoint").
				WithHint("run `codex login` to sign in again").
				WithDetails(map[string]any{"http_status": resp.StatusCode})
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusBadRequest {
			return errs.New(errs.AuthRefreshFailed, "the refresh token was rejected by the token endpoint").
				WithHint("run `codex login` to sign in again").
				WithDetails(map[string]any{"http_status": resp.StatusCode})
		}
		return errs.New(errs.AuthRefreshFailed, fmt.Sprintf("the token endpoint answered HTTP %d", resp.StatusCode)).
			WithDetails(map[string]any{"http_status": resp.StatusCode})
	}
	if rr.AccessToken == "" {
		return errs.New(errs.AuthRefreshFailed, "the token endpoint returned no access token").
			WithHint("run `codex login` to sign in again")
	}
	if rr.TokenType != "" && !strings.EqualFold(rr.TokenType, "Bearer") {
		return errs.New(errs.AuthRefreshFailed, "the token endpoint returned an unexpected token type")
	}
	newRefresh := t.RefreshToken
	if rr.RefreshToken != "" {
		newRefresh = rr.RefreshToken
	}
	newID := t.IDToken
	if rr.IDToken != "" {
		newID = rr.IDToken
	}
	entry := CacheEntry{
		AccessToken:  rr.AccessToken,
		RefreshToken: newRefresh,
		IDToken:      newID,
		AccountID:    t.AccountID,
		UpdatedAt:    c.now().UTC().Format(time.RFC3339),
	}
	if exp := DecodeJWT(rr.AccessToken); exp != nil {
		if v, ok := exp["exp"].(float64); ok {
			entry.ExpiresAt = time.Unix(int64(v), 0).UTC().Format(time.RFC3339)
		}
	}
	cache := readCache(c.CachePath)
	cache[cacheKey(t.RefreshToken)] = entry
	if newRefresh != t.RefreshToken {
		cache[cacheKey(newRefresh)] = entry
	}
	writeCache(c.CachePath, cache)
	return nil
}
