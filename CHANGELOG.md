# Changelog

All notable changes to `codex-audio` are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [Semantic Versioning](https://semver.org/). Pre-release versions carry the `-dev` suffix
until the first tagged release.

## [Unreleased]

### Removed

- Test tooling removed on request: `e2e/`, the `internal/**/*_test.go` unit tests, `tools/probe/mcp_probe.mjs`, the
  Make targets `test`, `test-live`, `test-race`, `cover` and `smoke`, the CI test and smoke steps, and the
  test references in the docs.

### Added

- Project-scoped integration for coding agents: `AGENTS.md`, `CLAUDE.md` + `.claude/skills/codex-audio/`,
  `GEMINI.md`, `.github/copilot-instructions.md`, `.github/instructions/codex-audio.instructions.md`,
  `.cursor/rules/codex-audio.mdc`, `.windsurf/rules/codex-audio.md`, `.clinerules/codex-audio.md`,
  `.roo/rules/codex-audio.md`, `.kilocode/rules/codex-audio.md`, `.continue/rules/codex-audio.md`,
  `.amazonq/rules/codex-audio.md`, `.junie/guidelines.md`, `CONVENTIONS.md`, `.rules`, `.goosehints`.

### Fixed

- `sound get <id>` now returns the full `SoundGeneration` for a generation made through this CLI:
  the metadata (type, prompt, voice, params, parent_id, timestamps) is persisted in
  `$CODEX_AUDIO_HOME/generations.json` at creation time and merged with the live service receipt.
  The `type` fallback that relabelled every record as `sfx` is gone; for ids this CLI did not
  create, unreported fields are omitted rather than invented.
- `sound continue` inherits the source generation's type instead of labelling every continuation
  `sfx`.
- Downloaded files use the real type prefix (`<type>-<seconds>s-<hex>.wav` / `.dat`) instead of
  always `music-`.
- The missing-voice hint for `--type speech` suggests the existing flag
  (`voices list --source service --json`) instead of `--service`.
- `voices get <id>` now reports `source` (`service` or `custom`).
- `sound history` items are documented and schema'd as a reduced listing record
  (`GenerationSummary`: id, status, prompt, created_at), matching what the service returns.
- `scripts/install.sh` and `scripts/install.ps1` download release assets through the GitHub API,
  so installs work from private repositories too.
- POSIX file-mode assertions in the tests are skipped on Windows, where mode bits always report
  `0666`, so CI is green on ubuntu, macOS and Windows.

### Added

- `e2e/live_test.go` — opt-in live end-to-end suite against the real Sound service, gated by
  `CODEX_AUDIO_LIVE=1` and run with `make test-live`. It builds the binary and verifies the
  `--json` envelopes, exit codes, downloaded WAVs and `.dat` files across auth status, generation
  (music, sfx, ambience, speech with a designed voice), continuation, status/get/download,
  history and the voices commands, with a 12-call quota ceiling. Plain `make test` stays
  hermetic: every live test is skipped without the gate, so no network or credentials are needed.
- Documentation updates: README and CONTRIBUTING describe the live suite and how to run it
  (about 8 real generation calls per run, quota-consuming); `docs/usage.md` and `SKILL.md`
  document that VoiceCaster previews return 48 kHz mono 32-bit float WAV (format 3) while
  generated clips are 48 kHz stereo PCM16; `docs/troubleshooting.md` explains retrying a failed
  signed-URL download with `sound download <id>`.
- Complete documentation set:
  - `SKILL.md` — agent-oriented skill guide (install, auth check, every command and flag, JSON
    envelope, exit codes, error handling, worked examples, limits, troubleshooting, security
    rules).
  - `docs/usage.md` — full user guide: invocation model, global flags, configuration and
    environment, every command with flags and output schema, envelope, exit codes, examples.
  - `docs/install.md` — installing the release binary and building from source on macOS, Linux
    and Windows, `PATH` setup, verification, update and uninstall.
  - `docs/authentication.md` — how the CLI uses `~/.codex/auth.json`, token refresh, the
    CLI's own private token cache, secret-handling rules and auth failure codes.
  - `docs/troubleshooting.md` — symptom- and exit-code-based troubleshooting.
  - `docs/technical-limits.md` — service capabilities, 180 s cap, no cloning, SynthID
    watermark, plan and quota limits, undocumented-endpoint and terms-of-service caveat.
- `CHANGELOG.md` (this file).
- `README.md`: documentation index, updated status and quickstart pointing at the new guides.

### Changed

- Runtime wired to the real Sound service: the ChatGPT-hosted MCP endpoint
  (`/backend-api/ps/mcp`), the `~/.codex/auth.json` credential flow with the CLI's own private
  token cache, the Codex file upload used for `.dat` continuation state, and all 16 handlers
  (`sound *`, `voices *`, `auth status`, plus `sections`, `transcript` and `usage` answering
  `not_implemented`, exit 3). Contract docs and `SKILL.md` describe the live behaviour; the
  current status is documented in README and `docs/usage.md`.
- CI: the release workflow uses current artifact action releases.
- `docs/cli-contract.md` and docs aligned with the wired runtime (`--out` behaviour, status,
  `voices --source`).

## [0.1.0] - 2027-01-01 (skeleton)

### Added

- CLI contract as data in `internal/spec`: command tree, typed flags, enums, defaults, output
  schemas, configuration model and auth model. Help text and `capabilities --json` are
  generated from it.
- Command tree: `version`, `capabilities`, `auth status`, `sound generate|continue|status|get|
  download|history`, `voices design|list|get|preview|save|search`, `sections`, `transcript`,
  `usage`, plus aliases `sound extend` and `sound search`.
- Global flags `--json`, `--quiet/-q`, `--out`, `--auth-file`, `--api-base`, `--timeout`,
  `--version`, `--help/-h`, accepted before or after the command.
- Structured error model (`internal/errs`): error codes, exit-code table, `retryable` defaults,
  hints and small `details` objects.
- JSON output envelope for success and failure, with one JSON document on stdout and empty
  stderr under `--json` (also via `CODEX_AUDIO_JSON=1`).
- `capabilities [--json] [--command <path>]`: machine-readable contract with commands, flags,
  envelopes, exit codes, error codes, configuration, auth model and output schemas.
- Go build with no third-party dependencies: `Makefile` targets `build`, `install`, `test`,
  `test-race`, `cover`, `vet`, `fmt`, `fmt-check`, `lint`, `smoke`, `dist`, `clean`, `help`.
- GitHub Actions CI on ubuntu-latest, macos-latest and windows-latest: module tidy check,
  `gofmt`, `go vet`, tests, build, contract smoke checks and cross-compilation of all six
  targets.
- Tag-driven release workflow (`.github/workflows/release.yml`): a `v*` tag builds the six
  static binaries, packages checksummed archives (`codex-audio_<os>_<arch>.tar.gz` / `.zip`),
  verifies the packaged Linux binary and publishes a GitHub release (prereleases for hyphenated
  tags).
- Installer scripts `scripts/install.sh` (macOS/Linux) and `scripts/install.ps1` (Windows):
  download the matching archive, verify its sha256 against `checksums.txt` and install the
  binary onto `PATH`.
- `docs/cli-contract.md` — the published CLI contract (copy of the project spec).
- MIT license and `CONTRIBUTING.md`.

### Not yet implemented

- Everything that talks to the Sound service: `auth status`, `sound *`, `voices *`, `sections`,
  `transcript`, `usage`. These commands validate their arguments and then answer
  `not_implemented` (exit 3). No placeholder results are produced.
