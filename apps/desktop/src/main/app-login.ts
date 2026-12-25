/**
 * Direct mode sign-in through the Hub's own pages (passkeys and SSO are bound
 * to the Hub's origin, so the app can't sign in by itself).
 *
 * A separate window shows {hub}/app-login?redirect_uri=postern://auth&…
 * (PKCE S256). The Hub's web app signs the user in, asks for consent and
 * navigates to postern://auth?code=…&state=…, which this window intercepts
 * (no OS protocol handler involved). The code and verifier are exchanged at
 * POST {hub}/api/v1/auth/app-token for a device bearer token.
 *
 * A Hub behind Cloudflare Access first sends the window to the Access sign-in
 * page (https://<team>.cloudflareaccess.com, an email code) and back through
 * {hub}/cdn-cgi/access/authorized; the navigation policy allows that detour.
 * The redirect and the exchange then hand the app the Access service-token
 * headers (`edge`, AuthResult.edgeHeaders) it needs for every later request.
 *
 * Zero-access (docs/dev/ZERO-ACCESS.md, "App sign-in"): each sign-in makes a
 * device key; its public half goes in the page's URL (`device_key`). When the
 * account has an encryption password and the page holds the account key K, it
 * seals K to that key, and `app-token` hands the box back
 * (AuthResult.sealedAccountKey). This window opens it; K never reaches a page.
 */
import { app, BrowserWindow, session, type Session } from "electron";
import os from "node:os";
import type { AuthResult } from "@postern/protocol";
import { appIcon } from "./assets";
import {
  appLoginUrl,
  createPkce,
  desktopDeviceName,
  isAccessLoginUrl,
  isAuthRedirect,
  parseAuthRedirect,
  usableEdgeHeaders,
  type EdgeHeaders,
} from "./direct-policy";
import { hubRequest, jsonBody, type HubResponse } from "./hub-net";
import { registerSignInContents, signInContext } from "./navigation";
import { originOf, sameOrigin } from "./policy";
import { state } from "./state";
import { background } from "./windows";
import { newDeviceKey, openAccountKey, publicKeyParam, type DeviceKeyPair } from "./zero-access";
import { tr } from "./i18n";

/** In-memory session: the Hub's browser cookies don't outlive the sign-in. */
export const SIGN_IN_PARTITION = "mailclient-hub-sign-in";
const SIGN_IN_TIMEOUT_MS = 15 * 60 * 1000;

export type SignInResult =
  | {
      ok: true;
      token: string;
      auth: AuthResult;
      edgeHeaders: EdgeHeaders | null;
      /** The device key registered with this sign-in. */
      deviceKey: DeviceKeyPair;
      /** The account key K (base64) when the sign-in page sealed it to this computer, else null. */
      accountKey: string | null;
    }
  | {
      ok: false;
      code: "sign_in_cancelled" | "sign_in_failed";
      title: string;
      detail: string;
      raw?: string;
      /** The exchange: the Hub didn't answer (network), or answered with this HTTP status. */
      network?: boolean;
      status?: number;
    };

export interface SignInHooks {
  /** The sign-in window is on screen. */
  onShown?: () => void;
  /** The user is done in the window (it is hidden); the app is finishing the sign-in. */
  onFinishing?: () => void;
}

let hardened: Session | null = null;

function signInSession(): Session {
  const ses = session.fromPartition(SIGN_IN_PARTITION);
  if (hardened === ses) return ses;
  hardened = ses;
  ses.setPermissionRequestHandler((wc, permission, callback, details) => {
    // Custom-scheme navigations (postern://auth) can arrive here instead of will-navigate.
    if (permission === "openExternal") {
      const ext = "externalURL" in details && typeof details.externalURL === "string" ? details.externalURL : "";
      if (isAuthRedirect(ext)) signInContext(wc)?.onRedirect(ext);
    }
    callback(false);
  });
  ses.setPermissionCheckHandler(() => false);
  ses.setDevicePermissionHandler(() => false);
  ses.setUserAgent(`${ses.getUserAgent()} PosternDesktop/${app.getVersion()}`);
  return ses;
}

function fail(code: "sign_in_cancelled" | "sign_in_failed", title: string, detail: string, raw?: string): Extract<SignInResult, { ok: false }> {
  return raw ? { ok: false, code, title, detail, raw } : { ok: false, code, title, detail };
}

/**
 * Exchanges the code for a device token. `redirectEdge`: the gateway headers
 * from the sign-in redirect (needed to get through Access at all); the ones in
 * the answer win when present. Also the last step of the Postern+ sign-in
 * through the browser (plus-sign-in.ts): the same code, the same exchange.
 */
export async function exchangeAppCode(hubUrl: string, code: string, codeVerifier: string, redirectEdge: EdgeHeaders | null, deviceKey: DeviceKeyPair): Promise<SignInResult> {
  let res: HubResponse;
  try {
    res = await hubRequest(`${hubUrl}/api/v1/auth/app-token`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json", "X-MC-Client": "desktop" },
      body: JSON.stringify({ code, codeVerifier }),
      edgeHeaders: redirectEdge,
      hubUrl,
      timeoutMs: 20_000,
    });
  } catch (err) {
    return { ...fail("sign_in_failed", tr("Couldn't finish signing in"), tr("Your Hub didn't answer. Check your connection and try again."), err instanceof Error ? err.message : String(err)), network: true };
  }
  if (res.kind === "gateway") {
    return fail(
      "sign_in_failed",
      tr("Cloudflare Access turned this computer away"),
      redirectEdge
        ? tr("Your Hub is protected by Cloudflare Access, and the pass it gave this computer wasn't accepted. Whoever runs your Hub needs to check its Cloudflare Access service token and policy.")
        : tr("Your Hub is protected by Cloudflare Access, but it didn't give this computer a pass for it. Whoever runs your Hub needs to set up a Cloudflare Access service token for it."),
      redirectEdge ? "Access rejected the service token (POSTERN_ACCESS_CLIENT_ID / POSTERN_ACCESS_CLIENT_SECRET, Access policy)" : "The Hub sent no Access service token (POSTERN_ACCESS_CLIENT_ID / POSTERN_ACCESS_CLIENT_SECRET are not set)",
    );
  }
  const body = (jsonBody(res) ?? null) as unknown;
  if (res.status < 200 || res.status > 299) {
    const msg = (body as { error?: { message?: string } } | null)?.error?.message;
    return { ...fail("sign_in_failed", tr("Couldn't finish signing in"), msg || tr("Your Hub didn't accept the sign-in. Try signing in again."), `HTTP ${res.status}`), status: res.status };
  }
  const auth = body as AuthResult | null;
  if (!auth || typeof auth.token !== "string" || !auth.token) {
    return fail("sign_in_failed", tr("Couldn't finish signing in"), tr("Your Hub answered, but without a sign-in for this computer. Update your Hub and try again."));
  }
  let accountKey: string | null = null;
  if (typeof auth.sealedAccountKey === "string" && auth.sealedAccountKey) {
    try {
      accountKey = openAccountKey(deviceKey, auth.sealedAccountKey);
    } catch (err) {
      // Not fatal: the app asks for the password once when the Hub is locked.
      console.warn("[direct] the account key from the sign-in can't be opened:", err instanceof Error ? err.message : err);
    }
  }
  return { ok: true, token: auth.token, auth, edgeHeaders: usableEdgeHeaders(auth.edgeHeaders) ?? redirectEdge, deviceKey, accountKey };
}

/** Signs the Hub's browser session in the sign-in window out (it was only needed for consent). */
async function dropBrowserSession(win: BrowserWindow, hubUrl: string): Promise<void> {
  try {
    if (!win.isDestroyed() && sameOrigin(win.webContents.getURL(), hubUrl)) {
      await Promise.race([
        win.webContents.executeJavaScript(
          `fetch("/api/v1/auth/logout", { method: "POST", credentials: "include", headers: { "X-MC-Client": "web" } }).then(() => 1, () => 0)`,
        ),
        new Promise((r) => setTimeout(r, 3000)),
      ]);
    }
  } catch {
    // best effort
  }
  try {
    await session.fromPartition(SIGN_IN_PARTITION).clearStorageData();
  } catch {
    // best effort
  }
}

/** Opens the Hub's sign-in page and resolves with a device token (or why not). */
export function signInThroughHub(hubUrl: string, hubName: string, parent: BrowserWindow | null, hooks: SignInHooks = {}): Promise<SignInResult> {
  const hubOrigin = originOf(hubUrl) ?? hubUrl;
  const pkce = createPkce();
  const deviceKey = newDeviceKey();
  const startUrl = appLoginUrl(hubOrigin, {
    state: pkce.state,
    challenge: pkce.challenge,
    deviceName: desktopDeviceName(process.platform, os.hostname()),
    deviceKey: publicKeyParam(deviceKey),
  });
  const isMac = process.platform === "darwin";
  const win = new BrowserWindow({
    width: 520,
    height: 720,
    minWidth: 420,
    minHeight: 520,
    show: false,
    // Attached to the connect screen on every platform: it stays in front of it and moves with it.
    parent: parent && !parent.isDestroyed() ? parent : undefined,
    title: tr("Sign in to {name}", { name: hubName || new URL(hubOrigin).host }),
    backgroundColor: background(),
    icon: isMac ? undefined : appIcon(),
    autoHideMenuBar: true,
    fullscreenable: false,
    webPreferences: {
      // No preload: the Hub's pages here get neither the desktop bridge nor the local API.
      session: signInSession(),
      contextIsolation: true,
      sandbox: true,
      nodeIntegration: false,
      nodeIntegrationInSubFrames: false,
      webSecurity: true,
      allowRunningInsecureContent: false,
      webviewTag: false,
      navigateOnDragDrop: false,
      safeDialogs: true,
      spellcheck: false,
    },
  });
  if (!isMac) win.setMenuBarVisibility(false);
  state.signInWindow = win;
  const wc = win.webContents;

  return new Promise<SignInResult>((resolve) => {
    let settled = false;
    let exchanging = false;
    let returns = 0;
    const timer = setTimeout(() => settle(fail("sign_in_cancelled", tr("Sign-in timed out"), tr("The sign-in window was open for a long time. Try again."))), SIGN_IN_TIMEOUT_MS);
    const settle = (r: SignInResult, close = true) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      if (state.signInWindow === win) state.signInWindow = null;
      resolve(r);
      if (close && !win.isDestroyed()) win.destroy();
    };

    registerSignInContents(wc, hubOrigin, (url) => {
      if (settled || exchanging) return;
      const parsed = parseAuthRedirect(url, pkce.state);
      if (!parsed.ok) {
        if (parsed.error === "access_denied") settle(fail("sign_in_cancelled", tr("Sign-in cancelled"), tr("You didn't allow Postern on this computer. Connect again whenever you like.")));
        else if (parsed.error === "state_mismatch") settle(fail("sign_in_failed", tr("Couldn't finish signing in"), tr("The answer from the sign-in page didn't match this request. Try again.")));
        else settle(fail("sign_in_failed", tr("Couldn't finish signing in"), parsed.message ?? tr("The sign-in page sent an incomplete answer. Try again.")));
        return;
      }
      exchanging = true;
      // The user is done here: don't leave the consent page sitting there while the app finishes.
      if (!win.isDestroyed()) win.hide();
      hooks.onFinishing?.();
      void (async () => {
        const r = await exchangeAppCode(hubOrigin, parsed.code, pkce.verifier, parsed.edgeHeaders ?? null, deviceKey);
        await dropBrowserSession(win, hubOrigin);
        settle(r);
      })();
    });

    win.on("closed", () => {
      if (!exchanging) settle(fail("sign_in_cancelled", tr("Sign-in cancelled"), tr("The sign-in window was closed before you finished.")), false);
    });
    // Signed in, but the Hub's web app went to the mailbox instead of back to the
    // consent page (e.g. right after creating a new Hub's first account): resume.
    const resume = (_e: unknown, url: string) => {
      if (settled || exchanging || !sameOrigin(url, hubOrigin)) return;
      try {
        if (!/^\/mail(\/|$)/.test(new URL(url).pathname)) return;
      } catch {
        return;
      }
      if (returns >= 3) {
        settle(fail("sign_in_failed", tr("Couldn't finish signing in"), tr("Your Hub kept opening your mailbox instead of asking to connect this computer. Try again; if it keeps happening, update your Hub.")));
        return;
      }
      returns++;
      // The mailbox doesn't belong in this small window: cover it while going back to the sign-in page.
      if (!win.isDestroyed()) win.setTitle(tr("Finishing sign-in…"));
      void wc.insertCSS("html { visibility: hidden !important; }").catch(() => undefined);
      void wc.loadURL(startUrl).catch(() => undefined);
    };
    wc.on("did-navigate", resume);
    wc.on("did-navigate-in-page", resume);
    wc.on("did-fail-load", (_e, code, description, validatedURL, isMainFrame) => {
      if (!isMainFrame || code === -3 || settled) return;
      if (isAccessLoginUrl(validatedURL)) {
        // The Cloudflare Access detour (email code) on the way to the Hub's page.
        settle(fail("sign_in_failed", tr("Couldn't open the Cloudflare Access sign-in page"), tr("Check your internet connection and try again."), `${description} (${code})`));
        return;
      }
      if (!sameOrigin(validatedURL, hubOrigin)) return;
      settle(fail("sign_in_failed", tr("Couldn't open your Hub's sign-in page"), tr("Check that your Hub is reachable from this computer, then try again."), `${description} (${code})`));
    });
    win.once("ready-to-show", () => {
      if (win.isDestroyed() || settled || exchanging) return;
      if (!state.smoke) win.show();
      hooks.onShown?.();
    });
    void wc.loadURL(startUrl).catch(() => undefined);
  });
}
