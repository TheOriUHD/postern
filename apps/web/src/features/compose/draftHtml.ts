/**
 * Draft HTML layout: [the user's text][signature block][quoted original], or, for an address
 * that puts its signature below the quoted text (bottom-posting), [text][quote][signature].
 *
 * The editor only holds the user's text. The signature and the quoted original are kept aside,
 * so switching the sender swaps the signature and the quote is sent exactly as it arrived.
 *
 * Markers are the Hub's (`hub/internal/mail/compose/prefill.go`):
 *   signature  <div class="mc-signature" data-mc-signature="…">…</div>
 *   reply      <div class="mc-quote">…</div>
 *   forward    <div class="mc-forward">…</div>
 * Older drafts from this app (`data-signature`, `data-quote`), drafts from the phone app
 * (`data-mc-tail`) and the demo's format (signature followed by a bare blockquote) still open.
 *
 * Plain string scanning, no DOM: it runs the same in the browser and in tests, and it never has
 * to understand the quoted mail — everything from the quote's first tag on is taken as is.
 */
export interface DraftParts {
  body: string;
  /** Inner HTML of the signature block; null when there is none. */
  signature: string | null;
  /** The user took the signature off this message: an empty marker is written so the Hub adds none. */
  signatureRemoved?: boolean;
  /** Quoted original or forwarded message, wrapper included, exactly as it will be sent. "" when none. */
  quote: string;
  /** The signature goes after the quote (only meaningful with a quote and a signature). */
  signatureBelow?: boolean;
}

const EMPTY_BODY = "<p></p>";
const SIG_OPEN = '<div class="mc-signature" data-mc-signature="1" data-signature="1">';
/** A span, not a div: the Hub writes "-- " into the plain-text part for a signature div, even an empty one. */
const SIG_REMOVED = '<span data-mc-signature="none"></span>';
const QUOTE_OPEN = '<div data-quote="1">';

const VOID = new Set(["area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr"]);
const RAW_TEXT = new Set(["script", "style", "textarea", "title"]);

interface TopNode {
  start: number;
  end: number;
  /** Lower-case tag name; null for text and comments. */
  tag: string | null;
  /** The opening tag as written ("" for text). */
  open: string;
}

/** Index just past the ">" that ends the tag starting at `from`, honouring quoted attribute values. */
function tagEnd(html: string, from: number): number {
  let quote = "";
  for (let i = from + 1; i < html.length; i++) {
    const ch = html[i]!;
    if (quote) {
      if (ch === quote) quote = "";
    } else if (ch === '"' || ch === "'") quote = ch;
    else if (ch === ">") return i + 1;
  }
  return html.length;
}

/**
 * Walks the top-level nodes of an HTML fragment, in order. `visit` may return false to stop
 * (the rest of the string is then not looked at).
 */
function eachTopNode(html: string, visit: (n: TopNode) => boolean | void): void {
  let i = 0;
  const n = html.length;
  while (i < n) {
    if (html[i] !== "<" || !/[a-zA-Z!/?]/.test(html[i + 1] ?? "")) {
      // Text up to the next tag.
      let j = html.indexOf("<", i + 1);
      while (j >= 0 && !/[a-zA-Z!/?]/.test(html[j + 1] ?? "")) j = html.indexOf("<", j + 1);
      const end = j < 0 ? n : j;
      if (visit({ start: i, end, tag: null, open: "" }) === false) return;
      i = end;
      continue;
    }
    if (html.startsWith("<!--", i)) {
      const close = html.indexOf("-->", i + 4);
      const end = close < 0 ? n : close + 3;
      if (visit({ start: i, end, tag: null, open: "" }) === false) return;
      i = end;
      continue;
    }
    if (html[i + 1] === "/" || html[i + 1] === "!" || html[i + 1] === "?") {
      // A stray closing tag or declaration at the top level: skip it.
      i = tagEnd(html, i);
      continue;
    }
    // An element: find where it ends.
    const start = i;
    const openEnd = tagEnd(html, i);
    const open = html.slice(i, openEnd);
    const tag = (/^<([a-zA-Z][^\s/>]*)/.exec(open)?.[1] ?? "").toLowerCase();
    // The caller may already know enough from the opening tag (a quote runs to the end).
    const peek = visit({ start, end: -1, tag, open });
    if (peek === false) return;
    let end = openEnd;
    if (!VOID.has(tag) && !/\/>$/.test(open)) {
      let depth = 1;
      let k = openEnd;
      let raw = RAW_TEXT.has(tag) ? tag : "";
      while (k < n && depth > 0) {
        if (raw) {
          const close = html.toLowerCase().indexOf(`</${raw}`, k);
          if (close < 0) {
            k = n;
            break;
          }
          k = tagEnd(html, close);
          depth--;
          raw = "";
          continue;
        }
        const lt = html.indexOf("<", k);
        if (lt < 0) {
          k = n;
          break;
        }
        if (html.startsWith("<!--", lt)) {
          const close = html.indexOf("-->", lt + 4);
          k = close < 0 ? n : close + 3;
          continue;
        }
        const next = html[lt + 1] ?? "";
        if (next === "/") {
          depth--;
          k = tagEnd(html, lt);
          continue;
        }
        if (!/[a-zA-Z]/.test(next)) {
          k = lt + 1;
          continue;
        }
        const e = tagEnd(html, lt);
        const inner = html.slice(lt, e);
        const name = (/^<([a-zA-Z][^\s/>]*)/.exec(inner)?.[1] ?? "").toLowerCase();
        k = e;
        if (VOID.has(name) || /\/>$/.test(inner)) continue;
        depth++;
        if (RAW_TEXT.has(name)) raw = name;
      }
      end = k;
    }
    i = end;
    if (peek === true) continue;
    if (visit({ start, end, tag, open }) === false) return;
  }
}

const SIGNATURE_ATTR = /\sdata-(?:mc-)?signature(?=[\s=>/])/i;
const QUOTE_ATTR = /\sdata-(?:quote|mc-tail)(?=[\s=>/])/i;
const QUOTE_CLASS = /\sclass\s*=\s*(["'])(?:(?!\1).)*\b(?:mc-quote|mc-forward|gmail_quote)\b/i;
/** "On … wrote:" / "Am … schrieb …:" or a forward header (the Hub writes English or German). */
const ATTRIBUTION = /wrote:|\bschrieb\b[^]*:\s*$|forwarded message|weitergeleitete nachricht/i;

const isSignatureTag = (open: string) => SIGNATURE_ATTR.test(open);
const isQuoteTag = (open: string) => QUOTE_ATTR.test(open) || QUOTE_CLASS.test(open);

function stripTags(html: string): string {
  return html.replace(/<[^>]*>/g, " ");
}

/** The inside of an element given as its full outer HTML. */
function innerOf(outer: string): string {
  const openEnd = tagEnd(outer, 0);
  const close = outer.lastIndexOf("</");
  return close >= openEnd ? outer.slice(openEnd, close) : "";
}

function cleanBody(html: string): string {
  const body = html.trim();
  if (!body || body === EMPTY_BODY || /^<p>\s*<br\s*\/?>\s*<\/p>$/i.test(body)) return EMPTY_BODY;
  return body;
}

/**
 * `reply`: the draft answers or forwards a message. Only then can a bare "… wrote:" line
 * followed by a blockquote be the quoted original (the demo writes it that way); in a new
 * message the same thing is something the user typed, and stays in the text.
 */
export function splitDraftHtml(html: string, opts: { reply?: boolean } = {}): DraftParts {
  if (!html || !html.trim()) return { body: EMPTY_BODY, signature: null, quote: "" };
  // Nothing that could be a marker: the whole thing is the user's text.
  if (!/data-(?:mc-)?signature|data-quote|data-mc-tail|mc-quote|mc-forward|gmail_quote|<blockquote/i.test(html)) return { body: cleanBody(html), signature: null, quote: "" };

  let bodyEnd = html.length;
  let signature: string | null = null;
  let signatureRemoved = false;
  let sigEnd = -1;
  let quoteStart = -1;
  let prev: TopNode | null = null;
  let attributed = -1;
  let attributedEnd = -1;

  eachTopNode(html, (node) => {
    if (node.tag === null) {
      if (node.end >= 0 && html.slice(node.start, node.end).trim()) prev = node;
      return;
    }
    if (node.end < 0) {
      // First look at an element: only the opening tag is known.
      if (isQuoteTag(node.open)) {
        quoteStart = node.start;
        return false;
      }
      return;
    }
    if (sigEnd < 0 && isSignatureTag(node.open)) {
      const inner = innerOf(html.slice(node.start, node.end)).trim();
      if (inner) signature = inner;
      else signatureRemoved = true;
      bodyEnd = node.start;
      sigEnd = node.end;
      return;
    }
    if (opts.reply && sigEnd < 0 && attributed < 0 && node.tag === "blockquote") {
      // The demo's format without a signature: "On … wrote:" line, then a bare blockquote.
      // A blockquote the user typed themselves has no such line and stays in the text.
      const before = prev as TopNode | null;
      if (before && before.end >= 0 && ATTRIBUTION.test(stripTags(html.slice(before.start, before.end)))) {
        attributed = before.start;
        attributedEnd = node.end;
      }
    }
    prev = node;
    return;
  });

  let quote = "";
  let signatureBelow = false;
  if (quoteStart >= 0) {
    quote = html.slice(quoteStart).trim();
    if (sigEnd < 0) {
      // A signature below the quote: the last top-level element after the quote's start.
      const below = signatureAfterQuote(quote);
      if (below) {
        quote = below.quote;
        if (below.signature) signature = below.signature;
        else signatureRemoved = true;
        signatureBelow = !!below.signature;
      }
    }
    // Without a signature block the text ends where the quote begins.
    if (sigEnd < 0) bodyEnd = quoteStart;
    else {
      // Anything left between the signature and the quote goes out with the quote.
      const between = html.slice(sigEnd, quoteStart).trim();
      if (between) quote = `${between}${quote}`;
    }
  } else if (sigEnd >= 0) {
    // Everything after the signature is the quoted original (demo format, very old drafts).
    const rest = html.slice(sigEnd).trim();
    if (rest) quote = `${QUOTE_OPEN}${rest}</div>`;
  } else if (attributed >= 0 && !html.slice(attributedEnd).trim()) {
    // Only when the blockquote ends the draft: text typed below or between the quoted
    // parts (a quote moved into the text) is the user's own and stays in the body.
    bodyEnd = attributed;
    quote = `${QUOTE_OPEN}${html.slice(attributed).trim()}</div>`;
  }

  return { body: cleanBody(html.slice(0, bodyEnd)), signature, ...(signatureRemoved ? { signatureRemoved: true } : {}), quote, ...(signatureBelow ? { signatureBelow: true } : {}) };
}

/**
 * `quote` runs from the quote's first tag to the end of the draft. When its last top-level
 * element (after the quote itself) is a signature block, that is a signature put below the
 * quoted text. A signature inside the quoted mail is nested in the quote, never top-level.
 */
function signatureAfterQuote(quote: string): { quote: string; signature: string | null } | null {
  let first = true;
  let last: TopNode | null = null;
  eachTopNode(quote, (node) => {
    if (node.tag !== null && node.end < 0) return;
    if (node.tag === null && !quote.slice(node.start, node.end).trim()) return;
    if (first) {
      first = false;
      return;
    }
    last = node;
  });
  const sig = last as TopNode | null;
  if (!sig || sig.tag === null || !isSignatureTag(sig.open)) return null;
  const inner = innerOf(quote.slice(sig.start, sig.end)).trim();
  return { quote: quote.slice(0, sig.start).trim(), signature: inner || null };
}

export function joinDraftHtml(p: DraftParts): string {
  const sig = p.signatureRemoved ? SIG_REMOVED : p.signature ? `${SIG_OPEN}${p.signature}</div>` : "";
  if (p.signatureBelow && p.quote && !p.signatureRemoved) return `${p.body}${p.quote}${sig}`;
  return `${p.body}${sig}${p.quote}`;
}

/** What is inside the quote wrapper, for showing it or for moving it into the text. */
export function quoteInner(quote: string): string {
  if (!quote) return "";
  const trimmed = quote.trim();
  if (!trimmed.startsWith("<")) return trimmed;
  let first: TopNode | null = null;
  let count = 0;
  eachTopNode(trimmed, (node) => {
    if (node.tag !== null && node.end < 0) return;
    if (node.tag === null && !trimmed.slice(node.start, node.end).trim()) return;
    count++;
    if (!first) first = node;
    return count < 2;
  });
  const only = first as TopNode | null;
  if (count === 1 && only && only.tag === "div" && isQuoteTag(only.open)) return innerOf(trimmed.slice(only.start, only.end)).trim();
  return trimmed;
}

/** Replace display URLs of inline images with cid: references (and back). */
export function mapImageSources(html: string, map: ReadonlyMap<string, string>): string {
  if (!map.size) return html;
  return html.replace(/(<img[^>]*?\ssrc=")([^"]+)(")/g, (all, a: string, src: string, b: string) => {
    const to = map.get(src) ?? map.get(decodeEntities(src));
    return to ? `${a}${to}${b}` : all;
  });
}

function decodeEntities(s: string): string {
  return s.replace(/&amp;/g, "&");
}

/**
 * HTML that is safe to drop into the editor from a quoted mail: remote pictures are replaced by
 * their description, so opening the quote for editing never loads anything from the sender.
 */
export function quoteForEditing(quote: string): string {
  return quoteInner(quote)
    .replace(/<(script|style)[^>]*>[\s\S]*?<\/\1>/gi, "")
    .replace(/<img\b[^>]*>/gi, (tag) => {
      const alt = /\salt\s*=\s*(["'])(.*?)\1/i.exec(tag)?.[2]?.trim();
      return alt ? `[${alt}]` : "";
    });
}
