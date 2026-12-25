/**
 * Postern desktop: main process entry point.
 *
 * The app is a secure shell around the web app: first run shows a local
 * "Connect to your Hub" screen. In direct mode (the default) the user signs in
 * through the Hub's pages, a local mail engine (the bundled hub binary) syncs
 * mail straight from the providers and serves the web app; "through your Hub"
 * loads the Hub's web app instead. Either way the web app runs in a
 * locked-down window with native extras through window.mailclientDesktop
 * (shared/ipc.ts DesktopShellBridge: the protocol's DesktopBridge plus additions).
 *
 * At launch the main window opens at once on a local starting page; the app
 * is loaded into it as soon as it is ready.
 */
import { app, globalShortcut, nativeTheme, powerMonitor, session, type BrowserWindow } from "electron";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { Channels, LOCAL_ORIGIN } from "../shared/ipc";
import { menuCommandsFor, registerIpc } from "./bridge";
import { flushConfig, loadConfig } from "./config";
import { cleanOpenedAttachments } from "./downloads";
import { embeddedHubLastLines, embeddedHubRunning, onEmbeddedHubEvents, stopEmbeddedHub } from "./embedded-hub";
import { findAgain, openFind } from "./find";
import { onHubChanged, openLastHub, stopDirectEngine } from "./hub-session";
import { installLog, openLogsFolder } from "./log";
import { isDefaultMailApp, makeDefaultMailAppInteractive } from "./mail-handler";
import { buildMenu, type MenuState } from "./menu";
import { goHistory, installNavigationGuards, openExternal } from "./navigation";
import { applyQuickCompose, applyTrayOption, launchedHidden, noteStillRunning, onOptionsChanged } from "./options";
import { mailtoFromArgv, sameOrigin } from "./policy";
import { isPlusCallback, plusCallbackFromArgv, plusFailureMessage } from "./plus-policy";
import { deliverPlusCallback } from "./plus-sign-in";
import { deliverMailto, flushPendingMailto, isLive, reveal, routeMailto, sendCommand, watchDelivery } from "./routing";
import { hardenSession, registerLocalScheme, serveLocalPages } from "./security";
import { enqueue, hideOnClose, quitWhenAllWindowsClosed, retarget, themeChoice } from "./shell-policy";
import { runSmokeTest } from "./smoke";
import { runE2eSmoke } from "./smoke-e2e";
import { appOpen, HOMEPAGE, state } from "./state";
import { applyBadgeTo, refreshTray, setTrayActions, trayAvailable } from "./tray";
import { checkForUpdatesInteractive, onUpdateReady, restartToUpdate, setupUpdater } from "./updater";
import {
  applyTheme,
  openConnectWindow,
  openHubWindow,
  openOptionsWindow,
  rememberWindows,
  routeOf,
  setAppStatus,
  setHubWindowHooks,
  setStoppedMessage,
  setZoom,
  showPrimary,
  stoppedUrl,
  targetHubWindow,
} from "./windows";
import { tr } from "./i18n";

// Settings from before the rename to Postern: MAILCLIENT_* still works where POSTERN_* is unset.
for (const k of ["THEME", "DEVTOOLS", "DISABLE_UPDATES"]) {
  const legacy = process.env[`MAILCLIENT_${k}`];
  if (process.env[`POSTERN_${k}`] === undefined && legacy !== undefined) process.env[`POSTERN_${k}`] = legacy;
}

const argv = process.argv.slice(1);
state.smoke = argv.includes("--smoke-test");
state.dev = !app.isPackaged;
// The smoke tests look for the English words.
if (state.smoke) process.env.POSTERN_LANG ||= "en";
const screenshotArg = argv.find((a) => a.startsWith("--screenshot="))?.slice("--screenshot=".length);

if (state.smoke) {
  // Never touch the real profile (or the real Downloads folder) in tests.
  app.setPath("userData", fs.mkdtempSync(path.join(os.tmpdir(), "postern-smoke-")));
  app.setPath("downloads", path.join(app.getPath("userData"), "Downloads"));
}

app.setName("Postern");
if (!state.smoke) {
  // Installs from before the rename to Postern keep their profile (Hubs, settings, the mail kept on
  // this computer): use the old "MailClient" folder until a "Postern" one exists.
  const appData = app.getPath("appData");
  const legacyProfile = path.join(appData, "MailClient");
  if (!fs.existsSync(path.join(appData, "Postern")) && fs.existsSync(legacyProfile)) app.setPath("userData", legacyProfile);
}
if (process.platform === "win32") app.setAppUserModelId("app.postern.desktop");
app.enableSandbox();
registerLocalScheme();

const gotLock = state.smoke || app.requestSingleInstanceLock();
if (!gotLock) {
  app.quit();
} else {
  installLog();
  start();
}

function changeHub(): void {
  openConnectWindow();
}

/** Shows the app the way a click on its icon should: the main window, else where the user left off connecting. */
function showApp(): void {
  if (appOpen()) {
    const win = showPrimary();
    if (win) reveal(win, { steal: true });
  } else if (state.signInWindow && !state.signInWindow.isDestroyed()) reveal(state.signInWindow, { steal: true });
  else reveal(openConnectWindow({ keepNotice: true }), { steal: true });
}

/**
 * postern://plus-callback from the browser (the Postern+ sign-in): to the sign-in waiting for
 * it, which the connect screen shows. When none waits (Postern was quit meanwhile, or the link
 * was opened again), it can't be used: the app says so instead of doing nothing.
 */
function handlePlusLink(url: string): void {
  if (deliverPlusCallback(url)) {
    const win = state.connectWindow;
    if (win && !win.isDestroyed()) reveal(win, { steal: true });
    return;
  }
  if (appOpen()) {
    showApp();
    return;
  }
  const m = plusFailureMessage("stateMismatch");
  reveal(openConnectWindow({ notice: { kind: "warn", title: m.title, detail: m.detail } }), { steal: true });
}

/** A postern://plus-callback that arrived before the app was ready (it launched the app). */
let launchPlusLink: string | undefined;

// The check asks the system; menus are rebuilt often, so remember the answer for a moment.
let defaultMailApp = { value: false, at: 0 };
function isDefaultCached(fresh = false): boolean {
  if (fresh || Date.now() - defaultMailApp.at > 15_000) defaultMailApp = { value: isDefaultMailApp(), at: Date.now() };
  return defaultMailApp.value;
}

function menuState(): MenuState {
  const target = targetHubWindow();
  return {
    live: !!target && isLive(target.webContents),
    appOpen: appOpen(),
    hasWindow: !!target,
    isDefaultMailApp: isDefaultCached(),
    updateReady: state.updateReady,
    webCommands: menuCommandsFor(target),
  };
}

function rebuildMenu(): void {
  buildMenu(
    {
      command: (cmd) => void sendCommand(cmd),
      newWindow: () => {
        if (!state.appOrigin) return;
        // Next to the window it was opened from, at the same place.
        const from = targetHubWindow();
        const route = from ? routeOf(from) : null;
        const win = openHubWindow(`${state.appOrigin}${route ?? "/"}`, { primary: false });
        if (win) state.startHidden = false;
      },
      showMain: () => {
        const win = showPrimary();
        if (win) reveal(win);
      },
      print: () => {
        const win = targetHubWindow();
        if (win && isLive(win.webContents)) win.webContents.print();
      },
      findOnPage: () => {
        const win = targetHubWindow();
        if (win && isLive(win.webContents)) openFind(win);
      },
      findAgain: (forward) => {
        const win = targetHubWindow();
        if (win && isLive(win.webContents)) findAgain(win, forward);
      },
      history: (delta) => {
        const win = targetHubWindow();
        if (win) goHistory(win.webContents, delta);
      },
      zoom: setZoom,
      options: () => openOptionsWindow(),
      changeHub,
      makeDefaultMailApp: () => {
        void makeDefaultMailAppInteractive().then(() => {
          isDefaultCached(true);
          rebuildMenu();
        });
      },
      checkForUpdates: () => void checkForUpdatesInteractive(),
      restartToUpdate: () => void restartToUpdate(),
      openLogs: openLogsFolder,
      openLink: openExternal,
    },
    menuState(),
  );
  refreshTray();
}

// Windows report every load and focus change; one rebuild per burst is enough.
let menuTimer: NodeJS.Timeout | null = null;
function scheduleMenu(): void {
  if (menuTimer) return;
  menuTimer = setTimeout(() => {
    menuTimer = null;
    rebuildMenu();
  }, 60);
}

function start(): void {
  // macOS delivers mailto: links (and launches) through open-url; register early.
  app.on("open-url", (e, url) => {
    e.preventDefault();
    if (isPlusCallback(url)) {
      if (app.isReady()) handlePlusLink(url);
      else launchPlusLink = url;
      return;
    }
    if (/^mailto:/i.test(url)) {
      if (app.isReady()) routeMailto(url);
      else enqueue(state.pendingMailto, url, Date.now(), 5);
    }
  });

  // Windows/Linux: a second launch (e.g. clicking a mailto: link) lands here.
  app.on("second-instance", (_e, args) => {
    const plus = plusCallbackFromArgv(args);
    if (plus) {
      if (app.isReady()) handlePlusLink(plus);
      else launchPlusLink = plus;
      return;
    }
    const mailto = mailtoFromArgv(args);
    if (mailto) routeMailto(mailto);
    else showApp();
  });

  app.on("web-contents-created", (_e, contents) => {
    installNavigationGuards(contents, {
      onMailto: (wc, url) => deliverMailto(wc, url),
    });
    watchDelivery(contents);
  });

  setHubWindowHooks({
    // The main window stays alive (hidden) so new mail keeps being announced, when the user wants
    // that and something can bring the window back (the Dock, or the tray icon).
    hideOnClose: () => hideOnClose({ platform: process.platform, quitting: state.quitting, trayAvailable: trayAvailable(), keepRunning: loadConfig().prefs.keepRunning }),
    onHiddenByClose: noteStillRunning,
    onHubWindowCreated: (win: BrowserWindow) => {
      applyBadgeTo(win);
      // Mouse back / forward buttons (Windows, Linux) and the three-finger swipe (macOS).
      win.on("app-command", (_e, command) => {
        if (command === "browser-backward") goHistory(win.webContents, -1);
        else if (command === "browser-forward") goHistory(win.webContents, 1);
      });
      win.on("swipe", (_e, direction) => {
        if (direction === "left") goHistory(win.webContents, -1);
        else if (direction === "right") goHistory(win.webContents, 1);
      });
    },
    onWindowsChanged: scheduleMenu,
  });

  app.whenReady().then(async () => {
    // The app's own appearance setting (told by the web app, remembered here) decides how windows
    // and the shell's own screens look. POSTERN_THEME=light|dark overrides it (development, screenshots).
    const forced = process.env.POSTERN_THEME;
    nativeTheme.themeSource = forced === "light" || forced === "dark" ? forced : themeChoice(loadConfig().prefs.theme);
    app.setAboutPanelOptions({
      applicationName: "Postern",
      applicationVersion: app.getVersion(),
      copyright: tr("Postern is free software. See the project page for its license."),
      website: HOMEPAGE,
    });
    serveLocalPages();
    hardenSession(session.defaultSession);
    registerIpc({ changeHub, onMenuChanged: scheduleMenu });
    onHubChanged(rebuildMenu);
    onOptionsChanged(() => {
      isDefaultCached(true);
      rebuildMenu();
    });
    onUpdateReady(rebuildMenu);
    rebuildMenu();
    nativeTheme.on("updated", () => {
      applyTheme();
      refreshTray();
    });

    if (state.smoke) {
      if (argv.includes("--smoke-e2e")) await runE2eSmoke();
      else await runSmokeTest(screenshotArg);
      return;
    }

    cleanOpenedAttachments();
    setTrayActions({
      compose: () => void sendCommand("compose", { steal: true }),
      show: showApp,
      options: () => reveal(openOptionsWindow(), { steal: true }),
      changeHub: () => reveal(openConnectWindow(), { steal: true }),
      quit: () => app.quit(),
      canCompose: () => {
        const target = targetHubWindow();
        return !!target && isLive(target.webContents);
      },
    });
    applyTrayOption();
    applyQuickCompose();
    // Opened at login "in the background": only when the window can be brought back afterwards.
    state.startHidden = launchedHidden(process.argv) && (process.platform === "darwin" || trayAvailable());

    // After sleep or a locked screen the web app should reconnect right away, not when a timer notices.
    const resumed = () => {
      for (const win of state.hubWindows) {
        if (!win.isDestroyed() && sameOrigin(win.webContents.getURL(), state.appOrigin)) win.webContents.send(Channels.resume);
      }
    };
    powerMonitor.on("resume", resumed);
    powerMonitor.on("unlock-screen", resumed);

    onEmbeddedHubEvents({
      onCrashed: ({ restarting }) => {
        if (state.mode !== "embedded") return;
        if (restarting) {
          setAppStatus("restarting");
          return;
        }
        const m = {
          title: tr("Your Hub on this computer stopped"),
          detail: tr("It stopped several times in a row, so it won't start again on its own. Try again; if this keeps happening, the log folder has the details."),
          raw: embeddedHubLastLines().join("\n"),
        };
        setStoppedMessage(m);
        setAppStatus("stopped");
        for (const win of state.hubWindows) {
          if (win.isDestroyed()) continue;
          const url = win.webContents.getURL();
          if (sameOrigin(url, state.appOrigin)) void win.webContents.loadURL(stoppedUrl(url, m)).catch(() => undefined);
        }
      },
      // The Hub's sessions live in its database: windows on an app page simply carry on;
      // one that shows the "isn't answering" page goes back to where it was.
      onRestarted: () => {
        if (state.mode !== "embedded" || !state.appOrigin) return;
        setStoppedMessage(null);
        setAppStatus("ok");
        for (const win of state.hubWindows) {
          if (win.isDestroyed()) continue;
          const url = win.webContents.getURL();
          if (url.startsWith(`${LOCAL_ORIGIN}/offline.html`)) void win.webContents.loadURL(retarget(url, state.appOrigin, state.appOrigin, LOCAL_ORIGIN)).catch(() => undefined);
        }
      },
    });

    const launchMailto = mailtoFromArgv(process.argv);
    if (launchMailto) enqueue(state.pendingMailto, launchMailto, Date.now(), 5);
    launchPlusLink ??= plusCallbackFromArgv(process.argv);
    await openLastHub();
    if (state.appOrigin && state.primary) flushPendingMailto(state.primary);
    if (launchPlusLink) {
      const link = launchPlusLink;
      launchPlusLink = undefined;
      handlePlusLink(link);
    }
    setupUpdater();
    console.log(`[desktop] ready (default mail app: ${isDefaultCached(true)})`);
  });

  // A click on the Dock icon: bring the app back only when none of its windows is on screen.
  app.on("activate", (_e, hasVisibleWindows) => {
    if (!hasVisibleWindows) showApp();
  });

  app.on("before-quit", () => {
    state.quitting = true;
    rememberWindows();
    flushConfig();
  });

  let childrenStopped = false;
  app.on("will-quit", (e) => {
    globalShortcut.unregisterAll();
    if (childrenStopped) return;
    // Stop the mail engine (direct mode) and the embedded Hub cleanly before exiting.
    e.preventDefault();
    childrenStopped = true;
    void Promise.allSettled([stopDirectEngine(), embeddedHubRunning() ? stopEmbeddedHub() : Promise.resolve()]).finally(() => app.quit());
  });

  app.on("window-all-closed", () => {
    // Not while the app is swapping its windows (signing out, another Hub): for a moment none is open.
    if (quitWhenAllWindowsClosed({ platform: process.platform, transitioning: state.transitioning > 0 })) app.quit();
  });
}
