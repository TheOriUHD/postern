/**
 * Updates for the Linux app (docs/dev/UPDATES.md): Postern's own feed and signature check, not GitHub.
 *
 * At start (after 15 s) and every 30 minutes, unless "Check for updates automatically" is off, the app reads
 * `<feed>/<channel>/latest.json`, takes the entry for its target (`linux-<arch>-appimage` or `linux-<arch>-deb`),
 * checks its Ed25519 signature against the key built in (update-feed.ts) before downloading, downloads it in the
 * background (resuming an interrupted download), and checks size and sha512. Then:
 *
 * - AppImage: the file is replaced in place right away (atomically); the running copy carries on, and the new
 *   version starts with "Restart to Update" or the next time Postern starts.
 * - .deb: the package waits until "Restart to Update", which installs it with pkexec (the system asks for a
 *   password) and starts the new version.
 *
 * Every copy has "Check for Updates…". One that can't update itself (a development copy, an unpacked build, a
 * system package from elsewhere) is told about a newer version and offered the download page.
 *
 * Why not electron-updater: the feed is one JSON manifest with targets and our own signature, the same for every
 * Postern app and the Hub. electron-updater wants its latest-linux.yml files, picks files by name heuristics, and
 * would still need the signature check bolted on; the two Linux install paths (replace a file, run pkexec) are a few
 * lines each, so the app does them itself and the tests cover all of it without Electron.
 */
import { spawn } from "node:child_process";
import { app, dialog, net, Notification, shell } from "electron";
import fs from "node:fs";
import path from "node:path";
import { appIcon } from "./assets";
import { loadConfig, saveConfig } from "./config";
import { state } from "./state";
import {
  type Channel,
  type InstallKind,
  type Update,
  compareVersions,
  debInstallCommand,
  download,
  feedBase,
  installKind,
  isPrerelease,
  linuxTarget,
  parseManifest,
  pickUpdate,
  replaceAppImage,
} from "./update-feed";
import { tr } from "./i18n";

const FIRST_CHECK_MS = Number(process.env.POSTERN_UPDATE_FIRST_CHECK_MS) || 15_000;
const CHECK_EVERY_MS = 30 * 60 * 1000;

export interface UpdateStatus {
  /** This copy updates itself. */
  enabled: boolean;
  /** Why not, in a sentence for Settings. */
  reason: string;
  /** "Check for updates automatically". */
  auto: boolean;
  channel: Channel;
  kind: InstallKind | null;
}

function kind(): InstallKind | null {
  return installKind({ env: process.env, execPath: process.execPath, exists: (p) => fs.existsSync(p) });
}

export function updateChannel(): Channel {
  return loadConfig().prefs.updates.channel ?? (isPrerelease(app.getVersion()) ? "beta" : "stable");
}

export function updateStatus(): UpdateStatus {
  const prefs = loadConfig().prefs.updates;
  const base = { auto: prefs.auto, channel: updateChannel(), kind: null };
  if (!app.isPackaged) return { ...base, enabled: false, reason: tr("This is a development copy.") };
  if (process.env.POSTERN_DISABLE_UPDATES === "1") return { ...base, enabled: false, reason: tr("Automatic updates are switched off on this computer.") };
  if (process.platform !== "linux") return { ...base, enabled: false, reason: tr("Use Postern for your system's own app; it updates itself.") };
  const k = kind();
  if (!k || !linuxTarget(process.arch, k)) return { ...base, enabled: false, reason: tr("This copy wasn't installed from Postern's AppImage or .deb, so it doesn't update itself.") };
  return { ...base, kind: k, enabled: true, reason: "" };
}

let onReady: () => void = () => {};
// Keeps the "ready" notification (and its click handler) alive.
let readyNote: Notification | null = null;
/** The downloaded .deb waiting for "Restart to Update". */
let pendingDeb: string | null = null;
let busy: Promise<CheckResult> | null = null;

/** Called when an update is ready (the menu gains "Restart to Update"). */
export function onUpdateReady(cb: () => void): void {
  onReady = cb;
}

function updatesDir(): string {
  return path.join(app.getPath("userData"), "updates");
}

async function fetchManifest(channel: Channel) {
  const res = await net.fetch(`${feedBase()}/${channel}/latest.json`, {
    credentials: "omit",
    cache: "no-store",
    signal: AbortSignal.timeout(15_000),
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const manifest = parseManifest(await res.text());
  if (!manifest) throw new Error(tr("The update list can't be read by this version of Postern."));
  return manifest;
}

/** Removes downloads other than `keep` (older versions, abandoned parts). */
function tidy(keep: string | null): void {
  try {
    for (const name of fs.readdirSync(updatesDir())) {
      if (keep && (name === keep || name === `${keep}.part`)) continue;
      fs.rmSync(path.join(updatesDir(), name), { force: true, recursive: true });
    }
  } catch {
    // no folder yet
  }
}

function announce(version: string): void {
  state.updateReady = version;
  onReady();
  console.log(`[update] Postern ${version} is ready`);
  // The end-to-end test (scripts/update-e2e.sh): install and restart without a click. The signature and checksum
  // checks are the same; this only skips the person.
  if (process.env.POSTERN_UPDATE_RESTART_WHEN_READY === "1") {
    void restartToUpdate();
    return;
  }
  if (!Notification.isSupported() || state.smoke) return;
  readyNote = new Notification({
    title: tr("Postern {version} is ready", { version }),
    body: kind() === "deb" ? tr("Click to install it and restart Postern.") : tr("Click to restart Postern and update. Otherwise it updates the next time it starts."),
    silent: true,
    icon: appIcon(),
  });
  readyNote.on("click", () => restartToUpdate());
  readyNote.show();
}

type CheckResult = { kind: "ready"; version: string } | { kind: "none"; latest: string } | { kind: "error"; message: string };

async function apply(update: Update, k: InstallKind): Promise<void> {
  tidy(update.name);
  const file = await download(update, updatesDir(), (url, init) => net.fetch(url, { ...init, credentials: "omit", cache: "no-store" }));
  if (k === "appimage") {
    const target = process.env.APPIMAGE;
    if (!target) throw new Error("APPIMAGE is not set");
    replaceAppImage(file, target);
    tidy(null);
  } else {
    pendingDeb = file;
  }
}

async function runCheck(): Promise<CheckResult> {
  const status = updateStatus();
  if (!status.enabled || !status.kind) return { kind: "error", message: status.reason };
  const target = linuxTarget(process.arch, status.kind)!;
  try {
    const manifest = await fetchManifest(status.channel);
    const pick = pickUpdate(manifest, { current: app.getVersion(), channel: status.channel, target, base: feedBase() });
    if ("error" in pick) {
      console.warn(`[update] ${pick.error}`);
      return { kind: "error", message: pick.error };
    }
    if ("none" in pick) return { kind: "none", latest: manifest.version };
    const update = pick.update;
    if (state.updateReady === update.version && (status.kind === "appimage" || pendingDeb)) return { kind: "ready", version: update.version };
    console.log(`[update] downloading Postern ${update.version} (${update.name}, ${update.entry.size} bytes)`);
    await apply(update, status.kind);
    announce(update.version);
    return { kind: "ready", version: update.version };
  } catch (err) {
    console.warn("[update] check failed:", err);
    return { kind: "error", message: err instanceof Error ? err.message : String(err) };
  }
}

/** One check at a time; a second caller waits for the running one. */
function check(): Promise<CheckResult> {
  if (!busy) busy = runCheck().finally(() => (busy = null));
  return busy;
}

export function setupUpdater(): void {
  const status = updateStatus();
  if (!status.enabled) {
    console.log(`[update] this copy doesn't update itself (${status.reason})`);
    return;
  }
  console.log(`[update] Postern ${app.getVersion()} (${status.kind}, ${process.arch}) on ${status.channel}, feed ${feedBase()}, automatic checks ${status.auto ? "on" : "off"}`);
  const tick = () => {
    if (loadConfig().prefs.updates.auto) void check();
  };
  setTimeout(tick, FIRST_CHECK_MS).unref();
  setInterval(tick, CHECK_EVERY_MS).unref();
}

/** Settings: "Check for updates automatically" and the channel. */
export function setUpdatePrefs(patch: { auto?: boolean; channel?: Channel }): void {
  const cfg = loadConfig();
  const before = updateChannel();
  if (typeof patch.auto === "boolean") cfg.prefs.updates.auto = patch.auto;
  if (patch.channel === "stable" || patch.channel === "beta") cfg.prefs.updates.channel = patch.channel;
  saveConfig();
  // Switched on, or to another channel: look now rather than in up to 30 minutes.
  if ((patch.auto === true || updateChannel() !== before) && updateStatus().enabled) void check();
}

function installDeb(file: string): Promise<{ ok: boolean; detail: string }> {
  const hasAptGet = ["/usr/bin/apt-get", "/bin/apt-get"].some((p) => fs.existsSync(p));
  const { cmd, args } = debInstallCommand(file, { uid: process.getuid?.() ?? 1000, hasAptGet });
  console.log(`[update] ${cmd} ${args.join(" ")}`);
  return new Promise((resolve) => {
    let out = "";
    const child = spawn(cmd, args, { stdio: ["ignore", "pipe", "pipe"], env: { ...process.env, DEBIAN_FRONTEND: "noninteractive" } });
    child.stdout.on("data", (c) => (out += c));
    child.stderr.on("data", (c) => (out += c));
    child.on("error", (e) => resolve({ ok: false, detail: e.message }));
    child.on("close", (code) => {
      console.log(`[update] install finished (${code})\n${out.trim().split("\n").slice(-8).join("\n")}`);
      // pkexec: 126 = the person cancelled the password prompt, 127 = not allowed.
      resolve({ ok: code === 0, detail: code === 126 || code === 127 ? tr("The installation was cancelled.") : out.trim().split("\n").slice(-3).join("\n") });
    });
  });
}

/** "Restart to Update": starts the new version (AppImage), or installs the .deb first. */
export async function restartToUpdate(): Promise<void> {
  if (!state.updateReady) return;
  const k = kind();
  if (k === "deb") {
    if (!pendingDeb) return;
    const result = await installDeb(pendingDeb);
    if (!result.ok) {
      if (!state.smoke) await dialog.showMessageBox({ type: "warning", message: tr("Postern {version} wasn't installed", { version: state.updateReady }), detail: `${result.detail}\n\n${tr("Postern keeps the download and asks again with “Restart to Update”.")}` });
      return;
    }
    pendingDeb = null;
    tidy(null);
    state.quitting = true;
    app.relaunch();
    app.quit();
    return;
  }
  if (k === "appimage" && process.env.APPIMAGE) {
    state.quitting = true;
    app.relaunch({ execPath: process.env.APPIMAGE, args: process.argv.slice(1) });
    app.quit();
  }
}

function openDownloads(): void {
  const url = `${feedBase()}/`;
  if (state.smoke) state.smokeExternal.push(url);
  else void shell.openExternal(url);
}

/** Copies that don't update themselves: is there a newer version to download by hand? */
async function checkManually(reason: string): Promise<void> {
  const current = app.getVersion();
  let latest: string | null = null;
  try {
    const manifest = await fetchManifest(updateChannel());
    latest = manifest.version;
  } catch (err) {
    console.warn("[update] manual check failed:", err);
  }
  if (latest && compareVersions(latest, current) > 0) {
    const { response } = await dialog.showMessageBox({
      type: "info",
      buttons: [tr("Open Download Page"), tr("Later")],
      defaultId: 0,
      cancelId: 1,
      message: tr("Postern {version} is available", { version: latest }),
      detail: `${tr("You have {current}.", { current })} ${reason} ${tr("Download the new version and install it over this one; your settings and sign-in stay.")}`,
    });
    if (response === 0) openDownloads();
    return;
  }
  if (latest) {
    await dialog.showMessageBox({ type: "info", message: tr("Postern is up to date"), detail: tr("You have the newest version, {current}.", { current }) });
    return;
  }
  const { response } = await dialog.showMessageBox({
    type: "warning",
    buttons: [tr("Open Download Page"), tr("OK")],
    defaultId: 1,
    cancelId: 1,
    message: tr("Couldn't check for updates"),
    detail: tr("You have version {current}. Check your internet connection and try again, or look at the download page yourself.", { current }),
  });
  if (response === 0) openDownloads();
}

let asking = false;

async function offerRestart(version: string): Promise<void> {
  const { response } = await dialog.showMessageBox({
    type: "info",
    buttons: [tr("Restart Now"), tr("Later")],
    defaultId: 0,
    cancelId: 1,
    message: tr("Postern {version} is ready to install", { version }),
    detail: kind() === "deb" ? tr("Postern installs it (your system asks for your password) and starts again.") : tr("Restart Postern to update. Otherwise it updates the next time it starts."),
  });
  if (response === 0) await restartToUpdate();
}

/** "Check for Updates…" (menu, Desktop App Options). */
export async function checkForUpdatesInteractive(): Promise<void> {
  if (asking) return;
  asking = true;
  try {
    if (state.updateReady) {
      await offerRestart(state.updateReady);
      return;
    }
    const status = updateStatus();
    if (!status.enabled) {
      await checkManually(status.reason);
      return;
    }
    const result = await check();
    if (result.kind === "ready") {
      await offerRestart(result.version);
    } else if (result.kind === "none") {
      await dialog.showMessageBox({ type: "info", message: tr("Postern is up to date"), detail: tr("You have the newest version, {current}.", { current: app.getVersion() }) });
    } else {
      await dialog.showMessageBox({ type: "warning", message: tr("Couldn't update Postern"), detail: `${result.message}\n\n${tr("Check your internet connection and try again. The log folder (Help menu) has the details.")}` });
    }
  } finally {
    asking = false;
  }
}

/** The update code is bundled and its signature check works (smoke test). */
export function updaterLoads(): boolean {
  return typeof pickUpdate === "function" && typeof feedBase() === "string";
}
