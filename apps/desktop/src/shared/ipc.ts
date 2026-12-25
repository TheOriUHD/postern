/**
 * IPC contract between the main process, the preload script and the local
 * pages (connect / starting / offline / options). Hub pages only ever see
 * window.mailclientDesktop (DesktopShellBridge below: the protocol's
 * DesktopBridge plus additions); the channel names are an implementation
 * detail of this app.
 */
import type { DesktopCommand as ProtocolDesktopCommand, HubInfo } from "@postern/protocol";

export const Channels = {
  // preload → main, synchronous, once per page: who gets the bridge
  context: "bridge:context",
  // preload → main, synchronous, once per page (app pages and the app's own pages): the window's frame
  frame: "window:frame",
  // preload → main, synchronous, once per page of the app's own: the language to draw it in
  language: "local:language",
  // preload (app pages) → main: the web app now shows this language (the account's setting)
  setLanguage: "bridge:set-language",
  // main → page: the frame changed (full screen on / off)
  frameChanged: "window:frame-changed",
  // Hub page → main (bridge)
  notify: "bridge:notify",
  setBadge: "bridge:set-badge",
  openExternal: "bridge:open-external",
  isDefaultMailApp: "bridge:is-default-mail-app",
  setDefaultMailApp: "bridge:set-default-mail-app",
  changeHub: "bridge:change-hub",
  getHubUrl: "bridge:get-hub-url",
  setTheme: "bridge:set-theme",
  openAttachment: "bridge:open-attachment",
  openDesktopOptions: "bridge:open-desktop-options",
  setMenuCommands: "bridge:set-menu-commands",
  appStatusHandled: "bridge:app-status-handled",
  // zero-access: the main process holds the account key; pages never see it
  unlockAccount: "bridge:unlock-account",
  sealAccountKey: "bridge:seal-account-key",
  // main → Hub page
  notificationClick: "bridge:notification-click",
  mailto: "bridge:mailto",
  command: "bridge:command",
  focus: "bridge:focus",
  appStatus: "bridge:app-status",
  resume: "bridge:resume",
  // local pages → main
  state: "local:state",
  check: "local:check",
  use: "local:use",
  /** "Continue with Postern+": sign in through the browser. */
  plusSignIn: "local:plus-sign-in",
  removeRecent: "local:remove-recent",
  startEmbedded: "local:start-embedded",
  cancel: "local:cancel",
  cancelConnect: "local:cancel-connect",
  showSignIn: "local:show-sign-in",
  retry: "local:retry",
  change: "local:change",
  openLink: "local:open-link",
  startup: "local:startup",
  retryStart: "local:retry-start",
  openLogs: "local:open-logs",
  options: "local:options",
  setOptions: "local:set-options",
  optionsAction: "local:options-action",
  find: "local:find",
  // main → local pages
  progress: "local:progress",
  startupChanged: "local:startup-changed",
  optionsChanged: "local:options-changed",
  findResult: "local:find-result",
} as const;

export type ConnectMode = "direct" | "remote";

export interface RecentHub {
  url: string;
  name: string;
  lastUsedAt: string;
  /** Older entries have no mode ("remote", or embedded: true). */
  mode?: "direct" | "remote" | "embedded";
  embedded?: boolean;
}

export interface ConnectNotice {
  kind: "error" | "warn" | "ok" | "info";
  title: string;
  detail: string;
  /** Technical text behind "Details". */
  raw?: string;
}

export interface LocalState {
  version: string;
  platform: NodeJS.Platform;
  recent: RecentHub[];
  currentHub: { url: string; name: string; mode: "direct" | "remote" | "embedded" } | null;
  embedded: { available: boolean; running: boolean; url: string | null };
  /** Keeping mail on this computer needs a part of the app that some builds lack; without it the app shows the Hub's web app. */
  direct: { available: boolean; persistentSignIn: boolean };
  /** One-time message for this connect screen (signed out, start failed, …). */
  notice: ConnectNotice | null;
  /** Hub address to prefill. */
  prefill: string | null;
  /** Connect to the prefilled Hub right away (launch with a known Hub but no sign-in). */
  autoConnect: boolean;
  dev: boolean;
  docsUrl: string;
}

/** Progress of a connect, pushed to the connect screen. */
export interface ConnectProgress {
  phase: "signing-in" | "starting";
  title: string;
  detail: string;
  /** The sign-in window exists and can be brought forward. */
  signInWindow?: boolean;
}

export type CheckErrorCode =
  | "invalid_url"
  | "certificate"
  | "dns"
  | "unreachable"
  | "timeout"
  | "offline"
  | "blocked_port"
  | "not_hub"
  | "incompatible"
  | "http_error"
  | "embedded_failed"
  | "sign_in_cancelled"
  | "sign_in_failed"
  | "engine_failed"
  | "signed_out"
  | "cancelled"
  | "unknown";

export interface CheckError {
  ok: false;
  code: CheckErrorCode;
  title: string;
  detail: string;
  /** Technical text behind "Details" (status codes, addresses, log lines). */
  raw?: string;
}

export interface CheckOk {
  ok: true;
  url: string; // canonical origin
  info: HubInfo;
  /** Plain HTTP to a non-local host: the user must confirm. */
  insecure: boolean;
  /**
   * The Hub sits behind an access gateway that turned the check away (Cloudflare
   * Access sign-in). `info` is then a stand-in named after the host; the user
   * passes the gateway in the sign-in window (or the Hub's web app).
   */
  gateway?: "cloudflare-access";
}

export type CheckResult = CheckOk | CheckError;

/** Offline / starting page retry. */
export type RetryResult = { ok: true } | CheckError;

/** What the starting page shows in the main window. */
export interface StartupState {
  phase: "starting" | "restarting" | "failed";
  mode: "direct" | "remote" | "embedded";
  hubName: string;
  /** The line under the spinner ("Starting Postern…"). */
  note: string;
  /** Shown instead when it takes long. */
  slowNote: string;
  /** phase "failed" (and the heading of "restarting"). */
  title: string;
  detail: string;
  raw?: string;
}

export interface NotifyRequest {
  id: string;
  title: string;
  body: string;
  threadId?: string;
  silent?: boolean;
  /** Second line on macOS (for example the mailbox the mail arrived in). */
  subtitle?: string;
}

/** Menu, tray and shortcut commands. The protocol's list plus the Message menu. */
export type DesktopCommand = ProtocolDesktopCommand | "reply" | "replyAll" | "forward";

export const DESKTOP_COMMANDS: readonly DesktopCommand[] = [
  "compose",
  "search",
  "settings",
  "goInbox",
  "toggleSidebar",
  "commandPalette",
  "nextThread",
  "previousThread",
  "reply",
  "replyAll",
  "forward",
];

/** Whether Postern (what serves this window) is working, restarting after a problem, or stopped. */
export type AppStatus = "ok" | "restarting" | "stopped";

export type ThemeChoice = "system" | "light" | "dark";

/** A command of the web app offered in the native menu (see setMenuCommands). */
export interface MenuCommand {
  /** Sent back through onCommand when the item is chosen. */
  id: string;
  label: string;
  /** Which menu it goes in. */
  menu: "message" | "go" | "view";
  /** Electron accelerator ("CmdOrCtrl+Shift+A"); invalid or taken ones are ignored. */
  accelerator?: string;
  enabled?: boolean;
  /** Draws a separator above the item. */
  separatorBefore?: boolean;
}

/**
 * window.mailclientDesktop. The first twelve members are the protocol's
 * DesktopBridge; everything after "additions" is new and optional for the web
 * app to use (feature-detect with `typeof bridge.x === "function"`).
 */
export interface DesktopShellBridge {
  version: string;
  platform: "darwin" | "win32" | "linux";
  notify(n: NotifyRequest): void;
  onNotificationClick(cb: (threadId: string | undefined) => void): () => void;
  setBadge(count: number): void;
  onMailto(cb: (mailtoUrl: string) => void): () => void;
  onCommand(cb: (command: DesktopCommand | string) => void): () => void;
  openExternal(url: string): void;
  isDefaultMailApp(): Promise<boolean>;
  setDefaultMailApp(): Promise<boolean>;
  changeHub(): void;
  getHubUrl(): Promise<string>;
  // ── additions ──
  /** True while this window is the focused window of the whole system. Synchronous. */
  isFocused(): boolean;
  /** Called with true/false whenever that changes. */
  onFocusChange(cb: (focused: boolean) => void): () => void;
  /** "restarting" while Postern restarts behind the window after a problem. Synchronous. */
  getAppStatus(): AppStatus;
  onAppStatus(cb: (status: AppStatus) => void): () => void;
  /** The computer woke up or came back online: a good moment to reconnect. */
  onResume(cb: () => void): () => void;
  /** Tells the shell the app's appearance, so the window frame and the app's own screens match. */
  setTheme(theme: ThemeChoice): void;
  /** Downloads a same-origin (or blob:) URL to a temporary folder and opens it; risky file types are shown in their folder instead. */
  openAttachment(url: string, filename?: string): Promise<{ ok: boolean; error?: string }>;
  /** Opens the native "Desktop app options" window (shortcut, tray icon, open at login, spelling, default mail app). */
  openDesktopOptions(): void;
  /** Replaces the Message / Go / View items the web app contributes to the native menu. */
  setMenuCommands(commands: MenuCommand[]): void;
  /**
   * Zero-access (docs/dev/ZERO-ACCESS.md), direct mode: unlocks the Hub with the encryption
   * password. The mail engine derives the keys and unlocks; the main process keeps the account
   * key in the system's secure storage and hands it to the engine at every start. The account
   * key never reaches the page. `unavailable`: not in direct mode (the page unlocks by itself).
   */
  unlockAccount(password: string): Promise<UnlockAccountResult>;
  /**
   * Zero-access, direct mode: the account key sealed to another device's public key (base64),
   * for approving it (pairing). Null when this computer doesn't hold the key (or not direct mode).
   */
  sealAccountKeyFor(publicKey: string): Promise<string | null>;
}

export type UnlockAccountResult =
  | { ok: true }
  | {
      ok: false;
      /** `wrong_password`, `unavailable` (not direct mode / the engine isn't running), or the engine's error code. */
      code: string;
      message: string;
      status?: number;
    };

/** What the options window shows and changes. */
export interface DesktopOptions {
  platform: NodeJS.Platform;
  version: string;
  quickCompose: { enabled: boolean; accelerator: string; display: string; suggested: string; registered: boolean; error: string | null };
  /** The menu-bar (macOS) or tray icon. */
  trayIcon: { enabled: boolean; available: boolean };
  /** Windows/Linux: closing the main window keeps Postern running (needs the tray icon). */
  keepRunning: { enabled: boolean; applies: boolean };
  /** `hiddenAvailable`: this system lets an app open at login without showing its window (Windows). */
  openAtLogin: { enabled: boolean; hidden: boolean; available: boolean; hiddenAvailable: boolean };
  spellcheck: { enabled: boolean; languages: string[]; available: string[]; systemManaged: boolean };
  defaultMailApp: boolean;
  /** Mail kept on this computer, per Hub. */
  localMail: { hubUrl: string; name: string; bytes: number; current: boolean }[];
  /** `auto`: "Check for updates automatically"; `channel`: stable or beta. */
  updates: { enabled: boolean; reason: string; auto: boolean; channel: "stable" | "beta" };
}

export type DesktopOptionsPatch = {
  quickCompose?: { enabled?: boolean; accelerator?: string };
  trayIcon?: boolean;
  keepRunning?: boolean;
  openAtLogin?: { enabled?: boolean; hidden?: boolean };
  spellcheck?: { enabled?: boolean; languages?: string[] };
  updates?: { auto?: boolean; channel?: "stable" | "beta" };
};

export type OptionsAction = "make-default-mail-app" | "open-logs" | "check-for-updates" | { removeLocalMail: string };

export interface FindRequest {
  action: "find" | "next" | "previous" | "close";
  text?: string;
}

export interface FindResult {
  active: number;
  matches: number;
}

/** Origin of the app's own bundled pages (connect, starting, offline, options). */
export const LOCAL_SCHEME = "app";
export const LOCAL_HOST = "desktop";
export const LOCAL_ORIGIN = `${LOCAL_SCHEME}://${LOCAL_HOST}`;

/** Arguments passed to every renderer through webPreferences.additionalArguments. */
export const ARG_VERSION = "--mc-version=";

/** Answer to Channels.frame (main/frame.ts): set on the page's <html> as data-mc-titlebar / data-mc-fullscreen. */
export interface WindowFrame {
  /** The window buttons are drawn over the page. */
  inset: boolean;
  /** Full screen: no window buttons, nothing to leave room for. */
  fullscreen: boolean;
}

/** Answer to Channels.context. */
export interface PageContext {
  /** Origin that gets window.mailclientDesktop: the Hub, or Postern's own address on this computer. */
  hubOrigin: string;
  focused: boolean;
  appStatus: AppStatus;
}
