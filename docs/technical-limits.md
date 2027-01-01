# Technical and service limits

`codex-audio` exposes the **OpenAI Codex "Sound"** audio-generation capability — the same
feature available inside ChatGPT and Codex. This page lists what the service can and cannot do,
what the account plan allows, and the honest caveats that come with using an undocumented
backend route. All values below are taken from the project's research specs
(`specs/sound-protocol-static.md`, `specs/sound-feature-surface.md`, `specs/auth.md`) on
2027-01-01, with their evidence labels:

- **[DOC]** — official OpenAI documentation (help centre, release notes, system card,
  announcement).
- **[PLUGIN]** — OpenAI-authored Sound tool schema and skill text shipped in the Codex
  `audiogen` plugin / `connector_openai_audiogen` App.
- **[THIRD]** — third-party reverse engineering and community clients, not OpenAI-published.

Where a limit is only claimed by [THIRD] sources, treat it as a convention that can change.

---

## 1. What Sound is, and the terms-of-service caveat

- Sound is a ChatGPT-hosted App connector (`connector_openai_audiogen`, display name **Sound**)
  served by ChatGPT's hosted Apps MCP server at
  `https://chatgpt.com/backend-api/ps/mcp`, spoken to over JSON-RPC / Streamable HTTP with the
  ChatGPT access token from `~/.codex/auth.json`. There is no public REST API for it. [PLUGIN]
  [THIRD]
- **It is not part of the public OpenAI API.** OpenAI documents Sound only as a ChatGPT and
  Codex feature; the API has no audio-generation endpoint for it, and no OpenAI API key works
  here. [DOC]
- **The endpoint is undocumented and internal.** Its paths, headers, request and response
  shapes are not covered by any API stability guarantee. OpenAI can change, restrict or remove
  it at any time — the CLI surfaces shape changes as `protocol_error` (exit 10) and disabled
  access as `permission_denied` (exit 5) or `rate_limited` (exit 7).
- **ToS risk is yours to accept.** `codex-audio` reuses your own ChatGPT login against the same
  backend route the Codex client uses. Whether automated use of this route is covered by the
  OpenAI terms for your account is not something this project can decide for you. The project
  ships on the basis that you accept that risk. Do not use it to resell access, to build a
  competing product, or with someone else's credentials.
- **No service guarantee.** No SLA, no uptime promise, no published rate limits. The CLI never
  retries in a loop and never parallelises generations for you.
- **Not AI-training or content-policy bypass.** Input and output are screened by OpenAI's
  classifiers; refusals are expected behaviour, not bugs in the CLI. [DOC]

Because the route is undocumented, wire-level details in this repository's docs are pinned in
the protocol spec rather than here. If behaviour differs from what this page says, the binary
and the service win.

---

## 2. What the service can generate

| Audio type | Supported? | Notes |
|---|---|---|
| Instrumental music | Yes [DOC] | Music beds and loops, no standalone songs. |
| Sound effects / Foley | Yes [DOC] | One-shot or short effects. |
| Ambience / soundscapes | Yes [DOC] | Beds and loops. |
| Speech: dialogue and narration | Yes [DOC] | Uses a selected synthetic voice; the system is designed to vocalise a user-supplied script and cannot reliably generate speech without one. |
| Songs, lyrics, singing | **No** [DOC] | Not supported. |
| Artist-style imitation | **No** [DOC] | Not supported. |
| Audio editing, denoise, reference audio | **No** [DOC] | Sound generates new audio; it does not edit existing recordings and does not accept audio uploads for reference. |
| Voice cloning from a recording | **No** [DOC] | Voices are designed from text descriptions only. |

In Codex, dry speech is rendered on its own track and background audio is generated separately,
to be mixed locally. [THIRD]

---

## 3. Length and duration limits

| Limit | Value | Evidence |
|---|---|---|
| Duration per generation | 0.1–180 s, in 0.1 s steps | [PLUGIN] |
| Hard cap | **180 s** per generation | [PLUGIN] |
| Total with a continuation | prior state + new clip ≤ 180 s | [THIRD] |
| Context heard on continuation | last 30 s of the prior audio | [THIRD] |
| Continuation output | only the **new segment**, not a joined file | [THIRD] |
| Typical render time | seconds to well under a minute for short clips; the CLI default command timeout is `10m` | product default |

Exceeding the total during a continuation is rejected by the service (`duration_exceeded`). To
build a longer piece, generate it directly up to 180 s instead of chaining past the cap.

There is no built-in stitching, format conversion or loudness normalisation in the CLI beyond
the download itself.

---

## 4. Audio format

- The service returns **48 kHz, 16-bit PCM stereo WAV** — the original file, roughly 192 kB per
  second (20 s ≈ 3.84 MB). [THIRD] (derived from observed byte counts)
- The CLI also writes the matching **`.dat` continuation state** returned with each completed
  generation when it is downloaded; it is signed and encrypted for the account that generated
  it. [PLUGIN] [THIRD]
- MP3 or another container is not produced by the Sound service; any such conversion is a local
  transcode (e.g. with `ffmpeg`) done by the user. The CLI's `--format` flag exists in the
  contract; accepted values are pinned in the protocol spec — verify them against the binary
  before relying on them.

---

## 5. Parameter limits (per generation)

| Parameter | Limit / range | Evidence |
|---|---|---|
| Description / prompt | 1–4,000 characters | [PLUGIN] |
| `genres`, `instruments`, `keywords` | up to 5 each, 4,000 characters each | [PLUGIN] |
| `language` | BCP-47-style hint; a hint for the script language, not a translation switch | [PLUGIN] |
| `seed` | 0 … 9007199254740991; similar, not bit-identical, takes | [PLUGIN] |
| `n_steps` (sampling) | 1–128 | [PLUGIN] |
| `s_churn` (sampling) | 0–100 | [PLUGIN] |
| `audio_guidance` (sampling) | 0–5, or phases | [PLUGIN] |
| Sections / transcript rows | client-side convention up to 64 timed sections; the service schema allows more | [PLUGIN]/[THIRD] |
| Retry of an unconfirmed task | once, within 10 minutes, with identical arguments | [PLUGIN] |

The CLI exposes the core parameters as flags (`--duration`, `--language`, `--seed`,
`--instrumental`, `--voice`) and passes anything else through `--set key=value` where the
protocol spec allows it.

---

## 6. Voices

- **Catalog voices**: the Sound service ships a public voice catalog (VoiceCaster) reachable
  through `voices list --source service`, `voices search`, `voices get` and auditioned with
  `voices preview`. [PLUGIN] [THIRD]
- **Custom voices** are designed from a text description (`voices design --prompt "…"`), not
  cloned from recordings. A created voice returns an id used as `--voice` for speech.
  [PLUGIN]/[THIRD]
- **Saved custom voices** live in the account's private library; third-party clients observed a
  small personal library (around 1–10 voices) and **no way to delete** a voice through the
  service. Design deliberately. [THIRD]
- **Creating a voice consumes subscription quota**, and so does a preview render.
- Accent, emotion, intonation, timbre and tempo are not structured fields in the Sound schema;
  express them in the voice description and in bracketed directions in the speech text (for
  example `[quietly] Hello.`). [PLUGIN]/[THIRD]
- Locally saved names (`voices save <id> --name <name>`) are a CLI convenience only; they map a
  short name to a voice id and never leave the machine.

---

## 7. Plan availability, quota and retention

| Item | Value | Evidence |
|---|---|---|
| Plans | All paid ChatGPT plans, starting with Go; ChatGPT Work needs higher reasoning (not Instant); Codex | [DOC] |
| Global availability | Yes; enabled by default for eligible users | [DOC] |
| Quota | "Usage limits apply"; no published numbers. Each generation and each voice creation consumes subscription allowance. | [DOC]/[THIRD] |
| Rate limiting | HTTP 429 when throttled or out of allowance; honour `Retry-After`, back off, do not parallelise | contract |
| Result retention | Normally about 7 days for results not saved as clips; longer for clips saved to Codex Library/Drive | [PLUGIN]/[THIRD] |
| Task ids | Valid for a while after completion (observed ≥ 24 h by one gateway proxy); `sound get` recovers a result without re-rendering while retained | [THIRD] |
| Privacy | Clips and prompts are saved in the account's private history; `.dat` continuation state is private and account-bound | [PLUGIN]/[THIRD] |
| Watermark | Every clip contains a **SynthID** watermark (Google DeepMind); verification tooling is public | [DOC] |
| Safety screening | Input classifier on prompt/transcript/voice directions, output classifier on rendered audio; rejections are normal | [DOC] |

`codex-audio usage --json` reports what the service exposes about the account's allowance and
consumption; exact counters are pinned in the protocol spec.

---

## 8. Content policy and safety

- The service screens inputs (prompt text, transcripts, voice descriptions) and rendered
  output. A rejected request fails with a content-policy error; rephrasing is the fix, and
  repeated identical attempts will keep failing.
- Do not try to generate voices of real, identifiable people, impersonations, or artist-style
  imitations: that is against the feature's documented boundaries [DOC] and will usually be
  refused.
- Do not attempt to strip or defeat the SynthID watermark.
- Every generated clip is watermarked, which is relevant if you distribute the audio: make sure
  the watermark and OpenAI's usage terms suit your use case.

---

## 9. Known limitations of the CLI itself

- **Single generation at a time.** The CLI makes no parallel requests; running several
  generations at once is a good way to hit the rate limit.
- **No editing.** There is no way to modify an existing clip in place; `sound continue` creates
  a new segment from the prior state, and everything else is a new generation.
- **No stitching or transcoding.** Stitch segments or convert formats with your own tools.
- **Not a Codex replacement.** The CLI does not run Codex, does not start sessions, and does
  not use the public OpenAI API.
- **Undocumented upstream.** If OpenAI changes the endpoint, the CLI reports `protocol_error`
  (exit 10) until it is updated. Nothing here is a stable public API contract.
- **Where the specs say "pinned in specs/protocol.md"** (accepted `--format` values, `--set`
  keys, poll interval, file naming, token cache path), verify against the built binary before
  release.

---

## 10. Related documents

- [usage.md](usage.md) — commands and examples
- [authentication.md](authentication.md) — credentials, refresh, secret rules
- [troubleshooting.md](troubleshooting.md) — error codes and fixes
- [cli-contract.md](cli-contract.md) — the CLI's stable machine contract
