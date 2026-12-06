#!/usr/bin/env node
// Builds the Linux packages: bundles the app, then runs electron-builder (electron-builder.yml).
// Arguments are passed through, e.g. `pnpm dist -- --linux --x64` or `--dir`; with none, every Linux target.
// `--version <v>` builds as that version without touching package.json (the release script's dry runs).
//
// Linux packages carry no code signature; updates are checked with Postern's Ed25519 key instead (src/main/updater.ts).
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { build } from "./build.mjs";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const require = createRequire(import.meta.url);

const env = { ...process.env, CSC_IDENTITY_AUTO_DISCOVERY: "false" };

const args = process.argv.slice(2).filter((a) => a !== "--");
const extra = [];
const at = args.indexOf("--version");
if (at >= 0) {
  const version = args[at + 1];
  if (!version) {
    console.error("--version needs a value");
    process.exit(2);
  }
  args.splice(at, 2);
  extra.push(`-c.extraMetadata.version=${version}`);
}
if (!args.some((a) => /^--(linux|mac|win|dir)$/.test(a) || a === "-l")) args.unshift("--linux");

await build({ minify: true });
fs.mkdirSync(path.join(root, "resources", "hub"), { recursive: true });

const cli = path.join(path.dirname(require.resolve("electron-builder/package.json")), "cli.js");
const r = spawnSync(process.execPath, [cli, ...extra, ...args], { cwd: root, stdio: "inherit", env });
process.exit(r.status ?? 1);
