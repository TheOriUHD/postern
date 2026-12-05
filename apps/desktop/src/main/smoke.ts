/**
 * `electron . --smoke-test [--screenshot=path.png]`
 *
 * Launches the app with a throwaway profile, checks the connect screen, runs
 * a fake Hub on 127.0.0.1, connects to it "through your Hub" and exercises
 * the desktop bridge and the navigation policy, then direct mode against the
 * fake Hub and a fake engine (smoke-direct.ts), and a Hub behind emulated
 * Cloudflare Access (smoke-gateway.ts). Prints "SMOKE OK" and exits 0, or
 * "SMOKE FAIL".
 */
import { app, Menu, nativeTheme, type BrowserWindow, type WebContents } from "electron";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { Channels, DESKTOP_COMMANDS } from "../shared/ipc";
import { closeFind, findOpen, openFind } from "./find";
import { forbiddenWord } from "./copy";
import { checkHub } from "./hub-check";
import { embeddedHubAvailable, embeddedHubRunning, stopEmbeddedHub } from "./embedded-hub";
import { connectToEmbeddedHub, useHub } from "./hub-session";
import { ACCELERATORS } from "./menu";
import { deliverMailto, sendCommand } from "./routing";
import { runDirectSmoke } from "./smoke-direct";
import { runGatewaySmoke } from "./smoke-gateway";
import { state } from "./state";
import { useTestCipher } from "./token-store";
import { updaterLoads } from "./updater";
import { offlineUrl, openConnectWindow, openOptionsWindow, restartingUrl, setStartup, startingUrl } from "./windows";

/** The protocol's DesktopBridge plus the shell's additions (shared/ipc.ts DesktopShellBridge). */
const EXPECTED_BRIDGE = [
  "changeHub",
  "getAppStatus",
  "getHubUrl",
  "isDefaultMailApp",
  "isFocused",
  "notify",
  "onAppStatus",
  "onCommand",
  "onFocusChange",
  "onMailto",
  "onNotificationClick",
  "onResume",
  "openAttachment",
  "openDesktopOptions",
  "openExternal",
  "platform",
  "setBadge",
  "setDefaultMailApp",
  "setMenuCommands",
  "setTheme",
  "version",
];

/** Text of one of the app's own pages, for the "no implementation words" check. */
async function visibleText(wc: WebContents): Promise<string> {
  return (await wc.executeJavaScript(`document.body.innerText`)) as string;
}

function loaded(wc: WebContents): Promise<void> {
  return new Promise((resolve, reject) => {
    if (!wc.isLoading() && wc.getURL()) return resolve();
    wc.once("did-finish-load", () => resolve());
    wc.once("did-fail-load", (_e, code, desc) => reject(new Error(`load failed ${code} ${desc}`)));
  });
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

function assert(cond: unknown, msg: string): asserts cond {
  if (!cond) throw new Error(msg);
}

function fakeHub(): Promise<{ url: string; close: () => void }> {
  const info = {
    name: "Smoke Test Hub",
    version: "0.0.0-smoke",
    apiVersion: 1,
    capabilities: ["passkeys", "pairing"],
    setupRequired: false,
    publicUrl: null,
    auth: { password: true, passkeys: false, oidc: null, registration: "invite" },
    webPushPublicKey: null,
  };
  const srv = http.createServer((req, res) => {
    if (req.url === "/api/v1/info") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify(info));
      return;
    }
    res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
    res.end("<!doctype html><title>Fake Hub</title><h1>Fake Hub</h1>");
  });
  return new Promise((resolve) => {
    srv.listen(0, "127.0.0.1", () => {
      const addr = srv.address();
      const port = typeof addr === "object" && addr ? addr.port : 0;
      resolve({ url: `http://127.0.0.1:${port}`, close: () => srv.close() });
    });
  });
}

export async function runSmokeTest(screenshot: string | undefined): Promise<void> {
  useTestCipher(); // never touch the user's keychain
  const report: Record<string, unknown> = { electron: process.versions.electron, platform: process.platform };
  const timer = setTimeout(() => {
    console.error("SMOKE FAIL timeout");
    console.error(JSON.stringify(report));
    app.exit(1);
  }, 120_000);
  let hub: { url: string; close: () => void } | null = null;
  try {
    // 1. Connect screen
    const connect: BrowserWindow = openConnectWindow();
    if (screenshot) connect.showInactive();
    await loaded(connect.webContents);
    const page = (await connect.webContents.executeJavaScript(
      `({ form: !!document.querySelector('#connect-form'), input: !!document.querySelector('#hub-url'),
          title: document.querySelector('h1') && document.querySelector('h1').textContent,
          api: typeof window.mcLocal, bridge: typeof window.mailclientDesktop })`,
    )) as Record<string, unknown>;
    report.connectPage = page;
    assert(page.form && page.input, "connect form missing");
    // The developer hint is for development copies only; the page words are the house words.
    const connectText = await visibleText(connect.webContents);
    assert(!forbiddenWord(connectText), `connect screen says "${forbiddenWord(connectText)}"`);
    const devHint = (await connect.webContents.executeJavaScript(`document.querySelector('#dev-hint').hidden`)) as boolean;
    assert(devHint === !state.dev, `developer hint hidden=${devHint} in ${state.dev ? "a development" : "a release"} copy`);
    assert(page.api === "object", "local API not exposed on the connect page");
    assert(page.bridge === "undefined", "Hub bridge must not be exposed on local pages");
    if (screenshot) {
      await sleep(1200);
      const img = await connect.webContents.capturePage();
      fs.mkdirSync(path.dirname(path.resolve(screenshot)), { recursive: true });
      fs.writeFileSync(screenshot, img.toPNG());
      report.screenshot = path.resolve(screenshot);
      // Second capture: the error state for an unreachable Hub.
      await connect.webContents.executeJavaScript(
        `document.querySelector('#hub-url').value = 'hub.invalid'; document.querySelector('#connect').click(); 1`,
      );
      await sleep(2500);
      const errImg = await connect.webContents.capturePage();
      const errFile = screenshot.replace(/\.png$/, "") + "-error.png";
      fs.writeFileSync(errFile, errImg.toPNG());
      report.errorScreenshot = path.resolve(errFile);
    }

    // 2. Hub validation
    hub = await fakeHub();
    const good = await checkHub(hub.url);
    assert(good.ok, `fake Hub rejected: ${JSON.stringify(good)}`);
    const closedPort = await new Promise<number>((resolve) => {
      const s = http.createServer().listen(0, "127.0.0.1", () => {
        const a = s.address();
        s.close(() => resolve(typeof a === "object" && a ? a.port : 1));
      });
    });
    const refused = await checkHub(`http://127.0.0.1:${closedPort}`, 3000);
    assert(!refused.ok && (refused.code === "unreachable" || refused.code === "timeout"), `expected unreachable, got ${JSON.stringify(refused)}`);
    const invalid = await checkHub("not a url");
    assert(!invalid.ok && invalid.code === "invalid_url", "invalid URL accepted");
    report.validation = { good: good.ok, refused: refused.ok ? "ok?!" : refused.code, invalid: invalid.ok ? "ok?!" : invalid.code };

    // 3. Connect and check the bridge
    await useHub(good.url, good.info.name, "remote");
    const win = state.primary;
    assert(win, "primary window not created");
    await loaded(win.webContents);
    // Before the page listens to anything (K-001): three presses of New Message and one mailto: link.
    for (let i = 0; i < 3; i++) win.webContents.send(Channels.command, "compose");
    deliverMailto(win.webContents, "mailto:early@example.com");
    await sleep(150);
    const bridge = (await win.webContents.executeJavaScript(
      `(async () => {
        const b = window.mailclientDesktop;
        if (!b) return null;
        window.__mailto = [];
        b.onMailto((u) => window.__mailto.push(u));
        b.setBadge(3);
        return { keys: Object.keys(b).sort(), version: b.version, platform: b.platform,
                 hubUrl: await b.getHubUrl(), isDefault: await b.isDefaultMailApp(), local: typeof window.mcLocal };
      })()`,
    )) as { keys: string[]; version: string; platform: string; hubUrl: string; isDefault: boolean; local: string } | null;
    report.bridge = bridge;
    assert(bridge, "window.mailclientDesktop missing on the Hub page");
    assert(JSON.stringify(bridge.keys) === JSON.stringify(EXPECTED_BRIDGE), `bridge keys ${bridge.keys.join(",")}`);

    // 3a. K-017: on macOS the window buttons are over the page. The page is told so (data-mc-titlebar),
    //     and a page that doesn't say it leaves room itself (the fake Hub's) gets the shell's drag strip.
    await sleep(150);
    const frame = (await win.webContents.executeJavaScript(
      `({ titlebar: document.documentElement.getAttribute("data-mc-titlebar"), fullscreen: document.documentElement.hasAttribute("data-mc-fullscreen"),
          strip: !!document.getElementById("postern-window-drag"), pad: document.documentElement.style.paddingTop })`,
    )) as { titlebar: string | null; fullscreen: boolean; strip: boolean; pad: string };
    report.titlebar = frame;
    if (process.platform === "darwin") {
      assert(frame.titlebar === "inset" && !frame.fullscreen, `the page wasn't told about the inset title bar: ${JSON.stringify(frame)}`);
      assert(frame.strip && frame.pad === "38px", `a page without its own drag region got no strip: ${JSON.stringify(frame)}`);
    } else {
      assert(frame.titlebar === null && !frame.strip, `system title bar expected: ${JSON.stringify(frame)}`);
    }

    // 3b. What arrived while nobody listened: menu commands are gone for good, the mailto: link waited (K-001).
    const replay = (await win.webContents.executeJavaScript(
      `(async () => {
        const b = window.mailclientDesktop;
        window.__commands = [];
        b.onCommand((c) => window.__commands.push(c));
        await new Promise((r) => setTimeout(r, 100));
        return { commands: window.__commands.slice(), mailto: window.__mailto.slice(), focused: b.isFocused(), status: b.getAppStatus() };
      })()`,
    )) as { commands: string[]; mailto: string[]; focused: unknown; status: string };
    assert(replay.commands.length === 0, `commands pressed while nobody listened were replayed: ${replay.commands.join(",")}`);
    assert(replay.mailto.includes("mailto:early@example.com"), "the mailto: link that arrived early was lost");
    assert(typeof replay.focused === "boolean" && replay.status === "ok", `focus/status ${JSON.stringify(replay)}`);
    // With a listener: Reply / Reply All / Forward arrive as exactly these words.
    for (const c of ["reply", "replyAll", "forward"] as const) {
      assert(DESKTOP_COMMANDS.includes(c), `${c} missing from the command list`);
      assert(sendCommand(c), `${c} not delivered to a live page`);
    }
    await sleep(150);
    const live = (await win.webContents.executeJavaScript(`window.__commands`)) as string[];
    assert(JSON.stringify(live) === JSON.stringify(["reply", "replyAll", "forward"]), `commands delivered ${live.join(",")}`);
    // The menu: ⌘R is Reply (never Reload outside development), and the web app's own items join it.
    const menu = Menu.getApplicationMenu();
    const item = (label: string, name: string) => menu?.items.find((m) => m.label === label)?.submenu?.items.find((m) => m.label === name);
    assert(item("Message", "Reply")?.accelerator === ACCELERATORS.reply && ACCELERATORS.reply === "CmdOrCtrl+R", "Message → Reply must be Cmd/Ctrl+R");
    assert(item("Message", "Reply All")?.accelerator === "CmdOrCtrl+Shift+R" && item("Message", "Forward")?.accelerator === "CmdOrCtrl+Shift+F", "Reply All / Forward accelerators");
    const reload = menu?.items.flatMap((m) => m.submenu?.items ?? []).find((m) => m.role?.toLowerCase() === "reload");
    assert(!reload || (state.dev && reload.accelerator !== "CmdOrCtrl+R"), "Reload must not be in the menu on Cmd/Ctrl+R");
    await win.webContents.executeJavaScript(
      `window.mailclientDesktop.setMenuCommands([
        { id: "thread.archive", label: "Archive", menu: "message", accelerator: "CmdOrCtrl+Shift+E", separatorBefore: true },
        { id: "evil", label: "Steal Reply", menu: "message", accelerator: "CmdOrCtrl+R" },
        { id: "bad id!", label: "x", menu: "message" } ]); 1`,
    );
    await sleep(250);
    const menu2 = Menu.getApplicationMenu();
    const msg = menu2?.items.find((m) => m.label === "Message")?.submenu?.items ?? [];
    const archive = msg.find((m) => m.label === "Archive");
    const steal = msg.find((m) => m.label === "Steal Reply");
    assert(archive?.accelerator === "CmdOrCtrl+Shift+E", "the web app's menu item is missing");
    assert(steal && !steal.accelerator, "a web menu item must not take a fixed shortcut");
    assert(!msg.some((m) => m.label === "x"), "an invalid web menu item was accepted");
    // One banner per mail, however many times it is announced; none of it reaches the system in a test.
    await win.webContents.executeJavaScript(
      `for (let i = 0; i < 2; i++) window.mailclientDesktop.notify({ id: "smoke-1", title: "Hello", body: "World", threadId: "t1", subtitle: "Work" }); 1`,
    );
    await sleep(150);
    assert(state.smokeNative.filter((n) => n === "notify:smoke-1").length === 1, `notifications shown: ${state.smokeNative.join(",")}`);
    // The app's appearance reaches the shell (window colour, the shell's own screens).
    await win.webContents.executeJavaScript(`window.mailclientDesktop.setTheme("dark"); 1`);
    await sleep(100);
    assert(nativeTheme.themeSource === "dark" || !!process.env.POSTERN_THEME, `theme not applied (${nativeTheme.themeSource})`);
    await win.webContents.executeJavaScript(`window.mailclientDesktop.setTheme("system"); 1`);
    report.shell = { replay: "commands dropped, mailto kept", commands: live, menu: "ok", notifications: "one per mail" };
    assert(bridge.version === app.getVersion() && bridge.platform === process.platform, "bridge version/platform");
    assert(bridge.hubUrl === good.url, "getHubUrl");
    assert(bridge.local === "undefined", "local API must not be exposed to the Hub");
    await sleep(200);
    assert(state.unread === 3, "setBadge did not reach the main process");

    // 4. Navigation policy: external links leave the app, mailto stays in-app.
    await win.webContents.executeJavaScript(`window.open('https://example.com/from-window-open'); 1`);
    await win.webContents.executeJavaScript(`location.href = 'https://example.org/navigate-away'; 1`);
    // External schemes need a user gesture in Chromium, like a real click.
    await win.webContents.executeJavaScript(`location.href = 'mailto:ada@example.com?subject=Hi'; 1`, true);
    await sleep(800);
    const after = win.webContents.getURL();
    const mailto = (await win.webContents.executeJavaScript(`window.__mailto`)) as string[];
    report.navigation = { stayedOn: after, external: [...state.smokeExternal], mailto };
    assert(after.startsWith(good.url), `navigated away to ${after}`);
    assert(state.smokeExternal.includes("https://example.com/from-window-open"), "window.open did not go to the browser");
    assert(state.smokeExternal.includes("https://example.org/navigate-away"), "navigation did not go to the browser");
    assert(mailto.includes("mailto:ada@example.com?subject=Hi"), "mailto: not delivered in-app");
    assert(state.hubWindows.size === 1, "external window.open must not create a window");

    // 4a. Downloads go straight to the Downloads folder (no save panel), never over an existing file;
    //     "open attachment" opens documents and only reveals programs and scripts (K-005).
    const downloadsDir = app.getPath("downloads");
    await win.webContents.executeJavaScript(
      `(() => { window.__blob = URL.createObjectURL(new Blob(["hello"], { type: "text/plain" }));
         for (let i = 0; i < 2; i++) { const a = document.createElement("a"); a.href = window.__blob; a.download = "note.txt"; document.body.appendChild(a); a.click(); }
         return 1; })()`,
      true,
    );
    for (let i = 0; i < 60 && state.smokeNative.filter((n) => n.startsWith("downloaded:")).length < 2; i++) await sleep(100);
    const saved = fs.existsSync(downloadsDir) ? fs.readdirSync(downloadsDir).sort() : [];
    assert(JSON.stringify(saved) === JSON.stringify(["note (2).txt", "note.txt"]), `downloads folder: ${saved.join(", ")} (${state.smokeNative.join(", ")})`);
    assert(fs.readFileSync(path.join(downloadsDir, "note.txt"), "utf8") === "hello", "downloaded file content");
    const opened = (await win.webContents.executeJavaScript(
      `(async () => [await window.mailclientDesktop.openAttachment(window.__blob, "report.txt"),
                     await window.mailclientDesktop.openAttachment(window.__blob, "run.command"),
                     await window.mailclientDesktop.openAttachment("https://example.com/x.pdf")])()`,
    )) as { ok: boolean }[];
    assert(opened[0]?.ok && opened[1]?.ok && opened[2]?.ok === false, `openAttachment ${JSON.stringify(opened)}`);
    const openedFile = state.smokeNative.find((n) => n.startsWith("open:") && n.endsWith("report.txt"))?.slice(5);
    assert(openedFile && fs.readFileSync(openedFile, "utf8") === "hello" && !openedFile.startsWith(downloadsDir), `opened attachment: ${openedFile}`);
    assert(state.smokeNative.some((n) => n.startsWith("reveal:") && n.endsWith("run.command")) && !state.smokeNative.some((n) => n.startsWith("open:") && n.endsWith("run.command")), "a script must be revealed, never opened");
    // PDF preview (K-006): a PDF in a frame is shown by the built-in viewer.
    await win.webContents.executeJavaScript(
      `(() => { const pdf = "%PDF-1.1\\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\\ntrailer<</Root 1 0 R>>\\n%%EOF";
         const f = document.createElement("iframe"); f.id = "pdf"; f.src = URL.createObjectURL(new Blob([pdf], { type: "application/pdf" })); document.body.appendChild(f); return 1; })()`,
    );
    let pdfFrames: string[] = [];
    for (let i = 0; i < 30; i++) {
      await sleep(100);
      pdfFrames = win.webContents.mainFrame.framesInSubtree.map((f) => f.url).filter((u) => u && u !== win.webContents.getURL());
      if (pdfFrames.some((u) => u.startsWith("chrome-extension://"))) break;
    }
    assert(pdfFrames.some((u) => u.startsWith("chrome-extension://mhjfbmdgcfjbbpaeojofohoefgiehjai/")), `the PDF viewer didn't open in the frame (${pdfFrames.join(", ")})`);
    report.downloads = { saved, opened: path.basename(openedFile), pdfPreview: "built-in viewer" };
    await win.webContents.executeJavaScript(`document.querySelector("#pdf").remove(); 1`);

    // 4a'. Find on Page: a bar of its own on top of the window, searching what the window shows (K-021).
    const overlays = () => win.contentView.children.length;
    openFind(win);
    assert(findOpen(win) && overlays() === 1, "the find bar didn't open");
    const bar = (win.contentView.children[0] as Electron.WebContentsView).webContents;
    await loaded(bar);
    await bar.executeJavaScript(`(() => { const i = document.querySelector('#find-text'); i.value = 'Fake Hub'; i.dispatchEvent(new Event('input')); return 1; })()`);
    let found = "";
    for (let i = 0; i < 30 && !/ of /.test(found); i++) {
      await sleep(100);
      found = (await bar.executeJavaScript(`document.querySelector('#find-count').textContent`)) as string;
    }
    assert(/^\d+ of \d+$/.test(found), `find result "${found}"`);
    await bar.executeJavaScript(`document.querySelector('#find-close').click(); 1`);
    await sleep(150);
    assert(!findOpen(win) && overlays() === 0, "the find bar didn't close");
    closeFind(win);
    (report.downloads as Record<string, unknown>).find = found;

    // 4b. The shell's own screens: starting (with a failure and its ways forward), "restarting", options.
    const pages: Record<string, unknown> = {};
    report.pages = pages;
    {
      const { BrowserWindow: BW } = await import("electron");
      const { webPreferences } = await import("./windows");
      const probe = new BW({ show: false, width: 900, height: 700, webPreferences: webPreferences() });
      try {
        setStartup({ phase: "failed", mode: "direct", hubName: "Smoke", note: "", slowNote: "", title: "Postern couldn't start", detail: "Try again.", raw: "exit 1" });
        await probe.loadURL(startingUrl());
        await sleep(200);
        const failed = (await probe.webContents.executeJavaScript(
          `({ title: document.querySelector('#title').textContent, shown: !document.querySelector('#failed').hidden,
              buttons: [...document.querySelectorAll('#failed button')].map((b) => b.textContent.trim()),
              raw: document.querySelector('#raw pre').textContent, docTitle: document.title })`,
        )) as { title: string; shown: boolean; buttons: string[]; raw: string; docTitle: string };
        assert(failed.shown && failed.title === "Postern couldn't start" && failed.docTitle === failed.title, `failed start page ${JSON.stringify(failed)}`);
        assert(["Try again", "Open Log Folder", "Use a Different Hub…"].every((b) => failed.buttons.includes(b)), `failed start buttons ${failed.buttons.join(" | ")}`);
        assert(failed.raw === "exit 1", "technical text belongs behind Details");
        const shot = async (name: string, w: BrowserWindow = probe) => {
          if (!screenshot) return;
          w.showInactive();
          await sleep(700);
          fs.writeFileSync(screenshot.replace(/\.png$/, "") + `-${name}.png`, (await w.webContents.capturePage()).toPNG());
          w.hide();
        };
        await shot("start-failed");
        if (screenshot) {
          setStartup({ phase: "starting", mode: "direct", hubName: "Smoke", note: "Starting Postern…", slowNote: "", title: "", detail: "" });
          await probe.loadURL(startingUrl());
          await sleep(1500);
          await shot("starting");
          setStartup({ phase: "failed", mode: "direct", hubName: "Smoke", note: "", slowNote: "", title: "Postern couldn't start", detail: "Try again.", raw: "exit 1" });
        }
        await probe.webContents.executeJavaScript(`document.querySelector('#logs').click(); 1`);
        await sleep(100);
        assert(state.smokeNative.some((n) => n.startsWith("open-logs:")), "Open Log Folder did nothing");
        assert(fs.existsSync(path.join(app.getPath("userData"), "logs", "desktop.log")), "the app's own log file is missing");
        setStartup(null);
        // "Restarting": no server address, no "Connected", nothing to choose.
        await probe.loadURL(restartingUrl("http://127.0.0.1:1/mail/inbox"));
        await sleep(200);
        const restarting = (await probe.webContents.executeJavaScript(
          `({ title: document.title, host: document.querySelector('#host').hidden, change: document.querySelector('#change').hidden, text: document.body.innerText })`,
        )) as { title: string; host: boolean; change: boolean; text: string };
        assert(restarting.title === "Postern is restarting…" && restarting.host && restarting.change, `restarting page ${JSON.stringify(restarting)}`);
        assert(!/Connected|127\.0\.0\.1/.test(restarting.text) && !forbiddenWord(restarting.text), `restarting page text: ${restarting.text}`);
        await shot("restarting");
        pages.starting = failed.title;
        pages.restarting = restarting.title;
      } finally {
        probe.destroy();
      }
      // Options: quick compose is off until the user turns it on, and refuses shortcuts the system needs.
      const optionsWin = openOptionsWindow();
      await loaded(optionsWin.webContents);
      await sleep(250);
      const opts = (await optionsWin.webContents.executeJavaScript(
        `(async () => {
          const before = await window.mcLocal.options();
          const taken = await window.mcLocal.setOptions({ quickCompose: { enabled: true, accelerator: ${JSON.stringify(process.platform === "darwin" ? "Alt+Command+M" : "Control+Alt+Delete")} } });
          const fine = await window.mcLocal.setOptions({ quickCompose: { enabled: true, accelerator: "Alt+Shift+F9" } });
          const off = await window.mcLocal.setOptions({ quickCompose: { enabled: false } });
          return { before: before.quickCompose, taken: taken.quickCompose, fine: fine.quickCompose, off: off.quickCompose, text: document.body.innerText };
        })()`,
      )) as { before: { enabled: boolean; accelerator: string }; taken: { accelerator: string; error: string | null }; fine: { accelerator: string }; off: { enabled: boolean }; text: string };
      assert(!opts.before.enabled && !opts.before.accelerator, `quick compose must be off by default: ${JSON.stringify(opts.before)}`);
      assert(!!opts.taken.error && opts.taken.accelerator !== "Alt+Command+M" && opts.taken.accelerator !== "Control+Alt+Delete", `a system shortcut was accepted: ${JSON.stringify(opts.taken)}`);
      assert(opts.fine.accelerator === "Alt+Shift+F9" && !opts.off.enabled, `quick compose options ${JSON.stringify(opts)}`);
      assert(!forbiddenWord(opts.text), `options window says "${forbiddenWord(opts.text)}"`);
      if (screenshot) {
        await optionsWin.webContents.executeJavaScript(`window.mcLocal.setOptions({ quickCompose: { enabled: true } }).then(() => 1)`);
        optionsWin.showInactive();
        await sleep(700);
        fs.writeFileSync(screenshot.replace(/\.png$/, "") + "-options.png", (await optionsWin.webContents.capturePage()).toPNG());
      }
      optionsWin.destroy();
      pages.options = "quick compose off by default; system shortcuts refused";
    }

    if (screenshot) {
      // Offline page, as shown when the Hub is unreachable.
      win.showInactive();
      await win.webContents.loadURL(offlineUrl("https://mail.example.com/", -102, "net::ERR_CONNECTION_REFUSED"));
      await sleep(1200);
      const offImg = await win.webContents.capturePage();
      const offFile = screenshot.replace(/\.png$/, "") + "-offline.png";
      fs.writeFileSync(offFile, offImg.toPNG());
      report.offlineScreenshot = path.resolve(offFile);
      win.hide();
    }

    // 5. Direct mode: sign-in window, engine supervisor (fake engine), crash restart, signedOut.
    await runDirectSmoke(report, state.smokeExternal);

    // 5b. A Hub behind Cloudflare Access (emulated https): connect check, header safety, "through your Hub".
    await runGatewaySmoke(report, state.smokeExternal);

    // 6. Embedded Hub (only when a hub binary is bundled): start, connect, stop.
    if (embeddedHubAvailable()) {
      const res = await connectToEmbeddedHub();
      assert(res.ok, `embedded Hub: ${JSON.stringify(res)}`);
      assert(state.hubUrl?.startsWith("http://localhost:"), `embedded Hub URL ${state.hubUrl}`);
      assert(embeddedHubRunning(), "embedded Hub not running");
      const ewin = state.primary;
      assert(ewin, "no window for the embedded Hub");
      await loaded(ewin.webContents);
      const hasBridge = await ewin.webContents.executeJavaScript(`typeof window.mailclientDesktop`);
      await stopEmbeddedHub();
      assert(!embeddedHubRunning(), "embedded Hub did not stop");
      report.embedded = { url: state.hubUrl, name: res.info.name, bridge: hasBridge, stopped: true };
      assert(hasBridge === "object", "bridge missing on the embedded Hub page");
    } else {
      report.embedded = "skipped (no bundled hub binary)";
    }

    // 7. Bundled auto-updater loads (not started in development).
    report.updaterLoads = await updaterLoads();
    assert(report.updaterLoads, "electron-updater failed to load");

    clearTimeout(timer);
    console.log("SMOKE OK " + JSON.stringify(report));
    hub.close();
    app.exit(0);
  } catch (err) {
    clearTimeout(timer);
    console.error("SMOKE FAIL " + (err instanceof Error ? err.message : String(err)));
    console.error(JSON.stringify(report));
    hub?.close();
    app.exit(1);
  }
}
