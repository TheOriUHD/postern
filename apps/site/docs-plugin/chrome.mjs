// The website's header, footer and brand mark for the documentation pages, cut out of the built
// home pages (dist/index.html, dist/de/index.html), so the docs share them exactly. Before the
// first `pnpm build` (astro dev) the docs render without them.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

const DIST = join(import.meta.dirname, "..", "dist");
const read = (name) => (existsSync(join(DIST, name)) ? readFileSync(join(DIST, name), "utf8") : "");
const home = (lang) => read(lang === "de" ? "de/index.html" : "index.html");

/** The shared parts for one docs page; `alt` is the same page in the other language. */
export function chrome(lang, { alt } = {}) {
  const html = home(lang);
  const other = lang === "de" ? "/" : "/de/";
  const part = (pattern) => (pattern.exec(html)?.[0] ?? "").replaceAll(`href="${other}"`, `href="${alt ?? other}"`);
  const mark = read("favicon.svg")
    .replace(/<style>.*?<\/style>/s, "")
    .replaceAll('class="b"', 'fill="currentColor"')
    .replace(/^[\s\S]*?<svg[^>]*>|<\/svg>\s*$/g, "");
  return {
    sprite: `<svg width="0" height="0" aria-hidden="true" focusable="false"><symbol id="mark" viewBox="0 0 32 32">${mark}</symbol></svg>`,
    header: part(/<header class="topbar[\s\S]*?<\/header>/),
    footer: part(/<footer class="wrap[\s\S]*?<\/footer>/),
  };
}

/** The script that runs the header's menus (the built home page's own module). */
export function headerScripts() {
  return [...home("en").matchAll(/<script type="module" src="([^"]+)"/g)].map((m) => m[1]).filter((src) => /Site\.astro/.test(src));
}
