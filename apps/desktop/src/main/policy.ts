/**
 * Pure helpers (no Electron imports) so they can be unit-tested with
 * `node --test` directly from the TypeScript source.
 */
import { tr } from "../shared/i18n.ts";

export type NormalizeResult =
  | { ok: true; url: string; insecure: boolean; local: boolean }
  | { ok: false; error: string };

const PRIVATE_V4 = [/^10\./, /^127\./, /^192\.168\./, /^172\.(1[6-9]|2\d|3[01])\./, /^169\.254\./, /^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./];

/** Loopback, link-local, private and CGNAT (Tailscale 100.64/10) addresses and local names. */
export function isLocalHost(hostname: string): boolean {
  const h = hostname.toLowerCase().replace(/^\[|\]$/g, "");
  if (h === "localhost" || h.endsWith(".localhost") || h === "::1") return true;
  if (h.endsWith(".local") || h.endsWith(".lan") || h.endsWith(".home.arpa") || h.endsWith(".internal")) return true;
  if (h.endsWith(".ts.net")) return true; // Tailscale MagicDNS
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(h)) return PRIVATE_V4.some((re) => re.test(h));
  if (h.startsWith("fe80:") || h.startsWith("fc") || h.startsWith("fd")) return h.includes(":");
  return !h.includes("."); // single-label names ("nas", "homeserver")
}

/** Loopback only (http is fine here: traffic never leaves the machine). */
export function isLoopback(hostname: string): boolean {
  const h = hostname.toLowerCase().replace(/^\[|\]$/g, "");
  return h === "localhost" || h.endsWith(".localhost") || h === "::1" || /^127\./.test(h);
}

/** Tailscale addresses: traffic is already encrypted by WireGuard. */
export function isTailscale(hostname: string): boolean {
  const h = hostname.toLowerCase();
  return h.endsWith(".ts.net") || /^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./.test(h);
}

/**
 * Turns what the user typed into a Hub origin. Without a scheme, loopback
 * and LAN-style hosts get http://, everything else https://. Paths, queries
 * and fragments are dropped: the Hub is always served at the root.
 */
export function normalizeHubUrl(input: string): NormalizeResult {
  let raw = input.trim();
  if (!raw) return { ok: false, error: tr("Enter the address of your Hub, for example https://mail.example.com.") };
  if (/\s/.test(raw)) return { ok: false, error: tr("The address can't contain spaces.") };
  if (!/^[a-z][a-z0-9+.-]*:\/\//i.test(raw)) {
    const hostPart = raw.split(/[/?#]/)[0] ?? "";
    const host = hostPart.replace(/:\d+$/, "");
    raw = (isLocalHost(host) && !host.endsWith(".ts.net") ? "http://" : "https://") + raw;
  }
  let u: URL;
  try {
    u = new URL(raw);
  } catch {
    return { ok: false, error: tr("That doesn't look like a web address.") };
  }
  if (u.protocol !== "https:" && u.protocol !== "http:") {
    return { ok: false, error: tr("Use an http:// or https:// address.") };
  }
  if (!u.hostname) return { ok: false, error: tr("The address needs a host name.") };
  if (u.username || u.password) return { ok: false, error: tr("Leave the user name and password out of the address.") };
  const insecure = u.protocol === "http:" && !isLoopback(u.hostname) && !isTailscale(u.hostname);
  return { ok: true, url: u.origin, insecure, local: isLocalHost(u.hostname) };
}

export type NetErrorKind = "certificate" | "dns" | "unreachable" | "timeout" | "offline" | "blocked_port" | "unknown";

/** Maps a Chromium net error ("net::ERR_…", or a numeric did-fail-load code) to a category. */
export function classifyNetError(err: string | number): NetErrorKind {
  if (typeof err === "number") {
    if (err <= -200 && err > -300) return "certificate";
    if (err === -105 || err === -137) return "dns";
    if (err === -7 || err === -118) return "timeout";
    if (err === -106) return "offline";
    if (err === -312) return "blocked_port";
    if (err === -102 || err === -104 || err === -109 || err === -100 || err === -101 || err === -21 || err === -15) return "unreachable";
    if (err === -107 || err === -113 || err === -112 || err === -148) return "certificate";
    return "unknown";
  }
  const m = err.toUpperCase();
  if (m.includes("UNSAFE_PORT")) return "blocked_port";
  if (m.includes("ERR_CERT") || m.includes("SSL_PROTOCOL") || m.includes("ERR_SSL") || m.includes("CERTIFICATE")) return "certificate";
  if (m.includes("NAME_NOT_RESOLVED") || m.includes("NAME_RESOLUTION") || m.includes("ENOTFOUND")) return "dns";
  if (m.includes("TIMED_OUT") || m.includes("TIMEOUT") || m.includes("ABORT")) return "timeout";
  if (m.includes("INTERNET_DISCONNECTED") || m.includes("NETWORK_CHANGED")) return "offline";
  if (
    m.includes("CONNECTION_REFUSED") ||
    m.includes("CONNECTION_RESET") ||
    m.includes("CONNECTION_CLOSED") ||
    m.includes("ADDRESS_UNREACHABLE") ||
    m.includes("CONNECTION_FAILED") ||
    m.includes("ECONNREFUSED") ||
    m.includes("EMPTY_RESPONSE")
  )
    return "unreachable";
  return "unknown";
}

/** Links the app may hand to the operating system. */
export function isAllowedExternal(url: string): boolean {
  try {
    const u = new URL(url);
    return u.protocol === "https:" || u.protocol === "http:" || u.protocol === "mailto:";
  } catch {
    return false;
  }
}

export function originOf(url: string): string | null {
  try {
    const u = new URL(url);
    return u.origin === "null" ? null : u.origin;
  } catch {
    return null;
  }
}

export function sameOrigin(url: string, origin: string | null | undefined): boolean {
  return !!origin && originOf(url) === origin;
}

/** Finds a mailto: URL among command-line arguments (Windows/Linux protocol launches). */
export function mailtoFromArgv(argv: readonly string[]): string | undefined {
  return argv.find((a) => /^mailto:/i.test(a));
}

/** Badge counts are non-negative integers; anything else counts as 0. */
export function clampBadge(n: unknown): number {
  if (typeof n !== "number" || !Number.isFinite(n) || n < 0) return 0;
  return Math.min(Math.floor(n), 99_999);
}

export function badgeLabel(count: number): string {
  return count > 99 ? "99+" : String(count);
}

export interface NotifyInput {
  id: string;
  title: string;
  body: string;
  threadId?: string;
  silent?: boolean;
  /** Second line on macOS (for example the mailbox the mail arrived in). */
  subtitle?: string;
}

/** Validates and caps a notification request coming from the web app. */
export function sanitizeNotification(n: unknown): NotifyInput | null {
  if (!n || typeof n !== "object") return null;
  const o = n as Record<string, unknown>;
  if (typeof o.id !== "string" || typeof o.title !== "string" || typeof o.body !== "string") return null;
  const cap = (s: string, max: number) => (s.length > max ? s.slice(0, max - 1) + "…" : s);
  const out: NotifyInput = { id: cap(o.id, 200), title: cap(o.title, 256), body: cap(o.body, 1024) };
  if (typeof o.threadId === "string" && o.threadId.length <= 200) out.threadId = o.threadId;
  if (typeof o.silent === "boolean") out.silent = o.silent;
  if (typeof o.subtitle === "string" && o.subtitle.trim()) out.subtitle = cap(o.subtitle.trim(), 120);
  return out;
}

/** Minimal structural check of GET /api/v1/info (protocol HubInfo). */
export function looksLikeHubInfo(v: unknown): boolean {
  if (!v || typeof v !== "object") return false;
  const o = v as Record<string, unknown>;
  return (
    typeof o.name === "string" &&
    typeof o.version === "string" &&
    typeof o.apiVersion === "number" &&
    Array.isArray(o.capabilities) &&
    typeof o.setupRequired === "boolean"
  );
}
