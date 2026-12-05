/**
 * Delivers mailto: links, menu commands and notification clicks to app pages.
 *
 * A page is "live" when the window's main frame is a settled page on the app
 * origin. Menu commands only go to live pages: for a window that is loading or
 * shows the starting / offline page they are dropped, never stored (pressing
 * New Message three times on the offline page must not open three composers
 * when the Hub comes back). mailto: links and a clicked notification do wait,
 * for a limited time, and are handed over when the window's load stops.
 * (The preload applies the same rule one step later: see shared/replay.ts.)
 */
import { app, type BrowserWindow, type WebContents } from "electron";
import { Channels, type DesktopCommand } from "../shared/ipc";
import { MAILTO_WAITING } from "./copy";
import { sameOrigin } from "./policy";
import { enqueue, MAILTO_CONNECT_WAIT_MS, MAILTO_WAIT_MS, NOTIFICATION_CLICK_WAIT_MS, takeFresh, type Queued } from "./shell-policy";
import { appOpen, state } from "./state";
import { openConnectWindow, showPrimary, targetHubWindow } from "./windows";

interface Waiting {
  mailto: Queued<string>[];
  clicks: Queued<string | undefined>[];
}

const waiting = new Map<number, Waiting>();

/** True when `wc` shows a settled page of the app (commands can act there). */
export function isLive(wc: WebContents): boolean {
  return !wc.isDestroyed() && !wc.isLoadingMainFrame() && sameOrigin(wc.getURL(), state.appOrigin);
}

function flush(wc: WebContents): void {
  const w = waiting.get(wc.id);
  if (!w || !isLive(wc)) return;
  const now = Date.now();
  for (const url of takeFresh(w.mailto, now, MAILTO_WAIT_MS)) wc.send(Channels.mailto, url);
  for (const key of takeFresh(w.clicks, now, NOTIFICATION_CLICK_WAIT_MS)) wc.send(Channels.notificationClick, key);
}

/** Call once per web contents (app "web-contents-created"). */
export function watchDelivery(wc: WebContents): void {
  wc.on("did-stop-loading", () => flush(wc));
  wc.once("destroyed", () => waiting.delete(wc.id));
}

function waitingFor(wc: WebContents): Waiting {
  let w = waiting.get(wc.id);
  if (!w) {
    w = { mailto: [], clicks: [] };
    waiting.set(wc.id, w);
  }
  return w;
}

function later(wc: WebContents): void {
  // A cancelled navigation (e.g. the mailto: click itself) may not emit a load event; try again shortly.
  setTimeout(() => {
    if (!wc.isDestroyed()) flush(wc);
  }, 250);
}

export function deliverMailto(wc: WebContents, url: string): void {
  if (isLive(wc)) {
    wc.send(Channels.mailto, url);
    return;
  }
  enqueue(waitingFor(wc).mailto, url, Date.now(), 5);
  later(wc);
}

/** Sends a command to a live page. Returns false (and forgets it) when the page can't take it now. */
export function deliverCommand(wc: WebContents, cmd: DesktopCommand | string): boolean {
  if (!isLive(wc)) return false;
  wc.send(Channels.command, cmd);
  return true;
}

export function deliverNotificationClick(wc: WebContents, threadId: string | undefined): void {
  if (isLive(wc)) {
    wc.send(Channels.notificationClick, threadId);
    return;
  }
  enqueue(waitingFor(wc).clicks, threadId, Date.now(), 1);
  later(wc);
}

/**
 * Brings a window to the front. `steal`: the user asked for it from outside
 * the app (global shortcut, tray, notification, mailto: link), so the app
 * itself must come forward too. Without it the window can stay behind the app
 * the user is in (macOS cooperative activation, Windows foreground lock).
 */
export function reveal(win: BrowserWindow, opts: { steal?: boolean } = {}): void {
  if (state.smoke || win.isDestroyed()) return;
  if (win.isMinimized()) win.restore();
  win.show();
  if (opts.steal) app.focus({ steal: true });
  win.focus();
}

/** Sends a menu/tray/shortcut command to the most relevant app window. */
export function sendCommand(cmd: DesktopCommand | string, opts: { steal?: boolean } = {}): boolean {
  const win = targetHubWindow() ?? showPrimary();
  if (!win) return false;
  reveal(win, opts);
  return deliverCommand(win.webContents, cmd);
}

function addressee(url: string): string {
  try {
    const to = decodeURIComponent(url.replace(/^mailto:/i, "").split("?")[0] ?? "").trim();
    return to.length <= 80 ? to : "";
  } catch {
    return "";
  }
}

/** A mailto: link from the operating system (default mail app). */
export function routeMailto(url: string): void {
  if (!state.appOrigin) {
    enqueue(state.pendingMailto, url, Date.now(), 5);
    // Not connected (or still starting): show where things stand instead of nothing.
    if (appOpen()) {
      const win = showPrimary();
      if (win) reveal(win, { steal: true });
    } else if (!state.signInWindow || state.signInWindow.isDestroyed()) {
      const m = MAILTO_WAITING(addressee(url));
      const connect = openConnectWindow({ notice: { kind: "info", title: m.title, detail: m.detail }, keepNotice: true });
      reveal(connect, { steal: true });
    } else {
      reveal(state.signInWindow, { steal: true });
    }
    return;
  }
  const win = showPrimary();
  if (!win) return;
  reveal(win, { steal: true });
  deliverMailto(win.webContents, url);
}

/** Hands mailto: links that arrived before connecting to the new primary window. */
export function flushPendingMailto(win: BrowserWindow): void {
  for (const url of takeFresh(state.pendingMailto, Date.now(), MAILTO_CONNECT_WAIT_MS)) deliverMailto(win.webContents, url);
}
