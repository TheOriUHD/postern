// Turns the repository's docs/*.md into the documentation pages under /docs/, plus the
// Markdown copies, the search index, llms.txt, llms-full.txt and sitemap.xml.
// No framework: markdown-it for the text, highlight.js for code (at build time, as classes),
// and nothing inline, so the site's CSP (script-src 'self'; style-src 'self') applies as is.
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, statSync } from "node:fs";
import { join, posix } from "node:path";
import MarkdownIt from "markdown-it";
import hljs from "highlight.js/lib/core";
import bash from "highlight.js/lib/languages/bash";
import diff from "highlight.js/lib/languages/diff";
import dockerfile from "highlight.js/lib/languages/dockerfile";
import go from "highlight.js/lib/languages/go";
import http from "highlight.js/lib/languages/http";
import ini from "highlight.js/lib/languages/ini";
import javascript from "highlight.js/lib/languages/javascript";
import json from "highlight.js/lib/languages/json";
import nginx from "highlight.js/lib/languages/nginx";
import powershell from "highlight.js/lib/languages/powershell";
import python from "highlight.js/lib/languages/python";
import typescript from "highlight.js/lib/languages/typescript";
import xml from "highlight.js/lib/languages/xml";
import yaml from "highlight.js/lib/languages/yaml";
import { chrome as siteParts } from "./chrome.mjs";

for (const [name, lang] of Object.entries({ bash, diff, dockerfile, go, http, ini, javascript, json, nginx, powershell, python, typescript, xml, yaml })) {
  hljs.registerLanguage(name, lang);
}
hljs.registerAliases(["sh", "shell", "zsh"], { languageName: "bash" });
hljs.registerAliases(["ts"], { languageName: "typescript" });
hljs.registerAliases(["js", "mjs"], { languageName: "javascript" });
hljs.registerAliases(["env", "toml", "systemd"], { languageName: "ini" });
hljs.registerAliases(["ps1", "pwsh"], { languageName: "powershell" });
hljs.registerAliases(["html"], { languageName: "xml" });
const LABELS = { sh: "Terminal", bash: "Terminal", shell: "Terminal", text: "Text", prompt: "Prompt", yaml: "YAML", ini: "Config", json: "JSON", nginx: "nginx", caddyfile: "Caddyfile", go: "Go", ts: "TypeScript", typescript: "TypeScript", python: "Python", http: "HTTP", powershell: "PowerShell", dockerfile: "Dockerfile" };
const PLAIN = new Set(["", "text", "prompt", "txt", "plain", "plaintext", "caddyfile", "console"]);

export const SITE = "https://posternmail.app";
/** The docs have their own host: page /docs/x/ of the build is https://docs.posternmail.app/x/. */
export const DOCS_SITE = "https://docs.posternmail.app";
export const REPO = "https://github.com/TheOriUHD/postern";
const SITE_ROOT = join(import.meta.dirname, "..");
export const REPO_ROOT = join(SITE_ROOT, "..", "..");
const DOCS = join(REPO_ROOT, "docs");

/** The install methods of the selector, in its order. */
export const METHODS = [
  { id: "docker", label: "Docker Compose", short: "Docker" },
  { id: "debian", label: "Debian and Ubuntu", short: "Debian" },
  { id: "fedora", label: "Fedora and RHEL", short: "Fedora" },
  { id: "raspi", label: "Raspberry Pi OS", short: "Raspberry Pi" },
  { id: "windows", label: "Windows (service)", short: "Windows" },
  { id: "desktop", label: "Linux app (built-in Hub)", short: "Desktop app" },
];
const METHOD = Object.fromEntries(METHODS.map((m) => [m.id, m]));

/** The two languages of the docs. English pages are docs/<file>, German ones docs/de/<file>. */
export const DOC_LANGS = ["en", "de"];
const METHOD_LABELS_DE = {
  docker: { label: "Docker Compose", short: "Docker" },
  debian: { label: "Debian und Ubuntu", short: "Debian" },
  fedora: { label: "Fedora und RHEL", short: "Fedora" },
  raspi: { label: "Raspberry Pi OS", short: "Raspberry Pi" },
  windows: { label: "Windows (Dienst)", short: "Windows" },
  desktop: { label: "Linux-App (eingebauter Hub)", short: "Desktop-App" },
};
/** Section labels of docs/nav.json in German, unless docs/de/nav.json names them. */
const SECTIONS_DE = {
  "Start here": "Erste Schritte",
  "Reaching your Hub": "Deinen Hub erreichen",
  "Connect mailboxes": "Postfächer verbinden",
  Apps: "Apps",
  "Using Postern": "Postern benutzen",
  Rules: "Regeln",
  "Push relay": "Push-Relay",
  Administration: "Verwaltung",
  Reference: "Referenz",
  Security: "Sicherheit",
  Help: "Hilfe",
};

/** Words of the docs' own interface, per language. */
const UI = {
  en: {
    alerts: { NOTE: "Note", TIP: "Tip", IMPORTANT: "Important", WARNING: "Warning", CAUTION: "Caution" },
    // Leads of the check and fix boxes ("> **Check:** ...").
    boxes: [
      ["Check:", "check"],
      ["If it did not work:", "fix"],
    ],
    and: "and",
    method: (id) => METHOD[id],
    copy: "Copy",
    anchor: "Link to this section",
    codeLabels: {},
    titleIndex: "Postern documentation",
    titleSuffix: ": Postern docs",
    mdTitle: "This page as Markdown",
    skip: "Skip to content",
    menu: "Menu",
    sidebar: "Documentation",
    search: "Search the docs",
    searchHint: "Results appear below as you type.",
    pagesNav: "Docs pages",
    onThisPage: "On this page",
    pickerTitle: "How you run the Hub",
    pickerNote: "Commands on every page follow this choice.",
    pickerNoJs: "This page has instructions for several ways of running the Hub. Each is shown under its name.",
    pager: "Previous and next page",
    previous: "Previous",
    next: "Next",
    edit: "Edit this page on GitHub",
    viewMd: "View as Markdown",
    source: "Source",
  },
  de: {
    alerts: { NOTE: "Hinweis", TIP: "Tipp", IMPORTANT: "Wichtig", WARNING: "Warnung", CAUTION: "Vorsicht" },
    boxes: [
      ["Check:", "check"],
      ["Prüfen:", "check"],
      ["If it did not work:", "fix"],
      ["Wenn es nicht geklappt hat:", "fix"],
    ],
    and: "und",
    method: (id) => METHOD_LABELS_DE[id],
    copy: "Kopieren",
    anchor: "Link zu diesem Abschnitt",
    codeLabels: { ini: "Konfiguration", env: "Konfiguration", toml: "Konfiguration", systemd: "Konfiguration" },
    titleIndex: "Postern Dokumentation",
    titleSuffix: ": Postern Doku",
    mdTitle: "Diese Seite als Markdown",
    skip: "Zum Inhalt springen",
    menu: "Menü",
    sidebar: "Dokumentation",
    search: "Doku durchsuchen",
    searchHint: "Die Ergebnisse erscheinen beim Tippen darunter.",
    pagesNav: "Seiten der Doku",
    onThisPage: "Auf dieser Seite",
    pickerTitle: "So betreibst du den Hub",
    pickerNote: "Die Befehle auf allen Seiten richten sich nach dieser Auswahl.",
    pickerNoJs: "Diese Seite beschreibt mehrere Arten, den Hub zu betreiben. Jede steht unter ihrem Namen.",
    pager: "Vorherige und nächste Seite",
    previous: "Zurück",
    next: "Weiter",
    edit: "Diese Seite auf GitHub bearbeiten",
    viewMd: "Als Markdown ansehen",
    source: "Quelle",
    fallback: "Diese Seite gibt es noch nicht auf Deutsch. Hier ist die englische Fassung.",
    fallbackMd: "Diese Seite gibt es noch nicht auf Deutsch; der Text ist die englische Fassung.",
  },
};

const esc = (s) => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

/** GitHub's heading anchors: lower case, punctuation removed, each space a hyphen, -1/-2 for repeats. */
function slugify(text, seen) {
  const base = text
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}\p{Pc} -]/gu, "")
    .replace(/ /g, "-");
  let slug = base;
  let n = seen.get(base) ?? 0;
  if (n > 0) slug = `${base}-${n}`;
  while (seen.has(slug) && slug !== base) slug = `${base}-${++n}`;
  seen.set(base, n + 1);
  if (slug !== base) seen.set(slug, 1);
  return slug;
}

function inlineText(token) {
  return (token.children ?? [])
    .filter((t) => t.type === "text" || t.type === "code_inline" || t.type === "html_inline")
    .map((t) => t.content)
    .join("");
}

/** A path of the build (/docs/x/, /download/) → its public address. */
export function publicUrl(path) {
  if (path === "/docs" || path.startsWith("/docs/")) return DOCS_SITE + (path.slice(5) || "/");
  return SITE + path;
}

/** A path of the build → the link to it from a page on the docs host. */
function docsHostPath(path) {
  if (path === "/docs" || path.startsWith("/docs/")) return path.slice(5) || "/";
  return path;
}

/**
 * Rewrites the root-relative links of a docs page for the docs host: /docs/x/ becomes /x/,
 * the site's own pages (/, /#features, /download/, /privacy/, /plus/, /de/...) become absolute links to the
 * site, and shared files (/assets/, /fonts/, /theme.js) stay as they are (the docs Worker
 * serves them from the same build).
 */
function forDocsHost(html) {
  return html
    .replace(/(href|src|data-search-index)="(\/[^"]*)"/g, (whole, attr, path) => {
      if (path === "/docs" || path.startsWith("/docs/")) return `${attr}="${docsHostPath(path)}"`;
      if (path === "/" || path.startsWith("/#") || /^\/(download|privacy|plus|changelog|imprint|de)(\/|$)/.test(path)) return `${attr}="${SITE}${path}"`;
      return whole;
    });
}

const docsRoot = (lang) => (lang === "de" ? "/docs/de/" : "/docs/");

/** File path in docs/ (as listed in nav.json) → page URL in that language. */
export function pageUrl(file, lang = "en") {
  if (file === "index.md") return docsRoot(lang);
  return `${docsRoot(lang)}${file.replace(/\.md$/, "")}/`;
}
/** Markdown copies of a page. The first one is the canonical one. */
export function mdUrls(file, lang = "en") {
  if (file === "index.md") return [`${docsRoot(lang)}index.md`];
  const base = file.replace(/\.md$/, "");
  return [`${docsRoot(lang)}${base}.md`, `${docsRoot(lang)}${base}/index.md`];
}

function parseFrontmatter(raw, file) {
  const m = /^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$/.exec(raw);
  const data = {};
  let body = raw;
  if (m) {
    body = m[2];
    for (const line of m[1].split(/\r?\n/)) {
      const kv = /^([a-zA-Z_]+):\s*(.*?)\s*(#.*)?$/.exec(line);
      if (!kv) continue;
      let v = kv[2];
      if (/^\[.*\]$/.test(v)) v = v.slice(1, -1).split(",").map((s) => s.trim()).filter(Boolean);
      else if (/^".*"$/.test(v)) v = JSON.parse(v);
      else if (/^'.*'$/.test(v)) v = v.slice(1, -1);
      data[kv[1]] = v;
    }
  }
  const h1 = /^# (.+)$/m.exec(body);
  if (!h1) throw new Error(`docs/${file}: no "# Title" line`);
  data.title = h1[1].trim();
  body = body.slice(0, h1.index) + body.slice(h1.index + h1[0].length);
  return { data, body: body.replace(/^\s+/, "") };
}

/**
 * The pages listed in docs/nav.json, in order, with their section. In German every page of
 * nav.json is there too: from docs/de/<file> when it exists (translated), else the English
 * text under the German address with a note (fallback).
 */
export function loadNav(lang = "en") {
  const nav = JSON.parse(readFileSync(join(DOCS, "nav.json"), "utf8"));
  const deNavPath = join(DOCS, "de", "nav.json");
  const deNav = lang === "de" && existsSync(deNavPath) ? JSON.parse(readFileSync(deNavPath, "utf8")) : null;
  const sections = nav.map((s, i) => ({
    label: lang === "de" ? (deNav?.[i]?.label ?? SECTIONS_DE[s.label] ?? s.label) : s.label,
    pages: s.pages,
  }));
  const pages = [];
  for (const section of sections) {
    for (const file of section.pages) {
      const path = join(DOCS, file);
      if (!existsSync(path)) throw new Error(`docs/nav.json lists ${file}, which does not exist`);
      const translated = lang === "de" && existsSync(join(DOCS, "de", file));
      const src = translated ? `de/${file}` : file;
      const raw = readFileSync(join(DOCS, src), "utf8");
      const { data, body } = parseFrontmatter(raw, src);
      if (!data.description) throw new Error(`docs/${src}: frontmatter has no description`);
      const os = Array.isArray(data.os) ? data.os : data.os ? [data.os] : [];
      for (const id of os) if (!METHOD[id]) throw new Error(`docs/${src}: unknown method "${id}" in os:`);
      pages.push({
        file,
        src,
        lang,
        // The language of the text: English for a German page that has no translation yet.
        textLang: lang === "de" && !translated ? "en" : lang,
        fallback: lang === "de" && !translated,
        section: section.label,
        url: pageUrl(file, lang),
        title: data.title,
        sidebar: data.sidebar || data.title,
        description: data.description,
        os,
        raw,
        body,
      });
    }
  }
  return { sections, pages };
}

/** Splits a page body into plain parts and `::: os` variant parts (outside code fences). */
function splitVariants(body, file) {
  const parts = [];
  let buf = [];
  let current = null;
  let fence = null;
  const flush = () => {
    if (current) parts.push({ os: current, text: buf.join("\n") });
    else if (buf.length) parts.push({ os: null, text: buf.join("\n") });
    buf = [];
  };
  for (const line of body.split("\n")) {
    const f = /^\s*(```+|~~~+)/.exec(line);
    if (f) {
      if (!fence) fence = f[1];
      else if (line.trim().startsWith(fence)) fence = null;
    }
    if (!fence) {
      const open = /^:::\s*os\s+(.+?)\s*$/.exec(line);
      if (open) {
        if (current) throw new Error(`docs/${file}: "::: os" inside another "::: os" block`);
        flush();
        current = open[1].split(/[\s,]+/).filter(Boolean);
        for (const id of current) if (!METHOD[id]) throw new Error(`docs/${file}: unknown method "${id}"`);
        continue;
      }
      if (/^:::\s*$/.test(line) && current) {
        flush();
        current = null;
        continue;
      }
    }
    buf.push(line);
  }
  if (current) throw new Error(`docs/${file}: a "::: os" block is not closed`);
  flush();
  return parts;
}

/**
 * Resolves a link written in docs/<src> to { href, page?, anchor?, kind }. A link to another
 * page goes to that page in the language being built, whether it was written as docs/de/x.md
 * or docs/x.md.
 */
function makeResolver(pagesByFile) {
  return function resolve(file, href, { absolute = false } = {}) {
    if (/^(https?:|mailto:|tel:)/.test(href)) return { href, kind: "external" };
    // Anchors may be percent-encoded (#zur%C3%BCck): compare them decoded.
    const decode = (a) => {
      try {
        return decodeURIComponent(a);
      } catch {
        return a;
      }
    };
    if (href.startsWith("#")) return { href, kind: "self", anchor: decode(href.slice(1)) };
    const [pathPart, rawAnchor] = href.split("#");
    const anchor = rawAnchor === undefined ? undefined : decode(rawAnchor);
    if (href.startsWith("/")) {
      // Site-absolute links (e.g. /privacy/): kept, checked by check-dist.
      return { href: absolute ? publicUrl(href) : href, kind: "site" };
    }
    const fromDir = posix.dirname(`docs/${file}`);
    const target = posix.normalize(posix.join(fromDir, decodeURIComponent(pathPart)));
    if (target.startsWith("docs/") && target.endsWith(".md")) {
      const rel = target.slice(5);
      const page = pagesByFile.get(rel) ?? (rel.startsWith("de/") && pagesByFile.get(rel.slice(3))?.lang === "de" ? pagesByFile.get(rel.slice(3)) : undefined);
      if (page) {
        const url = (absolute ? publicUrl(page.url) : page.url) + (anchor ? `#${anchor}` : "");
        return { href: url, kind: "page", page, anchor };
      }
    }
    if (target.startsWith("apps/site/public/")) {
      const p = "/" + target.slice("apps/site/public/".length);
      if (!existsSync(join(REPO_ROOT, target))) return { error: `missing file ${target}` };
      return { href: absolute ? SITE + p : p, kind: "asset" };
    }
    const abs = join(REPO_ROOT, target);
    if (target.startsWith("..") || !existsSync(abs)) return { error: `link to ${href} (${target}) does not exist` };
    const kind = statSync(abs).isDirectory() ? "tree" : "blob";
    return { href: `${REPO}/${kind}/main/${target.replace(/\/$/, "")}${anchor ? `#${anchor}` : ""}`, kind: "repo" };
  };
}

function createMarkdown(resolve, lang = "en") {
  const ui = UI[lang];
  const md = new MarkdownIt({ html: false, linkify: false, typographer: false });

  // GitHub alerts and check/fix boxes: mark the blockquote before inline parsing.
  md.core.ruler.after("block", "postern_boxes", (state) => {
    const t = state.tokens;
    for (let i = 0; i < t.length; i++) {
      if (t[i].type !== "blockquote_open") continue;
      const inline = t[i + 2];
      if (t[i + 1]?.type !== "paragraph_open" || inline?.type !== "inline") continue;
      const alert = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*\n?/.exec(inline.content);
      if (alert) {
        t[i].meta = { box: alert[1].toLowerCase(), label: ui.alerts[alert[1]] };
        inline.content = inline.content.slice(alert[0].length);
        if (!inline.content.trim()) {
          // "[!NOTE]" alone on its paragraph: drop the empty paragraph.
          t.splice(i + 1, 3);
        }
        continue;
      }
      for (const [lead, box] of ui.boxes) {
        if (inline.content.startsWith(`**${lead}**`)) t[i].meta = { box };
      }
    }
  });

  const rules = md.renderer.rules;
  rules.blockquote_open = (tokens, idx, _o, env) => {
    const meta = tokens[idx].meta;
    if (!meta) return "<blockquote>\n";
    const title = meta.label ? `<p class="callout-title">${meta.label}</p>\n` : "";
    return `<div class="callout callout-${meta.box}">\n${title}`;
  };
  rules.blockquote_close = (tokens, idx) => {
    // Find the matching open token to know what we opened.
    let depth = 0;
    for (let j = idx - 1; j >= 0; j--) {
      if (tokens[j].type === "blockquote_close") depth++;
      if (tokens[j].type === "blockquote_open") {
        if (depth === 0) return tokens[j].meta ? "</div>\n" : "</blockquote>\n";
        depth--;
      }
    }
    return "</blockquote>\n";
  };

  rules.heading_open = (tokens, idx, _o, env) => {
    const tag = tokens[idx].tag;
    const text = inlineText(tokens[idx + 1]);
    const id = slugify(text, env.slugs);
    env.ids.add(id);
    if ((tag === "h2" || tag === "h3") && !env.inVariant) env.toc.push({ level: Number(tag[1]), id, text });
    env.headings.push({ id, text, level: Number(tag[1]) });
    return `<${tag} id="${esc(id)}">`;
  };
  rules.heading_close = (tokens, idx, _o, env) => {
    const h = env.headings[env.headings.length - 1];
    return ` <a class="anchor" href="#${esc(h.id)}" aria-label="${ui.anchor}">#</a></${tokens[idx].tag}>\n`;
  };

  rules.fence = (tokens, idx, _o, env) => {
    const token = tokens[idx];
    const lang = token.info.trim().split(/\s+/)[0].toLowerCase();
    const code = token.content.replace(/\n$/, "");
    let html;
    if (!PLAIN.has(lang) && hljs.getLanguage(lang)) html = hljs.highlight(code, { language: lang, ignoreIllegals: true }).value;
    else {
      if (!PLAIN.has(lang)) env.warnings.push(`unknown code language "${lang}"`);
      html = esc(code);
    }
    const label = ui.codeLabels[lang] ?? LABELS[lang] ?? (lang ? lang.toUpperCase() : "Text");
    return `<div class="code${lang === "prompt" ? " code-wrap" : ""}" data-label="${esc(label)}"><pre><code class="hljs">${html}</code></pre><button class="copy" type="button" data-copy hidden><svg class="icon" aria-hidden="true"><use href="#i-copy"/></svg><span aria-live="polite">${ui.copy}</span></button></div>\n`;
  };
  rules.code_block = (tokens, idx, o, env, self) => rules.fence(tokens, idx, o, env, self);

  rules.table_open = () => '<div class="table-wrap"><table>\n';
  rules.table_close = () => "</table></div>\n";

  const linkOpen = rules.link_open ?? ((tokens, idx, options, _env, self) => self.renderToken(tokens, idx, options));
  rules.link_open = (tokens, idx, options, env, self) => {
    const token = tokens[idx];
    const href = token.attrGet("href");
    const r = resolve(env.file, href);
    if (r.error) env.errors.push(r.error);
    else {
      token.attrSet("href", r.href);
      env.links.push({ ...r, raw: href });
      if (r.kind === "external" || r.kind === "repo") token.attrSet("rel", "noopener");
    }
    return linkOpen(tokens, idx, options, env, self);
  };
  rules.image = (tokens, idx, options, env, self) => {
    const token = tokens[idx];
    const r = resolve(env.file, token.attrGet("src"));
    if (r.error) env.errors.push(r.error);
    else token.attrSet("src", r.href);
    token.attrSet("loading", "lazy");
    token.attrSet("decoding", "async");
    return self.renderToken(tokens, idx, options);
  };
  return md;
}

const methodNames = (ids, lang = "en") => {
  const ui = UI[lang];
  const names = ids.map((id) => ui.method(id).label);
  return names.length > 1 ? `${names.slice(0, -1).join(", ")} ${ui.and} ${names.at(-1)}` : names[0];
};

/** Renders one page's body to HTML. */
function renderBody(md, page, errors) {
  const env = { file: page.src, slugs: new Map(), ids: new Set(), toc: [], headings: [], links: [], errors: [], warnings: [], inVariant: false };
  const parts = splitVariants(page.body, page.src);
  let html = "";
  let group = null;
  const closeGroup = () => {
    if (!group) return;
    if (page.os.length) {
      const missing = page.os.filter((id) => !group.covered.has(id));
      if (missing.length) env.errors.push(`a "::: os" group does not cover ${missing.join(", ")}`);
    } else {
      env.errors.push(`uses "::: os" blocks but has no os: list in its frontmatter`);
    }
    html += "</div>\n";
    group = null;
  };
  for (const part of parts) {
    if (!part.os) {
      if (!part.text.trim()) continue;
      closeGroup();
      html += md.render(part.text, env);
      continue;
    }
    if (!group) {
      group = { covered: new Set() };
      html += '<div class="os-group">\n';
    }
    for (const id of part.os) {
      if (group.covered.has(id)) env.errors.push(`method "${id}" appears twice in one "::: os" group`);
      group.covered.add(id);
    }
    env.inVariant = true;
    html += `<div class="os-variant" data-os="${part.os.join(" ")}"><p class="os-label">${esc(methodNames(part.os, page.lang))}</p>\n${md.render(part.text, env)}</div>\n`;
    env.inVariant = false;
  }
  closeGroup();
  for (const e of env.errors) errors.push(`docs/${page.src}: ${e}`);
  for (const w of env.warnings) console.warn(`docs/${page.src}: ${w}`);
  return { html, toc: env.toc, ids: env.ids, links: env.links };
}

/** The page's Markdown for readers that are not browsers: absolute links, variants labelled. */
function markdownCopy(page, resolve) {
  let fence = null;
  const lines = [];
  for (const line of page.body.split("\n")) {
    const f = /^\s*(```+|~~~+)/.exec(line);
    if (f) {
      if (!fence) fence = f[1];
      else if (line.trim().startsWith(fence)) fence = null;
    }
    if (!fence) {
      const open = /^:::\s*os\s+(.+?)\s*$/.exec(line);
      if (open) {
        lines.push(`**${methodNames(open[1].split(/[\s,]+/).filter(Boolean), page.lang)}:**`);
        continue;
      }
      if (/^:::\s*$/.test(line)) continue;
      lines.push(
        line.replace(/(!?)\[([^\]]*)\]\(([^)\s]+)\)/g, (whole, bang, text, href) => {
          const r = resolve(page.src, href, { absolute: true });
          if (r.error) return whole;
          return `${bang}[${text}](${r.kind === "self" ? publicUrl(page.url) + href : r.href})`;
        }),
      );
    } else lines.push(line);
  }
  const body = lines.join("\n").replace(/\n{3,}/g, "\n\n").trim();
  const ui = UI[page.lang];
  const note = page.fallback ? `${ui.fallbackMd}\n\n` : "";
  return `# ${page.title}\n\n> ${page.description}\n\n${ui.source}: ${publicUrl(page.url)}\n\n${note}${body}\n`;
}

function plainText(html) {
  return html
    .replace(/<p class="os-label">[\s\S]*?<\/p>/g, " ")
    .replace(/<button[\s\S]*?<\/button>/g, " ")
    .replace(/<a class="anchor"[\s\S]*?<\/a>/g, "")
    .replace(/<[^>]+>/g, " ")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, "&")
    .replace(/\s+/g, " ")
    .trim();
}

/** Search entries: one per section (the text between two h2/h3 headings). */
function searchEntries(page, html, docsHost) {
  const out = [];
  const re = /<h([23]) id="([^"]+)">([\s\S]*?)<\/h\1>/g;
  let last = { id: "", heading: "", start: 0 };
  let m;
  const push = (end) => {
    const text = plainText(html.slice(last.start, end));
    if (text || !last.id) out.push({ u: (docsHost ? docsHostPath(page.url) : page.url) + (last.id ? `#${last.id}` : ""), t: page.title, s: page.section, h: last.heading, x: text });
  };
  while ((m = re.exec(html))) {
    push(m.index);
    last = { id: m[2], heading: plainText(m[3]).replace(/\s*#$/, ""), start: m.index + m[0].length };
  }
  push(html.length);
  return out;
}

function gitDate(path) {
  try {
    return execFileSync("git", ["log", "-1", "--format=%cs", "--", path], { cwd: REPO_ROOT, encoding: "utf8" }).trim();
  } catch {
    return "";
  }
}

/**
 * The site's header, footer and brand mark (chrome.mjs), so the docs share them exactly.
 * `alt` is this page in the other language (a build path, /docs/de/x/).
 */
function siteChrome(lang, alt) {
  const parts = siteParts(lang, { alt });
  // Links to the docs host become build paths again (forDocsHost makes them relative).
  const local = (html) => html.replaceAll(`href="${DOCS_SITE}/`, 'href="/docs/');
  // The shared header and footer link to the home page's sections as /#x already, and
  // in-page references (<use href="#i-moon">) must stay as they are.
  const home = docsRoot(lang);
  const header = local(parts.header).replace(`<a href="${home}">`, `<a href="${home}" aria-current="page">`);
  return { sprite: parts.sprite, header, footer: local(parts.footer) };
}

const ICONS = `
  <symbol id="i-copy" viewBox="0 0 24 24"><g fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></g></symbol>
  <symbol id="i-search" viewBox="0 0 24 24"><g fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="11" cy="11" r="6.5"/><path d="m16 16 4.5 4.5"/></g></symbol>
  <symbol id="i-menu" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" d="M4 7h16M4 12h16M4 17h16"/></symbol>
  <symbol id="i-left" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M19 12H5m5-5-5 5 5 5"/></symbol>`;

function layout({ page, prev, next, body, toc, sections, pages, assets, translatedDe }) {
  const ui = UI[page.lang];
  const other = page.lang === "de" ? "en" : "de";
  const chrome = siteChrome(page.lang, pageUrl(page.file, other));
  // A German address without a translation points search engines at the English page.
  const canonical = publicUrl(page.fallback ? pageUrl(page.file, "en") : page.url);
  const hasBoth = translatedDe.has(page.file);
  const alternates = hasBoth
    ? [
        `<link rel="alternate" hreflang="en" href="${publicUrl(pageUrl(page.file, "en"))}">`,
        `<link rel="alternate" hreflang="de" href="${publicUrl(pageUrl(page.file, "de"))}">`,
        `<link rel="alternate" hreflang="x-default" href="${publicUrl(pageUrl(page.file, "en"))}">`,
      ].join("\n") + "\n"
    : "";
  const textLang = page.textLang !== page.lang ? ` lang="${page.textLang}"` : "";
  const title = page.file === "index.md" ? ui.titleIndex : `${page.title}${ui.titleSuffix}`;
  const nav = sections
    .map((s) => {
      const items = s.pages
        .map((f) => pages.find((p) => p.file === f))
        .map((p) => `<li><a href="${p.url}"${p === page ? ' aria-current="page"' : ""}${p.textLang !== p.lang ? ` lang="${p.textLang}"` : ""}>${esc(p.sidebar)}</a></li>`)
        .join("");
      const open = s.pages.includes(page.file);
      return `<div class="nav-group${open ? " is-current" : ""}"><p class="nav-title">${esc(s.label)}</p><ul>${items}</ul></div>`;
    })
    .join("\n");
  const tocHtml = toc.length
    ? `<nav class="docs-toc" aria-labelledby="toc-title"><p class="toc-title" id="toc-title">${ui.onThisPage}</p><ul${textLang}>${toc
        .map((h) => `<li class="toc-${h.level}"><a href="#${esc(h.id)}">${esc(h.text)}</a></li>`)
        .join("")}</ul></nav>`
    : '<div class="docs-toc" aria-hidden="true"></div>';
  const picker = page.os.length
    ? `<div class="os-picker" data-os-picker data-methods="${page.os.join(" ")}" hidden>
  <p class="os-picker-title" id="os-picker-title">${ui.pickerTitle}</p>
  <div class="os-options" role="radiogroup" aria-labelledby="os-picker-title">${page.os
    .map((id) => `<button type="button" role="radio" aria-checked="false" data-os-choice="${id}"><span class="long">${esc(ui.method(id).label)}</span><span class="short">${esc(ui.method(id).short)}</span></button>`)
    .join("")}</div>
  <p class="os-picker-note">${ui.pickerNote}</p>
</div>
<p class="os-nojs">${ui.pickerNoJs}</p>`
    : "";
  const pagerLang = (p) => (p.textLang !== p.lang ? ` lang="${p.textLang}"` : "");
  const pager = `<nav class="docs-pager" aria-label="${ui.pager}">${
    prev ? `<a class="pager-prev" href="${prev.url}" rel="prev"><span>${ui.previous}</span><span class="pager-title"${pagerLang(prev)}>${esc(prev.sidebar)}</span></a>` : "<span></span>"
  }${next ? `<a class="pager-next" href="${next.url}" rel="next"><span>${ui.next}</span><span class="pager-title"${pagerLang(next)}>${esc(next.sidebar)}</span></a>` : "<span></span>"}</nav>`;
  const fallbackNote = page.fallback ? `<div class="callout callout-note docs-fallback"><p>${ui.fallback} <a href="${pageUrl(page.file, "en")}" hreflang="en">English</a></p></div>\n` : "";
  const css = assets.css.map((href) => `<link rel="stylesheet" href="${href}">`).join("\n");
  const js = assets.js.map((src) => `<script type="module" src="${src}"></script>`).join("\n");
  const md = mdUrls(page.file, page.lang)[0];
  return `<!doctype html>
<html lang="${page.lang}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(title)}</title>
<meta name="description" content="${esc(page.description)}">
<meta name="color-scheme" content="light dark">
<meta name="theme-color" content="#fcfdff">
<link rel="canonical" href="${canonical}">
${alternates}<link rel="alternate" type="text/markdown" href="${md}" title="${ui.mdTitle}">
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<meta property="og:type" content="article">
<meta property="og:site_name" content="Postern">
<meta property="og:title" content="${esc(page.title)}">
<meta property="og:description" content="${esc(page.description)}">
<meta property="og:url" content="${publicUrl(page.url)}">
<meta property="og:image" content="${SITE}/og.png">
<meta property="og:locale" content="${page.lang === "de" ? "de_DE" : "en_US"}">
<meta name="twitter:card" content="summary_large_image">
<link rel="preload" href="/fonts/instrument-sans-latin-wght-normal.woff2" as="font" type="font/woff2" crossorigin>
<script src="/theme.js"></script>
<script src="/docs-os.js"></script>
${css}
${js}
</head>
<body class="docs-body" data-search-index="${docsRoot(page.lang)}search-index.json">
<a class="skip" href="#main">${ui.skip}</a>
${chrome.sprite.replace("</svg>", `${ICONS}\n</svg>`)}
${chrome.header}
<div class="docs-bar">
  <button class="docs-menu-btn" type="button" data-docs-menu aria-controls="docs-sidebar" aria-expanded="false" hidden><svg class="icon" aria-hidden="true"><use href="#i-menu"/></svg>${ui.menu}</button>
  <p class="docs-bar-where">${esc(page.section)}</p>
</div>
<div class="docs-shell">
  <aside class="docs-sidebar" id="docs-sidebar" aria-label="${ui.sidebar}">
    <div class="docs-search" data-search hidden>
      <label class="docs-search-box"><svg class="icon" aria-hidden="true"><use href="#i-search"/></svg><span class="sr-only">${ui.search}</span><input type="search" placeholder="${ui.search}" autocomplete="off" spellcheck="false" data-search-input aria-controls="search-results" aria-describedby="search-hint"><kbd aria-hidden="true">/</kbd></label>
      <p class="sr-only" id="search-hint">${ui.searchHint}</p>
      <div class="docs-search-results" id="search-results" role="region" aria-live="polite" data-search-results hidden></div>
    </div>
    <nav class="docs-nav" aria-label="${ui.pagesNav}">
${nav}
    </nav>
  </aside>
  <main id="main" class="docs-main">
    <article class="docs-article">
      <p class="docs-section">${esc(page.section)}</p>
      <h1${textLang}>${esc(page.title)}</h1>
      <p class="docs-lead"${textLang}>${esc(page.description)}</p>
${fallbackNote}${picker}
      <div class="docs-content"${textLang}>
${body}
      </div>
      <div class="docs-meta">
        <a href="${REPO}/edit/main/docs/${page.src}" rel="noopener">${ui.edit}</a>
        <a href="${md}">${ui.viewMd}</a>
      </div>
${pager}
    </article>
  </main>
  ${tocHtml}
</div>
${chrome.footer}
</body>
</html>
`;
}

/**
 * Builds every output file. Returns { files: Map<path, string>, errors }.
 * `assets` names the stylesheet(s) and script(s) the pages load.
 */
export function buildDocs(assets, { docsHost = true } = {}) {
  // docsHost: links for the docs host (the build); off for `vite dev`, which serves /docs/.
  const forHost = docsHost ? forDocsHost : (html) => html;
  const errors = [];
  const files = new Map();
  const built = {};
  // German first, so the English pages know which of them have a translation (hreflang).
  for (const lang of ["de", "en"]) {
    const { sections, pages } = loadNav(lang);
    const byFile = new Map(pages.map((p) => [p.file, p]));
    const resolve = makeResolver(byFile);
    const md = createMarkdown(resolve, lang);
    const rendered = pages.map((page) => ({ page, ...renderBody(md, page, errors) }));
    const idsByUrl = new Map(rendered.map((r) => [r.page.url, r.ids]));
    const translatedDe = new Set((built.de?.pages ?? pages).filter((p) => p.lang === "de" && !p.fallback).map((p) => p.file));

    for (const page of pages) {
      if (!page.fallback && page.raw.includes("—")) errors.push(`docs/${page.src}: contains an em dash`);
    }
    // Links between pages and to anchors. A German page and an English one under a German
    // address have different headings, so an anchor between them is only a warning.
    for (const r of rendered) {
      for (const link of r.links) {
        if (link.kind === "self" && link.anchor && !r.ids.has(link.anchor)) errors.push(`docs/${r.page.src}: no heading for #${link.anchor}`);
        if (link.kind === "page" && link.anchor && !idsByUrl.get(link.page.url).has(link.anchor)) {
          const problem = `docs/${r.page.src}: ${link.raw}: no heading for #${link.anchor} in docs/${link.page.src}`;
          if (r.page.fallback !== link.page.fallback) console.warn(problem);
          else errors.push(problem);
        }
      }
    }

    const search = [];
    rendered.forEach((r, i) => {
      const html = layout({ page: r.page, prev: pages[i - 1], next: pages[i + 1], body: r.html, toc: r.toc, sections, pages, assets, translatedDe });
      files.set(`${r.page.url.slice(1)}index.html`, forHost(html));
      const copy = markdownCopy(r.page, resolve);
      for (const u of mdUrls(r.page.file, lang)) files.set(u.slice(1), copy);
      r.page.markdown = copy;
      search.push(...searchEntries(r.page, r.html, docsHost));
    });
    files.set(`${docsRoot(lang).slice(1)}search-index.json`, JSON.stringify(search));
    built[lang] = { sections, pages, byFile };
  }
  const { sections, pages, byFile } = built.en;
  const dePages = built.de.pages.filter((p) => !p.fallback);

  const summary =
    "Postern is a self-hosted mail client in two parts: the Hub, one small Go server you run on your own Linux machine (Docker or systemd) or Windows machine (a Windows service), and web, desktop (macOS, Windows, Linux), iOS and Android apps that sign in to it. It connects to the mailboxes you already have (Gmail, Microsoft 365, iCloud, Yahoo, Fastmail, any IMAP/SMTP, JMAP); it is not a mail server. Unified inbox, Spaces, search, rules that run on the Hub while devices are off, phone push through the official relay or your own. No telemetry. Source-available under PolyForm Noncommercial 1.0.0. Beta: releases, installer and downloads at https://posternmail.app/download/; iPhone, iPad and Apple Watch apps in the App Store.";
  const llms = [
    "# Postern",
    "",
    `> ${summary}`,
    "",
    `Every page below is plain Markdown. The HTML pages live at the same address without \`.md\` and with a trailing slash. All pages in one file: ${DOCS_SITE}/llms-full.txt. Agents setting up a Hub start with ${publicUrl("/docs/agents.md")}.`,
    "",
    ...sections.flatMap((s) => [
      `## ${s.label}`,
      "",
      ...s.pages.map((f) => byFile.get(f)).map((p) => `- [${p.title}](${publicUrl(mdUrls(p.file)[0])}): ${p.description}`),
      "",
    ]),
    "## Optional",
    "",
    `- [Source code](${REPO}): the repository, with the developer contract in docs/dev/`,
    `- [Website](${SITE}/): the product page`,
    "",
  ].join("\n");
  files.set("llms.txt", llms);
  files.set(
    "llms-full.txt",
    [`# Postern documentation`, "", `> ${summary}`, "", `All ${pages.length} pages, in the order of the sidebar. Index: ${DOCS_SITE}/llms.txt`, "", ...pages.flatMap((p) => ["---", "", p.markdown])].join("\n"),
  );

  // Sitemaps, one per host (a sitemap lists only its own host's pages), with the date of
  // the last commit: sitemap.xml for the site, docs/sitemap.xml (served as /sitemap.xml on the
  // docs host) for the docs, and docs/robots.txt pointing at it.
  const today = new Date().toISOString().slice(0, 10);
  const sitemap = (entries) =>
    `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${entries
      .map((e) => `  <url><loc>${e.loc}</loc><lastmod>${e.date || today}</lastmod></url>`)
      .join("\n")}\n</urlset>\n`;
  files.set(
    "sitemap.xml",
    sitemap([
      { loc: `${SITE}/`, date: gitDate("apps/site/src/i18n.ts") },
      { loc: `${SITE}/download/`, date: gitDate("apps/site/src/components/Download.astro") },
      { loc: `${SITE}/plus/`, date: gitDate("apps/site/src/content/plus.en.html") },
      { loc: `${SITE}/privacy/`, date: gitDate("apps/site/src/content/privacy.en.html") },
      { loc: `${SITE}/changelog/`, date: gitDate("apps/site/src/content/changelog.en.html") },
      { loc: `${SITE}/imprint/`, date: gitDate("apps/site/src/content/imprint.en.html") },
      { loc: `${SITE}/de/`, date: gitDate("apps/site/src/i18n.ts") },
      { loc: `${SITE}/de/download/`, date: gitDate("apps/site/src/components/Download.astro") },
      { loc: `${SITE}/de/plus/`, date: gitDate("apps/site/src/content/plus.de.html") },
      { loc: `${SITE}/de/privacy/`, date: gitDate("apps/site/src/content/privacy.de.html") },
      { loc: `${SITE}/de/changelog/`, date: gitDate("apps/site/src/content/changelog.de.html") },
      { loc: `${SITE}/de/impressum/`, date: gitDate("apps/site/src/content/imprint.de.html") },
    ]),
  );
  files.set(
    "docs/sitemap.xml",
    sitemap([
      ...pages.map((p) => ({ loc: publicUrl(p.url), date: gitDate(`docs/${p.file}`) })),
      ...dePages.map((p) => ({ loc: publicUrl(p.url), date: gitDate(`docs/${p.src}`) })),
    ]),
  );
  files.set("docs/robots.txt", `User-agent: *\nAllow: /\n\nSitemap: ${DOCS_SITE}/sitemap.xml\n`);
  return { files, errors, pages };
}

