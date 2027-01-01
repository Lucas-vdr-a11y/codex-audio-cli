# codex-audio

Standalone, agent-friendly CLI for the OpenAI Codex **Sound** audio-generation service (music, sound effects, ambience and speech) — one static binary, JSON in and JSON out, no OpenAI API key, no external audio provider.

> **Status: v0.1, backend wiring in progress.** The command contract, parser, help, `--version` and `capabilities --json` are live. The auth, protocol and sound/voices handlers are being wired up; until they land, every network command parses and validates its arguments and then returns a structured `not_implemented` error (exit 3). Nothing is faked. See [docs/cli-contract.md](docs/cli-contract.md) and [CHANGELOG.md](CHANGELOG.md).

## Documentation

| Document | What it covers |
|---|---|
| [SKILL.md](SKILL.md) | Agent skill guide: install, auth check, every command and flag, JSON envelope, exit codes, error handling, worked examples, limits, troubleshooting, security rules |
| [docs/usage.md](docs/usage.md) | Full user guide: invocation model, global flags, config, commands, output schemas, examples |
| [docs/install.md](docs/install.md) | Release binary and source builds on macOS, Linux and Windows, `PATH` setup |
| [docs/authentication.md](docs/authentication.md) | How the CLI uses `~/.codex/auth.json`, token refresh, secret-handling rules |
| [docs/troubleshooting.md](docs/troubleshooting.md) | Error codes and symptom-based fixes |
| [docs/technical-limits.md](docs/technical-limits.md) | 180 s cap, no cloning, SynthID watermark, plan limits, undocumented-endpoint and ToS note |
| [docs/cli-contract.md](docs/cli-contract.md) | The normative CLI contract (commands, flags, envelopes, exit codes, schemas) |
| [CHANGELOG.md](CHANGELOG.md) | Version history |

## Why

The Codex Sound service is available inside Codex but not in the public OpenAI API. This CLI exposes the same capability from a terminal so any human or agent can drive it:

- **One binary, three OSes** — macOS, Linux, Windows (`amd64`/`arm64`), zero runtime dependencies (Go stdlib only).
- **Agent-first** — `--json` on every command, one envelope on stdout, stable exit codes, structured errors with `code`/`message`/`hint`/`retryable`, no prompts, no TTY assumptions.
- **Self-describing** — `codex-audio capabilities --json` returns every command, flag, output schema, exit code and error code.
- **Uses your existing Codex login** — reads `~/.codex/auth.json` (ChatGPT plan); never prints or stores token values.
- **No external audio providers** — only the Codex Sound service.

## Install

```sh
# from source (Go 1.24+)
git clone https://github.com/Lucas-vdr-a11y/codex-audio-cli.git
cd codex-audio-cli
make build          # -> bin/codex-audio
# or: go install github.com/Lucas-vdr-a11y/codex-audio-cli/cmd/codex-audio@latest
```

Or run the installer script (downloads the latest release, verifies its sha256, installs to `~/.local/bin`):

```sh
curl -fsSL https://raw.githubusercontent.com/Lucas-vdr-a11y/codex-audio-cli/main/scripts/install.sh | bash
```

Windows users run `scripts/install.ps1`. Release archives for macOS, Linux and Windows (`amd64`/`arm64`) plus `checksums.txt` are published from `v*` tags; manual download and `PATH` setup for each OS are in [docs/install.md](docs/install.md).

## Quickstart

```sh
codex-audio --version
codex-audio --help
codex-audio capabilities --json                    # full machine-readable contract
codex-audio auth status --json                     # credential check (never prints tokens)

# the service surface, argument-validated by the parser:
codex-audio sound generate --type music --prompt "warm lo-fi piano loop, 60 bpm" --duration 30 --out ./audio --json
codex-audio sound generate --type speech --voice voice_abc123 --prompt "[calm] Welkom." --duration 12 --json
codex-audio sound continue <id> --prompt "bigger drums" --json
codex-audio sound status <id> --json
codex-audio sound get <id> --json
codex-audio sound download <id> --out ./audio --json
codex-audio sound history --query piano --limit 10 --json
codex-audio voices design --prompt "warm Dutch male narrator, 40s" --name narrator --save --json
codex-audio voices list --json
codex-audio voices preview <voice-id> --out ./previews --json
codex-audio voices save <voice-id> --name narrator --json
codex-audio sections <id> --json
codex-audio transcript <id> --words --json
codex-audio usage --json
```

More worked examples: [SKILL.md](SKILL.md) §8 and [docs/usage.md](docs/usage.md) §7.

## Command overview

| Command | What it does |
|---|---|
| `sound generate` | Create audio (`--type music\|sfx\|ambience\|speech`, `--prompt`, `--duration`, `--format`, `--voice`, `--instrumental`, `--language`, `--seed`, `--set`) |
| `sound continue` (`extend`) | Continue/extend an existing generation |
| `sound status` / `sound get` | Poll state / fetch the full record |
| `sound download` | Write a finished generation's audio to disk |
| `sound history` (`search`) | List/search past generations |
| `voices design\|list\|get\|preview\|save\|search` | Design custom voices, browse the catalog, preview, save locally, search |
| `sections` / `transcript` | Structural breakdown and timed transcript of a generation |
| `usage` | Allowance and consumption for the account |
| `auth status` | Credential presence/expiry (never prints tokens) |
| `capabilities` | Machine-readable contract for agents |
| `version` | Version, commit, build date |

Global flags on every command: `--json`, `--quiet`, `--out`, `--auth-file`, `--api-base`, `--timeout`, `--help`, `--version`.

## JSON output

With `--json`, stdout is exactly one JSON document (success or failure) and stderr stays empty:

```json
{ "ok": true, "command": "sound.generate", "data": { }, "meta": { "cli_version": "0.1.0", "elapsed_ms": 12, "exit_code": 0 } }
{ "ok": false, "command": "auth.status", "error": { "code": "not_implemented", "message": "…", "hint": "…", "retryable": false }, "meta": { "exit_code": 3 } }
```

Exit codes: `0` ok · `1` internal · `2` usage · `3` not implemented · `4` auth · `5` permission · `6` not found · `7` rate limited · `8` network/timeout · `9` service/generation failed · `10` protocol · `11` conflict · `130` interrupted.

Full details: [docs/cli-contract.md](docs/cli-contract.md).

## Authentication and credentials

- Reads the Codex login already on this machine: `~/.codex/auth.json` (override with `--auth-file` or `CODEX_AUDIO_AUTH_FILE`).
- Never prints, logs or copies access tokens, refresh tokens, cookies or API keys. `auth status` reports only booleans and expiry timestamps.
- Never writes `~/.codex/auth.json`; a refreshed token goes into the CLI's own private (0600) cache.
- No OpenAI API key, no external audio providers, no running Codex session required.
- This CLI talks to an undocumented ChatGPT backend endpoint using your own login. That is a terms-of-service risk you accept by using it; see [docs/technical-limits.md](docs/technical-limits.md) and [docs/authentication.md](docs/authentication.md).

## Limits at a glance

- Duration 0.1–180 s per generation (hard cap); prior state + extension ≤ 180 s.
- Output is 48 kHz 16-bit stereo WAV; every clip carries a SynthID watermark.
- No voice cloning, no audio uploads/editing, no songs/lyrics/singing, no artist imitation.
- Available on paid ChatGPT plans from Go; each generation and voice creation counts toward the plan's allowance.
- Not part of the public OpenAI API. See [docs/technical-limits.md](docs/technical-limits.md).

## Configuration

Precedence: flag > environment variable > `~/.config/codex-audio/config.json` > built-in default.
Env: `CODEX_AUDIO_HOME`, `CODEX_AUDIO_AUTH_FILE`, `CODEX_AUDIO_API_BASE`, `CODEX_AUDIO_TIMEOUT`, `CODEX_AUDIO_OUT`, `CODEX_AUDIO_JSON`.
Config keys: `auth_file`, `api_base`, `timeout`, `out`, `json`, `quiet`.

## Development

```sh
make help          # list targets
make build         # bin/codex-audio
make test          # go test ./...
make lint          # gofmt check + go vet
make smoke         # contract smoke checks against the built binary
make dist          # cross-compile darwin/linux/windows x amd64/arm64
```

CI runs the same checks on ubuntu-latest, macos-latest and windows-latest (`.github/workflows/ci.yml`).

Repository layout:

```
cmd/codex-audio/      entrypoint
internal/spec/        command tree, flags, output schemas, config/auth model (the contract as data)
internal/cli/         parser, help, capabilities, envelopes, dispatch
internal/errs/        structured error + exit-code table
internal/version/     version vars (ldflags)
docs/                 usage, install, authentication, troubleshooting, limits, CLI contract
scripts/              install.sh (macOS/Linux) and install.ps1 (Windows)
SKILL.md              agent skill guide
```

New commands start in `internal/spec`, which automatically gives them help, validation and `capabilities` output. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Roadmap

- [x] CLI contract, repo skeleton, build/lint/test/CI, `--help`, `--version`, `capabilities --json`
- [x] Documentation: SKILL.md, usage, install, authentication, troubleshooting, limits, changelog
- [ ] Auth layer: read `auth.json`, expiry, refresh, redaction
- [ ] Protocol client for the Sound service
- [ ] `sound generate/continue/status/get/download/history`
- [ ] `voices design/list/get/preview/save/search`
- [ ] `sections`, `transcript`, `usage`
- [x] Release workflow (tag-driven archives + checksums) and installer scripts
- [ ] Live-service test suite (opt-in) and first tagged release

## License

MIT — see [LICENSE](LICENSE).
