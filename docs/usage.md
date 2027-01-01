# Usage guide

This is the full user guide for `codex-audio`: how to invoke it, every command and flag, the
configuration model, the JSON envelope, exit codes and worked examples. For an agent-oriented
condensed version see [../SKILL.md](../SKILL.md); for the normative CLI contract see
[cli-contract.md](cli-contract.md).

> **Implementation status.** The runtime is wired against the real Sound service:
> `sound generate/continue/status/get/download/history`, `voices design/list/get/preview/save/search`
> and `auth status` are live. `sections`, `transcript` and `usage` return `not_implemented`
> (exit 3) because the service exposes no data source for them.

---

## 1. Invocation model

```
codex-audio <command> [subcommand ...] [flags]
codex-audio --help | --version
```

- Global flags may appear anywhere (before or after the command). Command flags must follow
  their command.
- `--flag value` and `--flag=value` both work. Short flags accept `-p value` and `-p=value`.
  Combined shorts (`-pq`) are not supported.
- A value that starts with `-` must be attached with `=`: `--prompt="-5 seconds of silence"`.
- No interactive prompts and no TTY detection, ever. No progress spinners when `--json` or
  `--quiet` is set.
- `codex-audio` with no arguments, or a group with no subcommand (`codex-audio sound`), prints
  help and exits 0.
- Unknown command or flag, missing value, missing required flag or argument, a bad enum, an
  unparsable number or duration, or a bad `--set` → `usage_error` (exit 2) with a hint.
- `sound generate` requires exactly one of `--prompt` / `--prompt-file`, and `--type` must be
  one of `music | sfx | ambience | speech`.

### Global flags

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--json` | bool | false | Emit one JSON envelope on stdout for success **and** failure; stderr stays empty. |
| `-q`, `--quiet` | bool | false | Suppress human-readable progress/success text. Errors and the JSON envelope still print. |
| `--out <path>` | path | current directory | Where produced files go. An existing directory receives `<type>-<duration>s-<12hex>.wav` + `.dat`, where `<type>` is the generation's `--type` (`music`, `sfx`, `ambience` or `speech`); a path that does not exist yet is treated as a file path, so `--out ./audio` writes an extensionless file `./audio` plus `./audio.dat`. Create the folder first (`mkdir -p audio`) to get named files inside it. |
| `--auth-file <path>` | path | `~/.codex/auth.json` | Codex credentials file to read (read-only). |
| `--api-base <url>` | string | pinned default backend | Override the backend base URL. Never echoed in output. |
| `--timeout <duration>` | duration | `10m` | Wall-clock budget for the whole command, including polling. Go duration syntax. |
| `--version` | bool | — | Print version and exit 0. |
| `-h`, `--help` | bool | — | Help for the current command, exit 0. |

---

## 2. Configuration and environment

Highest precedence first:

1. command-line flag
2. environment variable
3. config file key in `~/.config/codex-audio/config.json` (or `$CODEX_AUDIO_HOME/config.json`)
4. built-in default

| Env var | Purpose |
|---|---|
| `CODEX_AUDIO_HOME` | Directory for `config.json`, `state.json` and `generations.json`. Default `~/.config/codex-audio`. |
| `CODEX_AUDIO_AUTH_FILE` | Path to the Codex `auth.json`. |
| `CODEX_AUDIO_API_BASE` | Backend base URL. |
| `CODEX_AUDIO_TIMEOUT` | Default timeout, e.g. `10m`. |
| `CODEX_AUDIO_OUT` | Default output directory. |
| `CODEX_AUDIO_JSON` | `1`/`true` behaves like `--json` (also honoured when argument parsing fails). |
| `NO_COLOR` | Standard; disables ANSI styling in human output. |

Config file keys: `auth_file`, `api_base`, `timeout`, `out`, `json`, `quiet`. Unknown keys are
rejected with `usage_error` so typos surface immediately.

Example `~/.config/codex-audio/config.json`:

```json
{
  "out": "~/Audio/codex-audio",
  "timeout": "15m",
  "json": true
}
```

`state.json` in the same directory holds only locally saved custom voices (name → voice id) and
small CLI state. It is written only by `voices save` and `voices design --save`.
`generations.json` holds the metadata (type, prompt, voice, params, parent_id) of generations
created through this CLI so `sound get <id>` can return the full `SoundGeneration`. It is written
only by `sound generate`, `sound continue` and `voices preview`, and keeps the 500 newest ids.

---

## 3. JSON output envelope

With `--json` stdout contains **exactly one** JSON document and stderr is empty, for successes
and failures alike. The exit code is authoritative and equals `meta.exit_code`; `ok` is never
`true` on a non-zero exit.

Success:

```json
{
  "ok": true,
  "command": "sound.generate",
  "data": { "id": "audiogen_0123456789abcdef0123456789abcdef", "type": "music", "status": "succeeded" },
  "meta": {
    "cli_version": "0.1.0",
    "elapsed_ms": 18420,
    "exit_code": 0,
    "warnings": []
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
  "meta": { "cli_version": "0.1.0", "elapsed_ms": 0, "exit_code": 3 }
}
```

- `command` is the canonical dotted path (`sound.generate`, `voices.design`, `auth.status`,
  `capabilities`, `version`), reconstructed from raw argv even when parsing failed.
- `data` is always present on success (an empty object for commands with no payload).
- `error` is always present on failure; `hint` and `details` are optional, `retryable` is always
  present.
- Human (non-JSON) mode writes success text to stdout and `error: <code>: <message>` plus
  `hint: <hint>` to stderr. Never parse human mode from a script; use `--json`.

### Error object

```
error = { code, message, hint?, retryable, details? }
```

- `code` — one of the stable strings in §4; safe to switch on.
- `message` — one factual sentence, no secrets, no stack traces.
- `hint` — a concrete next step; present on every `usage_error`.
- `retryable` — `true` only when re-running the identical command can succeed unchanged.
- `details` — small JSON context (ids, HTTP status, field name, command path); never headers,
  tokens, cookies or request bodies.

---

## 4. Exit codes and error codes

| Exit | Name | Meaning | Error codes |
|---|---|---|---|
| 0 | ok | success | — |
| 1 | internal_error | bug in the CLI | `internal_error` |
| 2 | usage | bad command line | `usage_error` |
| 3 | not_implemented | contract-only command in this build | `not_implemented` |
| 4 | auth | no usable Codex credentials | `auth_missing`, `auth_expired`, `auth_invalid`, `auth_refresh_failed` |
| 5 | permission_denied | valid credentials, feature not allowed (HTTP 403) | `permission_denied` |
| 6 | not_found | unknown generation/voice/resource (HTTP 404) | `not_found` |
| 7 | rate_limited | throttled or out of allowance (HTTP 429) | `rate_limited` |
| 8 | network | transport failure or timeout | `network_error`, `timeout` |
| 9 | service | backend failure (5xx) or the generation failed | `service_error`, `generation_failed` |
| 10 | protocol | response did not match the known shape (service changed) | `protocol_error` |
| 11 | conflict | state conflict (job not finished, file exists without `--force`) | `conflict` |
| 130 | interrupted | SIGINT/SIGTERM | `interrupted` |

Retryable by default: `rate_limited`, `network_error`, `timeout`, `service_error`,
`auth_expired`, `auth_refresh_failed`. All other codes are not retryable without changing
something.

---

## 5. Discovery commands

```sh
codex-audio --help                                   # commands, global flags, exit codes
codex-audio sound generate --help                    # flags, defaults, enums, output schema
codex-audio capabilities --json                      # the whole contract
codex-audio capabilities --json --command "voices"   # narrow to one path
codex-audio version --json                           # version, commit, build date, os, arch
```

`capabilities --json` returns `schema_version` (currently `1.0`), `cli`, `global_flags`,
`commands[]` (each with `path`, `kind`, `status`, `summary`, `description`, `aliases`, `args`,
`flags`, `subcommands`, `output`, `example`, `network`, `mutates`, `writes_files`),
`envelopes`, `exit_codes`, `error_codes`, `config`, `auth` and `output_schemas`. In
`commands[]`, `path` is what you type (`sound generate`); in envelopes `command` is the dotted
form (`sound.generate`). `status` is `implemented | group | planned`.

---

## 6. Commands

### 6.1 `sound generate` → `SoundGeneration`

Starts a generation, waits for it to finish (unless `--no-wait`), writes the resulting audio
under `--out` (unless `--no-download`) and returns the normalized record.

| Flag | Type | Notes |
|---|---|---|
| `--type` | enum | **required**: `music`, `sfx`, `ambience`, `speech` |
| `-p`, `--prompt` | string | text description; required unless `--prompt-file` |
| `--prompt-file` | path | read the prompt from a UTF-8 file; mutually exclusive with `--prompt` |
| `--duration` | float (s) | target duration, 0.1–180 s in 0.1 s steps |
| `--format` | string | output container; the service returns WAV (verify accepted values against the binary) |
| `--voice` | string | `speech`: voice id or locally saved voice name |
| `--instrumental` | bool | `music` only: instrumental with no vocals |
| `--language` | string | BCP-47 hint (e.g. `en`, `nl`, `en-US`) |
| `--seed` | int | 0 … 9007199254740991 |
| `--no-wait` | bool | return the id immediately instead of polling |
| `--no-download` | bool | metadata only |
| `--force` | bool | overwrite an existing file at the computed `--out` path |
| `--set key=value` | repeatable | raw provider parameter override (keys pinned in the protocol spec) |

`SoundGeneration` fields: `id`, `type`, `status` (`queued|running|succeeded|failed|cancelled`),
`prompt`, `parent_id`, `created_at`, `completed_at`, `duration_seconds`, `format`, `voice`,
`instrumental`, `language`, `seed`, `params`, `files[]{path, format, bytes,
duration_seconds}`, `error{code, message, retryable}` when `status` is `failed`.

Notes:

- A completed generation returns the WAV and its matching `.dat` continuation state; keep both
  if you may extend the clip later. (Exact downloaded file set and naming: verify against the
  binary.)
- `--type speech` requires `--voice`. Spoken text comes from the prompt; acting directions can
  be written in square brackets, for example `[quietly] Good evening.`
- The audio the service returns is a 48 kHz, 16-bit PCM stereo WAV. VoiceCaster voice previews
  are the exception (48 kHz mono 32-bit float) — see §6.10.

### 6.2 `sound continue <id>` (alias `sound extend`) → `SoundGeneration`

Creates a new generation derived from `<id>`. The result has `parent_id` set to `<id>`.

| Flag | Type | Notes |
|---|---|---|
| `-p`, `--prompt` | string | optional extra direction |
| `--duration` | float (s) | extension duration |
| `--from-seconds` | float | point in the source to continue from; defaults to the end of the source |
| `--format` | string | output container |
| `--no-wait` | bool | return the new id immediately |
| `--no-download` | bool | metadata only |
| `--force` | bool | overwrite an existing file |
| `--set key=value` | repeatable | raw provider override |

The service hears up to the last 30 s of the prior audio and returns **only the new segment**;
stitch locally if you need one continuous file. Source plus extension must stay within 180 s.

### 6.3 `sound status <id>` → `JobStatus`

No flags. `{id, status, progress?, error?}`.

### 6.4 `sound get <id>` → `SoundGeneration`

No flags. For a generation made through this CLI the record merges the live service receipt
(status, files, duration) with the metadata persisted at creation time (`type`, `prompt`,
`voice`, `params`, `parent_id`, timestamps). For an id this CLI did not create, fields the
service does not report (`type`, `prompt`, `params`) are omitted rather than guessed.

### 6.5 `sound download <id>` → `DownloadResult`

Writes the audio of a finished generation to `--out` (file or directory; default current
directory, name derived from id and format).

| Flag | Type | Notes |
|---|---|---|
| `--force` | bool | overwrite an existing file |

Returns `{path, bytes, id?, format?, duration_seconds?, overwritten?}`; `path` is absolute.

### 6.6 `sound history` (alias `sound search`) → `HistoryPage`

| Flag | Type | Default | Notes |
|---|---|---|---|
| `--query` | string | — | free-text search |
| `--type` | enum | — | `music`, `sfx`, `ambience`, `speech` |
| `--status` | string | — | `queued`, `running`, `succeeded`, `failed`, `cancelled` |
| `--limit` | int | 20 | page size |
| `--cursor` | string | — | `next_cursor` from a previous page |

Returns `{items[], next_cursor, total?}`. Each item is a reduced listing record
(`GenerationSummary`: `id`, `status`, `prompt?`, `created_at?`); call `sound get <id>` for the
full `SoundGeneration`.

### 6.7 `voices design` → `VoiceDesign`

| Flag | Type | Notes |
|---|---|---|
| `-p`, `--prompt` | string | **required**: description of the voice |
| `--name` | string | local name for the voice |
| `--sample-text` | string | text used for the preview sample |
| `--save` | bool | persist the voice locally under `--name` |
| `--set key=value` | repeatable | raw provider override |

Returns `{status, id?, name?, description?, voice_id?, saved?}`. Creating a voice consumes
quota; created voices cannot be deleted through the service.

### 6.8 `voices list` → `VoiceList`

| Flag | Type | Default | Notes |
|---|---|---|---|
| `--limit` | int | 50 | max voices |
| `--cursor` | string | — | opaque cursor |
| `--source` | enum | `all` | `all`, `service` (Sound catalog / VoiceCaster), `custom` (personal voices created on the service for this account; locally saved short names are not listed) |

`Voice` = `{id, name, source, description?, tags?, created_at?}` with
`source ∈ {service, custom}`.

### 6.9 `voices get <id>` → `Voice`

No flags. Returns the voice metadata including `source` (`service` for the VoiceCaster catalog,
`custom` for personal voices).

### 6.10 `voices preview <id>` → `DownloadResult`

Renders a short speech sample with the voice and writes it under `--out`.

| Flag | Type | Notes |
|---|---|---|
| `--text` | string | text to speak; defaults to the service's sample text |
| `--format` | string | output container |
| `--force` | bool | overwrite an existing file |

Two encodings come back depending on the voice:

- **VoiceCaster catalog voice** (`voice_vc_…`, `source: service`): the service returns an inline
  audition clip that is **48 kHz mono 32-bit IEEE float WAV (WAV format tag 3)** with `fact` and
  `PEAK` chunks. No generation runs for these — the preview is served from the catalog.
- **Personal voice** (`voices design`): there is no audition clip, so the CLI generates a short
  speech sample instead. That is a real, quota-consuming generation and lands as the usual
  **48 kHz stereo 16-bit PCM WAV (format 1)**.

Generated clips (`sound generate`, `sound continue`) are always 48 kHz stereo PCM16. Any tool that
consumes previews must therefore accept both encodings — walk the RIFF chunks and read the `fmt `
chunk (format tag, channels, bit depth) instead of assuming PCM16. Convert locally with `ffmpeg`
if downstream needs one format.

### 6.11 `voices save <id>` → `VoiceSaveResult`

Local only (no network). Stores `name → voice id` so `--voice <name>` works later.

| Flag | Type | Notes |
|---|---|---|
| `--name` | string | **required**: short local name |
| `--force` | bool | replace an existing saved name |

Returns `{name, voice_id, saved_at?, replaced?}`.

### 6.12 `voices search` → `VoiceList`

| Flag | Type | Default | Notes |
|---|---|---|---|
| `--query` | string | — | **required**: free-text query |
| `--limit` | int | 20 | max results |
| `--cursor` | string | — | opaque cursor |

### 6.13 `sections <id>` → `Sections`

No flags. `{id, sections[]{index, start_seconds, end_seconds, label?, summary?}}`.

### 6.14 `transcript <id>` → `Transcript`

| Flag | Type | Notes |
|---|---|---|
| `--words` | bool | include word-level timing when available |

Returns `{id, language?, text, segments[]{start_seconds, end_seconds, text, speaker?,
words[]?}}`.

### 6.15 `usage` → `UsageReport`

No flags. `{plan?, window{start,end}?, usage{}, limits{}}`.

### 6.16 `auth status` → `AuthStatus`

No flags. Reports `authenticated`, `auth_file`, `auth_file_exists`, `account{email,plan,
account_id}?`, `token_present`, `expires_at`, `expired`, `refreshable`, `can_generate`. Never
prints token values. See [authentication.md](authentication.md).

### 6.17 `version` and `capabilities`

`version [--short]` → `VersionInfo` (`version`, `commit`, `build_date`, `go_version`, `os`,
`arch`). `capabilities [--command <path>]` → `Capabilities`.

---

## 7. Worked examples

### 7.1 Music

```sh
codex-audio sound generate --type music --instrumental \
  --prompt "warm lo-fi piano loop, 60 bpm, soft vinyl crackle, calm late-evening mood" \
  --duration 30 --seed 42 --out ./audio --json
```

Reuse the seed for a similar take; a reused seed produces similar, not guaranteed
bit-identical, audio.

### 7.2 Sound effect

```sh
codex-audio sound generate --type sfx \
  --prompt "one soft wooden click, two small pieces of smooth wood touching once, close dry recording, short warm decay into silence" \
  --duration 1.5 --out ./sfx --json
```

### 7.3 Ambience

```sh
codex-audio sound generate --type ambience \
  --prompt "steady rain on a tin roof at night, distant thunder rolling every few seconds, no music, phone recording distance" \
  --duration 60 --out ./ambience --json
```

### 7.4 Speech

```sh
codex-audio voices search --query "warm Dutch male narrator" --limit 5 --json
codex-audio voices preview voice_abc123 --text "Goedemorgen, dit is een stemtest." --out ./previews --json
codex-audio sound generate --type speech --voice voice_abc123 \
  --prompt "[calm, warm] Welkom bij de uitzending." --duration 12 --language nl --out ./speech --json
```

### 7.5 Custom voice

```sh
codex-audio voices design \
  --prompt "warm Dutch male narrator in his 40s, low register, relaxed pace, close mic, gentle breath" \
  --name narrator --save --json

codex-audio sound generate --type speech --voice narrator \
  --prompt "[softly] Welkom terug." --duration 5 --out ./speech --json

codex-audio voices save voice_abc123 --name narrator-alt --json
codex-audio voices list --source custom --json
```

### 7.6 Continue

```sh
codex-audio sound continue audiogen_0123456789abcdef0123456789abcdef \
  --prompt "one slightly quieter second click about a second later, same close dry recording" \
  --duration 4 --out ./sfx --json
```

### 7.7 Start, poll, fetch, download

```sh
codex-audio sound generate --type ambience --prompt "busy city street, midday" --duration 20 \
  --no-wait --no-download --json           # data.id = audiogen_…
codex-audio sound status audiogen_… --json
codex-audio sound get audiogen_… --json
codex-audio sound download audiogen_… --out ./audio --json
```

### 7.8 History, sections, transcript, usage

```sh
codex-audio sound history --limit 10 --json
codex-audio sound history --query rain --type ambience --status succeeded --json
codex-audio sections audiogen_… --json
codex-audio transcript audiogen_… --words --json
codex-audio usage --json
```

---

## 8. Timeouts, long clips and recovery

- The default `--timeout` is `10m` for the whole command, including polling. Raise it for long
  clips: `--timeout 20m`. A timeout exits 8 (`timeout`) and is retryable.
- If a generation times out or is interrupted, it may still finish server-side and still count
  toward usage. Keep the generation id and check `sound status <id>` / `sound get <id>` before
  generating again.
- `succeeded` with a warning or note in the result text (for example "This recording has a long
  quiet ending") is a service review note, not an error; shorten `--duration` or tighten the
  prompt if the tail matters.
- Results stay available for a limited time (~7 days for clips not saved in Codex
  Library/Drive; longer for saved clips). Download or save what you need.

---

## 9. Reference

- Agent skill: [../SKILL.md](../SKILL.md)
- CLI contract: [cli-contract.md](cli-contract.md)
- Install: [install.md](install.md)
- Authentication: [authentication.md](authentication.md)
- Troubleshooting: [troubleshooting.md](troubleshooting.md)
- Service and account limits: [technical-limits.md](technical-limits.md)
