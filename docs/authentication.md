# Authentication

`codex-audio` uses the Codex login that is already on the machine. There is no OpenAI API key,
no separate login and no external provider: the CLI reads Codex's own credential file,
`~/.codex/auth.json`, and sends its ChatGPT access token to the hosted Sound backend the same way
Codex does.

This document describes what the CLI reads, how it refreshes an expired token, what it never
does with secrets, and how to recover when credentials are missing or broken.

---

## 1. Where credentials come from

```
--auth-file <path>          (highest precedence)
CODEX_AUDIO_AUTH_FILE
config.json  →  "auth_file"
~/.codex/auth.json          (default)
```

The file is **read-only** for `codex-audio`. It is created and owned by Codex; run
`codex login` (or `codex login --device-auth` on a headless machine) to create or repair it.

### `auth.json` shape (ChatGPT mode)

| Key | Type | Meaning |
|---|---|---|
| `auth_mode` | string | `"chatgpt"` for a ChatGPT-plan login — the only mode the Sound backend accepts. |
| `OPENAI_API_KEY` | `null` | Null in ChatGPT mode. A real `sk-…` key means API-key auth, which the Codex backend rejects. |
| `tokens.access_token` | JWT (string) | The bearer token for every backend call. Lifetime is roughly 10 days; `exp` is the validity signal. |
| `tokens.refresh_token` | opaque string | Used to mint a new access token when it expires. Rotates on refresh. |
| `tokens.id_token` | JWT (string) | Identity JWT (≈1 h lifetime). Carries account and plan claims; its short expiry is **not** a validity signal for API calls. |
| `tokens.account_id` | UUID string | ChatGPT account id, sent as the `chatgpt-account-id` header. |
| `last_refresh` | RFC 3339 timestamp | Informational: when Codex last minted these tokens. Trust the JWT `exp`, not this field. |

The CLI reads the file once per process start and tolerates the file being missing or
unreadable. It never logs, echoes or includes the file's contents in error messages.

---

## 2. What is sent to the backend

Requests to the Sound endpoint carry:

- `Authorization: Bearer <tokens.access_token>`
- `chatgpt-account-id: <tokens.account_id>`
- `originator: codex_cli_rs`
- a Codex-shaped `User-Agent`
- the product SKU header for the Codex route

None of these headers are ever echoed in CLI output, JSON envelopes, error `details` or logs.
The base URL can be overridden with `--api-base` / `CODEX_AUDIO_API_BASE`, but only point it at
a host you trust: the bearer token is sent there.

---

## 3. Token expiry and refresh

- The access token is a JWT; the CLI reads its `exp` claim. When it is expired or about to
  expire (a small proactive window of a few minutes), the CLI refreshes it with the stored
  refresh token.
- Refresh endpoint and flow follow Codex's own login code:
  `POST https://auth.openai.com/oauth/token` with a JSON body
  `{grant_type: "refresh_token", client_id: <Codex OAuth client>, refresh_token: …}`. A
  successful response returns a new `access_token` and may rotate `refresh_token` / `id_token`.
- Refresh happens only when needed: every refresh likely rotates the refresh token, and reusing
  an old refresh token is rejected (`refresh_token_reused`). The CLI does not refresh on 429
  (rate limit) or 403 (plan restriction).
- A single refresh is attempted on an HTTP 401, then the original request is retried once.

### The CLI never writes `~/.codex/auth.json`

`auth.json` is shared with the running Codex app/CLI on the same machine, which writes it under
its own lock. `codex-audio` therefore never modifies it. A refreshed token is stored in the
CLI's **own** private cache file, created with mode `0600`, keyed by a hash of the source
refresh token. When Codex rotates the pair in `auth.json`, the cache entry no longer matches and
the CLI uses the fresh pair from `auth.json` — `auth.json` always wins.

The cache lives next to the CLI's config, as `token-cache.json` in the config home
(`~/.config/codex-audio/token-cache.json`, or `$CODEX_AUDIO_HOME/token-cache.json`; mode `0600`
in a `0700` directory). Entries are keyed by a hash of the source refresh token, so a stale
entry is ignored after Codex logs in or rotates tokens. Deleting the cache is always safe: the
CLI falls back to `auth.json` and refreshes again if needed. (The auth layer is being wired up
alongside this guide — verify the path against the built binary before relying on it.)

---

## 4. Secret handling rules

These are invariants of the product, not preferences:

- **Never printed.** Access token, refresh token, id token, cookies, API keys and
  `Authorization` headers are never written to stdout, stderr, JSON output, logs, error
  messages, error `details` or crash reports.
- **`auth status` reports only booleans and timestamps**: `authenticated`, `auth_file`,
  `auth_file_exists`, `token_present`, `expires_at`, `expired`, `refreshable`, `can_generate`
  and (when present) `account{email, plan, account_id}`.
- **Never written to the shared auth file**, and never copied into the repository, the config
  file, saved voices or prompt files.
- **Never sent anywhere but the backend.** The token goes only to the configured base URL.

For your part: do not paste the contents of `auth.json` into prompts, issues or chat, and do
not commit it (`*.json` credential files are not tracked; `auth.json` and generated audio are
gitignored in this repository).

---

## 5. Checking the login

```sh
codex-audio auth status --json
```

Example (success, fields are illustrative):

```json
{
  "ok": true,
  "command": "auth.status",
  "data": {
    "authenticated": true,
    "auth_file": "~/.codex/auth.json",
    "auth_file_exists": true,
    "account": { "plan": "pro" },
    "token_present": true,
    "expires_at": "2027-01-10T22:00:23Z",
    "expired": false,
    "refreshable": true,
    "can_generate": true
  },
  "meta": { "cli_version": "0.1.0", "elapsed_ms": 4, "exit_code": 0 }
}
```

Use it as a pre-flight check in scripts and agent loops: if `can_generate` is not `true`, stop
and ask the user to log in again rather than starting a generation.

---

## 6. Failure codes (all exit 4)

| Code | Meaning | What to do |
|---|---|---|
| `auth_missing` | No auth file, or it has no token. | Run `codex login` (or `codex login --device-auth` on a headless machine). |
| `auth_expired` | The access token expired and could not be refreshed. | Run `codex login` again. |
| `auth_invalid` | The file is malformed, it holds an API-key login instead of a ChatGPT login, or the service rejected the token. | Check that `auth_mode` is `"chatgpt"` and `OPENAI_API_KEY` is `null`; re-run `codex login`. |
| `auth_refresh_failed` | The refresh request failed and the token was not usable. | Retryable in the transient case; if it persists, run `codex login` (`refresh_token_expired`, `refresh_token_reused`, `refresh_token_invalidated` all require a fresh login). |

Related non-auth failures:

- **`permission_denied` (exit 5, HTTP 403)** — credentials are valid but the account, plan or
  workspace may not use Sound. Do not retry and do not refresh the token; check the plan and
  whether Sound is enabled for the account in Codex.
- **`rate_limited` (exit 7, HTTP 429)** — the plan's usage window is exhausted. Back off, honour
  `Retry-After`, and do not refresh or parallelise.

---

## 7. Headless machines and multiple Codex processes

- On a machine without a browser, log in once with `codex login --device-auth` so Codex writes
  `auth.json`, then run `codex-audio auth status --json` to confirm.
- `codex-audio` does not need a Codex process to be running; it only needs the auth file and
  network access.
- Because the CLI never writes `auth.json` and only refreshes when the token is genuinely
  expired, it stays out of the way of a running Codex app/CLI. If Codex itself logs in again,
  the CLI picks up the new tokens on its next run.

---

## 8. Why no API key?

The Sound capability exists only inside ChatGPT/Codex; it is not part of the public OpenAI API,
and there is no API-key route to it. Credentials therefore come exclusively from the ChatGPT
login Codex stores in `auth.json`. Passing a `sk-…` key or an API-key `auth.json` will fail with
`auth_invalid`.

See [technical-limits.md](technical-limits.md) for the terms-of-service note about using this
undocumented backend route with your own login.
