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

const ALERTS = { NOTE: "Note", TIP: "Tip", IMPORTANT: "Important", WARNING: "Warning", CAUTION: "Caution" };
const BOXES = [
  ["Check:", "check"],
  ["If it did not work:", "fix"],
];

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
 * the site's own pages (/, /#features, /download/, /privacy/) become absolute links to the
 * site, and shared files (/assets/, /fonts/, /theme.js) stay as they are (the docs Worker
 * serves them from the same build).
 */
function forDocsHost(html) {
  return html
    .replace(/(href|src|data-search-index)="(\/[^"]*)"/g, (whole, attr, path) => {
      if (path === "/docs" || path.startsWith("/docs/")) return `${attr}="${docsHostPath(path)}"`;
      if (path === "/" || path.startsWith("/#") || /^\/(download|privacy)(\/|$)/.test(path)) return `${attr}="${SITE}${path}"`;
      return whole;
    });
}

/** File path in docs/ → page URL. */
export function pageUrl(file) {
  if (file === "index.md") return "/docs/";
  return `/docs/${file.replace(/\.md$/, "")}/`;
}
/** Markdown copies of a page. The first one is the canonical one. */
export function mdUrls(file) {
  if (file === "index.md") return ["/docs/index.md"];
  const base = file.replace(/\.md$/, "");
  return [`/docs/${base}.md`, `/docs/${base}/index.md`];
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

/** The pages listed in docs/nav.json, in order, with their section. */
export function loadNav() {
  const nav = JSON.parse(readFileSync(join(DOCS, "nav.json"), "utf8"));
  const pages = [];
  for (const section of nav) {
    for (const file of section.pages) {
      const path = join(DOCS, file);
      if (!existsSync(path)) throw new Error(`docs/nav.json lists ${file}, which does not exist`);
      const raw = readFileSync(path, "utf8");
      const { data, body } = parseFrontmatter(raw, file);
      if (!data.description) throw new Error(`docs/${file}: frontmatter has no description`);
      const os = Array.isArray(data.os) ? data.os : data.os ? [data.os] : [];
      for (const id of os) if (!METHOD[id]) throw new Error(`docs/${file}: unknown method "${id}" in os:`);
      pages.push({ file, section: section.label, url: pageUrl(file), title: data.title, sidebar: data.sidebar || data.title, description: data.description, os, raw, body });
    }
  }
  return { sections: nav, pages };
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

/** Resolves a link written in docs/<file> to { href, page?, anchor?, kind }. */
function makeResolver(pagesByFile) {
  return function resolve(file, href, { absolute = false } = {}) {
    if (/^(https?:|mailto:|tel:)/.test(href)) return { href, kind: "external" };
    if (href.startsWith("#")) return { href, kind: "self", anchor: href.slice(1) };
    const [pathPart, anchor] = href.split("#");
    if (href.startsWith("/")) {
      // Site-absolute links (e.g. /privacy/): kept, checked by check-dist.
      return { href: absolute ? publicUrl(href) : href, kind: "site" };
    }
    const fromDir = posix.dirname(`docs/${file}`);
    const target = posix.normalize(posix.join(fromDir, decodeURIComponent(pathPart)));
    if (target.startsWith("docs/") && target.endsWith(".md")) {
      const rel = target.slice(5);
      const page = pagesByFile.get(rel);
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

function createMarkdown(resolve) {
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
        t[i].meta = { box: alert[1].toLowerCase(), label: ALERTS[alert[1]] };
        inline.content = inline.content.slice(alert[0].length);
        if (!inline.content.trim()) {
          // "[!NOTE]" alone on its paragraph: drop the empty paragraph.
          t.splice(i + 1, 3);
        }
        continue;
      }
      for (const [lead, box] of BOXES) {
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
    return ` <a class="anchor" href="#${esc(h.id)}" aria-label="Link to this section">#</a></${tokens[idx].tag}>\n`;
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
    const label = LABELS[lang] ?? (lang ? lang.toUpperCase() : "Text");
    return `<div class="code${lang === "prompt" ? " code-wrap" : ""}" data-label="${esc(label)}"><pre><code class="hljs">${html}</code></pre><button class="copy" type="button" data-copy hidden><svg class="icon" aria-hidden="true"><use href="#i-copy"/></svg><span aria-live="polite">Copy</span></button></div>\n`;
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

const methodNames = (ids) => {
  const names = ids.map((id) => METHOD[id].label);
  return names.length > 1 ? `${names.slice(0, -1).join(", ")} and ${names.at(-1)}` : names[0];
};

/** Renders one page's body to HTML. */
function renderBody(md, page, errors) {
  const env = { file: page.file, slugs: new Map(), ids: new Set(), toc: [], headings: [], links: [], errors: [], warnings: [], inVariant: false };
  const parts = splitVariants(page.body, page.file);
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
    html += `<div class="os-variant" data-os="${part.os.join(" ")}"><p class="os-label">${esc(methodNames(part.os))}</p>\n${md.render(part.text, env)}</div>\n`;
    env.inVariant = false;
  }
  closeGroup();
  for (const e of env.errors) errors.push(`docs/${page.file}: ${e}`);
  for (const w of env.warnings) console.warn(`docs/${page.file}: ${w}`);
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
        lines.push(`**${methodNames(open[1].split(/[\s,]+/).filter(Boolean))}:**`);
        continue;
      }
      if (/^:::\s*$/.test(line)) continue;
      lines.push(
        line.replace(/(!?)\[([^\]]*)\]\(([^)\s]+)\)/g, (whole, bang, text, href) => {
          const r = resolve(page.file, href, { absolute: true });
          if (r.error) return whole;
          return `${bang}[${text}](${r.kind === "self" ? publicUrl(page.url) + href : r.href})`;
        }),
      );
    } else lines.push(line);
  }
  const body = lines.join("\n").replace(/\n{3,}/g, "\n\n").trim();
  return `# ${page.title}\n\n> ${page.description}\n\nSource: ${publicUrl(page.url)}\n\n${body}\n`;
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

/** Pieces of the site's own pages, so the docs share the exact header, footer and icons. */
function siteChrome() {
  const home = readFileSync(join(SITE_ROOT, "index.html"), "utf8");
  const pick = (re, what) => {
    const m = re.exec(home);
    if (!m) throw new Error(`index.html: could not find the ${what} to reuse in the docs`);
    return m[0];
  };
  const sprite = pick(/<svg class="sprite"[\s\S]*?<\/svg>/, "icon sprite");
  let header = pick(/<header class="site-header">[\s\S]*?<\/header>/, "site header");
  const footer = pick(/<footer class="site-footer">[\s\S]*?<\/footer>/, "site footer");
  // In-page links of the home page (#features) must point at the home page from here.
  // Links to the docs host become build paths again (forDocsHost makes them relative).
  const local = (html) => html.replaceAll(`href="${DOCS_SITE}/`, 'href="/docs/');
  header = local(header).replace(/href="#/g, 'href="/#').replace(/<a href="\/docs\/">/, '<a href="/docs/" aria-current="page">');
  return { sprite, header, footer: local(footer).replace(/href="#/g, 'href="/#') };
}

const ICONS = `
  <symbol id="i-search" viewBox="0 0 24 24"><g fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="11" cy="11" r="6.5"/><path d="m16 16 4.5 4.5"/></g></symbol>
  <symbol id="i-menu" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" d="M4 7h16M4 12h16M4 17h16"/></symbol>
  <symbol id="i-left" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M19 12H5m5-5-5 5 5 5"/></symbol>`;

function layout({ page, prev, next, body, toc, sections, pages, chrome, assets }) {
  const canonical = publicUrl(page.url);
  const title = page.file === "index.md" ? "Postern documentation" : `${page.title}: Postern docs`;
  const nav = sections
    .map((s) => {
      const items = s.pages
        .map((f) => pages.find((p) => p.file === f))
        .map((p) => `<li><a href="${p.url}"${p === page ? ' aria-current="page"' : ""}>${esc(p.sidebar)}</a></li>`)
        .join("");
      const open = s.pages.includes(page.file);
      return `<div class="nav-group${open ? " is-current" : ""}"><p class="nav-title">${esc(s.label)}</p><ul>${items}</ul></div>`;
    })
    .join("\n");
  const tocHtml = toc.length
    ? `<nav class="docs-toc" aria-labelledby="toc-title"><p class="toc-title" id="toc-title">On this page</p><ul>${toc
        .map((h) => `<li class="toc-${h.level}"><a href="#${esc(h.id)}">${esc(h.text)}</a></li>`)
        .join("")}</ul></nav>`
    : '<div class="docs-toc" aria-hidden="true"></div>';
  const picker = page.os.length
    ? `<div class="os-picker" data-os-picker data-methods="${page.os.join(" ")}" hidden>
  <p class="os-picker-title" id="os-picker-title">How you run the Hub</p>
  <div class="os-options" role="radiogroup" aria-labelledby="os-picker-title">${page.os
    .map((id) => `<button type="button" role="radio" aria-checked="false" data-os-choice="${id}"><span class="long">${esc(METHOD[id].label)}</span><span class="short">${esc(METHOD[id].short)}</span></button>`)
    .join("")}</div>
  <p class="os-picker-note">Commands on every page follow this choice.</p>
</div>
<p class="os-nojs">This page has instructions for several ways of running the Hub. Each is shown under its name.</p>`
    : "";
  const pager = `<nav class="docs-pager" aria-label="Previous and next page">${
    prev ? `<a class="pager-prev" href="${prev.url}" rel="prev"><span>Previous</span>${esc(prev.sidebar)}</a>` : "<span></span>"
  }${next ? `<a class="pager-next" href="${next.url}" rel="next"><span>Next</span>${esc(next.sidebar)}</a>` : "<span></span>"}</nav>`;
  const css = assets.css.map((href) => `<link rel="stylesheet" href="${href}">`).join("\n");
  const js = assets.js.map((src) => `<script type="module" src="${src}"></script>`).join("\n");
  const md = mdUrls(page.file)[0];
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(title)}</title>
<meta name="description" content="${esc(page.description)}">
<meta name="color-scheme" content="light dark">
<link rel="canonical" href="${canonical}">
<link rel="alternate" type="text/markdown" href="${md}" title="This page as Markdown">
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<meta property="og:type" content="article">
<meta property="og:site_name" content="Postern">
<meta property="og:title" content="${esc(page.title)}">
<meta property="og:description" content="${esc(page.description)}">
<meta property="og:url" content="${canonical}">
<meta property="og:image" content="${SITE}/og.png">
<meta name="twitter:card" content="summary_large_image">
<link rel="preload" href="/fonts/instrument-sans-latin-wght-normal.woff2" as="font" type="font/woff2" crossorigin>
<script src="/theme.js"></script>
<script src="/docs-os.js"></script>
${css}
${js}
</head>
<body class="docs-body" data-search-index="/docs/search-index.json">
<a class="skip" href="#main">Skip to content</a>
${chrome.sprite.replace("</svg>", `${ICONS}\n</svg>`)}
${chrome.header}
<div class="docs-bar">
  <button class="docs-menu-btn" type="button" data-docs-menu aria-controls="docs-sidebar" aria-expanded="false" hidden><svg class="icon" aria-hidden="true"><use href="#i-menu"/></svg>Menu</button>
  <p class="docs-bar-where">${esc(page.section)}</p>
</div>
<div class="docs-shell">
  <aside class="docs-sidebar" id="docs-sidebar" aria-label="Documentation">
    <div class="docs-search" data-search hidden>
      <label class="docs-search-box"><svg class="icon" aria-hidden="true"><use href="#i-search"/></svg><span class="sr-only">Search the docs</span><input type="search" placeholder="Search the docs" autocomplete="off" spellcheck="false" data-search-input aria-controls="search-results" aria-describedby="search-hint"><kbd aria-hidden="true">/</kbd></label>
      <p class="sr-only" id="search-hint">Results appear below as you type.</p>
      <div class="docs-search-results" id="search-results" role="region" aria-live="polite" data-search-results hidden></div>
    </div>
    <nav class="docs-nav" aria-label="Docs pages">
${nav}
    </nav>
  </aside>
  <main id="main" class="docs-main">
    <article class="docs-article">
      <p class="docs-section">${esc(page.section)}</p>
      <h1>${esc(page.title)}</h1>
      <p class="docs-lead">${esc(page.description)}</p>
${picker}
      <div class="docs-content">
${body}
      </div>
      <div class="docs-meta">
        <a href="${REPO}/edit/main/docs/${page.file}" rel="noopener">Edit this page on GitHub</a>
        <a href="${md}">View as Markdown</a>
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
  const { sections, pages } = loadNav();
  const byFile = new Map(pages.map((p) => [p.file, p]));
  const resolve = makeResolver(byFile);
  const md = createMarkdown(resolve);
  const chrome = siteChrome();
  const errors = [];
  const files = new Map();
  const rendered = pages.map((page) => ({ page, ...renderBody(md, page, errors) }));
  const idsByUrl = new Map(rendered.map((r) => [r.page.url, r.ids]));

  for (const page of pages) {
    if (page.raw.includes("—")) errors.push(`docs/${page.file}: contains an em dash`);
  }
  // Links between pages and to anchors.
  for (const r of rendered) {
    for (const link of r.links) {
      if (link.kind === "self" && link.anchor && !r.ids.has(link.anchor)) errors.push(`docs/${r.page.file}: no heading for #${link.anchor}`);
      if (link.kind === "page" && link.anchor && !idsByUrl.get(link.page.url).has(link.anchor)) errors.push(`docs/${r.page.file}: ${link.raw}: no heading for #${link.anchor} in docs/${link.page.file}`);
    }
  }

  const search = [];
  rendered.forEach((r, i) => {
    const html = layout({ page: r.page, prev: pages[i - 1], next: pages[i + 1], body: r.html, toc: r.toc, sections, pages, chrome, assets });
    files.set(r.page.url === "/docs/" ? "docs/index.html" : `${r.page.url.slice(1)}index.html`, forHost(html));
    const copy = markdownCopy(r.page, resolve);
    for (const u of mdUrls(r.page.file)) files.set(u.slice(1), copy);
    r.page.markdown = copy;
    search.push(...searchEntries(r.page, r.html, docsHost));
  });
  files.set("docs/search-index.json", JSON.stringify(search));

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
      { loc: `${SITE}/`, date: gitDate("apps/site/index.html") },
      { loc: `${SITE}/download/`, date: gitDate("apps/site/download/index.html") },
      { loc: `${SITE}/privacy/`, date: gitDate("apps/site/privacy/index.html") },
    ]),
  );
  files.set("docs/sitemap.xml", sitemap(pages.map((p) => ({ loc: publicUrl(p.url), date: gitDate(`docs/${p.file}`) }))));
  files.set("docs/robots.txt", `User-agent: *\nAllow: /\n\nSitemap: ${DOCS_SITE}/sitemap.xml\n`);
  return { files, errors, pages };
}

