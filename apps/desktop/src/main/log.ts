/**
 * The main process's own log: everything it writes with console.* also goes
 * to <userData>/logs/desktop.log (packaged apps have no console to look at).
 * Rotated once at 5 MB. "Open log folder" (starting page, Help menu, options)
 * shows the folder with this file and the ones of the app's background
 * processes next to it.
 */
import { app, shell } from "electron";
import fs from "node:fs";
import path from "node:path";
import { format } from "node:util";
import { state } from "./state";

export function logsDir(): string {
  return path.join(app.getPath("userData"), "logs");
}

export function desktopLogFile(): string {
  return path.join(logsDir(), "desktop.log");
}

let stream: fs.WriteStream | null = null;

/** Never write tokens to the log: local sign-in addresses and bearer values are cut. */
export function redactLogText(s: string): string {
  return s
    .replace(/([?&]token=)[^&\s"']+/gi, "$1…")
    .replace(/(Bearer\s+)[A-Za-z0-9._~+/-]+=*/g, "$1…")
    .replace(/(CF-Access-Client-Secret["':\s]+)[^\s"',}]+/gi, "$1…");
}

export function installLog(): void {
  if (stream) return;
  try {
    const file = desktopLogFile();
    fs.mkdirSync(path.dirname(file), { recursive: true });
    try {
      if (fs.statSync(file).size > 5 * 1024 * 1024) fs.renameSync(file, `${file}.1`);
    } catch {
      // no log yet
    }
    stream = fs.createWriteStream(file, { flags: "a", mode: 0o600 });
    stream.on("error", () => {
      stream = null; // a full disk must not take the app down
    });
  } catch {
    stream = null;
    return;
  }
  stream.write(`\n--- ${new Date().toISOString()} Postern ${app.getVersion()} (${process.platform} ${process.arch}, Electron ${process.versions.electron})\n`);
  for (const level of ["log", "info", "warn", "error"] as const) {
    const original = console[level].bind(console);
    console[level] = (...args: unknown[]) => {
      original(...args);
      try {
        stream?.write(`${new Date().toISOString()} ${level.toUpperCase().padEnd(5)} ${redactLogText(format(...args))}\n`);
      } catch {
        // ignore
      }
    };
  }
  // "Monitor": record it without replacing Electron's own handling of the error.
  process.on("uncaughtExceptionMonitor", (err) => {
    console.error("[desktop] uncaught exception:", err);
  });
  process.on("unhandledRejection", (err) => {
    console.error("[desktop] unhandled rejection:", err);
  });
}

/** Shows the log folder in the file manager (with desktop.log selected when it exists). */
export function openLogsFolder(): void {
  const dir = logsDir();
  try {
    fs.mkdirSync(dir, { recursive: true });
  } catch {
    // shown as an error by the file manager
  }
  if (state.smoke) {
    state.smokeNative.push(`open-logs:${dir}`);
    return;
  }
  const file = desktopLogFile();
  if (fs.existsSync(file)) shell.showItemInFolder(file);
  else void shell.openPath(dir);
}
