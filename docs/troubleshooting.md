# Troubleshooting

Start with these two checks — they answer most questions in one step:

```sh
codex-audio auth status --json          # credentials present, valid, refreshable, can_generate
codex-audio capabilities --json         # commands, flags, schemas, status of this build
```

With `--json` every failure is a single envelope on stdout with a stable `error.code`, a
`message`, usually a `hint`, and a `retryable` flag. Switch on the exit code first, then on
`error.code`.

---

## 1. By exit code

### Exit 2 — `usage_error` (bad command line)

Something in the command does not match the contract.

| Message pattern | Fix |
|---|---|
| `unknown command "…"` | Check the command name: `codex-audio --help`. |
| `unknown flag "--…"` | The flag belongs to another command or does not exist. `codex-audio <cmd> --help`. |
| `flag "…" requires a value` | A value-taking flag was followed by another flag or nothing. Pass `--flag value` or `--flag=value`. |
| `missing required flag` | `--type` on `sound generate`, `--prompt` on `voices design`, `--name` on `voices save`, `--query` on `voices search`. |
| missing positional argument | `sound continue/status/get/download`, `voices get/preview/save`, `sections`, `transcript` need an `<id>`. |
| bad enum value | `--type` is one of `music`, `sfx`, `ambience`, `speech`; `--source` is `all`, `service`, `custom`. |
| unparsable number/duration | `--duration`, `--seed`, `--from-seconds`, `--limit` take numbers; `--timeout` takes Go duration syntax (`30s`, `5m`, `1h30m`). |
| `sound generate` prompt | Exactly one of `--prompt` / `--prompt-file` is required; both together is an error. |
| bad `--set` | Use `key=value`, one pair per flag, repeat the flag for several keys. |
| unknown config key | `config.json` only accepts `auth_file`, `api_base`, `timeout`, `out`, `json`, `quiet`. |

Value starting with `-`: attach it with `=`, e.g. `--prompt="-5 seconds of room tone"`.

### Exit 3 — `not_implemented`

The command exists in the contract but is not wired in the build you are running. Check
`capabilities --json` → `commands[].status` (`planned`). Update to a newer binary; do not retry.

### Exit 4 — `auth_*`

| Error code | Cause | Fix |
|---|---|---|
| `auth_missing` | No `~/.codex/auth.json`, or it contains no token. | `codex login` (or `codex login --device-auth` on a headless machine). |
| `auth_expired` | Access token expired and refresh did not recover it. | `codex login`. |
| `auth_invalid` | Malformed file, API-key login instead of a ChatGPT login, or the service rejected the token. | Make sure `auth_mode` is `"chatgpt"`; re-run `codex login`. |
| `auth_refresh_failed` | Refresh request failed. | Retry once; if it persists, `codex login` (an expired/reused/revoked refresh token always needs a fresh login). |

If you use a non-default auth file, check the path: `--auth-file`, `CODEX_AUDIO_AUTH_FILE`, the
config file's `auth_file`, then the default. `auth status --json` prints the path it inspected.

### Exit 5 — `permission_denied`

The credentials are valid but the account, plan or workspace may not use Sound (HTTP 403).
Check that the plan includes Sound and that Sound is enabled in Codex for this account. Do not
retry and do not refresh the token — neither changes the answer.

### Exit 6 — `not_found`

The generation id, voice id or resource does not exist. Usual reasons:

- a typo or truncation in the id; ids look like `audiogen_<32 hex>` or `ag_<32 hex>`
  (`voice_…` for voices);
- the result expired — clips are normally available for about 7 days unless they were saved in
  Codex Library/Drive;
- the id belongs to another account.

List your ids with `codex-audio sound history --json` and re-check with `sound get <id>`.

### Exit 7 — `rate_limited`

The service throttled the request or the plan's usage window is exhausted (HTTP 429). Back off
exponentially, honour `Retry-After` if present, and do not run generations in parallel. There
are no published quota numbers; each generation and each voice creation counts. Do **not**
refresh the token — auth is not the problem.

### Exit 8 — `network_error` / `timeout`

Transport failure, or the whole command exceeded `--timeout` (default `10m`, including polling).

- Check connectivity to `chatgpt.com`.
- Raise the budget for long clips: `--timeout 20m`.
- A timed-out generation may still finish on the server and still count toward usage. Keep the
  id and run `codex-audio sound status <id> --json` before generating again.
- A signed download URL can occasionally fail with a retryable `network_error` (exit 8) **after
  the task itself succeeded** — the generation is fine, only the transport to the signed URL
  dropped. Retry the download with `codex-audio sound download <id> --out <dir> --json`; the CLI
  re-signs the URL through `get_audio_result` on every attempt. Do not regenerate.
- Retry only when `retryable` is `true`, with backoff.

If an HTTP proxy is required in your network, configure it through your OS/tooling environment;
verify proxy behaviour against the binary. If the response is an HTML page or a bot-protection
challenge instead of JSON, the request never reached the Sound endpoint — retry from a normal
network.

### Exit 9 — `service_error` / `generation_failed`

- `service_error`: the backend failed (5xx). Retry with backoff.
- `generation_failed`: the render was rejected or failed. Common upstream reasons reported in
  the error details:
  - **content policy** — the prompt, transcript or voice description was refused. Rephrase;
    do not resend identically.
  - **`duration_exceeded`** — prior state plus new segment exceeds 180 s. Shorten the request.
  - **`voice_required`** — speech requested without a voice. Add `--voice <id or saved name>`
    (see `voices list`, `voices search`, `voices design`).
  - **`script_hint_too_short`** — the voice design sample text is too short (VoiceCaster
    sample texts should be roughly 8–12 s of speech).

Change the request before trying again.

### Exit 10 — `protocol_error`

The service answered in a shape the CLI does not recognise — usually because the service
changed. Update the CLI; if it persists on the latest version, report it with the command you
ran (never include tokens or signed URLs).

### Exit 11 — `conflict`

Either the target file already exists and `--force` was not given, or the generation is not
finished yet (for example a download before completion). Add `--force` to overwrite, or poll
`sound status <id>` until `succeeded`.

### Exit 130 — `interrupted`

The process received SIGINT/SIGTERM. Generation may still complete server-side; check the id
before regenerating.

---

## 2. By symptom

### "Silent" or unexpectedly short output; "long quiet ending" note

The service sometimes reports a review note as text alongside the clip, e.g. "This recording
has a long quiet ending." This is not an error. Tighten the prompt (describe the whole timeline)
or shorten `--duration`.

### Speech comes back as an error

Speech always needs a voice: `sound generate --type speech --voice <id|name>`. Find one with
`voices list --source service` or `voices search --query "…"`, audition it with
`voices preview`, or design one with `voices design`.

### A saved voice name does not resolve

`--voice <name>` resolves locally saved names from `state.json` in `$CODEX_AUDIO_HOME` (default
`~/.config/codex-audio`). If you saved the name under a different `CODEX_AUDIO_HOME`, or on a
different machine, save it again there: `voices save <voice_id> --name <name>`. Check what is
saved with `voices list --source custom`.

### A continuation does not match seamlessly

`sound continue` returns only the **new segment**; it does not join audio. The service hears up
to the last 30 s of the prior clip. Stitch the two files locally if you need one continuous
recording, and keep source plus extension within 180 s.

### The same seed gave different audio

Seeds produce similar, not bit-identical, takes. Use the seed to iterate on a sound, and keep the
downloaded file for the exact take you want.

### Download failed with `network_error` but the generation succeeded

The service's signed download URL can drop mid-transfer; the CLI reports that as a retryable
`network_error` (exit 8) even though the task is finished. Retry only the download with
`codex-audio sound download <id> --out <dir> --json` — `get_audio_result` hands out a freshly
signed URL each time. Regenerating would spend quota again for the same audio.

### File already exists

Add `--force`, or change `--out`. Without `--force` the CLI refuses to overwrite.

### `codex-audio: command not found`

The binary is not on `PATH`. See [install.md](install.md) §1 for the per-OS `PATH` setup and
open a new terminal afterwards.

### macOS refuses to run the downloaded binary

It was quarantined by the browser: `xattr -d com.apple.quarantine /path/to/codex-audio`.

### `--json` gives me two documents or extra text

It should not: with `--json` stdout is one envelope and stderr is empty. If another tool wrapped
the invocation and echoed its own progress lines, call `codex-audio` directly. `CODEX_AUDIO_JSON=1`
forces JSON mode even when argument parsing fails.

### Human output has colours in my logs

Set `NO_COLOR=1` or `--quiet`.

### "The service is busy" / repeated `rate_limited`

Stop generating. The plan's allowance is consumed per generation and per voice creation; wait
for the window to reset and avoid parallel runs. There is no documented way to see exact
remaining numbers beyond `codex-audio usage --json`.

---

## 3. Quick diagnostic recipe

```sh
codex-audio --version
codex-audio auth status --json
codex-audio capabilities --json --command "sound generate"
codex-audio sound generate --type sfx --prompt "one soft wooden click" --duration 0.5 \
  --out /tmp/codex-audio-test --json
```

If the last command succeeds, the installation, login and network are all fine. If it fails,
the envelope's `error.code` and `error.hint` point back to the relevant section above.

When reporting a problem, include the command, the exit code and the JSON envelope, and strip
any signed URLs or account details first. Never include `~/.codex/auth.json`.
