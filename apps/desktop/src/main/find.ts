/**
 * "Find on Page": a small bar in the top right corner of an app window that
 * searches what the window shows (a long message, a settings page). It is its
 * own view on top of the page, so the page's code and focus stay untouched.
 */
import { WebContentsView, type BrowserWindow, type WebContents } from "electron";
import { Channels, LOCAL_ORIGIN, type FindRequest, type FindResult } from "../shared/ipc";
import { webPreferences } from "./windows";

interface Bar {
  win: BrowserWindow;
  view: WebContentsView;
  text: string;
  relayout: () => void;
  onFound: (e: Electron.Event, result: Electron.Result) => void;
  onNavigate: () => void;
}

const bars = new Map<number, Bar>(); // by window id
const byView = new Map<number, Bar>(); // by the bar's own web contents id

const WIDTH = 380;
const HEIGHT = 52;

function send(bar: Bar, r: FindResult): void {
  const wc = bar.view.webContents;
  if (!wc.isDestroyed()) wc.send(Channels.findResult, r);
}

function drop(bar: Bar): void {
  bars.delete(bar.win.id);
  byView.delete(bar.view.webContents.id);
  if (!bar.win.isDestroyed()) {
    bar.win.off("resize", bar.relayout);
    bar.win.webContents.off("found-in-page", bar.onFound);
    bar.win.webContents.off("did-navigate", bar.onNavigate);
    bar.win.contentView.removeChildView(bar.view);
  }
  if (!bar.view.webContents.isDestroyed()) bar.view.webContents.close();
}

export function closeFind(win: BrowserWindow): void {
  const bar = bars.get(win.id);
  if (!bar) return;
  drop(bar);
  if (win.isDestroyed()) return;
  win.webContents.stopFindInPage("clearSelection");
  win.webContents.focus();
}

export function findOpen(win: BrowserWindow): boolean {
  return bars.has(win.id);
}

/** Opens the bar (or puts the cursor back in it). */
export function openFind(win: BrowserWindow): void {
  if (win.isDestroyed()) return;
  const existing = bars.get(win.id);
  if (existing) {
    existing.view.webContents.focus();
    send(existing, { active: -1, matches: -1 }); // "select your text again"
    return;
  }
  const view = new WebContentsView({ webPreferences: { ...webPreferences(), spellcheck: false } });
  view.setBackgroundColor("#00000000");
  const bar: Bar = {
    win,
    view,
    text: "",
    relayout: () => {
      const [w = 800] = win.getContentSize();
      const width = Math.min(WIDTH, Math.max(200, w - 24));
      view.setBounds({ x: Math.max(12, w - width - 12), y: 10, width, height: HEIGHT });
    },
    onFound: (_e, result) => send(bar, { active: result.activeMatchOrdinal, matches: result.matches }),
    onNavigate: () => closeFind(win),
  };
  bars.set(win.id, bar);
  byView.set(view.webContents.id, bar);
  win.contentView.addChildView(view);
  bar.relayout();
  win.on("resize", bar.relayout);
  win.webContents.on("found-in-page", bar.onFound);
  win.webContents.on("did-navigate", bar.onNavigate);
  win.once("closed", () => {
    if (bars.get(win.id) === bar) drop(bar);
  });
  view.webContents.once("did-finish-load", () => {
    if (!view.webContents.isDestroyed()) view.webContents.focus();
  });
  void view.webContents.loadURL(`${LOCAL_ORIGIN}/find.html`).catch(() => undefined);
}

/** Find Next / Find Previous from the menu. */
export function findAgain(win: BrowserWindow, forward: boolean): void {
  const bar = bars.get(win.id);
  if (!bar) {
    openFind(win);
    return;
  }
  if (bar.text) win.webContents.findInPage(bar.text, { forward, findNext: false });
}

/** A request from the bar's own page. */
export function handleFind(sender: WebContents, req: unknown): void {
  const bar = byView.get(sender.id);
  if (!bar || bar.win.isDestroyed() || !req || typeof req !== "object") return;
  const r = req as FindRequest;
  if (r.action === "close") {
    closeFind(bar.win);
    return;
  }
  const wc = bar.win.webContents;
  if (r.action === "find") {
    bar.text = typeof r.text === "string" ? r.text.slice(0, 200) : "";
    if (!bar.text) {
      wc.stopFindInPage("clearSelection");
      send(bar, { active: 0, matches: 0 });
      return;
    }
    wc.findInPage(bar.text, { forward: true, findNext: true });
    return;
  }
  if (bar.text) wc.findInPage(bar.text, { forward: r.action !== "previous", findNext: false });
}
