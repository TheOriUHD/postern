/**
 * The compose HTML subset (docs/dev/COMPOSE-HTML.md): what every Postern editor reads and writes.
 *
 * Reading: `normalizeComposeHtml` turns what other editors and mail programs write (font tags,
 * <mark>, Gmail's indent blockquotes, <h4>…) into what the TipTap schema understands; the schema's
 * own parse rules do the rest. Pastes go through the same function.
 *
 * Writing: `toComposeHtml` serializes the editor document itself, so the output is exactly the
 * spec form (canonical span order and values, mark nesting, <li> and cells without <p>), whatever
 * TipTap's own getHTML() would have produced.
 */
import { canonicalFontFamily } from "@postern/core";
import type { JSONContent } from "@tiptap/core";

// ───────────────────────────── values ──

const NAMED_COLORS: Record<string, string> = {
  black: "#000000", white: "#ffffff", red: "#ff0000", green: "#008000", blue: "#0000ff", yellow: "#ffff00",
  orange: "#ffa500", purple: "#800080", gray: "#808080", grey: "#808080", silver: "#c0c0c0", maroon: "#800000",
  navy: "#000080", teal: "#008080", olive: "#808000", lime: "#00ff00", aqua: "#00ffff", cyan: "#00ffff",
  fuchsia: "#ff00ff", magenta: "#ff00ff", pink: "#ffc0cb", brown: "#a52a2a",
};

const hex2 = (n: number) => Math.max(0, Math.min(255, Math.round(n))).toString(16).padStart(2, "0");

/** `#rrggbb` (lower case) for any CSS colour we can read; null for transparent or unknown. */
export function canonicalColor(value: string | null | undefined): string | null {
  if (!value) return null;
  const v = value.trim().toLowerCase().replace(/\s*!important$/, "");
  if (!v || v === "transparent" || v === "inherit" || v === "initial" || v === "currentcolor") return null;
  let m = /^#([0-9a-f]{3})$/.exec(v);
  if (m) return `#${[...m[1]!].map((c) => c + c).join("")}`;
  m = /^#([0-9a-f]{6})(?:[0-9a-f]{2})?$/.exec(v);
  if (m) return `#${m[1]}`;
  m = /^rgba?\(\s*([\d.]+)%?[\s,]+([\d.]+)%?[\s,]+([\d.]+)%?(?:[\s,/]+([\d.]+%?))?\s*\)$/.exec(v);
  if (m) {
    if (m[4] !== undefined && parseFloat(m[4]) === 0) return null;
    return `#${hex2(+m[1]!)}${hex2(+m[2]!)}${hex2(+m[3]!)}`;
  }
  return NAMED_COLORS[v] ?? null;
}

/** Integer px for a CSS font size (px, pt, em/rem at 16px); null when it can't be read. */
export function canonicalFontSize(value: string | null | undefined): number | null {
  if (!value) return null;
  const m = /^([\d.]+)\s*(px|pt|em|rem)?$/i.exec(value.trim());
  if (!m) return null;
  const n = parseFloat(m[1]!);
  const unit = (m[2] ?? "px").toLowerCase();
  const px = unit === "pt" ? (n * 4) / 3 : unit === "em" || unit === "rem" ? n * 16 : n;
  return px > 0 ? Math.round(px) : null;
}

/** Indent level (0–8) for a CSS length (40px a level). */
export function indentLevel(value: string | null | undefined): number {
  if (!value) return 0;
  const m = /^(-?[\d.]+)\s*(px|pt|em|rem)?$/i.exec(value.trim());
  if (!m) return 0;
  const n = parseFloat(m[1]!);
  const unit = (m[2] ?? "px").toLowerCase();
  const px = unit === "pt" ? (n * 4) / 3 : unit === "em" || unit === "rem" ? n * 16 : n;
  return Math.max(0, Math.min(8, Math.round(px / 40)));
}

export const MAX_INDENT = 8;

/** Declarations of a style attribute, in order, property names lower case. */
export function parseStyle(style: string | null | undefined): Array<[string, string]> {
  if (!style) return [];
  const out: Array<[string, string]> = [];
  for (const decl of style.split(";")) {
    const i = decl.indexOf(":");
    if (i < 0) continue;
    const prop = decl.slice(0, i).trim().toLowerCase();
    const value = decl.slice(i + 1).trim();
    if (prop && value) out.push([prop, value]);
  }
  return out;
}

export function styleValue(style: string | null | undefined, prop: string): string | undefined {
  let found: string | undefined;
  for (const [p, v] of parseStyle(style)) if (p === prop) found = v;
  return found;
}

/** The left margin of an element in levels: margin-left, the margin shorthand, or padding-left. */
function leftIndent(style: string | null): number {
  let px: string | undefined;
  for (const [p, v] of parseStyle(style)) {
    if (p === "margin-left" || p === "padding-left") px = v;
    else if (p === "margin") {
      const parts = v.split(/\s+/);
      px = parts.length === 4 ? parts[3] : parts.length >= 2 ? parts[1] : parts[0];
    }
  }
  return indentLevel(px);
}

/** `text-align` as the editor keeps it: center, right, justify or null (left). */
export function canonicalAlign(value: string | null | undefined): string | null {
  const v = (value ?? "").trim().toLowerCase();
  if (v === "center" || v === "right" || v === "justify") return v;
  if (v === "end") return "right";
  return null;
}

// ───────────────────────────── reading ──

const FONT_SIZES: Record<string, number> = { "1": 10, "2": 13, "3": 0, "4": 18, "5": 24, "6": 32, "7": 48 };
const BLOCKS = new Set(["P", "DIV", "H1", "H2", "H3", "H4", "H5", "H6", "UL", "OL", "PRE", "BLOCKQUOTE", "TABLE", "HR"]);

function rename(el: Element, tag: string): Element {
  const next = el.ownerDocument.createElement(tag);
  for (const a of [...el.attributes]) next.setAttribute(a.name, a.value);
  while (el.firstChild) next.appendChild(el.firstChild);
  el.replaceWith(next);
  return next;
}

function setStyle(el: Element, prop: string, value: string | null): void {
  const decls = parseStyle(el.getAttribute("style")).filter(([p]) => p !== prop);
  if (value !== null) decls.push([prop, value]);
  if (decls.length) el.setAttribute("style", decls.map(([p, v]) => `${p}:${v}`).join(";"));
  else el.removeAttribute("style");
}

function isGmailIndent(el: Element): boolean {
  if (el.getAttribute("type") === "cite" || /\bgmail_quote\b/.test(el.getAttribute("class") ?? "")) return false;
  const style = el.getAttribute("style") ?? "";
  const border = styleValue(style, "border") ?? styleValue(style, "border-left");
  return /^(none|0(px)?)$/i.test((border ?? "").trim()) && leftIndent(style) > 0;
}

/** Moves the children of `el` out in its place, each block indented one more level. */
function unwrapIndent(el: Element): void {
  const doc = el.ownerDocument;
  const add = (block: Element) => {
    const level = Math.min(MAX_INDENT, leftIndent(block.getAttribute("style")) + 1);
    setStyle(block, "padding-left", null);
    setStyle(block, "margin", null);
    setStyle(block, "margin-left", `${level * 40}px`);
  };
  let run: Element | null = null;
  for (const child of [...el.childNodes]) {
    if (child.nodeType === 1 && BLOCKS.has((child as Element).tagName)) {
      run = null;
      const tag = (child as Element).tagName;
      if (/^(P|DIV|H[1-6])$/.test(tag)) add(child as Element);
      el.parentNode!.insertBefore(child, el);
      continue;
    }
    if (child.nodeType === 3 && !child.textContent?.trim() && !run) {
      child.remove();
      continue;
    }
    if (!run) {
      run = doc.createElement("p");
      add(run);
      el.parentNode!.insertBefore(run, el);
    }
    run.appendChild(child);
  }
  el.remove();
}

/**
 * What another editor wrote, in the form the composer's schema reads: legacy tags renamed,
 * indents and alignments in the styles the schema parses. Works on a detached document, so it
 * runs the same in the browser and in tests.
 */
export function normalizeComposeHtml(html: string): string {
  if (!html || !/</.test(html)) return html;
  const doc = new DOMParser().parseFromString(`<!doctype html><html><body>${html}</body></html>`, "text/html");
  const body = doc.body;
  for (const el of [...body.querySelectorAll("script, style, meta, title, link, colgroup, o\\:p")]) el.remove();
  for (const el of [...body.querySelectorAll("tt, kbd, samp")]) rename(el, "code");
  for (const el of [...body.querySelectorAll("strike, del")]) rename(el, "s");
  for (const el of [...body.querySelectorAll("h4, h5, h6")]) rename(el, "h3");
  for (const el of [...body.querySelectorAll("mark")]) {
    const span = rename(el, "span");
    if (!styleValue(span.getAttribute("style"), "background-color")) setStyle(span, "background-color", "#ffff00");
  }
  for (const el of [...body.querySelectorAll("font")]) {
    const span = rename(el, "span");
    const face = span.getAttribute("face");
    const color = span.getAttribute("color");
    const size = span.getAttribute("size");
    for (const a of ["face", "color", "size"]) span.removeAttribute(a);
    const before = span.getAttribute("style");
    span.removeAttribute("style");
    if (face) setStyle(span, "font-family", face);
    if (size && FONT_SIZES[size.trim()]) setStyle(span, "font-size", `${FONT_SIZES[size.trim()]}px`);
    if (color) setStyle(span, "color", color);
    for (const [p, v] of parseStyle(before)) setStyle(span, p, v);
  }
  // Gmail and Outlook indent with a borderless blockquote; inner ones first, so levels add up.
  for (const el of [...body.querySelectorAll("blockquote")].reverse()) if (isGmailIndent(el)) unwrapIndent(el);
  for (const el of [...body.querySelectorAll("[align]")]) {
    const align = el.getAttribute("align");
    el.removeAttribute("align");
    if (el.tagName !== "IMG" && !styleValue(el.getAttribute("style"), "text-align")) setStyle(el, "text-align", align);
  }
  for (const el of [...body.querySelectorAll("[style]")]) {
    const ta = styleValue(el.getAttribute("style"), "text-align");
    if (ta && (ta === "start" || ta === "end")) setStyle(el, "text-align", ta === "end" ? "right" : null);
  }
  // A picture alone in a cell or paragraph keeps working; a <p> inside an <li> is fine for the schema.
  return body.innerHTML;
}

// ───────────────────────────── writing ──

const MARK_ORDER = ["link", "textStyle", "bold", "italic", "underline", "strike", "code", "subscript", "superscript"];
const LINK_SCHEMES = /^(https?:|mailto:|tel:)/i;

export function escapeText(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/\u00a0/g, "&nbsp;");
}

export function escapeAttr(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

/** Text outside <pre>: spaces typed in a row alternate with &nbsp; so they survive, tabs become four. */
function writeText(text: string): string {
  return escapeText(text.replace(/\t/g, "\u00a0\u00a0\u00a0\u00a0")).replace(/ {2,}/g, (run) => {
    let out = "";
    for (let i = 0; i < run.length; i++) out += i % 2 === 0 ? " " : "&nbsp;";
    return out;
  });
}

/** The span style for a textStyle mark, in the spec's order; "" when nothing differs from the default. */
export function textStyleCss(attrs: Record<string, unknown> | undefined): string {
  if (!attrs) return "";
  const decls: string[] = [];
  const family = typeof attrs.fontFamily === "string" && attrs.fontFamily.trim() ? canonicalFontFamily(attrs.fontFamily) : "";
  if (family) decls.push(`font-family:${family}`);
  const size = canonicalFontSize(typeof attrs.fontSize === "string" ? attrs.fontSize : typeof attrs.fontSize === "number" ? `${attrs.fontSize}px` : null);
  if (size) decls.push(`font-size:${size}px`);
  const color = canonicalColor(attrs.color as string | null);
  if (color) decls.push(`color:${color}`);
  const bg = canonicalColor(attrs.backgroundColor as string | null);
  if (bg) decls.push(`background-color:${bg}`);
  return decls.join(";");
}

interface OpenMark {
  key: string;
  open: string;
  close: string;
}

function marksOf(node: JSONContent): OpenMark[] {
  const marks = node.marks ?? [];
  const hasLink = marks.some((m) => m.type === "link" && LINK_SCHEMES.test(String(m.attrs?.href ?? "")));
  const out: Array<OpenMark & { rank: number }> = [];
  for (const m of marks) {
    const rank = MARK_ORDER.indexOf(m.type);
    if (rank < 0) continue;
    switch (m.type) {
      case "link": {
        const href = String(m.attrs?.href ?? "").trim();
        if (!LINK_SCHEMES.test(href)) continue;
        out.push({ rank, key: `a:${href}`, open: `<a href="${escapeAttr(href)}">`, close: "</a>" });
        break;
      }
      case "textStyle": {
        const css = textStyleCss(m.attrs);
        if (!css) continue;
        out.push({ rank, key: `span:${css}`, open: `<span style="${escapeAttr(css)}">`, close: "</span>" });
        break;
      }
      case "underline":
        if (hasLink) continue;
        out.push({ rank, key: "u", open: "<u>", close: "</u>" });
        break;
      default: {
        const tag = { bold: "b", italic: "i", strike: "s", code: "code", subscript: "sub", superscript: "sup" }[m.type]!;
        out.push({ rank, key: tag, open: `<${tag}>`, close: `</${tag}>` });
      }
    }
  }
  return out.sort((a, b) => a.rank - b.rank);
}

function writeImage(node: JSONContent): string {
  const a = node.attrs ?? {};
  const src = String(a.src ?? "");
  if (!src) return "";
  let out = `<img src="${escapeAttr(src)}"`;
  if (a.alt != null && a.alt !== "") out += ` alt="${escapeAttr(String(a.alt))}"`;
  const width = parseInt(String(a.width ?? ""), 10);
  if (width > 0) {
    out += ` width="${width}"`;
    const height = parseInt(String(a.height ?? ""), 10);
    if (height > 0) out += ` height="${height}"`;
  }
  return `${out}>`;
}

/** Inline content with marks nested in the spec's order, shared runs kept in one element. */
function writeInline(nodes: JSONContent[] | undefined): string {
  let out = "";
  const stack: OpenMark[] = [];
  for (const node of nodes ?? []) {
    const marks = marksOf(node);
    let keep = 0;
    while (keep < stack.length && keep < marks.length && stack[keep]!.key === marks[keep]!.key) keep++;
    while (stack.length > keep) out += stack.pop()!.close;
    for (const m of marks.slice(keep)) {
      out += m.open;
      stack.push(m);
    }
    if (node.type === "text") out += writeText(node.text ?? "");
    else if (node.type === "hardBreak") out += "<br>";
    else if (node.type === "image") out += writeImage(node);
  }
  while (stack.length) out += stack.pop()!.close;
  return out;
}

function isEmptyBlock(node: JSONContent): boolean {
  const c = node.content ?? [];
  return c.length === 0 || (c.length === 1 && c[0]!.type === "hardBreak");
}

function blockStyle(attrs: Record<string, unknown> | undefined): string {
  const decls: string[] = [];
  const align = canonicalAlign(attrs?.textAlign as string | null);
  if (align) decls.push(`text-align:${align}`);
  const indent = Math.max(0, Math.min(MAX_INDENT, Number(attrs?.indent ?? 0) || 0));
  if (indent) decls.push(`margin-left:${indent * 40}px`);
  return decls.length ? ` style="${decls.join(";")}"` : "";
}

/** A paragraph-like block's inline HTML, "<br>" when empty. */
function blockInline(node: JSONContent): string {
  return isEmptyBlock(node) ? "<br>" : writeInline(node.content);
}

/** Blocks inside a cell or list item, as lines. */
function flatLines(nodes: JSONContent[] | undefined): string {
  const lines: string[] = [];
  for (const n of nodes ?? []) {
    if (n.type === "paragraph" || n.type === "heading") lines.push(isEmptyBlock(n) ? "" : writeInline(n.content));
    else if (n.type === "codeBlock") lines.push(...(textOf(n).split("\n").map(writeText)));
    else lines.push(flatLines(n.content));
  }
  return lines.join("<br>");
}

function textOf(node: JSONContent): string {
  if (node.type === "text") return node.text ?? "";
  if (node.type === "hardBreak") return "\n";
  return (node.content ?? []).map(textOf).join("");
}

function writeListItem(item: JSONContent): string {
  let out = "<li>";
  let lines = 0;
  for (const child of item.content ?? []) {
    if (child.type === "paragraph" || child.type === "heading") {
      if (lines++ > 0) out += "<br>";
      out += isEmptyBlock(child) && (item.content?.length ?? 0) === 1 ? "" : writeInline(child.content);
    } else out += writeBlock(child);
  }
  return `${out}</li>`;
}

function writeCell(cell: JSONContent): string {
  const tag = cell.type === "tableHeader" ? "th" : "td";
  const a = cell.attrs ?? {};
  let attrs = "";
  const colspan = Number(a.colspan ?? 1);
  const rowspan = Number(a.rowspan ?? 1);
  if (colspan > 1) attrs += ` colspan="${colspan}"`;
  if (rowspan > 1) attrs += ` rowspan="${rowspan}"`;
  // The cell's own alignment, else one shared by all its lines.
  let align = canonicalAlign(a.textAlign as string | null);
  if (!align) {
    const aligns = new Set((cell.content ?? []).map((n) => canonicalAlign(n.attrs?.textAlign as string | null)));
    if (aligns.size === 1) align = [...aligns][0] ?? null;
  }
  if (align) attrs += ` style="text-align:${align}"`;
  const content = (cell.content ?? []).length === 1 && isEmptyBlock(cell.content![0]!) ? "" : flatLines(cell.content);
  return `<${tag}${attrs}>${content}</${tag}>`;
}

function writeBlock(node: JSONContent): string {
  switch (node.type) {
    case "paragraph":
      return `<p${blockStyle(node.attrs)}>${blockInline(node)}</p>`;
    case "heading": {
      const level = Math.max(1, Math.min(3, Number(node.attrs?.level ?? 1)));
      return `<h${level}${blockStyle(node.attrs)}>${blockInline(node)}</h${level}>`;
    }
    case "blockquote":
      return `<blockquote${node.attrs?.cite ? ' type="cite"' : ""}>${writeBlocks(node.content)}</blockquote>`;
    case "bulletList":
      return `<ul>${(node.content ?? []).map(writeListItem).join("")}</ul>`;
    case "orderedList": {
      const start = Number(node.attrs?.start ?? 1);
      return `<ol${start !== 1 && Number.isFinite(start) ? ` start="${start}"` : ""}>${(node.content ?? []).map(writeListItem).join("")}</ol>`;
    }
    case "codeBlock":
      return `<pre>${escapeText(textOf(node))}</pre>`;
    case "horizontalRule":
      return "<hr>";
    case "table":
      return `<table><tbody>${(node.content ?? []).map((row) => `<tr>${(row.content ?? []).map(writeCell).join("")}</tr>`).join("")}</tbody></table>`;
    case "image":
      return `<p>${writeImage(node)}</p>`;
    default:
      return node.content ? writeBlocks(node.content) : "";
  }
}

function writeBlocks(nodes: JSONContent[] | undefined): string {
  return (nodes ?? []).map(writeBlock).join("");
}

/** The editor document as compose HTML (§1–§3). */
export function toComposeHtml(doc: JSONContent): string {
  const blocks = doc.content ?? [];
  if (!blocks.length) return "<p><br></p>";
  return writeBlocks(blocks);
}

// ───────────────────────────── plain text ──

/** The editor document as plain text (switching to plain text): one line per paragraph. */
export function toPlainText(doc: JSONContent): string {
  const lines: string[] = [];
  const inline = (nodes: JSONContent[] | undefined): string =>
    (nodes ?? [])
      .map((n) => {
        if (n.type === "hardBreak") return "\n";
        if (n.type === "image") return n.attrs?.alt ? `[${n.attrs.alt}]` : "";
        const text = n.text ?? "";
        const link = n.marks?.find((m) => m.type === "link")?.attrs?.href as string | undefined;
        return link && link !== text && link.replace(/^mailto:/, "") !== text ? `${text} <${link}>` : text;
      })
      .join("")
      .replace(/\u00a0/g, " ");
  const walk = (nodes: JSONContent[] | undefined, prefix: string) => {
    for (const n of nodes ?? []) {
      switch (n.type) {
        case "paragraph":
        case "heading":
          for (const l of inline(n.content).split("\n")) lines.push(prefix + " ".repeat((Number(n.attrs?.indent) || 0) * 4) + l);
          break;
        case "blockquote":
          walk(n.content, `${prefix}> `);
          break;
        case "bulletList":
        case "orderedList": {
          let i = Number(n.attrs?.start ?? 1);
          for (const item of n.content ?? []) {
            const bullet = n.type === "bulletList" ? "- " : `${i++}. `;
            const start = lines.length;
            walk(item.content, prefix);
            for (let k = start; k < lines.length; k++) {
              const body = lines[k]!.slice(prefix.length);
              lines[k] = prefix + (k === start ? bullet : " ".repeat(bullet.length)) + body;
            }
          }
          break;
        }
        case "codeBlock":
          for (const l of textOf(n).split("\n")) lines.push(prefix + l);
          break;
        case "horizontalRule":
          lines.push(`${prefix}----------`);
          break;
        case "table":
          for (const row of n.content ?? []) lines.push(prefix + (row.content ?? []).map((c) => (c.content ?? []).map((p) => inline(p.content)).join(" ")).join("\t"));
          break;
        default:
          if (n.content) walk(n.content, prefix);
      }
    }
  };
  walk(doc.content, "");
  while (lines.length && !lines[lines.length - 1]!.trim()) lines.pop();
  return lines.join("\n");
}

/** Whether switching to plain text would lose anything: marks, styles, pictures, links, tables, headings. */
export function hasFormatting(doc: JSONContent): boolean {
  let found = false;
  const walk = (n: JSONContent) => {
    if (found) return;
    if (n.marks?.length) found = true;
    else if (["image", "table", "heading", "codeBlock", "horizontalRule", "blockquote", "bulletList", "orderedList"].includes(n.type ?? "")) found = true;
    else if (n.attrs?.textAlign || n.attrs?.indent) found = true;
    else n.content?.forEach(walk);
  };
  walk(doc);
  return found;
}
