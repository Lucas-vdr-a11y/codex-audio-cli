// Package mcp is a small streamable-HTTP MCP client for the ChatGPT-hosted
// apps endpoint that serves the Sound tools. It speaks JSON-RPC 2.0 over POST
// and accepts either plain JSON or server-sent-event responses.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
)

const (
	// DefaultProtocolVersion is announced on every request.
	DefaultProtocolVersion = "2025-06-18"
	// ClientName identifies this client in initialize.
	ClientName = "codex-audio-cli"
	// maxResponseBytes bounds one JSON-RPC response.
	maxResponseBytes = 64 << 20
)

// TokenProvider yields the bearer token and account id for backend requests.
type TokenProvider interface {
	Token(ctx context.Context) (accessToken, accountID string, err error)
	Refresh(ctx context.Context) error
}

// Client talks to one MCP endpoint.
type Client struct {
	Endpoint        string
	Tokens          TokenProvider
	HTTP            *http.Client
	ProtocolVersion string
	UserAgent       string

	mu          sync.Mutex
	sessionID   string
	initialized bool
	nextID      int64
}

// New builds a client for the given MCP endpoint URL.
func New(endpoint string, tokens TokenProvider, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Minute}
	}
	return &Client{Endpoint: endpoint, Tokens: tokens, HTTP: httpClient, ProtocolVersion: DefaultProtocolVersion}
}

func (c *Client) id() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	return c.nextID
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int64 `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

// Do sends one JSON-RPC request and returns its result. A 401 triggers one
// token refresh and one retry.
func (c *Client) Do(ctx context.Context, method string, params any) (json.RawMessage, error) {
	res, err := c.do(ctx, method, params, true)
	if err == nil {
		return res, nil
	}
	if se, ok := err.(*errs.Error); ok && se.Details != nil && se.Details["http_status"] == http.StatusUnauthorized {
		if rerr := c.Tokens.Refresh(ctx); rerr != nil {
			return nil, rerr
		}
		return c.do(ctx, method, params, true)
	}
	return nil, err
}

// Notify sends a JSON-RPC notification (no id, no response expected).
func (c *Client) Notify(ctx context.Context, method string, params any) error {
	_, err := c.do(ctx, method, params, false)
	return err
}

func (c *Client) do(ctx context.Context, method string, params any, wantResult bool) (json.RawMessage, error) {
	req := rpcRequest{JSONRPC: "2.0", Method: method, Params: params}
	if wantResult {
		id := c.id()
		req.ID = &id
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, errs.Wrap(errs.Internal, "cannot encode the MCP request", err)
	}
	raw, status, header, err := c.post(ctx, body)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		return nil, errs.New(errs.AuthInvalid, "the Sound service rejected the access token").
			WithHint("run `codex login` to sign in again").
			WithDetails(map[string]any{"http_status": status})
	}
	if status < 200 || status >= 300 {
		return nil, mapHTTPError(status, raw)
	}
	if sid := header.Get("Mcp-Session-Id"); sid != "" {
		c.mu.Lock()
		c.sessionID = sid
		c.mu.Unlock()
	}
	if !wantResult {
		return nil, nil
	}
	msgs, perr := parseMessages(raw, header.Get("Content-Type"))
	if perr != nil {
		return nil, perr
	}
	if len(msgs) == 0 {
		return nil, errs.New(errs.Protocol, "the Sound service returned an empty MCP response").
			WithDetails(map[string]any{"method": method})
	}
	var chosen *rpcResponse
	for i := range msgs {
		if msgs[i].Error != nil {
			return nil, mapRPCError(msgs[i].Error, method)
		}
		if len(msgs[i].Result) > 0 {
			chosen = &msgs[i]
		}
	}
	if chosen == nil {
		return nil, errs.New(errs.Protocol, "the Sound service returned no result for the MCP request").
			WithDetails(map[string]any{"method": method})
	}
	return chosen.Result, nil
}

func (c *Client) post(ctx context.Context, body []byte) ([]byte, int, http.Header, error) {
	token, accountID, err := c.Tokens.Token(ctx)
	if err != nil {
		return nil, 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, nil, errs.Wrap(errs.Internal, "cannot build the MCP request", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if accountID != "" {
		req.Header.Set("chatgpt-account-id", accountID)
	}
	req.Header.Set("originator", "codex_cli_rs")
	req.Header.Set("User-Agent", UserAgentOrDefault(c.UserAgent))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("X-OpenAI-Product-Sku", "codex")
	if c.ProtocolVersion != "" {
		req.Header.Set("MCP-Protocol-Version", c.ProtocolVersion)
	}
	c.mu.Lock()
	sid := c.sessionID
	c.mu.Unlock()
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			if ctxErr == context.DeadlineExceeded {
				return nil, 0, nil, errs.Wrap(errs.Timeout, "the Sound service did not answer before the timeout", ctxErr)
			}
			return nil, 0, nil, errs.Wrap(errs.Interrupted, "the request was interrupted", ctxErr)
		}
		return nil, 0, nil, errs.Wrap(errs.Network, "cannot reach the Sound service", err)
	}
	defer resp.Body.Close()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if rerr != nil {
		if ctxErr := ctx.Err(); ctxErr == context.DeadlineExceeded {
			return nil, 0, nil, errs.Wrap(errs.Timeout, "the Sound service did not finish answering before the timeout", ctxErr)
		}
		return nil, 0, nil, errs.Wrap(errs.Network, "the connection to the Sound service broke while reading the response", rerr)
	}
	if len(raw) > maxResponseBytes {
		return nil, 0, nil, errs.New(errs.Protocol, "the Sound service response exceeded the size limit")
	}
	return raw, resp.StatusCode, resp.Header, nil
}

// UserAgentOrDefault returns a Codex-shaped user agent.
func UserAgentOrDefault(v string) string {
	if v != "" {
		return v
	}
	return "codex_cli_rs/0.179.0 (Mac OS 15.6.0; arm64) codex-audio-cli"
}

func parseMessages(raw []byte, contentType string) ([]rpcResponse, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") || bytes.HasPrefix(trimmed, []byte("event:")) || bytes.HasPrefix(trimmed, []byte("data:")) {
		return parseSSE(trimmed)
	}
	var one rpcResponse
	if err := json.Unmarshal(trimmed, &one); err == nil && (len(one.Result) > 0 || one.Error != nil) {
		return []rpcResponse{one}, nil
	}
	var batch []rpcResponse
	if err := json.Unmarshal(trimmed, &batch); err == nil && len(batch) > 0 {
		return batch, nil
	}
	return nil, errs.New(errs.Protocol, "the Sound service returned a response that is not valid MCP JSON-RPC").
		WithDetails(map[string]any{"content_type": contentType})
}

func parseSSE(raw []byte) ([]rpcResponse, error) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), maxResponseBytes)
	var out []rpcResponse
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var one rpcResponse
		if err := json.Unmarshal([]byte(payload), &one); err == nil {
			out = append(out, one)
			continue
		}
		var batch []rpcResponse
		if err := json.Unmarshal([]byte(payload), &batch); err == nil {
			out = append(out, batch...)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, errs.Wrap(errs.Protocol, "cannot parse the streaming response from the Sound service", err)
	}
	return out, nil
}

func mapHTTPError(status int, body []byte) *errs.Error {
	snippet := bodySnippet(body)
	switch status {
	case http.StatusForbidden:
		return errs.New(errs.PermissionDenied, "the Sound service refused the request (HTTP 403)").
			WithHint("check that your ChatGPT plan and workspace allow Sound").
			WithDetails(map[string]any{"http_status": status, "body": snippet})
	case http.StatusNotFound:
		return errs.New(errs.NotFound, "the Sound endpoint returned HTTP 404").
			WithDetails(map[string]any{"http_status": status, "body": snippet})
	case http.StatusTooManyRequests:
		return errs.New(errs.RateLimited, "the Sound service is rate limiting requests (HTTP 429)").
			WithHint("wait before retrying; do not submit the same generation again immediately").
			WithDetails(map[string]any{"http_status": status})
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return errs.New(errs.Protocol, fmt.Sprintf("the Sound service rejected the MCP request (HTTP %d)", status)).
			WithDetails(map[string]any{"http_status": status, "body": snippet})
	}
	if status >= 500 {
		return errs.New(errs.Service, fmt.Sprintf("the Sound service failed (HTTP %d)", status)).
			WithDetails(map[string]any{"http_status": status, "body": snippet})
	}
	return errs.New(errs.Protocol, fmt.Sprintf("the Sound service returned unexpected HTTP %d", status)).
		WithDetails(map[string]any{"http_status": status, "body": snippet})
}

func mapRPCError(e *rpcError, method string) *errs.Error {
	return errs.New(errs.Protocol, fmt.Sprintf("the Sound service reported an MCP error for %s: %s", method, oneLine(e.Message))).
		WithDetails(map[string]any{"rpc_code": e.Code, "method": method})
}

func bodySnippet(body []byte) string {
	s := strings.TrimSpace(string(body))
	if len(s) > 400 {
		s = s[:400] + "…"
	}
	return oneLine(s)
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

// Initialize performs the standard MCP handshake. The live ChatGPT endpoint
// answers requests without it, but it is available when a deployment requires
// a session.
func (c *Client) Initialize(ctx context.Context) error {
	c.mu.Lock()
	if c.initialized {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()
	params := map[string]any{
		"protocolVersion": c.ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": ClientName, "version": "0.1.0"},
	}
	if _, err := c.Do(ctx, "initialize", params); err != nil {
		return err
	}
	if err := c.Notify(ctx, "notifications/initialized", map[string]any{}); err != nil {
		return err
	}
	c.mu.Lock()
	c.initialized = true
	c.mu.Unlock()
	return nil
}

// Tool is one entry of tools/list.
type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// ToolsList returns the tools published by the MCP server.
func (c *Client) ToolsList(ctx context.Context) ([]Tool, error) {
	res, err := c.Do(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, errs.Wrap(errs.Protocol, "the Sound service returned an unexpected tools/list result", err)
	}
	return out.Tools, nil
}

// ContentBlock is one item of a tools/call result.
type ContentBlock struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	Data     string         `json:"data,omitempty"`
	URI      string         `json:"uri,omitempty"`
	Name     string         `json:"name,omitempty"`
	MimeType string         `json:"mimeType,omitempty"`
	Size     int64          `json:"size,omitempty"`
	Meta     map[string]any `json:"_meta,omitempty"`
}

// DownloadURL returns the signed download URL attached to a resource_link.
func (b ContentBlock) DownloadURL() string {
	if b.Meta == nil {
		return ""
	}
	if v, ok := b.Meta["openai/downloadUrl"].(string); ok {
		return v
	}
	return ""
}

// CallResult is the result of tools/call.
type CallResult struct {
	Content           []ContentBlock `json:"content"`
	StructuredContent map[string]any `json:"structuredContent"`
	IsError           bool           `json:"isError"`
	Meta              map[string]any `json:"_meta"`
}

// Text concatenates the text blocks of the result.
func (r *CallResult) Text() string {
	var parts []string
	for _, b := range r.Content {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, strings.TrimSpace(b.Text))
		}
	}
	return strings.Join(parts, "\n")
}

// SheepError is the structured error the hosted apps gateway attaches.
type SheepError struct {
	Category       string `json:"category"`
	Message        string `json:"message"`
	Retryable      bool   `json:"retryable"`
	Code           string `json:"code"`
	UpstreamStatus int    `json:"upstream_status"`
}

// SheepError extracts the gateway error from a tool result, if any.
func (r *CallResult) SheepError() *SheepError {
	if r.Meta == nil {
		return nil
	}
	raw, ok := r.Meta["openai/sheep_error"]
	if !ok {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var se SheepError
	if err := json.Unmarshal(b, &se); err != nil {
		return nil
	}
	return &se
}

// ToolsCall invokes one MCP tool.
func (c *Client) ToolsCall(ctx context.Context, name string, arguments map[string]any) (*CallResult, error) {
	if arguments == nil {
		arguments = map[string]any{}
	}
	params := map[string]any{
		"name":      name,
		"arguments": arguments,
	}
	res, err := c.Do(ctx, "tools/call", params)
	if err != nil {
		return nil, err
	}
	var out CallResult
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, errs.Wrap(errs.Protocol, fmt.Sprintf("the Sound service returned an unexpected %s result", name), err)
	}
	return &out, nil
}
