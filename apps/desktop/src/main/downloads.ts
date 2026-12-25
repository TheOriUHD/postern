/**
 * Downloads (attachments, images, exports) of the app windows.
 *
 * A normal download goes straight to the Downloads folder (never over an
 * existing file), shows its progress on the Dock / taskbar icon, and ends with
 * a notification that reveals the file when clicked. "Save Image As…" asks
 * where to save. openAttachment() downloads to a temporary folder and opens
 * the file with its app; programs, scripts and the like are only shown in
 * their folder, never run.
 */
import { app, Notification, shell, type BrowserWindow, type DownloadItem, type Session, type WebContents } from "electron";
import fs from "node:fs";
import path from "node:path";
import { appIcon } from "./assets";
import { sameOrigin } from "./policy";
import { riskyToOpen, safeFileName, uniqueName } from "./shell-policy";
import { state } from "./state";
import { tr } from "./i18n";

interface PendingOpen {
  filename?: string;
  resolve: (r: { ok: boolean; error?: string }) => void;
  timer: NodeJS.Timeout;
}

/** URLs the user asked to open (bridge openAttachment), waiting for their download to start. */
const pendingOpen = new Map<string, PendingOpen>();
/** URLs the user asked to save with a file panel ("Save Image As…"). */
const saveAs = new Set<string>();
/** Downloads in progress, for the progress bar. */
const active = new Map<DownloadItem, BrowserWindow | null>();
// Keep finished-download notifications referenced, or their click handler is collected.
const notes = new Set<Notification>();

function attachmentsDir(): string {
  return path.join(app.getPath("temp"), "Postern Attachments");
}

/** Removes attachments opened in earlier sessions (called at launch). */
export function cleanOpenedAttachments(): void {
  try {
    fs.rmSync(attachmentsDir(), { recursive: true, force: true });
  } catch {
    // in use: next time
  }
}

/** Paths that downloads in progress are writing to (the file may not exist yet). */
const reserved = new Set<string>();

function freePath(dir: string, name: string): string {
  const file = path.join(
    dir,
    uniqueName(name, (candidate) => reserved.has(path.join(dir, candidate)) || fs.existsSync(path.join(dir, candidate))),
  );
  reserved.add(file);
  return file;
}

function updateProgress(): void {
  let received = 0;
  let total = 0;
  let unknown = false;
  for (const item of active.keys()) {
    received += item.getReceivedBytes();
    const t = item.getTotalBytes();
    if (t > 0) total += t;
    else unknown = true;
  }
  const value = active.size === 0 ? -1 : unknown || total === 0 ? 2 : Math.min(1, received / total);
  for (const win of state.hubWindows) if (!win.isDestroyed()) win.setProgressBar(value);
}

function notify(title: string, body: string, onClick?: () => void): void {
  if (state.smoke || !Notification.isSupported()) return;
  const n = new Notification({ title, body, silent: true, icon: process.platform === "darwin" ? undefined : appIcon() });
  notes.add(n);
  const done = () => notes.delete(n);
  n.on("click", () => {
    done();
    onClick?.();
  });
  n.on("close", done);
  n.show();
}

function reveal(file: string): void {
  if (state.smoke) state.smokeNative.push(`reveal:${file}`);
  else shell.showItemInFolder(file);
}

async function open(file: string): Promise<string | null> {
  if (state.smoke) {
    state.smokeNative.push(`open:${file}`);
    return null;
  }
  const err = await shell.openPath(file);
  return err || null;
}

function onDownload(item: DownloadItem, wc: WebContents | undefined): void {
  const url = item.getURLChain()[0] ?? item.getURL();
  const win = wc && !wc.isDestroyed() ? (state.primary && state.primary.webContents === wc ? state.primary : ([...state.hubWindows].find((w) => !w.isDestroyed() && w.webContents === wc) ?? null)) : null;
  const wanted = pendingOpen.get(url);
  const name = safeFileName(wanted?.filename || item.getFilename(), tr("attachment"));
  let target: string | null = null;

  if (wanted) {
    pendingOpen.delete(url);
    clearTimeout(wanted.timer);
    fs.mkdirSync(attachmentsDir(), { recursive: true, mode: 0o700 });
    // A folder of its own per file, so the file keeps its real name.
    target = path.join(fs.mkdtempSync(path.join(attachmentsDir(), "open-")), name);
    item.setSavePath(target);
  } else if (saveAs.delete(url)) {
    // No save path: Electron shows the system's save panel, starting in Downloads.
    item.setSaveDialogOptions({ title: tr("Save As"), defaultPath: path.join(app.getPath("downloads"), name) });
  } else {
    const dir = app.getPath("downloads");
    try {
      fs.mkdirSync(dir, { recursive: true });
    } catch {
      // the save fails below and says so
    }
    target = freePath(dir, name);
    item.setSavePath(target);
  }

  active.set(item, win);
  updateProgress();
  item.on("updated", updateProgress);
  item.once("done", (_e, result) => {
    if (target) reserved.delete(target);
    active.delete(item);
    updateProgress();
    const file = item.getSavePath() || target || "";
    const shown = path.basename(file) || name;
    if (result !== "completed") {
      if (result !== "cancelled") {
        console.warn(`[download] ${result}: ${shown}`);
        if (wanted) wanted.resolve({ ok: false, error: tr("The file couldn't be downloaded.") });
        else notify(tr("Couldn't download {name}", { name: shown }), tr("Check your connection and try again."));
      } else if (wanted) wanted.resolve({ ok: false, error: "cancelled" });
      return;
    }
    if (wanted) {
      if (riskyToOpen(shown)) {
        // Programs, scripts, installers: shown, never started from a mail.
        reveal(file);
        wanted.resolve({ ok: true });
      } else {
        void open(file).then((err) => {
          if (err) reveal(file);
          wanted.resolve({ ok: true });
        });
      }
      return;
    }
    if (process.platform === "darwin") app.dock?.downloadFinished(file);
    notify(tr("Downloaded {name}", { name: shown }), tr("Click to show it in its folder."), () => reveal(file));
    if (state.smoke) state.smokeNative.push(`downloaded:${file}`);
  });
}

/** Call once for the session of the app windows. */
export function installDownloads(ses: Session): void {
  ses.on("will-download", (_e, item, wc) => onDownload(item, wc));
}

function allowedSource(wc: WebContents, url: string): boolean {
  if (!sameOrigin(wc.getURL(), state.appOrigin)) return false;
  if (url.startsWith("blob:")) return url.startsWith(`blob:${state.appOrigin}/`);
  return sameOrigin(url, state.appOrigin);
}

/** Bridge openAttachment: download a file of the app and open it with its app. */
export function openAttachment(wc: WebContents, url: string, filename?: string): Promise<{ ok: boolean; error?: string }> {
  if (!allowedSource(wc, url)) return Promise.resolve({ ok: false, error: tr("This file can't be opened from here.") });
  if (pendingOpen.has(url)) return Promise.resolve({ ok: false, error: tr("This file is already being opened.") });
  return new Promise((resolve) => {
    const timer = setTimeout(() => {
      if (pendingOpen.delete(url)) resolve({ ok: false, error: tr("The file couldn't be downloaded.") });
    }, 30_000);
    pendingOpen.set(url, { ...(filename ? { filename } : {}), resolve, timer });
    wc.downloadURL(url);
  });
}

/** "Save Image As…" (context menu): download with a save panel. Any web image may be saved. */
export function saveWithPanel(wc: WebContents, url: string): void {
  if (!/^(https?|blob|data):/i.test(url)) return;
  saveAs.add(url);
  wc.downloadURL(url);
}
