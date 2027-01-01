---
applyTo: "**"
---

# codex-audio — audio generation CLI

This repo ships `codex-audio`, a standalone CLI that generates music, sound effects, ambience and
speech with the OpenAI Codex Sound service and manages voices and generations.

- Build: `make build` → `./bin/codex-audio` (or `scripts/install.sh` for a release binary).
- Read `SKILL.md` (full guide) and `docs/usage.md` before using it.
- Auth: reads the existing Codex login at `~/.codex/auth.json`; never print or copy token values.
- Every command supports `--json` (one envelope on stdout) and stable exit codes; discover
  everything with `codex-audio capabilities --json`.

