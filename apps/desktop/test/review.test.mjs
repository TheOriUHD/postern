// Regression tests for the defects found in the review of the desktop shell
// (desktop review). Pure modules only; Node strips the types.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { accelerators } from "../src/shared/accelerators.ts";
import { checkGlobalShortcut, suggestedGlobalShortcut } from "../src/shared/shortcut-policy.ts";
import { removeHubQuestion, removeLocalMailQuestion } from "../src/main/copy.ts";
import { busyPortPlan, hubDataDirIn, riskyToOpen, safeFileName } from "../src/main/shell-policy.ts";
import { hubIdFor, isDowngradeRedirect } from "../src/main/direct-policy.ts";

const src = (p) => fs.readFileSync(new URL(`../src/${p}`, import.meta.url), "utf8");

test("a busy port at start never leads to killing a process", () => {
  assert.equal(busyPortPlan({ answersAsOurs: false, freed: false }), "other-port");
  assert.equal(busyPortPlan({ answersAsOurs: true, freed: true }), "reuse");
  assert.equal(busyPortPlan({ answersAsOurs: true, freed: false }), "refuse", "a second process on the same data folder is never started");
  // The old path killed a saved pid after probing the port; a reused pid could be anyone's process.
  for (const file of ["main/engine.ts", "main/embedded-hub.ts", "main/hub-session.ts"]) {
    assert.doesNotMatch(src(file), /process\.kill\(/, `${file} must not kill processes by pid`);
  }
});

test("only a Hub's own folder directly under the app's data can be deleted", () => {
  const root = "/Users/me/Library/Application Support/Postern/engine";
  const id = hubIdFor("https://mail.example.com");
  assert.equal(hubDataDirIn(root, id, path.posix), `${root}/${id}`);
  assert.equal(hubDataDirIn(root, hubIdFor("http://127.0.0.1:8080"), path.posix), `${root}/${hubIdFor("http://127.0.0.1:8080")}`);
  for (const bad of ["", ".", "..", "../x-0123abcd", "a/b-0123abcd", "x-0123abc", "x-0123ABCZ", `${"a".repeat(81)}-0123abcd`, "..\\x-0123abcd"]) {
    assert.equal(hubDataDirIn(root, bad, path.posix), null, JSON.stringify(bad));
  }
  assert.equal(hubDataDirIn("", id, path.posix), null, "no root, no deletion");
  assert.equal(hubDataDirIn("relative/engine", id, path.posix), null, "a relative root is refused");
  assert.equal(hubDataDirIn("C:\\Users\\me\\AppData\\Roaming\\Postern\\engine", id, path.win32), `C:\\Users\\me\\AppData\\Roaming\\Postern\\engine\\${id}`);
  assert.equal(hubDataDirIn("C:\\data\\engine", "..\\x-0123abcd", path.win32), null);
});

test("opening an attachment: only documents and media open, any other type is only shown", () => {
  for (const name of ["report.pdf", "photo.JPG", "sheet.xlsx", "notes.txt", "archive.zip", "talk.pptx", "invite.ics", "clip.mov"]) {
    assert.equal(riskyToOpen(name), false, name);
  }
  // Types a denylist missed: Java Web Start, Explorer command files, search and ClickOnce links,
  // Terminal settings, XML scripts, Office add-ins, web archives, anything unknown.
  for (const name of ["app.jnlp", "x.scf", "q.search-ms", "c.appref-ms", "t.terminal", "s.wsc", "a.xll", "page.mht", "macro.docm", "x.unknownext", "noext", ".hidden", "trailing."]) {
    assert.equal(riskyToOpen(name), true, name);
  }
});

test("a quick-compose shortcut can't take over one of Postern's own menu shortcuts", () => {
  for (const platform of ["darwin", "win32", "linux"]) {
    const own = Object.values(accelerators(platform)).filter((a) => typeof a === "string");
    const replyAll = checkGlobalShortcut("CmdOrCtrl+Shift+R", platform, own);
    assert.equal(replyAll.ok, false, `Reply All on ${platform}`);
    assert.match(replyAll.reason, /own menus/);
    assert.equal(checkGlobalShortcut(suggestedGlobalShortcut(platform), platform, own).ok, true, `suggestion on ${platform}`);
  }
  assert.equal(checkGlobalShortcut("Shift+Command+R", "darwin").ok, true, "without the list the rule doesn't apply (the options page pre-check)");
});

test("removing local mail says that unsent changes go with it", () => {
  assert.match(removeHubQuestion("Home Hub", { signedIn: true, bytes: 5e8 }).detail, /not yet sent from this computer/);
  assert.doesNotMatch(removeHubQuestion("Home Hub", { signedIn: true, bytes: 0 }).detail, /not yet sent/);
  assert.match(removeLocalMailQuestion("Home Hub", 1e9).detail, /not yet sent from this computer/);
});

test("requests to the Hub never follow a redirect from https to plain http", () => {
  assert.equal(isDowngradeRedirect("https://mail.example.com/api/v1/auth/logout", "http://mail.example.com/api/v1/auth/logout"), true);
  assert.equal(isDowngradeRedirect("https://mail.example.com/api/v1/info", "/api/v1/info/"), false);
  assert.equal(isDowngradeRedirect("https://mail.example.com/x", "https://mail.example.com/y"), false);
  assert.equal(isDowngradeRedirect("http://127.0.0.1:8080/x", "http://127.0.0.1:8080/y"), false, "a Hub on plain http stays as it is");
  assert.equal(isDowngradeRedirect("https://mail.example.com/x", "ftp://mail.example.com/"), true);
});

test("a file name can't hide its real type behind direction marks", () => {
  assert.equal(safeFileName("photo\u202Egpj.exe"), "photogpj.exe");
  assert.equal(riskyToOpen(safeFileName("invoice\u202Efdp.exe")), true);
  assert.equal(safeFileName("\u2067report\u2069.pdf"), "report.pdf");
});

test("exit code 4 from the mail process is a leftover process, explained in plain words", async () => {
  const { ENGINE_EXIT_DATA_DIR_IN_USE, engineExitLines } = await import("../src/main/direct-policy.ts");
  const { explainStartFailure } = await import("../src/main/copy.ts");
  assert.equal(ENGINE_EXIT_DATA_DIR_IN_USE, 4);
  assert.equal(engineExitLines(1, ["boom"]).leftover, false);
  assert.equal(engineExitLines(null, []).leftover, false);
  const e = engineExitLines(4, ["another mail engine is running on /x"]);
  assert.equal(e.leftover, true);
  assert.equal(engineExitLines(4, []).leftover, true);
  const m = explainStartFailure("exited", e.lines);
  assert.match(m.detail, /Another copy of Postern may still be running/);
});
