/**
 * Preload for every app window (sandboxed, context-isolated). The sign-in
 * window has no preload at all.
 *
 * - On the app origin (the Hub, or Postern's own address on this computer)
 *   it exposes window.mailclientDesktop (DesktopShellBridge: the protocol's
 *   DesktopBridge plus additions).
 * - On the app's own pages (app://desktop) it exposes window.mcLocal for the
 *   connect, starting, offline and options screens.
 * - Anywhere else (e.g. an SSO identity provider) it exposes nothing.
 * The main process re-checks the caller's origin on every IPC message.
 *
 * Which origin is "the app origin" is asked from the main process when the
 * page starts (not baked into the window), so one window can go from the
 * starting page to the app, and from one Hub to another.
 */
import { contextBridge, ipcRenderer } from "electron";
import {
  ARG_VERSION,
  Channels,
  LOCAL_ORIGIN,
  type AppStatus,
  type ConnectProgress,
  type DesktopCommand,
  type DesktopOptions,
  type DesktopOptionsPatch,
  type DesktopShellBridge,
  type FindRequest,
  type FindResult,
  type MenuCommand,
  type NotifyRequest,
  type OptionsAction,
  type PageContext,
  type StartupState,
  type ThemeChoice,
  type UnlockAccountResult,
  type WindowFrame,
} from "../shared/ipc";
import { Fanout, REPLAY, type ReplayPolicy } from "../shared/replay";

function arg(prefix: string): string {
  const a = process.argv.find((x) => x.startsWith(prefix));
  return a ? a.slice(prefix.length) : "";
}

const version = arg(ARG_VERSION);
const origin = window.location.origin;

/**
 * One IPC listener per channel, wired as soon as the page loads, fanning out
 * to the page's callbacks. What happens to a message that arrives while the
 * page has no callback is the channel's replay policy (shared/replay.ts):
 * commands are dropped, a mailto: link is kept briefly for the first subscriber.
 */
function channel<T>(name: string, label: string, policy: ReplayPolicy | null): Fanout<T> {
  const fan = new Fanout<T>(policy, Date.now, (err) => console.error(`[mailclientDesktop] ${label} listener failed`, err));
  ipcRenderer.on(name, (_e, v: T) => {
    fan.receive(v);
  });
  return fan;
}

function exposeBridge(ctx: PageContext): void {
  const platform = process.platform as DesktopShellBridge["platform"];
  const commands = channel<DesktopCommand | string>(Channels.command, "command", REPLAY.command);
  const mailto = channel<string>(Channels.mailto, "mailto", REPLAY.mailto);
  const clicks = channel<string | undefined>(Channels.notificationClick, "notificationClick", REPLAY.notificationClick);
  const resume = channel<void>(Channels.resume, "resume", null);

  // Focus and status are states: remembered here so the page can read them at any time.
  let focused = ctx.focused;
  const focusFan = new Fanout<boolean>(null);
  ipcRenderer.on(Channels.focus, (_e, v: unknown) => {
    focused = v === true;
    focusFan.receive(focused);
  });
  let appStatus: AppStatus = ctx.appStatus;
  const statusFan = new Fanout<AppStatus>(null);
  ipcRenderer.on(Channels.appStatus, (_e, v: unknown) => {
    appStatus = v === "restarting" || v === "stopped" ? v : "ok";
    statusFan.receive(appStatus);
  });

  const bridge: DesktopShellBridge = {
    version,
    platform,
    notify(n) {
      const msg: NotifyRequest = {
        id: String(n?.id ?? ""),
        title: String(n?.title ?? ""),
        body: String(n?.body ?? ""),
        ...(typeof n?.threadId === "string" ? { threadId: n.threadId } : {}),
        ...(typeof n?.silent === "boolean" ? { silent: n.silent } : {}),
        ...(typeof n?.subtitle === "string" ? { subtitle: n.subtitle } : {}),
      };
      ipcRenderer.send(Channels.notify, msg);
    },
    onNotificationClick: (cb) => clicks.subscribe(cb),
    setBadge(count) {
      ipcRenderer.send(Channels.setBadge, Number(count));
    },
    onMailto: (cb) => mailto.subscribe(cb),
    onCommand: (cb) => commands.subscribe(cb),
    openExternal(url) {
      ipcRenderer.send(Channels.openExternal, String(url));
    },
    isDefaultMailApp: () => ipcRenderer.invoke(Channels.isDefaultMailApp) as Promise<boolean>,
    setDefaultMailApp: () => ipcRenderer.invoke(Channels.setDefaultMailApp) as Promise<boolean>,
    changeHub() {
      ipcRenderer.send(Channels.changeHub);
    },
    getHubUrl: () => ipcRenderer.invoke(Channels.getHubUrl) as Promise<string>,
    // ── additions ──
    isFocused: () => focused,
    onFocusChange: (cb) => focusFan.subscribe(cb),
    getAppStatus: () => appStatus,
    onAppStatus: (cb) => {
      // Tells the shell this page shows "restarting…" itself, so the shell's own strip stays away.
      ipcRenderer.send(Channels.appStatusHandled);
      return statusFan.subscribe(cb);
    },
    onResume: (cb) => resume.subscribe(() => cb()),
    setTheme(theme: ThemeChoice) {
      ipcRenderer.send(Channels.setTheme, theme === "light" || theme === "dark" ? theme : "system");
    },
    openAttachment: (url, filename) =>
      ipcRenderer.invoke(Channels.openAttachment, String(url), typeof filename === "string" ? filename : undefined) as Promise<{ ok: boolean; error?: string }>,
    openDesktopOptions() {
      ipcRenderer.send(Channels.openDesktopOptions);
    },
    setMenuCommands(list: MenuCommand[]) {
      ipcRenderer.send(Channels.setMenuCommands, Array.isArray(list) ? list : []);
    },
    // Zero-access: the account key stays in the main process.
    unlockAccount: (password) => ipcRenderer.invoke(Channels.unlockAccount, String(password ?? "")) as Promise<UnlockAccountResult>,
    sealAccountKeyFor: (publicKey) => ipcRenderer.invoke(Channels.sealAccountKey, String(publicKey ?? "")) as Promise<string | null>,
  };
  contextBridge.exposeInMainWorld("mailclientDesktop", bridge);
}

function exposeLocal(): void {
  contextBridge.exposeInMainWorld("mcLocal", {
    platform: process.platform,
    lang: ipcRenderer.sendSync(Channels.language) === "de" ? "de" : "en",
    state: () => ipcRenderer.invoke(Channels.state),
    check: (url: string) => ipcRenderer.invoke(Channels.check, String(url)),
    use: (url: string, allowInsecure: boolean, mode: "direct" | "remote") =>
      ipcRenderer.invoke(Channels.use, String(url), allowInsecure === true, mode === "remote" ? "remote" : "direct"),
    plusSignIn: (mode: "direct" | "remote") => ipcRenderer.invoke(Channels.plusSignIn, mode === "remote" ? "remote" : "direct"),
    onProgress: (cb: (p: ConnectProgress) => void) => {
      if (typeof cb !== "function") return;
      ipcRenderer.on(Channels.progress, (_e, p: ConnectProgress) => cb(p));
    },
    removeRecent: (url: string) => ipcRenderer.invoke(Channels.removeRecent, String(url)),
    startEmbedded: () => ipcRenderer.invoke(Channels.startEmbedded),
    cancel: () => ipcRenderer.send(Channels.cancel),
    cancelConnect: () => ipcRenderer.send(Channels.cancelConnect),
    showSignIn: () => ipcRenderer.send(Channels.showSignIn),
    retry: (url: string, passive?: boolean) => ipcRenderer.invoke(Channels.retry, String(url), passive === true),
    change: () => ipcRenderer.send(Channels.change),
    openLink: (url: string) => ipcRenderer.send(Channels.openLink, String(url)),
    startup: () => ipcRenderer.invoke(Channels.startup) as Promise<StartupState>,
    onStartup: (cb: (s: StartupState) => void) => {
      if (typeof cb !== "function") return;
      ipcRenderer.on(Channels.startupChanged, (_e, s: StartupState) => cb(s));
    },
    retryStart: () => ipcRenderer.invoke(Channels.retryStart),
    openLogs: () => ipcRenderer.send(Channels.openLogs),
    options: () => ipcRenderer.invoke(Channels.options) as Promise<DesktopOptions>,
    setOptions: (patch: DesktopOptionsPatch) => ipcRenderer.invoke(Channels.setOptions, patch) as Promise<DesktopOptions>,
    optionsAction: (action: OptionsAction) => ipcRenderer.invoke(Channels.optionsAction, action) as Promise<DesktopOptions>,
    onOptions: (cb: (o: DesktopOptions) => void) => {
      if (typeof cb !== "function") return;
      ipcRenderer.on(Channels.optionsChanged, (_e, o: DesktopOptions) => cb(o));
    },
    find: (req: FindRequest) => ipcRenderer.send(Channels.find, req),
    onFindResult: (cb: (r: FindResult) => void) => {
      if (typeof cb !== "function") return;
      ipcRenderer.on(Channels.findResult, (_e, r: FindResult) => cb(r));
    },
  });
}

/** The web app names its language on <html lang> (the account's setting); the shell speaks the same. */
function watchLanguage(): void {
  new MutationObserver((changes) => {
    const root = document.documentElement;
    if (root && changes.some((c) => c.target === root)) ipcRenderer.send(Channels.setLanguage, root.lang);
  }).observe(document, { subtree: true, attributes: true, attributeFilter: ["lang"] });
}

/**
 * The window's frame on <html> (K-017), before the page's own scripts run: data-mc-titlebar="inset"
 * when the window buttons are drawn over the page, data-mc-fullscreen while in full screen. Only
 * for the app and the app's own pages; other sites get nothing (the shell decorates those itself).
 */
function applyFrame(frame: WindowFrame | null): void {
  const set = (root: HTMLElement) => {
    if (frame?.inset) root.setAttribute("data-mc-titlebar", "inset");
    else root.removeAttribute("data-mc-titlebar");
    if (frame?.inset && frame.fullscreen) root.setAttribute("data-mc-fullscreen", "");
    else root.removeAttribute("data-mc-fullscreen");
  };
  if (document.documentElement) {
    set(document.documentElement);
    return;
  }
  // The <html> element doesn't exist yet: set it the moment it does, before any script of the page.
  const watch = new MutationObserver(() => {
    if (!document.documentElement) return;
    watch.disconnect();
    set(document.documentElement);
  });
  watch.observe(document, { childList: true });
}

function watchFrame(): void {
  let frame: WindowFrame | null = null;
  try {
    frame = ipcRenderer.sendSync(Channels.frame) as WindowFrame | null;
  } catch {
    frame = null;
  }
  applyFrame(frame);
  ipcRenderer.on(Channels.frameChanged, (_e, f: WindowFrame) => applyFrame(f && typeof f === "object" ? f : null));
}

if (origin === LOCAL_ORIGIN) {
  exposeLocal();
  watchFrame();
} else if (/^https?:$/.test(window.location.protocol)) {
  // Ask only for web pages; the answer says whether this page is the app.
  let ctx: PageContext | null = null;
  try {
    ctx = ipcRenderer.sendSync(Channels.context) as PageContext | null;
  } catch {
    ctx = null;
  }
  if (ctx && ctx.hubOrigin && origin === ctx.hubOrigin) {
    exposeBridge(ctx);
    watchFrame();
    watchLanguage();
  }
}
