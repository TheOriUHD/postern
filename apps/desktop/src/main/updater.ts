/**
 * Updates.
 *
 * Packaged, signed builds with an app-update.yml update themselves through
 * electron-updater (GitHub releases): checked 15 s after launch and every 6 h,
 * downloaded in the background, and offered as "Restart to Update" (menu and
 * a notification) instead of waiting for the next quit, which can be weeks
 * away for an app that lives in the tray. Set POSTERN_DISABLE_UPDATES=1 to
 * turn that off.
 *
 * Every other build still has "Check for Updates…": it asks the releases page
 * for the newest version and links to the download.
 */
import { app, dialog, net, Notification, shell } from "electron";
import fs from "node:fs";
import path from "node:path";
import { appIcon } from "./assets";
import { githubRepo, isNewerVersion } from "./shell-policy";
import { HOMEPAGE, RELEASES_URL, state } from "./state";

export interface UpdateStatus {
  enabled: boolean;
  reason: string;
}

function packagedMetadata(): { signed?: boolean | string } {
  try {
    const pkg = JSON.parse(fs.readFileSync(path.join(app.getAppPath(), "package.json"), "utf8")) as {
      postern?: { signed?: boolean | string };
    };
    return pkg.postern ?? {};
  } catch {
    return {};
  }
}

export function updateStatus(): UpdateStatus {
  if (!app.isPackaged) return { enabled: false, reason: "This is a development copy." };
  if (process.env.POSTERN_DISABLE_UPDATES === "1") return { enabled: false, reason: "Automatic updates are switched off on this computer." };
  const signed = packagedMetadata().signed;
  if (signed !== true && signed !== "true") return { enabled: false, reason: "This copy of Postern doesn't update itself." };
  if (!fs.existsSync(path.join(process.resourcesPath, "app-update.yml"))) return { enabled: false, reason: "This copy of Postern doesn't update itself." };
  if (process.platform === "linux" && !process.env.APPIMAGE) return { enabled: false, reason: "Updates come from your system's package manager." };
  return { enabled: true, reason: "" };
}

type Updater = typeof import("electron-updater").autoUpdater;
let updater: Updater | null = null;
let onReady: () => void = () => {};
// Keeps the "ready" notification (and its click handler) alive.
let readyNote: Notification | null = null;

/** Called when an update finished downloading (the menu gains "Restart to Update"). */
export function onUpdateReady(cb: () => void): void {
  onReady = cb;
}

async function load(): Promise<Updater> {
  if (!updater) {
    const mod = await import("electron-updater");
    updater = mod.autoUpdater;
    updater.autoDownload = true;
    updater.autoInstallOnAppQuit = true;
    updater.allowPrerelease = app.getVersion().includes("-");
    updater.logger = {
      info: (m: unknown) => console.log("[update]", m),
      warn: (m: unknown) => console.warn("[update]", m),
      error: (m: unknown) => console.error("[update]", m),
      debug: () => {},
    };
    updater.on("update-downloaded", (info) => {
      state.updateReady = info.version;
      onReady();
      if (!Notification.isSupported()) return;
      readyNote = new Notification({
        title: `Postern ${info.version} is ready`,
        body: "Click to restart Postern and update. Otherwise it updates the next time you quit.",
        silent: true,
        icon: process.platform === "darwin" ? undefined : appIcon(),
      });
      readyNote.on("click", () => restartToUpdate());
      readyNote.show();
    });
  }
  return updater;
}

export function setupUpdater(): void {
  const status = updateStatus();
  if (!status.enabled) {
    console.log(`[update] automatic updates off (${status.reason})`);
    return;
  }
  const check = () =>
    load()
      .then((u) => u.checkForUpdates())
      .catch((err) => console.warn("[update] check failed:", err));
  setTimeout(check, 15_000);
  setInterval(check, 6 * 60 * 60 * 1000).unref();
}

/** "Restart to Update": installs the downloaded update now. */
export function restartToUpdate(): void {
  if (!updater || !state.updateReady) return;
  state.quitting = true;
  updater.quitAndInstall();
}

function openDownloads(): void {
  if (state.smoke) state.smokeExternal.push(RELEASES_URL);
  else void shell.openExternal(RELEASES_URL);
}

/** Asks the project's releases for the newest version (builds that don't update themselves). */
async function latestRelease(): Promise<string | null> {
  const repo = githubRepo(HOMEPAGE);
  if (!repo) return null;
  const res = await net.fetch(`https://api.github.com/repos/${repo}/releases/latest`, {
    headers: { Accept: "application/vnd.github+json" },
    credentials: "omit",
    cache: "no-store",
    signal: AbortSignal.timeout(10_000),
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const body = (await res.json()) as { tag_name?: unknown };
  return typeof body.tag_name === "string" ? body.tag_name : null;
}

async function checkManually(reason: string): Promise<void> {
  const current = app.getVersion();
  let latest: string | null = null;
  let failed = false;
  try {
    latest = await latestRelease();
  } catch (err) {
    console.warn("[update] manual check failed:", err);
    failed = true;
  }
  if (latest && isNewerVersion(latest, current)) {
    const { response } = await dialog.showMessageBox({
      type: "info",
      buttons: ["Open Download Page", "Later"],
      defaultId: 0,
      cancelId: 1,
      message: `Postern ${latest.replace(/^v/, "")} is available`,
      detail: `You have ${current}. ${reason} Download the new version and install it over this one; your settings and sign-in stay.`,
    });
    if (response === 0) openDownloads();
    return;
  }
  if (latest && !failed) {
    await dialog.showMessageBox({ type: "info", message: "Postern is up to date", detail: `You have the newest version, ${current}.` });
    return;
  }
  const { response } = await dialog.showMessageBox({
    type: "warning",
    buttons: ["Open Download Page", "OK"],
    defaultId: 1,
    cancelId: 1,
    message: "Couldn't check for updates",
    detail: `You have version ${current}. Check your internet connection and try again, or look at the download page yourself.`,
  });
  if (response === 0) openDownloads();
}

let checking = false;

/** "Check for Updates…" (menu, Desktop App Options). */
export async function checkForUpdatesInteractive(): Promise<void> {
  if (checking) return;
  checking = true;
  try {
    const status = updateStatus();
    if (state.updateReady) {
      const { response } = await dialog.showMessageBox({
        type: "info",
        buttons: ["Restart Now", "Later"],
        defaultId: 0,
        cancelId: 1,
        message: `Postern ${state.updateReady} is ready to install`,
        detail: "Restart Postern to update. Otherwise it updates the next time you quit.",
      });
      if (response === 0) restartToUpdate();
      return;
    }
    if (!status.enabled) {
      await checkManually(status.reason);
      return;
    }
    try {
      const u = await load();
      const res = await u.checkForUpdates();
      const latest = res?.updateInfo.version;
      const newer = !!latest && isNewerVersion(latest, app.getVersion());
      await dialog.showMessageBox({
        type: "info",
        message: newer ? `Postern ${latest} is downloading` : "Postern is up to date",
        detail: newer ? "You'll be told when it's ready; “Restart to Update” then appears in the menu. It also installs the next time you quit." : `You have the newest version, ${app.getVersion()}.`,
      });
    } catch (err) {
      console.warn("[update] check failed:", err);
      await dialog.showMessageBox({ type: "warning", message: "Couldn't check for updates", detail: "Check your internet connection and try again. The log folder (Help menu) has the details." });
    }
  } finally {
    checking = false;
  }
}

/** Loads the bundled updater module without starting it (smoke test). */
export async function updaterLoads(): Promise<boolean> {
  try {
    const mod = await import("electron-updater");
    // Touch only the class: the autoUpdater getter would create a platform updater.
    return typeof mod.AppUpdater === "function";
  } catch (err) {
    console.error("[update] module failed to load:", err);
    return false;
  }
}
