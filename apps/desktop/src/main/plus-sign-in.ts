/**
 * "Continue with Postern+": the sign-in in the system browser (plus-policy.ts has the rules).
 *
 * The app registers itself for postern:// links, opens the portal's /app/connect page with
 * shell.openExternal and waits (at most 15 minutes, "Cancel" ends it) for the browser to hand
 * back postern://plus-callback?hub=…&code=…&state=…. index.ts passes every such link it gets
 * (open-url on macOS, a second launch's arguments on Windows and Linux, the first launch's
 * arguments) to deliverPlusCallback. The code is then redeemed at the Hub exactly like the
 * Hub's own sign-in window does (app-login.ts exchangeAppCode): a device token, the gateway
 * headers and the account key sealed to this computer's device key.
 */
import { app, shell } from "electron";
import os from "node:os";
import { exchangeAppCode, type SignInResult } from "./app-login";
import { createPkce, desktopDeviceName } from "./direct-policy";
import { registerPosternLinks } from "./mail-handler";
import {
  PLUS_SIGN_IN_TIMEOUT_MS,
  parsePlusCallback,
  plusCallbackFailure,
  plusConnectUrl,
  plusFailureMessage,
  plusLangFor,
  plusPortalUrl,
  type PlusFailure,
} from "./plus-policy";
import { state } from "./state";
import { newDeviceKey, publicKeyParam } from "./zero-access";
import { loadConfig } from "./config";
import { tr } from "./i18n";

export type PlusSignInResult =
  | (Extract<SignInResult, { ok: true }> & { hubUrl: string })
  | { ok: false; cancelled: true }
  | { ok: false; cancelled: false; failure: PlusFailure; title: string; detail: string; raw?: string };

export interface PlusSignInHooks {
  /** The browser answered: the app is redeeming the code. */
  onFinishing?: () => void;
}

interface Pending {
  /** Takes a callback; true when it belonged to this sign-in (or ended it). */
  deliver: (url: string) => boolean;
  cancel: () => void;
}

let pending: Pending | null = null;

/** The portal: POSTERN_PLUS_URL (development), else plus.posternmail.app. */
export function plusPortal(): string {
  return plusPortalUrl(process.env.POSTERN_PLUS_URL);
}

/** True while the app waits for the browser. */
export function plusSignInPending(): boolean {
  return pending !== null;
}

/** Hands a postern://plus-callback link to the sign-in waiting for it. False when none is waiting. */
export function deliverPlusCallback(url: string): boolean {
  return pending ? pending.deliver(url) : false;
}

/** "Cancel" on the connect screen: stop waiting (no error is shown). */
export function cancelPlusSignIn(): void {
  pending?.cancel();
}

function failed(failure: PlusFailure, message?: string, raw?: string): PlusSignInResult {
  const m = plusFailureMessage(failure, message);
  return raw ? { ok: false, cancelled: false, failure, ...m, raw } : { ok: false, cancelled: false, failure, ...m };
}

/** Opens the portal in the browser and resolves once the app is signed in to the user's Hub (or why not). */
export function signInWithPlus(hooks: PlusSignInHooks = {}): Promise<PlusSignInResult> {
  pending?.cancel(); // one at a time: a new start replaces an old one
  const portal = plusPortal();
  const pkce = createPkce();
  const deviceKey = newDeviceKey();
  const url = plusConnectUrl({
    portal,
    deviceName: desktopDeviceName(process.platform, os.hostname()),
    codeChallenge: pkce.challenge,
    state: pkce.state,
    publicKey: publicKeyParam(deviceKey),
    lang: loadConfig().prefs.language ?? plusLangFor([...app.getPreferredSystemLanguages(), app.getLocale()]),
  });

  return new Promise<PlusSignInResult>((resolve) => {
    let settled = false;
    let exchanging = false;
    const timer = setTimeout(() => settle(failed("timeout")), PLUS_SIGN_IN_TIMEOUT_MS);
    const settle = (r: PlusSignInResult) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      if (pending === me) pending = null;
      resolve(r);
    };
    const me: Pending = {
      cancel: () => settle({ ok: false, cancelled: true }),
      deliver: (link) => {
        if (settled || exchanging) return true; // a second click on the same link: already handled
        const cb = parsePlusCallback(link, pkce.state, portal);
        const failure = plusCallbackFailure(cb);
        if (failure || cb.kind !== "code") {
          settle(failed(failure?.kind ?? "other", failure?.message));
          return true;
        }
        exchanging = true;
        hooks.onFinishing?.();
        void exchangeAppCode(cb.hub, cb.code, pkce.verifier, cb.edgeHeaders, deviceKey).then((r) => {
          if (r.ok) settle({ ...r, hubUrl: cb.hub });
          else if (r.network) settle(failed("offline", undefined, r.raw));
          else if (r.status === 400) settle(failed("expired", undefined, r.raw));
          else settle(failed("other", r.detail, r.raw));
        });
        return true;
      },
    };
    pending = me;

    // postern:// must reach this app before the browser sends it there.
    registerPosternLinks();
    if (state.smoke) return; // tests deliver the callback themselves
    shell.openExternal(url).catch((err: unknown) => {
      settle(failed("other", tr("Your browser couldn't be opened. Check that a default browser is set, then try again."), err instanceof Error ? err.message : String(err)));
    });
  });
}
