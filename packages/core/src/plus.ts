/**
 * Postern+ (the hosted Hub): the apps' sign-in through the browser and the hosted-mode checks.
 * Contract: docs/dev/private/PLUS-CONTRACTS.md ("App sign-in through the browser").
 *
 * 1. The app makes a PKCE verifier + S256 challenge, a random `state` and a P-256 device key.
 * 2. It opens `<portal>/app/connect?client=…&device=…&redirect_uri=postern://plus-callback
 *    &code_challenge=…&code_challenge_method=S256&public_key=…&state=…&lang=…` in the browser.
 * 3. The portal signs the user in (or up) and hands over to the customer's Hub, which runs its
 *    app-login flow and redirects to `postern://plus-callback?hub=<hub>&code=…&state=…[&edge=…]`.
 * 4. The app checks `state` and the Hub address, then redeems `code` + verifier at
 *    `<hub>/api/v1/auth/app-token` (ApiClient.auth.appToken).
 */
import type { EdgeHeaders, PlusStatus } from "@postern/protocol";
import { ApiError, type ApiClient } from "./api";
import { decodeEdgeHeaders } from "./util/edge";

export const DEFAULT_PLUS_PORTAL = "https://plus.posternmail.app";
export const PLUS_REDIRECT_URI = "postern://plus-callback";

/** `client` values the portal accepts (it maps mac/windows to the Hub's "desktop"). */
export type PlusClient = "ios" | "mac" | "windows" | "android" | "desktop" | "web";

/** The portal's origin from a configured value ("" or invalid → the default). */
export function plusPortalUrl(configured?: string | null): string {
  const raw = (configured ?? "").trim();
  if (!raw) return DEFAULT_PLUS_PORTAL;
  try {
    const u = new URL(raw);
    if (u.protocol === "https:" || (u.protocol === "http:" && isLocalHost(u.hostname))) return u.origin;
  } catch {
    /* fall through */
  }
  return DEFAULT_PLUS_PORTAL;
}

export interface PlusConnectParams {
  portal: string;
  client: PlusClient;
  deviceName: string;
  /** base64url(SHA-256(verifier)). */
  codeChallenge: string;
  state: string;
  /** The device's P-256 public key, encoded as the Hub's app-login page takes `device_key`
   *  (base64url of the 65-byte uncompressed point). Omitted when the platform has none. */
  publicKey?: string;
  lang: "en" | "de";
}

/** The portal page that starts an app sign-in. */
export function plusConnectUrl(p: PlusConnectParams): string {
  const u = new URL("/app/connect", plusPortalUrl(p.portal));
  u.searchParams.set("client", p.client);
  u.searchParams.set("device", p.deviceName);
  u.searchParams.set("redirect_uri", PLUS_REDIRECT_URI);
  u.searchParams.set("code_challenge", p.codeChallenge);
  u.searchParams.set("code_challenge_method", "S256");
  if (p.publicKey) u.searchParams.set("public_key", p.publicKey);
  u.searchParams.set("state", p.state);
  u.searchParams.set("lang", p.lang);
  return u.toString();
}

/** The portal's sign-in page (the web app's "Continue with Postern+"). */
export function plusSignInUrl(portal: string, lang: "en" | "de"): string {
  const u = new URL("/signin", plusPortalUrl(portal));
  if (lang === "de") u.searchParams.set("lang", "de");
  return u.toString();
}

export function isLocalHost(host: string): boolean {
  const h = host.toLowerCase().replace(/^\[|\]$/g, "");
  return h === "localhost" || h === "127.0.0.1" || h === "::1" || h.endsWith(".localhost") || h.endsWith(".test");
}

/**
 * The Hub address from a callback, normalised to its origin, or null when it isn't a Postern+
 * Hub of this portal: `https://<id>.hub.<portal's parent domain>` (portal
 * plus.posternmail.app → *.hub.posternmail.app). A portal on this computer (development)
 * accepts Hubs on this computer.
 */
export function allowedPlusHub(hub: string | null | undefined, portal: string): string | null {
  if (!hub) return null;
  let u: URL;
  let p: URL;
  try {
    u = new URL(hub);
    p = new URL(plusPortalUrl(portal));
  } catch {
    return null;
  }
  if (u.username || u.password || u.search || u.hash || (u.pathname !== "/" && u.pathname !== "")) return null;
  const host = u.hostname.toLowerCase();
  if (isLocalHost(p.hostname)) {
    return isLocalHost(host) && (u.protocol === "http:" || u.protocol === "https:") ? u.origin : null;
  }
  if (u.protocol !== "https:" || u.port) return null;
  const parent = p.hostname.toLowerCase().split(".").slice(1).join(".");
  if (!parent.includes(".")) return null;
  const suffix = `.hub.${parent}`;
  if (!host.endsWith(suffix)) return null;
  const label = host.slice(0, -suffix.length);
  return /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(label) ? u.origin : null;
}

export type PlusCallback =
  | { kind: "code"; hub: string; code: string; edgeHeaders: EdgeHeaders | null }
  | { kind: "denied" }
  | { kind: "stateMismatch" }
  | { kind: "badHub" }
  | { kind: "invalid"; message?: string };

/** True for `postern://plus-callback…` (any query). */
export function isPlusCallback(url: string): boolean {
  return /^postern:\/\/plus-callback(?:[/?#]|$)/i.test(url.trim());
}

/** Reads `postern://plus-callback?hub=…&code=…&state=…[&edge=…]` (or `error=access_denied`). */
export function parsePlusCallback(url: string, expectedState: string, portal: string): PlusCallback {
  if (!isPlusCallback(url)) return { kind: "invalid" };
  let q: URLSearchParams;
  try {
    const i = url.indexOf("?");
    q = new URLSearchParams(i < 0 ? "" : url.slice(i + 1).split("#")[0]);
  } catch {
    return { kind: "invalid" };
  }
  if (!expectedState || q.get("state") !== expectedState) return { kind: "stateMismatch" };
  const error = q.get("error");
  if (error) return error === "access_denied" ? { kind: "denied" } : { kind: "invalid", message: q.get("error_description") ?? undefined };
  const code = q.get("code");
  if (!code) return { kind: "invalid" };
  const hub = allowedPlusHub(q.get("hub"), portal);
  if (!hub) return { kind: "badHub" };
  return { kind: "code", hub, code, edgeHeaders: decodeEdgeHeaders(q.get("edge")) };
}

/** GET /api/v1/plus, or null on a self-hosted Hub (404) or a Hub too old to know it. */
export async function plusStatusOrNull(api: ApiClient, signal?: AbortSignal): Promise<PlusStatus | null> {
  try {
    const s = await api.plus.status(signal);
    return s && s.hosted ? s : null;
  } catch (err) {
    if (err instanceof ApiError && (err.status === 404 || err.status === 405)) return null;
    throw err;
  }
}

/** The product name of a plan, as shown in the apps (never translated). */
export function plusPlanName(plan: PlusStatus["plan"]): string {
  return plan === "family" ? "Postern+ Family" : "Postern+";
}

/** Reads a step-up failure of delete-account: whether a password can confirm (else a 2FA code
 *  or the browser). null when `err` isn't a step-up request. */
export function plusStepUp(err: unknown): { password: boolean; message: string } | null {
  if (!(err instanceof ApiError) || err.code !== "reauth_required") return null;
  const d = err.details as { password?: unknown } | undefined;
  return { password: d?.password === true, message: err.message };
}
