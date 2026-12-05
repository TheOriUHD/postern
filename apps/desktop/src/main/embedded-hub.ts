/**
 * Optional embedded Hub ("No server? Run a Hub on this computer").
 *
 * When a hub binary is bundled under resources/hub/ (scripts/bundle-hub.mjs),
 * the app can run it as a child process bound to 127.0.0.1, with its data in
 * the app's userData directory, and stop it on quit.
 *
 * Like the mail process, the Hub's stdin is a pipe the app holds for as long as the Hub should
 * run (`POSTERN_EXIT_ON_STDIN_CLOSE=1` opts `hub serve` in to stopping when it closes): a stop closes
 * it first (child-stop.ts), and a crashed or killed app doesn't leave the Hub running.
 */
import { app, net } from "electron";
import { spawn, type ChildProcess } from "node:child_process";
import fs from "node:fs";
import netNode from "node:net";
import path from "node:path";
import readline from "node:readline";
import { CHILD_STDIO, holdStdin, stopChild } from "./child-stop";
import { loadConfig, saveConfig } from "./config";

const exe = process.platform === "win32" ? "hub.exe" : "hub";

/** Packaged: <resources>/hub/hub. Development: resources/hub/<os>-<arch>/hub (scripts/bundle-hub.mjs). */
export function embeddedHubBinary(): string {
  if (app.isPackaged) return path.join(process.resourcesPath, "hub", exe);
  const os = process.platform === "darwin" ? "mac" : process.platform === "win32" ? "win" : "linux";
  return path.join(app.getAppPath(), "resources", "hub", `${os}-${process.arch}`, exe);
}

export function embeddedHubAvailable(): boolean {
  try {
    fs.accessSync(embeddedHubBinary(), fs.constants.X_OK);
    return true;
  } catch {
    return false;
  }
}

export function embeddedDirs(): { data: string; keyFile: string; log: string } {
  const ud = app.getPath("userData");
  return {
    data: path.join(ud, "hub-data"),
    keyFile: path.join(ud, "hub-key", "hub.key"),
    log: path.join(ud, "logs", "hub.log"),
  };
}

function portFree(port: number): Promise<boolean> {
  return new Promise((resolve) => {
    const srv = netNode.createServer();
    srv.once("error", () => resolve(false));
    srv.listen({ port, host: "127.0.0.1", exclusive: true }, () => srv.close(() => resolve(true)));
  });
}

function randomFreePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const srv = netNode.createServer();
    srv.once("error", reject);
    srv.listen({ port: 0, host: "127.0.0.1" }, () => {
      const addr = srv.address();
      const port = typeof addr === "object" && addr ? addr.port : 0;
      srv.close(() => (port ? resolve(port) : reject(new Error("no free port"))));
    });
  });
}

/**
 * Keeps the same port across launches when possible: the web app's session
 * cookie and local cache are tied to the origin (http://localhost:PORT).
 */
async function choosePort(): Promise<number> {
  const remembered = loadConfig().embedded.port;
  if (remembered && (await portFree(remembered))) return remembered;
  const port = await randomFreePort();
  loadConfig().embedded.port = port;
  saveConfig();
  return port;
}

let child: ChildProcess | null = null;
let currentUrl: string | null = null;
let stopping = false;
let restarts = 0;
let logStream: fs.WriteStream | null = null;
let tail: string[] = [];

export interface EmbeddedHubEvents {
  /** The Hub process died; `restarting` says whether it comes back by itself. */
  onCrashed(info: { code: number | null; restarting: boolean }): void;
  /** It answers again after a crash. */
  onRestarted(url: string): void;
}
let events: EmbeddedHubEvents | null = null;

export function embeddedHubUrl(): string | null {
  return child ? currentUrl : null;
}

export function onEmbeddedHubEvents(e: EmbeddedHubEvents): void {
  events = e;
}

/** What the Hub process printed last (for the message when it doesn't start). */
export function embeddedHubLastLines(): string[] {
  return [...tail];
}

function openLog(file: string): fs.WriteStream {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  try {
    if (fs.statSync(file).size > 10 * 1024 * 1024) fs.renameSync(file, `${file}.1`);
  } catch {
    // no log yet
  }
  return fs.createWriteStream(file, { flags: "a", mode: 0o600 });
}

async function waitReady(url: string, timeoutMs: number): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastErr = "";
  while (Date.now() < deadline) {
    if (!child) throw new Error("the Hub process exited during start-up");
    try {
      const res = await net.fetch(`${url}/api/v1/info`, { signal: AbortSignal.timeout(1500), cache: "no-store" });
      if (res.ok) return;
      lastErr = `HTTP ${res.status}`;
    } catch (err) {
      lastErr = err instanceof Error ? err.message : String(err);
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`the Hub did not become ready (${lastErr})`);
}

/** A start in progress: a second call joins it (two Hub processes must never share the data folder). */
let startingHub: Promise<string> | null = null;

/** Starts the embedded Hub (idempotent) and resolves with its URL once it answers. */
export function startEmbeddedHub(): Promise<string> {
  if (startingHub) return startingHub;
  const p = startOnce().finally(() => {
    if (startingHub === p) startingHub = null;
  });
  startingHub = p;
  return p;
}

async function startOnce(): Promise<string> {
  if (child && currentUrl) return currentUrl;
  const bin = embeddedHubBinary();
  if (!embeddedHubAvailable()) throw new Error("this build of Postern doesn't include a Hub");
  const dirs = embeddedDirs();
  fs.mkdirSync(dirs.data, { recursive: true, mode: 0o700 });
  fs.mkdirSync(path.dirname(dirs.keyFile), { recursive: true, mode: 0o700 });
  const port = await choosePort();
  // localhost (not 127.0.0.1) so passkeys work: WebAuthn needs a domain RP ID.
  const url = `http://localhost:${port}`;
  logStream ??= openLog(dirs.log);
  logStream.write(`\n--- ${new Date().toISOString()} starting ${bin} on 127.0.0.1:${port}\n`);
  stopping = false;
  tail = [];
  const proc = spawn(
    bin,
    ["serve", "--data-dir", dirs.data, "--key-file", dirs.keyFile, "--listen", `127.0.0.1:${port}`, "--public-url", url],
    {
      env: { ...process.env, POSTERN_LOG_FORMAT: "json", POSTERN_TRUST_PROXY: "false", POSTERN_EXIT_ON_STDIN_CLOSE: "1" },
      stdio: CHILD_STDIO,
      windowsHide: true,
    },
  );
  holdStdin(proc);
  child = proc;
  currentUrl = url;
  for (const stream of [proc.stdout, proc.stderr]) {
    if (!stream) continue;
    readline.createInterface({ input: stream }).on("line", (line) => {
      logStream?.write(line + "\n");
      tail.push(line);
      if (tail.length > 6) tail.shift();
    });
  }
  let wasReady = false;
  proc.once("exit", (code, signal) => {
    logStream?.write(`--- hub exited code=${code} signal=${signal}\n`);
    if (child === proc) {
      child = null;
      currentUrl = null;
    }
    // A crash while it was running: bring it back (three times in a row at most; "Try again" resets that).
    if (!stopping && wasReady) {
      const restarting = restarts < 3;
      if (restarting) {
        restarts++;
        setTimeout(() => {
          if (stopping || child) return;
          startEmbeddedHub().then(
            (u) => events?.onRestarted(u),
            (err) => {
              console.error("[hub] restart failed:", err);
              events?.onCrashed({ code: null, restarting: false });
            },
          );
        }, 1000 * restarts);
      }
      events?.onCrashed({ code, restarting });
    }
  });
  proc.once("error", (err) => {
    logStream?.write(`--- spawn error: ${err.message}\n`);
    tail.push(err.message);
  });
  try {
    await waitReady(url, 30_000);
  } catch (err) {
    await stopEmbeddedHub();
    throw err;
  }
  wasReady = true;
  // Count crashes "in a row": a Hub that ran for a minute starts from zero again.
  setTimeout(() => {
    if (child === proc) restarts = 0;
  }, 60_000).unref();
  return url;
}

/** "Try again" after the Hub on this computer stopped for good: start it once more, counting from zero. */
export function restartEmbeddedHub(): Promise<string> {
  restarts = 0;
  return startEmbeddedHub();
}

/**
 * Stops the embedded Hub: closes its stdin (a clean stop, also on Windows), then SIGTERM, then
 * SIGKILL after a grace period. The Hub gets the whole grace period for the clean stop: on
 * Windows SIGTERM is a hard kill.
 */
export async function stopEmbeddedHub(graceMs = 3000): Promise<void> {
  const proc = child;
  if (!proc) return;
  stopping = true;
  await stopChild(proc, { closeWaitMs: graceMs, graceMs });
}

export function embeddedHubRunning(): boolean {
  return child !== null;
}
