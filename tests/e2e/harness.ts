// End-to-end harness: builds and runs the real Hub and the devmail test
// server, and provides a small API client (cookie or bearer auth).
//
// Requires: Go toolchain, Node >= 23 (runs TypeScript natively).

import { spawn, execFileSync, type ChildProcess } from "node:child_process";
import { mkdtempSync, rmSync, existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { createServer } from "node:net";

export const ROOT = resolve(import.meta.dirname, "../..");
const HUB_DIR = join(ROOT, "hub");

export async function freePort(): Promise<number> {
  return new Promise((res, rej) => {
    const s = createServer();
    s.unref();
    s.on("error", rej);
    s.listen(0, "127.0.0.1", () => {
      const addr = s.address();
      if (addr && typeof addr === "object") {
        const p = addr.port;
        s.close(() => res(p));
      } else rej(new Error("no port"));
    });
  });
}

export const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Polls fn until it returns a truthy value or the timeout elapses. */
export async function waitFor<T>(label: string, fn: () => Promise<T | undefined | null | false>, timeoutMs = 30_000, intervalMs = 250): Promise<T> {
  const start = Date.now();
  let lastErr: unknown;
  while (Date.now() - start < timeoutMs) {
    try {
      const v = await fn();
      if (v) return v as T;
    } catch (e) {
      lastErr = e;
    }
    await sleep(intervalMs);
  }
  throw new Error(`timed out waiting for ${label}${lastErr ? `: ${String(lastErr)}` : ""}`);
}

interface Proc {
  child: ChildProcess;
  logs: string[];
}

function run(bin: string, args: string[], env: Record<string, string>, name: string): Proc {
  const logs: string[] = [];
  const child = spawn(bin, args, { env: { ...process.env, ...env }, stdio: ["ignore", "pipe", "pipe"] });
  const onData = (d: Buffer) => {
    for (const line of d.toString().split("\n")) if (line.trim()) logs.push(`[${name}] ${line}`);
    if (logs.length > 4000) logs.splice(0, logs.length - 4000);
  };
  child.stdout?.on("data", onData);
  child.stderr?.on("data", onData);
  return { child, logs };
}

export interface Env {
  workDir: string;
  hubUrl: string;
  devmailHttp: string;
  imapPort: number;
  smtpPort: number;
  dataDir: string;
  hubBin: string;
  hubLogs: string[];
  devmailLogs: string[];
  restartHub(): Promise<void>;
  /** Stops only the Hub (devmail keeps running). */
  stopHub(): Promise<void>;
  /** Starts the Hub again after stopHub(). */
  startHub(): Promise<void>;
  stop(): Promise<void>;
}

export async function startEnv(): Promise<Env> {
  const work = mkdtempSync(join(tmpdir(), "mc-e2e-"));
  const hubBin = join(work, "hub");
  const devmailBin = join(work, "devmail");
  execFileSync("go", ["build", "-o", hubBin, "./cmd/hub"], { cwd: HUB_DIR, stdio: "inherit" });
  execFileSync("go", ["build", "-o", devmailBin, "./cmd/devmail"], { cwd: HUB_DIR, stdio: "inherit" });

  const [imapPort, smtpPort, httpPort, hubPort] = await Promise.all([freePort(), freePort(), freePort(), freePort()]);
  const devmail = run(devmailBin, [
    "--imap", `127.0.0.1:${imapPort}`,
    "--smtp", `127.0.0.1:${smtpPort}`,
    "--http", `127.0.0.1:${httpPort}`,
  ], {}, "devmail");
  const devmailHttp = `http://127.0.0.1:${httpPort}`;
  await waitFor("devmail", async () => (await fetch(`${devmailHttp}/accounts`)).ok, 30_000);

  const dataDir = join(work, "data");
  const hubUrl = `http://127.0.0.1:${hubPort}`;
  let hub: Proc;
  const startHub = async () => {
    hub = run(hubBin, ["serve", "--data-dir", dataDir, "--listen", `127.0.0.1:${hubPort}`], {
      POSTERN_DEV: "1",
      POSTERN_LOG_LEVEL: "debug",
      POSTERN_BACKUP_INTERVAL: "0",
      POSTERN_BODY_CACHE_DAYS: "90",
    }, "hub");
    await waitFor("hub /api/v1/info", async () => (await fetch(`${hubUrl}/api/v1/info`)).ok, 30_000);
  };
  await startHub();
  const env: Env = {
    workDir: work,
    hubUrl,
    devmailHttp,
    imapPort,
    smtpPort,
    dataDir,
    hubBin,
    get hubLogs() { return hub.logs; },
    devmailLogs: devmail.logs,
    async restartHub() {
      hub.child.kill("SIGTERM");
      await new Promise((r) => hub.child.once("exit", r));
      await startHub();
    },
    async stopHub() {
      if (hub.child.exitCode !== null) return;
      hub.child.kill("SIGTERM");
      await new Promise((r) => hub.child.once("exit", r));
    },
    async startHub() {
      await startHub();
    },
    async stop() {
      hub.child.kill("SIGTERM");
      devmail.child.kill("SIGTERM");
      await sleep(300);
      if (!process.env.E2E_KEEP) rmSync(work, { recursive: true, force: true });
      else console.log("kept e2e work dir:", work);
    },
  };
  return env;
}

export class ApiError extends Error {
  status: number;
  body: any;
  constructor(status: number, body: any, msg: string) {
    super(msg);
    this.status = status;
    this.body = body;
  }
}

/** Minimal API client. Web clients use the session cookie; native clients a bearer token. */
export class Client {
  cookie?: string;
  token?: string;
  base: string;
  kind: "web" | "ios" | "android" | "desktop";
  constructor(base: string, kind: "web" | "ios" | "android" | "desktop" = "web") {
    this.base = base;
    this.kind = kind;
  }

  async raw(method: string, path: string, body?: unknown, extraHeaders: Record<string, string> = {}): Promise<Response> {
    const headers: Record<string, string> = { "X-MC-Client": this.kind, ...extraHeaders };
    if (body !== undefined && !(body instanceof FormData)) headers["Content-Type"] = "application/json";
    if (this.cookie) headers["Cookie"] = this.cookie;
    if (this.token) headers["Authorization"] = `Bearer ${this.token}`;
    const res = await fetch(this.base + path, {
      method,
      headers,
      body: body === undefined ? undefined : body instanceof FormData ? body : JSON.stringify(body),
      redirect: "manual",
    });
    const sc = res.headers.getSetCookie?.() ?? [];
    for (const c of sc) {
      const [kv] = c.split(";");
      if (kv?.startsWith("mc_session=")) {
        const v = kv.slice("mc_session=".length);
        this.cookie = v ? kv : undefined;
      }
    }
    return res;
  }

  async req<T = any>(method: string, path: string, body?: unknown, okStatuses: number[] = [200, 201, 204]): Promise<T> {
    const res = await this.raw(method, path, body);
    const text = await res.text();
    let json: any = undefined;
    try {
      json = text ? JSON.parse(text) : undefined;
    } catch {
      json = text;
    }
    if (!okStatuses.includes(res.status)) {
      throw new ApiError(res.status, json, `${method} ${path} → ${res.status}: ${text.slice(0, 500)}`);
    }
    return json as T;
  }

  get<T = any>(path: string) { return this.req<T>("GET", path); }
  post<T = any>(path: string, body?: unknown) { return this.req<T>("POST", path, body ?? {}); }
  put<T = any>(path: string, body?: unknown) { return this.req<T>("PUT", path, body ?? {}); }
  patch<T = any>(path: string, body?: unknown) { return this.req<T>("PATCH", path, body ?? {}); }
  del<T = any>(path: string, body?: unknown) { return this.req<T>("DELETE", path, body); }

  /** Expect an error status; returns the parsed error body. */
  async expectError(method: string, path: string, body: unknown, status: number): Promise<any> {
    const res = await this.raw(method, path, body);
    const text = await res.text();
    if (res.status !== status) throw new Error(`${method} ${path}: expected ${status}, got ${res.status}: ${text.slice(0, 300)}`);
    return text ? JSON.parse(text) : undefined;
  }

  /** Opens the Hub WebSocket and collects messages. */
  async ws(): Promise<WsConn> {
    const url = this.base.replace(/^http/, "ws") + "/api/v1/ws";
    // Node's WebSocket accepts custom headers via the undici-specific init.
    const sock = new WebSocket(url, this.cookie ? ({ headers: { Cookie: this.cookie } } as any) : undefined);
    const conn = new WsConn(sock);
    await new Promise<void>((res, rej) => {
      sock.addEventListener("open", () => res(), { once: true });
      sock.addEventListener("error", (e) => rej(new Error("ws error: " + String((e as any).message ?? e))), { once: true });
    });
    if (this.token) sock.send(JSON.stringify({ type: "auth", token: this.token }));
    return conn;
  }
}

export class WsConn {
  messages: any[] = [];
  sock: WebSocket;
  constructor(sock: WebSocket) {
    this.sock = sock;
    sock.addEventListener("message", (ev) => {
      try {
        this.messages.push(JSON.parse(String(ev.data)));
      } catch {
        this.messages.push({ type: "unparseable", data: String(ev.data) });
      }
    });
  }
  async next(pred: (m: any) => boolean, label: string, timeoutMs = 20_000): Promise<any> {
    return waitFor(`ws message: ${label}`, async () => this.messages.find(pred), timeoutMs, 100);
  }
  close() { this.sock.close(); }
}

/** devmail control API helpers. */
export class Devmail {
  base: string;
  constructor(base: string) {
    this.base = base;
  }
  async send(msg: { from: string; to: string[]; subject: string; text?: string; html?: string; inReplyTo?: string }) {
    const res = await fetch(this.base + "/send", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(msg) });
    if (!res.ok) throw new Error(`devmail /send ${res.status}: ${await res.text()}`);
    return res.json().catch(() => ({}));
  }
  async messages(account: string, folder: string): Promise<any[]> {
    const res = await fetch(`${this.base}/messages?account=${encodeURIComponent(account)}&folder=${encodeURIComponent(folder)}`);
    if (!res.ok) throw new Error(`devmail /messages ${res.status}: ${await res.text()}`);
    const j = await res.json();
    return Array.isArray(j) ? j : (j.messages ?? []);
  }
  async accounts(): Promise<any> {
    return (await fetch(this.base + "/accounts")).json();
  }
}

export function binExists(p: string) { return existsSync(p); }


export interface EngineProc {
  url: string;
  token: string;
  dataDir: string;
  logs: string[];
  stdout: string[];
  exitCode: Promise<number | null>;
  stop(): Promise<void>;
}

/** Starts `hub engine` (direct mode device engine) and waits for its ready line. */
export async function startEngine(env: Env, hubToken: string, name = "engine"): Promise<EngineProc> {
  const dataDir = join(env.workDir, name);
  const logs: string[] = [];
  const stdout: string[] = [];
  const child = spawn(env.hubBin, ["engine", "--hub", env.hubUrl, "--data-dir", dataDir, "--listen", "127.0.0.1:0"], {
    env: { ...process.env, POSTERN_HUB_TOKEN: hubToken, POSTERN_DEV: "1", POSTERN_LOG_LEVEL: "debug" },
    stdio: ["ignore", "pipe", "pipe"],
  });
  child.stderr?.on("data", (d: Buffer) => {
    for (const line of d.toString().split("\n")) if (line.trim()) logs.push(`[${name}] ${line}`);
  });
  const exitCode = new Promise<number | null>((res) => child.once("exit", (code) => res(code)));
  const ready = await new Promise<{ url: string; token: string }>((res, rej) => {
    let buf = "";
    const timer = setTimeout(() => rej(new Error(`${name}: no ready line within 60s\n${logs.slice(-30).join("\n")}`)), 60_000);
    child.stdout?.on("data", (d: Buffer) => {
      buf += d.toString();
      let i;
      while ((i = buf.indexOf("\n")) >= 0) {
        const line = buf.slice(0, i).trim();
        buf = buf.slice(i + 1);
        if (!line) continue;
        stdout.push(line);
        try {
          const ev = JSON.parse(line);
          if (ev.event === "ready") {
            clearTimeout(timer);
            res({ url: ev.url, token: ev.token });
          }
        } catch {
          /* not JSON */
        }
      }
    });
    void exitCode.then((code) => {
      clearTimeout(timer);
      rej(new Error(`${name} exited (${code}) before ready\n${logs.slice(-30).join("\n")}`));
    });
  });
  return {
    ...ready,
    dataDir,
    logs,
    stdout,
    exitCode,
    async stop() {
      if (child.exitCode === null) child.kill("SIGTERM");
      await exitCode;
    },
  };
}
