/**
 * App sign-in through the browser (PLUS-CONTRACTS, API.md "App sign-in through the browser"):
 * the parameters an app opens /app/connect with, and where Cancel goes.
 */
import { isLang } from "./i18n";
import type { Lang } from "./types";

export const CLIENTS = ["ios", "mac", "windows", "android", "desktop", "web"] as const;
export type ConnectClient = (typeof CLIENTS)[number];

export interface ConnectParams {
  client: ConnectClient;
  device: string;
  redirectUri: string;
  codeChallenge: string;
  publicKey: string | null;
  state: string;
  lang: Lang | null;
}

export type ConnectProblem = "redirect_uri" | "client" | "code_challenge" | "public_key" | "state";

export type ConnectParse =
  | { ok: true; params: ConnectParams }
  /** `cancelUrl` is set when the redirect is safe to use: the app can be told what went wrong. */
  | { ok: false; problem: ConnectProblem; cancelUrl: string | null };

const B64URL = /^[A-Za-z0-9_-]+$/;
const B64 = /^[A-Za-z0-9+/]+={0,2}$/;

/** Drops control characters (a device name is shown as text). */
function stripControl(s: string): string {
  let out = "";
  for (const ch of s) {
    const c = ch.codePointAt(0)!;
    if (c >= 0x20 && c !== 0x7f) out += ch;
  }
  return out;
}

/** Only the apps' own scheme: never a web page (that would hand a code to a website). */
export function validRedirect(uri: string | null): uri is string {
  if (!uri || !uri.startsWith("postern://") || uri.length > 512) return false;
  return !/[\s<>"]/.test(uri);
}

function decodeKey(s: string): Uint8Array | null {
  const t = s.trim();
  let std: string;
  if (B64URL.test(t)) std = t.replace(/-/g, "+").replace(/_/g, "/");
  else if (B64.test(t)) std = t.replace(/=+$/, "");
  else return null;
  while (std.length % 4) std += "=";
  try {
    const bin = atob(std);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  } catch {
    return null;
  }
}

/** A 65-byte uncompressed P-256 point, in base64 or base64url. */
export function validPublicKey(s: string): boolean {
  const k = decodeKey(s);
  return !!k && k.length === 65 && k[0] === 4;
}

/** Appends query parameters to a redirect URI that may already have some. */
export function withParams(uri: string, params: Record<string, string>): string {
  const q = new URLSearchParams(params).toString();
  const hash = uri.indexOf("#");
  const base = hash >= 0 ? uri.slice(0, hash) : uri;
  return `${base}${base.includes("?") ? "&" : "?"}${q}`;
}

/** Where Cancel sends the browser: back to the app, which shows nothing happened. */
export function cancelUrl(redirectUri: string, state: string, error = "access_denied"): string {
  return withParams(redirectUri, { error, state });
}

export function parseConnect(search: string | URLSearchParams): ConnectParse {
  const q = typeof search === "string" ? new URLSearchParams(search) : search;
  const redirectUri = q.get("redirect_uri");
  if (!validRedirect(redirectUri)) return { ok: false, problem: "redirect_uri", cancelUrl: null };
  const state = q.get("state") ?? "";
  if (!state || state.length > 512) return { ok: false, problem: "state", cancelUrl: null };
  const fail = (problem: ConnectProblem): ConnectParse => ({ ok: false, problem, cancelUrl: cancelUrl(redirectUri, state, "invalid_request") });

  const client = q.get("client") ?? "";
  if (!(CLIENTS as readonly string[]).includes(client)) return fail("client");
  const challenge = q.get("code_challenge") ?? "";
  if (challenge.length < 43 || challenge.length > 128 || !B64URL.test(challenge)) return fail("code_challenge");
  const publicKey = q.get("public_key");
  if (publicKey && !validPublicKey(publicKey)) return fail("public_key");
  const device = stripControl(q.get("device") ?? "").trim().slice(0, 80);
  const lang = q.get("lang");
  return {
    ok: true,
    params: {
      client: client as ConnectClient,
      device,
      redirectUri,
      codeChallenge: challenge,
      publicKey: publicKey ? publicKey.trim() : null,
      state,
      lang: isLang(lang) ? lang : null,
    },
  };
}

/** The body of POST /api/app/connect. */
export function connectBody(p: ConnectParams) {
  return {
    client: p.client,
    device: p.device,
    redirectUri: p.redirectUri,
    codeChallenge: p.codeChallenge,
    publicKey: p.publicKey ?? undefined,
    state: p.state,
  };
}
