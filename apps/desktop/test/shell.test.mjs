// Unit tests for the shell's decisions that need no Electron (Node strips the types):
// src/shared/replay.ts, src/shared/shortcut-policy.ts, src/shared/accelerators.ts,
// src/main/shell-policy.ts and src/main/copy.ts.
import assert from "node:assert/strict";
import fs from "node:fs";
import { test } from "node:test";
import { accelerators } from "../src/shared/accelerators.ts";
import { Fanout, REPLAY } from "../src/shared/replay.ts";
import { checkGlobalShortcut, displayShortcut, parseShortcut, shortcutFromKeyEvent, suggestedGlobalShortcut } from "../src/shared/shortcut-policy.ts";
import {
  CONNECT_PROGRESS,
  HUB_RESTARTING_BANNER,
  MAILTO_WAITING,
  RESTARTING,
  RESTARTING_BANNER,
  embeddedHubFailure,
  explainStartFailure,
  forbiddenWord,
  formatBytes,
  readableLogLine,
  removeHubQuestion,
  removeLocalMailQuestion,
  savedSignInUnreadable,
  signInAgain,
  signedOutByHub,
  signedOutByUser,
  slowStartNote,
  startingNote,
} from "../src/main/copy.ts";
import {
  CANVAS,
  MAILTO_WAIT_MS,
  acceleratorKey,
  backingColor,
  cascadeBounds,
  clampZoom,
  enqueue,
  githubRepo,
  hideOnClose,
  isNewerVersion,
  notificationDecision,
  overlapsDisplay,
  portToRemember,
  quitWhenAllWindowsClosed,
  reattachAction,
  restorableRoute,
  retarget,
  riskyToOpen,
  safeFileName,
  sanitizeMenuCommands,
  stepZoom,
  takeFresh,
  themeChoice,
  TITLEBAR,
  frameHandler,
  titleBarOptions,
  uniqueName,
  usesInsetTitleBar,
} from "../src/main/shell-policy.ts";

// ── K-001: what waits for a listener ─────────────────────────────────────

test("menu commands sent while nobody listens are dropped, never replayed", () => {
  const seen = [];
  const fan = new Fanout(REPLAY.command);
  assert.equal(fan.receive("compose"), "dropped");
  assert.equal(fan.receive("compose"), "dropped");
  assert.equal(fan.receive("settings"), "dropped");
  const off = fan.subscribe((c) => seen.push(c));
  assert.deepEqual(seen, [], "three presses on a page that wasn't listening must not open three composers later");
  assert.equal(fan.receive("reply"), "delivered");
  assert.deepEqual(seen, ["reply"]);
  off();
  assert.equal(fan.receive("forward"), "dropped");
  assert.deepEqual(seen, ["reply"]);
});

test("mailto: links wait for the first listener: the newest few, for a limited time", () => {
  let now = 1_000_000;
  const fan = new Fanout(REPLAY.mailto, () => now);
  for (const to of ["a", "b", "c", "d"]) assert.equal(fan.receive(`mailto:${to}@example.com`), "kept");
  assert.equal(fan.pending, REPLAY.mailto.max);
  const seen = [];
  fan.subscribe((u) => seen.push(u));
  assert.deepEqual(seen, ["mailto:b@example.com", "mailto:c@example.com", "mailto:d@example.com"], "newest three, oldest first");
  // A second listener gets nothing again.
  const again = [];
  fan.subscribe((u) => again.push(u));
  assert.deepEqual(again, []);

  const stale = new Fanout(REPLAY.mailto, () => now);
  stale.receive("mailto:old@example.com");
  now += REPLAY.mailto.ttlMs + 1;
  assert.equal(stale.pending, 0);
  const late = [];
  stale.subscribe((u) => late.push(u));
  assert.deepEqual(late, [], "a link from minutes ago must not open a composer out of nowhere");
});

test("a clicked notification waits briefly; one listener failing doesn't stop the others", () => {
  const errors = [];
  const fan = new Fanout(REPLAY.notificationClick, Date.now, (e) => errors.push(e));
  fan.receive("thread-1");
  fan.receive("thread-2");
  const seen = [];
  fan.subscribe(() => {
    throw new Error("boom");
  });
  fan.subscribe((k) => seen.push(k));
  assert.equal(errors.length, 1, "the first subscriber got the kept click and threw");
  fan.receive("thread-3");
  assert.deepEqual(seen, ["thread-3"]);
  assert.equal(errors.length, 2);
  assert.throws(() => fan.subscribe("nope"), TypeError);
});

test("main-side waiting lists keep the newest and expire", () => {
  const q = [];
  for (let i = 0; i < 8; i++) enqueue(q, `m${i}`, 1000 + i, 5);
  assert.deepEqual(q.map((x) => x.value), ["m3", "m4", "m5", "m6", "m7"]);
  assert.deepEqual(takeFresh(q, 1007 + MAILTO_WAIT_MS - 3, MAILTO_WAIT_MS), ["m4", "m5", "m6", "m7"]);
  assert.equal(q.length, 0, "taking empties the list");
});

// ── K-003 / K-007 / K-020: shortcuts ─────────────────────────────────────

test("menu accelerators: Reply is Cmd/Ctrl+R, nothing reloads, no Ctrl+Alt outside macOS, no duplicates", () => {
  for (const platform of ["darwin", "win32", "linux"]) {
    const a = accelerators(platform);
    assert.equal(a.reply, "CmdOrCtrl+R");
    assert.equal(a.replyAll, "CmdOrCtrl+Shift+R");
    assert.equal(a.forwardMessage, "CmdOrCtrl+Shift+F");
    assert.notEqual(a.reload, a.reply);
    assert.equal(a.toggleSidebar, "CmdOrCtrl+.", "the same key as the web app's own shortcut");
    const used = Object.entries(a).filter(([, v]) => typeof v === "string");
    const keys = used.map(([, v]) => acceleratorKey(v));
    assert.ok(keys.every(Boolean), `every accelerator parses on ${platform}: ${used.map(([k, v]) => `${k}=${v}`).join(", ")}`);
    assert.equal(new Set(keys).size, keys.length, `duplicate accelerator on ${platform}`);
    if (platform !== "darwin") {
      // Ctrl+Alt is how AltGr types characters (µ, @, €) and what window managers use.
      for (const [name, v] of used) {
        if (name === "reload") continue; // development builds only
        assert.ok(!/alt/i.test(v) || !/ctrl|control/i.test(v), `${name}=${v} uses Ctrl+Alt on ${platform}`);
      }
      assert.equal(a.nextThread, undefined);
    }
  }
});

test("quick compose: the old hard-coded shortcut and other system shortcuts are refused", () => {
  // ⌥⌘M is "Minimize All" on a Mac; Ctrl+Alt+M is AltGr+M ("µ") on Windows.
  assert.equal(checkGlobalShortcut("CmdOrCtrl+Alt+M", "darwin").ok, false);
  assert.equal(checkGlobalShortcut("CmdOrCtrl+Alt+M", "win32").ok, false);
  assert.match(checkGlobalShortcut("Control+Alt+M", "win32").reason, /AltGr/);
  assert.equal(checkGlobalShortcut("Control+Alt+Delete", "win32").ok, false);
  assert.equal(checkGlobalShortcut("Control+Alt+T", "linux").ok, false);
  assert.equal(checkGlobalShortcut("Control+Alt+F2", "linux").ok, false);
  assert.equal(checkGlobalShortcut("Shift+Command+4", "darwin").ok, false);
  assert.equal(checkGlobalShortcut("Alt+Tab", "win32").ok, false);
  assert.equal(checkGlobalShortcut("Super+Shift+M", "win32").ok, false, "Windows-key shortcuts belong to the system");
  // One modifier and a letter is somebody's Copy or Bold; a bare key is typing.
  assert.equal(checkGlobalShortcut("Control+C", "win32").ok, false);
  assert.equal(checkGlobalShortcut("Command+B", "darwin").ok, false);
  assert.equal(checkGlobalShortcut("Shift+M", "darwin").ok, false);
  assert.equal(checkGlobalShortcut("M", "linux").ok, false);
  assert.equal(checkGlobalShortcut("", "darwin").ok, false);
  assert.equal(checkGlobalShortcut("Control+Alt", "darwin").ok, false);
});

test("quick compose: sensible shortcuts are accepted and written one way", () => {
  for (const platform of ["darwin", "win32", "linux"]) {
    const s = suggestedGlobalShortcut(platform);
    const verdict = checkGlobalShortcut(s, platform);
    assert.equal(verdict.ok, true, `${s} on ${platform}`);
    assert.equal(verdict.accelerator, s, "the suggestion is already in the stored spelling");
  }
  assert.deepEqual(checkGlobalShortcut("cmdorctrl+shift+option+n", "darwin"), { ok: true, accelerator: "Alt+Shift+Command+N" });
  assert.deepEqual(checkGlobalShortcut("Alt+F9", "win32"), { ok: true, accelerator: "Alt+F9" });
  assert.equal(displayShortcut("Control+Alt+Command+M", "darwin"), "⌃⌥⌘M");
  assert.equal(displayShortcut("Alt+Shift+M", "win32"), "Alt+Shift+M");
  assert.equal(parseShortcut("Control++", "win32"), null);
  assert.deepEqual(parseShortcut("Control+Plus", "win32"), { ctrl: true, alt: false, shift: false, meta: false, key: "Plus" });
});

test("recording a shortcut reads the physical key, so Alt combinations aren't the character they type", () => {
  const ev = (o) => ({ key: "", code: "", ctrlKey: false, altKey: false, shiftKey: false, metaKey: false, ...o });
  // ⌥⇧M types "Â" on a Mac: the shortcut is still "M".
  assert.equal(shortcutFromKeyEvent(ev({ key: "Â", code: "KeyM", altKey: true, shiftKey: true }), "darwin"), "Alt+Shift+M");
  assert.equal(shortcutFromKeyEvent(ev({ key: "Alt", code: "AltLeft", altKey: true }), "darwin"), null, "modifiers alone are not a shortcut yet");
  assert.equal(shortcutFromKeyEvent(ev({ key: "F9", code: "F9", altKey: true }), "win32"), "Alt+F9");
  assert.equal(shortcutFromKeyEvent(ev({ key: "ArrowUp", code: "ArrowUp", ctrlKey: true, metaKey: true }), "darwin"), "Control+Command+Up");
});

test("menu items from the web app: bounded, plain, and never on a fixed shortcut", () => {
  const taken = ["CmdOrCtrl+R", "CmdOrCtrl+Shift+F", "Alt+Command+F"];
  const out = sanitizeMenuCommands(
    [
      { id: "thread.archive", label: " Archive ", menu: "message", accelerator: "CmdOrCtrl+Shift+E", separatorBefore: true },
      { id: "thread.reply2", label: "Reply Again", menu: "message", accelerator: "Command+R" },
      { id: "thread.archive", label: "Duplicate", menu: "message" },
      { id: "x y", label: "Bad id", menu: "message" },
      { id: "nomenu", label: "No menu", menu: "file" },
      { id: "bare", label: "Bare key", menu: "go", accelerator: "E" },
      { id: "shifted", label: "Shift only", menu: "go", accelerator: "Shift+E" },
      { id: "same", label: "Same as Archive", menu: "view", accelerator: "Ctrl+Shift+E", enabled: false },
      { id: "junk", label: "Junk accelerator", menu: "view", accelerator: "CmdOrCtrl+Hyper+Q" },
      null,
      "nope",
      { id: "empty", label: "   ", menu: "go" },
    ],
    taken,
  );
  assert.deepEqual(out, [
    { id: "thread.archive", label: "Archive", menu: "message", accelerator: "CmdOrCtrl+Shift+E", separatorBefore: true },
    { id: "thread.reply2", label: "Reply Again", menu: "message" },
    { id: "bare", label: "Bare key", menu: "go" },
    { id: "shifted", label: "Shift only", menu: "go" },
    { id: "same", label: "Same as Archive", menu: "view", enabled: false },
    { id: "junk", label: "Junk accelerator", menu: "view" },
  ]);
  assert.deepEqual(sanitizeMenuCommands("nope", taken), []);
  const many = Array.from({ length: 100 }, (_, i) => ({ id: `c${i}`, label: `C${i}`, menu: "go" }));
  assert.equal(sanitizeMenuCommands(many, []).length, 40);
  assert.equal(acceleratorKey("CmdOrCtrl+Shift+A"), acceleratorKey("shift+command+a"));
  assert.equal(acceleratorKey("CmdOrCtrl+"), null);
});

// ── K-008 / K-037: restarts behind open windows ──────────────────────────

test("after a restart windows are left alone unless the address or the session changed", () => {
  assert.equal(reattachAction({ sameOrigin: true, sessionOk: true, onAppPage: true }), "leave");
  assert.equal(reattachAction({ sameOrigin: true, sessionOk: false, onAppPage: true }), "reload");
  assert.equal(reattachAction({ sameOrigin: true, sessionOk: true, onAppPage: false }), "reload", "a window on the restarting page goes back to the app");
  assert.equal(reattachAction({ sameOrigin: false, sessionOk: true, onAppPage: true }), "move");
});

test("a reloaded window goes back to where it was, never to a one-time address or another site", () => {
  const OLD = "http://127.0.0.1:5001";
  const NEW = "http://127.0.0.1:5002";
  const LOCAL = "app://desktop";
  assert.equal(retarget(`${OLD}/mail/inbox/t1?x=1#m2`, OLD, NEW, LOCAL), `${NEW}/mail/inbox/t1?x=1#m2`);
  assert.equal(retarget(`${OLD}/settings/mailboxes`, OLD, OLD, LOCAL), `${OLD}/settings/mailboxes`);
  const offline = `${LOCAL}/offline.html?${new URLSearchParams({ url: `${OLD}/mail/sent`, kind: "restarting" })}`;
  assert.equal(retarget(offline, OLD, NEW, LOCAL), `${NEW}/mail/sent`);
  assert.equal(retarget(`${LOCAL}/starting.html`, OLD, NEW, LOCAL), `${NEW}/`);
  assert.equal(retarget(`${OLD}/api/v1/auth/local?token=secret`, OLD, NEW, LOCAL), `${NEW}/`, "the sign-in address is never carried along");
  assert.equal(retarget("https://evil.example/mail/inbox", OLD, NEW, LOCAL), `${NEW}/`);
  assert.equal(retarget("not a url", OLD, NEW, LOCAL), `${NEW}/`);
  assert.equal(retarget(`${LOCAL}/offline.html?url=${encodeURIComponent("https://evil.example/x")}`, OLD, NEW, LOCAL), `${NEW}/`);
});

test("routes worth reopening at the next launch", () => {
  const O = "http://127.0.0.1:5001";
  assert.equal(restorableRoute(`${O}/mail/inbox/t1?q=a`, O), "/mail/inbox/t1?q=a");
  assert.equal(restorableRoute(`${O}/settings/general`, O), "/settings/general");
  assert.equal(restorableRoute(`${O}/`, O), null);
  assert.equal(restorableRoute(`${O}/api/v1/auth/local?token=x`, O), null);
  assert.equal(restorableRoute(`${O}/login`, O), null);
  assert.equal(restorableRoute("https://other.example/mail/inbox", O), null);
  assert.equal(restorableRoute(`${O}/mail/${"x".repeat(600)}`, O), null);
  assert.equal(restorableRoute(`${O}/mail/inbox`, null), null);
});

test("the remembered port only changes when there was none", () => {
  assert.equal(portToRemember({ remembered: 0, used: 5001, rememberedWasBusy: false }), 5001);
  assert.equal(portToRemember({ remembered: 5001, used: 5001, rememberedWasBusy: false }), 5001);
  // Busy this time: another port is used now, but the web app's saved state belongs to the old address.
  assert.equal(portToRemember({ remembered: 5001, used: 6002, rememberedWasBusy: true }), 5001);
});

// ── K-012 / K-027: closing and quitting ──────────────────────────────────

test("no open window only means quit when the app isn't swapping its windows", () => {
  assert.equal(quitWhenAllWindowsClosed({ platform: "win32", transitioning: false }), true);
  assert.equal(quitWhenAllWindowsClosed({ platform: "linux", transitioning: true }), false, "signing out must not quit the app");
  assert.equal(quitWhenAllWindowsClosed({ platform: "win32", transitioning: true }), false);
  assert.equal(quitWhenAllWindowsClosed({ platform: "darwin", transitioning: false }), false);
});

test("the close button hides the main window only when it can come back and the user wants that", () => {
  const base = { quitting: false, trayAvailable: true, keepRunning: true };
  assert.equal(hideOnClose({ platform: "darwin", ...base, trayAvailable: false, keepRunning: false }), true);
  assert.equal(hideOnClose({ platform: "win32", ...base }), true);
  assert.equal(hideOnClose({ platform: "win32", ...base, keepRunning: false }), false);
  assert.equal(hideOnClose({ platform: "linux", ...base, trayAvailable: false }), false, "without a tray icon nothing could bring it back");
  assert.equal(hideOnClose({ platform: "darwin", ...base, quitting: true }), false);
});

// ── K-042 / K-022 / K-018: windows ───────────────────────────────────────

test("another window opens offset from the last one and stays on screen", () => {
  const area = { x: 0, y: 25, width: 1440, height: 875 };
  const size = { width: 1100, height: 780 };
  assert.deepEqual(cascadeBounds(null, size, area), { x: 170, y: 73, width: 1100, height: 780 });
  assert.deepEqual(cascadeBounds({ x: 100, y: 60, width: 1100, height: 780 }, size, area), { x: 128, y: 88, width: 1100, height: 780 });
  const wrapped = cascadeBounds({ x: 330, y: 110, width: 1100, height: 780 }, size, area);
  assert.ok(wrapped.x + wrapped.width <= area.x + area.width && wrapped.y + wrapped.height <= area.y + area.height, JSON.stringify(wrapped));
  assert.notDeepEqual(wrapped, { x: 330, y: 110, width: 1100, height: 780 });
  assert.deepEqual(cascadeBounds(null, { width: 3000, height: 2000 }, area), { x: 0, y: 25, width: 1440, height: 875 });
  assert.equal(overlapsDisplay({ x: 100, y: 100, width: 800, height: 600 }, [area]), true);
  assert.equal(overlapsDisplay({ x: 5000, y: 100, width: 800, height: 600 }, [area]), false);
  assert.equal(overlapsDisplay({ x: 1400, y: 100, width: 800, height: 600 }, [area]), false, "40 px of a window is not a window");
});

test("zoom stays in range and on half steps", () => {
  assert.equal(clampZoom(0.3), 0.5);
  assert.equal(clampZoom(99), 5);
  assert.equal(clampZoom(-99), -3);
  assert.equal(clampZoom("2"), 0);
  assert.equal(clampZoom(NaN), 0);
  assert.equal(stepZoom(0, 1), 0.5);
  assert.equal(stepZoom(5, 1), 5);
  assert.equal(stepZoom(0, -1), -0.5);
});

test("windows open in the web app's own canvas colour", () => {
  assert.deepEqual(CANVAS, { light: "#eaebee", dark: "#0e0f12" });
  assert.equal(backingColor(false), "#eaebee");
  assert.equal(backingColor(true, null), "#0e0f12");
  assert.equal(backingColor(true, { dark: "#101418", light: "#ffffff" }), "#101418");
  assert.equal(backingColor(false, { dark: "#101418", light: "#fafafa" }), "#fafafa");
  // A remembered colour of the wrong brightness (or not a colour) would flash: ignore it.
  assert.equal(backingColor(true, { dark: "#ffffff" }), "#0e0f12");
  assert.equal(backingColor(false, { light: "red" }), "#eaebee");
  assert.equal(themeChoice("dark"), "dark");
  assert.equal(themeChoice("sepia"), "system");
  assert.equal(themeChoice(undefined), "system");
});

// ── K-005: downloads ─────────────────────────────────────────────────────

test("download names are safe everywhere and never overwrite", () => {
  assert.equal(safeFileName("../../etc/passwd"), "_.._etc_passwd");
  assert.equal(safeFileName('a<b>:"c"|?*.pdf'), "a_b___c____.pdf");
  assert.equal(safeFileName("...hidden"), "hidden");
  assert.equal(safeFileName("trailing. . "), "trailing");
  assert.equal(safeFileName("CON.txt"), "_CON.txt");
  assert.equal(safeFileName(""), "download");
  assert.equal(safeFileName("\u0000\u0001", "attachment"), "__");
  const long = safeFileName(`${"x".repeat(400)}.pdf`);
  assert.ok(long.length <= 180 && long.endsWith(".pdf"));
  const taken = new Set(["report.pdf", "report (2).pdf", "notes"]);
  assert.equal(uniqueName("report.pdf", (n) => taken.has(n)), "report (3).pdf");
  assert.equal(uniqueName("notes", (n) => taken.has(n)), "notes (2)");
  assert.equal(uniqueName("new.txt", (n) => taken.has(n)), "new.txt");
});

test("programs, scripts and macro documents are shown in their folder, not opened", () => {
  for (const name of ["setup.exe", "Invoice.pdf.exe", "run.command", "a.app", "x.SH", "macro.docm", "page.html", "pic.svg", "noextension", "link.lnk", "disk.dmg"]) {
    assert.equal(riskyToOpen(name), true, name);
  }
  for (const name of ["report.pdf", "photo.JPG", "sheet.xlsx", "notes.txt", "archive.zip", "talk.pptx"]) {
    assert.equal(riskyToOpen(name), false, name);
  }
});

// ── K-029: notifications ─────────────────────────────────────────────────

test("one banner per mail, and none while the app has focus", () => {
  const shownAt = new Map();
  assert.equal(notificationDecision({ id: "n1", now: 1000, shownAt, appFocused: false }), "show");
  shownAt.set("n1", 1000);
  assert.equal(notificationDecision({ id: "n1", now: 1500, shownAt, appFocused: false }), "duplicate", "a second window announcing the same mail");
  assert.equal(notificationDecision({ id: "n2", now: 1500, shownAt, appFocused: false }), "show");
  assert.equal(notificationDecision({ id: "n1", now: 1000 + 31_000, shownAt, appFocused: false }), "show");
  assert.equal(notificationDecision({ id: "n3", now: 2000, shownAt, appFocused: true }), "focused");
});

// ── K-039: updates ───────────────────────────────────────────────────────

test("version comparison for the manual update check", () => {
  assert.equal(isNewerVersion("v0.2.0", "0.1.0"), true);
  assert.equal(isNewerVersion("0.1.0", "0.1.0"), false);
  assert.equal(isNewerVersion("0.1.0", "0.2.0"), false);
  assert.equal(isNewerVersion("1.0.0", "1.0.0-beta.2"), true);
  assert.equal(isNewerVersion("1.0.0-beta.2", "1.0.0"), false);
  assert.equal(isNewerVersion("1.0.0-beta.10", "1.0.0-beta.9"), true);
  assert.equal(isNewerVersion("0.10.0", "0.9.9"), true);
  assert.equal(isNewerVersion("latest", "0.1.0"), false);
  assert.equal(githubRepo("https://github.com/TheOriUHD/postern"), "TheOriUHD/postern");
  assert.equal(githubRepo("https://github.com/o/r.git/"), "o/r");
  assert.equal(githubRepo("https://example.com/o/r"), null);
});

// ── K-010 / K-011 / K-034 / K-035: what the shell says ───────────────────

const RAW_GO = [
  '{"time":"2026-11-29T10:00:00Z","level":"WARN","msg":"hub unreachable","error":"dial tcp: lookup mail.example.com: no such host"}',
  'error: cannot reach the Hub at https://mail.example.com (the first start needs it): Get "https://mail.example.com/api/v1/auth/session": dial tcp: lookup mail.example.com: no such host',
];

test("a failed start is explained in plain words; the raw text only goes behind Details", () => {
  const m = explainStartFailure("exited", RAW_GO, "Home Hub");
  assert.equal(m.title, "Postern couldn't reach Home Hub");
  assert.ok(!/[{}"]|dial tcp|exit \d|https?:/.test(m.title + m.detail), m.detail);
  assert.match(m.raw, /WARN hub unreachable \(dial tcp: lookup mail\.example\.com: no such host\)/);
  assert.match(m.raw, /cannot reach the Hub/);

  assert.equal(explainStartFailure("exited", ["write /data/mail.db: no space left on device"]).title, "This computer's disk is full");
  assert.match(explainStartFailure("exited", ["listen tcp 127.0.0.1:5001: bind: address already in use"]).detail, /Another copy of Postern/);
  assert.equal(explainStartFailure("exited", ["database disk image is malformed"]).title, "The mail kept on this computer is damaged");
  assert.match(explainStartFailure("exited", ["x509: certificate signed by unknown authority"], "Home Hub").title, /^Home Hub couldn't be checked/);
  assert.match(explainStartFailure("exited", ["x509: certificate has expired"]).title, /^Your Hub couldn't be checked/);
  assert.equal(explainStartFailure("spawn", ["spawn /x/hub ENOENT"]).title, "Postern is incomplete");
  assert.equal(explainStartFailure("spawn", ["spawn /x/hub EACCES"]).title, "This computer blocked Postern");
  assert.match(explainStartFailure("timeout", [], "", 30).detail, /30 seconds/);
  assert.equal(explainStartFailure("gave-up", []).title, "Postern keeps stopping");
  assert.equal(explainStartFailure("gave-up", []).raw, undefined);
  assert.equal(explainStartFailure("exited", ["something nobody has seen before"]).title, "Postern couldn't start");
  assert.match(explainStartFailure("unavailable", []).detail, /Don't keep mail on this computer/);
  assert.equal(embeddedHubFailure(["panic: nil map"]).title, "The Hub on this computer didn't start");
  assert.equal(embeddedHubFailure(["no space left on device"]).title, "This computer's disk is full");
});

test("log lines are made readable", () => {
  assert.equal(readableLogLine('{"level":"ERROR","msg":"boom","err":"disk"}'), "ERROR boom (disk)");
  assert.equal(readableLogLine("  plain   text  "), "plain text");
  assert.equal(readableLogLine("{not json"), "{not json");
  assert.equal(readableLogLine("x".repeat(900)).length, 400);
});

test("no implementation word reaches the user", () => {
  assert.equal(forbiddenWord("Postern's mail engine isn't running"), "engine");
  assert.equal(forbiddenWord("Starting the sidecar"), "sidecar");
  assert.equal(forbiddenWord("in Direct Mode"), "Direct Mode");
  assert.equal(forbiddenWord("opening the vault"), "vault");
  assert.equal(forbiddenWord("Connected directly, with a search engineer"), null);

  const everything = [
    RESTARTING.title,
    RESTARTING.detail,
    RESTARTING_BANNER,
    HUB_RESTARTING_BANNER,
    ...["direct", "remote", "embedded"].flatMap((mode) => [startingNote(mode, "Home Hub"), startingNote(mode, ""), slowStartNote(mode)]),
    ...Object.values(CONNECT_PROGRESS).flatMap((f) => {
      const m = f("Home Hub", true, false);
      const n = f("Home Hub", false, true);
      return [m.title, m.detail, n.title, n.detail];
    }),
    ...["timeout", "exited", "spawn", "gave-up", "unavailable"].flatMap((kind) =>
      [[], RAW_GO, ["no space left on device"], ["database is locked"], ["x509: bad"], ["permission denied"], ["ENOENT"], ["EACCES"], ["SQLITE_CORRUPT"]].flatMap((lines) => {
        const m = explainStartFailure(kind, lines, "Home Hub");
        return [m.title, m.detail];
      }),
    ),
    ...[signedOutByHub("Home Hub"), signedOutByUser("Home Hub"), signInAgain("Home Hub"), savedSignInUnreadable("Home Hub"), MAILTO_WAITING("ada@example.com"), MAILTO_WAITING("")].flatMap((m) => [m.title, m.detail]),
    ...[removeHubQuestion("Home Hub", { signedIn: true, bytes: 5e8 }), removeHubQuestion("Home Hub", { signedIn: false, bytes: 0 }), removeLocalMailQuestion("Home Hub", 1e9)].flatMap((q) => [q.message, q.detail, q.confirm]),
  ];
  for (const text of everything) {
    assert.equal(forbiddenWord(text), null, text);
    assert.ok(!/undefined|\[object/.test(text), text);
  }
});

test("signing out yourself is not worded like an alarm", () => {
  assert.match(signedOutByHub("Home Hub").title, /^You were signed out of Home Hub/);
  assert.equal(signedOutByUser("Home Hub").title, "Signed out of Home Hub");
  assert.equal(MAILTO_WAITING("ada@example.com").title, "Sign in to write to ada@example.com");
  assert.equal(startingNote("remote", "Home Hub"), "Connecting to Home Hub…");
  assert.equal(startingNote("direct", "Home Hub"), "Starting Postern…");
});

test("removing a Hub says what goes, with sizes a person can read", () => {
  assert.equal(formatBytes(0), "0 KB");
  assert.equal(formatBytes(1536), "2 KB");
  assert.equal(formatBytes(5 * 1024 * 1024), "5.0 MB");
  assert.equal(formatBytes(1.5 * 1024 ** 3), "1.5 GB");
  assert.equal(formatBytes(300 * 1024 ** 2), "300 MB");
  const q = removeHubQuestion("Home Hub", { signedIn: true, bytes: 300 * 1024 ** 2 });
  assert.equal(q.message, "Remove Home Hub from this computer?");
  assert.match(q.detail, /signs this computer out of Home Hub and deletes the mail kept on this computer for it \(300 MB\)/);
  assert.match(q.detail, /Your mail stays with your mail provider/);
  assert.doesNotMatch(removeHubQuestion("Home Hub", { signedIn: false, bytes: 0 }).detail, /^This/);
});

// ── K-017: macOS inset title bar ─────────────────────────────────────────

test("macOS app windows draw their buttons over the page; Windows and Linux keep the system title bar", () => {
  assert.deepEqual(titleBarOptions("darwin"), { titleBarStyle: "hiddenInset", trafficLightPosition: { x: 16, y: 12 } });
  assert.deepEqual(titleBarOptions("win32"), {});
  assert.deepEqual(titleBarOptions("linux"), {});
  assert.equal(usesInsetTitleBar("darwin"), true);
  assert.equal(usesInsetTitleBar("win32"), false);
  // The buttons (three of 14 px, 20 px apart) fit in the strip and in the room the pages leave.
  const { height, buttonsWidth, trafficLights } = TITLEBAR;
  assert.ok(trafficLights.y + 14 <= height - 8, "buttons inside the drag strip");
  assert.ok(trafficLights.x + 54 <= buttonsWidth - 4, "buttons inside the room left for them");
});

test("pages that don't leave room for the window buttons get a drag strip from the shell", () => {
  const local = "app://desktop";
  assert.equal(frameHandler("app://desktop/starting.html", local), "page");
  assert.equal(frameHandler("app://desktop/offline.html?x=1", local), "page");
  assert.equal(frameHandler("https://team.cloudflareaccess.com/login", local), "shell");
  assert.equal(frameHandler("http://127.0.0.1:4100/mail/inbox", local), "shell"); // unless the page marks itself aware
  assert.equal(frameHandler("about:blank", local), "none");
  assert.equal(frameHandler("chrome-extension://abc/index.html", local), "none");
});

test("the shell's own pages show their drag strip only with the buttons over the page", () => {
  const css = fs.readFileSync(new URL("../src/renderer/styles.css", import.meta.url), "utf8");
  assert.match(css, /html:not\(\[data-mc-titlebar="inset"\]\) \.titlebar,\s*html\[data-mc-fullscreen\] \.titlebar \{\s*display: none;/);
  for (const page of ["starting.html", "offline.html", "connect.html"]) {
    const html = fs.readFileSync(new URL(`../src/renderer/${page}`, import.meta.url), "utf8");
    assert.match(html, /<div class="titlebar" aria-hidden="true"><\/div>/, `${page} has no drag strip`);
  }
});
