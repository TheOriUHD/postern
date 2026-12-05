/**
 * macOS inset title bar (K-017). App windows and the connect screen draw their window buttons
 * over the page. Each page learns that through the preload, which sets on <html>:
 *   data-mc-titlebar="inset"   the buttons are drawn over the page (absent: system title bar)
 *   data-mc-fullscreen         full screen (no buttons, no room needed)
 * The web app (apps/web app.css, base.css) and the shell's own pages (renderer/styles.css) leave
 * a drag strip and keep content clear of the buttons from that. Any other site shown in an app
 * window (a sign-in provider, a gateway's login page, or an older web app that doesn't mark
 * itself `data-mc-titlebar-aware`) gets a drag strip from the shell instead.
 */
import { BrowserWindow, type WebContents } from "electron";
import { Channels, LOCAL_ORIGIN, type WindowFrame } from "../shared/ipc";
import { frameHandler, TITLEBAR, usesInsetTitleBar } from "./shell-policy";

const insetWindows = new WeakSet<BrowserWindow>();

/** Marks a window created with titleBarOptions() and keeps its pages told about full screen. */
export function adoptFrame(win: BrowserWindow): void {
  if (!usesInsetTitleBar(process.platform) || insetWindows.has(win)) return;
  insetWindows.add(win);
  const changed = () => {
    if (win.isDestroyed()) return;
    win.webContents.send(Channels.frameChanged, frameOf(win));
    void decorate(win.webContents, frameOf(win));
  };
  win.on("enter-full-screen", changed);
  win.on("leave-full-screen", changed);
  win.webContents.on("did-finish-load", () => {
    if (!win.isDestroyed()) void decorate(win.webContents, frameOf(win));
  });
}

export function frameOf(win: BrowserWindow | null): WindowFrame {
  const inset = !!win && !win.isDestroyed() && insetWindows.has(win);
  return { inset, fullscreen: inset && win!.isFullScreen() };
}

/** For the preload's synchronous question: the frame of the window a page is in (top frames only). */
export function frameForSender(wc: WebContents, isTopFrame: boolean): WindowFrame | null {
  if (!isTopFrame) return null;
  return frameOf(BrowserWindow.fromWebContents(wc));
}

/**
 * A page that doesn't make room for the window buttons itself: a fixed drag strip at the top and
 * the page moved down below it, drawn from an isolated script world (outside the page's code).
 */
function decorate(wc: WebContents, frame: WindowFrame): Promise<unknown> {
  if (wc.isDestroyed() || frameHandler(wc.getURL(), LOCAL_ORIGIN) !== "shell") return Promise.resolve();
  const on = frame.inset && !frame.fullscreen;
  const code = `(() => {
    const root = document.documentElement;
    if (!root || root.hasAttribute("data-mc-titlebar-aware")) return;
    const id = "postern-window-drag";
    let el = document.getElementById(id);
    if (!${on}) {
      if (el) el.remove();
      root.style.removeProperty("padding-top");
      return;
    }
    if (!el) {
      el = document.createElement("div");
      el.id = id;
      el.setAttribute("aria-hidden", "true");
      const s = el.style;
      s.position = "fixed"; s.top = "0"; s.left = "0"; s.right = "0"; s.height = "${TITLEBAR.height}px"; s.zIndex = "2147483646";
      s.setProperty("-webkit-app-region", "drag");
      (document.body || root).appendChild(el);
    }
    root.style.setProperty("padding-top", "${TITLEBAR.height}px", "important");
  })()`;
  return wc.executeJavaScriptInIsolatedWorld(4208, [{ code }]).catch(() => undefined);
}
