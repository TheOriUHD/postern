/**
 * Unread count everywhere the OS offers it: dock badge (macOS), Unity
 * launcher count (Linux), taskbar overlay (Windows), plus a tray / menu bar
 * icon with quick actions. The icon is the user's choice (Desktop App Options).
 */
import { tr } from "./i18n";
import { app, Menu, Tray, type NativeImage } from "electron";
import { image } from "./assets";
import { badgeLabel } from "./policy";
import { appOpen, state } from "./state";

const isMac = process.platform === "darwin";
const isWin = process.platform === "win32";

let tray: Tray | null = null;

export interface TrayActions {
  compose: () => void;
  show: () => void;
  options: () => void;
  changeHub: () => void;
  quit: () => void;
  /** True when New Message can act right now. */
  canCompose: () => boolean;
}

let actions: TrayActions | null = null;

export function setTrayActions(a: TrayActions): void {
  actions = a;
}

function trayImage(unread: boolean): NativeImage {
  if (isMac) return image("tray", "trayTemplate.png"); // template image; @2x picked up automatically
  return image("tray", unread ? "tray-unread.png" : "tray.png");
}

/** Shows or removes the icon. Returns whether there is one now. */
export function syncTray(wanted: boolean): boolean {
  if (!wanted) {
    tray?.destroy();
    tray = null;
    return false;
  }
  if (tray) return true;
  try {
    tray = new Tray(trayImage(false));
  } catch (err) {
    console.warn("[tray] unavailable:", err);
    tray = null;
    return false;
  }
  if (!isMac) tray.on("click", () => actions?.show());
  updateTray();
  return true;
}

export function trayAvailable(): boolean {
  return tray !== null;
}

function updateTray(): void {
  if (!tray || !actions) return;
  const n = state.unread;
  if (isMac) tray.setTitle(n > 0 ? badgeLabel(n) : "", { fontType: "monospacedDigit" });
  else tray.setImage(trayImage(n > 0));
  tray.setToolTip(n > 0 ? tr("Postern: {n} unread", { n }) : "Postern");
  const a = actions;
  tray.setContextMenu(
    Menu.buildFromTemplate([
      { label: !appOpen() ? tr("Not connected") : n > 0 ? tr("{n} unread", { n }) : tr("No unread mail"), enabled: false },
      { type: "separator" },
      { label: tr("New Message"), click: a.compose, enabled: a.canCompose() },
      { label: tr("Show Postern"), click: a.show },
      { type: "separator" },
      { label: tr("Desktop App Options…"), click: a.options },
      { label: tr("Use a Different Hub…"), click: a.changeHub },
      { type: "separator" },
      { label: tr("Quit Postern"), click: a.quit },
    ]),
  );
}

function overlay(count: number): NativeImage {
  return image("overlay", count > 9 ? "9plus.png" : `${count}.png`);
}

export function setBadge(count: number): void {
  state.unread = count;
  if (isMac) {
    app.dock?.setBadge(count > 0 ? badgeLabel(count) : "");
  } else if (isWin) {
    for (const win of state.hubWindows) {
      if (!win.isDestroyed()) win.setOverlayIcon(count > 0 ? overlay(count) : null, count > 0 ? tr("{n} unread", { n: count }) : "");
    }
  } else {
    app.setBadgeCount(count); // Unity launcher API; ignored where unsupported
  }
  updateTray();
}

/** Applies the current unread overlay to a newly opened window (Windows). */
export function applyBadgeTo(win: Electron.BrowserWindow): void {
  if (isWin && state.unread > 0 && !win.isDestroyed()) win.setOverlayIcon(overlay(state.unread), tr("{n} unread", { n: state.unread }));
}

export function refreshTray(): void {
  updateTray();
}
