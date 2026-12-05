/**
 * Everything about a message's HTML that can be decided from its text alone (no DOM, so it is
 * testable): where it is drawn, how its stylesheet is fitted to the reading pane, what stands in
 * for images that were not loaded, how colours are kept readable on a dark background, and the
 * document used for the sandboxed frame.
 *
 * The HTML arrives sanitised by the engine: an allow-list of elements, attributes, CSS
 * properties and URL schemes, applied twice (`hub/internal/mail/sanitize`). Scripts, forms,
 * frames, event handlers, remote URLs and `position: fixed` do not exist in it.
 */

// ───────────────────────────── where a message is drawn ──

/**
 * Which mail is drawn in the page (inside a shadow root) instead of the sandboxed frame.
 * Security review: docs/dev/mail-rendering-security.md.
 *  - "sanitised": every message that passes the allow-list check in the browser (`MailBody`,
 *    `mailElementProblem`, `mailCssProblem`). Anything unexpected in it — an element, attribute,
 *    URL or CSS rule the engine never emits — sends the message to the frame. Only on pages
 *    whose policy demonstrably blocks inline script (`pageBlocksInlineScript`); elsewhere
 *    (the Vite dev server) every message uses the frame.
 *  - "simple": only messages without a layout of their own; newsletters keep the frame.
 *  - "never": always the frame.
 * The frame's sandbox is the same in every case (no scripts, no same-origin).
 */
export type InlinePolicy = "sanitised" | "simple" | "never";
export const INLINE_POLICY: InlinePolicy = "sanitised";

/** Elements the engine's sanitiser can emit (its bluemonday policy), plus the <style> it puts in front. */
export const ALLOWED_TAGS: ReadonlySet<string> = new Set(
  `a abbr acronym address article aside b bdi bdo big blockquote br caption center cite code col colgroup dd del details dfn div dl dt em
   figcaption figure font footer h1 h2 h3 h4 h5 h6 header hr i img ins kbd label li main mark nav ol p pre q rp rt ruby s samp section small
   span strike strong sub summary sup table tbody td tfoot th thead time tr tt u ul var wbr style`
    .split(/\s+/)
    .filter(Boolean),
);

/** Attributes kept when a message is drawn in the page. Everything else is dropped. */
export const ALLOWED_ATTRS: ReadonlySet<string> = new Set(
  `align valign bgcolor color border cellpadding cellspacing dir lang title alt colspan rowspan face size nowrap scope abbr summary start
   reversed span frame rules clear hspace vspace noshade char charoff headers axis compact open width height type class style href src
   background target rel role aria-label data-quote data-signature`
    .split(/\s+/)
    .filter(Boolean),
);

export interface MailTraits {
  /** Brings its own layout or colours (a newsletter): shown on light "paper" in the dark theme. */
  designed: boolean;
  /** Has rules that depend on the width of the window it is shown in. */
  responsive: boolean;
  hasStyle: boolean;
}

export function mailTraits(html: string): MailTraits {
  const hasStyle = /<style\b/i.test(html);
  const responsive = hasStyle && /@(media|supports|container)\b/i.test(html);
  const tables = html.match(/<table\b/gi)?.length ?? 0;
  const styleColours = hasStyle && /<style\b[^>]*>[^<]*?(?:^|[;{\s])(?:color|background(?:-color)?)\s*:/i.test(html);
  const designed =
    /\sbgcolor\s*=/i.test(html) ||
    /\sbackground\s*=/i.test(html) ||
    /background(?:-image)?\s*:[^;"'}]*url\(/i.test(html) ||
    /<table\b[^>]*\swidth\s*=\s*["']?\d{3}/i.test(html) ||
    tables >= 3 ||
    styleColours;
  return { designed, responsive, hasStyle };
}

/** True when the policy sends this message to the sandboxed frame before it is even looked at. */
export function wantsFrame(traits: MailTraits, policy: InlinePolicy = INLINE_POLICY): boolean {
  if (policy === "never") return true;
  if (policy === "simple") return traits.designed || traits.responsive;
  return false;
}

// ───────────────────────────── images that were not loaded ──

function attrValue(attrs: string, name: string): string | undefined {
  const m = new RegExp(`(?:^|\\s)${name}\\s*=\\s*(?:"([^"]*)"|'([^']*)'|([^\\s"'>]+))`, "i").exec(attrs);
  return m ? (m[1] ?? m[2] ?? m[3] ?? "") : undefined;
}

function cssSize(raw: string | undefined): { css: string; px: number | null } | null {
  const m = /^\s*([0-9]+(?:\.[0-9]+)?)\s*(%|px)?\s*$/.exec(raw ?? "");
  if (!m) return null;
  const n = Number(m[1]);
  return m[2] === "%" ? { css: `${n}%`, px: null } : { css: `${n}px`, px: n };
}

/**
 * An <img> without a source (remote images are off, or the image could not be fetched for this
 * message) becomes a quiet box of the same size with the image's description in it, instead of
 * the browser's broken-image icon. Spacer images and images that say nothing are removed.
 */
export function tidyBlockedImages(html: string, label = "Image not loaded"): string {
  if (!/<img\b/i.test(html)) return html;
  return html.replace(/<img\b([^>]*)>/gi, (all: string, raw: string) => {
    const attrs = raw.replace(/\/\s*$/, "");
    if ((attrValue(attrs, "src") ?? "").trim()) return all;
    const alt = (attrValue(attrs, "alt") ?? "").trim();
    const w = cssSize(attrValue(attrs, "width"));
    const h = cssSize(attrValue(attrs, "height"));
    const tiny = (w?.px ?? 99) <= 2 || (h?.px ?? 99) <= 2;
    if (tiny || (!alt && !w && !h)) return "";
    const own = attrValue(attrs, "style");
    const style = [w ? `width:${w.css}` : "", h ? `height:${h.css}` : "", own ?? ""].filter(Boolean).join(";");
    const quoted = (x: string) => x.replace(/"/g, "&quot;").replace(/</g, "&lt;");
    const name = quoted(alt ? `${label}: ${alt}` : label);
    return `<span class="mc-img-off" role="img" aria-label="${name}"${style ? ` style="${quoted(style)}"` : ""}>${alt.replace(/</g, "&lt;")}</span>`;
  });
}

// ───────────────────────────── stylesheets ──

/** Index just past the string that starts at `i` (a quote character). */
function skipString(s: string, i: number): number {
  const quote = s[i];
  let j = i + 1;
  while (j < s.length) {
    if (s[j] === "\\") j += 2;
    else if (s[j] === quote) return j + 1;
    else j++;
  }
  return s.length;
}

/** First `{` at or after `i` outside strings and parentheses, or -1. */
function findOpen(s: string, i: number): number {
  let depth = 0;
  let j = i;
  while (j < s.length) {
    const c = s[j]!;
    if (c === '"' || c === "'") {
      j = skipString(s, j);
      continue;
    }
    if (c === "(") depth++;
    else if (c === ")") depth = Math.max(0, depth - 1);
    else if (c === "{" && depth === 0) return j;
    j++;
  }
  return -1;
}

/** Index of the `}` that closes the `{` at `open`, or -1. */
function findClose(s: string, open: number): number {
  let depth = 0;
  let j = open;
  while (j < s.length) {
    const c = s[j]!;
    if (c === '"' || c === "'") {
      j = skipString(s, j);
      continue;
    }
    if (c === "{") depth++;
    else if (c === "}") {
      depth--;
      if (depth === 0) return j;
    }
    j++;
  }
  return -1;
}

function splitTop(s: string, sep: string): string[] {
  const out: string[] = [];
  let depth = 0;
  let start = 0;
  let j = 0;
  while (j < s.length) {
    const c = s[j]!;
    if (c === '"' || c === "'") {
      j = skipString(s, j);
      continue;
    }
    if (c === "(" || c === "[") depth++;
    else if (c === ")" || c === "]") depth = Math.max(0, depth - 1);
    else if (c === sep && depth === 0) {
      out.push(s.slice(start, j));
      start = j + 1;
    }
    j++;
  }
  out.push(s.slice(start));
  return out;
}

export type MediaVerdict =
  /** Applies whatever the width: the rules are used as they are. */
  | { kind: "always" }
  /** Never applies here (the message's own dark mode): the rules are dropped. */
  | { kind: "never" }
  /** Not about the width of the screen (print): left as it is. */
  | { kind: "keep" }
  /** Depends on width: asked of the reading pane, not of the window. */
  | { kind: "container"; condition: string };

const LENGTH = /^[0-9]*\.?[0-9]+(px|em|rem|pt)$/;

/**
 * A message's `@media` rules are written for a window as wide as the message. Here the message
 * sits in a pane inside a much wider window, so "max-width: 600px" has to ask about the pane.
 * This turns a media query into the matching container query.
 */
export function mediaVerdict(prelude: string): MediaVerdict {
  const queries = splitTop(prelude.toLowerCase(), ",")
    .map((q) => q.trim())
    .filter(Boolean);
  if (!queries.length) return { kind: "always" };
  const conditions: string[] = [];
  let print = 0;
  let always = false;
  for (const q of queries) {
    if (/(^|\s)not(\s|$)/.test(q.replace(/\([^)]*\)/g, " "))) return { kind: "keep" };
    const type = q.replace(/\([^)]*\)/g, " ");
    if (/\b(print|speech)\b/.test(type) && !/\bscreen\b/.test(type)) {
      print++;
      continue;
    }
    const parts: string[] = [];
    let never = false;
    for (const m of q.matchAll(/\(([^()]*)\)/g)) {
      const feature = m[1]!.trim();
      if (/prefers-color-scheme/.test(feature)) {
        if (/dark/.test(feature)) never = true;
        continue;
      }
      const named = /^(min-|max-)?(?:device-)?width\s*:\s*(\S+)$/.exec(feature);
      if (named) {
        if (LENGTH.test(named[2]!)) parts.push(`(${named[1] ?? ""}width: ${named[2]})`);
        continue;
      }
      // Range syntax: (width <= 600px), (400px <= width <= 700px).
      if (/(^|[\s<>=])(device-)?width([\s<>=]|$)/.test(feature) && /[<>]/.test(feature) && !/[^a-z0-9.\s<>=-]/.test(feature)) {
        parts.push(`(${feature.replace(/device-width/g, "width")})`);
      }
    }
    if (never) continue;
    if (!parts.length) always = true;
    else conditions.push(parts.join(" and "));
  }
  if (always) return { kind: "always" };
  if (!conditions.length) return print ? { kind: "keep" } : { kind: "never" };
  if (conditions.length === 1) return { kind: "container", condition: conditions[0]! };
  return { kind: "container", condition: conditions.map((c) => `(${c})`).join(" or ") };
}

/** The name of the container a message's width rules are asked of. */
export const MAIL_CONTAINER = "mcmail";

/** Selectors that reach out of the shadow root (the host, the app) or into other trees. */
const SHADOW_ESCAPE = /:host\b|::?part\b|::?slotted\b|::?shadow\b|\/deep\/|>>>|::?backdrop\b/i;

/**
 * Every selector is put under the message's own box: `html`, `body` and `:root` become the box,
 * anything else is prefixed with it, so a message's rules can never match the wrapper elements
 * around it (`.mc-root`), whose containment keeps it inside its box.
 */
function scopeSelector(selector: string, scope: string): string {
  return splitTop(selector, ",")
    .map((part) => {
      let s = part.trim();
      if (!s) return "";
      if (SHADOW_ESCAPE.test(s)) return "";
      s = s.replace(/:root\b/gi, scope).replace(/(^|[\s>+~(])(?:html|body)(?![\w-])/gi, `$1${scope}`);
      // "html body" named the same box twice.
      const twice = new RegExp(`${escapeRe(scope)}\\s*>?\\s*${escapeRe(scope)}`, "g");
      s = s.replace(twice, scope);
      const own = s.startsWith(scope) && !/^[\w-]/.test(s.slice(scope.length));
      return own ? s : `${scope} ${s}`;
    })
    .filter(Boolean)
    .join(",");
}

function escapeRe(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

/**
 * Fit a message's stylesheet to the place it is drawn in: `html` / `body` / `:root` mean the
 * message's own box, width queries ask the reading pane, and at-rules other than `@media` and
 * `@supports` are dropped.
 */
export function scopeMailCss(css: string, scope = ".mc-body", depth = 0): string {
  let out = "";
  let i = 0;
  while (i < css.length) {
    const open = findOpen(css, i);
    if (open < 0) break;
    const prelude = css
      .slice(i, open)
      .replace(/^[\s;}]+/, "")
      .trim();
    const close = findClose(css, open);
    const body = css.slice(open + 1, close < 0 ? css.length : close);
    i = close < 0 ? css.length : close + 1;
    if (!prelude) continue;
    if (prelude.startsWith("@")) {
      const m = /^@([a-z-]+)\s*([\s\S]*)$/i.exec(prelude);
      const name = m?.[1]?.toLowerCase();
      const rest = (m?.[2] ?? "").trim();
      if (depth >= 4) continue;
      if (name === "media") {
        const inner = scopeMailCss(body, scope, depth + 1);
        if (!inner) continue;
        const v = mediaVerdict(rest);
        if (v.kind === "always") out += inner;
        else if (v.kind === "keep") out += `@media ${rest}{${inner}}`;
        else if (v.kind === "container") out += `@container ${MAIL_CONTAINER} ${v.condition}{${inner}}`;
      } else if (name === "supports") {
        const inner = scopeMailCss(body, scope, depth + 1);
        if (inner) out += `@supports ${rest}{${inner}}`;
      }
      continue;
    }
    const selector = scopeSelector(prelude, scope);
    if (selector && body.trim()) out += `${selector}{${body.trim()}}`;
  }
  return out;
}

// ───────────────────────────── the browser's own allow-list check ──
//
// Mail is drawn in the page only when every piece of it is something the engine's sanitiser
// (hub/internal/mail/sanitize) can emit. These checks run on what the browser itself parsed
// (DOM attribute values, entities already decoded) and fail closed: the first thing that is not
// on a list is a "problem" and the whole message goes to the sandboxed frame. Nothing is
// repaired here — repairing is the engine's job; anything that needs repair did not come from it.

/** CSS properties the engine keeps (sanitize/css.go allowedProps), vendor prefixes stripped. */
export const ALLOWED_CSS_PROPS: ReadonlySet<string> = new Set(
  `color background background-color background-image background-repeat background-position
   background-position-x background-position-y background-size background-clip background-origin
   border border-top border-right border-bottom border-left
   border-color border-top-color border-right-color border-bottom-color border-left-color
   border-style border-top-style border-right-style border-bottom-style border-left-style
   border-width border-top-width border-right-width border-bottom-width border-left-width
   border-radius border-top-left-radius border-top-right-radius border-bottom-left-radius border-bottom-right-radius
   border-collapse border-spacing box-shadow box-sizing caption-side clear display direction empty-cells float
   font font-family font-size font-style font-variant font-weight font-stretch font-feature-settings
   height max-height min-height width max-width min-width
   letter-spacing line-height list-style list-style-type list-style-position
   margin margin-top margin-right margin-bottom margin-left
   padding padding-top padding-right padding-bottom padding-left
   opacity outline outline-color outline-style outline-width outline-offset
   overflow overflow-x overflow-y overflow-wrap word-wrap word-break word-spacing white-space
   position top right bottom left z-index
   table-layout text-align text-align-last text-decoration text-decoration-color text-decoration-line
   text-decoration-style text-indent text-shadow text-transform text-overflow text-size-adjust
   text-underline-position hyphens tab-size unicode-bidi vertical-align visibility
   flex flex-direction flex-wrap flex-flow flex-grow flex-shrink flex-basis order
   justify-content align-items align-self align-content gap row-gap column-gap
   column-count column-width columns object-fit object-position aspect-ratio
   transform transform-origin cursor line-height-rule`
    .split(/\s+/)
    .filter(Boolean),
);

const VENDOR = /^(?:-webkit-|-moz-|-ms-|-o-|mso-|-xv-|-atsc-|-wap-|-khtml-|prince-|-ah-|-hp-|-ro-|-rim-|-tc-)+/;

/** Never in a stylesheet or style attribute, wherever they appear (lowercased, spaces removed). */
const CSS_BANNED = [
  "expression(",
  "javascript:",
  "vbscript:",
  "livescript:",
  "behavior",
  "binding",
  "@import",
  "image-set(",
  "element(",
  "cross-fade(",
  "paint(",
  "var(",
  "attr(",
  "src(",
  "-o-link",
  "data:text",
  "data:application",
  "/*",
  "*/",
  "<!--",
  "-->",
];

/** CSS text that never comes from the engine: escapes, markup, control characters. */
// eslint-disable-next-line no-control-regex -- control characters are exactly what this rejects
const CSS_BAD_CHARS = /[\\<\u0000-\u0008\u000b\u000e-\u001f\u007f]/;

const POSITION_VALUES = new Set(["static", "relative", "inherit", "initial", "unset"]);

/**
 * Image addresses a message may use: inline raster data, and this app's own image proxy and
 * attachment addresses (signed by the engine). Nothing else on this origin, nothing elsewhere.
 */
export function safeImageSrc(src: string, origin: string): boolean {
  const s = src.trim();
  if (/^data:image\/(png|gif|jpe?g|webp);base64,[a-z0-9+/=\s]*$/i.test(s)) return true;
  if (!origin || /[\\\s]/.test(s)) return false;
  let u: URL;
  try {
    u = new URL(s, `${origin}/`);
  } catch {
    return false;
  }
  if (u.origin !== origin || u.username || u.password) return false;
  return u.pathname === "/api/v1/proxy/image" || /^\/api\/v1\/attachments\/[^/]+$/.test(u.pathname);
}

/** Links a message may carry: the web, mail and phone numbers. */
export function safeHref(href: string): boolean {
  const s = href.trim();
  if (!/^(https?:|mailto:|tel:)/i.test(s)) return false;
  if (/^https?:/i.test(s)) {
    try {
      return !!new URL(s).host;
    } catch {
      return false;
    }
  }
  return true;
}

function quotesClosed(v: string): boolean {
  let quote = "";
  for (const c of v) {
    if (quote) {
      if (c === quote) quote = "";
    } else if (c === '"' || c === "'") quote = c;
  }
  return !quote;
}

function cssUrlsProblem(value: string, origin: string): string | null {
  const low = value.toLowerCase();
  let i = 0;
  for (;;) {
    const j = low.indexOf("url(", i);
    if (j < 0) return null;
    let k = j + 4;
    while (/\s/.test(value[k] ?? "")) k++;
    let arg: string;
    const q = value[k];
    if (q === '"' || q === "'") {
      const end = value.indexOf(q, k + 1);
      if (end < 0) return "unclosed url()";
      arg = value.slice(k + 1, end);
      k = end + 1;
      while (/\s/.test(value[k] ?? "")) k++;
      if (value[k] !== ")") return "unclosed url()";
    } else {
      const end = value.indexOf(")", k);
      if (end < 0) return "unclosed url()";
      arg = value.slice(k, end).trim();
      k = end;
    }
    if (!safeImageSrc(arg, origin)) return `url(${arg})`;
    i = k + 1;
  }
}

/** First thing wrong with a declaration list ("a: b; c: d"), or null when all of it is allowed. */
export function cssDeclarationsProblem(block: string, origin: string): string | null {
  if (CSS_BAD_CHARS.test(block)) return "character";
  if (/[{}]/.test(block)) return "brace";
  const compact = block.toLowerCase().replace(/\s+/g, "");
  for (const t of CSS_BANNED) if (compact.includes(t)) return t;
  for (const decl of splitTop(block, ";")) {
    if (!decl.trim()) continue;
    const colon = decl.indexOf(":");
    if (colon < 0) return "declaration";
    const prop = decl.slice(0, colon).trim().toLowerCase();
    let value = decl.slice(colon + 1).trim();
    if (!/^-?[a-z][a-z0-9-]*$/.test(prop) || !ALLOWED_CSS_PROPS.has(prop.replace(VENDOR, ""))) return `property ${prop}`;
    value = value.replace(/!\s*important\s*$/i, "").trim();
    if (!value) return `empty ${prop}`;
    if (!quotesClosed(value)) return "quote";
    if (prop.replace(VENDOR, "") === "position" && !POSITION_VALUES.has(value.toLowerCase())) return `position ${value}`;
    const bad = cssUrlsProblem(value, origin);
    if (bad) return bad;
  }
  return null;
}

/**
 * First thing wrong with a message's stylesheet, or null when every rule is one the engine
 * emits: plain rules (selectors that stay inside the message) and `@media` / `@supports`
 * blocks of them, with allowed declarations only.
 */
export function mailCssProblem(css: string, origin: string, depth = 0): string | null {
  if (CSS_BAD_CHARS.test(css)) return "character";
  let i = 0;
  while (i < css.length) {
    const open = findOpen(css, i);
    if (open < 0) {
      if (css.slice(i).replace(/[\s;]+/g, "")) return "text outside a rule";
      return null;
    }
    const close = findClose(css, open);
    if (close < 0) return "unclosed block";
    const prelude = css.slice(i, open).replace(/^[\s;]+/, "").trim();
    const body = css.slice(open + 1, close);
    i = close + 1;
    if (!prelude) return "empty selector";
    if (/[{};]/.test(prelude) || prelude.includes("}")) return "selector";
    const lowPrelude = prelude.toLowerCase().replace(/\s+/g, "");
    for (const t of CSS_BANNED) if (lowPrelude.includes(t)) return t;
    if (lowPrelude.includes("url(")) return "url in selector";
    if (prelude.startsWith("@")) {
      const name = /^@([a-z-]+)/i.exec(prelude)?.[1]?.toLowerCase();
      if ((name !== "media" && name !== "supports") || depth >= 3) return `@${name ?? "?"}`;
      const inner = mailCssProblem(body, origin, depth + 1);
      if (inner) return inner;
      continue;
    }
    if (prelude.includes("@")) return "selector";
    if (SHADOW_ESCAPE.test(prelude)) return "selector leaves the message";
    const bad = cssDeclarationsProblem(body, origin);
    if (bad) return bad;
  }
  return null;
}

/** A second look at a stylesheet before it is used in the page. */
export function mailCssIsSafe(css: string, origin = "https://app.invalid"): boolean {
  return mailCssProblem(css, origin) === null;
}

/** An element as the browser parsed it (an `Element`, or a plain object in tests). */
export interface ParsedElement {
  readonly localName: string;
  readonly namespaceURI: string | null;
  readonly attributes: ArrayLike<{ readonly name: string; readonly value: string }>;
}

const XHTML = "http://www.w3.org/1999/xhtml";
const SIZE_VALUE = /^\s*[0-9]+(\.[0-9]+)?\s*(%|px)?\s*$|^auto$/;
const CLASS_VALUE = /^[A-Za-z0-9_\- ]*$/;
const LIST_TYPE = /^(circle|disc|square|a|i|1)$/i;

/**
 * First thing about this element that the engine's sanitiser never emits, or null. `style`
 * elements are not checked here (their text goes through `mailCssProblem`).
 */
export function mailElementProblem(el: ParsedElement, origin: string): string | null {
  const tag = el.localName;
  if (el.namespaceURI !== XHTML) return `namespace ${el.namespaceURI ?? "none"}`;
  if (!ALLOWED_TAGS.has(tag) || tag === "style") return `<${tag}>`;
  for (let i = 0; i < el.attributes.length; i++) {
    const { name: raw, value } = el.attributes[i]!;
    const name = raw.toLowerCase();
    if (!ALLOWED_ATTRS.has(name)) return `${tag}[${name}]`;
    // eslint-disable-next-line no-control-regex -- control characters are exactly what this rejects
    if (/^[\s\u0000-\u001f]*(javascript|vbscript|livescript|data:text)/i.test(value)) return `${tag}[${name}] script URL`;
    switch (name) {
      case "href":
        if (tag !== "a" || !safeHref(value)) return `${tag}[href]`;
        break;
      case "src":
        if (tag !== "img" || !safeImageSrc(value, origin)) return `${tag}[src]`;
        break;
      case "background":
        if (!safeImageSrc(value, origin)) return `${tag}[background]`;
        break;
      case "style": {
        const bad = cssDeclarationsProblem(value, origin);
        if (bad) return `${tag}[style] ${bad}`;
        break;
      }
      case "class":
        if (!CLASS_VALUE.test(value)) return `${tag}[class]`;
        break;
      case "width":
      case "height":
        if (!SIZE_VALUE.test(value)) return `${tag}[${name}]`;
        break;
      case "type":
        if (!/^(ol|ul|li)$/.test(tag) || !LIST_TYPE.test(value)) return `${tag}[type]`;
        break;
      case "target":
        if (tag !== "a" || value !== "_blank") return `${tag}[target]`;
        break;
      case "rel":
        if (tag !== "a" || value !== "noopener noreferrer") return `${tag}[rel]`;
        break;
    }
  }
  return null;
}

/**
 * Makes CSS that failed the check harmless for a copy that is never shown (the frame's hidden
 * measuring copy): every function that can load something is renamed, so the browser drops the
 * declaration instead of fetching.
 */
export function neutraliseCss(css: string): string {
  return css.replace(/(url|image-set|-webkit-image-set|src|cross-fade|element|paint|expression)\s*\(/gi, "x-blocked(").replace(/@import/gi, "@x-blocked");
}

// ───────────────────────────── the page's script policy ──

/**
 * Drawing mail in the page is only allowed when the page's Content-Security-Policy is proven to
 * block inline script: a probe element with an inline handler is clicked, and the handler must
 * not run. On the Hub and the device engine the policy comes from `webui.CSP`; on a server
 * without it (the Vite dev server, a proxy that strips headers) every message uses the frame.
 */
let inlineScriptProbe: boolean | null = null;

export function pageBlocksInlineScript(): boolean {
  if (inlineScriptProbe !== null) return inlineScriptProbe;
  if (typeof document === "undefined" || typeof window === "undefined") return false;
  const key = "__mcInlineScriptProbe";
  const w = window as unknown as Record<string, unknown>;
  try {
    delete w[key];
    const el = document.createElement("div");
    el.setAttribute("onclick", `window.${key}=1`);
    el.click();
    inlineScriptProbe = w[key] !== 1;
  } catch {
    inlineScriptProbe = false;
  } finally {
    try {
      delete w[key];
    } catch {
      /* nothing to clean */
    }
  }
  return inlineScriptProbe;
}

/** Where a message is drawn, from the policy and the page's script protection. */
export function inlineAllowed(policy: InlinePolicy, scriptBlocked: boolean): boolean {
  return policy !== "never" && scriptBlocked;
}

// ───────────────────────────── colours on a dark background ──

export interface Rgb {
  r: number;
  g: number;
  b: number;
  a: number;
}

const NAMED: Record<string, string> = {
  black: "#000000",
  white: "#ffffff",
  gray: "#808080",
  grey: "#808080",
  silver: "#c0c0c0",
  dimgray: "#696969",
  dimgrey: "#696969",
  darkgray: "#a9a9a9",
  darkgrey: "#a9a9a9",
  lightgray: "#d3d3d3",
  lightgrey: "#d3d3d3",
  gainsboro: "#dcdcdc",
  whitesmoke: "#f5f5f5",
  snow: "#fffafa",
  ivory: "#fffff0",
  navy: "#000080",
  blue: "#0000ff",
  darkblue: "#00008b",
  midnightblue: "#191970",
  red: "#ff0000",
  darkred: "#8b0000",
  maroon: "#800000",
  green: "#008000",
  darkgreen: "#006400",
  purple: "#800080",
  indigo: "#4b0082",
  teal: "#008080",
  olive: "#808000",
  brown: "#a52a2a",
  yellow: "#ffff00",
  orange: "#ffa500",
  lime: "#00ff00",
  aqua: "#00ffff",
  cyan: "#00ffff",
  fuchsia: "#ff00ff",
  magenta: "#ff00ff",
  darkslategray: "#2f4f4f",
  darkslategrey: "#2f4f4f",
  slategray: "#708090",
  slategrey: "#708090",
};

/** Hex, rgb()/rgba() and common colour names. null for anything else (gradients, keywords). */
export function parseCssColor(value: string | null | undefined): Rgb | null {
  let v = (value ?? "").trim().toLowerCase();
  if (!v) return null;
  if (v === "transparent") return { r: 0, g: 0, b: 0, a: 0 };
  if (NAMED[v]) v = NAMED[v]!;
  let m = /^#([0-9a-f]{3,8})$/.exec(v);
  if (m) {
    const h = m[1]!;
    if (h.length === 3 || h.length === 4) {
      const [r, g, b, a] = [...h].map((c) => parseInt(c + c, 16));
      return { r: r!, g: g!, b: b!, a: a === undefined ? 1 : a / 255 };
    }
    if (h.length === 6 || h.length === 8) {
      return { r: parseInt(h.slice(0, 2), 16), g: parseInt(h.slice(2, 4), 16), b: parseInt(h.slice(4, 6), 16), a: h.length === 8 ? parseInt(h.slice(6, 8), 16) / 255 : 1 };
    }
    return null;
  }
  m = /^rgba?\(\s*([0-9.]+%?)\s*[, ]\s*([0-9.]+%?)\s*[, ]\s*([0-9.]+%?)\s*(?:[,/]\s*([0-9.]+%?)\s*)?\)$/.exec(v);
  if (m) {
    const ch = (x: string) => Math.max(0, Math.min(255, x.endsWith("%") ? (parseFloat(x) / 100) * 255 : parseFloat(x)));
    const alpha = m[4] === undefined ? 1 : m[4].endsWith("%") ? parseFloat(m[4]) / 100 : parseFloat(m[4]);
    return { r: ch(m[1]!), g: ch(m[2]!), b: ch(m[3]!), a: Math.max(0, Math.min(1, alpha)) };
  }
  return null;
}

export function luminance(c: Pick<Rgb, "r" | "g" | "b">): number {
  const lin = (x: number) => {
    const s = x / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * lin(c.r) + 0.7152 * lin(c.g) + 0.0722 * lin(c.b);
}

export function contrast(a: Pick<Rgb, "r" | "g" | "b">, b: Pick<Rgb, "r" | "g" | "b">): number {
  const la = luminance(a);
  const lb = luminance(b);
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}

/** The dark theme's message background (tokens.css --raised). */
export const DARK_SURFACE: Rgb = { r: 33, g: 34, b: 40, a: 1 };

/**
 * In the dark theme a simple message takes the app's colours. A text colour the sender set stays
 * only when it can be read on the dark background (a red warning, a blue link); the usual
 * "black" and "dark grey" are dropped so the text takes the theme's colour.
 */
export function keepTextColorOnDark(value: string | null | undefined): boolean {
  const c = parseCssColor(value);
  if (!c) return true;
  if (c.a < 0.1) return true;
  return contrast(c, DARK_SURFACE) >= 4;
}

/** A light background (the usual white) would put the theme's light text on white: it is dropped. Coloured and dark ones stay. */
export function keepBackgroundOnDark(value: string | null | undefined): boolean {
  const c = parseCssColor(value);
  if (!c) return true;
  if (c.a < 0.5) return true;
  return luminance(c) < 0.55;
}

/**
 * Dark theme, simple message: drop the colours that only work on white (black text, white
 * backgrounds) so the text takes the theme's colours. Used for mail drawn in the page and in the frame.
 */
export function adaptElementForDark(el: Element): void {
  const style = (el as HTMLElement).style;
  if (style && style.length) {
    if (style.color && !keepTextColorOnDark(style.color)) style.removeProperty("color");
    if (style.backgroundColor && !keepBackgroundOnDark(style.backgroundColor)) style.backgroundColor = "transparent";
  }
  const color = el.getAttribute("color");
  if (color && !keepTextColorOnDark(color)) el.removeAttribute("color");
  const bg = el.getAttribute("bgcolor");
  if (bg && !keepBackgroundOnDark(bg)) el.removeAttribute("bgcolor");
}

// ───────────────────────────── styles and the frame's document ──

/*
 * .mc-root: "contain: paint" makes the message's box the containing block of anything it
 * positions (even position:fixed) and clips it there, and "isolation" keeps its z-indexes inside:
 * nothing in a message can be drawn over the app's own controls.
 */
const PLACEHOLDER_CSS = `.mc-img-off{display:inline-flex;align-items:center;justify-content:center;box-sizing:border-box;min-width:24px;min-height:24px;max-width:100%;padding:2px 8px;overflow:hidden;vertical-align:middle;border-radius:6px;border:1px dashed color-mix(in srgb,currentColor 30%,transparent);background:color-mix(in srgb,currentColor 6%,transparent);color:var(--m-muted,#5b5e68);font:500 12px/1.3 var(--font-ui,system-ui,sans-serif);text-align:center;text-decoration:none}`;

/**
 * Base styles for a message drawn in the page. `:where()` keeps them weaker than anything the
 * message says itself. Colours follow the app's theme unless the message sits on "paper".
 */
export const MAIL_INLINE_CSS = `
:host{display:block;min-width:0}
.mc-root{container:${MAIL_CONTAINER} / inline-size;overflow-x:auto;overflow-y:hidden;contain:paint;isolation:isolate;--m-ink:var(--ink,#17181c);--m-muted:var(--muted,#5b5e68);--m-line:var(--line-strong,rgba(23,24,28,.15));--m-link:var(--accent-text,#2f5bd3)}
.mc-root.is-paper{--m-ink:#1c1d21;--m-muted:#5b5e68;--m-line:#d8d9de;--m-link:#2f5bd3;padding:14px 16px 16px;border-radius:0 0 12px 12px;overflow:hidden;background:#f3f3f5;color-scheme:light;filter:brightness(.94)}
.mc-body{display:flow-root;font:14.5px/1.6 var(--font-ui,system-ui,-apple-system,"Segoe UI",Roboto,Helvetica,Arial,sans-serif);color:var(--m-ink);overflow-wrap:anywhere;word-wrap:break-word;-webkit-text-size-adjust:100%;text-size-adjust:100%}
:where(.mc-body) img{max-width:100%;height:auto}
:where(.mc-body) table{max-width:100%}
:where(.mc-body) pre{white-space:pre-wrap}
:where(.mc-body) blockquote{margin:12px 0;padding:0 0 0 12px;border-left:3px solid var(--m-line);color:var(--m-muted)}
:where(.mc-body) a{color:var(--m-link)}
:where(.mc-body) p{margin:0 0 12px}
:where(.mc-body) p:last-child{margin-bottom:0}
.mc-hide-quote .mc-quote,.mc-hide-quote .mc-quote-head{display:none!important}
${PLACEHOLDER_CSS}
@media print{.mc-root.is-paper{padding:0;background:none;filter:none}.mc-hide-quote .mc-quote,.mc-hide-quote .mc-quote-head{display:revert!important}}
`;

/** Base styles inside the sandboxed frame (its own document: the app's tokens do not reach it). */
export const MAIL_FRAME_CSS = `
:root{color-scheme:light}
html,body{margin:0;padding:0}
body{font:14.5px/1.6 system-ui,-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;color:#17181c;word-wrap:break-word;overflow-wrap:anywhere;padding:2px 1px 6px}
img{max-width:100%;height:auto}
table{max-width:100%}
pre{white-space:pre-wrap}
blockquote{margin:12px 0;padding:0 0 0 12px;border-left:3px solid #d8d9de;color:#5b5e68}
a{color:#2f5bd3}
p{margin:0 0 12px}
p:last-child{margin-bottom:0}
${PLACEHOLDER_CSS}
`;

/** Colours for a simple message in the frame in the dark theme (the frame cannot see the app's tokens). */
export interface FrameColors {
  ink: string;
  muted: string;
  line: string;
  link: string;
}

export const DARK_FRAME_COLORS: FrameColors = { ink: "#ececf0", muted: "#9c9ea8", line: "rgba(236,236,240,.14)", link: "#8ea9fa" };

/** Only plain colour values reach the frame's style sheet. */
function safeColor(value: string, fallback: string): string {
  const v = value.trim();
  return v && /^[#a-z0-9(),.%\s-]+$/i.test(v) ? v : fallback;
}

/** Turns the frame's base styles dark: the theme's text colours on a transparent page. */
export function frameDarkCss(c: FrameColors = DARK_FRAME_COLORS): string {
  const ink = safeColor(c.ink, DARK_FRAME_COLORS.ink);
  const muted = safeColor(c.muted, DARK_FRAME_COLORS.muted);
  const line = safeColor(c.line, DARK_FRAME_COLORS.line);
  const link = safeColor(c.link, DARK_FRAME_COLORS.link);
  return `:root{color-scheme:dark;--m-muted:${muted}}html,body{background:transparent}body{color:${ink}}blockquote{border-left-color:${line};color:${muted}}a{color:${link}}`;
}

/** The document shown in the sandboxed frame. Its own policy allows styles and images only. */
export function frameDocument(html: string, origin: string, extraCss = ""): string {
  const csp = `default-src 'none'; img-src data: blob: ${origin}; media-src data: blob:; style-src 'unsafe-inline'; font-src data:`;
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${csp}"><meta name="referrer" content="no-referrer"><base target="_blank"><style>${MAIL_FRAME_CSS}${extraCss}</style></head><body>${html}</body></html>`;
}
