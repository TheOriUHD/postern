import { BrowserWindow, Notification } from "electron";
import type { NotifyInput } from "./policy";
import { appIcon } from "./assets";
import { deliverNotificationClick, reveal } from "./routing";
import { notificationDecision, NOTIFICATION_REPEAT_MS } from "./shell-policy";
import { state } from "./state";
import { showPrimary } from "./windows";

// Electron notifications are garbage-collected (and lose their click handler)
// unless something keeps a reference: keep the most recent ones.
const live = new Map<string, Notification>();
const MAX_LIVE = 50;
/** When each notification was last shown: every open window announces the same mail. */
const shownAt = new Map<string, number>();

function appFocused(): boolean {
  const focused = BrowserWindow.getFocusedWindow();
  return !!focused && state.hubWindows.has(focused);
}

/**
 * One banner per mail, decided here rather than by each page: none while one
 * of the app's windows has focus (it shows the mail itself), and a second
 * window announcing the same mail doesn't replace the banner (and ring again).
 */
export function showNotification(source: BrowserWindow | null, n: NotifyInput & { subtitle?: string }): "show" | "duplicate" | "focused" | "unsupported" {
  const now = Date.now();
  const decision = notificationDecision({ id: n.id, now, shownAt, appFocused: appFocused() });
  if (decision !== "show") return decision;
  shownAt.set(n.id, now);
  for (const [id, at] of shownAt) if (now - at > NOTIFICATION_REPEAT_MS * 4) shownAt.delete(id);
  if (state.smoke) {
    state.smokeNative.push(`notify:${n.id}`);
    return "show";
  }
  if (!Notification.isSupported()) return "unsupported";
  live.get(n.id)?.close();
  // The web app sends a burst summary ("12 more new messages") as "summary:<id>": a newer one replaces the older.
  if (n.id.startsWith("summary:")) for (const [id, old] of live) if (id.startsWith("summary:")) old.close();
  const notification = new Notification({
    title: n.title,
    body: n.body,
    ...(n.subtitle && process.platform === "darwin" ? { subtitle: n.subtitle } : {}),
    silent: n.silent ?? false,
    icon: process.platform === "darwin" ? undefined : appIcon(),
  });
  notification.on("click", () => {
    live.delete(n.id);
    // The window that announced it, if it is still there; else the main window.
    let win = source && !source.isDestroyed() ? source : null;
    if (!win) win = showPrimary();
    if (!win) return;
    reveal(win, { steal: true });
    deliverNotificationClick(win.webContents, n.threadId);
  });
  notification.on("close", () => {
    if (live.get(n.id) === notification) live.delete(n.id);
  });
  live.set(n.id, notification);
  while (live.size > MAX_LIVE) {
    const oldest = live.keys().next().value;
    if (oldest === undefined) break;
    live.delete(oldest);
  }
  notification.show();
  return "show";
}
