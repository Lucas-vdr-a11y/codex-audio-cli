---
name: codex-audio
description: Generate music, sound effects, ambience and speech with the OpenAI Codex Sound service from the terminal using the codex-audio CLI. Use when a task needs original audio (soundtracks, sfx, ambience beds, narration or dialogue), synthetic voice discovery/design, or inspection and download of previous Sound generations.
---

# codex-audio — agent skill

`codex-audio` is a standalone, cross-platform command-line tool that exposes the OpenAI Codex
**Sound** audio-generation service (music, sound effects, ambience, speech) from a terminal. One
static binary, no runtime, no OpenAI API key, no external audio provider. It authenticates with
the Codex credentials already on the machine (`~/.codex/auth.json`), the same ChatGPT login Codex
itself uses, and returns one JSON envelope per call.

Use this skill whenever a task asks for new audio that does not exist yet, for a synthetic voice,
or for looking up/downloading an earlier Sound generation.

> **Implementation status.** This guide follows the v0.1 CLI contract
> (`docs/cli-contract.md`, `capabilities --json`). The runtime is wired against the real Sound
> service through the hosted MCP endpoint: `sound generate/continue/status/get/download/history`,
> `voices design/list/get/preview/save/search` and `auth status` are live. `sections`,
> `transcript` and `usage` have no data source in the service and return `not_implemented`
> (exit 3). The service returns WAV only.

---

## 1. Requirements

- The `codex-audio` binary on `PATH` (macOS, Linux or Windows; `amd64`/`arm64`).
- A ChatGPT **paid** plan (Sound is available on all paid ChatGPT plans, starting with Go;
  ChatGPT Work needs higher reasoning, not Instant) with Sound enabled in Codex.
- `~/.codex/auth.json` from a ChatGPT-mode Codex login (`codex login`, or
  `codex login --device-auth` on a headless machine). **No** API key is used or accepted.
- Network access to `chatgpt.com` (the hosted Sound endpoint).
- No running Codex process or session is required.

Details: `docs/install.md`, `docs/authentication.md`.

---

## 2. Install (short form)

```sh
# release binary: download the asset for your OS/arch and put it on PATH (see docs/install.md)

# or build from source (Go 1.24+, standard library only)
git clone https://github.com/Lucas-vdr-a11y/codex-audio-cli.git
cd codex-audio-cli && make build        # -> bin/codex-audio
```

Verify:

```sh
codex-audio --version
codex-audio capabilities --json | head -c 400
```

---

## 3. Authentication check

```sh
codex-audio auth status --json
```

Reports `authenticated`, `auth_file`, `auth_file_exists`, `token_present`, `expires_at`,
`expired`, `refreshable`, `can_generate` and (when present) `account{email,plan,account_id}`.
It **never** prints the access token, refresh token, id token, cookies or API keys — only
booleans and timestamps. When the token is near expiry the CLI refreshes it with the stored
refresh token and keeps the refreshed token in its own private cache; it never rewrites
`~/.codex/auth.json`.

If `can_generate` is `false` or the command exits `4`, run `codex login` (or
`codex login --device-auth`) and retry. See `docs/authentication.md`.

---

## 4. Discover the interface from the binary

Every command and flag is self-describing; prefer this over guessing:

```sh
codex-audio --help                                   # command list, global flags, exit codes
codex-audio <command> --help                         # usage, flags with types/enums/defaults, output schema
codex-audio capabilities --json                      # whole contract (commands, schemas, exit codes, error codes)
codex-audio capabilities --json --command "sound generate"   # narrow to one path
codex-audio version --json
```

`capabilities --json` is the authoritative machine contract. In it, `path` is what you type
(`sound generate`) and `command` in an envelope is the dotted form (`sound.generate`).

---

## 5. Output contract

### 5.1 JSON envelope

Pass `--json` (or set `CODEX_AUDIO_JSON=1`) and stdout is **exactly one** JSON document, for
success and failure alike, with stderr empty. The exit code is authoritative and equals
`meta.exit_code`; `ok` is never `true` on a non-zero exit.

Success:

```json
{
  "ok": true,
  "command": "sound.generate",
  "data": { "id": "audiogen_0123456789abcdef0123456789abcdef", "type": "music", "status": "succeeded" },
  "meta": { "cli_version": "0.1.0", "elapsed_ms": 18420, "exit_code": 0 }
}
```

Failure:

```json
{
  "ok": false,
  "command": "sound.status",
  "error": {
    "code": "not_found",
    "message": "generation audiogen_… does not exist",
    "hint": "run `codex-audio sound history --json` to list ids",
    "retryable": false,
    "details": { "id": "audiogen_…" }
  },
  "meta": { "cli_version": "0.1.0", "elapsed_ms": 12, "exit_code": 6 }
}
```

- `command` is the canonical dotted path, reconstructed even when parsing failed.
- `data` is always present on success; `error` is always present on failure.
- `hint` and `details` are optional; `retryable` is always present.
- In human (non-JSON) mode, success text goes to stdout and `error: <code>: <message>` plus
  `hint: <hint>` to stderr. Never parse human mode; always pass `--json` in automation.
- No interactive prompts, no TTY detection, no spinners under `--json` or `--quiet`.

### 5.2 Exit codes

| Code | Name | Meaning | Error codes |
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

### 5.3 Error object and retry policy

```
error = { code, message, hint?, retryable, details? }
```

`retryable` is `true` only when re-running the identical command can succeed without changing
anything: `rate_limited`, `network_error`, `timeout`, `service_error`, `auth_expired`,
`auth_refresh_failed`. Everything else is `false`: fix the command, the auth or the request
instead of retrying.

`details` is a small JSON object (ids, HTTP status, field name, command path). It never contains
headers, tokens, cookies or request bodies.

Agent retry rules:

1. Retry only when `error.retryable` is `true`, with exponential backoff (start ~2 s, cap ~60 s)
   and respect `Retry-After` when present.
2. `usage_error` (2): read `hint`, fix the flags, do not retry unchanged.
3. `auth_*` (4): run `codex-audio auth status --json`; tell the user to run `codex login` if
   `can_generate` is `false`. Do not retry blindly.
4. `not_found` (6): the generation or voice id is wrong or expired; check `sound history`.
5. `rate_limited` (7): stop and report; the account's allowance window is exhausted. Do not
   start parallel generations.
6. `generation_failed` (9): the service rejected or failed the render (content policy,
   `duration_exceeded`, `voice_required`, …). Change the prompt/params; do not resend identically.
7. A timed-out or cancelled generation may still complete and still count toward usage. Check
   the id (`sound status <id>`, `sound get <id>`) before generating again.

---

## 6. Global flags (accepted before or after the command)

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--json` | bool | false | One JSON envelope on stdout for success and failure; stderr empty. |
| `-q`, `--quiet` | bool | false | Suppress human-readable progress/success text. Errors and the JSON envelope still print. |
| `--out <path>` | path | cwd | Where produced files go. An existing directory receives `<type>-<duration>s-<12hex>.wav` + `.dat`, where `<type>` is the generation's `--type` (`music`, `sfx`, `ambience` or `speech`); a path that does not exist is treated as a file path and a bare name like `--out ./audio` becomes an extensionless file `./audio` plus `./audio.dat`. Run `mkdir -p <dir>` first if you want named files in a new folder. |
| `--auth-file <path>` | path | `~/.codex/auth.json` | Codex credentials file to read (read-only). |
| `--api-base <url>` | string | pinned in the protocol spec | Override the backend base URL. Never echoed in output. |
| `--timeout <duration>` | duration | `10m` | Wall-clock budget for the whole command, including polling. Go duration syntax (`30s`, `5m`). |
| `--version` | bool | — | Print version and exit 0. |
| `-h`, `--help` | bool | — | Help for the current command, exit 0. |

Parsing rules: `--flag value` and `--flag=value` both work; short flags `-p value`/`-p=value`;
combined shorts (`-pq`) are not supported; a value that starts with `-` must be attached with `=`
(`--prompt=-5 s`). Unknown command/flag, missing value, missing required flag, bad enum or bad
number → `usage_error` (exit 2) with a hint. `codex-audio` with no arguments, or a group with no
subcommand, prints help and exits 0.

Environment: `CODEX_AUDIO_HOME`, `CODEX_AUDIO_AUTH_FILE`, `CODEX_AUDIO_API_BASE`,
`CODEX_AUDIO_TIMEOUT`, `CODEX_AUDIO_OUT`, `CODEX_AUDIO_JSON`, `NO_COLOR`.

Precedence: flag > environment variable > `~/.config/codex-audio/config.json` (or
`$CODEX_AUDIO_HOME/config.json`) > built-in default. Config keys: `auth_file`, `api_base`,
`timeout`, `out`, `json`, `quiet`; unknown keys are rejected with `usage_error`.

---

## 7. Command reference

### 7.1 Summary

| Command | Network | Writes files | Output schema |
|---|---|---|---|
| `sound generate` | yes | yes | `SoundGeneration` |
| `sound continue <id>` (alias `sound extend`) | yes | yes | `SoundGeneration` |
| `sound status <id>` | yes | no | `JobStatus` |
| `sound get <id>` | yes | no | `SoundGeneration` |
| `sound download <id>` | yes | yes | `DownloadResult` |
| `sound history` (alias `sound search`) | yes | no | `HistoryPage` |
| `voices design` | yes | no | `VoiceDesign` |
| `voices list` | yes | no | `VoiceList` |
| `voices get <id>` | yes | no | `Voice` |
| `voices preview <id>` | yes | yes | `DownloadResult` |
| `voices save <id>` | no | local state | `VoiceSaveResult` |
| `voices search` | yes | no | `VoiceList` |
| `sections <id>` | yes | no | `Sections` |
| `transcript <id>` | yes | no | `Transcript` |
| `usage` | yes | no | `UsageReport` |
| `auth status` | no | no | `AuthStatus` |
| `capabilities` | no | no | `Capabilities` |
| `version` | no | no | `VersionInfo` |

For every command, `codex-audio capabilities --json --command "<path>"` returns the exact flag
list with types, enums, defaults and required markers. The tables below match the v0.1 contract.

### 7.2 `sound generate` → `SoundGeneration`

Create audio. `--type` is required and one of `music | sfx | ambience | speech`.

| Flag | Type | Notes |
|---|---|---|
| `--type` | enum | **required**: `music`, `sfx`, `ambience`, `speech` |
| `-p`, `--prompt` | string | description of the audio; required unless `--prompt-file` |
| `--prompt-file` | path | read the prompt from a UTF-8 file; mutually exclusive with `--prompt` |
| `--duration` | float (s) | target duration, 0.1–180 s in 0.1 s steps (see §9) |
| `--format` | string | output container; the service returns WAV (see §9) |
| `--voice` | string | `speech`: voice id from `voices list`/`voices design`, or a locally saved name from `voices save` |
| `--instrumental` | bool | `music` only: request an instrumental with no vocals |
| `--language` | string | BCP-47 language hint (e.g. `en`, `nl`, `en-US`) |
| `--seed` | int | 0 … 9007199254740991; reuse for a similar take |
| `--no-wait` | bool | return the id as soon as the task is accepted instead of polling |
| `--no-download` | bool | metadata only, do not write the audio |
| `--force` | bool | overwrite an existing file at the computed `--out` path |
| `--set key=value` | repeatable | raw service parameter override; keys pinned in the protocol spec |

Behaviour: starts a generation, polls until it finishes unless `--no-wait`, writes the resulting
audio under `--out` unless `--no-download`, and returns a normalized `SoundGeneration`
(`id`, `type`, `status`, `prompt`, `duration_seconds`, `format`, `voice`, `instrumental`,
`language`, `seed`, `params`, `files[]`, `error?`). A completed generation also returns a `.dat`
continuation state next to the WAV; it is signed for your account and is what
`sound continue` needs.

Speech: `--type speech` requires `--voice`. Spoken text goes in the prompt/transcript; stage
directions can be written in square brackets (for example `[quietly] Good morning.`).

### 7.3 `sound continue <id>` (alias `sound extend`) → `SoundGeneration`

Continue or extend an existing generation. Positional `<id>` is the source generation id.
Returns a new `SoundGeneration` with `parent_id` set to the source id.

| Flag | Type | Notes |
|---|---|---|
| `-p`, `--prompt` | string | optional extra direction for the continuation |
| `--duration` | float (s) | duration of the extension (source + extension must stay within 180 s total) |
| `--from-seconds` | float | point in the source to continue from; defaults to the end of the source |
| `--format` | string | output container |
| `--no-wait` | bool | return the new id immediately |
| `--no-download` | bool | metadata only |
| `--force` | bool | overwrite an existing file |
| `--set key=value` | repeatable | raw service parameter override |

The service hears up to the last 30 s of the prior audio and returns **only the new segment**
(not a joined file). Stitch locally if you need one continuous recording.

### 7.4 `sound status <id>` → `JobStatus`

No flags. Returns `{id, status, progress?, error?}` where `status` is normalized to
`queued | running | succeeded | failed | cancelled`.

### 7.5 `sound get <id>` → `SoundGeneration`

No flags. Merges the live service receipt (status, files, duration) with the metadata this CLI
persisted when it created the generation (`type`, `prompt`, `voice`, `params`, `parent_id`). Use
this to recover an id after a timeout or to inspect what was actually sent. For an id created
elsewhere, fields the service does not report are omitted rather than guessed.

### 7.6 `sound download <id>` → `DownloadResult`

| Flag | Type | Notes |
|---|---|---|
| `--force` | bool | overwrite an existing file |

Writes the audio of a finished generation to `--out` (file or directory; default cwd, name
derived from id + format) and reports `path`, `bytes` (`id`, `format`, `duration_seconds`,
`overwritten` when known).

### 7.7 `sound history` (alias `sound search`) → `HistoryPage`

| Flag | Type | Default | Notes |
|---|---|---|---|
| `--query` | string | — | free-text search over prompts and names |
| `--type` | enum | — | filter: `music`, `sfx`, `ambience`, `speech` |
| `--status` | string | — | filter: `queued`, `running`, `succeeded`, `failed`, `cancelled` |
| `--limit` | int | 20 | page size |
| `--cursor` | string | — | opaque `next_cursor` from a previous page |

Returns `{items[], next_cursor}` (+ `total` when reported). Each item is a reduced listing
record (`GenerationSummary`: `id`, `status`, `prompt?`, `created_at?`); call `sound get <id>` for
the full `SoundGeneration`.

### 7.8 `voices design` → `VoiceDesign`

Design a new synthetic voice from a text description (no cloning from recordings).

| Flag | Type | Notes |
|---|---|---|
| `-p`, `--prompt` | string | **required**: description of the voice (age, timbre, accent, delivery) |
| `--name` | string | local name to store the voice under |
| `--sample-text` | string | text used for the voice's preview sample |
| `--save` | bool | persist the designed voice locally under `--name` after creation |
| `--set key=value` | repeatable | raw service parameter override |

Returns `{status, id?, name?, description?, voice_id?, saved?}`. The `voice_id` is what
`sound generate --type speech --voice <id>` uses. Saved voices cannot be deleted through the
service, so design deliberately. Creating a voice consumes subscription quota.

### 7.9 `voices list` → `VoiceList`

| Flag | Type | Default | Notes |
|---|---|---|---|
| `--limit` | int | 50 | max voices |
| `--cursor` | string | — | opaque cursor from a previous page |
| `--source` | enum | `all` | `all`, `service` (the Sound catalog / VoiceCaster) or `custom` (personal voices created on the service for this account by `voices design`). Locally saved short names live in `state.json` and are not listed here. |

Returns `{items[], next_cursor?}` with `Voice = {id, name, source, description?, tags?,
created_at?}` (`source` is `service` or `custom`).

### 7.10 `voices get <id>` → `Voice`

No flags. One voice's metadata, including `source` (`service` or `custom`).

### 7.11 `voices preview <id>` → `DownloadResult`

Render a short speech sample with a voice and save it under `--out`.

| Flag | Type | Notes |
|---|---|---|
| `--text` | string | text to speak; defaults to the service's standard sample text |
| `--format` | string | output container |
| `--force` | bool | overwrite an existing file |

`<id>` is a voice id or a locally saved voice name.

Output encoding differs by voice source, so inspect the WAV header rather than assuming PCM16:

- VoiceCaster catalog voices (`voice_vc_…`, `source: service`) come back as an inline audition
  clip: **48 kHz mono 32-bit IEEE float WAV (format tag 3)** with `fact`/`PEAK` chunks. No
  generation is run for these.
- Personal voices created with `voices design` have no audition clip, so the CLI falls back to a
  short generated speech sample: a quota-consuming generation that returns the usual
  **48 kHz stereo 16-bit PCM WAV (format 1)**.

### 7.12 `voices save <id>` → `VoiceSaveResult`

Local only, no network.

| Flag | Type | Notes |
|---|---|---|
| `--name` | string | **required**: short local name to reuse via `--voice <name>` |
| `--force` | bool | replace an existing saved voice with the same name |

Stores `name -> voice id` (plus the design prompt when known) in the CLI's local state
(`~/.config/codex-audio/state.json`, or `$CODEX_AUDIO_HOME/state.json`) and returns
`{name, voice_id, saved_at?, replaced?}`.

### 7.13 `voices search` → `VoiceList`

| Flag | Type | Default | Notes |
|---|---|---|---|
| `--query` | string | — | **required**: free-text query |
| `--limit` | int | 20 | max results |
| `--cursor` | string | — | opaque cursor |

### 7.14 `sections <id>` → `Sections`

No flags. Structural breakdown: `{id, sections[]}`, each
`{index, start_seconds, end_seconds, label?, summary?}`.

### 7.15 `transcript <id>` → `Transcript`

| Flag | Type | Notes |
|---|---|---|
| `--words` | bool | include word-level timing inside each segment when the service provides it |

Returns `{id, segments[]{start_seconds, end_seconds, text, speaker?, words[]?}, text,
language?}`.

### 7.16 `usage` → `UsageReport`

No flags. Account allowance and consumption (`plan?`, `window{start,end}?`, `usage{}`,
`limits{}`).

### 7.17 `auth status` → `AuthStatus`

No flags. Credential presence, expiry and capability booleans (see §3). Never prints secrets.

### 7.18 `version` → `VersionInfo`, `capabilities` → `Capabilities`

`version [--short]` — version, commit, build date, Go version, OS/arch.
`capabilities [--command <path>]` — the full contract; `--command "sound generate"` narrows to
one path.

---

## 8. Worked examples

All examples use `--json`; every one of them prints one envelope on stdout and sets the exit
code from the table in §5.2. Placeholder ids are shown as `audiogen_<32 hex>`.

### 8.1 Music

```sh
codex-audio sound generate \
  --type music --instrumental \
  --prompt "warm lo-fi piano loop, 60 bpm, soft vinyl crackle, calm late-evening mood" \
  --duration 30 --language en --seed 42 \
  --out ./audio --json
```

```json
{
  "ok": true,
  "command": "sound.generate",
  "data": {
    "id": "audiogen_0123456789abcdef0123456789abcdef",
    "type": "music",
    "status": "succeeded",
    "prompt": "warm lo-fi piano loop, 60 bpm, soft vinyl crackle, calm late-evening mood",
    "duration_seconds": 30,
    "format": "wav",
    "instrumental": true,
    "seed": 42,
    "files": [{ "path": "/abs/path/audio/music-30s-0123456789ab.wav", "format": "wav", "bytes": 5760044 }]
  },
  "meta": { "cli_version": "0.1.0", "elapsed_ms": 21400, "exit_code": 0 }
}
```

Reuse the seed with a different prompt for a similar take; reuse it with the same prompt for a
near-repeat (similar, not guaranteed bit-identical).

### 8.2 Sound effect

```sh
codex-audio sound generate --type sfx \
  --prompt "one soft wooden click, two small pieces of smooth wood touching once, close dry recording, short warm decay into silence" \
  --duration 1.5 --out ./sfx --json
```

### 8.3 Ambience bed

```sh
codex-audio sound generate --type ambience \
  --prompt "steady rain on a tin roof at night, distant thunder rolling every few seconds, no music, phone recording distance" \
  --duration 60 --out ./ambience --json
```

### 8.4 Speech (voice + transcript)

```sh
# 1. find a voice in the service catalog
codex-audio voices list --source service --limit 20 --json
codex-audio voices search --query "warm Dutch male narrator" --limit 5 --json

# 2. audition it (a real, quota-consuming render)
codex-audio voices preview voice_abc123 --text "Goedemorgen, dit is een korte stemtest." \
  --out ./previews --json

# 3. generate the narration
codex-audio sound generate --type speech --voice voice_abc123 \
  --prompt "[calm, warm] Welkom bij de uitzending. Vandaag praten we over gitaren." \
  --duration 12 --language nl --out ./speech --json
```

Speech always needs a voice. Generating speech without `--voice` is rejected by the service
(`voice_required`); call `voices list`/`voices search`/`voices design` first.

### 8.5 Design a custom voice and reuse it

```sh
# design + save locally under the short name "narrator"
codex-audio voices design \
  --prompt "warm Dutch male narrator in his 40s, low register, relaxed pace, close mic, gentle breath" \
  --name narrator --save --json

# reuse the saved name directly
codex-audio sound generate --type speech --voice narrator \
  --prompt "[softly] Welkom terug." --duration 5 --out ./speech --json

# or list the service-side personal voices
codex-audio voices list --source custom --json
```

### 8.6 Continue / extend a generation

```sh
codex-audio sound continue audiogen_0123456789abcdef0123456789abcdef \
  --prompt "after the first click, one slightly quieter second click about a second later, same close dry recording" \
  --duration 4 --out ./sfx --json
```

The result has `parent_id` set to the source id and contains only the new segment. Source plus
extension must stay within 180 s. `sound extend` is an alias for `sound continue`.

### 8.7 Non-blocking flow (start, poll, fetch, download)

```sh
# start and return immediately
codex-audio sound generate --type ambience --prompt "busy city street, midday" --duration 20 \
  --no-wait --no-download --json
# -> data.id = audiogen_…

codex-audio sound status audiogen_… --json
codex-audio sound get audiogen_… --json
codex-audio sound download audiogen_… --out ./audio --json
```

Use this in agent loops: keep the id, poll `sound status` (or `sound get`) until `succeeded`
or `failed`, then download. A failed generation carries `data.error{code,message,retryable}`.

### 8.8 History and inspection

```sh
codex-audio sound history --limit 10 --json
codex-audio sound history --query "rain" --type ambience --status succeeded --json
codex-audio sound history --cursor <next_cursor> --json
codex-audio sections audiogen_… --json
codex-audio transcript audiogen_… --words --json
codex-audio usage --json
```

Results stay available for a limited time (~7 days for clips that were not saved with Codex
Library/Drive; longer for saved clips). Download what you need; ids can still be used with
`sound get` while the result is retained.

---

## 9. Limits and plan constraints

| Item | Value |
|---|---|
| Duration per generation | 0.1–180 s, 0.1 s granularity; 180 s is a hard cap |
| Total with continuation | prior state + new clip ≤ 180 s (`duration_exceeded` if exceeded) |
| Context on continuation | last 30 s of the prior audio; output is only the new segment |
| Output audio | 48 kHz stereo 16-bit PCM WAV for generations (≈ 192 kB/s); VoiceCaster previews are 48 kHz mono 32-bit float WAV (format 3) |
| Prompt/description length | up to 4,000 characters |
| Seed | 0 … 9007199254740991; similar, not guaranteed identical, takes |
| Voices | service catalog + text-designed synthetic voices; **no cloning** from recordings |
| Saved custom voices | private to the account, cannot be deleted; design deliberately |
| Not supported | songs/lyrics/singing, artist-style imitation, audio upload, editing/denoise, reference audio |
| Plan | all paid ChatGPT plans from Go; ChatGPT Work with higher reasoning (not Instant); Codex |
| Quota | each generation and each voice creation consumes subscription allowance; no published numbers |
| Watermark | every clip carries a SynthID watermark |
| Public API | none — this is the Codex/ChatGPT Sound feature, not an OpenAI API product |

Full context, including the terms-of-service note for the undocumented endpoint, is in
`docs/technical-limits.md`.

---

## 10. Troubleshooting (quick map)

| Symptom / code | Cause | Action |
|---|---|---|
| exit 2 `usage_error` | unknown flag, missing required flag, bad enum/number, both `--prompt` and `--prompt-file` | read `error.hint`; `codex-audio <cmd> --help` |
| exit 3 `not_implemented` | command exists in the contract but is not wired in this build | update the CLI; check `capabilities --json` → `status` |
| exit 4 `auth_missing` | no `~/.codex/auth.json` or no token | run `codex login` (or `codex login --device-auth` on headless) |
| exit 4 `auth_expired` / `auth_refresh_failed` | access token expired and refresh failed | run `codex login` again |
| exit 4 `auth_invalid` | malformed auth file, API-key-only login, or service rejected the token | check `auth_mode` is `chatgpt`; re-login with `codex login` |
| exit 5 `permission_denied` | plan/workspace may not use Sound (HTTP 403) | check the plan supports Sound and Sound is enabled in Codex; do not retry |
| exit 6 `not_found` | unknown or expired generation/voice id | `sound history --json`; results expire (~7 days unless saved) |
| exit 7 `rate_limited` | throttle or allowance exhausted (HTTP 429) | stop, report, retry later with backoff; do not parallelise |
| exit 8 `network_error` / `timeout` | transport failure or the command exceeded `--timeout` | retry; raise `--timeout` for long clips; check the id with `sound status` before regenerating |
| exit 9 `service_error` | backend 5xx | retry with backoff |
| exit 9 `generation_failed` | render rejected or failed (content policy, `duration_exceeded`, `voice_required`) | change prompt/params; do not resend identically |
| exit 10 `protocol_error` | the service answered in an unexpected shape (service changed) | update the CLI; report it |
| exit 11 `conflict` | file exists without `--force`, or the job is not finished yet | add `--force` or poll until `succeeded` |
| exit 130 `interrupted` | SIGINT/SIGTERM | the generation may still complete server-side; check the id before re-running |
| Silent `/ empty` audio, or a "long quiet ending" note | prompt described a quiet tail | shorten `--duration` or tighten the prompt; the service may add a review notice as text alongside the clip |
| `voice_required` | speech requested without a voice | add `--voice <id or saved name>` |

More detail: `docs/troubleshooting.md`.

---

## 11. Security and safety rules (non-negotiable)

1. **Never print, log, paste, commit or send** the contents of `~/.codex/auth.json`, access
   tokens, refresh tokens, id tokens, cookies, `Authorization` headers or API keys anywhere —
   not in prompts, shell history, issue comments, logs or committed files. The CLI itself only
   reports booleans and timestamps.
2. **Never write or edit `~/.codex/auth.json`.** It is shared with the running Codex app/CLI.
   The CLI keeps any refreshed token in its own private (0600) cache.
3. **Never set `CODEX_AUDIO_API_BASE` / `--api-base` to a host you do not trust**: the CLI sends
   your bearer token to whatever base URL it is given.
4. **Never share a `.dat` continuation file** with anyone else or upload it elsewhere; it is
   signed and encrypted for your account.
5. **Never forward signed download URLs** (`openai/downloadUrl` on `*.oaiusercontent.com`):
   they are short-lived credentials for your files.
6. **Quote prompts** correctly in shell commands; keep prompts in `--prompt-file` for long or
   multi-line text instead of pasting credentials or private data into a prompt.
7. **Only generate audio you are allowed to generate**: no cloning of real people's voices, no
   impersonation, no artist imitation, no copyrighted lyrics. Content is screened by the
   service; policy rejections are normal failures, not bugs.
8. **Respect the service and its limits**: this is an undocumented ChatGPT backend route used
   with your own subscription login (see `docs/technical-limits.md`). Do not hammer it, do not
   parallelise generations, and keep within the plan's allowance.

---

## 12. Notes for maintainers

- The command tree, flags, enums, defaults and output schemas live in `internal/spec`; help and
  `capabilities --json` are generated from it. Change the spec first, then the docs.
- Contract: `docs/cli-contract.md`. Protocol and wire details: `specs/sound-protocol-static.md`
  and `specs/auth.md` in the project's drive, with the CLI-side pinning in `specs/protocol.md`.
- Where this guide describes something the contract leaves to the protocol layer (accepted
  `--format` values, `--set` keys, poll interval, exact downloaded file set and naming, token
  cache path), verify against the built binary before release.
