#!/usr/bin/env node
// Cross-compiles the Hub for the desktop app's "Run a Hub on this computer".
//
//   node scripts/bundle-hub.mjs                       # this OS, every arch we ship
//   node scripts/bundle-hub.mjs --target linux/arm64  # explicit Go os/arch (repeatable or comma-separated)
//   node scripts/bundle-hub.mjs --with-web            # also build the web app first
//
// Output: resources/hub/<os>-<arch>/hub[.exe] using electron-builder's names
// (mac|win|linux, x64|arm64), so electron-builder's extraResources picks the
// right binary for each package. By default the web app embedded in the Hub is
// whatever hub/internal/webui/dist holds (run `scripts/build-hub.sh --web-only`
// first, as the release workflow does, or pass --with-web).
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repo = path.resolve(root, "..", "..");
const script = path.join(repo, "scripts", "build-hub.sh");

const DEFAULT_TARGETS = {
  darwin: ["darwin/arm64", "darwin/amd64"],
  win32: ["windows/amd64"],
  linux: ["linux/amd64", "linux/arm64"],
};
const OS = { darwin: "mac", windows: "win", linux: "linux" };
const ARCH = { amd64: "x64", arm64: "arm64" };

const args = process.argv.slice(2).filter((a) => a !== "--");
const targets = [];
let withWeb = false;
for (let i = 0; i < args.length; i++) {
  const a = args[i];
  if (a === "--with-web") withWeb = true;
  else if (a === "--target") targets.push(...(args[++i] ?? "").split(","));
  else if (a.startsWith("--target=")) targets.push(...a.slice(9).split(","));
  else {
    console.error(`unknown argument: ${a}`);
    process.exit(2);
  }
}
if (targets.length === 0) targets.push(...(DEFAULT_TARGETS[process.platform] ?? []));
if (!fs.existsSync(script)) {
  console.error(`missing ${script}`);
  process.exit(1);
}

if (withWeb) {
  const r = spawnSync("bash", [script, "--web-only"], { cwd: repo, stdio: "inherit" });
  if (r.status !== 0) process.exit(r.status ?? 1);
}

for (const t of targets.filter(Boolean)) {
  const [goos, goarch] = t.split("/");
  if (!OS[goos] || !ARCH[goarch]) {
    console.error(`unsupported target ${t} (use darwin|windows|linux / amd64|arm64)`);
    process.exit(2);
  }
  const outDir = path.join(root, "resources", "hub", `${OS[goos]}-${ARCH[goarch]}`);
  fs.rmSync(outDir, { recursive: true, force: true });
  fs.mkdirSync(outDir, { recursive: true });
  console.log(`bundle-hub: ${t} → ${path.relative(root, outDir)}`);
  const r = spawnSync("bash", [script, "--skip-web", "--target", t, "--out", outDir, "--name", "hub"], {
    cwd: repo,
    stdio: "inherit",
  });
  if (r.status !== 0) process.exit(r.status ?? 1);
}
