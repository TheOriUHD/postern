/**
 * `electron . --smoke-test --smoke-e2e` — direct mode against a REAL Hub and
 * the REAL bundled engine (scripts/e2e-direct.mjs starts Hub + devmail and
 * sets up an account with a mailbox first). Environment:
 *   POSTERN_E2E_HUB        Hub URL
 *   POSTERN_E2E_EMAIL      Hub account
 *   POSTERN_E2E_PASSWORD   its password
 *   POSTERN_E2E_EDGE       (optional) the gateway headers the Hub hands out (JSON): must be stored and passed to the engine
 *   POSTERN_E2E_ENGINE_BIN (optional) another hub binary as the engine
 * Signs in through the Hub's real /app-login page (filling in its login form
 * and consent), starts `hub engine`, loads the web app from it and waits until
 * mail shows up in the inbox. Prints "E2E OK {…}" / "E2E FAIL …".
 */
import { app, net, type WebContents } from "electron";
import { directModeAvailable, engineLogFile, setEngineCommand } from "./engine";
import { connectToHub, currentEngine, stopDirectEngine } from "./hub-session";
import { state } from "./state";
import { loadEdgeHeaders, useTestCipher } from "./token-store";
import fs from "node:fs";
import path from "node:path";

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

function assert(cond: unknown, msg: string): asserts cond {
  if (!cond) throw new Error(msg);
}

async function evalIn<T>(wc: WebContents, js: string, gesture = false): Promise<T | null> {
  if (wc.isDestroyed()) return null;
  try {
    return (await wc.executeJavaScript(js, gesture)) as T;
  } catch {
    return null;
  }
}

/** Drives the Hub's sign-in page in the sign-in window: login form, then consent. */
async function driveSignIn(email: string, password: string, report: Record<string, unknown>): Promise<void> {
  const steps: string[] = [];
  report.signInSteps = steps;
  const deadline = Date.now() + 90_000;
  let loggedIn = false;
  while (Date.now() < deadline) {
    const win = state.signInWindow;
    if (!win || win.isDestroyed()) {
      if (steps.length) return; // closed after the redirect
      await sleep(200);
      continue;
    }
    const wc = win.webContents;
    if (wc.isLoading()) {
      await sleep(150);
      continue;
    }
    const page = await evalIn<{ path: string; login: boolean; allow: boolean; error: string | null }>(
      wc,
      `({ path: location.pathname,
          login: !!document.querySelector('#li-email') && !!document.querySelector('#li-pass'),
          allow: [...document.querySelectorAll('button')].some((b) => /Allow and open the app/.test(b.textContent || '')),
          error: (document.querySelector('.error-text') || {}).textContent || null })`,
    );
    if (!page) {
      await sleep(200);
      continue;
    }
    if (page.error) throw new Error(`sign-in page error: ${page.error}`);
    if (page.login && !loggedIn) {
      steps.push(`login form at ${page.path}`);
      loggedIn = true;
      await evalIn(
        wc,
        `(() => {
          const set = (el, v) => {
            Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(el, v);
            el.dispatchEvent(new Event('input', { bubbles: true }));
          };
          set(document.querySelector('#li-email'), ${JSON.stringify(email)});
          set(document.querySelector('#li-pass'), ${JSON.stringify(password)});
          document.querySelector('#li-pass').form.requestSubmit();
          return 1;
        })()`,
      );
      await sleep(500);
      continue;
    }
    if (page.allow) {
      steps.push(`consent at ${page.path}`);
      await evalIn(wc, `[...document.querySelectorAll('button')].find((b) => /Allow and open the app/.test(b.textContent || '')).click(); 1`, true);
      return;
    }
    await sleep(250);
  }
  throw new Error("timed out on the Hub's sign-in page");
}

export async function runE2eSmoke(): Promise<void> {
  const report: Record<string, unknown> = { electron: process.versions.electron };
  const timer = setTimeout(() => {
    console.error("E2E FAIL timeout " + JSON.stringify(report));
    app.exit(1);
  }, 240_000);
  try {
    useTestCipher();
    const hubUrl = process.env.POSTERN_E2E_HUB ?? "";
    const email = process.env.POSTERN_E2E_EMAIL ?? "";
    const password = process.env.POSTERN_E2E_PASSWORD ?? "";
    assert(hubUrl && email && password, "set POSTERN_E2E_HUB, POSTERN_E2E_EMAIL and POSTERN_E2E_PASSWORD");
    const engineBin = process.env.POSTERN_E2E_ENGINE_BIN;
    if (engineBin) setEngineCommand({ cmd: engineBin, args: [] });
    assert(directModeAvailable(), "no bundled engine: run `pnpm --filter @postern/desktop bundle-hub` first");

    const [res] = await Promise.all([connectToHub(hubUrl, true, "direct"), driveSignIn(email, password, report)]);
    assert(res.ok, `connect: ${JSON.stringify(res)}`);
    const engine = currentEngine();
    assert(engine?.running && state.appOrigin, "engine not running");
    report.engine = { origin: state.appOrigin, args: engine.lastArgs.filter((a, i, all) => all[i - 1] !== "--data-dir") };
    const expectEdge = process.env.POSTERN_E2E_EDGE;
    if (expectEdge) {
      // The Hub handed out its Access service-token headers: stored with the token, given to the engine.
      const expected = JSON.parse(expectEdge) as Record<string, string>;
      const stored = loadEdgeHeaders(hubUrl);
      assert(JSON.stringify(stored) === JSON.stringify(expected), `stored gateway headers ${JSON.stringify(stored && Object.keys(stored))}`);
      assert(engine.hasEdgeHeaders, "the engine didn't get the gateway headers");
      assert(!Object.values(expected).some((v) => engine.lastArgs.some((a) => a.includes(v))), "gateway headers on the engine's argv");
      report.edge = { stored: Object.keys(stored ?? {}), engine: engine.hasEdgeHeaders };
    }

    // How the windows' session got signed in: quietly (the probe answers), or through the sign-in address.
    try {
      const probe = await net.fetch(`${state.appOrigin}/api/v1/auth/session`, { credentials: "include", cache: "no-store" });
      report.sessionProbe = probe.status;
    } catch (err) {
      report.sessionProbe = String(err);
    }

    // The engine's own view.
    const info = (await (await net.fetch(`${state.appOrigin}/api/v1/info`, { cache: "no-store" })).json()) as Record<string, unknown>;
    report.info = { mode: info.mode, hubUrl: info.hubUrl, engineVersion: info.engineVersion };
    assert(info.mode === "engine" && info.hubUrl === hubUrl, `engine /info ${JSON.stringify(report.info)}`);

    // The web app from the engine, signed in through the local cookie, showing mail.
    const win = state.primary;
    assert(win, "no main window");
    const wc = win.webContents;
    const deadline = Date.now() + 120_000;
    let seen: { path: string; rows: number; subjects: string[]; bridge: string } | null = null;
    while (Date.now() < deadline) {
      seen = await evalIn(
        wc,
        `({ path: location.pathname, rows: document.querySelectorAll('[role="option"].row').length,
            subjects: [...document.querySelectorAll('[role="option"].row')].slice(0, 3).map((r) => (r.textContent || '').trim().slice(0, 80)),
            bridge: typeof window.mailclientDesktop })`,
      );
      if (seen && seen.rows > 0) break;
      await sleep(500);
    }
    report.ui = seen;
    assert(seen && seen.rows > 0, `no mail visible in the engine's web app (${JSON.stringify(seen)})`);
    assert(seen.bridge === "object", "desktop bridge missing on the engine origin");

    // Engine-mode UI: no passkey management, Hub connection indicator.
    await wc.loadURL(`${state.appOrigin}/settings/security`);
    let settings: { passkeys: string | null; indicator: string | null; hub: string | null } | null = null;
    for (let i = 0; i < 40 && !settings?.indicator; i++) {
      await sleep(250);
      settings = await evalIn(
        wc,
        `({ passkeys: [...document.querySelectorAll('.set-row-label')].map((e) => e.textContent).find((t) => /passkeys in the web app/.test(t || '')) || null,
            indicator: (document.querySelector('.set-conn') || {}).textContent || null,
            hub: (document.querySelector('.set-conn') || document.body).getAttribute('data-hub-link') })`,
      );
    }
    report.settings = settings;
    assert(settings?.hub === "connected", `settings should show the Hub as connected (${JSON.stringify(settings)})`);
    assert(settings?.passkeys, "passkey management should point to the web app in engine mode");

    const shots = process.env.POSTERN_E2E_SCREENSHOT_DIR;
    if (shots) {
      fs.mkdirSync(shots, { recursive: true });
      win.setSize(1280, 820);
      win.showInactive();
      await sleep(800);
      fs.writeFileSync(path.join(shots, "engine-security.png"), (await wc.capturePage()).toPNG());
      await wc.loadURL(`${state.appOrigin}/mail/inbox`);
      await sleep(2500);
      fs.writeFileSync(path.join(shots, "engine-inbox.png"), (await wc.capturePage()).toPNG());
      win.hide();
    }

    clearTimeout(timer);
    console.log("E2E OK " + JSON.stringify(report));
    await stopDirectEngine();
    app.exit(0);
  } catch (err) {
    clearTimeout(timer);
    let tail = "";
    try {
      tail = fs.readFileSync(engineLogFile(), "utf8").split("\n").slice(-25).join("\n");
    } catch {
      // no log
    }
    console.error("E2E FAIL " + (err instanceof Error ? err.message : String(err)));
    console.error(JSON.stringify(report));
    if (tail) console.error("engine.log (tail):\n" + tail);
    await stopDirectEngine().catch(() => undefined);
    app.exit(1);
  }
}
