#!/usr/bin/env node
// Builds installers: bundles the app, then runs electron-builder.
// Arguments are passed through, e.g. `pnpm dist -- --mac --publish never` or `--dir`.
//
// Code signing is used when CSC_LINK / WIN_CSC_LINK (or CSC_NAME) is set; the
// result is recorded in the packaged package.json ("postern.signed"), and
// auto-update only runs in signed builds.
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { build } from "./build.mjs";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const require = createRequire(import.meta.url);

const env = { ...process.env };
const signed = Boolean(env.CSC_LINK || env.WIN_CSC_LINK || env.CSC_NAME);
if (!signed) env.CSC_IDENTITY_AUTO_DISCOVERY = "false";

await build({ minify: true });
fs.mkdirSync(path.join(root, "resources", "hub"), { recursive: true });

const cli = path.join(path.dirname(require.resolve("electron-builder/package.json")), "cli.js");
const args = process.argv.slice(2).filter((a) => a !== "--");
const r = spawnSync(process.execPath, [cli, `-c.extraMetadata.postern.signed=${signed}`, ...args], {
  cwd: root,
  stdio: "inherit",
  env,
});
process.exit(r.status ?? 1);
