import type { BrowserWindow } from "electron";
import type { AppStatus, ConnectNotice, StartupState } from "../shared/ipc";

/** Process-wide state of the main process. */
export const state = {
  /** Current Hub origin, e.g. "https://mail.example.com" (null until connected). */
  hubUrl: null as string | null,
  hubName: "",
  /** How the current Hub is used (see config HubMode). */
  mode: null as "direct" | "remote" | "embedded" | null,
  /**
   * Origin the app windows load and the only one they may navigate to: the Hub
   * itself ("remote", "embedded") or Postern's own address on this computer ("direct").
   */
  appOrigin: null as string | null,
  /** URL a new primary window loads (direct mode: the local sign-in URL, once). */
  entryUrl: null as string | null,
  /**
   * Set from launch (or "Try again") until the app is loaded or the attempt
   * failed: the main window shows the starting page with this. While it is
   * set the app counts as "open" (Dock click, tray, a second launch show the
   * main window, not the connect screen).
   */
  startup: null as StartupState | null,
  /** Direct mode: working, restarting after a crash, or given up. */
  appStatus: "ok" as AppStatus,
  /** Direct mode: the window showing the Hub's sign-in page. */
  signInWindow: null as BrowserWindow | null,
  /** Shown once on the next connect screen (e.g. "You were signed out"). */
  connectNotice: null as ConnectNotice | null,
  /** Prefilled Hub address on the next connect screen. */
  connectPrefill: null as string | null,
  /** The next connect screen connects to the prefilled Hub by itself (launch without a saved sign-in). */
  connectAuto: false,
  /** Set while the app is quitting, so the primary window really closes. */
  quitting: false,
  /** Opened at login "in the background": the main window is created but not shown until asked for. */
  startHidden: false,
  /** A downloaded update is waiting ("Restart to Update"). */
  updateReady: null as string | null,
  /** >0 while windows are being swapped (sign-out, another Hub): "no window open" must not quit the app. */
  transitioning: 0,
  /** The main Hub window (hidden instead of closed, so notifications keep arriving). */
  primary: null as BrowserWindow | null,
  /** Every window showing the Hub (primary + "Open in new window"). */
  hubWindows: new Set<BrowserWindow>(),
  lastFocusedHub: null as BrowserWindow | null,
  connectWindow: null as BrowserWindow | null,
  optionsWindow: null as BrowserWindow | null,
  unread: 0,
  /** mailto: links that arrived before a Hub window could take them (with their arrival time). */
  pendingMailto: [] as { value: string; at: number }[],
  /** When the web app last asked to sign out (so the notice afterwards isn't an alarm). */
  userSignOutAt: 0,
  smoke: false,
  /** URLs the smoke test would have opened in the browser. */
  smokeExternal: [] as string[],
  /** What the smoke test would have shown or opened natively (dialogs, folders, files). */
  smokeNative: [] as string[],
  dev: false,
};

/** True when the app has (or is getting) something to show in the main window. */
export function appOpen(): boolean {
  return !!state.appOrigin || !!state.startup;
}

/** Runs `fn` with "all windows closed" not meaning "quit" (see quitWhenAllWindowsClosed). */
export function transition<T>(fn: () => T): T {
  state.transitioning++;
  try {
    return fn();
  } finally {
    // Window "closed" events arrive asynchronously: hold on for a moment.
    setTimeout(() => {
      state.transitioning = Math.max(0, state.transitioning - 1);
    }, 1500);
  }
}

/**
 * Project links. One place, taken from package.json's "homepage" by the build
 * (scripts/build.mjs defines __MC_HOMEPAGE__), so pointing the app at the real
 * repository is a one-line change.
 */
declare const __MC_HOMEPAGE__: string | undefined;
export const HOMEPAGE = (typeof __MC_HOMEPAGE__ === "string" && __MC_HOMEPAGE__ ? __MC_HOMEPAGE__ : "https://github.com/TheOriUHD/postern").replace(/\/+$/, "");
export const DOCS_URL = `${HOMEPAGE}/blob/main/docs/self-hosting.md`;
export const ISSUES_URL = `${HOMEPAGE}/issues`;
export const DOCS_HOME = `${HOMEPAGE}/tree/main/docs`;
export const RELEASES_URL = `${HOMEPAGE}/releases/latest`;
