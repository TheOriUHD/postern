/**
 * Postern+ (the hosted Hub) sign-in through the system browser, without Electron imports
 * (unit-tested with `node --test`).
 *
 * The rules are packages/core/src/plus.ts's, the reference every app follows (contract:
 * docs/dev/private/PLUS-CONTRACTS.md). This package doesn't link @postern/core (the main
 * process is plain Node, its tests run the TypeScript sources directly), so the few functions
 * it needs live here; test/plus-policy.test.mjs runs the same cases against both copies.
 *
 * 1. The app opens <portal>/app/connect?client=desktop&…&redirect_uri=postern://plus-callback
 *    in the browser (PKCE S256, a random state, the device key as the Hub's /app-login takes it).
 * 2. The portal signs the user in and hands over to their Hub, whose app-login page sends the
 *    browser to postern://plus-callback?hub=…&code=…&state=…[&edge=…]: the OS gives that to
 *    this app (open-url on macOS, a second launch's arguments elsewhere).
 * 3. The app checks state and Hub, then redeems the code at <hub>/api/v1/auth/app-token exactly
 *    like the Hub's own sign-in window does.
 */
import type { EdgeHeaders } from "@postern/protocol";
import { decodeEdgeHeaders } from "./direct-policy";
import { tr } from "../shared/i18n.ts";

export const DEFAULT_PLUS_PORTAL = "https://plus.posternmail.app";
export const PLUS_REDIRECT_URI = "postern://plus-callback";
/** The URL scheme the OS hands to this app. */
export const POSTERN_SCHEME = "postern";
/** How long the app waits for the browser before giving up. */
export const PLUS_SIGN_IN_TIMEOUT_MS = 15 * 60 * 1000;

export function isLocalHost(host: string): boolean {
  const h = host.toLowerCase().replace(/^\[|\]$/g, "");
  return h === "localhost" || h === "127.0.0.1" || h === "::1" || h.endsWith(".localhost") || h.endsWith(".test");
}

/** The portal's origin from a configured value (POSTERN_PLUS_URL); "" or anything unsafe → the default. */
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
  deviceName: string;
  /** base64url(SHA-256(verifier)). */
  codeChallenge: string;
  state: string;
  /** The device key as the Hub's app-login page takes `device_key` (base64url, 65-byte point). */
  publicKey?: string;
  lang: "en" | "de";
}

/** The portal page that starts the sign-in of this app (`client=desktop`). */
export function plusConnectUrl(p: PlusConnectParams): string {
  const u = new URL("/app/connect", plusPortalUrl(p.portal));
  u.searchParams.set("client", "desktop");
  u.searchParams.set("device", p.deviceName);
  u.searchParams.set("redirect_uri", PLUS_REDIRECT_URI);
  u.searchParams.set("code_challenge", p.codeChallenge);
  u.searchParams.set("code_challenge_method", "S256");
  if (p.publicKey) u.searchParams.set("public_key", p.publicKey);
  u.searchParams.set("state", p.state);
  u.searchParams.set("lang", p.lang);
  return u.toString();
}

/**
 * The Hub address from a callback, as its origin, or null when it isn't a Postern+ Hub of this
 * portal: https://<id>.hub.<the portal's parent domain>, nothing else in the address. A portal on
 * this computer (development) accepts Hubs on this computer only.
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

/** True for postern://plus-callback (any query). Never postern://auth: that one belongs to the Hub sign-in window. */
export function isPlusCallback(url: string): boolean {
  return /^postern:\/\/plus-callback(?:[/?#]|$)/i.test(url.trim());
}

/** Reads the callback: the state first, then an error, then the code, then the Hub. */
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

/** Finds the callback among command-line arguments (a protocol launch on Windows/Linux). */
export function plusCallbackFromArgv(argv: readonly string[]): string | undefined {
  return argv.find((a) => typeof a === "string" && isPlusCallback(a));
}

/** The language the portal should use: German for a German system, else English. */
export function plusLangFor(locales: readonly string[]): "en" | "de" {
  const first = locales.find((l) => typeof l === "string" && l.trim()) ?? "";
  return first.toLowerCase().split(/[-_]/)[0] === "de" ? "de" : "en";
}

// ── words on the connect screen ─────────────────────────────────────────

export const plusWaiting = (): string => tr("Waiting for you to sign in in your browser…");
export const plusSettingUp = (): string => tr("Setting up your mail…");

export type PlusFailure = "denied" | "stateMismatch" | "badHub" | "expired" | "offline" | "timeout" | "other";

const didntFinish = (): string => tr("Sign-in didn't finish");

/** What a failed Postern+ sign-in says (title, detail). `message`: the cause, for "other". */
export function plusFailureMessage(kind: PlusFailure, message?: string): { title: string; detail: string } {
  switch (kind) {
    case "denied":
      return { title: tr("Sign-in cancelled"), detail: tr("You didn't allow Postern on this device. Sign in again whenever you like.") };
    case "stateMismatch":
      return { title: didntFinish(), detail: tr("The answer from the browser didn't match this request. Try again.") };
    case "badHub":
      return { title: didntFinish(), detail: tr("The sign-in pointed to an unknown Hub. Try again.") };
    case "expired":
      return { title: didntFinish(), detail: tr("This sign-in has expired. Start again from the app.") };
    case "offline":
      return { title: tr("Couldn't reach Postern+"), detail: tr("Check your internet connection and try again.") };
    case "timeout":
      return { title: didntFinish(), detail: tr("The browser didn't answer in time. Try again.") };
    case "other":
      return { title: didntFinish(), detail: message?.trim() || tr("Try again.") };
  }
}

/** The failure a parsed callback stands for (null: it carries a code). */
export function plusCallbackFailure(cb: PlusCallback): { kind: PlusFailure; message?: string } | null {
  switch (cb.kind) {
    case "code":
      return null;
    case "denied":
      return { kind: "denied" };
    case "stateMismatch":
      return { kind: "stateMismatch" };
    case "badHub":
      return { kind: "badHub" };
    case "invalid":
      return { kind: "other", message: cb.message ?? tr("The browser sent an incomplete answer. Try again.") };
  }
}
