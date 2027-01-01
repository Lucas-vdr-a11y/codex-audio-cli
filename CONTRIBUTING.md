# Contributing

## Ground rules

- Go 1.24+, standard library only. A new third-party dependency needs a strong reason: the product is a single static binary and the dependency surface is deliberately empty.
- Contract-first. The command tree in `internal/spec/spec.go` is the source of truth for flags, enums, defaults and output schemas. If a command changes, change `internal/spec` (and `internal/spec/schemas.go` for data shapes), then the contract doc `docs/cli-contract.md`. Help text and `capabilities --json` are generated from the spec and must never be hand-edited.
- Never fake a result. A command that is not backed by the real service returns `not_implemented` (exit 3) with a hint. No placeholder ids, URLs, audio or success envelopes.
- The real service only. No OpenAI API key, no external audio providers, no dependency on a running Codex agent/session.

## Secrets and privacy

- Never print, log, commit or include in error `details`: contents of `auth.json`, bearer/access tokens, refresh tokens, cookies, `Authorization` headers, API keys.
- Tests must not depend on credentials on disk. Binaries/tests that touch the real service are opt-in via an environment gate (e.g. `CODEX_AUDIO_LIVE=1`) and are never run in CI.
- Generated audio, `auth.json`, binaries and coverage files are gitignored — keep them out of commits. Scratch goes in a temp dir, not the repo.

## Error model

Every failure returns `*errs.Error` from `internal/errs`:

```go
return errs.New(errs.NotFound, "generation <id> does not exist").WithHint("run `codex-audio sound history --json` to list ids")
```

- `internal/protocol` is the only place that translates HTTP status codes into error codes.
- `message` is one factual sentence; `hint` is an actionable next step; `retryable` is true only when an unchanged retry can succeed; `details` holds small context (ids, status, field name) and never headers or secrets.
- Usage errors always carry a hint (the dispatcher adds a default if a handler forgets).

## Adding or changing a command

1. Add/edit the node in `internal/spec/spec.go` with a `Summary`, `Description`, typed `Flags` (`bool|string|int|float|duration|path|enum|string_array`) and `Args`. Mark side effects (`Network`, `Mutates`, `WritesFiles`) honestly.
2. Reference an existing schema in `internal/spec/schemas.go` or add a new one, and set `Output`.
3. Implement the handler and register it in `internal/cli` dispatch (`case spec.HandlerX`), returning `data` for the success envelope and a human text renderer.
4. Add tests in `internal/cli` (help output, JSON envelope, error paths) and `internal/spec` (tree integrity covers uniqueness, enum defaults, schema presence automatically).
5. Update `docs/cli-contract.md` if the user-facing contract changed.

## Style

- `gofmt`, `go vet`, `go test ./...` must pass (`make lint test`).
- Follow the surrounding code: small files, no inline narration comments, errors as values.
- Keep human output calm and short; put the machine-readable truth in JSON.
- Flag parsing is driven by `internal/spec`: a new flag needs no parser change.

## Commits and pull requests

- Short imperative subject lines (`sound: add generate handler`), body explains behaviour and the contract impact.
- One logical change per PR; CI must be green on all three OSes.
- Describe the JSON envelope (or error) a caller sees after the change, not just the code.
