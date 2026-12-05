// The embedded Hub ("Run a Hub on this computer", src/main/embedded-hub.ts) is stopped like the
// mail process: stdin a pipe the app holds, closed first (child-stop.ts), and `hub serve` opted in
// with POSTERN_EXIT_ON_STDIN_CLOSE=1 to stop when it closes. The real-process part builds the Hub from
// ../../hub and is skipped when Go isn't installed.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import readline from "node:readline";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { CHILD_STDIO, holdStdin, stopChild } from "../src/main/child-stop.ts";

const source = fs.readFileSync(fileURLToPath(new URL("../src/main/embedded-hub.ts", import.meta.url)), "utf8");
const hubDir = fileURLToPath(new URL("../../../hub", import.meta.url));

test("the embedded Hub gets a stdin pipe, the opt-in, and is stopped by closing stdin first", () => {
  assert.match(source, /stdio: CHILD_STDIO/);
  assert.doesNotMatch(source, /stdio: \["(ignore|inherit)"/);
  assert.match(source, /POSTERN_EXIT_ON_STDIN_CLOSE: "1"/);
  assert.match(source, /holdStdin\(proc\)/);
  assert.match(source, /await stopChild\(proc, /);
  assert.doesNotMatch(source, /\.kill\(/, "no signal of its own: stopChild sends them, after the stdin close");
});

function goAvailable() {
  try {
    execFileSync("go", ["version"], { stdio: "ignore" });
    return true;
  } catch {
    return false;
  }
}

test("hub serve stops cleanly when its stdin closes, only when opted in", { skip: !goAvailable() && "Go not installed" }, async () => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "mc-embedded-hub-"));
  try {
    const bin = path.join(tmp, process.platform === "win32" ? "hub.exe" : "hub");
    execFileSync("go", ["build", "-o", bin, "./cmd/hub"], { cwd: hubDir, stdio: "inherit" });
    const start = async (optIn) => {
      const data = fs.mkdtempSync(path.join(tmp, "data-"));
      const env = { ...process.env, POSTERN_LOG_FORMAT: "json", POSTERN_TRUST_PROXY: "false" };
      delete env.POSTERN_EXIT_ON_STDIN_CLOSE;
      if (optIn) env.POSTERN_EXIT_ON_STDIN_CLOSE = "1";
      const proc = spawn(
        bin,
        ["serve", "--data-dir", data, "--key-file", path.join(data, "key", "hub.key"), "--listen", "127.0.0.1:0"],
        { env, stdio: CHILD_STDIO, windowsHide: true },
      );
      holdStdin(proc);
      proc.stdout.resume();
      await new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error("the Hub did not start listening")), 60_000);
        readline.createInterface({ input: proc.stderr }).on("line", (line) => {
          if (line.includes('"listening"')) {
            clearTimeout(timer);
            resolve();
          }
        });
        proc.once("exit", (code) => {
          clearTimeout(timer);
          reject(new Error(`the Hub exited during start-up (code ${code})`));
        });
      });
      return proc;
    };

    const optedIn = await start(true);
    assert.equal(await stopChild(optedIn, { closeWaitMs: 15_000, graceMs: 5000 }), "stdin");
    assert.equal(optedIn.exitCode, 0);
    assert.equal(optedIn.signalCode, null);

    // Without the variable (a Hub run by a supervisor) closing stdin changes nothing.
    const plain = await start(false);
    assert.equal(await stopChild(plain, { closeWaitMs: 1000, graceMs: 15_000 }), "term");
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
});
