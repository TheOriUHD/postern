import { decodeEdgeHeaders } from "@postern/core";
import { EDGE_PARAM, type EdgeHeaders } from "@postern/protocol";
import * as SecureStore from "expo-secure-store";

/**
 * The signed-in session. The bearer token lives only in the platform keychain
 * (iOS Keychain / Android Keystore-backed SecureStore), never in SQLite.
 */
export type StoredSession =
  | {
      mode: "hub";
      hubUrl: string;
      token: string;
      userId: string;
      deviceId: string;
      hubName?: string;
      /** Cloudflare Access service token for the Hub's address (sent on every Hub request). */
      edgeHeaders?: EdgeHeaders;
    }
  | { mode: "demo" };

const KEY = "mailclient.session.v1";

const OPTIONS: SecureStore.SecureStoreOptions = {
  // Available after the first unlock so background push wake-ups can sync.
  keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY,
};

export async function loadSession(): Promise<StoredSession | null> {
  try {
    const raw = await SecureStore.getItemAsync(KEY, OPTIONS);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as StoredSession;
    if (parsed.mode === "demo") return parsed;
    if (parsed.mode === "hub" && parsed.hubUrl && parsed.token) return parsed;
    return null;
  } catch {
    return null;
  }
}

export async function saveSession(session: StoredSession): Promise<void> {
  await SecureStore.setItemAsync(KEY, JSON.stringify(session), OPTIONS);
}

export async function clearSession(): Promise<void> {
  await SecureStore.deleteItemAsync(KEY, OPTIONS);
}

/** "https://mail.example.com/" → "https://mail.example.com"; adds https:// when the scheme is missing. */
export function normalizeHubUrl(input: string): string | null {
  let s = input.trim();
  if (!s) return null;
  if (!/^https?:\/\//i.test(s)) {
    const isLocal = /^(localhost|127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|[^.]+\.local\b|[^.]+(:\d+)?$)/i.test(s);
    s = `${isLocal ? "http" : "https"}://${s}`;
  }
  // React Native's URL implementation is partial, so parse by hand.
  const m = /^(https?):\/\/([^/?#\s]+)(\/[^?#\s]*)?/i.exec(s);
  if (!m) return null;
  const host = m[2]!.toLowerCase();
  if (!/^[a-z0-9.\-[\]:]+$/i.test(host)) return null;
  const path = (m[3] ?? "").replace(/\/+$/, "");
  return `${m[1]!.toLowerCase()}://${host}${path}`;
}

/** The host of a Hub address ("http://192.168.1.20:8080/x" → "192.168.1.20"), lower case. */
export function hubHost(hubUrl: string): string {
  const m = /^[a-z]+:\/\/([^/?#]+)/i.exec(hubUrl.trim());
  let host = (m ? m[1]! : hubUrl).toLowerCase().replace(/^[^@]*@/, "");
  if (host.startsWith("[")) return host.slice(1, host.indexOf("]") > 0 ? host.indexOf("]") : undefined);
  host = host.replace(/:\d+$/, "");
  return host;
}

/**
 * True for addresses that only exist on this device or a local network: localhost, private and
 * link-local IPv4/IPv6 ranges, the carrier-grade NAT range VPNs such as Tailscale use, `.local`
 * (mDNS) and other LAN-only names, and single-label host names. Plain HTTP to these is allowed
 * without asking; anything else must be asked for (see connect/hub).
 */
export function isPrivateHost(hubUrl: string): boolean {
  const host = hubHost(hubUrl);
  if (!host) return false;
  if (host === "localhost" || host.endsWith(".localhost")) return true;
  const v4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host);
  if (v4) {
    const [a, b] = [Number(v4[1]), Number(v4[2])];
    return a === 10 || a === 127 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168) || (a === 169 && b === 254) || (a === 100 && b >= 64 && b <= 127);
  }
  if (host.includes(":")) {
    // IPv6: loopback, unique local (fc00::/7), link-local (fe80::/10).
    return host === "::1" || /^f[cd][0-9a-f]{0,2}:/.test(host) || /^fe[89ab][0-9a-f]?:/.test(host);
  }
  if (/\.(local|lan|home\.arpa|internal)$/.test(host)) return true;
  return !host.includes(".");
}

/** A Hub address that would send the password and mail unencrypted over the internet. */
export function isInsecurePublicHub(hubUrl: string): boolean {
  return /^http:\/\//i.test(hubUrl.trim()) && !isPrivateHost(hubUrl);
}

/**
 * Parses `postern://pair?hub=…&code=…[&edge=…]` (also accepts `exp://…/--/pair?…` in Expo Go).
 * `edge` stays encoded (it travels on as a route param); decode it with decodeEdgeHeaders.
 */
export function parsePairingUrl(url: string): { hub: string; code: string; edge?: string } | null {
  const m = /^[a-z][a-z0-9+.-]*:\/\/(?:[^?#]*\/--\/)?pair\/?\?([^#]*)/i.exec(url.trim());
  if (!m) return null;
  const params = parseQuery(m[1]!);
  const hub = params.hub ? normalizeHubUrl(params.hub) : null;
  const code = params.code?.trim();
  if (!hub || !code) return null;
  const edge = params[EDGE_PARAM] && decodeEdgeHeaders(params[EDGE_PARAM]) ? params[EDGE_PARAM] : undefined;
  return edge ? { hub, code, edge } : { hub, code };
}

export function parseQuery(qs: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const part of qs.replace(/^\?/, "").split("&")) {
    if (!part) continue;
    const eq = part.indexOf("=");
    const k = eq < 0 ? part : part.slice(0, eq);
    const v = eq < 0 ? "" : part.slice(eq + 1);
    try {
      out[decodeURIComponent(k.replace(/\+/g, " "))] = decodeURIComponent(v.replace(/\+/g, " "));
    } catch {
      /* malformed escape: skip */
    }
  }
  return out;
}

// The pairing address and code the user typed on the scan screen's form. Only those skip the
// "Connect to this Hub?" question: a link or QR code can come from anyone, and a route
// parameter could be put into a link too.
let typedPairing: string | null = null;

export function noteTypedPairing(hub: string, code: string): void {
  typedPairing = `${hub} ${code}`;
}

export function wasTypedPairing(hub: string, code: string): boolean {
  return typedPairing === `${hub} ${code}`;
}
