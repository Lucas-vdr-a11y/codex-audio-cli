#!/usr/bin/env node
// Standalone live probe for the hosted Sound MCP endpoint.
//
// Speaks MCP Streamable HTTP to https://chatgpt.com/backend-api/ps/mcp using the
// ChatGPT login in ~/.codex/auth.json (read in memory, never written, never printed).
// Zero dependencies; Node 20+.
//
// Commands:
//   handshake  [--protocol <ver>] [--no-sku] [--no-account] [--no-originator]
//   list-tools [--out <file>]
//   call <tool> ['{"json":"args"}'] [--no-meta] [--out <file>]
//   upload <local-file> [--dat <name>]
//   meta-check
//   full [--out <file>]
//
// Every command prints one JSON summary on stdout. Signed URLs are redacted to
// origin+pathname (their query string is never printed or saved).

import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import crypto from "node:crypto";

const HOME = os.homedir();
const AUTH_PATH = process.env.CODEX_AUTH_FILE || path.join(HOME, ".codex", "auth.json");
const WORK_DIR = process.env.PROBE_WORK_DIR || path.join(HOME, ".capy", "work", "codex10");
const TOKEN_CACHE = path.join(WORK_DIR, "token-cache.json");

export const BASE_URL = "https://chatgpt.com/backend-api";
export const MCP_URL = `${BASE_URL}/ps/mcp`;
export const TOKEN_URL = "https://auth.openai.com/oauth/token";
export const CLIENT_ID = "app_EMoamEEZ73f0CkXaXp7hrann";
export const ORIGINATOR = "codex_cli_rs";
export const USER_AGENT = `codex_cli_rs/0.179.0 (Mac OS 15.6.0; arm64) codex-audio-cli-probe`;
export const DEFAULT_PROTOCOL = "2025-06-18";
export const CLIENT_INFO = { name: "codex-audio-cli-probe", version: "0.1.0" };

// ---------- auth ----------

function b64urlDecode(s) {
  return Buffer.from(s.replace(/-/g, "+").replace(/_/g, "/"), "base64").toString("utf8");
}

export function decodeJwt(token) {
  try {
    const parts = token.split(".");
    if (parts.length !== 3) return null;
    return JSON.parse(b64urlDecode(parts[1]));
  } catch {
    return null;
  }
}

export function jwtExpiryMs(token) {
  const c = decodeJwt(token);
  return c && typeof c.exp === "number" ? c.exp * 1000 : null;
}

export function loadAuth() {
  const raw = fs.readFileSync(AUTH_PATH, "utf8");
  const data = JSON.parse(raw);
  const tokens = data.tokens || {};
  const claims = decodeJwt(tokens.access_token || "") || {};
  const authClaims = claims["https://api.openai.com/auth"] || {};
  const accountId =
    tokens.account_id ||
    authClaims.chatgpt_account_id ||
    (decodeJwt(tokens.id_token || "") || {})["https://api.openai.com/auth"]?.chatgpt_account_id ||
    null;
  return {
    authMode: data.auth_mode || null,
    accessToken: tokens.access_token || null,
    refreshToken: tokens.refresh_token || null,
    idToken: tokens.id_token || null,
    accountId,
    planType: authClaims.chatgpt_plan_type || null,
    lastRefresh: data.last_refresh || null,
  };
}

function cacheKey(auth) {
  return crypto.createHash("sha256").update(auth.refreshToken || "").digest("hex").slice(0, 16);
}

function readCachedToken(auth) {
  try {
    const c = JSON.parse(fs.readFileSync(TOKEN_CACHE, "utf8"));
    const entry = c[cacheKey(auth)];
    if (!entry) return null;
    const exp = jwtExpiryMs(entry.access_token);
    if (!exp || exp < Date.now() + 120_000) return null;
    return entry;
  } catch {
    return null;
  }
}

function writeCachedToken(auth, entry) {
  try {
    fs.mkdirSync(WORK_DIR, { recursive: true, mode: 0o700 });
    let c = {};
    try {
      c = JSON.parse(fs.readFileSync(TOKEN_CACHE, "utf8"));
    } catch {}
    c[cacheKey(auth)] = entry;
    const tmp = `${TOKEN_CACHE}.tmp-${process.pid}`;
    fs.writeFileSync(tmp, JSON.stringify(c), { mode: 0o600 });
    fs.renameSync(tmp, TOKEN_CACHE);
  } catch {}
}

async function refreshToken(auth) {
  const res = await fetch(TOKEN_URL, {
    method: "POST",
    headers: { "Content-Type": "application/json", "User-Agent": USER_AGENT, originator: ORIGINATOR },
    body: JSON.stringify({
      grant_type: "refresh_token",
      client_id: CLIENT_ID,
      refresh_token: auth.refreshToken,
      refresh_reason: "proactive_expiry",
    }),
    signal: AbortSignal.timeout(45_000),
  });
  const text = await res.text();
  if (!res.ok) throw new Error(`refresh failed: HTTP ${res.status}`);
  const tok = JSON.parse(text);
  const entry = {
    access_token: tok.access_token,
    refresh_token: tok.refresh_token || auth.refreshToken,
    id_token: tok.id_token || auth.idToken,
    expires_at: tok.expires_in ? Date.now() + tok.expires_in * 1000 : jwtExpiryMs(tok.access_token),
  };
  writeCachedToken(auth, entry);
  return entry;
}

export async function getToken(auth) {
  const cached = readCachedToken(auth);
  if (cached) return { token: cached.access_token, source: "cache", accountId: auth.accountId };
  const exp = jwtExpiryMs(auth.accessToken || "");
  if (exp && exp > Date.now() + 120_000) return { token: auth.accessToken, source: "auth.json", accountId: auth.accountId };
  const t = await refreshToken(auth);
  return { token: t.access_token, source: "refresh", accountId: auth.accountId };
}

// ---------- redaction / summarising ----------

export function redactUrl(u) {
  try {
    const url = new URL(u);
    const keys = [...url.searchParams.keys()];
    return `${url.origin}${url.pathname}${keys.length ? "?" + keys.map((k) => `${k}=<redacted>`).join("&") : ""}`;
  } catch {
    return "<url>";
  }
}

export function sasExpiry(u) {
  try {
    const url = new URL(u);
    const se = url.searchParams.get("se") || url.searchParams.get("expiry") || url.searchParams.get("exp");
    if (!se) return null;
    const d = new Date(se);
    if (Number.isNaN(d.getTime())) return null;
    return { expiresAt: d.toISOString(), ttlSeconds: Math.round((d.getTime() - Date.now()) / 1000) };
  } catch {
    return null;
  }
}

export function redactDeep(v, depth = 0) {
  if (typeof v === "string") {
    if (/^https?:\/\//i.test(v)) return redactUrl(v);
    return v;
  }
  if (Array.isArray(v)) return v.map((x) => redactDeep(x, depth + 1));
  if (v && typeof v === "object") {
    const out = {};
    for (const [k, val] of Object.entries(v)) {
      if (k.startsWith("openai/downloadUrl") && typeof val === "string") {
        out[k] = redactUrl(val);
        const ex = sasExpiry(val);
        if (ex) out["_sas_expiry"] = ex;
      } else out[k] = redactDeep(val, depth + 1);
    }
    return out;
  }
  return v;
}

function truncateDeep(v, { maxArray = 2, maxString = 600, maxDepth = 6, depth = 0 } = {}) {
  if (typeof v === "string") return v.length > maxString ? v.slice(0, maxString) + `…(${v.length})` : v;
  if (depth >= maxDepth) return "…";
  if (Array.isArray(v)) {
    const head = v.slice(0, maxArray).map((x) => truncateDeep(x, { maxArray, maxString, maxDepth, depth: depth + 1 }));
    if (v.length > maxArray) head.push(`…(${v.length} items)`);
    return head;
  }
  if (v && typeof v === "object") {
    const out = {};
    for (const [k, val] of Object.entries(v)) out[k] = truncateDeep(val, { maxArray, maxString, maxDepth, depth: depth + 1 });
    return out;
  }
  return v;
}

// ---------- HTTP transport ----------

function commonHeaders(tokenInfo, opts = {}) {
  const headers = {
    Authorization: `Bearer ${tokenInfo.token}`,
    originator: ORIGINATOR,
    "User-Agent": USER_AGENT,
    "X-OpenAI-Product-Sku": "codex",
  };
  if (tokenInfo.accountId && !opts.noAccount) headers["chatgpt-account-id"] = tokenInfo.accountId;
  if (opts.noSku) delete headers["X-OpenAI-Product-Sku"];
  if (opts.noOriginator) delete headers.originator;
  return headers;
}

export function parseSse(text) {
  const events = [];
  let data = [];
  const flush = () => {
    if (!data.length) return;
    const s = data.join("\n");
    data = [];
    try {
      events.push(JSON.parse(s));
    } catch {
      events.push({ __unparsed: s.slice(0, 300) });
    }
  };
  for (const line of text.split(/\r?\n/)) {
    if (line === "") {
      flush();
      continue;
    }
    if (line.startsWith(":")) continue;
    const m = /^([^:]+):\s?(.*)$/.exec(line);
    if (!m) continue;
    if (m[1] === "data") data.push(m[2]);
  }
  flush();
  return events;
}

export class McpClient {
  constructor(tokenInfo, { opts = {}, protocol = DEFAULT_PROTOCOL, callMeta = "default" } = {}) {
    this.tokenInfo = tokenInfo;
    this.opts = opts;
    this.offeredProtocol = protocol;
    this.protocolVersion = null;
    this.sessionId = null;
    this.nextId = 1;
    this.callMeta = callMeta;
    this.trace = [];
    this.lastInit = null;
  }

  async post(body, { timeoutMs = 180_000, extraHeaders = {} } = {}) {
    const headers = {
      ...commonHeaders(this.tokenInfo, this.opts),
      "Content-Type": "application/json",
      Accept: "application/json, text/event-stream",
      ...extraHeaders,
    };
    if (this.sessionId) headers["Mcp-Session-Id"] = this.sessionId;
    if (this.protocolVersion) headers["MCP-Protocol-Version"] = this.protocolVersion;
    const t0 = Date.now();
    let res;
    try {
      res = await fetch(MCP_URL, { method: "POST", headers, body: JSON.stringify(body), signal: AbortSignal.timeout(timeoutMs) });
    } catch (e) {
      const err = { transportError: `${e.name}: ${e.message}`, ms: Date.now() - t0 };
      this.trace.push({ method: body.method, ...err });
      throw new Error(`transport error on ${body.method}: ${e.message}`);
    }
    const text = await res.text();
    const ms = Date.now() - t0;
    const ct = res.headers.get("content-type") || "";
    const respSession = res.headers.get("mcp-session-id");
    if (respSession && !this.sessionId) this.sessionId = respSession;
    let messages = [];
    if (ct.includes("text/event-stream")) messages = parseSse(text);
    else if (text.trim()) {
      try {
        const p = JSON.parse(text);
        messages = Array.isArray(p) ? p : [p];
      } catch {
        messages = [{ __unparsed: text.slice(0, 300) }];
      }
    }
    const entry = {
      method: body.method,
      id: body.id ?? null,
      status: res.status,
      contentType: ct,
      sse: ct.includes("text/event-stream"),
      ms,
      responseHeaders: {
        "mcp-session-id": respSession,
        "mcp-protocol-version": res.headers.get("mcp-protocol-version"),
        "content-type": ct,
        "retry-after": res.headers.get("retry-after"),
        "cf-ray": res.headers.get("cf-ray") ? true : undefined,
        "x-request-id": res.headers.get("x-request-id") ? true : undefined,
      },
      messageCount: messages.length,
      messageKinds: messages.map((m) => (m.error ? "error" : m.method ? `notification:${m.method}` : m.result ? "result" : "other")),
    };
    this.trace.push(entry);
    return { status: res.status, headers: res.headers, ct, ms, text, messages, entry };
  }

  async rpc(method, params, { timeoutMs = 180_000, extraHeaders = {} } = {}) {
    const id = this.nextId++;
    const body = { jsonrpc: "2.0", id, method };
    if (params !== undefined) body.params = params;
    const r = await this.post(body, { timeoutMs, extraHeaders });
    const msg = r.messages.find((m) => m && m.id === id);
    if (!msg) {
      const e = new Error(`no JSON-RPC response for ${method} (HTTP ${r.status})`);
      e.detail = { status: r.status, ct: r.ct, textHead: r.text.slice(0, 300), messages: r.messages.slice(0, 3) };
      throw e;
    }
    if (msg.error) {
      const e = new Error(`JSON-RPC error on ${method}: ${msg.error.message || JSON.stringify(msg.error)}`);
      e.rpcError = msg.error;
      e.httpStatus = r.status;
      throw e;
    }
    return { result: msg.result, raw: msg, http: r };
  }

  async notify(method, params) {
    const body = { jsonrpc: "2.0", method };
    if (params !== undefined) body.params = params;
    const r = await this.post(body, { timeoutMs: 30_000 });
    return { status: r.status, ct: r.ct, ms: r.ms, entry: r.entry, textHead: r.text.slice(0, 200) };
  }

  async initialize(extra = {}) {
    const params = {
      protocolVersion: this.offeredProtocol,
      capabilities: {},
      clientInfo: CLIENT_INFO,
      ...extra,
    };
    const { result, http } = await this.rpc("initialize", params);
    this.protocolVersion = result?.protocolVersion || this.offeredProtocol;
    this.initResult = result;
    this.initHttp = http;
    return result;
  }

  async initialized() {
    return this.notify("notifications/initialized");
  }

  async listTools(extraParams = {}) {
    const { result, http } = await this.rpc("tools/list", { ...extraParams });
    return { result, http };
  }

  toolCallMeta() {
    if (this.callMeta === "none") return undefined;
    const callId = `call_probe_${crypto.randomBytes(12).toString("hex")}`;
    return { callId, _codex_apps: { call_id: callId } };
  }

  async callTool(name, args, { timeoutMs = 300_000, meta = undefined, useMeta = true } = {}) {
    const params = { name, arguments: args ?? {} };
    const m = meta !== undefined ? meta : useMeta ? this.toolCallMeta() : undefined;
    if (m) params._meta = m;
    const t0 = Date.now();
    const { result, http } = await this.rpc("tools/call", params, { timeoutMs });
    return { result, ms: Date.now() - t0, httpStatus: http.status, sse: http.ct.includes("text/event-stream") };
  }
}

// ---------- result summarising ----------

export function summarizeToolResult(result, opts = {}) {
  if (!result || typeof result !== "object") return result;
  const out = { isError: result.isError ?? null, structuredContent: result.structuredContent ?? null, content: [] };
  for (const item of result.content || []) {
    if (item.type === "resource_link") {
      const url = item._meta?.["openai/downloadUrl"];
      out.content.push({
        type: "resource_link",
        uri: item.uri,
        name: item.name,
        mimeType: item.mimeType,
        size: item.size,
        metaKeys: item._meta ? Object.keys(item._meta) : [],
        downloadUrl: url ? redactUrl(url) : null,
        downloadHost: url ? new URL(url).host : null,
        sasExpiry: url ? sasExpiry(url) : null,
      });
    } else if (item.type === "text") {
      out.content.push({ type: "text", text: item.text?.slice(0, 800) });
    } else if (item.type === "resource") {
      out.content.push({ type: "resource", uri: item.resource?.uri, mimeType: item.resource?.mimeType, textHead: item.resource?.text?.slice?.(0, 200) });
    } else {
      out.content.push({ type: item.type, keys: Object.keys(item) });
    }
  }
  if (result._meta) out.meta = truncateDeep(result._meta, { maxArray: 2, maxString: 600 });
  if (result.structuredContent !== undefined && result.structuredContent !== null) {
    out.structuredContent = truncateDeep(result.structuredContent, { maxArray: opts.maxArray ?? 2, maxString: opts.maxString ?? 600 });
    out.structuredContentShape = shapeOf(result.structuredContent);
  }
  return out;
}

export function shapeOf(v, depth = 0) {
  if (v === null) return "null";
  if (Array.isArray(v)) {
    return depth > 3 ? "array" : `array(${v.length})${v.length ? " of " + shapeOf(v[0], depth + 1) : ""}`;
  }
  if (typeof v === "object") {
    if (depth > 3) return "object";
    const o = {};
    for (const [k, val] of Object.entries(v)) o[k] = shapeOf(val, depth + 1);
    return o;
  }
  return typeof v;
}

export function extractTaskId(result) {
  for (const item of result?.content || []) {
    if (item.type === "text") {
      const m = /Task ID:\s*((?:ag|audiogen)_[a-f0-9]{32})/.exec(item.text || "");
      if (m) return m[1];
    }
  }
  return null;
}

export function extractDownloadUrl(result, ext) {
  for (const item of result?.content || []) {
    if (item.type === "resource_link") {
      const url = item._meta?.["openai/downloadUrl"];
      if (!url) continue;
      const name = item.name || "";
      if (!ext || name.toLowerCase().endsWith(ext) || (item.mimeType || "").includes(ext)) return { url, item };
    }
  }
  return null;
}

export async function headUrl(url) {
  const t0 = Date.now();
  try {
    const res = await fetch(url, { method: "HEAD", redirect: "manual", signal: AbortSignal.timeout(30_000) });
    return {
      status: res.status,
      ms: Date.now() - t0,
      contentLength: res.headers.get("content-length"),
      contentType: res.headers.get("content-type"),
      lastModified: res.headers.get("last-modified"),
      etag: res.headers.get("etag") ? true : undefined,
      xMsExpiry: res.headers.get("x-ms-expiry-time") || undefined,
      server: res.headers.get("server"),
    };
  } catch (e) {
    return { status: 0, error: `${e.name}: ${e.message}` };
  }
}

// ---------- files upload flow (source_state) ----------

async function authedFetch(tokenInfo, pathname, { method = "GET", body, headers = {}, timeoutMs = 120_000 } = {}) {
  const h = { ...commonHeaders(tokenInfo), ...headers };
  if (body !== undefined && !h["Content-Type"]) h["Content-Type"] = "application/json";
  const t0 = Date.now();
  const res = await fetch(`${BASE_URL}/${pathname.replace(/^\/+/, "")}`, {
    method,
    headers: h,
    body: body === undefined ? undefined : typeof body === "string" || Buffer.isBuffer(body) ? body : JSON.stringify(body),
    signal: AbortSignal.timeout(timeoutMs),
  });
  const text = await res.text();
  return { status: res.status, ct: res.headers.get("content-type") || "", text, ms: Date.now() - t0 };
}

export async function uploadFile(tokenInfo, localPath, { extraCreate = {} } = {}) {
  const data = fs.readFileSync(localPath);
  const fileName = path.basename(localPath);
  const created = await authedFetch(tokenInfo, "/files", {
    method: "POST",
    body: { file_name: fileName, file_size: data.length, use_case: "codex", ...extraCreate },
  });
  if (created.status !== 200 && created.status !== 201) {
    return { ok: false, step: "create", status: created.status, body: created.text.slice(0, 800) };
  }
  const createJson = JSON.parse(created.text);
  const putHeaders = {
    "x-ms-blob-type": "BlockBlob",
    "x-ms-client-request-id": crypto.randomUUID(),
    "Content-Length": String(data.length),
    ...(createJson.upload_headers || {}),
  };
  const putT0 = Date.now();
  const putRes = await fetch(createJson.upload_url, { method: "PUT", headers: putHeaders, body: data, signal: AbortSignal.timeout(120_000) });
  const putMs = Date.now() - putT0;
  if (putRes.status !== 201 && putRes.status !== 200) {
    return {
      ok: false,
      step: "put",
      create: { file_id: createJson.file_id, upload_host: new URL(createJson.upload_url).host, upload_header_keys: Object.keys(createJson.upload_headers || {}) },
      status: putRes.status,
      body: (await putRes.text()).slice(0, 400),
    };
  }
  let final = null;
  for (let i = 0; i < 20; i++) {
    const fin = await authedFetch(tokenInfo, `/files/${createJson.file_id}/uploaded`, { method: "POST", body: {} });
    if (fin.status !== 200) return { ok: false, step: "finalize", status: fin.status, body: fin.text.slice(0, 800) };
    final = JSON.parse(fin.text);
    if (final.status !== "retry") break;
    await new Promise((r) => setTimeout(r, 1500));
  }
  if (!final || final.status !== "success") return { ok: false, step: "finalize", payload: redactDeep(final) };
  const payload = {
    download_url: final.download_url,
    file_id: createJson.file_id,
    file_name: final.file_name || fileName,
    mime_type: final.mime_type || "application/octet-stream",
  };
  return {
    ok: true,
    payload,
    diagnostics: {
      create: { file_id: createJson.file_id, upload_host: new URL(createJson.upload_url).host, upload_header_keys: Object.keys(createJson.upload_headers || {}), ms: created.ms },
      put: { ms: putMs, status: putRes.status },
      finalize: { status: final.status, file_size_bytes: final.file_size_bytes ?? null, file_name: final.file_name ?? null, mime_type: final.mime_type ?? null, download_url: redactUrl(final.download_url || "") },
    },
  };
}

// ---------- result waiting ----------

export function resultLooksComplete(result) {
  if (!result) return false;
  if (result.isError) return true;
  const links = (result.content || []).filter((c) => c.type === "resource_link");
  if (links.length >= 1) return true;
  return false;
}

export function resultStatus(result) {
  const sc = result?.structuredContent;
  if (sc && typeof sc === "object") {
    if (typeof sc.status === "string") return sc.status;
    if (sc.error) return `error:${sc.error_code || sc.error.code || "unknown"}`;
  }
  const texts = (result?.content || []).filter((c) => c.type === "text").map((c) => c.text || "").join(" ");
  for (const s of ["pending", "unknown", "unconfirmed", "completed", "voice_required", "duration_exceeded", "moderation_blocked"]) {
    if (texts.includes(s)) return s;
  }
  return null;
}

export async function waitForAudioResult(client, taskId, { maxWaitMs = 240_000, pollMs = 4_000 } = {}) {
  const t0 = Date.now();
  const calls = [];
  while (true) {
    const r = await client.callTool("sound.get_audio_result", { task_id: taskId });
    const status = resultStatus(r.result);
    calls.push({ ms: r.ms, msSinceStart: Date.now() - t0, status, isError: r.result.isError ?? null, links: (r.result.content || []).filter((c) => c.type === "resource_link").length });
    if (resultLooksComplete(r.result) || Date.now() - t0 > maxWaitMs) {
      return { result: r.result, ms: r.ms, calls, status };
    }
    await new Promise((res) => setTimeout(res, pollMs));
  }
}

// ---------- CLI flows ----------

function parseArgs(argv) {
  const positional = [];
  const flags = {};
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a.startsWith("--")) {
      const k = a.slice(2);
      const next = argv[i + 1];
      if (next !== undefined && !next.startsWith("--")) {
        flags[k] = next;
        i++;
      } else flags[k] = true;
    } else positional.push(a);
  }
  return { positional, flags };
}

async function openClient(flags = {}) {
  const auth = loadAuth();
  const tokenInfo = await getToken(auth);
  const opts = { noSku: !!flags["no-sku"], noAccount: !!flags["no-account"], noOriginator: !!flags["no-originator"] };
  const client = new McpClient(tokenInfo, { opts, protocol: flags.protocol || DEFAULT_PROTOCOL, callMeta: flags["no-meta"] ? "none" : "default" });
  return { auth, tokenInfo, client };
}

function writeOut(file, data) {
  if (!file || file === true) return;
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, JSON.stringify(redactDeep(data), null, 2));
}

async function cmdHandshake(flags) {
  const { auth, tokenInfo, client } = await openClient(flags);
  const result = { command: "handshake", auth: { source: tokenInfo.source, accountId: auth.accountId ? `<redacted len=${auth.accountId.length}>` : null, planType: auth.planType } };
  try {
    const init = await client.initialize();
    result.initialize = {
      offeredProtocol: client.offeredProtocol,
      negotiatedProtocol: init.protocolVersion,
      capabilities: init.capabilities,
      serverInfo: init.serverInfo,
      instructions: init.instructions ? String(init.instructions).slice(0, 500) : init.instructions,
      responseMeta: init._meta ? truncateDeep(init._meta, { maxArray: 2 }) : undefined,
      http: client.initHttp.entry,
      sessionIdSet: !!client.sessionId,
      sessionIdLength: client.sessionId?.length ?? 0,
    };
  } catch (e) {
    result.initialize = { error: e.message, rpcError: e.rpcError, detail: e.detail };
    return finish(result, flags);
  }
  try {
    const notif = await client.initialized();
    result.initialized = notif;
  } catch (e) {
    result.initialized = { error: e.message };
  }
  try {
    const { result: list, http } = await client.listTools();
    const tools = list.tools || [];
    result.toolsList = {
      http: { status: http.status, ct: http.ct, ms: http.ms, sse: http.ct.includes("text/event-stream") },
      count: tools.length,
      soundTools: tools.filter((t) => (t.name || "").startsWith("sound.")).map((t) => t.name),
      nextCursor: list.nextCursor ?? null,
      resultMetaKeys: list._meta ? Object.keys(list._meta) : [],
    };
  } catch (e) {
    result.toolsList = { error: e.message, rpcError: e.rpcError };
  }
  result.trace = client.trace;
  return finish(result, flags);
}

async function cmdListTools(flags) {
  const { client } = await openClient(flags);
  await client.initialize();
  await client.initialized();
  const { result: list, http } = await client.listTools();
  const tools = list.tools || [];
  const sound = tools.filter((t) => (t.name || "").startsWith("sound."));
  const out = {
    command: "list-tools",
    http: { status: http.status, ct: http.ct, ms: http.ms },
    count: tools.length,
    nextCursor: list.nextCursor ?? null,
    resultMetaKeys: list._meta ? Object.keys(list._meta) : [],
    resultMetaApps: list._meta?.["openai/apps"] ? truncateDeep(list._meta["openai/apps"], { maxArray: 1 }) : undefined,
    soundTools: sound.map((t) => ({
      name: t.name,
      title: t.title,
      descriptionLength: (t.description || "").length,
      required: t.inputSchema?.required || [],
      properties: Object.keys(t.inputSchema?.properties || {}),
      metaKeys: t._meta ? Object.keys(t._meta) : [],
      annotations: t.annotations,
    })),
    otherToolSample: tools.filter((t) => !(t.name || "").startsWith("sound.")).slice(0, 10).map((t) => t.name),
  };
  if (flags.out) writeOut(flags.out, { list });
  return finish(out, { ...flags, out: undefined });
}

async function cmdCall(flags, positional) {
  const tool = positional[0];
  if (!tool) throw new Error("usage: call <tool.name> ['<json args>']");
  let args = {};
  if (positional[1]) args = JSON.parse(positional[1]);
  const { client } = await openClient(flags);
  await client.initialize();
  await client.initialized();
  const r = await client.callTool(tool, args, { useMeta: !flags["no-meta"] });
  const out = {
    command: "call",
    tool,
    args,
    ms: r.ms,
    httpStatus: r.httpStatus,
    sse: r.sse,
    result: summarizeToolResult(r.result, { maxArray: Number(flags["max-array"] || 3) }),
    taskId: extractTaskId(r.result),
  };
  if (flags.out) writeOut(flags.out, { raw: r.result });
  return finish(out, { ...flags, out: undefined });
}

async function cmdMetaCheck(flags) {
  const { client } = await openClient(flags);
  await client.initialize();
  await client.initialized();
  const out = { command: "meta-check", trials: [] };
  const variants = [
    { label: "no-meta", meta: undefined, useMeta: false },
    { label: "progressToken-only", meta: { progressToken: "probe-1" } },
    { label: "callId-only", meta: { callId: "call_probe_callidonly" } },
    { label: "full-default", meta: client.toolCallMeta() },
  ];
  for (const v of variants) {
    try {
      const r = await client.callTool("sound.list_voices", { source: "personal" }, { useMeta: v.useMeta, meta: v.meta });
      out.trials.push({ label: v.label, ms: r.ms, httpStatus: r.httpStatus, isError: r.result.isError ?? null, summary: summarizeToolResult(r.result, { maxArray: 1 }) });
    } catch (e) {
      out.trials.push({ label: v.label, error: e.message, rpcError: e.rpcError, detail: e.detail });
    }
  }
  return finish(out, flags);
}

async function cmdUpload(flags, positional) {
  const file = positional[0];
  if (!file) throw new Error("usage: upload <local-file>");
  const { tokenInfo } = await openClient(flags);
  const up = await uploadFile(tokenInfo, file);
  return finish({ command: "upload", file: path.basename(file), size: fs.statSync(file).size, ...up }, flags);
}

function pickVoiceId(result) {
  const sc = result?.structuredContent;
  const candidates = [];
  const walk = (v) => {
    if (!v || typeof v !== "object") return;
    if (Array.isArray(v)) return v.forEach(walk);
    if (typeof v.voice_id === "string") candidates.push(v.voice_id);
    for (const val of Object.values(v)) walk(val);
  };
  walk(sc);
  const fromContent = [];
  for (const c of result?.content || []) {
    if (c.type === "text") fromContent.push(...(c.text?.match(/voice_[A-Za-z0-9_-]+/g) || []));
  }
  return candidates[0] || fromContent[0] || null;
}

async function cmdFull(flags) {
  const { auth, tokenInfo, client } = await openClient(flags);
  const log = {
    command: "full",
    startedAt: new Date().toISOString(),
    auth: { source: tokenInfo.source, planType: auth.planType, accessTokenExp: jwtExpiryMs(auth.accessToken || "") ? new Date(jwtExpiryMs(auth.accessToken)).toISOString() : null },
    steps: [],
  };
  const step = async (name, fn) => {
    const t0 = Date.now();
    try {
      const value = await fn();
      const s = { name, ok: true, ms: Date.now() - t0, ...value };
      log.steps.push(s);
      return s;
    } catch (e) {
      const s = { name, ok: false, ms: Date.now() - t0, error: e.message, rpcError: e.rpcError, detail: e.detail };
      log.steps.push(s);
      return s;
    }
  };
  const gen = [];

  await step("initialize", async () => {
    const init = await client.initialize();
    return {
      offeredProtocol: client.offeredProtocol,
      negotiatedProtocol: init.protocolVersion,
      capabilities: init.capabilities,
      serverInfo: init.serverInfo,
      instructions: init.instructions ? String(init.instructions).slice(0, 400) : null,
      http: client.initHttp.entry,
      sessionIdLength: client.sessionId?.length ?? 0,
      sessionIdSet: !!client.sessionId,
    };
  });

  await step("notifications/initialized", async () => {
    const r = await client.initialized();
    return { status: r.status, ct: r.ct, ms: r.ms };
  });

  let soundTools = [];
  await step("tools/list", async () => {
    const { result: list, http } = await client.listTools();
    const tools = list.tools || [];
    soundTools = tools.filter((t) => (t.name || "").startsWith("sound.")).map((t) => t.name);
    return {
      http: { status: http.status, ct: http.ct, ms: http.ms },
      count: tools.length,
      soundTools,
      nextCursor: list.nextCursor ?? null,
      resultMetaKeys: list._meta ? Object.keys(list._meta) : [],
    };
  });

  await step("list_voices personal", async () => {
    const r = await client.callTool("sound.list_voices", { source: "personal" });
    return { ms: r.ms, httpStatus: r.httpStatus, sse: r.sse, result: summarizeToolResult(r.result, { maxArray: 2 }), voiceId: pickVoiceId(r.result) };
  });

  let voicecasterVoiceId = null;
  await step("list_voices voicecaster", async () => {
    const r = await client.callTool("sound.list_voices", { source: "voicecaster" });
    voicecasterVoiceId = pickVoiceId(r.result);
    const sc = r.result?.structuredContent;
    const countGuess = Array.isArray(sc?.voices) ? sc.voices.length : Array.isArray(sc?.results) ? sc.results.length : null;
    return {
      ms: r.ms,
      httpStatus: r.httpStatus,
      result: summarizeToolResult(r.result, { maxArray: 1 }),
      voiceId: voicecasterVoiceId,
      structuredCount: countGuess,
      structuredKeys: sc && typeof sc === "object" ? Object.keys(sc) : null,
    };
  });

  if (voicecasterVoiceId) {
    await step("get_voice include_preview=false", async () => {
      const r = await client.callTool("sound.get_voice", { voice_id: voicecasterVoiceId, include_preview: false });
      return { voice_id: voicecasterVoiceId, ms: r.ms, result: summarizeToolResult(r.result, { maxArray: 1 }) };
    });
    await step("get_voice include_preview=true", async () => {
      const r = await client.callTool("sound.get_voice", { voice_id: voicecasterVoiceId, include_preview: true });
      return { voice_id: voicecasterVoiceId, ms: r.ms, result: summarizeToolResult(r.result, { maxArray: 1 }) };
    });
  }

  await step("list_generations", async () => {
    const r = await client.callTool("sound.list_generations", { limit: 3 });
    return { ms: r.ms, result: summarizeToolResult(r.result, { maxArray: 2 }) };
  });

  // --- generation 1: generate_audio (3 s sfx) ---
  let genTaskId = null;
  let genResult = null;
  const genStep = await step("generate_audio (3s sfx)", async () => {
    gen.push("generate_audio");
    const args = {
      caption: {
        description: "A gentle wooden click, like a single soft door latch, with a faint warm shimmer of room ambience",
        keywords: ["soft", "wooden", "click"],
      },
      seconds: 3,
    };
    const r = await client.callTool("sound.generate_audio", args);
    genTaskId = extractTaskId(r.result);
    genResult = r.result;
    return { ms: r.ms, httpStatus: r.httpStatus, sse: r.sse, taskId: genTaskId, status: resultStatus(r.result), result: summarizeToolResult(r.result, { maxArray: 2 }) };
  });
  if (genTaskId) {
    await step("get_audio_result (generate)", async () => {
      const w = await waitForAudioResult(client, genTaskId, { maxWaitMs: 120_000 });
      genResult = w.result;
      const links = (w.result.content || []).filter((c) => c.type === "resource_link");
      const head = [];
      for (const l of links) {
        const u = l._meta?.["openai/downloadUrl"];
        if (u) head.push({ name: l.name, ...(await headUrl(u)) });
      }
      return { taskId: genTaskId, ms: w.ms, polls: w.calls, status: w.status, result: summarizeToolResult(w.result, { maxArray: 2 }), head };
    });
  }

  // --- generation 2: create_voice ---
  let createdVoiceId = null;
  await step("create_voice", async () => {
    gen.push("create_voice");
    const args = {
      description: "A calm, warm adult narrator with a neutral North American accent and measured, friendly pacing.",
      script_hint:
        "The evening train glides into the quiet station, and the platform lights shimmer across the wet stones as everyone steps aboard.",
    };
    const r = await client.callTool("sound.create_voice", args);
    createdVoiceId = pickVoiceId(r.result);
    return { ms: r.ms, httpStatus: r.httpStatus, voiceId: createdVoiceId, result: summarizeToolResult(r.result, { maxArray: 2 }) };
  });

  if (createdVoiceId) {
    await step("get_voice (personal, created)", async () => {
      const r = await client.callTool("sound.get_voice", { voice_id: createdVoiceId, include_preview: false });
      return { voice_id: createdVoiceId, ms: r.ms, result: summarizeToolResult(r.result, { maxArray: 1 }) };
    });
  }

  // --- generation 3: extend_audio with voice_id ---
  const speechVoice = createdVoiceId || voicecasterVoiceId;
  let extendVoiceTaskId = null;
  if (speechVoice) {
    await step("extend_audio voice_id (speech)", async () => {
      gen.push("extend_audio:voice_id");
      // Timed transcript rows are required for extend_audio: an untimed transcript row is
      // rejected with INVALID_ARGUMENT ("No audio request was sent").
      const args = {
        caption: { description: "Speak softly and clearly, close microphone." },
        seconds: 5,
        transcript: [{ start: 0.3, end: 4.2, text: "The evening train glides into the quiet station." }],
        voice_id: speechVoice,
      };
      const r = await client.callTool("sound.extend_audio", args);
      extendVoiceTaskId = extractTaskId(r.result);
      return {
        voice_id: speechVoice,
        ms: r.ms,
        httpStatus: r.httpStatus,
        taskId: extendVoiceTaskId,
        status: resultStatus(r.result),
        result: summarizeToolResult(r.result, { maxArray: 2 }),
      };
    });
    if (extendVoiceTaskId) {
      await step("get_audio_result (extend voice)", async () => {
        const w = await waitForAudioResult(client, extendVoiceTaskId, { maxWaitMs: 120_000 });
        return { taskId: extendVoiceTaskId, ms: w.ms, polls: w.calls, status: w.status, result: summarizeToolResult(w.result, { maxArray: 2 }) };
      });
    }
  }

  // --- generation 4: extend_audio with source_state (.dat upload) ---
  const dat = extractDownloadUrl(genResult, ".dat");
  if (dat) {
    let datPath = null;
    await step("download .dat", async () => {
      fs.mkdirSync(path.join(WORK_DIR, "files"), { recursive: true });
      datPath = path.join(WORK_DIR, "files", dat.item.name || "source.dat");
      const res = await fetch(dat.url, { redirect: "manual", signal: AbortSignal.timeout(60_000) });
      if (!res.ok) throw new Error(`download failed HTTP ${res.status}`);
      const buf = Buffer.from(await res.arrayBuffer());
      fs.writeFileSync(datPath, buf);
      return { file: path.basename(datPath), bytes: buf.length, declaredSize: dat.item.size ?? null, matches: dat.item.size ? buf.length === dat.item.size : null, host: new URL(dat.url).host };
    });
    let uploaded = null;
    if (datPath) {
      await step("upload source_state .dat", async () => {
        uploaded = await uploadFile(tokenInfo, datPath, {
          extraCreate: { codex_connector_id: "connector_openai_audiogen", codex_action_name: "extend_audio" },
        });
        return uploaded;
      });
    }
    if (uploaded?.ok) {
      await step("extend_audio source_state", async () => {
        gen.push("extend_audio:source_state");
        const args = {
          caption: { description: "The same soft room continues with a light breeze and gentle chime" },
          seconds: 6,
          source_state: uploaded.payload,
        };
        const r = await client.callTool("sound.extend_audio", args);
        const taskId = extractTaskId(r.result);
        const out = { ms: r.ms, httpStatus: r.httpStatus, taskId, status: resultStatus(r.result), result: summarizeToolResult(r.result, { maxArray: 2 }) };
        if (taskId) {
          const w = await waitForAudioResult(client, taskId, { maxWaitMs: 120_000 });
          out.polled = { ms: w.ms, polls: w.calls, status: w.status, result: summarizeToolResult(w.result, { maxArray: 2 }) };
        }
        return out;
      });
    }
  }

  await step("signed URL TTL probe", async () => {
    const urls = [];
    const collect = (res, label) => {
      for (const c of res?.content || []) {
        if (c.type === "resource_link") {
          const u = c._meta?.["openai/downloadUrl"];
          if (u) urls.push({ label, name: c.name, ...sasExpiry(u), head: null });
        }
      }
    };
    collect(genResult, "generate_audio");
    return { urls };
  });

  log.generationCalls = gen.length;
  log.generations = gen;
  log.finishedAt = new Date().toISOString();
  log.trace = client.trace;
  if (flags.out) writeOut(flags.out, log);
  return finish(log, flags, { print: !flags.out });
}

function finish(obj, flags, { print = true } = {}) {
  if (flags.out) writeOut(flags.out, obj);
  if (print) process.stdout.write(JSON.stringify(obj, null, 2) + "\n");
  return obj;
}

// ---------- main ----------

const isMain = import.meta.url === `file://${process.argv[1]}` || process.argv[1]?.endsWith("mcp_probe.mjs");
if (isMain) {
  const { positional, flags } = parseArgs(process.argv.slice(2));
  const cmd = positional.shift() || "handshake";
  try {
    if (cmd === "handshake") await cmdHandshake(flags);
    else if (cmd === "list-tools") await cmdListTools(flags);
    else if (cmd === "call") await cmdCall(flags, positional);
    else if (cmd === "meta-check") await cmdMetaCheck(flags);
    else if (cmd === "upload") await cmdUpload(flags, positional);
    else if (cmd === "full") await cmdFull(flags);
    else {
      console.error("usage: mcp_probe.mjs [handshake|list-tools|call|meta-check|upload|full] ...");
      process.exitCode = 2;
    }
  } catch (e) {
    process.stdout.write(JSON.stringify({ ok: false, error: e.message, code: e.code, rpcError: e.rpcError, detail: e.detail }, null, 2) + "\n");
    process.exitCode = 1;
  }
}
