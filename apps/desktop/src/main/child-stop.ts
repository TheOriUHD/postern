/**
 * Stopping a background process of the app (the local mail process `hub engine`).
 * No Electron here: unit-tested with real child processes (test/child-stop.test.mjs).
 *
 * The process stops cleanly when its stdin reaches end-of-file, but only when stdin is a pipe
 * held by its parent (hub/internal/clientmode `stopWithStdin`). So it is spawned with
 * `stdio: ["pipe", …]`, the app keeps that pipe open for as long as the process should run, and
 * closing it is the stop signal — on Windows the only clean one. A process that hasn't gone after
 * `closeWaitMs` gets SIGTERM, and SIGKILL after `graceMs` more.
 */
import type { ChildProcess, StdioOptions } from "node:child_process";

/** stdin a pipe we hold (never "ignore" or "inherit": closing it is how the process is told to stop). */
export const CHILD_STDIO: StdioOptions = ["pipe", "pipe", "pipe"];

/** Keeps the stdin pipe open and quiet: a write error after the child is gone must not crash the app. */
export function holdStdin(proc: ChildProcess): void {
  proc.stdin?.on("error", () => undefined);
}

export interface StopTimes {
  /** How long the process gets to stop by itself after its stdin was closed. */
  closeWaitMs: number;
  /** After SIGTERM, how long until SIGKILL. */
  graceMs: number;
}

/** How the process ended: "stdin" (stopped by itself), "term", "kill", or "gone" (already exited). */
export type StopOutcome = "stdin" | "term" | "kill" | "gone";

function exited(proc: ChildProcess): boolean {
  return proc.exitCode !== null || proc.signalCode !== null;
}

/** Closes stdin, waits, then falls back to SIGTERM and SIGKILL. Resolves once the process has exited (or was killed). */
export function stopChild(proc: ChildProcess, times: StopTimes): Promise<StopOutcome> {
  if (exited(proc)) return Promise.resolve("gone");
  return new Promise<StopOutcome>((resolve) => {
    let step: StopOutcome = "stdin";
    let timer: NodeJS.Timeout | null = null;
    const done = (outcome: StopOutcome) => {
      if (timer) clearTimeout(timer);
      timer = null;
      proc.removeListener("exit", onExit);
      resolve(outcome);
    };
    const onExit = () => done(step);
    proc.once("exit", onExit);
    const signal = (sig: NodeJS.Signals): boolean => {
      try {
        return proc.kill(sig);
      } catch {
        return false;
      }
    };
    const kill = () => {
      step = "kill";
      signal("SIGKILL");
      // SIGKILL can't be refused; don't wait for the exit event forever if it never comes.
      timer = setTimeout(() => done("kill"), 500);
    };
    const term = () => {
      step = "term";
      if (!signal("SIGTERM")) return kill();
      timer = setTimeout(kill, times.graceMs);
    };
    try {
      if (proc.stdin && !proc.stdin.destroyed) proc.stdin.end();
      else return term();
    } catch {
      return term();
    }
    timer = setTimeout(term, times.closeWaitMs);
  });
}
