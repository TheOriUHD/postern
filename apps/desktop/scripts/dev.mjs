#!/usr/bin/env node
// Development: rebuilds on change and restarts Electron when main/preload change.
// Renderer changes (connect/offline pages) only need a reload (Cmd/Ctrl+R).
// Extra arguments are passed to Electron, e.g. `pnpm dev -- --smoke-test`.
import * as esbuild from "esbuild";
import { spawn } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { configs } from "./build.mjs";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const require = createRequire(import.meta.url);
const electronPath = require("electron");
const extra = process.argv.slice(2).filter((a) => a !== "--");

let child = null;
let restarting = false;

function launch() {
  child = spawn(electronPath, [root, ...extra], { stdio: "inherit", env: { ...process.env, ELECTRON_ENABLE_LOGGING: "1" } });
  child.on("exit", (code) => {
    if (!restarting) process.exit(code ?? 0);
  });
}

function restart() {
  if (!child) return launch();
  restarting = true;
  child.once("exit", () => {
    restarting = false;
    launch();
  });
  child.kill();
}

let timer = null;
const restartPlugin = {
  name: "restart-electron",
  setup(build) {
    let first = true;
    build.onEnd((result) => {
      if (result.errors.length) return;
      if (first) {
        first = false;
        return;
      }
      clearTimeout(timer);
      timer = setTimeout(restart, 150);
    });
  },
};

fs.rmSync(path.join(root, "dist"), { recursive: true, force: true });
const c = configs({ dev: true });
const ctxs = await Promise.all([
  esbuild.context({ ...c.main, plugins: [restartPlugin] }),
  esbuild.context({ ...c.preload, plugins: [restartPlugin] }),
  esbuild.context(c.renderer),
]);
await Promise.all(ctxs.map((x) => x.rebuild()));
await Promise.all(ctxs.map((x) => x.watch()));
launch();

const stop = async () => {
  await Promise.all(ctxs.map((x) => x.dispose()));
  child?.kill();
  process.exit(0);
};
process.on("SIGINT", stop);
process.on("SIGTERM", stop);
