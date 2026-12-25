/**
 * Direct mode helpers without Electron imports (unit-tested with `node --test`):
 * PKCE for signing in through the Hub's /app-login page, the engine's stdout
 * protocol (docs/dev/DIRECT-MODE.md §9) and the restart policy, and the
 * access-gateway (Cloudflare Access) headers and pages in front of a Hub.
 */
import { createHash, randomBytes } from "node:crypto";
import type { EdgeHeaders } from "@postern/protocol";
import { tr } from "../shared/i18n.ts";

export type { EdgeHeaders };

/** Redirect URI the Hub's app-login page sends the code to (intercepted in the sign-in window). */
export const AUTH_REDIRECT_URI = "postern://auth";
/** Exit code of `hub engine` after a revoked or invalid Hub token (it has wiped its data). */
export const ENGINE_EXIT_SIGNED_OUT = 3;
/** Exit code of `hub engine` when another engine already holds the data folder ("another mail engine is running on DIR"). */
export const ENGINE_EXIT_DATA_DIR_IN_USE = 4;

/** Log lines for an engine that exited: code 4 is a leftover process (never restarted in a loop), anything else keeps what it printed. */
export function engineExitLines(code: number | null, tail: readonly string[]): { leftover: boolean; lines: string[] } {
  if (code !== ENGINE_EXIT_DATA_DIR_IN_USE) return { leftover: false, lines: [...tail] };
  const has = tail.some((l) => /another mail engine is running/i.test(l));
  return { leftover: true, lines: has ? [...tail] : [...tail, "another mail engine is running on this data folder"] };
}

export function base64url(buf: Buffer): string {
  return buf.toString("base64").replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export interface Pkce {
  verifier: string;
  challenge: string;
  state: string;
}

/** RFC 7636 S256: 43-char verifier from 32 random bytes; challenge = base64url(SHA-256(verifier)). */
export function createPkce(): Pkce {
  const verifier = base64url(randomBytes(32));
  return { verifier, challenge: pkceChallenge(verifier), state: base64url(randomBytes(16)) };
}

export function pkceChallenge(verifier: string): string {
  return base64url(createHash("sha256").update(verifier).digest());
}

export function appLoginUrl(hubUrl: string, p: { state: string; challenge: string; deviceName: string; deviceKey?: string }): string {
  const q = new URLSearchParams({
    redirect_uri: AUTH_REDIRECT_URI,
    state: p.state,
    code_challenge: p.challenge,
    code_challenge_method: "S256",
    client: "desktop",
    device_name: p.deviceName,
  });
  // Zero-access: the device key's public half (base64url); the page seals the account key to it.
  if (p.deviceKey) q.set("device_key", p.deviceKey);
  return `${hubUrl.replace(/\/+$/, "")}/app-login?${q.toString()}`;
}

/** True for the app-login redirect (postern://auth…, or the legacy mailclient://auth…), whatever the casing of the scheme. */
export function isAuthRedirect(url: string): boolean {
  return /^(?:postern|mailclient):\/\/auth(?:[/?#]|$)/i.test(url);
}

export type AuthRedirect =
  | { ok: true; code: string; edgeHeaders?: EdgeHeaders }
  | { ok: false; error: "access_denied" | "state_mismatch" | "invalid"; message?: string };

/**
 * Parses postern://auth?code=…&state=…[&edge=…] (or the legacy mailclient://auth…) and checks the state we sent.
 * `edge` (protocol EDGE_PARAM) carries the gateway headers the app needs to reach
 * the Hub at all; an invalid value is ignored (the code exchange then reports it).
 */
export function parseAuthRedirect(url: string, expectedState: string): AuthRedirect {
  if (!isAuthRedirect(url)) return { ok: false, error: "invalid" };
  let q: URLSearchParams;
  try {
    q = new URL(url).searchParams;
  } catch {
    return { ok: false, error: "invalid" };
  }
  if (q.get("state") !== expectedState) return { ok: false, error: "state_mismatch" };
  const err = q.get("error");
  if (err) return { ok: false, error: err === "access_denied" ? "access_denied" : "invalid", message: q.get("error_description") ?? err };
  const code = q.get("code");
  if (!code) return { ok: false, error: "invalid" };
  const edgeHeaders = decodeEdgeHeaders(q.get(EDGE_PARAM));
  return edgeHeaders ? { ok: true, code, edgeHeaders } : { ok: true, code };
}

// ── access gateway (Cloudflare Access) ──────────────────────────────────
//
// validEdgeHeaders, decodeEdgeHeaders and isGatewayRedirect are local copies of
// packages/core/src/util/edge.ts (keep them in sync; hub/internal/edge is the
// reference). The desktop's main process doesn't depend on @postern/core, and
// these helpers must stay importable by `node --test` straight from the source.

/** Query parameter of the sign-in redirect that carries base64url(JSON(EdgeHeaders)) (protocol EDGE_PARAM). */
export const EDGE_PARAM = "edge";
/** Environment variable the engine reads the gateway headers from (a JSON object, never on argv). */
export const ENGINE_EDGE_ENV = "POSTERN_HUB_EDGE_HEADERS";
/** Zero-access: the account key K for the engine (base64), docs/dev/ZERO-ACCESS.md. */
export const ENGINE_ACCOUNT_KEY_ENV = "POSTERN_ACCOUNT_KEY";
/** Names the engine still reads as a fallback (before the rename to Postern); never passed on from the app's own environment. */
const LEGACY_ENGINE_ENV = ["MC_HUB_EDGE_HEADERS", "MC_HUB_TOKEN"];

const MAX_EDGE_HEADERS = 4;
const RESERVED_EDGE_HEADERS = new Set([
  "authorization", "cookie", "host", "x-mc-client", "content-type", "content-length", "connection", "upgrade",
  "transfer-encoding", "te", "origin", "user-agent", "accept",
]);

/** True when `h` is an acceptable set of gateway headers. */
export function validEdgeHeaders(h: unknown): h is EdgeHeaders {
  if (!h || typeof h !== "object" || Array.isArray(h)) return false;
  const entries = Object.entries(h as Record<string, unknown>);
  if (entries.length > MAX_EDGE_HEADERS) return false;
  for (const [k, v] of entries) {
    if (!/^[A-Za-z0-9-]{1,64}$/.test(k)) return false;
    const lk = k.toLowerCase();
    if (RESERVED_EDGE_HEADERS.has(lk) || lk.startsWith("sec-") || lk.startsWith("proxy-")) return false;
    if (typeof v !== "string" || v.length === 0 || v.length > 1024 || !/^[\x20-\x7e]+$/.test(v)) return false;
  }
  return true;
}

/** Parses base64url(JSON(EdgeHeaders)); null when absent, empty or invalid. */
export function decodeEdgeHeaders(s: string | null | undefined): EdgeHeaders | null {
  const t = (s ?? "").trim().replace(/=+$/, "");
  if (!t || !/^[A-Za-z0-9_-]+$/.test(t)) return null;
  try {
    const b64 = t.replace(/-/g, "+").replace(/_/g, "/");
    const parsed: unknown = JSON.parse(atob(b64 + "=".repeat((4 - (b64.length % 4)) % 4)));
    return validEdgeHeaders(parsed) && Object.keys(parsed).length > 0 ? parsed : null;
  } catch {
    return null;
  }
}

/** Non-empty, valid gateway headers, or null. */
export function usableEdgeHeaders(h: unknown): EdgeHeaders | null {
  return validEdgeHeaders(h) && Object.keys(h).length > 0 ? { ...h } : null;
}

/**
 * True when a response is an access gateway's redirect to its sign-in page (a
 * missing, expired or revoked gateway token) rather than an answer from the Hub.
 * The Hub's API never redirects to another host.
 */
export function isGatewayRedirect(requestUrl: string, status: number, location: string | null | undefined): boolean {
  if (status < 300 || status > 399 || !location) return false;
  try {
    const req = new URL(requestUrl);
    const loc = new URL(location, requestUrl);
    return loc.host.toLowerCase() !== req.host.toLowerCase() || loc.pathname.startsWith("/cdn-cgi/access/");
  } catch {
    return false;
  }
}

/**
 * A redirect from https to plain http: whatever the request carries (a bearer token, the
 * gateway headers, a sign-in code) would then travel unencrypted. Never followed.
 */
export function isDowngradeRedirect(requestUrl: string, location: string): boolean {
  try {
    return new URL(requestUrl).protocol === "https:" && new URL(location, requestUrl).protocol !== "https:";
  } catch {
    return true;
  }
}

/** A Cloudflare Access sign-in page: https://<team>.cloudflareaccess.com/… (default port only). */
export function isAccessLoginUrl(url: string): boolean {
  let u: URL;
  try {
    u = new URL(url);
  } catch {
    return false;
  }
  const host = u.hostname.toLowerCase();
  return u.protocol === "https:" && u.port === "" && /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.cloudflareaccess\.com$/.test(host);
}

/** Cloudflare Access' own paths on the protected host (e.g. /cdn-cgi/access/authorized sets its cookie). */
export function isAccessPath(url: string): boolean {
  try {
    return new URL(url).pathname.startsWith("/cdn-cgi/access/");
  } catch {
    return false;
  }
}

/** A redirect from `requestUrl` that is Cloudflare Access asking for a sign-in (not the Hub moving elsewhere). */
export function isAccessRedirect(requestUrl: string, location: string): boolean {
  try {
    const loc = new URL(location, requestUrl);
    if (isAccessLoginUrl(loc.href)) return true;
    return loc.host.toLowerCase() === new URL(requestUrl).host.toLowerCase() && isAccessPath(loc.href);
  } catch {
    return false;
  }
}

/**
 * The gateway headers to add to a request for `requestUrl`: only to the Hub's own
 * host, and only over TLS (https, or wss for its WebSocket), so the service token
 * never travels in the clear or to anyone else.
 */
export function edgeHeadersFor(requestUrl: string, hubUrl: string | null | undefined, headers: EdgeHeaders | null | undefined): EdgeHeaders | null {
  if (!hubUrl || !headers || Object.keys(headers).length === 0) return null;
  try {
    const hub = new URL(hubUrl);
    const req = new URL(requestUrl);
    if (hub.protocol !== "https:" || (req.protocol !== "https:" && req.protocol !== "wss:")) return null;
    return req.host.toLowerCase() === hub.host.toLowerCase() ? headers : null;
  } catch {
    return null;
  }
}

/**
 * Environment of `hub engine`: the device token and the gateway headers go in
 * the environment (never on argv, where other users could read them). A stray
 * POSTERN_HUB_EDGE_HEADERS (or legacy MC_*) from the app's own environment is never passed on.
 * Zero-access: the account key K (base64 of 32 bytes) the same way, as
 * POSTERN_ACCOUNT_KEY; a stray one from the app's environment is dropped too.
 */
export function engineEnv(
  base: Record<string, string | undefined>,
  extra: Record<string, string> | undefined,
  hubToken: string,
  edgeHeaders: EdgeHeaders | null | undefined,
  accountKey?: string | null,
): Record<string, string | undefined> {
  const env: Record<string, string | undefined> = { ...base, ...extra, POSTERN_HUB_TOKEN: hubToken, POSTERN_LOG_FORMAT: "json" };
  delete env[ENGINE_EDGE_ENV];
  delete env[ENGINE_ACCOUNT_KEY_ENV];
  for (const k of LEGACY_ENGINE_ENV) delete env[k];
  const edge = usableEdgeHeaders(edgeHeaders);
  if (edge) env[ENGINE_EDGE_ENV] = JSON.stringify(edge);
  if (accountKey && /^[A-Za-z0-9+/]{43}=$/.test(accountKey)) env[ENGINE_ACCOUNT_KEY_ENV] = accountKey;
  return env;
}

export type EngineEvent = { event: "ready"; url: string; token: string } | { event: "signedOut" };

/**
 * One line of `hub engine` stdout. Only the two protocol events count; anything
 * else (logs) returns null. The ready URL must be plain http on loopback.
 */
export function parseEngineLine(line: string): EngineEvent | null {
  const s = line.trim();
  if (!s.startsWith("{")) return null;
  let v: unknown;
  try {
    v = JSON.parse(s);
  } catch {
    return null;
  }
  if (!v || typeof v !== "object") return null;
  const o = v as Record<string, unknown>;
  if (o.event === "signedOut") return { event: "signedOut" };
  if (o.event !== "ready" || typeof o.url !== "string" || typeof o.token !== "string" || !o.token) return null;
  let u: URL;
  try {
    u = new URL(o.url);
  } catch {
    return null;
  }
  const host = u.hostname.replace(/^\[|\]$/g, "");
  if (u.protocol !== "http:" || !(host === "127.0.0.1" || host === "localhost" || host === "::1") || !u.port) return null;
  return { event: "ready", url: u.origin, token: o.token };
}

/** GET {engine}/api/v1/auth/local?token=… sets the engine's cookie and redirects to /. */
export function localAuthUrl(engineUrl: string, token: string): string {
  return `${engineUrl}/api/v1/auth/local?token=${encodeURIComponent(token)}`;
}

/** Stable, filesystem-safe id for a Hub origin: "<host>[-port]-<hash8>". */
export function hubIdFor(hubUrl: string): string {
  let host = "hub";
  let origin = hubUrl;
  try {
    const u = new URL(hubUrl);
    origin = u.origin;
    host = (u.hostname + (u.port ? `-${u.port}` : "")).replace(/[^a-z0-9.-]/gi, "_").slice(0, 60);
  } catch {
    // keep defaults
  }
  const hash = createHash("sha256").update(origin.toLowerCase()).digest("hex").slice(0, 8);
  return `${host}-${hash}`;
}

/** Engine restart backoff: 1 s, 2 s, 4 s … capped at 30 s (attempt starts at 0). */
export function restartDelay(attempt: number, baseMs = 1000, maxMs = 30_000): number {
  return Math.min(maxMs, baseMs * 2 ** Math.max(0, attempt));
}

/** Port from an http://127.0.0.1:PORT origin (0 when there is none). */
export function portOf(url: string): number {
  try {
    return Number(new URL(url).port) || 0;
  } catch {
    return 0;
  }
}

/** Device name shown in the Hub's device list. */
export function desktopDeviceName(platform: string, hostname: string): string {
  const os = platform === "darwin" ? "macOS" : platform === "win32" ? "Windows" : platform === "linux" ? "Linux" : platform;
  const host = hostname.replace(/\.(local|lan|home|localdomain)$/i, "").trim();
  return tr("Postern on {name}", { name: host || os });
}

/** Strips the local token from a ready line before it goes to the log file. */
export function redactEngineLine(line: string): string {
  return line.replace(/("token"\s*:\s*")[^"]*(")/g, "$1…$2");
}
