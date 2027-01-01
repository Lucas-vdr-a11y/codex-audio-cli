# codex-audio CLI contract

Status: **canonical, v0.1 (skeleton landed 2027-01-01, thread CODE-6)**
Repo: `~/Projecten/codex-audio-cli` (branch `main`). A byte-identical copy of this file lives at `docs/cli-contract.md` in the repo.
Source of truth in code: `internal/spec/spec.go` (command tree, flags), `internal/spec/schemas.go` (output schemas, config, auth model), `internal/errs/errs.go` (error codes + exit codes). Help text and `capabilities --json` are generated from those, so a change to the contract is a change to `internal/spec`, never to prose alone.

Wave 2 threads build against this document. Where this document says "pinned in `specs/protocol.md`", the discovery threads own that value: this contract deliberately does **not** invent endpoint paths, headers, request fields or response fields.

---

## 1. What exists in this build

| Command | Status |
|---|---|
| `codex-audio --help`, `<cmd> --help`, `--version`, `version` | implemented |
| `codex-audio capabilities [--json] [--command <path>]` | implemented |
| everything else (`auth status`, `sound *`, `voices *`, `sections`, `transcript`, `usage`) | **contract-only**: argument parsing and validation work, then the command returns `not_implemented` (exit 3). Never fakes success. |

---

## 2. Implementation decisions

### Language: Go (stdlib only, no third-party modules)

- **Single static binary per platform.** `CGO_ENABLED=0 go build` gives one file for macOS, Linux and Windows (`amd64`/`arm64`) with no runtime, no `node_modules`, no package manager. Agents can drop it on `PATH` and call it; that is the primary consumer.
- **Distribution story is trivial.** Cross-compiling the whole matrix is one `make dist`, no bundler/toolchain per target.
- **Node/TS rejected** because it needs a runtime on the user's machine or a bundler step per OS, and a `sea`/`pkg` single binary is larger and less predictable than Go's.
- **Zero dependencies** keeps the supply chain empty, makes `go build` work offline, and avoids version churn in a repo that will be published. The CLI grammar here (nested subcommands, typed flags, enums) is small enough that a ~250-line spec-driven parser beats pulling in cobra.
- Go version floor: **1.24** (`go.mod`); CI tracks `stable`; dev machine has 1.26, project cloud image has 1.27.

### Repository layout

```
cmd/codex-audio/main.go        tiny entrypoint: os.Exit(cli.Run(os.Args[1:], stdout, stderr))
internal/spec/                 the contract as data: command tree, flags, output schemas, config model, auth model
internal/cli/                  parser, help renderer, capabilities builder, envelope writer, dispatch
internal/errs/                 structured error type, error codes, exit-code table
internal/version/              version/commit/date vars set via -ldflags
.github/workflows/ci.yml       matrix: ubuntu-latest, macos-latest, windows-latest
Makefile                       build, install, test, test-race, cover, vet, fmt, fmt-check, lint, smoke, dist, clean, help
docs/cli-contract.md           copy of this contract for the public repo
```

Planned Wave 2 seams (each is a package nobody else touches, so parallel threads do not collide):

```
internal/config/     flag > env > config.json > default resolution, ~/.config/codex-audio/{config,state}.json
internal/auth/       read ~/.codex/auth.json, token expiry, refresh, redaction helpers
internal/protocol/   HTTP client for the Sound backend: request/response mapping, polling, retries (endpoints from specs/protocol.md)
internal/sound/      generate/continue/status/get/download/history handlers over internal/protocol
internal/voices/     design/list/get/preview/save/search handlers
internal/output/     writing JSON envelope vs human text, download file naming
internal/cli/        add handlers here; the spec tree stays the gate for flags and validation
```

### Build, lint, test

- Build: `make build` → `bin/codex-audio` (ldflags inject version, commit, date). Plain `go build ./cmd/codex-audio` also works.
- Cross-compile: `make dist` → `dist/codex-audio_{darwin,linux,windows}_{amd64,arm64}`.
- Lint gate: `make lint` = `gofmt -l` must be empty + `go vet ./...`. No golangci-lint dependency pinned in v0.1; if one is added it goes in `Makefile` and CI only.
- Tests: `go test ./...` (`make test`, `make test-race`, `make cover`). Tests are hermetic: no network, no credentials. Real-service tests must be opt-in (env gate such as `CODEX_AUDIO_LIVE=1`) and never read or print secrets.
- CI: `.github/workflows/ci.yml` on `ubuntu-latest`, `macos-latest`, `windows-latest`: tidy check, gofmt check, vet, test, build, contract smoke (`--version`, `--help`, `capabilities --json`, `sound generate --help`, `auth status --json` must exit 3), and cross-compile all six targets on Linux.

---

## 3. Invocation model

```
codex-audio <command> [subcommand ...] [flags]
codex-audio --help | --version
```

- Global flags may appear anywhere. Command flags must follow their command name.
- `--flag value` and `--flag=value` both work; short flags `-p value`, `-p=value` for flags that declare one. Combined shorts (`-pq`) are not supported.
- A flag value that starts with `-` must be attached with `=` (`--prompt=-5 seconds`).
- No interactive prompts, ever. No TTY detection. No progress spinners when `--json` or `--quiet` is set.
- `codex-audio` with no arguments, or a group with no subcommand, prints help and exits 0.
- Unknown command/flag, missing value, missing required flag/arg, bad enum, unparsable number/duration, or bad `--set` → `usage_error` (exit 2) with a hint.
- `sound generate` additionally requires exactly one of `--prompt` / `--prompt-file` (usage_error otherwise).
- `sound generate --type` is required and must be one of `music|sfx|ambience|speech`.

### Global flags

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--json` | bool | false | Emit one JSON envelope on stdout for success **and** failure; stderr stays empty. |
| `-q`, `--quiet` | bool | false | Suppress human-readable progress/success text. Errors and the JSON envelope are still printed. |
| `--out <path>` | path | cwd | Where produced files go (file or directory, per command). |
| `--auth-file <path>` | path | `~/.codex/auth.json` | Codex credentials file to read (read-only). |
| `--api-base <url>` | string | pinned in `specs/protocol.md` | Override the backend base URL. Never echoed in output. |
| `--timeout <duration>` | duration | `10m` | Wall-clock budget for the whole command, including polling. Go duration syntax. |
| `--version` | bool | false | Print version and exit 0. |
| `-h`, `--help` | bool | false | Help for the current command, exit 0. |

---

## 4. Config and environment resolution

Highest precedence first:

1. command-line flag
2. environment variable
3. config file key in `~/.config/codex-audio/config.json` (or `$CODEX_AUDIO_HOME/config.json`)
4. built-in default

| Env var | Purpose |
|---|---|
| `CODEX_AUDIO_HOME` | Directory for `config.json`, `state.json` and `generations.json`. Default `~/.config/codex-audio`. |
| `CODEX_AUDIO_AUTH_FILE` | Path to Codex `auth.json`. |
| `CODEX_AUDIO_API_BASE` | Backend base URL. |
| `CODEX_AUDIO_TIMEOUT` | Default timeout, e.g. `10m`. |
| `CODEX_AUDIO_OUT` | Default output directory. |
| `CODEX_AUDIO_JSON` | `1`/`true` behaves like `--json` (also honoured when argument parsing fails). |
| `NO_COLOR` | Standard; disables ANSI styling. |

Config file keys: `auth_file`, `api_base`, `timeout`, `out`, `json`, `quiet`. Unknown keys are rejected with `usage_error` so typos surface immediately. `state.json` holds only locally saved custom voices (name → voice id) and small CLI state; it is written only by `voices save` and `voices design --save`. `generations.json` holds the metadata of generations created through this CLI so `sound get` returns the full record; it is written only by `sound generate`, `sound continue` and `voices preview`.

Live precedence implementation belongs to `internal/config` in Wave 2; the skeleton publishes the model through `capabilities --json` (`config`).

---

## 5. Command tree

Every command below is real in the parser today. Status = `planned` means the handler returns `not_implemented` until Wave 2 wires it.

### `auth status` → `AuthStatus`

Reads the auth file, reports presence/validity, account/plan metadata when available, token expiry. **Never prints token, refresh token, cookie or API-key values** — only booleans and timestamps.

### `sound generate` → `SoundGeneration` (network, mutating, writes files)

| Flag | Type | Notes |
|---|---|---|
| `--type` | enum `music|sfx|ambience|speech` | **required** |
| `-p, --prompt` | string | required unless `--prompt-file` |
| `--prompt-file` | path | mutually exclusive with `--prompt` |
| `--duration` | float (seconds) | range pinned in `specs/protocol.md` |
| `--format` | string | accepted values pinned in `specs/protocol.md` |
| `--voice` | string | service voice id or locally saved voice name (`speech`) |
| `--instrumental` | bool | `music` only |
| `--language` | string | BCP-47 hint |
| `--seed` | int | if the service supports it |
| `--no-wait` | bool | return the id immediately instead of polling |
| `--no-download` | bool | metadata only |
| `--force` | bool | overwrite existing `--out` file |
| `--set key=value` | repeatable | raw provider parameter override |

### `sound continue` (alias `sound extend`) `<id>` → `SoundGeneration` (network, mutating, writes files)

Flags: `-p/--prompt` (optional extra direction), `--duration`, `--from-seconds`, `--format`, `--no-wait`, `--no-download`, `--force`, `--set`. Result has `parent_id` set to the source id.

### `sound status <id>` → `JobStatus` (network)

No flags. `{id, status, progress?, error?}`.

### `sound get <id>` → `SoundGeneration` (network)

No flags. Merges the live service receipt with the metadata persisted at creation time (`type`, `prompt`, `voice`, `params`, `parent_id`). For ids this CLI did not create, fields the service does not report are omitted.

### `sound download <id>` → `DownloadResult` (network, writes files)

Flags: `--force`. Writes to `--out` (file or directory; default cwd, name derived from id + format).

### `sound history` (alias `sound search`) → `HistoryPage` (network)

Flags: `--query`, `--type` (enum, optional filter), `--status`, `--limit` (default 20), `--cursor`. Items are reduced listing records (`GenerationSummary`: `id`, `status`, `prompt?`, `created_at?`); use `sound get <id>` for the full record.

### `voices design` → `VoiceDesign` (network, mutating)

Flags: `-p/--prompt` (**required**), `--name`, `--sample-text`, `--save`, `--set`.

### `voices list` → `VoiceList` (network)

Flags: `--limit` (50), `--cursor`, `--source` (`all|service|custom`).

### `voices get <id>` → `Voice` (network)

No flags. One voice's metadata, including `source` (`service` or `custom`).

### `voices preview <id>` → `DownloadResult` (network, mutating, writes files)

Flags: `--text`, `--format`, `--force`.

### `voices save <id>` → `VoiceSaveResult` (local, no network)

Flags: `--name` (**required**), `--force`.

### `voices search` → `VoiceList` (network)

Flags: `--query` (**required**), `--limit` (20), `--cursor`.

### `sections <id>` → `Sections` (network)

Structural breakdown (label + start/end seconds). No flags.

### `transcript <id>` → `Transcript` (network)

Flags: `--words` (word-level timing when the service provides it).

### `usage` → `UsageReport` (network)

### `version` → `VersionInfo`, `capabilities` → `Capabilities`

`capabilities` flags: `--command <path>` (restrict to one command path and its children).

---

## 6. JSON output envelope

With `--json`, stdout contains **exactly one** JSON document and stderr is empty — for successes and failures alike. Exit code is authoritative and equals `meta.exit_code`; `ok` is never `true` on a non-zero exit.

Success:

```json
{
  "ok": true,
  "command": "sound.generate",
  "data": { "...": "per the command's output schema" },
  "meta": {
    "cli_version": "0.1.0-dev",
    "elapsed_ms": 1234,
    "exit_code": 0,
    "warnings": ["optional"]
  }
}
```

Failure:

```json
{
  "ok": false,
  "command": "auth.status",
  "error": {
    "code": "not_implemented",
    "message": "`codex-audio auth status` is not implemented yet",
    "hint": "this command is defined in the CLI contract but the Sound backend is not wired up in this build; see `codex-audio capabilities --json` for its schema",
    "retryable": false,
    "details": { "command": "auth.status", "status": "planned", "spec": "specs/cli-contract.md" }
  },
  "meta": { "cli_version": "0.1.0-dev", "elapsed_ms": 0, "exit_code": 3 }
}
```

- `command` is the canonical dotted path (`sound.generate`, `voices.design`, `auth.status`, `capabilities`, `version`); it is the best reconstruction from the raw argv even when parsing failed.
- `data` is always present on success (an empty object for commands with no payload).
- `error` is always present on failure; `hint` and `details` are optional, `retryable` is always present.
- Human (non-JSON) mode: success text to stdout, `error: <code>: <message>` plus `hint: <hint>` to stderr on failure. Never parse human mode; use `--json`.

---

## 7. Exit-code table

| Code | Name | Meaning | Error codes |
|---|---|---|---|
| 0 | ok | success | — |
| 1 | internal_error | bug in the CLI | `internal_error` |
| 2 | usage | bad command line | `usage_error` |
| 3 | not_implemented | contract-only command | `not_implemented` |
| 4 | auth | no usable Codex credentials | `auth_missing`, `auth_expired`, `auth_invalid`, `auth_refresh_failed` |
| 5 | permission_denied | valid credentials, feature not allowed (HTTP 403) | `permission_denied` |
| 6 | not_found | unknown generation/voice/resource (HTTP 404) | `not_found` |
| 7 | rate_limited | throttled or out of allowance (HTTP 429) | `rate_limited` |
| 8 | network | transport failure or timeout | `network_error`, `timeout` |
| 9 | service | backend failure (5xx) or the generation failed | `service_error`, `generation_failed` |
| 10 | protocol | response did not match the known shape (service changed) | `protocol_error` |
| 11 | conflict | state conflict (job not finished, file exists without `--force`) | `conflict` |
| 130 | interrupted | SIGINT/SIGTERM | `interrupted` |

---

## 8. Error model

```
error = { code, message, hint?, retryable, details? }
```

- `code`: one of the strings in the table above; stable, machine-parsed.
- `message`: one factual sentence, no secrets, no stack traces.
- `hint`: concrete next step (a command to run, a flag to add), optional but present on every `usage_error`.
- `retryable`: `true` only when re-running the identical command can succeed without changing anything: `rate_limited`, `network_error`, `timeout`, `service_error`, `auth_expired`, `auth_refresh_failed`. `false` for usage, not_implemented, permission, not_found, conflict, protocol, generation_failed, auth_missing, auth_invalid, internal.
- `details`: small JSON object with context (ids, HTTP status, field name, command path) — never headers, tokens, cookies or full request bodies.

Rule for Wave 2: the protocol layer maps HTTP status to the code above in exactly one place (`internal/protocol`), and every handler returns `*errs.Error`. Never `fmt.Errorf` to the user.

---

## 9. Output schemas

Full JSON Schema fragments for every schema are in `capabilities --json` → `output_schemas` (and `internal/spec/schemas.go`). Summary:

| Schema | Required fields |
|---|---|
| `VersionInfo` | `version` (+ `commit`, `build_date`, `go_version`, `os`, `arch`) |
| `Capabilities` | `schema_version` (currently `"1.0"`), `cli`, `commands` (+ `global_flags`, `envelopes`, `exit_codes`, `error_codes`, `config`, `auth`, `output_schemas`) |
| `AuthStatus` | `authenticated`, `auth_file` (+ `auth_file_exists`, `account{email,plan,account_id}`, `token_present`, `expires_at`, `expired`, `refreshable`, `can_generate`) |
| `SoundGeneration` | `id`, `status` (+ `type` when known, `prompt`, `parent_id`, `created_at`, `completed_at`, `duration_seconds`, `format`, `voice`, `instrumental`, `language`, `seed`, `params`, `files[]`, `error`) |
| `GenerationSummary` | `id`, `status` (+ `prompt`, `created_at`) — one reduced listing item of `sound history` |
| `JobStatus` | `id`, `status` (+ `progress`, `error`) |
| `DownloadResult` | `path`, `bytes` (+ `id`, `format`, `duration_seconds`, `overwritten`) |
| `HistoryPage` | `items[]` (`GenerationSummary`), `next_cursor` (+ `total`) |
| `Voice` | `id`, `name` (+ `source` service/custom, `description`, `tags`, `created_at`) |
| `VoiceList` | `items[]` (+ `next_cursor`) |
| `VoiceDesign` | `status` (+ `id`, `name`, `description`, `voice_id`, `saved`) |
| `VoiceSaveResult` | `name`, `voice_id` (+ `saved_at`, `replaced`) |
| `Sections` | `id`, `sections[]` (`index`, `start_seconds`, `end_seconds`, `label?`, `summary?`) |
| `Transcript` | `id`, `segments[]` (`start_seconds`, `end_seconds`, `text`, `speaker?`, `words[]?`), `text` |
| `UsageReport` | `{}` (+ `plan`, `window{start,end}`, `usage{}`, `limits{}`) |

`status` is normalized to `queued | running | succeeded | failed | cancelled`; if the service uses different words, the mapping is pinned in `specs/protocol.md` and applied in `internal/protocol`.

---

## 10. Auth model and credential rules

- Source: `~/.codex/auth.json` — Codex's own login store (ChatGPT Pro 10x). No OpenAI API key, no env-var key, no external provider.
- Override: `--auth-file` > `CODEX_AUDIO_AUTH_FILE` > config `auth_file`.
- Read-only for this CLI: never rewrite the user's auth file unless `specs/protocol.md` defines a refresh that Codex itself also accepts; if refresh is implemented it writes only through the auth layer and reports `auth_refresh_failed` on failure.
- **Never** print, log, store, or include in error `details`: access token, refresh token, id token, API key, cookies, Authorization headers. `auth status` reports booleans and expiry timestamps only.
- The CLI must not require a running Codex agent or session; the final binary only needs the auth file (and network).
- Failure codes: `auth_missing` (no file / no token), `auth_expired` (expired, unrecoverable without refresh), `auth_invalid` (malformed file or service rejected the token), `auth_refresh_failed`. All exit 4.

---

## 11. What the discovery threads must pin (`specs/protocol.md`)

These are intentionally **not** in this contract and must not be hard-coded before discovery lands:

- Base URL + paths for create/status/result/history/voices/usage, HTTP method and body shape.
- Auth header format and any required client headers (User-Agent, originator, session ids, etc.).
- Accepted values for `--format`, `--duration` range, `--seed` support, `--voice` id format, language field name.
- Mapping from service status strings to `queued|running|succeeded|failed|cancelled`.
- Response fields for sections, transcript, usage, voices, and the history pagination shape.
- `--set` behaviour: which raw keys are forwarded verbatim vs rejected.
- Whether result audio is a URL (download separately) or inline bytes/base64 → drives `sound download` and file naming.
- Rate-limit/quota semantics and what `usage` actually reports.

Until those land, handlers return `not_implemented`. No handler may fabricate ids, URLs, statuses or files.

---

## 12. Machine-discovery contract

An agent that knows only `codex-audio` on `PATH` can discover everything:

1. `codex-audio --help` — command list, global flags, exit codes.
2. `codex-audio <path> --help` — usage line, args, flags with types/enums/defaults/required, output schema name, network/mutation/file side effects, aliases.
3. `codex-audio capabilities --json` — the whole contract in one JSON document: `schema_version`, `cli`, `global_flags`, `commands[]` (path, kind, status, summary, description, aliases, args, flags, subcommands, output, example, network, mutates, writes_files), `envelopes` (success/error shapes + notes), `exit_codes`, `error_codes{code:{exit_code,retryable,message}}`, `config`, `auth`, `output_schemas`.
4. `codex-audio capabilities --json --command "sound generate"` — narrow to one path.
5. `codex-audio version --json` — machine-readable version/commit/build.

Guarantees for discovery:

- `path` in `capabilities` equals the tokens you type (`sound generate`), and `command` in envelopes equals the dotted form (`sound.generate`).
- Every flag's `type` is one of `bool|string|int|float|duration|path|enum|string_array`; `enum` flags always list `enum`.
- Every command's `output` exists in `output_schemas`; `status` is `implemented|group|planned`; planned commands exit 3.
- `schema_version` is bumped on any breaking change to the capabilities JSON; additive changes keep `1.0`.

---

## 13. Compatibility and versioning

- CLI version follows SemVer (`0.1.0-dev` until first tagged release).
- Adding commands/flags is additive; removing or renaming a command/flag, changing an envelope field's type, changing an error code's meaning, or changing exit codes is breaking and bumps `schema_version` and the CLI major/minor accordingly.
- Output schema field names (`id`, `status`, `prompt`, …) are the stable contract; wire names live in `specs/protocol.md`.
