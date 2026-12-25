/**
 * IPC handlers. Every handler checks who is calling:
 * - bridge:* only from the top frame of a page on the current app origin
 *   (the Hub, or Postern's own address on this computer in direct mode),
 * - local:* only from the app's own app://desktop pages.
 */
import { app, BrowserWindow, ipcMain, nativeTheme, type IpcMainEvent, type IpcMainInvokeEvent } from "electron";
import { Channels, LOCAL_ORIGIN, type LocalState, type PageContext, type StartupState } from "../shared/ipc";
import { loadConfig, saveConfig } from "./config";
import { startingNote, slowStartNote } from "./copy";
import { openAttachment } from "./downloads";
import { embeddedHubAvailable, embeddedHubUrl } from "./embedded-hub";
import { directModeAvailable } from "./engine";
import { handleFind } from "./find";
import { frameForSender } from "./frame";
import { cancelConnect, checkForConnect, connectToEmbeddedHub, connectToHub, connectWithPlus, currentEngine, openLastHub, removeHub, retryApp, showSignInWindow } from "./hub-session";
import { sealAccountKeyFor, unlockAccount } from "./account-key";
import { openLogsFolder } from "./log";
import { isDefaultMailApp, makeDefaultMailApp } from "./mail-handler";
import { fixedAccelerators } from "./menu";
import { openExternal } from "./navigation";
import { showNotification } from "./notifications";
import { applyOptions, desktopOptions, optionsAction } from "./options";
import { clampBadge, sameOrigin, sanitizeNotification } from "./policy";
import { sanitizeMenuCommands, themeChoice, type MenuCommandInput } from "./shell-policy";
import { appOpen, DOCS_URL, state } from "./state";
import { tokensPersist } from "./token-store";
import { setBadge } from "./tray";
import { applyTheme, markStatusHandled, openConnectWindow, openOptionsWindow, showPrimary } from "./windows";
import { shellLanguage, tr } from "./i18n";

type AnyEvent = IpcMainEvent | IpcMainInvokeEvent;

function topFrameUrl(e: AnyEvent): string | null {
  const f = e.senderFrame;
  if (!f || f.parent !== null) return null;
  return f.url;
}

export function fromHub(e: AnyEvent): boolean {
  const url = topFrameUrl(e);
  return !!url && sameOrigin(url, state.appOrigin);
}

export function fromLocal(e: AnyEvent): boolean {
  const url = topFrameUrl(e);
  return !!url && url.startsWith(LOCAL_ORIGIN + "/");
}

function onHub(channel: string, fn: (e: IpcMainEvent, ...args: unknown[]) => void): void {
  ipcMain.on(channel, (e, ...args) => {
    if (fromHub(e)) fn(e, ...args);
  });
}

function handleHub(channel: string, fn: (e: IpcMainInvokeEvent, ...args: unknown[]) => unknown): void {
  ipcMain.handle(channel, (e, ...args) => {
    if (!fromHub(e)) throw new Error("not allowed");
    return fn(e, ...args);
  });
}

function onLocal(channel: string, fn: (e: IpcMainEvent, ...args: unknown[]) => void): void {
  ipcMain.on(channel, (e, ...args) => {
    if (fromLocal(e)) fn(e, ...args);
  });
}

function handleLocal(channel: string, fn: (e: IpcMainInvokeEvent, ...args: unknown[]) => unknown): void {
  ipcMain.handle(channel, (e, ...args) => {
    if (!fromLocal(e)) throw new Error("not allowed");
    return fn(e, ...args);
  });
}

export function localState(): LocalState {
  const cfg = loadConfig();
  const notice = state.connectNotice;
  const prefill = state.connectPrefill;
  const autoConnect = state.connectAuto;
  state.connectNotice = null;
  state.connectPrefill = null;
  state.connectAuto = false;
  return {
    version: app.getVersion(),
    platform: process.platform,
    recent: cfg.recentHubs,
    currentHub:
      state.hubUrl && state.appOrigin && state.mode
        ? { url: state.hubUrl, name: state.hubName || new URL(state.hubUrl).host, mode: state.mode }
        : null,
    embedded: { available: embeddedHubAvailable(), running: !!embeddedHubUrl(), url: embeddedHubUrl() },
    direct: { available: directModeAvailable(), persistentSignIn: tokensPersist() },
    notice,
    prefill,
    autoConnect: autoConnect && !!prefill,
    dev: state.dev,
    docsUrl: DOCS_URL,
  };
}

/** What a starting page shows when it asks and nothing is starting (it was reloaded, or opened late). */
function startupState(): StartupState {
  if (state.startup) return state.startup;
  const mode = state.mode ?? "direct";
  return { phase: "starting", mode, hubName: state.hubName, note: startingNote(mode, state.hubName), slowNote: slowStartNote(mode), title: "", detail: "" };
}

/** Menu items each app window's page contributed (bridge setMenuCommands), by web contents id. */
const webCommands = new Map<number, MenuCommandInput[]>();

export function menuCommandsFor(win: BrowserWindow | null): readonly MenuCommandInput[] {
  if (!win || win.isDestroyed()) return [];
  return webCommands.get(win.webContents.id) ?? [];
}

export interface BridgeActions {
  changeHub: () => void;
  /** Something the menus show changed (default mail app, the web app's own menu items). */
  onMenuChanged: () => void;
}

export function registerIpc(actions: BridgeActions): void {
  // ── every web page in an app window asks once, synchronously, whether it is the app ──
  ipcMain.on(Channels.context, (e) => {
    const win = BrowserWindow.fromWebContents(e.sender);
    const ok = !!win && state.hubWindows.has(win) && !!e.senderFrame && e.senderFrame.parent === null && !!state.appOrigin;
    const ctx: PageContext | null = ok ? { hubOrigin: state.appOrigin!, focused: win.isFocused(), appStatus: state.appStatus } : null;
    e.returnValue = ctx;
  });

  // ── the app's own pages: which language to draw in ──
  ipcMain.on(Channels.language, (e) => {
    e.returnValue = shellLanguage();
  });

  // ── app pages and the app's own pages: is the title bar inset, is the window in full screen (K-017) ──
  ipcMain.on(Channels.frame, (e) => {
    e.returnValue = frameForSender(e.sender, !!e.senderFrame && e.senderFrame.parent === null);
  });

  // ── Hub pages (window.mailclientDesktop) ──
  onHub(Channels.notify, (e, n) => {
    const clean = sanitizeNotification(n);
    if (clean) showNotification(BrowserWindow.fromWebContents(e.sender), clean);
  });
  onHub(Channels.setBadge, (_e, count) => setBadge(clampBadge(count)));
  onHub(Channels.openExternal, (_e, url) => {
    if (typeof url === "string") openExternal(url);
  });
  onHub(Channels.changeHub, () => actions.changeHub());
  handleHub(Channels.isDefaultMailApp, () => isDefaultMailApp());
  handleHub(Channels.setDefaultMailApp, () => {
    // The web app's settings row says what happened; on Windows the system's settings page opens too.
    const ok = state.smoke ? isDefaultMailApp() : makeDefaultMailApp();
    actions.onMenuChanged();
    return ok;
  });
  // The account's language setting, as the web app shows it: menus, dialogs and the app's own pages follow.
  onHub(Channels.setLanguage, (_e, lang) => {
    if (lang !== "de" && lang !== "en") return;
    const cfg = loadConfig();
    if (cfg.prefs.language === lang) return;
    cfg.prefs.language = lang;
    saveConfig();
    state.optionsWindow?.webContents.reload();
    actions.onMenuChanged();
  });
  handleHub(Channels.getHubUrl, () => state.hubUrl ?? "");
  onHub(Channels.setTheme, (_e, theme) => {
    const choice = themeChoice(theme);
    const cfg = loadConfig();
    if (cfg.prefs.theme !== choice) {
      cfg.prefs.theme = choice;
      saveConfig();
    }
    // POSTERN_THEME (development, screenshots) wins over the app's choice.
    if (process.env.POSTERN_THEME !== "light" && process.env.POSTERN_THEME !== "dark") nativeTheme.themeSource = choice;
    applyTheme();
  });
  handleHub(Channels.openAttachment, (e, url, filename) =>
    typeof url === "string" ? openAttachment(e.sender, url, typeof filename === "string" ? filename : undefined) : { ok: false, error: tr("This file can't be opened from here.") },
  );
  onHub(Channels.openDesktopOptions, () => openOptionsWindow());
  onHub(Channels.setMenuCommands, (e, list) => {
    const id = e.sender.id;
    if (!webCommands.has(id)) e.sender.once("destroyed", () => webCommands.delete(id));
    webCommands.set(id, sanitizeMenuCommands(list, fixedAccelerators()));
    actions.onMenuChanged();
  });
  // The page shows "restarting…" itself: the shell's own strip stays away.
  onHub(Channels.appStatusHandled, (e) => markStatusHandled(e.sender));
  // Zero-access (direct mode only: in remote mode the Hub's page holds the account key itself).
  const directEngine = () => (state.mode === "direct" ? currentEngine() : null);
  handleHub(Channels.unlockAccount, (_e, password) => unlockAccount(directEngine(), password));
  handleHub(Channels.sealAccountKey, (_e, publicKey) => sealAccountKeyFor(directEngine(), publicKey));

  // ── local pages (connect / starting / offline / options / find) ──
  handleLocal(Channels.state, () => localState());
  handleLocal(Channels.check, (_e, url) => checkForConnect(String(url ?? "")));
  handleLocal(Channels.use, (_e, url, allowInsecure, mode) =>
    connectToHub(String(url ?? ""), allowInsecure === true, mode === "remote" ? "remote" : "direct"),
  );
  handleLocal(Channels.plusSignIn, (_e, mode) => connectWithPlus(mode === "remote" ? "remote" : "direct"));
  // Removing a Hub from the list also signs this computer out of it and deletes the mail kept here (asked first).
  handleLocal(Channels.removeRecent, async (_e, url) => {
    await removeHub(String(url ?? ""));
    return loadConfig().recentHubs;
  });
  handleLocal(Channels.startEmbedded, () => connectToEmbeddedHub());
  onLocal(Channels.cancel, (e) => {
    cancelConnect(); // a sign-in window left open would switch Hubs later, out of nowhere
    BrowserWindow.fromWebContents(e.sender)?.close();
    if (appOpen()) showPrimary();
  });
  onLocal(Channels.cancelConnect, () => cancelConnect());
  onLocal(Channels.showSignIn, () => showSignInWindow());
  onLocal(Channels.change, () => openConnectWindow());
  onLocal(Channels.openLink, (_e, url) => {
    if (typeof url === "string") openExternal(url);
  });
  // Offline page: get the app back, then load the page the user was on. Answers ok only when it really is back.
  handleLocal(Channels.retry, (e, target, passive) => retryApp(e.sender, target, passive === true));
  // Starting page.
  handleLocal(Channels.startup, () => startupState());
  handleLocal(Channels.retryStart, async () => {
    await openLastHub();
    return startupState();
  });
  onLocal(Channels.openLogs, () => openLogsFolder());
  // Options window.
  handleLocal(Channels.options, () => desktopOptions());
  handleLocal(Channels.setOptions, (_e, patch) => applyOptions(patch));
  handleLocal(Channels.optionsAction, (_e, action) => optionsAction(action));
  // Find bar.
  onLocal(Channels.find, (e, req) => handleFind(e.sender, req));
}
