// After `vite build`: make sure dist/ is a complete, self-contained static site.
// Fails the build if a page links to a local file that is missing, or loads anything
// from another origin (scripts, styles, fonts, images).
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative } from "node:path";

const dist = join(import.meta.dirname, "..", "dist");
const problems = [];
const warnings = [];
const alternates = [];
// Docs pages another change is adding (linked from the download page). A missing one is a
// warning, not a failure, until it lands; then delete it from this list.
const PENDING = new Set();

function walk(dir) {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name);
    return statSync(p).isDirectory() ? walk(p) : [p];
  });
}

const files = walk(dist);
for (const required of ["index.html", "download/index.html", "privacy/index.html", "plus/index.html", "404.html", "de/index.html", "de/download/index.html", "de/privacy/index.html", "de/plus/index.html", "de/404.html", "docs/de/index.html", "docs/de/setup/index.html", "docs/de/search-index.json", "robots.txt", "sitemap.xml", "favicon.svg", "og.png", "theme.js", "docs-os.js", "docs/index.html", "docs/index.md", "docs/setup/index.html", "docs/setup.md", "docs/search-index.json", "docs/sitemap.xml", "docs/robots.txt", "llms.txt", "llms-full.txt"]) {
  if (!existsSync(join(dist, required))) problems.push(`missing ${required}`);
}

function existsAt(root, path) {
  const target = join(root, path);
  if (path.endsWith("/")) return existsSync(join(target, "index.html"));
  return existsSync(target);
}
// Pages under docs/ are served at the root of the docs host (deploy/cloudflare-docs): there
// /x/ is docs/x/ of the build, and anything else falls back to the build's root (/assets/...).
function exists(url, name) {
  const path = decodeURIComponent(url.split(/[?#]/)[0]);
  if (name.startsWith("docs/") && existsAt(join(dist, "docs"), path)) return true;
  return existsAt(dist, path);
}

for (const file of files.filter((f) => /\.(html|css)$/.test(f))) {
  const text = readFileSync(file, "utf8");
  const name = relative(dist, file);
  // Things the browser loads by itself: src, srcset, href on link, url() in CSS.
  const loads = [
    ...text.matchAll(/<(?:script|img|source)[^>]*?\ssrc="([^"]+)"/g),
    // Not loads: canonical and alternate links name addresses (checked below).
    ...[...text.matchAll(/<link[^>]*?\shref="([^"]+)"[^>]*>/g)].filter((m) => !/\srel="(canonical|alternate)"/.test(m[0])),
    ...text.matchAll(/url\(\s*["']?([^"')]+)["']?\s*\)/g),
  ].map((m) => m[1]);
  for (const m of text.matchAll(/\ssrcset="([^"]+)"/g)) loads.push(...m[1].split(",").map((s) => s.trim().split(/\s+/)[0]));
  for (const url of loads) {
    if (url.startsWith("data:") || url.startsWith("#")) continue;
    if (/^https?:\/\//.test(url) || url.startsWith("//")) {
      if (/rel="canonical"/.test(text) && /^https:\/\/(docs\.)?posternmail\.app\//.test(url)) continue;
      problems.push(`${name}: loads from another origin: ${url}`);
    } else if (url.startsWith("/") && !exists(url, name)) {
      problems.push(`${name}: missing file ${url}`);
    }
  }
  // Links between pages.
  for (const m of text.matchAll(/<a[^>]*?\shref="(\/[^"]*)"/g)) {
    if (exists(m[1], name)) continue;
    if (PENDING.has(m[1])) warnings.push(`${name}: links to ${m[1]}, which is not there yet`);
    else problems.push(`${name}: broken link ${m[1]}`);
  }
  if (/<script(?![^>]*\ssrc=)[^>]*>[^<]/.test(text.replace(/<script type="application\/ld\+json">[\s\S]*?<\/script>/g, ""))) {
    problems.push(`${name}: inline script (the CSP allows only files)`);
  }
  if (/\sstyle="/.test(text)) problems.push(`${name}: inline style attribute (the CSP allows only files)`);
  if (!name.endsWith(".html")) continue;
  // Languages: pages under de/ and docs/de/ are German, the rest English.
  const lang = /<html[^>]*\slang="([a-z]+)"/.exec(text)?.[1];
  const wanted = /^(docs\/)?de\//.test(name) ? "de" : "en";
  if (lang !== wanted) problems.push(`${name}: <html lang="${lang}">, expected "${wanted}"`);
  if (!/class="icon-btn lang-switch" href="[^"]+"/.test(text)) problems.push(`${name}: no language switch`);
  if (/<!--@/.test(text)) problems.push(`${name}: an unfilled <!--@...--> marker`);
  for (const m of text.matchAll(/<link rel="alternate" hreflang="([^"]+)" href="([^"]+)">/g)) {
    alternates.push({ name, lang: m[1], href: m[2] });
  }
}

// Every site page (not the docs) that has a German version names both, and they name each other.
const SITE_PAGES = ["index.html", "download/index.html", "privacy/index.html", "plus/index.html"];
for (const en of SITE_PAGES) {
  for (const name of [en, `de/${en}`]) {
    const own = alternates.filter((a) => a.name === name);
    const path = "/" + en.replace(/index\.html$/, "");
    const expect = { en: `https://posternmail.app${path}`, de: `https://posternmail.app/de${path}`, "x-default": `https://posternmail.app${path}` };
    for (const [lang, href] of Object.entries(expect)) {
      if (!own.some((a) => a.lang === lang && a.href === href)) problems.push(`${name}: missing <link rel="alternate" hreflang="${lang}" href="${href}">`);
    }
  }
}

for (const w of new Set(warnings)) console.warn(`dist check warning: ${w}`);
if (problems.length) {
  console.error(`dist check failed:\n  ${problems.join("\n  ")}`);
  process.exit(1);
}
console.log(`dist check passed: ${files.length} files, no external loads, no broken local links.`);
