#!/usr/bin/env node
// Real end-to-end check of the desktop app's direct mode:
//   devmail (free, non-default ports) + `hub serve` (POSTERN_DEV=1, temporary data dir)
//   + the desktop app (`--smoke-test --smoke-e2e`) running the bundled hub binary
//   as its mail engine: sign-in through the Hub's /app-login page, engine start,
//   the web app from the engine, mail from devmail visible.
//
// Prerequisite: a bundled hub binary with the web UI embedded:
//   pnpm --filter @postern/desktop bundle-hub --with-web   (or bundle-hub after scripts/build-hub.sh --web-only)
// Usage: node scripts/e2e-direct.mjs [--keep] [--edge]
//   --keep  leaves the temp dir for inspection
//   --edge  configures the Hub with (test) Cloudflare Access service-token credentials
//           (POSTERN_ACCESS_CLIENT_ID/SECRET): it then hands them to the app in the sign-in
//           redirect and the token exchange; the app must store them and pass them to the
//           engine (POSTERN_HUB_EDGE_HEADERS). No real Access is involved.
// POSTERN_E2E_HUB_BIN=/path/to/hub uses another hub binary (Hub and engine) than the bundled one.
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repo = path.resolve(root, "..", "..");
const keep = process.argv.includes("--keep");
const withEdge = process.argv.includes("--edge");
const EDGE = { "CF-Access-Client-Id": "e2e-test.access", "CF-Access-Client-Secret": "e2e-test-secret-not-real-0123456789" };
const require = createRequire(import.meta.url);

const osName = process.platform === "darwin" ? "mac" : process.platform === "win32" ? "win" : "linux";
const hubBin =
  process.env.POSTERN_E2E_HUB_BIN || path.join(root, "resources", "hub", `${osName}-${process.arch}`, process.platform === "win32" ? "hub.exe" : "hub");
if (!fs.existsSync(hubBin)) {
  console.error(`missing ${hubBin}: run \`pnpm --filter @postern/desktop bundle-hub --with-web\` first`);
  process.exit(2);
}

const work = fs.mkdtempSync(path.join(os.tmpdir(), "mc-desktop-e2e-"));
const children = [];
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function freePort() {
  return new Promise((resolve, reject) => {
    const s = net.createServer();
    s.once("error", reject);
    s.listen(0, "127.0.0.1", () => {
      const { port } = s.address();
      s.close(() => resolve(port));
    });
  });
}

function run(name, cmd, args, env = {}) {
  const log = fs.createWriteStream(path.join(work, `${name}.log`));
  const child = spawn(cmd, args, { env: { ...process.env, ...env }, stdio: ["ignore", "pipe", "pipe"] });
  child.stdout.pipe(log);
  child.stderr.pipe(log);
  children.push(child);
  return child;
}

async function waitFor(what, fn, ms = 30_000) {
  const deadline = Date.now() + ms;
  while (Date.now() < deadline) {
    try {
      if (await fn()) return;
    } catch {
      // not yet
    }
    await sleep(200);
  }
  throw new Error(`timed out waiting for ${what}`);
}

async function api(base, method, p, body, token) {
  const headers = { "X-MC-Client": "ios", "Content-Type": "application/json" };
  if (token) headers.Authorization = `Bearer ${token}`;
  const res = await fetch(base + p, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await res.text();
  if (!res.ok) throw new Error(`${method} ${p} → ${res.status} ${text.slice(0, 300)}`);
  return text ? JSON.parse(text) : undefined;
}

function cleanup() {
  for (const c of children) {
    try {
      c.kill("SIGTERM");
    } catch {
      // gone
    }
  }
  if (!keep) fs.rmSync(work, { recursive: true, force: true });
  else console.log(`kept ${work}`);
}

let code = 1;
try {
  console.log(`e2e: work dir ${work}`);
  const devmailBin = path.join(work, "devmail");
  execFileSync("go", ["build", "-o", devmailBin, "./cmd/devmail"], { cwd: path.join(repo, "hub"), stdio: "inherit" });
  const [imapPort, smtpPort, httpPort, hubPort] = await Promise.all([freePort(), freePort(), freePort(), freePort()]);
  run("devmail", devmailBin, ["--imap", `127.0.0.1:${imapPort}`, "--smtp", `127.0.0.1:${smtpPort}`, "--http", `127.0.0.1:${httpPort}`]);
  await waitFor("devmail", async () => (await fetch(`http://127.0.0.1:${httpPort}/accounts`)).ok);

  const hubUrl = `http://127.0.0.1:${hubPort}`;
  run("hub", hubBin, ["serve", "--data-dir", path.join(work, "hub-data"), "--listen", `127.0.0.1:${hubPort}`], {
    POSTERN_DEV: "1",
    POSTERN_BACKUP_INTERVAL: "0",
    POSTERN_LOG_LEVEL: "debug",
    ...(withEdge ? { POSTERN_ACCESS_CLIENT_ID: EDGE["CF-Access-Client-Id"], POSTERN_ACCESS_CLIENT_SECRET: EDGE["CF-Access-Client-Secret"] } : {}),
  });
  await waitFor("hub", async () => (await fetch(`${hubUrl}/api/v1/info`)).ok);

  const email = "pat@example.test";
  const password = "desktop-e2e-password";
  // A native setup session: no browser activity, so the Hub stays in watch mode.
  const auth = await api(hubUrl, "POST", "/api/v1/setup", { hubName: "Desktop E2E Hub", name: "Pat", email, password, client: "ios", deviceName: "e2e setup" });
  await api(
    hubUrl,
    "POST",
    "/api/v1/mailboxes",
    {
      kind: "password",
      email: "you@work.test",
      displayName: "You",
      username: "you@work.test",
      password: "devpass",
      imap: { host: "127.0.0.1", port: imapPort, security: "none" },
      smtp: { host: "127.0.0.1", port: smtpPort, security: "none" },
    },
    auth.token,
  );
  console.log(`e2e: Hub ${hubUrl} set up with a devmail mailbox; starting the desktop app`);

  const electron = require("electron");
  const app = spawn(electron, [".", "--smoke-test", "--smoke-e2e"], {
    cwd: root,
    // POSTERN_E2E_SCREENSHOT_DIR (optional, passed through) saves screenshots of the engine's web app.
    env: {
      ...process.env,
      POSTERN_E2E_HUB: hubUrl,
      POSTERN_E2E_EMAIL: email,
      POSTERN_E2E_PASSWORD: password,
      ...(process.env.POSTERN_E2E_HUB_BIN ? { POSTERN_E2E_ENGINE_BIN: hubBin } : {}),
      ...(withEdge ? { POSTERN_E2E_EDGE: JSON.stringify(EDGE) } : {}),
    },
    stdio: "inherit",
  });
  children.push(app);
  code = await new Promise((resolve) => app.once("exit", (c) => resolve(c ?? 1)));
  if (code !== 0) {
    for (const name of ["hub", "devmail"]) {
      const lines = fs.readFileSync(path.join(work, `${name}.log`), "utf8").trim().split("\n");
      console.error(`--- ${name}.log (tail)\n${lines.slice(-20).join("\n")}`);
    }
  }
} catch (err) {
  console.error(`e2e: ${err instanceof Error ? err.message : err}`);
} finally {
  cleanup();
}
process.exit(code);
