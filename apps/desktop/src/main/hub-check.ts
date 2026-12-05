import type { HubInfo } from "@postern/protocol";
import type { CheckError, CheckErrorCode, CheckOk, CheckResult } from "../shared/ipc";
import type { EdgeHeaders } from "./direct-policy";
import { hubRequest, jsonBody, type HubResponse } from "./hub-net";
import { classifyNetError, looksLikeHubInfo, normalizeHubUrl, originOf, type NetErrorKind } from "./policy";
import { loadEdgeHeaders } from "./token-store";

/** API major version this app speaks (protocol API_VERSION). */
export const SUPPORTED_API_VERSION = 1;

/** `raw`: technical text (status codes, addresses, error names), shown behind "Details" only. */
export function fail(code: CheckErrorCode, title: string, detail: string, raw?: string): CheckError {
  return raw ? { ok: false, code, title, detail, raw } : { ok: false, code, title, detail };
}

/** User-facing explanation of a network failure while reaching `host`. */
export function explainNetError(kind: NetErrorKind, host: string, raw: string): CheckError {
  switch (kind) {
    case "certificate":
      return fail(
        "certificate",
        "Your Hub's certificate isn't trusted",
        `${host} showed a certificate this computer doesn't trust (self-signed, expired or for another name). ` +
          "Postern never skips that check. Give your Hub a certificate from Let's Encrypt or Tailscale, " +
          "or add your own certificate authority to this computer's trusted certificates.",
        raw,
      );
    case "dns":
      return fail(
        "dns",
        `Couldn't find ${host}`,
        "Check the spelling. If your Hub is only reachable over Tailscale or a VPN, make sure it's connected.",
        raw,
      );
    case "timeout":
      return fail("timeout", `${host} didn't answer in time`, "Your Hub may be starting up, or the network is slow. Try again in a moment.", raw);
    case "offline":
      return fail("offline", "You're offline", "Connect to the internet (or your home network) and try again.", raw);
    case "blocked_port":
      return fail(
        "blocked_port",
        `The port of ${host} is blocked`,
        "Postern, like web browsers, refuses a few ports for security reasons, such as 25, 110 or 6000. Run your Hub on another port, for example 8080.",
        raw,
      );
    case "unreachable":
      return fail(
        "unreachable",
        `Couldn't reach ${host}`,
        "Is your Hub running, and is this computer on the same network, VPN or Tailscale network? Check the port, too (a Hub uses 8080 unless set up otherwise).",
        raw,
      );
    default:
      return fail("unknown", `Couldn't connect to ${host}`, "Something went wrong on the way to your Hub. Check the address and your connection, then try again.", raw);
  }
}

/**
 * Stand-in Hub information for a Hub behind Cloudflare Access: its /api/v1/info
 * can't be read before the user (or this computer's service token) passes
 * Access. Named after the host; the real information follows after sign-in.
 */
export function gatewayHubInfo(host: string): HubInfo {
  return {
    name: host,
    version: "",
    apiVersion: SUPPORTED_API_VERSION,
    capabilities: [],
    setupRequired: false,
    publicUrl: null,
    auth: { password: true, passkeys: true, oidc: null, registration: "invite" },
    webPushPublicKey: null,
  };
}

export interface CheckOptions {
  timeoutMs?: number;
  /** Gateway headers to send (default: the ones saved with this computer's token for the Hub). */
  edgeHeaders?: EdgeHeaders | null;
}

/**
 * Validates a Hub address: GET {origin}/api/v1/info must return a HubInfo.
 * Uses Chromium's network stack (system proxy settings and trust store).
 * A Hub behind Cloudflare Access answers with a redirect to its sign-in page:
 * that's a Hub that is there but protected (`gateway`), and the user passes
 * Access in the sign-in window. Known Hubs get their saved gateway headers.
 */
export async function checkHub(input: string, opts: CheckOptions | number = {}): Promise<CheckResult> {
  const o: CheckOptions = typeof opts === "number" ? { timeoutMs: opts } : opts;
  const norm = normalizeHubUrl(input);
  if (!norm.ok) return fail("invalid_url", "Check the address", norm.error);
  const host = new URL(norm.url).host;
  const edgeHeaders = o.edgeHeaders !== undefined ? o.edgeHeaders : loadEdgeHeaders(norm.url);
  let res: HubResponse;
  try {
    res = await hubRequest(`${norm.url}/api/v1/info`, {
      headers: { Accept: "application/json" },
      edgeHeaders,
      hubUrl: norm.url,
      timeoutMs: o.timeoutMs ?? 8000,
      redirect: "follow",
    });
  } catch (err) {
    const msg = err instanceof Error ? `${err.name}: ${err.message}` : String(err);
    return explainNetError(classifyNetError(msg), host, msg);
  }
  if (res.kind === "gateway") {
    const gated: CheckOk = { ok: true, url: norm.url, info: gatewayHubInfo(host), insecure: norm.insecure, gateway: "cloudflare-access" };
    return gated;
  }
  const finalOrigin = originOf(res.url) ?? norm.url;
  if (res.status < 200 || res.status > 299) {
    if (res.status === 404) {
      return fail("not_hub", `${host} isn't a Postern Hub`, "The server answered, but it has no Postern API. Check the address and port.");
    }
    if (res.status === 401 || res.status === 407) {
      // A password prompt of a web server in front of the Hub (HTTP basic authentication).
      return fail(
        "http_error",
        `${host} asks for a password first`,
        "A web server in front of your Hub wants a user name and password before it lets anyone through. Postern can't sign in to that kind of lock. " +
          "Protect your Hub with Tailscale, a VPN or Cloudflare Access instead, or turn that password prompt off for it.",
        `HTTP ${res.status} ${res.statusText}${res.headers["www-authenticate"] ? ` (${res.headers["www-authenticate"]})` : ""}`,
      );
    }
    return fail(
      "http_error",
      `${host} answered with an error`,
      "Your Hub, or a web server in front of it, isn't working right now. If this keeps happening, check that server's settings.",
      `HTTP ${res.status} ${res.statusText}`,
    );
  }
  const info = jsonBody(res);
  if (!looksLikeHubInfo(info)) {
    return fail("not_hub", `${host} isn't a Postern Hub`, "The server answered, but not with Hub information. Check the address and port.");
  }
  const hub = info as HubInfo;
  if (hub.apiVersion !== SUPPORTED_API_VERSION) {
    const newer = hub.apiVersion > SUPPORTED_API_VERSION;
    return fail(
      "incompatible",
      newer ? "Your Hub is newer than this app" : "Your Hub is too old for this app",
      newer ? "Update Postern on this computer, then connect again." : "Update your Hub, then connect again.",
      `Hub API v${hub.apiVersion}, app API v${SUPPORTED_API_VERSION}`,
    );
  }
  const finalNorm = normalizeHubUrl(finalOrigin);
  return { ok: true, url: finalOrigin, info: hub, insecure: finalNorm.ok ? finalNorm.insecure : norm.insecure };
}
