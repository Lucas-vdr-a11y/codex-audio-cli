// Package errs defines the structured error model every codex-audio command
// returns. The same codes and exit codes are published by
// `codex-audio capabilities --json` and in specs/cli-contract.md.
package errs

import "fmt"

// Code is a stable machine-readable error identifier.
type Code string

const (
	Internal          Code = "internal_error"
	Usage             Code = "usage_error"
	NotImplemented    Code = "not_implemented"
	AuthMissing       Code = "auth_missing"
	AuthExpired       Code = "auth_expired"
	AuthInvalid       Code = "auth_invalid"
	AuthRefreshFailed Code = "auth_refresh_failed"
	PermissionDenied  Code = "permission_denied"
	NotFound          Code = "not_found"
	RateLimited       Code = "rate_limited"
	Network           Code = "network_error"
	Timeout           Code = "timeout"
	Service           Code = "service_error"
	GenerationFailed  Code = "generation_failed"
	Protocol          Code = "protocol_error"
	Conflict          Code = "conflict"
	Interrupted       Code = "interrupted"
)

// Exit code table. Keep this in sync with ExitCodes() and the contract doc.
const (
	ExitOK          = 0
	ExitInternal    = 1
	ExitUsage       = 2
	ExitNotImpl     = 3
	ExitAuth        = 4
	ExitPermission  = 5
	ExitNotFound    = 6
	ExitRateLimited = 7
	ExitNetwork     = 8
	ExitService     = 9
	ExitProtocol    = 10
	ExitConflict    = 11
	ExitInterrupted = 130
)

// Error is the canonical error shape. Message is a single factual sentence,
// Hint is an actionable next step (optional), Retryable tells an agent whether
// retrying the same call can succeed without changing anything.
type Error struct {
	Code      Code           `json:"code"`
	Message   string         `json:"message"`
	Hint      string         `json:"hint,omitempty"`
	Retryable bool           `json:"retryable"`
	Details   map[string]any `json:"details,omitempty"`
	Cause     error          `json:"-"`
}

func (e *Error) Error() string {
	if e.Hint != "" {
		return fmt.Sprintf("%s: %s (hint: %s)", e.Code, e.Message, e.Hint)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

// ExitCode maps the error code to the process exit code.
func (e *Error) ExitCode() int { return ExitCode(e.Code) }

// WithHint returns the error with a hint attached.
func (e *Error) WithHint(hint string) *Error { e.Hint = hint; return e }

// WithDetails returns the error with a details map attached.
func (e *Error) WithDetails(d map[string]any) *Error { e.Details = d; return e }

// New builds an error with the retryability implied by its code.
func New(code Code, message string) *Error {
	return &Error{Code: code, Message: message, Retryable: defaultRetryable(code)}
}

// Wrap builds an error that keeps the underlying cause for logging.
func Wrap(code Code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, Retryable: defaultRetryable(code), Cause: cause}
}

func defaultRetryable(code Code) bool {
	switch code {
	case RateLimited, Network, Timeout, Service, AuthExpired, AuthRefreshFailed:
		return true
	}
	return false
}

// ExitCode maps every error code to its process exit code.
func ExitCode(code Code) int {
	switch code {
	case Usage:
		return ExitUsage
	case NotImplemented:
		return ExitNotImpl
	case AuthMissing, AuthExpired, AuthInvalid, AuthRefreshFailed:
		return ExitAuth
	case PermissionDenied:
		return ExitPermission
	case NotFound:
		return ExitNotFound
	case RateLimited:
		return ExitRateLimited
	case Network, Timeout:
		return ExitNetwork
	case Service, GenerationFailed:
		return ExitService
	case Protocol:
		return ExitProtocol
	case Conflict:
		return ExitConflict
	case Interrupted:
		return ExitInterrupted
	default:
		return ExitInternal
	}
}

// ExitCodeRow is one row of the published exit code table.
type ExitCodeRow struct {
	ExitCode int      `json:"exit_code"`
	Name     string   `json:"name"`
	Meaning  string   `json:"meaning"`
	Codes    []string `json:"codes,omitempty"`
}

// ExitCodes returns the complete, ordered exit code table.
func ExitCodes() []ExitCodeRow {
	return []ExitCodeRow{
		{ExitOK, "ok", "command succeeded", nil},
		{ExitInternal, "internal_error", "unexpected internal failure (a bug)", []string{string(Internal)}},
		{ExitUsage, "usage", "invalid command line: unknown command or flag, missing or invalid argument", []string{string(Usage)}},
		{ExitNotImpl, "not_implemented", "command is part of the contract but not wired up yet", []string{string(NotImplemented)}},
		{ExitAuth, "auth", "no usable Codex credentials (missing, expired, invalid, refresh failed)", []string{string(AuthMissing), string(AuthExpired), string(AuthInvalid), string(AuthRefreshFailed)}},
		{ExitPermission, "permission_denied", "credentials valid but the account/plan may not use this feature (HTTP 403)", []string{string(PermissionDenied)}},
		{ExitNotFound, "not_found", "generation, voice or resource does not exist", []string{string(NotFound)}},
		{ExitRateLimited, "rate_limited", "service throttled or quota exhausted (HTTP 429)", []string{string(RateLimited)}},
		{ExitNetwork, "network", "transport failure or timeout before a complete response", []string{string(Network), string(Timeout)}},
		{ExitService, "service", "backend failed to serve or the generation itself failed", []string{string(Service), string(GenerationFailed)}},
		{ExitProtocol, "protocol", "backend response did not match the known shape (service changed or unexpected payload)", []string{string(Protocol)}},
		{ExitConflict, "conflict", "request conflicts with current state (job not finished, already exists)", []string{string(Conflict)}},
		{ExitInterrupted, "interrupted", "aborted by SIGINT/SIGTERM", []string{string(Interrupted)}},
	}
}

// RetryableByCode publishes the default retryability per code.
func RetryableByCode() map[string]bool {
	all := []Code{Internal, Usage, NotImplemented, AuthMissing, AuthExpired, AuthInvalid, AuthRefreshFailed,
		PermissionDenied, NotFound, RateLimited, Network, Timeout, Service, GenerationFailed, Protocol, Conflict, Interrupted}
	out := make(map[string]bool, len(all))
	for _, c := range all {
		out[string(c)] = defaultRetryable(c)
	}
	return out
}
