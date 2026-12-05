import type { EdgeHeaders } from "@postern/protocol";

/**
 * Access-gateway headers (a Cloudflare Access service token in front of the Hub).
 * Mirrors hub/internal/edge: the same validation, base64url(JSON) without padding.
 */

const MAX_HEADERS = 4;
const RESERVED = new Set([
  "authorization", "cookie", "host", "x-mc-client", "content-type", "content-length", "connection", "upgrade",
  "transfer-encoding", "te", "origin", "user-agent", "accept",
]);

/** True when `h` is an acceptable set of gateway headers. */
export function validEdgeHeaders(h: unknown): h is EdgeHeaders {
  if (!h || typeof h !== "object" || Array.isArray(h)) return false;
  const entries = Object.entries(h as Record<string, unknown>);
  if (entries.length > MAX_HEADERS) return false;
  for (const [k, v] of entries) {
    if (!/^[A-Za-z0-9-]{1,64}$/.test(k)) return false;
    const lk = k.toLowerCase();
    if (RESERVED.has(lk) || lk.startsWith("sec-") || lk.startsWith("proxy-")) return false;
    if (typeof v !== "string" || v.length === 0 || v.length > 1024 || !/^[\x20-\x7e]+$/.test(v)) return false;
  }
  return true;
}

/** base64url(JSON(h)) without padding; "" for none. */
export function encodeEdgeHeaders(h: EdgeHeaders | null | undefined): string {
  if (!h || Object.keys(h).length === 0) return "";
  return btoa(JSON.stringify(h)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** Parses encodeEdgeHeaders' output; null when absent or invalid. */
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

/**
 * True when a response is an access gateway's redirect to its sign-in page (a
 * missing, expired or revoked gateway token) rather than an answer from the Hub.
 * Pass the request URL and the response's Location header (fetch with redirect: "manual").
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
