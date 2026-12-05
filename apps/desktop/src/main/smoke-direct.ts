/**
 * Smoke test, direct mode: PKCE sign-in through a fake Hub's /app-login page
 * (intercepting postern://auth), the engine supervisor against
 * scripts/fake-engine.mjs (CLI contract, ready line, local auth URL, crash
 * restart, relaunch with the stored token, signedOut), the navigation
 * policy for the engine origin, including that look-alike and plain-HTTP
 * "Cloudflare Access" pages never load in the sign-in window (the real Access
 * detour is in smoke-gateway.ts).
 */
import { app, net, type BrowserWindow, type WebContents } from "electron";
import { spawn, type ChildProcess } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { signInThroughHub } from "./app-login";
import { hubIdFor, portOf } from "./direct-policy";
import { LOCAL_ORIGIN, type StartupState } from "../shared/ipc";
import { forbiddenWord } from "./copy";
import { engineDataDir, engineLogFile, setEngineCommand, setEngineDefaults } from "./engine";
import { loadConfig, rememberHub } from "./config";
import { connectToHub, currentEngine, openLastHub, removeHub, stopDirectEngine } from "./hub-session";
import { state } from "./state";
import { clearToken, hasToken, saveToken, tokenFile } from "./token-store";
import { closeHubWindows } from "./windows";

const DEVICE_TOKEN = "tok_smoke_device_0123456789";
const ACCESS_HOST = "smoke.cloudflareaccess.com";

type Behavior = "none" | "js" | "redirect" | "deny" | "badState" | "mailFirst";
/** /app-login sends the window to a bogus "Cloudflare Access" page (look-alike host, or plain HTTP). */
type AccessMode = "off" | "lookalike" | "plainHttp";

interface FakeHub {
  url: string;
  behavior: Behavior;
  access: AccessMode;
  appLoginLoads: number;
  exchanges: number;
  badExchanges: number;
  lastQuery: URLSearchParams | null;
  close(): void;
}


function b64url(buf: Buffer): string {
  return buf.toString("base64").replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function fakeHub(): Promise<FakeHub> {
  const info = {
    name: "Smoke Test Hub",
    version: "0.0.0-smoke",
    apiVersion: 1,
    capabilities: ["passkeys", "pairing"],
    setupRequired: false,
    publicUrl: null,
    auth: { password: true, passkeys: false, oidc: null, registration: "invite" },
    webPushPublicKey: null,
    mode: "hub",
  };
  const codes = new Map<string, string>(); // code → challenge
  const hub: FakeHub = {
    url: "",
    behavior: "js",
    access: "off",
    appLoginLoads: 0,
    exchanges: 0,
    badExchanges: 0,
    lastQuery: null,
    close: () => {},
  };
  const srv = http.createServer((req, res) => {
    const u = new URL(req.url ?? "/", "http://localhost");
    if ((hub.access === "lookalike" || hub.access === "plainHttp") && u.pathname === "/app-login") {
      hub.appLoginLoads++;
      const bogus = hub.access === "lookalike" ? `https://${ACCESS_HOST}.evil.example` : `http://${ACCESS_HOST}`;
      res.writeHead(302, { Location: `${bogus}/cdn-cgi/access/login/127.0.0.1?redirect_url=%2Fapp-login` });
      res.end();
      return;
    }
    if (u.pathname === "/api/v1/info") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify(info));
      return;
    }
    if (u.pathname === "/app-login") {
      hub.appLoginLoads++;
      const q = u.searchParams;
      hub.lastQuery = q;
      const valid =
        q.get("redirect_uri") === "postern://auth" &&
        q.get("client") === "desktop" &&
        q.get("code_challenge_method") === "S256" &&
        /^[A-Za-z0-9_-]{43}$/.test(q.get("code_challenge") ?? "") &&
        !!q.get("state") &&
        !!q.get("device_name");
      if (!valid) {
        res.writeHead(400, { "Content-Type": "text/plain" });
        res.end("bad app-login request");
        return;
      }
      const code = `code_${hub.appLoginLoads}_${Math.random().toString(36).slice(2)}`;
      codes.set(code, q.get("code_challenge")!);
      const state = hub.behavior === "badState" ? "not-the-state" : q.get("state")!;
      const target =
        hub.behavior === "deny"
          ? `postern://auth?error=access_denied&state=${encodeURIComponent(state)}`
          : `postern://auth?code=${encodeURIComponent(code)}&state=${encodeURIComponent(state)}`;
      if (hub.behavior === "redirect") {
        res.writeHead(302, { Location: target });
        res.end();
        return;
      }
      let script = "";
      if (hub.behavior === "mailFirst") {
        // Like the web app after a first-run setup: lands in the mailbox, not on the consent page.
        hub.behavior = "js";
        script = `history.pushState(null, "", "/mail/inbox");`;
      } else if (hub.behavior !== "none") {
        script = `setTimeout(() => { location.href = ${JSON.stringify(target)}; }, 50);`;
      }
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
      res.end(`<!doctype html><title>Sign in</title><h1>Fake Hub sign-in</h1><script>${script}</script>`);
      return;
    }
    if (u.pathname === "/api/v1/auth/app-token" && req.method === "POST") {
      let body = "";
      req.on("data", (c) => (body += c));
      req.on("end", () => {
        let ok = false;
        try {
          const { code, codeVerifier } = JSON.parse(body) as { code: string; codeVerifier: string };
          const challenge = codes.get(code);
          codes.delete(code);
          ok = !!challenge && req.headers["x-mc-client"] === "desktop" && b64url(createHash("sha256").update(codeVerifier).digest()) === challenge;
        } catch {
          ok = false;
        }
        if (!ok) {
          hub.badExchanges++;
          res.writeHead(400, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ error: { code: "invalid_request", message: "This sign-in code is invalid or has expired." } }));
          return;
        }
        hub.exchanges++;
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            user: { id: "usr_1", email: "ada@example.com", name: "Ada", role: "admin", totpEnabled: false, passkeyCount: 0, createdAt: new Date().toISOString() },
            device: { id: "dev_1", name: "Postern", client: "desktop", platform: "macOS", createdAt: new Date().toISOString(), lastSeenAt: new Date().toISOString(), current: true, pushEnabled: false },
            token: DEVICE_TOKEN,
          }),
        );
      });
      return;
    }
    if (u.pathname === "/api/v1/auth/logout") {
      res.writeHead(204);
      res.end();
      return;
    }
    res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
    res.end("<!doctype html><title>Fake Hub</title><h1>Fake Hub</h1>");
  });
  return new Promise((resolve) => {
    srv.listen(0, "127.0.0.1", () => {
      const addr = srv.address();
      const port = typeof addr === "object" && addr ? addr.port : 0;
      hub.url = `http://127.0.0.1:${port}`;
      hub.close = () => srv.close();
      resolve(hub);
    });
  });
}

function assert(cond: unknown, msg: string): asserts cond {
  if (!cond) throw new Error(msg);
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

async function until(cond: () => boolean | Promise<boolean>, what: string, timeoutMs = 10_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      if (await cond()) return;
    } catch {
      // not yet
    }
    await sleep(50);
  }
  throw new Error(`timed out waiting for ${what}`);
}

async function pageText(wc: WebContents, selector: string): Promise<string | null> {
  if (wc.isDestroyed() || wc.isLoading()) return null;
  return (await wc.executeJavaScript(`(document.querySelector(${JSON.stringify(selector)}) || {}).textContent || null`)) as string | null;
}

async function engineState(): Promise<Record<string, unknown>> {
  const url = state.appOrigin;
  assert(url, "no engine origin");
  const res = await net.fetch(`${url}/__state`, { cache: "no-store" });
  return (await res.json()) as Record<string, unknown>;
}

async function post(url: string): Promise<void> {
  await net.fetch(url, { method: "POST", cache: "no-store" }).catch(() => undefined);
}

export async function runDirectSmoke(report: Record<string, unknown>, smokeExternal: string[]): Promise<void> {
  setEngineCommand({
    cmd: process.execPath,
    args: [path.join(app.getAppPath(), "scripts", "fake-engine.mjs")],
    env: { ELECTRON_RUN_AS_NODE: "1", FAKE_ENGINE_EXPECT_TOKEN: DEVICE_TOKEN },
  });
  setEngineDefaults({ backoffBaseMs: 150, readyTimeoutMs: 15_000 });
  const hub = await fakeHub();
  const out: Record<string, unknown> = {};
  report.direct = out;
  try {
    // a. Closing the sign-in window cancels.
    hub.behavior = "none";
    const cancelled = connectToHub(hub.url, true, "direct");
    await until(() => !!state.signInWindow && hub.appLoginLoads === 1 && !state.signInWindow.webContents.isLoading(), "sign-in window");
    const signInBridge = await state.signInWindow!.webContents.executeJavaScript(`typeof window.mailclientDesktop + "/" + typeof window.mcLocal`);
    assert(signInBridge === "undefined/undefined", `sign-in window must not get a bridge (${signInBridge})`);
    state.signInWindow!.close();
    const c = await cancelled;
    assert(!c.ok && c.code === "sign_in_cancelled", `closing the sign-in window: ${JSON.stringify(c)}`);
    // b. "Cancel" on the Hub's consent page (error=access_denied).
    hub.behavior = "deny";
    const denied = await connectToHub(hub.url, true, "direct");
    assert(!denied.ok && denied.code === "sign_in_cancelled", `access_denied: ${JSON.stringify(denied)}`);
    // c. A redirect with someone else's state is refused (and never exchanged).
    hub.behavior = "badState";
    const bad = await connectToHub(hub.url, true, "direct");
    assert(!bad.ok && bad.code === "sign_in_failed", `state mismatch: ${JSON.stringify(bad)}`);
    const exchanged = () => ({ ok: hub.exchanges, bad: hub.badExchanges });
    assert(exchanged().ok === 0 && exchanged().bad === 0, "no code may be exchanged before a valid redirect");
    out.signInErrors = { cancelled: c.ok ? "ok?!" : c.code, denied: denied.ok ? "ok?!" : denied.code, badState: bad.ok ? "ok?!" : bad.code };

    // d. Sign in (resuming app-login after the web app went to /mail), exchange, spawn, load.
    hub.behavior = "mailFirst";
    const loadsBefore = hub.appLoginLoads;
    const good = await connectToHub(hub.url, true, "direct");
    assert(good.ok, `direct connect: ${JSON.stringify(good)}`);
    assert(hub.appLoginLoads - loadsBefore === 2, `app-login should resume once (loads ${hub.appLoginLoads - loadsBefore})`);
    assert(exchanged().ok === 1 && exchanged().bad === 0, `PKCE exchange ${JSON.stringify(exchanged())}`);
    assert(hub.lastQuery?.get("device_name")?.startsWith("Postern on "), "device_name");
    assert(state.mode === "direct" && state.hubUrl === hub.url, `state ${state.mode} ${state.hubUrl}`);
    assert(state.appOrigin?.startsWith("http://127.0.0.1:"), `engine origin ${state.appOrigin}`);
    assert(!state.signInWindow, "sign-in window still open");
    assert(!state.connectWindow, "connect window still open");
    const win = state.primary;
    assert(win, "no primary window");
    await until(async () => (await pageText(win.webContents, "#engine")) === "Fake Engine", "engine page in the main window");
    const eng = await engineState();
    const argv = eng.argv as string[];
    const expectDir = engineDataDir(hub.url);
    assert(argv[0] === "engine" && argv[argv.indexOf("--hub") + 1] === hub.url, `engine argv ${argv.join(" ")}`);
    assert(argv[argv.indexOf("--data-dir") + 1] === expectDir && expectDir.endsWith(path.join("engine", hubIdFor(hub.url))), `data dir ${argv.join(" ")}`);
    assert(argv[argv.indexOf("--listen") + 1] === "127.0.0.1:0", `first start listens on :0 (${argv.join(" ")})`);
    assert(eng.hubToken === DEVICE_TOKEN, "POSTERN_HUB_TOKEN not passed to the engine");
    assert(eng.authed === true && eng.localAuthUses === 1, `local auth (${JSON.stringify(eng)})`);
    const bridge = (await win.webContents.executeJavaScript(
      `(async () => ({ type: typeof window.mailclientDesktop, hub: await window.mailclientDesktop.getHubUrl(), local: typeof window.mcLocal }))()`,
    )) as { type: string; hub: string; local: string };
    assert(bridge.type === "object" && bridge.hub === hub.url && bridge.local === "undefined", `bridge on the engine origin ${JSON.stringify(bridge)}`);
    const stored = fs.readFileSync(tokenFile(), "utf8");
    assert(stored.includes(hub.url) && !stored.includes(DEVICE_TOKEN), "token must be stored, encrypted");
    out.connected = { engine: state.appOrigin, dataDir: path.relative(app.getPath("userData"), expectDir), bridge: bridge.type };

    // e. The main window may only show the engine origin: the Hub itself opens in the browser.
    await win.webContents.executeJavaScript(`location.href = ${JSON.stringify(`${hub.url}/settings/security`)}; 1`);
    await sleep(500);
    assert(win.webContents.getURL().startsWith(state.appOrigin!), `navigated away to ${win.webContents.getURL()}`);
    assert(smokeExternal.includes(`${hub.url}/settings/security`), "Hub link did not go to the browser");

    // f. Crash → restart with backoff on the same port. The window is where it was and is left
    //    exactly as it is (K-008): same page, not reloaded, never sent back to the Inbox.
    const origin = state.appOrigin!;
    const sup = currentEngine();
    assert(sup, "no engine supervisor");
    const pid = sup.pid;
    await win.webContents.loadURL(`${origin}/mail/inbox/thread-42`);
    await win.webContents.executeJavaScript(`window.__draft = "half-written reply"; 1`);
    await post(`${origin}/__crash`);
    await until(() => state.appStatus === "restarting", "the restarting state after a crash");
    // The window says so itself, in a strip the shell draws (the page did not ask to do it).
    const strip = (await win.webContents.executeJavaScript(`(document.getElementById("postern-shell-status") || {}).textContent || null`)) as string | null;
    assert(strip === "Postern is restarting…", `restarting strip: ${strip}`);
    await until(() => sup.restarts === 1 && sup.running && state.appStatus === "ok", "engine restart", 15_000);
    assert(sup.pid !== pid, "engine pid unchanged after a crash");
    assert(state.appOrigin === origin, `origin changed after restart: ${state.appOrigin} vs ${origin}`);
    const kept = (await win.webContents.executeJavaScript(`({ url: location.href, draft: window.__draft, start: document.querySelector('#start').textContent })`)) as {
      url: string;
      draft: string;
      start: string;
    };
    assert(kept.url === `${origin}/mail/inbox/thread-42` && kept.draft === "half-written reply" && kept.start === "1", `window touched by a restart: ${JSON.stringify(kept)}`);
    assert((await win.webContents.executeJavaScript(`!document.getElementById("postern-shell-status")`)) === true, "the restarting strip stayed after the restart");
    const eng2 = await engineState();
    assert((eng2.argv as string[]).includes(`127.0.0.1:${portOf(origin)}`), "restart should reuse the port");
    assert(eng2.authed === true && eng2.starts === 2, `session lost by a restart (${JSON.stringify(eng2)})`);
    assert(eng2.localAuthUses === 0, "the one-time sign-in address was used although the session was still valid");
    out.crashRestart = { restarts: sup.restarts, samePort: true, window: "left alone" };

    // f2. The same, but the session did not survive: the window is reloaded where it was, signed in again.
    await post(`${origin}/__forget`);
    await until(() => sup.restarts === 2 && sup.running && state.appStatus === "ok", "engine restart after losing the session", 15_000);
    await until(async () => (await pageText(win.webContents, "#start")) === "3", "main window reloaded on the restarted engine");
    assert(win.webContents.getURL() === `${origin}/mail/inbox/thread-42`, `reloaded somewhere else: ${win.webContents.getURL()}`);
    assert((await engineState()).authed === true, "not signed in again after the session was lost");
    out.sessionLost = { reloadedAt: new URL(win.webContents.getURL()).pathname };

    // f3. It doesn't come back: after the last attempt every window says so in plain words, with a way forward.
    setEngineCommand({
      cmd: process.execPath,
      args: [path.join(app.getAppPath(), "scripts", "fake-engine.mjs")],
      env: { ELECTRON_RUN_AS_NODE: "1", FAKE_ENGINE_EXPECT_TOKEN: DEVICE_TOKEN, FAKE_ENGINE_FAIL: `cannot reach the Hub at ${hub.url} (the first start needs it): dial tcp: lookup hub: no such host` },
    });
    await post(`${origin}/__crash`);
    await until(() => state.appStatus === "stopped" && win.webContents.getURL().startsWith(`${LOCAL_ORIGIN}/offline.html`) && !win.webContents.isLoading(), "the stopped page", 30_000);
    const stopped = (await win.webContents.executeJavaScript(
      `({ title: document.querySelector('#title').textContent, text: document.body.innerText, raw: document.querySelector('#raw pre').textContent,
          logs: !document.querySelector('#logs').hidden, retry: !document.querySelector('#retry').hidden, host: document.querySelector('#host').hidden })`,
    )) as { title: string; text: string; raw: string; logs: boolean; retry: boolean; host: boolean };
    assert(stopped.title === "Postern couldn't reach Smoke Test Hub", `stopped page title: ${stopped.title}`);
    assert(!forbiddenWord(stopped.text) && !/127\.0\.0\.1|\{"/.test(stopped.text.replace(stopped.raw, "")), `stopped page text: ${stopped.text}`);
    assert(stopped.raw.includes("no such host") && stopped.raw.includes("WARN hub unreachable"), `details: ${stopped.raw}`);
    assert(stopped.logs && stopped.retry && stopped.host, `stopped page controls ${JSON.stringify(stopped)}`);
    // "Try again" with the cause gone: back where the window was.
    setEngineCommand({
      cmd: process.execPath,
      args: [path.join(app.getAppPath(), "scripts", "fake-engine.mjs")],
      env: { ELECTRON_RUN_AS_NODE: "1", FAKE_ENGINE_EXPECT_TOKEN: DEVICE_TOKEN },
    });
    await win.webContents.executeJavaScript(`document.querySelector('#retry').click(); 1`);
    await until(async () => state.appStatus === "ok" && win.webContents.getURL() === `${origin}/mail/inbox/thread-42` && (await pageText(win.webContents, "#engine")) === "Fake Engine", "back after Try again", 20_000);
    out.gaveUp = { title: stopped.title, retried: "back where it was" };

    // g. Next launch: the main window opens on the starting page at once, and the stored token
    //    starts the engine without signing in.
    //    Stopping closes the engine's stdin, and the engine ends by itself (no signal needed).
    const engineProc = currentEngine();
    const stoppedPid = engineProc?.pid;
    const stopStarted = Date.now();
    await stopDirectEngine();
    const stopMs = Date.now() - stopStarted;
    await new Promise((r) => setTimeout(r, 300)); // the log is written asynchronously
    const log = fs.readFileSync(engineLogFile(), "utf8");
    assert(stoppedPid !== undefined && log.includes("fake engine: stdin closed, stopping") && /engine exited code=0 signal=null/.test(log.slice(log.lastIndexOf("stdin closed"))), `the engine wasn't stopped by closing its stdin (${stopMs} ms)`);
    out.stopByStdin = { ms: stopMs };
    closeHubWindows();
    state.appOrigin = null;
    state.mode = null;
    const exchanges = hub.exchanges;
    const launch = openLastHub();
    assert(!!state.primary && !!state.startup && state.startup.phase === "starting", "no main window with the starting page at launch");
    assert(!state.connectWindow, "the connect screen must not show while the app is starting");
    await launch;
    assert(state.mode === "direct" && state.appOrigin === origin, `relaunch: ${state.mode} ${state.appOrigin}`);
    assert(hub.exchanges === exchanges, "relaunch must not sign in again");
    await until(async () => !!state.primary && (await pageText(state.primary.webContents, "#engine")) === "Fake Engine", "main window after relaunch");
    assert(!state.startup, "still marked as starting after the app loaded");
    out.relaunch = { origin: state.appOrigin, startingPage: true };

    // g1. A mail process of an earlier run still holds the remembered port (the app was killed):
    //     never killed by Postern; while it stays, the launch says so instead of starting a
    //     second process on the same data; once its stdin closes it goes, and the port is reused.
    await stopDirectEngine();
    closeHubWindows();
    state.appOrigin = null;
    state.mode = null;
    const leftoverPort = portOf(origin);
    const leftoverDir = path.join(app.getPath("temp"), `postern-leftover-${process.pid}`);
    const startLeftover = async (): Promise<ChildProcess> => {
      const p = spawn(process.execPath, [path.join(app.getAppPath(), "scripts", "fake-engine.mjs"), "engine", "--hub", hub.url, "--data-dir", leftoverDir, "--listen", `127.0.0.1:${leftoverPort}`], {
        env: { ...process.env, ELECTRON_RUN_AS_NODE: "1", POSTERN_HUB_TOKEN: DEVICE_TOKEN },
        stdio: ["pipe", "pipe", "pipe"],
      });
      let ready = false;
      p.stdout!.on("data", (b: Buffer) => {
        if (b.toString().includes('"event":"ready"')) ready = true;
      });
      await until(() => ready, "leftover process ready");
      return p;
    };
    let leftover = await startLeftover();
    await openLastHub();
    const refused = state.startup as StartupState | null;
    assert(refused?.phase === "failed" && /Another copy of Postern/.test(refused.detail), `a leftover process must be reported: ${JSON.stringify(refused)}`);
    assert(leftover.exitCode === null && leftover.signalCode === null, "Postern must never kill a process it didn't start in this run");
    assert(!currentEngine(), "a second mail process was started next to the leftover one");
    leftover.stdin!.end();
    await until(() => leftover.exitCode !== null, "leftover stops when its stdin closes");
    // The same while launching: the leftover goes away during the wait, and the remembered port is reused.
    leftover = await startLeftover();
    const relaunch2 = openLastHub();
    setTimeout(() => leftover.stdin!.end(), 800);
    await relaunch2;
    assert(state.mode === "direct" && state.appOrigin === origin, `after the leftover went: ${state.appOrigin} (want ${origin})`);
    fs.rmSync(leftoverDir, { recursive: true, force: true });
    out.leftoverProcess = { reported: true, killed: false, portReused: true };

    // g1b. Removing another Hub from the list deletes its folder only: a symbolic link there is
    //      removed, never followed; the Hub in use can't be removed.
    const other = "https://other.example.test";
    const outside = path.join(app.getPath("temp"), `postern-outside-${process.pid}`);
    fs.mkdirSync(outside, { recursive: true });
    fs.writeFileSync(path.join(outside, "keep.txt"), "not Postern's");
    fs.mkdirSync(path.dirname(engineDataDir(other)), { recursive: true });
    let linked = true;
    try {
      fs.symlinkSync(outside, engineDataDir(other), process.platform === "win32" ? "junction" : "dir");
    } catch {
      linked = false; // no right to make links here (some Windows setups): the plain folder case only
      fs.mkdirSync(engineDataDir(other), { recursive: true });
    }
    rememberHub(other, "Other Hub", "direct");
    assert(await removeHub(other, false), "removing a listed Hub");
    assert(fs.existsSync(path.join(outside, "keep.txt")), "removing a Hub followed a symbolic link out of the app's data");
    assert(!fs.existsSync(engineDataDir(other)), `the ${linked ? "link" : "folder"} itself should be gone`);
    assert(!loadConfig().recentHubs.some((h) => h.url === other), "still listed");
    assert(!(await removeHub(hub.url, false)) && fs.existsSync(engineDataDir(hub.url)), "the Hub in use must not be removed");
    assert(!(await removeHub("https://not-listed.example.test", false)), "a Hub that isn't listed can't be removed");
    fs.rmSync(outside, { recursive: true, force: true });
    out.removeHub = { symlinkFollowed: linked ? false : "not tried", inUseRefused: true };

    // g2. A launch that fails says why on the starting page, in plain words, and "Try again" works.
    await stopDirectEngine();
    closeHubWindows();
    state.appOrigin = null;
    state.mode = null;
    setEngineCommand({
      cmd: process.execPath,
      args: [path.join(app.getAppPath(), "scripts", "fake-engine.mjs")],
      env: { ELECTRON_RUN_AS_NODE: "1", FAKE_ENGINE_EXPECT_TOKEN: DEVICE_TOKEN, FAKE_ENGINE_FAIL: "open /data/mail.db: no space left on device" },
    });
    await openLastHub();
    const shell = state.primary as BrowserWindow | null;
    const startup = state.startup as StartupState | null; // (narrowed to null by an earlier assert)
    assert(shell && startup?.phase === "failed" && !state.connectWindow, `failed launch must stay in the main window (${JSON.stringify(startup)})`);
    await until(async () => (await pageText(shell.webContents, "#title")) === "This computer's disk is full", "the failure on the starting page");
    const failedText = (await shell.webContents.executeJavaScript(`document.querySelector('#failed').innerText`)) as string;
    assert(!forbiddenWord(failedText), `starting page says "${forbiddenWord(failedText)}"`);
    setEngineCommand({
      cmd: process.execPath,
      args: [path.join(app.getAppPath(), "scripts", "fake-engine.mjs")],
      env: { ELECTRON_RUN_AS_NODE: "1", FAKE_ENGINE_EXPECT_TOKEN: DEVICE_TOKEN },
    });
    await shell.webContents.executeJavaScript(`document.querySelector('#retry').click(); 1`);
    await until(async () => state.appOrigin === origin && (await pageText(shell.webContents, "#engine")) === "Fake Engine", "the app after Try again on the starting page", 20_000);
    assert(state.primary === shell, "Try again must reuse the main window");
    out.failedLaunch = { title: "This computer's disk is full", retried: "loaded" };

    // h. A server-side 302 to postern://auth is intercepted too (will-redirect).
    hub.behavior = "redirect";
    const viaRedirect = await signInThroughHub(hub.url, "Smoke Test Hub", null);
    assert(viaRedirect.ok && viaRedirect.token === DEVICE_TOKEN, `302 redirect sign-in: ${JSON.stringify(viaRedirect)}`);

    // i. signedOut (revoked device): token cleared, back to the connect screen with a notice.
    await post(`${state.appOrigin}/__signout`);
    await until(() => !!state.connectWindow && state.hubWindows.size === 0 && !state.appOrigin, "connect screen after signedOut");
    const cw = state.connectWindow!.webContents;
    await until(async () => ((await pageText(cw, "#status-title")) ?? "").startsWith("You were signed out"), "signed-out notice");
    const prefilled = await cw.executeJavaScript(`document.querySelector('#hub-url').value`);
    assert(prefilled === hub.url, `connect screen prefill ${prefilled}`);
    assert(!hasToken(hub.url), "token not cleared after signedOut");
    assert(!currentEngine(), "engine still referenced after signedOut");
    out.signedOut = { notice: await pageText(cw, "#status-title"), prefill: prefilled };

    // j. A token the Hub no longer accepts at start-up → sign in again automatically.
    saveToken(hub.url, "tok_revoked");
    hub.behavior = "js";
    const again = await connectToHub(hub.url, true, "direct");
    assert(again.ok, `re-sign-in after a revoked token: ${JSON.stringify(again)}`);
    assert(state.mode === "direct" && currentEngine()?.running, "engine not running after re-sign-in");
    await until(async () => !!state.primary && (await pageText(state.primary.webContents, "#engine")) === "Fake Engine", "engine page after re-sign-in");
    out.revokedAtStart = "signed in again";

    // k. The sign-in window only takes https://<team>.cloudflareaccess.com: look-alike hosts and
    //    plain HTTP "Access" pages open in the browser instead, and nothing is exchanged.
    await stopDirectEngine();
    closeHubWindows();
    state.appOrigin = null;
    state.mode = null;
    try {
      const exchangesBefore = hub.exchanges;
      for (const mode of ["lookalike", "plainHttp"] as const) {
        hub.access = mode;
        const bogus = `${mode === "lookalike" ? `https://${ACCESS_HOST}.evil.example` : `http://${ACCESS_HOST}`}/cdn-cgi/access/login/127.0.0.1?redirect_url=%2Fapp-login`;
        clearToken(hub.url);
        const pending = connectToHub(hub.url, true, "direct");
        await until(() => smokeExternal.includes(bogus), `${mode} Access page handed to the browser`);
        const win = state.signInWindow as BrowserWindow | null; // (narrowed by an earlier assert)
        assert(win && !win.webContents.getURL().includes(ACCESS_HOST), `${mode}: sign-in window at ${win?.webContents.getURL()}`);
        win.close();
        const r = await pending;
        assert(!r.ok && r.code === "sign_in_cancelled", `${mode}: ${JSON.stringify(r)}`);
      }
      assert(hub.exchanges === exchangesBefore, "no code may be exchanged after a bogus Access page");
      out.accessLookalikes = "blocked";
    } finally {
      hub.access = "off";
    }
  } finally {
    await stopDirectEngine();
    setEngineCommand(null);
    hub.close();
  }
}
