/**
 * Choosing, switching and (re)opening the Hub, in one of three modes:
 * - direct (default): sign in through the Hub's pages, run the local mail
 *   engine, load the web app from it;
 * - remote ("through your Hub"): load the Hub's web app directly;
 * - embedded: run a Hub on this computer and load its web app.
 *
 * At launch the main window opens at once on the starting page and the app is
 * loaded into it when it is ready; a start that fails is explained there, with
 * "Try again", "Use a different Hub" and the log folder one click away.
 *
 * A Hub behind Cloudflare Access hands a signed-in computer its Access
 * service-token headers; they're saved with the device token and go to the
 * engine (direct) or onto the app windows' requests to the Hub (remote).
 */
import { app, dialog, net } from "electron";
import fs from "node:fs";
import path from "node:path";
import { signInThroughHub } from "./app-login";
import { plusSettingUp, plusWaiting } from "./plus-policy";
import { cancelPlusSignIn, signInWithPlus } from "./plus-sign-in";
import { forgetHub, loadConfig, rememberHub, saveConfig, type DesktopConfig, type HubMode } from "./config";
import {
  CONNECT_PROGRESS,
  RESTARTING,
  embeddedHubFailure,
  explainStartFailure,
  removeHubQuestion,
  removeLocalMailQuestion,
  savedSignInUnreadable,
  signInAgain,
  signedOutByHub,
  signedOutByUser,
  slowStartNote,
  startingNote,
  type Message,
} from "./copy";
import { hubIdFor, localAuthUrl } from "./direct-policy";
import { syncHubEdgeHeaders } from "./edge-inject";
import { embeddedHubAvailable, embeddedHubLastLines, embeddedHubRunning, restartEmbeddedHub, startEmbeddedHub, stopEmbeddedHub } from "./embedded-hub";
import {
  directModeAvailable,
  engineDataDir,
  engineReadySeconds,
  EngineSignedOutError,
  EngineStartError,
  EngineSupervisor,
  type EngineEndpoint,
  type HubCredentials,
} from "./engine";
import { checkHub, fail } from "./hub-check";
import { hubRequest } from "./hub-net";
import { normalizeHubUrl, sameOrigin } from "./policy";
import { flushPendingMailto } from "./routing";
import { hubDataDirIn, reattachAction, retarget } from "./shell-policy";
import { state, transition } from "./state";
import { clearToken, hasToken, loadAccountKey, loadEdgeHeaders, loadToken, saveToken, tokensPersist } from "./token-store";
import { registerDeviceKey } from "./account-key";
import { setBadge } from "./tray";
import {
  closeHubWindows,
  loadPrimary,
  openConnectWindow,
  openPrimaryShell,
  restoreExtraWindows,
  setAppStatus,
  setStartup,
  setStoppedMessage,
  showPrimary,
  stoppedUrl,
} from "./windows";
import { Channels, LOCAL_ORIGIN, type CheckError, type CheckOk, type CheckResult, type ConnectMode, type ConnectProgress, type RetryResult } from "../shared/ipc";
import { tr } from "./i18n";

let onChanged: () => void = () => {};

export function onHubChanged(cb: () => void): void {
  onChanged = cb;
}

let engine: EngineSupervisor | null = null;

/** The running (or restarting) mail engine in direct mode. */
export function currentEngine(): EngineSupervisor | null {
  return engine;
}

function hostOf(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

function progress(p: ConnectProgress): void {
  const wc = state.connectWindow?.webContents;
  if (wc && !wc.isDestroyed()) wc.send(Channels.progress, p);
}

function failed(code: CheckError["code"], m: Message): CheckError {
  return fail(code, m.title, m.detail, m.raw);
}

// ── the starting page ───────────────────────────────────────────────────

/** Set while the app is being opened at launch: the first activation returns to where the user was. */
let launching = false;

function beginStartup(mode: HubMode, hubName: string, phase: "starting" | "restarting" = "starting"): void {
  setStartup({ phase, mode, hubName, note: startingNote(mode, hubName), slowNote: slowStartNote(mode), title: "", detail: "" });
  openPrimaryShell();
}

function failStartup(mode: HubMode, hubName: string, m: Message): void {
  setStartup({ phase: "failed", mode, hubName, note: "", slowNote: "", title: m.title, detail: m.detail, ...(m.raw ? { raw: m.raw } : {}) });
  openPrimaryShell();
}

function launchRoute(cfg: DesktopConfig, hubUrl: string): string | null {
  if (!launching) return null;
  return cfg.lastRoute && cfg.lastRoute.hubUrl === hubUrl ? cfg.lastRoute.route : null;
}

/** Makes `appOrigin` the app's origin for `hubUrl` and opens it in the main window. */
function activate(mode: HubMode, hubUrl: string, name: string, appOrigin: string, route: string | null = null): void {
  const cfg = loadConfig();
  const same = state.appOrigin === appOrigin && state.mode === mode && state.hubUrl === hubUrl;
  const before = state.primary && !state.primary.isDestroyed() ? state.primary : null;
  if (!same) setBadge(0); // the old Hub's unread count says nothing about this one
  state.mode = mode;
  state.hubUrl = hubUrl;
  state.hubName = name;
  state.appOrigin = appOrigin;
  state.entryUrl = `${appOrigin}/`;
  setStoppedMessage(null);
  state.appStatus = "ok";
  cfg.hubUrl = hubUrl;
  cfg.hubName = name;
  cfg.mode = mode;
  saveConfig(true);
  rememberHub(hubUrl, name, mode);
  syncHubEdgeHeaders();
  let win = before;
  if (!(same && before && sameOrigin(before.webContents.getURL(), appOrigin))) {
    // Other windows belong to where the app was; the main window is reused.
    closeHubWindows(before);
    win = loadPrimary(`${appOrigin}${route ?? "/"}`);
  }
  // Same Hub, same mode, already on screen: nothing to load, just go back to it.
  if (win) flushPendingMailto(win);
  const connect = state.connectWindow && !state.connectWindow.isDestroyed() ? state.connectWindow : null;
  const reveal = () => {
    if (connect && !connect.isDestroyed()) connect.close();
    if (!state.startHidden) showPrimary();
  };
  // A window made just now shows itself when it has something to show; the connect screen stays until then.
  if (state.smoke || before || !win) reveal();
  else {
    const timer = setTimeout(reveal, 6000);
    win.once("ready-to-show", () => {
      clearTimeout(timer);
      reveal();
    });
  }
  if (launching) {
    launching = false;
    restoreExtraWindows();
  }
  onChanged();
}

async function stopEngine(): Promise<void> {
  const e = engine;
  engine = null;
  if (e) await e.stop();
}

/** Stops whatever serves the current mode before switching to `next`. */
async function leaveMode(next: HubMode, nextHubUrl: string): Promise<void> {
  const cfg = loadConfig();
  if (cfg.mode === "embedded" && next !== "embedded") await stopEmbeddedHub();
  if (engine && (next !== "direct" || engine.hubUrl !== nextHubUrl)) await stopEngine();
}

/** Makes `url` the current Hub ("through your Hub" or embedded) and opens it in the main window. */
export async function useHub(url: string, name: string, mode: "remote" | "embedded", route: string | null = null): Promise<void> {
  await leaveMode(mode, url);
  activate(mode, url, name, url, route);
}

// ── mail on this computer ───────────────────────────────────────────────

function dirBytes(dir: string, depth = 0): number {
  let total = 0;
  let entries: fs.Dirent[];
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true });
  } catch {
    return 0;
  }
  for (const e of entries) {
    const p = path.join(dir, e.name);
    try {
      if (e.isDirectory()) total += depth < 6 ? dirBytes(p, depth + 1) : 0;
      else if (e.isFile()) total += fs.statSync(p).size;
    } catch {
      // gone meanwhile
    }
  }
  return total;
}

/** How much mail is kept on this computer for a Hub (0: none). */
export function localMailBytes(hubUrl: string): number {
  const dir = engineDataDir(hubUrl);
  return fs.existsSync(dir) ? dirBytes(dir) : 0;
}

/**
 * Deletes the mail kept on this computer for a Hub: only its own folder directly under
 * <userData>/engine, never through a symbolic link, never while a process may use it.
 * True when nothing is left (or there was nothing).
 */
function deleteLocalMail(hubUrl: string): boolean {
  if (engine?.hubUrl === hubUrl || starting?.hubUrl === hubUrl) return false;
  const root = path.join(app.getPath("userData"), "engine");
  const dir = hubDataDirIn(root, hubIdFor(hubUrl), path);
  if (!dir || dir !== path.resolve(engineDataDir(hubUrl))) {
    console.error("[hub] refusing to remove a folder outside the app's data:", dir ?? "(none)");
    return false;
  }
  let st: fs.Stats;
  try {
    st = fs.lstatSync(dir);
  } catch {
    return true; // nothing kept
  }
  try {
    if (st.isSymbolicLink() || !st.isDirectory()) fs.unlinkSync(dir); // the link itself, never what it points to
    else fs.rmSync(dir, { recursive: true, force: true });
    return true;
  } catch (err) {
    console.warn("[hub] couldn't remove the local mail copy:", err);
    return false;
  }
}

/** Removes the copy of the mail kept on this computer for a Hub that isn't used that way right now. */
export async function removeLocalMail(hubUrl: string): Promise<boolean> {
  return deleteLocalMail(hubUrl);
}

/** Tells the Hub that this computer's sign-in is over (so it isn't listed there any more). Best effort. */
async function endHubSession(hubUrl: string): Promise<void> {
  const token = loadToken(hubUrl);
  if (!token) return;
  try {
    await hubRequest(`${hubUrl}/api/v1/auth/logout`, {
      method: "POST",
      headers: { Authorization: `Bearer ${token}`, "X-MC-Client": "desktop", Accept: "application/json" },
      edgeHeaders: loadEdgeHeaders(hubUrl),
      hubUrl,
      timeoutMs: 5000,
    });
  } catch {
    // unreachable: the Hub's device list keeps the entry until it is removed there
  }
}

/**
 * "Remove from recent" on the connect screen: asks first, naming what goes
 * (this computer's sign-in and the mail kept here), then removes all of it.
 */
export async function removeHub(url: string, ask = !state.smoke): Promise<boolean> {
  const entry = loadConfig().recentHubs.find((h) => h.url === url);
  if (!entry) return false; // only what the list shows
  if (url === state.hubUrl && (state.appOrigin || state.startup)) return false; // never the Hub in use (or being opened)
  if (starting?.hubUrl === url) return false;
  const name = entry.name || hostOf(url);
  const signedIn = hasToken(url);
  const bytes = localMailBytes(url);
  if (ask && (signedIn || bytes > 0)) {
    const q = removeHubQuestion(name, { signedIn, bytes });
    const parent = state.connectWindow && !state.connectWindow.isDestroyed() ? state.connectWindow : undefined;
    const opts: Electron.MessageBoxOptions = { type: "warning", buttons: [q.confirm, tr("Cancel")], defaultId: 1, cancelId: 1, message: q.message, detail: q.detail };
    const { response } = parent ? await dialog.showMessageBox(parent, opts) : await dialog.showMessageBox(opts);
    if (response !== 0) return false;
  }
  // The question took a while: the Hub may have been opened meanwhile.
  if ((url === state.hubUrl && (state.appOrigin || state.startup)) || starting?.hubUrl === url) return false;
  if (engine?.hubUrl === url) await stopEngine();
  if (signedIn) await endHubSession(url);
  clearToken(url);
  syncHubEdgeHeaders();
  if (!deleteLocalMail(url)) {
    // Keep it in the list, so the user sees it is still there and can try again.
    if (ask) {
      await dialog.showMessageBox({
        type: "warning",
        message: tr("The mail kept on this computer for {name} couldn't be deleted", { name }),
        detail: tr("This computer is signed out of it. Quit Postern, open it again and remove the Hub once more; the log folder has the details."),
      });
    }
    return false;
  }
  forgetHub(url);
  return true;
}

/** After switching a Hub to "don't keep mail on this computer": offer to remove the copy from before. */
async function offerRemoveLocalMail(hubUrl: string, name: string): Promise<void> {
  if (state.smoke) return;
  const bytes = localMailBytes(hubUrl);
  if (bytes <= 0) return;
  const q = removeLocalMailQuestion(name, bytes);
  const { response } = await dialog.showMessageBox({ type: "question", buttons: [q.confirm, tr("Keep")], defaultId: 1, cancelId: 1, message: q.message, detail: q.detail });
  if (response === 0) await removeLocalMail(hubUrl);
}

// ── direct mode ─────────────────────────────────────────────────────────

/** True unless the app says the windows' session isn't signed in to Postern on this computer. */
async function sessionOk(origin: string): Promise<boolean> {
  try {
    const res = await net.fetch(`${origin}/api/v1/auth/session`, { credentials: "include", cache: "no-store", signal: AbortSignal.timeout(4000) });
    return res.status !== 401;
  } catch {
    return true; // not answering is not "signed out"
  }
}

/**
 * Signs the windows' session in to Postern on this computer without
 * sending any window through the one-time sign-in address (which always ends
 * at the Inbox). False when that didn't work: a window has to go there.
 */
async function signInLocally(ep: EngineEndpoint): Promise<boolean> {
  try {
    await net.fetch(localAuthUrl(ep.url, ep.token), { credentials: "include", cache: "no-store", signal: AbortSignal.timeout(5000) });
  } catch {
    // judged by the probe
  }
  try {
    const res = await net.fetch(`${ep.url}/api/v1/auth/session`, { credentials: "include", cache: "no-store", signal: AbortSignal.timeout(4000) });
    return res.status !== 401;
  } catch {
    return false;
  }
}

let retryWaiters: ((r: RetryResult) => void)[] = [];

function settleRetry(r: RetryResult): void {
  const waiters = retryWaiters;
  retryWaiters = [];
  for (const w of waiters) w(r);
}

/** Resolves when the restart the offline page asked for is ready (or with why not). */
function waitForRestart(timeoutMs: number): Promise<RetryResult> {
  return new Promise((resolve) => {
    const waiter = (r: RetryResult) => {
      clearTimeout(timer);
      resolve(r);
    };
    const timer = setTimeout(() => {
      retryWaiters = retryWaiters.filter((w) => w !== waiter);
      resolve(failed("engine_failed", RESTARTING));
    }, timeoutMs);
    retryWaiters.push(waiter);
  });
}

/**
 * Postern's background process is back after a problem. Windows stay
 * exactly as they are when the address and the session are unchanged (the web
 * app reconnects by itself); otherwise each one is reloaded where it was.
 */
async function reattach(sup: EngineSupervisor, ep: EngineEndpoint): Promise<void> {
  if (state.mode !== "direct" || engine !== sup) return;
  const oldOrigin = state.appOrigin;
  const same = ep.url === oldOrigin;
  const stillSignedIn = same && (await sessionOk(ep.url));
  const signedIn = stillSignedIn || (await signInLocally(ep));
  if (engine !== sup) return;
  state.appOrigin = ep.url;
  state.entryUrl = `${ep.url}/`;
  setStoppedMessage(null);
  const windows = [...state.hubWindows].filter((w) => !w.isDestroyed());
  const reload: { wc: Electron.WebContents; url: string }[] = [];
  for (const win of windows) {
    const wc = win.webContents;
    const url = wc.getURL();
    const action = reattachAction({ sameOrigin: same, sessionOk: stillSignedIn, onAppPage: sameOrigin(url, oldOrigin) });
    if (action !== "leave") reload.push({ wc, url: retarget(url, oldOrigin, ep.url, LOCAL_ORIGIN) });
  }
  if (signedIn) {
    for (const r of reload) void r.wc.loadURL(r.url).catch(() => undefined);
  } else if (reload.length) {
    // Last resort: one window goes through the sign-in address (it ends at the Inbox), the others follow.
    const [first, ...rest] = reload;
    first!.wc.once("did-finish-load", () => {
      for (const r of rest) if (!r.wc.isDestroyed()) void r.wc.loadURL(r.url).catch(() => undefined);
    });
    void first!.wc.loadURL(localAuthUrl(ep.url, ep.token)).catch(() => undefined);
  }
  setAppStatus("ok");
  settleRetry({ ok: true });
  if (!same) onChanged();
}

/** The device token (and the gateway headers with it) for a Hub, if this computer has one. */
function savedCredentials(hubUrl: string): HubCredentials | null {
  const token = loadToken(hubUrl);
  return token ? { token, edgeHeaders: loadEdgeHeaders(hubUrl), accountKey: loadAccountKey(hubUrl) } : null;
}

/** This computer's session at the Hub ended: the user signed out, or the Hub ended it. */
function signedOut(hubUrl: string, name: string): void {
  clearToken(hubUrl);
  syncHubEdgeHeaders();
  const e = engine;
  if (e?.hubUrl === hubUrl) engine = null;
  void e?.stop();
  const byUser = Date.now() - state.userSignOutAt < 2 * 60_000;
  state.userSignOutAt = 0;
  const label = name || hostOf(hubUrl);
  const m = byUser ? signedOutByUser(label) : signedOutByHub(label);
  // The connect screen first, then the app windows: for a moment no app window is open, and that must not quit the app.
  transition(() => {
    const current = state.hubUrl === hubUrl && state.mode === "direct";
    if (current) {
      state.appOrigin = null;
      state.entryUrl = null;
      state.hubUrl = null;
      state.appStatus = "ok";
      setStartup(null);
    }
    openConnectWindow({ prefill: hubUrl, notice: { kind: byUser ? "info" : "warn", title: m.title, detail: m.detail } });
    if (current) closeHubWindows();
  });
  setBadge(0);
  settleRetry(failed("signed_out", m));
  onChanged();
}

type StartResult = { ok: true } | CheckError;

/** A start in progress: a second request for the same Hub joins it instead of starting another process on the same data. */
let starting: { hubUrl: string; sup: EngineSupervisor; promise: Promise<StartResult> } | null = null;

function startDirect(hubUrl: string, name: string, creds: HubCredentials, route: string | null = null): Promise<StartResult> {
  if (starting?.hubUrl === hubUrl) return starting.promise;
  if (!directModeAvailable()) return Promise.resolve(failed("engine_failed", explainStartFailure("unavailable", [])));
  const sup: EngineSupervisor = new EngineSupervisor(hubUrl, creds, {
    onRestarted: (ep) => void reattach(sup, ep),
    onSignedOut: () => {
      if (engine === sup) signedOut(hubUrl, name);
    },
    onCrashed: ({ code, signal, delayMs }) => {
      console.warn(`[app] background process exited (${code ?? signal}); restarting in ${delayMs} ms`);
      if (engine === sup && state.mode === "direct") setAppStatus("restarting");
    },
    onRestartFailed: (err) => {
      console.warn("[app] restart failed:", err.message);
      if (engine === sup) settleRetry(failed("engine_failed", explainStartFailure(err.kind, err.lines, name, engineReadySeconds())));
    },
    onGaveUp: (err) => {
      if (engine !== sup) return;
      console.error("[app] giving up:", err.message);
      const m = explainStartFailure("gave-up", err.lines, name);
      setStoppedMessage(m);
      setAppStatus("stopped");
      for (const w of state.hubWindows) {
        if (w.isDestroyed()) continue;
        const url = w.webContents.getURL();
        void w.webContents.loadURL(stoppedUrl(retarget(url, state.appOrigin, state.appOrigin ?? "", LOCAL_ORIGIN), m)).catch(() => undefined);
      }
      settleRetry(failed("engine_failed", m));
    },
  });
  const promise = (async (): Promise<StartResult> => {
    // Two processes must never share a data folder.
    if (engine?.hubUrl === hubUrl) await stopEngine();
    let ep: EngineEndpoint;
    try {
      ep = await sup.start();
    } catch (err) {
      if (err instanceof EngineSignedOutError) {
        clearToken(hubUrl);
        syncHubEdgeHeaders();
        return failed("signed_out", signedOutByHub(name || hostOf(hubUrl)));
      }
      if (cancelledStarts.has(sup)) return cancelledResult();
      const e = err instanceof EngineStartError ? err : new EngineStartError("exited", err instanceof Error ? err.message : String(err));
      console.error("[app] start failed:", e.message);
      return failed("engine_failed", explainStartFailure(e.kind, e.lines, name, engineReadySeconds()));
    }
    await leaveMode("direct", hubUrl);
    engine = sup;
    // Zero-access: the Hub learns this computer's device key (one made at sign-in, or now).
    void registerDeviceKey(sup).catch(() => undefined);
    const signedIn = await signInLocally(ep);
    if (engine !== sup) return failed("cancelled", { title: tr("Cancelled"), detail: "" });
    activate("direct", hubUrl, name, ep.url, route);
    // Couldn't sign the session in quietly: the main window goes through the sign-in address once.
    if (!signedIn && state.primary) {
      console.warn("[app] quiet sign-in didn't take; opening through the sign-in address");
      loadPrimary(localAuthUrl(ep.url, ep.token));
    }
    return { ok: true };
  })().finally(() => {
    if (starting?.sup === sup) starting = null;
  });
  starting = { hubUrl, sup, promise };
  return promise;
}

// ── connecting from the connect screen ──────────────────────────────────

/** Check results the connect screen got a moment ago (it checks, then connects: the Hub is asked once). */
const checked = new Map<string, { res: CheckOk; at: number }>();
const CHECK_REUSE_MS = 30_000;

/** The connect screen's check of an address. */
export async function checkForConnect(input: string): Promise<CheckResult> {
  const res = await checkHub(input);
  if (res.ok) checked.set(res.url, { res, at: Date.now() });
  return res;
}

function recentCheck(input: string): CheckOk | null {
  const norm = normalizeHubUrl(input);
  if (!norm.ok) return null;
  const hit = checked.get(norm.url);
  checked.delete(norm.url);
  return hit && Date.now() - hit.at <= CHECK_REUSE_MS ? hit.res : null;
}

/** Counts connect attempts: "Cancel" moves on, and whatever the old attempt still does is ignored. */
let attempt = 0;

const cancelledResult = (): CheckError => ({ ok: false, code: "cancelled", title: tr("Cancelled"), detail: "" });

/** Starts the user cancelled: their failure is "Cancelled", not "couldn't start". */
const cancelledStarts = new WeakSet<EngineSupervisor>();

/** "Cancel" on the connect screen while signing in or starting. */
export function cancelConnect(): void {
  attempt++;
  cancelPlusSignIn();
  const signIn = state.signInWindow;
  if (signIn && !signIn.isDestroyed()) signIn.close();
  // A start that belongs to the cancelled attempt (never the app the user is already in).
  if (starting && starting.sup !== engine) {
    cancelledStarts.add(starting.sup);
    void starting.sup.stop();
  }
}

/** Brings the sign-in window back in front ("Show sign-in window"). */
export function showSignInWindow(): void {
  const win = state.signInWindow;
  if (!win || win.isDestroyed() || state.smoke) return;
  if (win.isMinimized()) win.restore();
  win.show();
  win.focus();
}

/** Signs in through the Hub (if this computer has no token for it yet) and starts the engine. */
async function connectDirect(res: CheckOk): Promise<CheckResult> {
  const mine = ++attempt;
  const cancelled = () => mine !== attempt;
  const hubUrl = res.url;
  let name = res.info.name || hostOf(hubUrl);
  if (engine?.hubUrl === hubUrl && engine.running && state.mode === "direct" && state.appOrigin) {
    // Already connected to this Hub: just go back to it.
    const win = showPrimary();
    if (win) flushPendingMailto(win);
    state.connectWindow?.close();
    return res;
  }
  const saved = savedCredentials(hubUrl);
  if (saved) {
    progress({ phase: "starting", ...CONNECT_PROGRESS.opening(name) });
    const r = await startDirect(hubUrl, name, saved);
    if (cancelled()) return cancelledResult();
    if (r.ok) return res;
    if (r.code !== "signed_out") return r;
  }
  const gateway = res.gateway === "cloudflare-access";
  progress({ phase: "signing-in", ...CONNECT_PROGRESS.signInOpening(name) });
  const signIn = await signInThroughHub(hubUrl, name, state.connectWindow, {
    onShown: () => progress({ phase: "signing-in", ...CONNECT_PROGRESS.signIn(name, gateway, process.platform === "win32"), signInWindow: true }),
    onFinishing: () => progress({ phase: "starting", ...CONNECT_PROGRESS.finishing() }),
  });
  if (cancelled()) return cancelledResult();
  if (!signIn.ok) return fail(signIn.code, signIn.title, signIn.detail, signIn.raw);
  saveToken(hubUrl, signIn.token, signIn.edgeHeaders, { deviceKey: signIn.deviceKey, accountKey: signIn.accountKey });
  let result: CheckOk = res;
  if (res.gateway) {
    // Behind Access the Hub's information was out of reach until now: check it (name, API version) with the new headers.
    const real = await checkHub(hubUrl, { edgeHeaders: signIn.edgeHeaders });
    if (cancelled()) return cancelledResult();
    if (!real.ok && real.code === "incompatible") return real;
    if (real.ok && !real.gateway && real.url === hubUrl) {
      result = real;
      name = real.info.name || name;
    }
  }
  progress({ phase: "starting", ...CONNECT_PROGRESS.signedIn() });
  const r = await startDirect(hubUrl, name, { token: signIn.token, edgeHeaders: signIn.edgeHeaders, accountKey: signIn.accountKey });
  if (cancelled()) return cancelledResult();
  return r.ok ? result : r;
}

/**
 * "Continue with Postern+": signs in through the browser (the portal leads to the user's
 * Postern+ Hub), then opens that Hub like any other: mail kept on this computer (direct), or
 * the Hub's web app when the user chose not to keep mail here.
 */
export async function connectWithPlus(mode: ConnectMode = "direct"): Promise<CheckResult> {
  const mine = ++attempt;
  const cancelled = () => mine !== attempt;
  progress({ phase: "signing-in", title: plusWaiting(), detail: "" });
  const signIn = await signInWithPlus({ onFinishing: () => progress({ phase: "starting", title: plusSettingUp(), detail: "" }) });
  if (cancelled()) return cancelledResult();
  if (!signIn.ok) {
    if (signIn.cancelled) return cancelledResult();
    return fail(signIn.failure === "denied" ? "sign_in_cancelled" : signIn.failure === "offline" ? "offline" : "sign_in_failed", signIn.title, signIn.detail, signIn.raw);
  }
  const hubUrl = signIn.hubUrl;
  // The Hub's name and API version, with the headers the sign-in handed over.
  const res = await checkHub(hubUrl, { edgeHeaders: signIn.edgeHeaders });
  if (cancelled()) return cancelledResult();
  if (!res.ok) return res;
  const name = res.info.name || hostOf(hubUrl);
  if (mode === "direct" && directModeAvailable()) {
    saveToken(hubUrl, signIn.token, signIn.edgeHeaders, { deviceKey: signIn.deviceKey, accountKey: signIn.accountKey });
    progress({ phase: "starting", title: plusSettingUp(), detail: "" });
    const r = await startDirect(hubUrl, name, { token: signIn.token, edgeHeaders: signIn.edgeHeaders, accountKey: signIn.accountKey });
    if (cancelled()) return cancelledResult();
    return r.ok ? res : r;
  }
  // The Hub's web app signs this window in itself (Postern+ again, one click): the device
  // sign-in made for keeping mail here isn't needed, so the Hub doesn't list it.
  try {
    await hubRequest(`${hubUrl}/api/v1/auth/logout`, {
      method: "POST",
      headers: { Authorization: `Bearer ${signIn.token}`, "X-MC-Client": "desktop", Accept: "application/json" },
      edgeHeaders: signIn.edgeHeaders,
      hubUrl,
      timeoutMs: 5000,
    });
  } catch {
    // best effort: the Hub's device list keeps the entry until it is removed there
  }
  if (cancelled()) return cancelledResult();
  await useHub(hubUrl, name, "remote");
  return res;
}

/** Validates and connects (from the connect screen). */
export async function connectToHub(input: string, allowInsecure: boolean, mode: ConnectMode = "direct"): Promise<CheckResult> {
  const res = recentCheck(input) ?? (await checkHub(input));
  if (!res.ok) return res;
  if (res.insecure && !allowInsecure) return res; // the page asks the user first
  if (mode === "direct" && directModeAvailable()) return connectDirect(res);
  attempt++;
  await useHub(res.url, res.info.name, "remote");
  void offerRemoveLocalMail(res.url, res.info.name || hostOf(res.url));
  return res;
}

/** "No server? Run a Hub on this computer." */
export async function connectToEmbeddedHub(): Promise<CheckResult> {
  if (!embeddedHubAvailable()) {
    return fail("embedded_failed", tr("This copy of Postern can't run a Hub"), tr("It doesn't include one. Set a Hub up on a server instead, then enter its address here."));
  }
  attempt++;
  try {
    const url = await startEmbeddedHub();
    const res = await checkHub(url, 5000);
    if (!res.ok) return res;
    await useHub(res.url, res.info.name || tr("This computer"), "embedded");
    return res;
  } catch (err) {
    console.error("[hub] the Hub on this computer didn't start:", err);
    return failed("embedded_failed", embeddedHubFailure(embeddedHubLastLines()));
  }
}

/**
 * "Try again" on the offline page. Answers ok only once the app really is
 * reachable again (the page keeps saying "Trying…" until then).
 */
export async function retryApp(sender: Electron.WebContents, target: unknown, passive = false): Promise<RetryResult> {
  const back = typeof target === "string" && state.appOrigin && target.startsWith(state.appOrigin + "/") && !target.startsWith(`${state.appOrigin}/api/`) ? target : undefined;
  if (state.mode === "direct") {
    if (engine?.running && engine.current) {
      if (!(await sessionOk(engine.current.url))) await signInLocally(engine.current);
      setAppStatus("ok");
      await sender.loadURL(back ?? `${state.appOrigin}/`).catch(() => undefined);
      return { ok: true };
    }
    // `passive`: the page only asks whether the app is back; it restarts by itself, at its own pace.
    if (engine && passive) return failed("engine_failed", RESTARTING);
    if (engine) {
      engine.restartNow(); // windows reload themselves once it is back (reattach)
      setAppStatus("restarting");
      return waitForRestart((engineReadySeconds() + 5) * 1000);
    }
    if (state.hubUrl) {
      const creds = savedCredentials(state.hubUrl);
      if (creds) return startDirect(state.hubUrl, state.hubName, creds);
    }
    return failed("signed_out", signInAgain(state.hubName));
  }
  if (state.mode === "embedded" && !embeddedHubRunning()) {
    if (passive) return failed("embedded_failed", { title: tr("Your Hub on this computer isn't answering"), detail: tr("It usually comes back on its own within a few seconds.") });
    try {
      await restartEmbeddedHub();
    } catch (err) {
      console.error("[hub] the Hub on this computer didn't start:", err);
      return failed("embedded_failed", embeddedHubFailure(embeddedHubLastLines()));
    }
    setAppStatus("ok");
  }
  const url = back ?? state.hubUrl;
  if (!url) return fail("unknown", tr("No Hub chosen yet"), tr("Choose “Use a different Hub” to connect to one."));
  const res = await checkHub(url);
  if (!res.ok) return res;
  if (res.url !== state.hubUrl) await useHub(res.url, res.info.name, loadConfig().mode === "embedded" ? "embedded" : "remote");
  else await sender.loadURL(url).catch(() => undefined);
  return { ok: true };
}

// ── launch ──────────────────────────────────────────────────────────────

/** Opens the Hub remembered from the last session (or the connect screen). Also "Try again" on the starting page. */
export async function openLastHub(): Promise<void> {
  const cfg = loadConfig();
  launching = true;
  if (cfg.mode === "embedded" && embeddedHubAvailable()) {
    const name = cfg.hubName || tr("This computer");
    beginStartup("embedded", name);
    try {
      const url = await startEmbeddedHub();
      activate("embedded", url, name, url, launchRoute(cfg, url));
    } catch (err) {
      console.error("[hub] the Hub on this computer didn't start:", err);
      failStartup("embedded", name, embeddedHubFailure(embeddedHubLastLines()));
    }
    launching = false;
    return;
  }
  if (cfg.mode === "direct" && cfg.hubUrl) {
    const hubUrl = cfg.hubUrl;
    const name = cfg.hubName || hostOf(hubUrl);
    const creds = savedCredentials(hubUrl);
    if (!creds) {
      launching = false;
      // Known Hub, no sign-in on this computer: straight to its sign-in page.
      const unreadable = hasToken(hubUrl) && tokensPersist();
      const m = unreadable ? savedSignInUnreadable(name) : signInAgain(name);
      transition(() => {
        setStartup(null);
        openConnectWindow({ prefill: hubUrl, auto: directModeAvailable(), notice: { kind: unreadable ? "warn" : "info", title: m.title, detail: m.detail } });
        closeHubWindows();
      });
      return;
    }
    state.hubUrl = hubUrl;
    state.hubName = name;
    beginStartup("direct", name);
    const r = await startDirect(hubUrl, name, creds, launchRoute(cfg, hubUrl));
    launching = false;
    if (r.ok) return;
    if (r.code === "signed_out") {
      transition(() => {
        setStartup(null);
        openConnectWindow({ prefill: hubUrl, auto: true, notice: { kind: "warn", title: r.title, detail: r.detail } });
        closeHubWindows();
      });
      return;
    }
    if (r.code === "cancelled") {
      transition(() => {
        setStartup(null);
        openConnectWindow();
        closeHubWindows();
      });
      return;
    }
    failStartup("direct", name, { title: r.title, detail: r.detail, ...(r.raw ? { raw: r.raw } : {}) });
    return;
  }
  if (cfg.mode === "remote" && cfg.hubUrl) {
    const name = cfg.hubName || hostOf(cfg.hubUrl);
    // The window shows "Connecting to …" at once; the Hub's page replaces it when it answers.
    beginStartup("remote", name);
    activate("remote", cfg.hubUrl, name, cfg.hubUrl, launchRoute(cfg, cfg.hubUrl));
    launching = false;
    return;
  }
  launching = false;
  transition(() => {
    setStartup(null);
    openConnectWindow();
    closeHubWindows();
  });
}

/** Stops the engine (app quit). */
export function stopDirectEngine(): Promise<void> {
  const s = starting;
  if (s && s.sup !== engine) void s.sup.stop();
  return stopEngine();
}
