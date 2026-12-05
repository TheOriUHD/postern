// Stopping the local mail process: close its stdin first, then SIGTERM, then SIGKILL
// (src/main/child-stop.ts). Real child processes; Node strips the types.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import fs from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { CHILD_STDIO, holdStdin, stopChild } from "../src/main/child-stop.ts";

function child(code) {
  const proc = spawn(process.execPath, ["-e", code], { stdio: CHILD_STDIO });
  holdStdin(proc);
  return new Promise((resolve) => proc.stdout.once("data", () => resolve(proc)));
}

const STOPS_AT_EOF = `process.stdin.on("end", () => process.exit(0)); process.stdin.resume(); console.log("up"); setInterval(() => {}, 1000);`;
const IGNORES_STDIN = `process.on("SIGTERM", () => process.exit(0)); console.log("up"); setInterval(() => {}, 1000);`;
const IGNORES_TERM = `process.on("SIGTERM", () => {}); console.log("up"); setInterval(() => {}, 1000);`;

test("stdin is a pipe we hold, never ignored or inherited", () => {
  assert.equal(CHILD_STDIO[0], "pipe");
  const engine = fs.readFileSync(fileURLToPath(new URL("../src/main/engine.ts", import.meta.url)), "utf8");
  assert.match(engine, /stdio: CHILD_STDIO/);
  assert.doesNotMatch(engine, /stdio: \["(ignore|inherit)"/);
});

test("a process that stops at end-of-file is stopped by closing its stdin, without a signal", async () => {
  const proc = await child(STOPS_AT_EOF);
  const t0 = Date.now();
  assert.equal(await stopChild(proc, { closeWaitMs: 5000, graceMs: 5000 }), "stdin");
  assert.ok(Date.now() - t0 < 4000, "should not have waited for the fallback");
  assert.equal(proc.signalCode, null);
  assert.equal(proc.exitCode, 0);
});

test("a process that doesn't react to stdin gets SIGTERM after the wait", async () => {
  const proc = await child(IGNORES_STDIN);
  assert.equal(await stopChild(proc, { closeWaitMs: 200, graceMs: 5000 }), "term");
});

test("a process that refuses SIGTERM is killed", { skip: process.platform === "win32" }, async () => {
  const proc = await child(IGNORES_TERM);
  assert.equal(await stopChild(proc, { closeWaitMs: 100, graceMs: 200 }), "kill");
  assert.equal(proc.signalCode, "SIGKILL");
});

test("an exited process is left alone", async () => {
  const proc = await child(STOPS_AT_EOF);
  proc.stdin.end();
  await new Promise((r) => proc.once("exit", r));
  assert.equal(await stopChild(proc, { closeWaitMs: 100, graceMs: 100 }), "gone");
});
