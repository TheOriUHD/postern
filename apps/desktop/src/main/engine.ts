/**
 * Direct mode: supervises the local mail engine (`hub engine`, the bundled
 * hub binary in client mode, docs/dev/DIRECT-MODE.md §9).
 *
 *   hub engine --hub URL --data-dir <userData>/engine/<hubId> --listen 127.0.0.1:PORT
 *   env POSTERN_HUB_TOKEN=<device token>
 *       POSTERN_HUB_EDGE_HEADERS={"CF-Access-Client-Id":…} (only for a Hub behind Cloudflare Access;
 *       the engine sends them on all its Hub traffic and treats an Access block as "Hub unreachable")
 *       POSTERN_ACCOUNT_KEY=<K, base64> (zero-access, only when this computer holds the account key;
 *       the engine unlocks the Hub with it whenever the Hub is locked)
 *   stdout {"event":"ready","url":"http://127.0.0.1:PORT","token":"<local token>"}
 *          {"event":"signedOut"} + exit 3 (revoked / invalid Hub token; data wiped)
 *
 * The first start listens on 127.0.0.1:0; the port it got is remembered and
 * reused (restarts and later launches), so the web app keeps one origin and
 * with it its cookie and local storage. Crashes restart with backoff.
 */
import { app } from "electron";
import { spawn, type ChildProcess } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import netNode from "node:net";
import path from "node:path";
import readline from "node:readline";
import { loadConfig, saveConfig } from "./config";
import type { StartFailureKind } from "./copy";
import {
  ENGINE_EXIT_SIGNED_OUT,
  engineExitLines,
  engineEnv,
  hubIdFor,
  parseEngineLine,
  portOf,
  redactEngineLine,
  restartDelay,
  usableEdgeHeaders,
  type EdgeHeaders,
} from "./direct-policy";
import { CHILD_STDIO, holdStdin, stopChild } from "./child-stop";
import { embeddedHubAvailable, embeddedHubBinary } from "./embedded-hub";
import { busyPortPlan, portToRemember } from "./shell-policy";
import { language } from "../shared/i18n.ts";

export interface EngineCommand {
  cmd: string;
  /** Arguments before `engine …` (e.g. a script path when the command is an interpreter). */
  args: string[];
  env?: Record<string, string>;
}

let override: EngineCommand | null = null;

/** Tests and development: run something else instead of the bundled binary (never in packaged builds). */
export function setEngineCommand(cmd: EngineCommand | null): void {
  if (app.isPackaged && cmd) throw new Error("engine command override is for development only");
  override = cmd;
}

export function engineCommand(): EngineCommand | null {
  if (override) return override;
  return embeddedHubAvailable() ? { cmd: embeddedHubBinary(), args: [] } : null;
}

/** Direct mode needs the engine (the bundled hub binary). */
export function directModeAvailable(): boolean {
  return engineCommand() !== null;
}

export function engineDataDir(hubUrl: string): string {
  return path.join(app.getPath("userData"), "engine", hubIdFor(hubUrl));
}

export function engineLogFile(): string {
  return path.join(app.getPath("userData"), "logs", "mail.log");
}

export class EngineSignedOutError extends Error {
  constructor() {
    super("the Hub signed this computer out");
    this.name = "EngineSignedOutError";
  }
}

/**
 * Why the engine didn't start (or keeps stopping), for copy.explainStartFailure:
 * the kind and what the process printed last. `message` is for the log only.
 */
export class EngineStartError extends Error {
  readonly kind: StartFailureKind;
  readonly lines: string[];
  constructor(kind: StartFailureKind, message: string, lines: readonly string[] = []) {
    super(message);
    this.name = "EngineStartError";
    this.kind = kind;
    this.lines = [...lines];
  }
}

/**
 * What the engine needs to talk to the Hub: the device token and, behind Cloudflare Access, the gateway headers.
 * Zero-access: the account key K (base64) when this computer holds it.
 */
export interface HubCredentials {
  token: string;
  edgeHeaders?: EdgeHeaders | null;
  accountKey?: string | null;
}

/** An answer of the engine's local API (main process → engine). */
export interface LocalResponse {
  status: number;
  body: unknown;
}

export interface EngineEndpoint {
  url: string; // http://127.0.0.1:PORT
  token: string; // local token for /api/v1/auth/local
}

export interface EngineHandlers {
  /** A restart after a crash is ready (the first start resolves start() instead). */
  onRestarted(ep: EngineEndpoint): void;
  /** The Hub token is no longer valid; the engine has wiped its data and exited. */
  onSignedOut(): void;
  /** The engine died; a restart is scheduled in `delayMs`. */
  onCrashed?(info: { code: number | null; signal: NodeJS.Signals | null; delayMs: number }): void;
  /** One restart attempt failed; another one follows unless onGaveUp is called next. */
  onRestartFailed?(err: EngineStartError): void;
  /** Too many failed restarts in a row: given up until restartNow(). */
  onGaveUp(err: EngineStartError): void;
}

export interface EngineOptions {
  readyTimeoutMs?: number;
  backoffBaseMs?: number;
  backoffMaxMs?: number;
  /** Consecutive failed (re)starts before giving up. */
  maxAttempts?: number;
  /** Uptime after which a crash counts as a fresh failure (resets the backoff). */
  stableMs?: number;
}

// 30 s: the engine answers within a few seconds even when the Hub is unreachable (it waits 3 s for it,
// 10 s on a first start); longer than this nobody sits through, and "Try again" is one click away.
let defaults: Required<EngineOptions> = { readyTimeoutMs: 30_000, backoffBaseMs: 1000, backoffMaxMs: 30_000, maxAttempts: 6, stableMs: 60_000 };

/** Seconds the engine gets to become ready (for messages). */
export function engineReadySeconds(): number {
  return Math.round(defaults.readyTimeoutMs / 1000);
}

/** Smoke tests shorten the timings. */
export function setEngineDefaults(o: EngineOptions): void {
  defaults = { ...defaults, ...o };
}

let logStream: fs.WriteStream | null = null;
function log(): fs.WriteStream {
  if (logStream) return logStream;
  const file = engineLogFile();
  fs.mkdirSync(path.dirname(file), { recursive: true });
  try {
    if (fs.statSync(file).size > 10 * 1024 * 1024) fs.renameSync(file, `${file}.1`);
  } catch {
    // no log yet
  }
  logStream = fs.createWriteStream(file, { flags: "a", mode: 0o600 });
  return logStream;
}

function portFree(port: number): Promise<boolean> {
  return new Promise((resolve) => {
    const srv = netNode.createServer();
    srv.once("error", () => resolve(false));
    srv.listen({ port, host: "127.0.0.1", exclusive: true }, () => srv.close(() => resolve(true)));
  });
}

function rememberedPort(hubUrl: string): number {
  return loadConfig().direct.ports[hubIdFor(hubUrl)] ?? 0;
}

/**
 * Remembers the port for the next launch. The web app's storage belongs to its
 * address, so a port that was merely busy this time stays the remembered one.
 */
function rememberPort(hubUrl: string, port: number, rememberedWasBusy: boolean): void {
  const cfg = loadConfig();
  const id = hubIdFor(hubUrl);
  const next = portToRemember({ remembered: cfg.direct.ports[id] ?? 0, used: port, rememberedWasBusy });
  if (!next || cfg.direct.ports[id] === next) return;
  cfg.direct.ports = { ...cfg.direct.ports, [id]: next };
  saveConfig();
}

// ── a process left behind by a hard kill of the app ─────────────────────
//
// Nothing here ever kills a process: a saved pid can belong to an unrelated
// program by now, and "something on the port answers like the engine" doesn't
// prove which process that is. A process of an earlier run stops by itself:
// its stdin pipe closed when that run died (child-stop.ts), so it only has to
// be waited for. One that doesn't go away is reported, never shared with.

/** True when the port on this computer answers like the engine for `hubUrl`. */
function answersAsEngine(port: number, hubUrl: string): Promise<boolean> {
  return new Promise((resolve) => {
    const req = http.get({ host: "127.0.0.1", port, path: "/api/v1/info", timeout: 1500 }, (res) => {
      let body = "";
      res.setEncoding("utf8");
      res.on("data", (c: string) => {
        if (body.length < 16_384) body += c;
      });
      res.on("end", () => {
        try {
          const info = JSON.parse(body) as { mode?: string; hubUrl?: string };
          resolve(info.mode === "engine" && info.hubUrl === hubUrl);
        } catch {
          resolve(false);
        }
      });
    });
    req.on("timeout", () => req.destroy());
    req.on("error", () => resolve(false));
  });
}

/** How long a process of an earlier run gets to notice its closed stdin and stop. */
const LEFTOVER_WAIT_MS = 6000;

/**
 * The remembered port is busy. When it is the engine of an earlier run for
 * the same Hub (and so the same data folder), wait for it to stop by itself.
 */
async function waitForLeftover(hubUrl: string, port: number): Promise<{ answersAsOurs: boolean; freed: boolean }> {
  if (!(await answersAsEngine(port, hubUrl))) return { answersAsOurs: false, freed: false };
  const deadline = Date.now() + LEFTOVER_WAIT_MS;
  while (Date.now() < deadline) {
    await new Promise((r) => setTimeout(r, 200));
    if (await portFree(port)) return { answersAsOurs: true, freed: true };
  }
  return { answersAsOurs: true, freed: await portFree(port) };
}

/** One engine process for one Hub, restarted when it crashes. */
export class EngineSupervisor {
  readonly hubUrl: string;
  private hubToken: string;
  private edgeHeaders: EdgeHeaders | null;
  private accountKey: string | null;
  private handlers: EngineHandlers;
  private opts: Required<EngineOptions>;
  private child: ChildProcess | null = null;
  private endpoint: EngineEndpoint | null = null;
  private stopping = false;
  private attempts = 0;
  private readyAt = 0;
  private restartTimer: NodeJS.Timeout | null = null;
  private port = 0;
  /** The remembered port was in use by something else at start: use another one this time only. */
  private rememberedWasBusy = false;
  /** What the engine printed last (for messages when it fails). */
  private lastLines: string[] = [];
  /** Completed restarts after crashes (diagnostics, smoke test). */
  restarts = 0;
  /** Arguments of the last spawn (diagnostics, smoke test). */
  lastArgs: string[] = [];

  constructor(hubUrl: string, credentials: HubCredentials, handlers: EngineHandlers, opts: EngineOptions = {}) {
    this.hubUrl = hubUrl;
    this.hubToken = credentials.token;
    this.edgeHeaders = usableEdgeHeaders(credentials.edgeHeaders);
    this.accountKey = credentials.accountKey ?? null;
    this.handlers = handlers;
    this.opts = { ...defaults, ...opts };
  }

  get running(): boolean {
    return this.child !== null && this.endpoint !== null;
  }

  get current(): EngineEndpoint | null {
    return this.endpoint;
  }

  get pid(): number | undefined {
    return this.child?.pid;
  }

  /** Whether the engine got gateway headers (diagnostics, smoke test). */
  get hasEdgeHeaders(): boolean {
    return this.edgeHeaders !== null;
  }

  /** Whether the engine was given an account key (diagnostics, smoke test). */
  get hasAccountKey(): boolean {
    return this.accountKey !== null;
  }

  /**
   * Zero-access: the account key for later starts (restarts read it from the environment) and,
   * when `tellEngine`, for the running engine too (PUT /api/v1/engine/account-key; null forgets it).
   */
  async setAccountKey(k: string | null, tellEngine = true): Promise<void> {
    this.accountKey = k;
    if (!tellEngine || !this.endpoint) return;
    const r = await this.localRequest("PUT", "/api/v1/engine/account-key", { key: k ?? "" });
    if (r.status < 200 || r.status > 299) throw new Error(`the engine didn't take the account key (HTTP ${r.status})`);
  }

  /**
   * A request to the running engine's local API, signed in with its local token
   * (Authorization: Bearer). For the main process only; pages use their cookie.
   */
  localRequest(method: string, pathname: string, body?: unknown, timeoutMs = 60_000): Promise<LocalResponse> {
    const ep = this.endpoint;
    if (!ep) return Promise.reject(new Error("the engine isn't running"));
    const url = new URL(pathname, ep.url);
    const payload = body === undefined ? undefined : Buffer.from(JSON.stringify(body), "utf8");
    return new Promise<LocalResponse>((resolve, reject) => {
      const req = http.request(
        {
          host: url.hostname,
          port: url.port,
          path: url.pathname + url.search,
          method,
          timeout: timeoutMs,
          headers: {
            Authorization: `Bearer ${ep.token}`,
            Accept: "application/json",
            "X-MC-Client": "desktop",
            "Accept-Language": language(),
            ...(payload ? { "Content-Type": "application/json", "Content-Length": String(payload.length) } : {}),
          },
        },
        (res) => {
          const chunks: Buffer[] = [];
          let size = 0;
          res.on("data", (c: Buffer) => {
            size += c.length;
            if (size <= 1 << 20) chunks.push(c);
          });
          res.on("end", () => {
            const text = Buffer.concat(chunks).toString("utf8");
            let parsed: unknown = null;
            try {
              parsed = text ? JSON.parse(text) : null;
            } catch {
              parsed = null;
            }
            resolve({ status: res.statusCode ?? 0, body: parsed });
          });
          res.on("error", reject);
        },
      );
      req.on("timeout", () => req.destroy(new Error("the engine didn't answer in time")));
      req.on("error", reject);
      req.end(payload);
    });
  }

  /** First start. Rejects with EngineSignedOutError for a revoked token, or an Error with log details. */
  async start(): Promise<EngineEndpoint> {
    this.stopping = false;
    const remembered = rememberedPort(this.hubUrl);
    let free = !!remembered && (await portFree(remembered));
    if (remembered && !free) {
      const leftover = await waitForLeftover(this.hubUrl, remembered);
      const plan = busyPortPlan(leftover);
      if (plan === "refuse") {
        // Two processes must never work on one data folder: say so instead of starting a second one.
        log().write(`--- port ${remembered} still answers as the mail process for ${this.hubUrl}; not starting a second one\n`);
        throw new EngineStartError("exited", "an earlier mail process for this Hub is still running", [
          "address already in use: an earlier Postern process for this Hub is still running",
        ]);
      }
      free = plan === "reuse";
    }
    if (this.stopping) throw new EngineStartError("exited", "stopped while starting");
    this.rememberedWasBusy = !!remembered && !free;
    this.port = free ? remembered : 0;
    try {
      return await this.spawnOnce();
    } catch (err) {
      const retryable = err instanceof EngineStartError && err.kind === "exited" && /address already in use|EADDRINUSE/i.test(err.lines.join("\n"));
      if (this.port !== 0 && retryable && !this.stopping) {
        // The remembered port was taken in the meantime: let the OS pick one, this time only.
        this.rememberedWasBusy = true;
        this.port = 0;
        return await this.spawnOnce();
      }
      throw err;
    }
  }

  /** Retry now (after giving up, from the offline page). */
  restartNow(): void {
    if (this.child || this.stopping) return;
    if (this.restartTimer) clearTimeout(this.restartTimer);
    this.restartTimer = null;
    this.attempts = 0;
    this.scheduleRestart(new EngineStartError("exited", "restart requested"), 0);
  }

  /**
   * Stops the engine: closes its stdin (the engine stops cleanly at end-of-file; on Windows the
   * only clean way), then SIGTERM after 1.5 s and SIGKILL after `graceMs` more (it only has to
   * close its database).
   */
  async stop(graceMs = 3000): Promise<void> {
    this.stopping = true;
    if (this.restartTimer) clearTimeout(this.restartTimer);
    this.restartTimer = null;
    const proc = this.child;
    if (!proc) return;
    await stopChild(proc, { closeWaitMs: Math.min(1500, graceMs), graceMs });
  }

  private spawnOnce(): Promise<EngineEndpoint> {
    const command = engineCommand();
    if (!command) return Promise.reject(new EngineStartError("unavailable", "no engine binary in this build"));
    const dataDir = engineDataDir(this.hubUrl);
    fs.mkdirSync(dataDir, { recursive: true, mode: 0o700 });
    const args = [...command.args, "engine", "--hub", this.hubUrl, "--data-dir", dataDir, "--listen", `127.0.0.1:${this.port}`];
    this.lastArgs = args.slice(command.args.length);
    const out = log();
    out.write(`\n--- ${new Date().toISOString()} starting engine for ${this.hubUrl} (${this.lastArgs.join(" ")})\n`);
    const proc = spawn(command.cmd, args, {
      // Secrets in the environment only, never on argv.
      env: engineEnv(process.env, command.env, this.hubToken, this.edgeHeaders, this.accountKey),
      // stdin stays an open pipe for as long as the engine should run: closing it stops the engine.
      stdio: CHILD_STDIO,
      windowsHide: true,
    });
    holdStdin(proc);
    this.child = proc;
    this.endpoint = null;
    const tail: string[] = [];
    const remember = (line: string) => {
      tail.push(redactEngineLine(line));
      if (tail.length > 6) tail.shift();
      this.lastLines = [...tail];
    };

    return new Promise<EngineEndpoint>((resolve, reject) => {
      let ready = false;
      let signedOut = false;
      let settled = false;
      const settle = (err: Error | null, ep?: EngineEndpoint) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        if (err) reject(err);
        else resolve(ep!);
      };
      const timer = setTimeout(() => {
        out.write(`--- engine not ready after ${this.opts.readyTimeoutMs} ms, stopping it\n`);
        try {
          proc.kill("SIGKILL");
        } catch {
          // gone
        }
        settle(new EngineStartError("timeout", `not ready after ${Math.round(this.opts.readyTimeoutMs / 1000)} s`, tail));
      }, this.opts.readyTimeoutMs);

      readline.createInterface({ input: proc.stdout! }).on("line", (line) => {
        out.write(redactEngineLine(line) + "\n");
        const ev = parseEngineLine(line);
        if (!ev) {
          remember(line);
          return;
        }
        if (ev.event === "signedOut") {
          signedOut = true;
          return;
        }
        if (ready) return;
        ready = true;
        this.endpoint = { url: ev.url, token: ev.token };
        this.readyAt = Date.now();
        this.port = portOf(ev.url) || this.port;
        if (this.port) rememberPort(this.hubUrl, this.port, this.rememberedWasBusy);
        settle(null, this.endpoint);
      });
      readline.createInterface({ input: proc.stderr! }).on("line", (line) => {
        out.write(line + "\n");
        remember(line);
      });
      proc.once("error", (err) => {
        out.write(`--- spawn error: ${err.message}\n`);
        settle(new EngineStartError("spawn", `spawn failed: ${err.message}`, [err.message]));
      });
      proc.once("exit", (code, signal) => {
        out.write(`--- engine exited code=${code} signal=${signal}\n`);
        if (this.child === proc) {
          this.child = null;
          this.endpoint = null;
        }
        const isSignedOut = signedOut || code === ENGINE_EXIT_SIGNED_OUT;
        const exit = engineExitLines(code, tail);
        if (!ready) {
          settle(isSignedOut ? new EngineSignedOutError() : new EngineStartError("exited", `stopped while starting (exit ${code ?? signal})`, exit.lines));
          return;
        }
        if (this.stopping) return;
        if (isSignedOut) {
          this.stopping = true;
          this.handlers.onSignedOut();
          return;
        }
        if (exit.leftover) {
          // Another mail engine holds this data folder: restarting would only fail the same way. Report it; Retry restarts.
          this.handlers.onGaveUp(new EngineStartError("exited", `another mail engine is running (exit ${code})`, exit.lines));
          return;
        }
        if (Date.now() - this.readyAt >= this.opts.stableMs) this.attempts = 0;
        this.scheduleRestart(new EngineStartError("exited", `exited (${code ?? signal})`, tail), undefined, { code, signal });
      });
    });
  }

  private scheduleRestart(err: EngineStartError, delayOverride?: number, crash?: { code: number | null; signal: NodeJS.Signals | null }): void {
    if (this.stopping) return;
    if (this.attempts >= this.opts.maxAttempts) {
      this.handlers.onGaveUp(new EngineStartError("gave-up", `gave up after ${this.attempts} attempts: ${err.message}`, err.lines.length ? err.lines : this.lastLines));
      return;
    }
    const delayMs = delayOverride ?? restartDelay(this.attempts, this.opts.backoffBaseMs, this.opts.backoffMaxMs);
    this.attempts++;
    if (crash) this.handlers.onCrashed?.({ ...crash, delayMs });
    this.restartTimer = setTimeout(() => {
      this.restartTimer = null;
      if (this.stopping) return;
      this.spawnOnce().then(
        (ep) => {
          this.restarts++;
          if (!this.stopping) this.handlers.onRestarted(ep);
        },
        (e: Error) => {
          if (this.stopping) return;
          if (e instanceof EngineSignedOutError) {
            this.stopping = true;
            this.handlers.onSignedOut();
            return;
          }
          const failure = e instanceof EngineStartError ? e : new EngineStartError("exited", e.message, this.lastLines);
          if (/address already in use|EADDRINUSE/i.test(failure.lines.join("\n"))) {
            this.rememberedWasBusy = true;
            this.port = 0; // the port was taken: let the OS pick one, this time only
          }
          this.handlers.onRestartFailed?.(failure);
          this.scheduleRestart(failure);
        },
      );
    }, delayMs);
  }
}
