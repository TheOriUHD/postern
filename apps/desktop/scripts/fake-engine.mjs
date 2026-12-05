#!/usr/bin/env node
// A stand-in for `hub engine` (docs/dev/DIRECT-MODE.md §9) used by the desktop
// smoke test until — and alongside — the real engine:
//
//   node scripts/fake-engine.mjs engine --hub URL --data-dir DIR --listen 127.0.0.1:PORT
//   env POSTERN_HUB_TOKEN (required)   POSTERN_HUB_EDGE_HEADERS (optional JSON object)
//       FAKE_ENGINE_EXPECT_TOKEN (optional: other tokens → signedOut)
//       FAKE_ENGINE_FAIL (optional: print a log line and this error, then exit 1 before listening)
//
// Prints {"event":"ready","url":…,"token":…} once listening. Serves:
//   GET /api/v1/info                → HubInfo with mode "engine"
//   GET /api/v1/auth/local?token=   → sets the mc_local cookie, 302 to /
//   GET /                           → a tiny page (401 without the cookie)
//   GET /__state                    → how it was started (argv, data dir, token, gateway headers)
//   POST /__crash                   → exits 1 (crash); the session cookie stays valid, as with the real engine
//   POST /__forget                  → exits 1 and forgets the session (the cookie is no longer valid afterwards)
//   POST /__signout                 → prints {"event":"signedOut"}, exits 3
import crypto from "node:crypto";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";

const argv = process.argv.slice(2);
const flag = (name) => {
  const i = argv.indexOf(`--${name}`);
  return i >= 0 ? argv[i + 1] : undefined;
};
const hubUrl = flag("hub");
const dataDir = flag("data-dir");
const listen = flag("listen") ?? "127.0.0.1:0";
const hubToken = process.env.POSTERN_HUB_TOKEN ?? process.env.MC_HUB_TOKEN ?? "";
let edgeHeaders = null;
if (process.env.POSTERN_HUB_EDGE_HEADERS !== undefined) {
  try {
    edgeHeaders = JSON.parse(process.env.POSTERN_HUB_EDGE_HEADERS);
  } catch {
    console.error("POSTERN_HUB_EDGE_HEADERS must be a JSON object of header names to values");
    process.exit(1);
  }
}

if (argv[0] !== "engine" || !hubUrl || !dataDir) {
  console.error("usage: fake-engine engine --hub URL --data-dir DIR [--listen 127.0.0.1:0]");
  process.exit(2);
}
if (!hubToken) {
  console.error("POSTERN_HUB_TOKEN is required");
  process.exit(2);
}
const expected = process.env.FAKE_ENGINE_EXPECT_TOKEN;
if (expected && hubToken !== expected) {
  // A revoked or unknown device token: wipe and report, like the real engine.
  fs.rmSync(dataDir, { recursive: true, force: true });
  console.log(JSON.stringify({ event: "signedOut" }));
  process.exit(3);
}

if (process.env.FAKE_ENGINE_FAIL) {
  // A start that fails the way the real engine does: a JSON log record, then the error.
  console.log(JSON.stringify({ time: new Date().toISOString(), level: "WARN", msg: "hub unreachable" }));
  console.error(`error: ${process.env.FAKE_ENGINE_FAIL}`);
  process.exit(1);
}

fs.mkdirSync(dataDir, { recursive: true });
const startsFile = path.join(dataDir, "starts");
const starts = Number(fs.existsSync(startsFile) ? fs.readFileSync(startsFile, "utf8") : 0) + 1;
fs.writeFileSync(startsFile, String(starts));

const localToken = crypto.randomBytes(24).toString("base64url");
// Like the real engine, the session survives a restart (it is kept with the data).
const sessionFile = path.join(dataDir, "session");
const session = fs.existsSync(sessionFile) ? fs.readFileSync(sessionFile, "utf8") : crypto.randomBytes(16).toString("hex");
fs.writeFileSync(sessionFile, session);
let localAuthUses = 0;

function cookieOk(req) {
  return (req.headers.cookie ?? "").split(/;\s*/).includes(`mc_local=${session}`);
}

const srv = http.createServer((req, res) => {
  const u = new URL(req.url ?? "/", "http://localhost");
  if (u.pathname === "/api/v1/info") {
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(
      JSON.stringify({
        name: "Smoke Test Hub",
        version: "0.0.0-smoke",
        apiVersion: 1,
        capabilities: [],
        setupRequired: false,
        publicUrl: null,
        auth: { password: true, passkeys: false, oidc: null, registration: "invite" },
        webPushPublicKey: null,
        mode: "engine",
        hubUrl,
        engineVersion: "0.0.0-fake",
      }),
    );
    return;
  }
  if (u.pathname === "/api/v1/auth/local") {
    if (u.searchParams.get("token") !== localToken) {
      res.writeHead(401, { "Content-Type": "text/plain" });
      res.end("bad local token");
      return;
    }
    localAuthUses++;
    res.writeHead(302, { "Set-Cookie": `mc_local=${session}; Path=/; HttpOnly; SameSite=Strict`, Location: "/" });
    res.end();
    return;
  }
  if (u.pathname === "/__state") {
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ argv, hubUrl, dataDir, listen, hubToken, edgeHeaders, starts, localAuthUses, pid: process.pid, authed: cookieOk(req) }));
    return;
  }
  if (u.pathname === "/__crash" && req.method === "POST") {
    res.writeHead(204);
    res.end(() => process.exit(1));
    return;
  }
  if (u.pathname === "/__forget" && req.method === "POST") {
    res.writeHead(204);
    res.end(() => {
      fs.rmSync(sessionFile, { force: true });
      process.exit(1);
    });
    return;
  }
  if (u.pathname === "/__signout" && req.method === "POST") {
    res.writeHead(204);
    res.end(() => {
      fs.rmSync(dataDir, { recursive: true, force: true });
      console.log(JSON.stringify({ event: "signedOut" }));
      process.exit(3);
    });
    return;
  }
  if (!cookieOk(req)) {
    res.writeHead(401, { "Content-Type": "text/html; charset=utf-8" });
    res.end("<!doctype html><title>Fake Engine</title><h1>Signed out</h1>");
    return;
  }
  res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
  res.end(`<!doctype html><title>Fake Engine</title><h1 id="engine">Fake Engine</h1><p id="start">${starts}</p>`);
});

const [host, port] = listen.split(/:(?=\d+$)/);
srv.listen(Number(port ?? 0), host || "127.0.0.1", () => {
  const addr = srv.address();
  const p = typeof addr === "object" && addr ? addr.port : 0;
  console.log("fake engine: some log line before ready");
  console.log(JSON.stringify({ event: "ready", url: `http://127.0.0.1:${p}`, token: localToken }));
});
srv.on("error", (err) => {
  console.error(`fake engine: ${err.message}`);
  process.exit(1);
});
process.on("SIGTERM", () => srv.close(() => process.exit(0)));
// Like the real engine (hub/internal/clientmode stopWithStdin): stdin closed by the parent = stop
// cleanly. Only for a pipe; a terminal never stops it. FAKE_ENGINE_IGNORE_STDIN tests the fallback.
if (!process.stdin.isTTY && !process.env.FAKE_ENGINE_IGNORE_STDIN) {
  process.stdin.on("end", () => {
    console.log("fake engine: stdin closed, stopping");
    process.exit(0);
  });
  process.stdin.resume();
}
