import { app, BrowserWindow, dialog, nativeTheme, screen, type WebContents, type WebPreferences } from "electron";
import path from "node:path";
import { ARG_VERSION, Channels, LOCAL_ORIGIN, type AppStatus, type ConnectNotice, type StartupState } from "../shared/ipc";
import { appIcon } from "./assets";
import { loadConfig, saveConfig, type ExtraWindowState, type WindowState } from "./config";
import { hubRestartingBanner, RESTARTING, restartingBanner, type Message } from "./copy";
import { explainNetError } from "./hub-check";
import { classifyNetError, sameOrigin } from "./policy";
import { adoptFrame } from "./frame";
import { backingColor, cascadeBounds, clampZoom, isDarkColor, isHexColor, overlapsDisplay, restorableRoute, stepZoom, titleBarOptions, type Rect } from "./shell-policy";
import { appOpen, state, transition } from "./state";
import { tr } from "./i18n";

const isMac = process.platform === "darwin";

/** The colour windows are created with: the web app's own canvas, for the appearance in use. */
export function background(): string {
  return backingColor(nativeTheme.shouldUseDarkColors, loadConfig().prefs.canvas);
}

/** Locked-down renderer settings shared by every window. `app`: a window that shows the web app. */
export function webPreferences(opts: { app?: boolean; primary?: boolean } = {}): WebPreferences {
  return {
    preload: path.join(__dirname, "..", "preload", "index.js"),
    contextIsolation: true,
    sandbox: true,
    nodeIntegration: false,
    nodeIntegrationInWorker: false,
    nodeIntegrationInSubFrames: false,
    webSecurity: true,
    allowRunningInsecureContent: false,
    experimentalFeatures: false,
    webviewTag: false,
    navigateOnDragDrop: false,
    safeDialogs: true,
    spellcheck: true,
    // The built-in PDF viewer (attachment preview) is a plugin; nothing else is one.
    plugins: opts.app === true,
    // The main window keeps working while hidden: that is where new-mail notifications come from.
    backgroundThrottling: opts.primary !== true,
    autoplayPolicy: "document-user-activation-required",
    additionalArguments: [ARG_VERSION + app.getVersion()],
  };
}

// ── window state ────────────────────────────────────────────────────────

const MIN_WIDTH = 760;
const MIN_HEIGHT = 520;
const EXTRA_SIZE = { width: 1100, height: 780 };

function workAreas(): Rect[] {
  return screen.getAllDisplays().map((d) => d.workArea);
}

function restoredBounds(): Electron.Rectangle | { width: number; height: number } {
  const s = loadConfig().window;
  const width = Math.max(MIN_WIDTH, s.width);
  const height = Math.max(MIN_HEIGHT, s.height);
  if (s.x !== undefined && s.y !== undefined && overlapsDisplay({ x: s.x, y: s.y, width, height }, workAreas())) return { x: s.x, y: s.y, width, height };
  return { width, height };
}

function trackState(win: BrowserWindow): void {
  let timer: NodeJS.Timeout | null = null;
  const save = () => {
    if (win.isDestroyed()) return;
    const cfg = loadConfig();
    const b = win.getNormalBounds();
    const next: WindowState = { x: b.x, y: b.y, width: b.width, height: b.height, maximized: win.isMaximized(), fullscreen: win.isFullScreen() };
    cfg.window = next;
    saveConfig();
  };
  const debounced = () => {
    if (timer) clearTimeout(timer);
    timer = setTimeout(save, 500);
  };
  for (const ev of ["resize", "move", "maximize", "unmaximize", "enter-full-screen", "leave-full-screen"] as const) {
    win.on(ev as "resize", debounced);
  }
  win.on("close", save);
}

/** Where an app window is ("/mail/…", "/settings/…"), also when it currently shows one of the shell's own pages over it. */
export function routeOf(win: BrowserWindow): string | null {
  if (win.isDestroyed()) return null;
  let url = win.webContents.getURL();
  if (url.startsWith(LOCAL_ORIGIN + "/")) {
    try {
      url = new URL(url).searchParams.get("url") ?? "";
    } catch {
      url = "";
    }
  }
  return restorableRoute(url, state.appOrigin);
}

/** Remembers which windows are open and where, for the next launch (called when the app quits). */
export function rememberWindows(): void {
  if (!state.appOrigin || !state.hubUrl) return;
  const cfg = loadConfig();
  const primary = state.primary && !state.primary.isDestroyed() ? state.primary : null;
  const route = primary ? routeOf(primary) : null;
  cfg.lastRoute = route ? { hubUrl: state.hubUrl, route } : null;
  const extras: ExtraWindowState[] = [];
  for (const win of state.hubWindows) {
    if (win === primary || win.isDestroyed()) continue;
    const b = win.getNormalBounds();
    extras.push({ x: b.x, y: b.y, width: b.width, height: b.height, route: routeOf(win) });
  }
  cfg.extraWindows = extras.slice(0, 8);
  saveConfig();
}

// ── Hub windows ─────────────────────────────────────────────────────────

export interface HubWindowHooks {
  /** Closing the main window hides it (the app keeps running) instead of closing it. */
  hideOnClose: () => boolean;
  /** The main window was hidden by its close button. */
  onHiddenByClose?: () => void;
  onHubWindowCreated?: (win: BrowserWindow) => void;
  /** Something the menu depends on changed (a window loads, shows another page, got focus, closed). */
  onWindowsChanged?: () => void;
}

let hooks: HubWindowHooks = { hideOnClose: () => isMac && !state.quitting };

export function setHubWindowHooks(h: HubWindowHooks): void {
  hooks = h;
}

/** Windows being closed by the app itself (switching Hubs, signing out): nothing may keep them open. */
const closing = new WeakSet<BrowserWindow>();
/** Pages that show "restarting" themselves (they subscribed to onAppStatus). */
const statusHandled = new WeakSet<WebContents>();

export function markStatusHandled(wc: WebContents): void {
  statusHandled.add(wc);
  showStrip(wc, null);
}

/** Options for any window that shows the web app (also used for window.open children). */
export function hubWindowOptions(primary = false): Electron.BrowserWindowConstructorOptions {
  return {
    minWidth: MIN_WIDTH,
    minHeight: MIN_HEIGHT,
    show: false,
    title: state.hubName || "Postern",
    backgroundColor: background(),
    icon: isMac ? undefined : appIcon(),
    // macOS: the window buttons sit over the page, which leaves them room (K-017, frame.ts).
    ...titleBarOptions(process.platform),
    // Windows/Linux: the menu bar appears with Alt instead of taking a row of every window.
    autoHideMenuBar: true,
    webPreferences: webPreferences({ app: true, primary }),
  };
}

/** A short, non-interactive notice at the top of an app page (drawn by the shell, outside the page's own code). */
export function showStrip(wc: WebContents, text: string | null, forMs = 0): void {
  if (wc.isDestroyed() || !sameOrigin(wc.getURL(), state.appOrigin)) return;
  const code = `(() => {
    const id = "postern-shell-status";
    let el = document.getElementById(id);
    const text = ${JSON.stringify(text)};
    if (!text) { if (el) el.remove(); return; }
    if (!el) {
      el = document.createElement("div");
      el.id = id;
      el.setAttribute("role", "status");
      const s = el.style;
      s.position = "fixed"; s.top = "10px"; s.left = "50%"; s.transform = "translateX(-50%)"; s.zIndex = "2147483647";
      s.padding = "7px 14px"; s.borderRadius = "999px"; s.font = "500 13px/1.3 system-ui, sans-serif";
      s.background = "rgba(23, 24, 28, 0.92)"; s.color = "#fff"; s.boxShadow = "0 6px 24px rgba(0, 0, 0, 0.25)";
      s.pointerEvents = "none"; s.whiteSpace = "nowrap";
      (document.body || document.documentElement).appendChild(el);
    }
    el.textContent = text;
  })()`;
  void wc.executeJavaScriptInIsolatedWorld(4207, [{ code }]).catch(() => undefined);
  if (text && forMs > 0) setTimeout(() => showStrip(wc, null), forMs);
}

/** Tells every app window (and its page) whether Postern is working, restarting or stopped. */
export function setAppStatus(status: AppStatus): void {
  state.appStatus = status;
  const banner = state.mode === "embedded" ? hubRestartingBanner() : restartingBanner();
  for (const win of state.hubWindows) {
    if (win.isDestroyed()) continue;
    const wc = win.webContents;
    if (sameOrigin(wc.getURL(), state.appOrigin)) wc.send(Channels.appStatus, status);
    if (!statusHandled.has(wc)) showStrip(wc, status === "restarting" ? banner : null);
  }
}

/** Applies the remembered zoom to every app window (and remembers a new one). */
export function setZoom(change: "in" | "out" | "reset"): void {
  const cfg = loadConfig();
  const current = clampZoom(cfg.prefs.zoomLevel);
  const next = change === "reset" ? 0 : stepZoom(current, change === "in" ? 1 : -1);
  cfg.prefs.zoomLevel = next;
  saveConfig();
  for (const win of state.hubWindows) if (!win.isDestroyed()) win.webContents.setZoomLevel(next);
}

/** Windows follow the appearance in use (system, or what the web app chose). */
export function applyTheme(): void {
  const color = background();
  for (const win of BrowserWindow.getAllWindows()) if (!win.isDestroyed()) win.setBackgroundColor(color);
}

function pushStartup(win: BrowserWindow): void {
  if (!state.startup || win.isDestroyed()) return;
  const wc = win.webContents;
  if (wc.getURL().startsWith(`${LOCAL_ORIGIN}/starting.html`)) wc.send(Channels.startupChanged, state.startup);
}

/** Changes what the starting page shows (and tells the page if it is on screen). */
export function setStartup(s: StartupState | null): void {
  state.startup = s;
  if (state.primary) pushStartup(state.primary);
  hooks.onWindowsChanged?.();
}

/** Registers a window that shows the web app (main or another one). */
export function adoptHubWindow(win: BrowserWindow, primary: boolean): void {
  state.hubWindows.add(win);
  adoptFrame(win);
  const wc = win.webContents;
  win.on("focus", () => {
    state.lastFocusedHub = win;
    if (!wc.isDestroyed()) wc.send(Channels.focus, true);
    hooks.onWindowsChanged?.();
  });
  win.on("blur", () => {
    if (!wc.isDestroyed()) wc.send(Channels.focus, false);
  });
  win.on("close", (e) => {
    if (closing.has(win) || !primary || !hooks.hideOnClose()) return;
    e.preventDefault();
    if (win.isFullScreen()) {
      win.once("leave-full-screen", () => win.hide());
      win.setFullScreen(false);
    } else {
      win.hide();
    }
    hooks.onHiddenByClose?.();
  });
  win.on("closed", () => {
    state.hubWindows.delete(win);
    if (state.lastFocusedHub === win) state.lastFocusedHub = null;
    if (state.primary === win) state.primary = null;
    hooks.onWindowsChanged?.();
  });
  // A page that asks "leave without saving?": the shell has to show that question itself.
  wc.on("will-prevent-unload", (e) => {
    if (closing.has(win) || state.smoke) {
      e.preventDefault();
      return;
    }
    const leave =
      dialog.showMessageBoxSync(win, {
        type: "question",
        buttons: [tr("Leave"), tr("Stay")],
        defaultId: 1,
        cancelId: 1,
        message: tr("Leave without saving?"),
        detail: tr("Something on this page isn't saved yet."),
      }) === 0;
    if (leave) e.preventDefault();
    else state.quitting = false; // "Stay" also calls off a quit that was under way
  });
  wc.on("did-navigate", (_e, url) => {
    statusHandled.delete(wc);
    if (!sameOrigin(url, state.appOrigin)) return;
    wc.setZoomLevel(clampZoom(loadConfig().prefs.zoomLevel));
    if (primary && state.startup) setStartup(null);
  });
  wc.on("did-stop-loading", () => {
    hooks.onWindowsChanged?.();
    if (state.appStatus === "restarting" && !statusHandled.has(wc)) showStrip(wc, state.mode === "embedded" ? hubRestartingBanner() : restartingBanner());
  });
  wc.on("zoom-changed", (_e, direction) => setZoom(direction));
  // The colour the web app paints behind everything: new windows open in it, so nothing flashes.
  wc.on("did-change-theme-color", (_e, color) => {
    if (!isHexColor(color) || !sameOrigin(wc.getURL(), state.appOrigin)) return;
    const cfg = loadConfig();
    const key = isDarkColor(color) ? "dark" : "light";
    if (cfg.prefs.canvas[key] === color) return;
    cfg.prefs.canvas = { ...cfg.prefs.canvas, [key]: color };
    saveConfig();
    if (isDarkColor(color) === nativeTheme.shouldUseDarkColors) win.setBackgroundColor(color);
  });
  watchLoadFailures(win);
  hooks.onHubWindowCreated?.(win);
}

/** Windows that have painted once (before that, showing one would show an empty frame). */
const painted = new WeakSet<BrowserWindow>();

function showWhenReady(win: BrowserWindow, saved: WindowState | null): void {
  win.once("ready-to-show", () => {
    if (win.isDestroyed()) return;
    painted.add(win);
    if (state.smoke || state.startHidden) return;
    // Only now: maximize() and setFullScreen() show the window, and it has something to show.
    if (saved?.maximized) win.maximize();
    win.show();
    if (saved?.fullscreen) win.setFullScreen(true);
  });
}

function load(wc: WebContents, url: string): void {
  // Failures are handled by did-fail-load (offline page); a replaced navigation is not an error.
  void wc.loadURL(url).catch(() => undefined);
}

/**
 * A main window whose starting page isn't painted yet, and the app URL waiting
 * for that. Loading the app straight away would replace the starting page
 * before it ever showed, and the window would stay invisible until the app
 * answers (which is the wait the starting page is there for).
 */
const shellPending = new WeakMap<BrowserWindow, string | null>();

function createPrimary(url: string): BrowserWindow {
  const win = new BrowserWindow({ ...hubWindowOptions(true), ...restoredBounds() });
  state.primary = win;
  trackState(win);
  adoptHubWindow(win, true);
  showWhenReady(win, loadConfig().window);
  if (url.startsWith(startingUrl())) {
    shellPending.set(win, null);
    const settled = () => {
      if (!shellPending.has(win)) return;
      const next = shellPending.get(win);
      shellPending.delete(win);
      if (next && !win.isDestroyed()) load(win.webContents, next);
    };
    win.webContents.once("did-finish-load", settled);
    setTimeout(settled, 1500);
  }
  load(win.webContents, url);
  return win;
}

/** The starting page: shown in the main window from launch until the app is loaded (or couldn't be). */
export function startingUrl(): string {
  return `${LOCAL_ORIGIN}/starting.html`;
}

/**
 * Opens the main window on the starting page (launch, "Try again"). The app
 * is loaded into this same window once it is ready.
 */
export function openPrimaryShell(): BrowserWindow {
  const existing = state.primary && !state.primary.isDestroyed() ? state.primary : null;
  if (existing) {
    if (!existing.webContents.getURL().startsWith(startingUrl())) load(existing.webContents, startingUrl());
    else pushStartup(existing);
    return existing;
  }
  return createPrimary(startingUrl());
}

/** The URL a new app window loads. */
export function takeEntryUrl(): string | undefined {
  return state.entryUrl ?? (state.appOrigin ? `${state.appOrigin}/` : undefined);
}

function nextWindowBounds(): Rect {
  const from = BrowserWindow.getFocusedWindow() ?? state.lastFocusedHub ?? state.primary;
  const fromBounds = from && !from.isDestroyed() ? from.getBounds() : null;
  const display = fromBounds ? screen.getDisplayMatching(fromBounds) : screen.getPrimaryDisplay();
  return cascadeBounds(fromBounds, EXTRA_SIZE, display.workArea);
}

/** Opens an app window; the first one becomes the main window. */
export function openHubWindow(url: string | undefined = takeEntryUrl(), opts: { primary?: boolean; bounds?: Rect } = {}): BrowserWindow | null {
  if (!url) return null;
  const primary = opts.primary ?? !state.primary;
  if (primary) return createPrimary(url);
  const bounds = opts.bounds && overlapsDisplay(opts.bounds, workAreas()) ? opts.bounds : nextWindowBounds();
  const win = new BrowserWindow({ ...hubWindowOptions(false), ...bounds });
  adoptHubWindow(win, false);
  showWhenReady(win, null);
  load(win.webContents, url);
  return win;
}

/** Loads a URL of the app into the main window, creating the window if there is none. */
export function loadPrimary(url: string): BrowserWindow {
  const existing = state.primary && !state.primary.isDestroyed() ? state.primary : null;
  if (!existing) return createPrimary(url);
  if (shellPending.has(existing)) shellPending.set(existing, url);
  else load(existing.webContents, url);
  return existing;
}

/** Reopens the other windows of the last session (once, right after the app is loaded at launch). */
export function restoreExtraWindows(): void {
  const cfg = loadConfig();
  const saved = cfg.extraWindows;
  if (!saved.length || !state.appOrigin || state.smoke) return;
  cfg.extraWindows = [];
  saveConfig();
  for (const w of saved) {
    const route = w.route && restorableRoute(state.appOrigin + w.route, state.appOrigin) ? w.route : "/";
    openHubWindow(`${state.appOrigin}${route}`, { primary: false, bounds: { x: w.x, y: w.y, width: Math.max(MIN_WIDTH, w.width), height: Math.max(MIN_HEIGHT, w.height) } });
  }
}

/** Shows (and if needed creates) the main window: the app, or the starting page while it is getting ready. */
export function showPrimary(): BrowserWindow | null {
  let win = state.primary && !state.primary.isDestroyed() ? state.primary : null;
  if (!win) {
    if (state.appOrigin) win = openHubWindow(undefined, { primary: true });
    else if (appOpen()) win = openPrimaryShell();
  }
  if (!win) return null;
  state.startHidden = false; // asked for: from here on windows show as usual
  if (state.smoke) return win;
  // Still coming up: it shows itself (in its saved size and state) as soon as it has something to show.
  if (!painted.has(win) && !win.isVisible()) return win;
  if (win.isMinimized()) win.restore();
  win.show();
  win.focus();
  return win;
}

/** The app window that should receive a menu command. */
export function targetHubWindow(): BrowserWindow | null {
  const focused = BrowserWindow.getFocusedWindow();
  if (focused && state.hubWindows.has(focused)) return focused;
  if (state.lastFocusedHub && !state.lastFocusedHub.isDestroyed()) return state.lastFocusedHub;
  return state.primary && !state.primary.isDestroyed() ? state.primary : null;
}

/**
 * Closes app windows because the app itself is moving on (signing out, another
 * Hub). The pages get their normal unload events, so they can save what was
 * being written; a window that doesn't close is removed after a moment.
 * `keep`: a window to leave open (the main window when it is reused).
 */
export function closeHubWindows(keep: BrowserWindow | null = null): void {
  transition(() => {
    for (const win of [...state.hubWindows]) {
      if (win === keep) continue;
      state.hubWindows.delete(win);
      if (state.primary === win) state.primary = null;
      if (win.isDestroyed()) continue;
      closing.add(win);
      win.hide();
      win.close();
      // Within transition()'s 1.5 s: a window removed after that could make "no window open" quit the app.
      setTimeout(() => {
        if (!win.isDestroyed()) win.destroy();
      }, 1200);
    }
    state.lastFocusedHub = keep && !keep.isDestroyed() ? keep : null;
  });
}

// ── when the app can't be reached ───────────────────────────────────────

function localPage(page: string, q: Record<string, string>): string {
  return `${LOCAL_ORIGIN}/${page}?${new URLSearchParams(q).toString()}`;
}

/** The Hub can't be reached ("through your Hub", or the Hub on this computer). */
export function offlineUrl(target: string, code: number | string, description: string): string {
  const host = (() => {
    try {
      return new URL(target).host;
    } catch {
      return target;
    }
  })();
  if (state.mode === "embedded") {
    return localPage("offline.html", {
      url: target,
      kind: "restarting",
      title: tr("Your Hub on this computer isn't answering"),
      detail: tr("It usually comes back on its own within a few seconds."),
      raw: `${description} (${code})`,
    });
  }
  const err = explainNetError(classifyNetError(code), host, description);
  return localPage("offline.html", { url: target, kind: "hub", title: err.title, detail: err.detail, raw: err.raw ?? `${description} (${code})` });
}

/** Postern's own background process isn't answering right now (it restarts by itself). */
export function restartingUrl(target: string): string {
  return localPage("offline.html", { url: target, kind: "restarting", title: RESTARTING.title, detail: RESTARTING.detail });
}

/** Postern stopped and won't restart by itself. */
export function stoppedUrl(target: string, m: Message): string {
  return localPage("offline.html", { url: target, kind: "stopped", title: m.title, detail: m.detail, ...(m.raw ? { raw: m.raw } : {}) });
}

/** The message shown when Postern stopped for good (set by the session when it gives up). */
let stoppedMessage: Message | null = null;

export function setStoppedMessage(m: Message | null): void {
  stoppedMessage = m;
}

function watchLoadFailures(win: BrowserWindow): void {
  const wc = win.webContents;
  wc.on("did-fail-load", (_e, code, description, validatedURL, isMainFrame) => {
    // -3 = ERR_ABORTED: a navigation replaced by another one, not a failure.
    if (!isMainFrame || code === -3 || !sameOrigin(validatedURL, state.appOrigin)) return;
    if (win === state.primary && state.startup) setStartup(null);
    if (state.mode === "direct") load(wc, stoppedMessage && state.appStatus === "stopped" ? stoppedUrl(validatedURL, stoppedMessage) : restartingUrl(validatedURL));
    else load(wc, offlineUrl(validatedURL, code, description));
  });
  wc.on("did-navigate", (_e, url, httpResponseCode) => {
    // A reverse proxy in front of a stopped Hub answers 502/503/504.
    if (state.mode !== "direct" && sameOrigin(url, state.appOrigin) && httpResponseCode >= 502 && httpResponseCode <= 504) {
      load(
        wc,
        localPage("offline.html", {
          url,
          kind: "hub",
          title: tr("Your Hub isn't answering"),
          detail: tr("The server in front of your Hub answered, but your Hub didn't. It may be stopped or restarting."),
          raw: `HTTP ${httpResponseCode}`,
        }),
      );
    }
  });
  let crashes: number[] = [];
  wc.on("render-process-gone", (_e, details) => {
    if (details.reason === "clean-exit" || win.isDestroyed()) return;
    console.error("[window] renderer gone:", details.reason);
    // A page that crashes again right after each reload is not reloaded forever.
    const now = Date.now();
    crashes = [...crashes.filter((t) => now - t < 60_000), now];
    if (crashes.length > 3) return;
    setTimeout(() => {
      if (win.isDestroyed()) return;
      wc.once("did-finish-load", () => showStrip(wc, tr("This window had a problem and was reloaded."), 8000));
      wc.reload();
    }, 1000);
  });
  let asking = false;
  wc.on("unresponsive", () => {
    if (asking || state.smoke || win.isDestroyed()) return;
    asking = true;
    void dialog
      .showMessageBox(win, {
        type: "warning",
        buttons: [tr("Wait"), tr("Reload")],
        defaultId: 0,
        cancelId: 0,
        message: tr("This window isn't responding"),
        detail: tr("You can wait for it, or reload it. Reloading may lose text that wasn't saved yet."),
      })
      .then(({ response }) => {
        asking = false;
        if (response !== 1 || win.isDestroyed()) return;
        wc.forcefullyCrashRenderer();
        wc.reload();
      });
  });
}

// ── the app's own windows ───────────────────────────────────────────────

export function openConnectWindow(opts: { notice?: ConnectNotice; prefill?: string; auto?: boolean; keepNotice?: boolean } = {}): BrowserWindow {
  const existing = state.connectWindow && !state.connectWindow.isDestroyed() ? state.connectWindow : null;
  // keepNotice: a hint that must not wipe a connect screen the user is in the middle of.
  const fresh = !(existing && opts.keepNotice);
  if (fresh) {
    if (opts.notice) state.connectNotice = opts.notice;
    if (opts.prefill) state.connectPrefill = opts.prefill;
    if (opts.auto) state.connectAuto = true;
  }
  if (existing) {
    if (fresh && (opts.notice || opts.prefill)) existing.webContents.reload();
    if (!state.smoke) {
      existing.show();
      existing.focus();
    }
    return existing;
  }
  const win = new BrowserWindow({
    width: 580,
    height: 720,
    minWidth: 460,
    minHeight: 600,
    show: false,
    title: tr("Connect to your Hub"),
    backgroundColor: background(),
    icon: isMac ? undefined : appIcon(),
    ...titleBarOptions(process.platform),
    autoHideMenuBar: true,
    fullscreenable: false,
    webPreferences: { ...webPreferences(), spellcheck: false },
  });
  if (!isMac) win.setMenuBarVisibility(false);
  adoptFrame(win);
  state.connectWindow = win;
  win.on("closed", () => {
    if (state.connectWindow === win) state.connectWindow = null;
  });
  win.once("ready-to-show", () => {
    if (!state.smoke && !win.isDestroyed()) win.show();
  });
  load(win.webContents, `${LOCAL_ORIGIN}/connect.html`);
  return win;
}

/** "Desktop App Options": what belongs to this computer rather than to the account. */
export function openOptionsWindow(): BrowserWindow {
  const existing = state.optionsWindow && !state.optionsWindow.isDestroyed() ? state.optionsWindow : null;
  if (existing) {
    if (!state.smoke) {
      if (existing.isMinimized()) existing.restore();
      existing.show();
      existing.focus();
    }
    return existing;
  }
  const win = new BrowserWindow({
    width: 560,
    height: 700,
    minWidth: 460,
    minHeight: 480,
    show: false,
    title: tr("Desktop App Options"),
    backgroundColor: background(),
    icon: isMac ? undefined : appIcon(),
    autoHideMenuBar: true,
    fullscreenable: false,
    maximizable: false,
    webPreferences: { ...webPreferences(), spellcheck: false },
  });
  if (!isMac) win.setMenuBarVisibility(false);
  state.optionsWindow = win;
  win.on("closed", () => {
    if (state.optionsWindow === win) state.optionsWindow = null;
  });
  win.once("ready-to-show", () => {
    if (!state.smoke && !win.isDestroyed()) win.show();
  });
  load(win.webContents, `${LOCAL_ORIGIN}/options.html`);
  return win;
}
