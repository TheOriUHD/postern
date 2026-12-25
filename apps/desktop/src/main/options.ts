/**
 * "Desktop App Options": what belongs to this computer rather than to the
 * account — the quick-compose shortcut, the tray / menu-bar icon, what the
 * close button does, opening at login, spelling, the default mail app and the
 * mail kept on this computer. Shown in its own small window (options.html).
 */
import { app, dialog, globalShortcut, Notification } from "electron";
import { Channels, type DesktopOptions, type DesktopOptionsPatch, type OptionsAction } from "../shared/ipc";
import { checkGlobalShortcut, displayShortcut, suggestedGlobalShortcut, type ShortcutPlatform } from "../shared/shortcut-policy";
import { appIcon } from "./assets";
import { loadConfig, saveConfig } from "./config";
import { fixedAccelerators } from "./menu";
import { formatBytes } from "./copy";
import { localMailBytes, removeLocalMail } from "./hub-session";
import { openLogsFolder } from "./log";
import { isDefaultMailApp, makeDefaultMailAppInteractive } from "./mail-handler";
import { reveal, sendCommand } from "./routing";
import { setSpellcheck, spellcheckState, SPELLING_SYSTEM_MANAGED } from "./spellcheck";
import { appOpen, state } from "./state";
import { syncTray, trayAvailable } from "./tray";
import { checkForUpdatesInteractive, setUpdatePrefs, updateStatus } from "./updater";
import { openConnectWindow } from "./windows";
import { tr } from "./i18n";

const platform = process.platform as ShortcutPlatform;

let onChanged: () => void = () => {};

/** Called when an option changed something the menus show. */
export function onOptionsChanged(cb: () => void): void {
  onChanged = cb;
}

// ── quick compose from anywhere ─────────────────────────────────────────

let quick: { registered: boolean; error: string | null } = { registered: false, error: null };

function quickCompose(): void {
  // Came from another app: Postern has to come to the front, not just its window.
  if (sendCommand("compose", { steal: true })) return;
  if (!appOpen()) reveal(openConnectWindow({ keepNotice: true }), { steal: true });
}

/** (Re)registers the shortcut the user chose. Nothing is registered unless they switched it on. */
export function applyQuickCompose(): void {
  globalShortcut.unregisterAll();
  quick = { registered: false, error: null };
  const p = loadConfig().prefs.quickCompose;
  if (!p.enabled || !p.accelerator || state.smoke) return;
  const verdict = checkGlobalShortcut(p.accelerator, platform, fixedAccelerators());
  if (!verdict.ok) {
    quick.error = verdict.reason;
    return;
  }
  let ok = false;
  try {
    ok = globalShortcut.register(verdict.accelerator, quickCompose);
  } catch (err) {
    console.warn("[shortcut] register failed:", err);
  }
  quick.registered = ok;
  if (!ok) {
    quick.error = tr("Another app is already using this shortcut. Choose another one.");
    console.warn(`[shortcut] ${verdict.accelerator} is taken by another app`);
  }
}

// ── open at login ───────────────────────────────────────────────────────

const HIDDEN_ARG = "--hidden";

function loginItemAvailable(): boolean {
  // A development copy would register Electron itself; Linux has no common API for this.
  return app.isPackaged && process.platform !== "linux";
}

function openAtLogin(): boolean {
  if (!loginItemAvailable()) return false;
  try {
    return app.getLoginItemSettings({ args: [HIDDEN_ARG] }).openAtLogin || app.getLoginItemSettings().openAtLogin;
  } catch {
    return false;
  }
}

function setOpenAtLogin(enabled: boolean, hidden: boolean): void {
  if (!loginItemAvailable()) return;
  try {
    // Clear both spellings first (Windows keeps one entry per argument list).
    app.setLoginItemSettings({ openAtLogin: false, args: [HIDDEN_ARG] });
    app.setLoginItemSettings({ openAtLogin: false });
    if (enabled) app.setLoginItemSettings({ openAtLogin: true, ...(hidden && hiddenLoginAvailable() ? { args: [HIDDEN_ARG] } : {}) });
  } catch (err) {
    console.warn("[options] couldn't change the login item:", err);
  }
}

/** Only Windows passes an argument to a login item; a Mac decides this itself (System Settings → Login Items). */
function hiddenLoginAvailable(): boolean {
  return process.platform === "win32";
}

/** True when this launch came from "open at login, in the background". */
export function launchedHidden(argv: readonly string[]): boolean {
  return argv.includes(HIDDEN_ARG);
}

// ── tray / close button ─────────────────────────────────────────────────

export function applyTrayOption(): void {
  syncTray(loadConfig().prefs.trayIcon && !state.smoke);
}

/** The main window was hidden by its close button: say once that the app is still there (Windows, Linux). */
export function noteStillRunning(): void {
  if (process.platform === "darwin" || state.smoke) return;
  const cfg = loadConfig();
  if (cfg.prefs.keepRunningHintShown) return;
  cfg.prefs.keepRunningHintShown = true;
  saveConfig();
  if (!Notification.isSupported()) return;
  const n = new Notification({
    title: tr("Postern is still running"),
    body: tr("It keeps watching for new mail. Open it from its icon near the clock; to change this, see Desktop App Options."),
    silent: true,
    icon: appIcon(),
  });
  n.show();
}

// ── the options window ──────────────────────────────────────────────────

function localMail(): DesktopOptions["localMail"] {
  const cfg = loadConfig();
  const seen = new Set<string>();
  const out: DesktopOptions["localMail"] = [];
  const hubs = [...(state.hubUrl ? [{ url: state.hubUrl, name: state.hubName }] : []), ...cfg.recentHubs.map((h) => ({ url: h.url, name: h.name }))];
  for (const h of hubs) {
    if (seen.has(h.url)) continue;
    seen.add(h.url);
    const bytes = localMailBytes(h.url);
    if (bytes <= 0) continue;
    let host = h.url;
    try {
      host = new URL(h.url).host;
    } catch {
      // keep the address
    }
    out.push({ hubUrl: h.url, name: h.name || host, bytes, current: h.url === state.hubUrl && state.mode === "direct" });
  }
  return out;
}

export function desktopOptions(): DesktopOptions {
  const p = loadConfig().prefs;
  const spell = spellcheckState();
  const updates = updateStatus();
  const isMac = process.platform === "darwin";
  return {
    platform: process.platform,
    version: app.getVersion(),
    quickCompose: {
      enabled: p.quickCompose.enabled,
      accelerator: p.quickCompose.accelerator,
      display: p.quickCompose.accelerator ? displayShortcut(p.quickCompose.accelerator, platform) : "",
      suggested: suggestedGlobalShortcut(platform),
      registered: quick.registered,
      error: quick.error,
    },
    trayIcon: { enabled: p.trayIcon, available: trayAvailable() || !p.trayIcon },
    keepRunning: { enabled: p.keepRunning, applies: !isMac },
    openAtLogin: { enabled: openAtLogin(), hidden: p.openAtLoginHidden, available: loginItemAvailable(), hiddenAvailable: hiddenLoginAvailable() },
    spellcheck: { enabled: spell.enabled, languages: spell.languages, available: spell.available, systemManaged: SPELLING_SYSTEM_MANAGED },
    defaultMailApp: isDefaultMailApp(),
    localMail: localMail(),
    updates: { enabled: updates.enabled, reason: updates.reason, auto: updates.auto, channel: updates.channel },
  };
}

function broadcast(): DesktopOptions {
  const o = desktopOptions();
  const wc = state.optionsWindow?.webContents;
  if (wc && !wc.isDestroyed()) wc.send(Channels.optionsChanged, o);
  onChanged();
  return o;
}

export function applyOptions(patch: unknown): DesktopOptions {
  const cfg = loadConfig();
  const p = (patch && typeof patch === "object" ? patch : {}) as DesktopOptionsPatch;
  if (p.quickCompose && typeof p.quickCompose === "object") {
    const next = { ...cfg.prefs.quickCompose };
    let error: string | null = null;
    if (typeof p.quickCompose.accelerator === "string") {
      const verdict = checkGlobalShortcut(p.quickCompose.accelerator, platform, fixedAccelerators());
      if (verdict.ok) next.accelerator = verdict.accelerator;
      else error = verdict.reason;
    }
    if (typeof p.quickCompose.enabled === "boolean") next.enabled = p.quickCompose.enabled;
    // Switched on for the first time: start with the suggestion (the user can record another).
    if (next.enabled && !next.accelerator) next.accelerator = suggestedGlobalShortcut(platform);
    cfg.prefs.quickCompose = next;
    saveConfig();
    applyQuickCompose();
    if (error) quick.error = error;
  }
  if (typeof p.trayIcon === "boolean") {
    cfg.prefs.trayIcon = p.trayIcon;
    saveConfig();
    applyTrayOption();
  }
  if (typeof p.keepRunning === "boolean") {
    cfg.prefs.keepRunning = p.keepRunning;
    saveConfig();
  }
  if (p.openAtLogin && typeof p.openAtLogin === "object") {
    if (typeof p.openAtLogin.hidden === "boolean") cfg.prefs.openAtLoginHidden = p.openAtLogin.hidden;
    saveConfig();
    const enabled = typeof p.openAtLogin.enabled === "boolean" ? p.openAtLogin.enabled : openAtLogin();
    setOpenAtLogin(enabled, cfg.prefs.openAtLoginHidden);
  }
  if (p.spellcheck && typeof p.spellcheck === "object") {
    setSpellcheck({
      ...(typeof p.spellcheck.enabled === "boolean" ? { enabled: p.spellcheck.enabled } : {}),
      ...(Array.isArray(p.spellcheck.languages) ? { languages: p.spellcheck.languages.filter((l): l is string => typeof l === "string") } : {}),
    });
  }
  if (p.updates && typeof p.updates === "object") {
    setUpdatePrefs({
      ...(typeof p.updates.auto === "boolean" ? { auto: p.updates.auto } : {}),
      ...(p.updates.channel === "stable" || p.updates.channel === "beta" ? { channel: p.updates.channel } : {}),
    });
  }
  return broadcast();
}

export async function optionsAction(action: unknown): Promise<DesktopOptions> {
  const a = action as OptionsAction;
  if (a === "make-default-mail-app") await makeDefaultMailAppInteractive();
  else if (a === "open-logs") openLogsFolder();
  else if (a === "check-for-updates") await checkForUpdatesInteractive();
  else if (a && typeof a === "object" && typeof a.removeLocalMail === "string") {
    const url = a.removeLocalMail;
    const entry = localMail().find((m) => m.hubUrl === url);
    if (entry && !entry.current) {
      const parent = state.optionsWindow && !state.optionsWindow.isDestroyed() ? state.optionsWindow : null;
      const opts: Electron.MessageBoxOptions = {
        type: "question",
        buttons: [tr("Remove"), tr("Cancel")],
        defaultId: 1,
        cancelId: 1,
        message: tr("Remove the mail kept on this computer for {name}?", { name: entry.name }),
        detail: tr("This frees {size}. Anything not yet sent from this computer, such as messages written while offline, is lost. Your mail stays with your mail provider and on your other devices; Postern downloads it again if you connect to {name} this way later.", { size: formatBytes(entry.bytes), name: entry.name }),
      };
      const response = state.smoke ? 0 : (parent ? await dialog.showMessageBox(parent, opts) : await dialog.showMessageBox(opts)).response;
      if (response === 0) await removeLocalMail(url);
    }
  }
  return broadcast();
}
