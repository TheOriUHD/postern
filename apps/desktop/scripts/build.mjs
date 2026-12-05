#!/usr/bin/env node
// Bundles the desktop app with esbuild:
//   src/main     → dist/main/index.js      (Node, CommonJS, electron external)
//   src/preload  → dist/preload/index.js   (sandboxed preload, CommonJS)
//   src/renderer → dist/renderer/*.js       (browser IIFE) + HTML/CSS/fonts/icon
// Usage: node scripts/build.mjs [--watch] [--minify]
import * as esbuild from "esbuild";
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const dist = path.join(root, "dist");
const require = createRequire(import.meta.url);

const ELECTRON_CHROME = "chrome140";
// Project links come from package.json's "homepage" (one place to point the app at the real repository).
const pkg = JSON.parse(fs.readFileSync(path.join(root, "package.json"), "utf8"));
const ELECTRON_NODE = "node22";

function copyStatic() {
  const out = path.join(dist, "renderer");
  fs.mkdirSync(path.join(out, "fonts"), { recursive: true });
  for (const f of ["connect.html", "starting.html", "offline.html", "options.html", "find.html", "styles.css"]) {
    fs.copyFileSync(path.join(root, "src", "renderer", f), path.join(out, f));
  }
  fs.copyFileSync(path.join(root, "assets", "icon.svg"), path.join(out, "icon.svg"));
  const fonts = [
    ["@fontsource-variable/instrument-sans", "instrument-sans-latin-wght-normal.woff2"],
    ["@fontsource-variable/instrument-sans", "instrument-sans-latin-ext-wght-normal.woff2"],
    ["@fontsource-variable/bricolage-grotesque", "bricolage-grotesque-latin-wght-normal.woff2"],
  ];
  for (const [pkg, file] of fonts) {
    const dir = path.dirname(require.resolve(`${pkg}/package.json`));
    fs.copyFileSync(path.join(dir, "files", file), path.join(out, "fonts", file));
  }
}

const copyPlugin = {
  name: "copy-static",
  setup(build) {
    build.onEnd((result) => {
      if (result.errors.length === 0) copyStatic();
    });
  },
};

export function configs({ minify = false, dev = false } = {}) {
  const common = {
    bundle: true,
    minify,
    sourcemap: dev ? "inline" : false,
    logLevel: "info",
    legalComments: "none",
    define: {
      "process.env.NODE_ENV": JSON.stringify(dev ? "development" : "production"),
      __MC_HOMEPAGE__: JSON.stringify(typeof pkg.homepage === "string" ? pkg.homepage : ""),
    },
  };
  return {
    main: {
      ...common,
      entryPoints: { index: path.join(root, "src/main/index.ts") },
      outdir: path.join(dist, "main"),
      platform: "node",
      format: "cjs",
      target: ELECTRON_NODE,
      external: ["electron"],
    },
    preload: {
      ...common,
      entryPoints: { index: path.join(root, "src/preload/index.ts") },
      outdir: path.join(dist, "preload"),
      platform: "node",
      format: "cjs",
      target: [ELECTRON_CHROME, ELECTRON_NODE],
      external: ["electron"],
    },
    renderer: {
      ...common,
      entryPoints: {
        platform: path.join(root, "src/renderer/platform.ts"),
        connect: path.join(root, "src/renderer/connect.ts"),
        starting: path.join(root, "src/renderer/starting.ts"),
        offline: path.join(root, "src/renderer/offline.ts"),
        options: path.join(root, "src/renderer/options.ts"),
        find: path.join(root, "src/renderer/find.ts"),
      },
      outdir: path.join(dist, "renderer"),
      platform: "browser",
      format: "iife",
      target: ELECTRON_CHROME,
      plugins: [copyPlugin],
    },
  };
}

export async function build(opts = {}) {
  fs.rmSync(dist, { recursive: true, force: true });
  const c = configs(opts);
  await Promise.all([esbuild.build(c.main), esbuild.build(c.preload), esbuild.build(c.renderer)]);
}

const isCli = process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isCli) {
  build({ minify: process.argv.includes("--minify") }).catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
