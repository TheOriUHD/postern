// The parts every page shares: the icon sprite, the header and the footer, in English and
// German (chrome/*.html). Pages mark where they go with comments, and this fills them in:
//
//   <!--@alternates-->   in <head>: hreflang links to the page in both languages
//   <!--@sprite-->       the SVG icons
//   <!--@header-->       the site header, with the page's own nav entry marked
//   <!--@footer-->       the site footer
//
// The language comes from <html lang>, the counterpart page from the path: /x/ ↔ /de/x/.
// Used by the Vite plugin below (every HTML page of the site) and by the docs (render.mjs).
import { readFileSync } from "node:fs";
import { join } from "node:path";

export const SITE = "https://posternmail.app";
export const LANGS = ["en", "de"];
const DIR = import.meta.dirname;
const read = (name) => readFileSync(join(DIR, name), "utf8").trim();

/** The page's language, from <html lang="…">. */
export function langOf(html) {
  const m = /<html[^>]*\slang="([a-z]{2})"/.exec(html);
  return m && LANGS.includes(m[1]) ? m[1] : "en";
}

/** "/de/plus/" → "/plus/"; "/plus/" → "/plus/". */
export function stripLang(path) {
  return path === "/de" || path === "/de/" ? "/" : path.startsWith("/de/") ? path.slice(3) : path;
}

/** The same page in `lang`. */
export function inLang(path, lang) {
  const base = stripLang(path);
  return lang === "de" ? (base === "/" ? "/de/" : `/de${base}`) : base;
}

/**
 * The shared parts for one page. `alt` is the counterpart page in the other language,
 * `current` the path whose header nav entry gets aria-current (optional).
 */
export function chrome(lang, { alt, current } = {}) {
  const fill = (html) => html.replaceAll("{{alt}}", alt ?? (lang === "de" ? "/" : "/de/"));
  let header = fill(read(`header.${lang}.html`));
  if (current) {
    header = header.replace(/(<nav class="nav"[\s\S]*?<\/nav>)/, (nav) => nav.replace(`<a href="${current}">`, `<a href="${current}" aria-current="page">`));
  }
  return { sprite: read("sprite.html"), header, footer: fill(read(`footer.${lang}.html`)) };
}

/** The hreflang links for a page that exists in both languages (absolute URLs). */
export function alternates(path, origin = SITE) {
  const en = inLang(path, "en");
  return [
    `<link rel="alternate" hreflang="en" href="${origin}${en}">`,
    `<link rel="alternate" hreflang="de" href="${origin}${inLang(path, "de")}">`,
    `<link rel="alternate" hreflang="x-default" href="${origin}${en}">`,
  ].join("\n");
}

/** Fills the markers of one site page. `path` is its URL path (/de/plus/, /404.html). */
export function applyChrome(html, path) {
  const lang = langOf(html);
  const notFound = /404\.html$/.test(path);
  const other = lang === "de" ? "en" : "de";
  // A missing page has no counterpart: its language link goes to the other home page.
  const alt = notFound ? inLang("/", other) : inLang(path, other);
  const parts = chrome(lang, { alt, current: notFound ? undefined : path });
  return html
    .replace("<!--@alternates-->", notFound ? "" : alternates(path))
    .replace("<!--@sprite-->", parts.sprite)
    .replace("<!--@header-->", parts.header)
    .replace("<!--@footer-->", parts.footer);
}

/** Vite plugin: fills the markers in every HTML page, in dev and in the build. */
export default function siteChrome() {
  return {
    name: "postern-site-chrome",
    transformIndexHtml: {
      order: "pre",
      handler(html, ctx) {
        if (!html.includes("<!--@header-->")) return html;
        const path = ctx.path.replace(/index\.html$/, "");
        return applyChrome(html, path);
      },
    },
  };
}
