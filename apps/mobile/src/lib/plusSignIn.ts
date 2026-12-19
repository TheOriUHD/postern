import { ApiError, parsePlusCallback, plusConnectUrl, type PlusClient } from "@postern/core";
import type { AuthResult, EdgeHeaders } from "@postern/protocol";

/**
 * "Continue with Postern+": the sign-in through the browser (docs/dev/private/PLUS-CONTRACTS.md,
 * packages/core/src/plus.ts). Free of React Native, so everything it touches comes in as `deps`
 * (see plusSignInNative.ts for the app's wiring).
 *
 * 1. PKCE verifier + challenge, `state` and this device's public key.
 * 2. `<portal>/app/connect?…` in the browser; the pending request is saved, so a callback that
 *    starts the app afresh (Android may end the app while the browser is in front) can finish it.
 * 3. The callback `postern://plus-callback?hub=…&code=…&state=…[&edge=…]` comes back through the
 *    browser session's own result, a `url` event, or the router (+native-intent) → deliverPlusCallback.
 * 4. State, error, code and Hub are checked (parsePlusCallback), then the code is redeemed at
 *    `<hub>/api/v1/auth/app-token`. The caller signs in with the result like any Hub sign-in.
 */

/** The browser has this long to answer. */
export const PLUS_SIGN_IN_TIMEOUT_MS = 15 * 60_000;

export type PlusSignInFailure =
  | { kind: "denied" }
  | { kind: "stateMismatch" }
  | { kind: "badHub" }
  | { kind: "expired" }
  | { kind: "offline" }
  | { kind: "timeout" }
  | { kind: "other"; message?: string };

export type PlusSignInOutcome =
  | { kind: "redeemed"; hub: string; auth: AuthResult; edgeHeaders: EdgeHeaders | null }
  | { kind: "cancelled" }
  | { kind: "failed"; failure: PlusSignInFailure };

/** A sign-in waiting for the browser, as saved on the device. */
export interface PendingPlusSignIn {
  state: string;
  verifier: string;
  portal: string;
  startedAt: number;
}

/** What the browser session reported: the callback, or that it closed without one. */
export type PlusBrowserResult = { kind: "callback"; url: string } | { kind: "closed" };

export interface PlusRedeemDeps {
  /** POST <hub>/api/v1/auth/app-token { code, codeVerifier } (with the edge headers). */
  redeem(hub: string, code: string, verifier: string, edgeHeaders: EdgeHeaders | null): Promise<AuthResult>;
}

export interface PlusPendingStore {
  save(pending: PendingPlusSignIn): Promise<void>;
  load(): Promise<PendingPlusSignIn | null>;
  clear(): Promise<void>;
}

export interface PlusSignInDeps extends PlusRedeemDeps {
  portal: string;
  client: PlusClient;
  deviceName: string;
  lang: "en" | "de";
  createPkce(): Promise<{ verifier: string; challenge: string; state: string }>;
  /** base64url of the 65-byte uncompressed P-256 point, or undefined without a device key. */
  devicePublicKey(): Promise<string | undefined>;
  /** Opens the connect page. Resolves when the browser session ends. */
  openBrowser(url: string): Promise<PlusBrowserResult>;
  /**
   * Whether the browser closing without a callback ends the sign-in (iOS: the user cancelled the
   * sheet). On Android the browser "closes" whenever the app comes back to the front, so the
   * app keeps waiting there, with a Cancel button.
   */
  closedBrowserCancels: boolean;
  pending: PlusPendingStore;
  timeoutMs?: number;
  now?: () => number;
}

// ─────────────────────────────────────────────── callback delivery ──

let waiter: ((url: string) => void) | null = null;
let running = false;
/** States whose callback was taken: a second copy of the same link is ignored. */
const consumed = new Set<string>();

/**
 * Hands a `postern://plus-callback…` link to the sign-in waiting for it. true when one took it
 * (or one is running and will finish on its own); false when none is waiting here.
 */
export function deliverPlusCallback(url: string): boolean {
  if (waiter) {
    waiter(url);
    return true;
  }
  return running;
}

/** True while a sign-in started on this screen is under way. */
export function plusSignInRunning(): boolean {
  return running;
}

// ─────────────────────────────────────────────────────── the flow ──

/** The failure for an error of the app-token exchange. */
export function redeemFailure(err: unknown): PlusSignInFailure {
  if (err instanceof ApiError) {
    if (err.isNetwork) return { kind: "offline" };
    if (err.status === 400 || err.status === 401 || err.status === 410) return { kind: "expired" };
    return { kind: "other", message: err.message };
  }
  if (err instanceof TypeError) return { kind: "offline" };
  return { kind: "other", message: err instanceof Error ? err.message : undefined };
}

/** Checks a callback against the pending request and redeems its code. */
export async function finishPlusCallback(url: string, pending: PendingPlusSignIn, deps: PlusRedeemDeps): Promise<PlusSignInOutcome> {
  const cb = parsePlusCallback(url, pending.state, pending.portal);
  switch (cb.kind) {
    case "stateMismatch":
    case "denied":
    case "badHub":
      return { kind: "failed", failure: { kind: cb.kind } };
    case "invalid":
      return { kind: "failed", failure: { kind: "other", message: cb.message } };
    case "code":
      break;
  }
  consumed.add(pending.state);
  try {
    const auth = await deps.redeem(cb.hub, cb.code, pending.verifier, cb.edgeHeaders);
    return { kind: "redeemed", hub: cb.hub, auth, edgeHeaders: cb.edgeHeaders };
  } catch (err) {
    return { kind: "failed", failure: redeemFailure(err) };
  }
}

/**
 * Runs the sign-in from the button: opens the browser and waits for the callback, `signal`
 * (the Cancel button) or the timeout. Never rejects.
 */
export async function runPlusSignIn(deps: PlusSignInDeps, signal?: AbortSignal): Promise<PlusSignInOutcome> {
  if (running) return { kind: "cancelled" };
  running = true;
  const now = deps.now ?? Date.now;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let onAbort: (() => void) | undefined;
  try {
    if (signal?.aborted) return { kind: "cancelled" };
    let pkce: { verifier: string; challenge: string; state: string };
    let publicKey: string | undefined;
    try {
      pkce = await deps.createPkce();
      publicKey = await deps.devicePublicKey();
    } catch (err) {
      return { kind: "failed", failure: { kind: "other", message: err instanceof Error ? err.message : undefined } };
    }
    const pending: PendingPlusSignIn = { state: pkce.state, verifier: pkce.verifier, portal: deps.portal, startedAt: now() };
    await deps.pending.save(pending).catch(() => undefined);
    const url = plusConnectUrl({
      portal: deps.portal,
      client: deps.client,
      deviceName: deps.deviceName,
      codeChallenge: pkce.challenge,
      state: pkce.state,
      publicKey,
      lang: deps.lang,
    });

    type Wake = { kind: "callback"; url: string } | { kind: "cancelled" } | { kind: "timeout" } | { kind: "failed"; message?: string };
    const wake = await new Promise<Wake>((resolve) => {
      let done = false;
      const finish = (w: Wake) => {
        if (done) return;
        done = true;
        waiter = null;
        resolve(w);
      };
      waiter = (u) => finish({ kind: "callback", url: u });
      onAbort = () => finish({ kind: "cancelled" });
      signal?.addEventListener("abort", onAbort);
      timer = setTimeout(() => finish({ kind: "timeout" }), deps.timeoutMs ?? PLUS_SIGN_IN_TIMEOUT_MS);
      deps.openBrowser(url).then(
        (r) => {
          if (r.kind === "callback") finish({ kind: "callback", url: r.url });
          else if (deps.closedBrowserCancels) finish({ kind: "cancelled" });
        },
        (err: unknown) => finish({ kind: "failed", message: err instanceof Error ? err.message : undefined }),
      );
    });

    if (wake.kind === "callback") return await finishPlusCallback(wake.url, pending, deps);
    if (wake.kind === "timeout") return { kind: "failed", failure: { kind: "timeout" } };
    if (wake.kind === "failed") return { kind: "failed", failure: { kind: "other", message: wake.message } };
    return { kind: "cancelled" };
  } finally {
    waiter = null;
    if (timer) clearTimeout(timer);
    if (onAbort) signal?.removeEventListener("abort", onAbort);
    await deps.pending.clear().catch(() => undefined);
    running = false;
  }
}

/**
 * A callback that arrived with no sign-in waiting on this screen (the app was started afresh by
 * the link): finishes the saved request. null when there is nothing to finish (no saved request,
 * or this callback was already used), so the link is ignored.
 */
export async function resumePlusSignIn(
  url: string,
  deps: PlusRedeemDeps & { pending: PlusPendingStore; timeoutMs?: number; now?: () => number },
): Promise<PlusSignInOutcome | null> {
  if (running) return null;
  const pending = await deps.pending.load().catch(() => null);
  if (!pending || consumed.has(pending.state)) return null;
  running = true;
  try {
    await deps.pending.clear().catch(() => undefined);
    if ((deps.now ?? Date.now)() - pending.startedAt > (deps.timeoutMs ?? PLUS_SIGN_IN_TIMEOUT_MS)) {
      return { kind: "failed", failure: { kind: "timeout" } };
    }
    return await finishPlusCallback(url, pending, deps);
  } finally {
    running = false;
  }
}
