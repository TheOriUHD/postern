import { htmlToText } from "@postern/core";

/**
 * The phone's composer edits plain text and builds the HTML body from it.
 * Everything the user typed is escaped first; only markup generated here is HTML.
 *
 * Draft layout (the Hub's, shared with the web app, hub/internal/mail/compose/prefill.go):
 *
 *   [the user's text][signature block][quoted original]
 *
 *   text       <div data-mc-body="1">…</div>   (ours: converts back to exactly the same text)
 *   signature  <div class="mc-signature" data-mc-signature="<identity id>">…</div>
 *              <span data-mc-signature="none"></span> when taken off this message
 *   reply      <div class="mc-quote">…</div>
 *   forward    <div class="mc-forward">…</div>
 *
 * Still read, never written: data-mc-signature="1" with a "-- " line and data-mc-tail (older
 * versions of this app), data-signature / data-quote (older web app), gmail_quote, and a bare
 * blockquote after an "… wrote:" line (demo).
 *
 * Formatting marks are converted only when the user switched formatting on for the message:
 *
 *   **bold**   _italic_   ~~strike~~   `code`
 *   - item / * item       bulleted list
 *   1. item               numbered list
 *   > quote               quoted line
 *
 * Without it the text is sent exactly as typed (addresses and links still become links).
 */

const BODY_OPEN = '<div data-mc-body="1">';
const SIG_REMOVED = '<span data-mc-signature="none"></span>';

export function escapeHtml(s: string): string {
  return s
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function escapeAttr(s: string): string {
  return escapeHtml(s);
}

function unescapeEntities(s: string): string {
  return s.replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, "&");
}

// One pass so an address inside a URL is not linked twice. Text is already escaped,
// so "&amp;" may appear inside URLs; quotes and angle brackets cannot.
const LINK_RE = /\b(https?:\/\/[^\s<>"']*[^\s<>"'.,;:!?)\]])|\b[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}\b/gi;

/** Links in already-escaped text; existing tags are left alone. */
function linkify(escaped: string): string {
  return escaped.replace(/(<[^>]+>)|([^<]+)/g, (_m, tag: string | undefined, text: string | undefined) => {
    if (tag) return tag;
    return (text ?? "").replace(LINK_RE, (match, url: string | undefined) =>
      url
        ? `<a href="${escapeAttr(unescapeEntities(url))}">${match}</a>`
        : `<a href="mailto:${escapeAttr(unescapeEntities(match))}">${match}</a>`,
    );
  });
}

/** Inline formatting for one already-escaped line. */
function inline(escaped: string, marks: boolean): string {
  if (!marks) return linkify(escaped);
  // Protect code spans from further formatting.
  const codes: string[] = [];
  let s = escaped.replace(/`([^`]+)`/g, (_m, code: string) => {
    codes.push(code);
    return `\u0000${codes.length - 1}\u0000`;
  });
  s = s
    .replace(/\*\*(?=\S)(.+?)(?<=\S)\*\*/g, "<strong>$1</strong>")
    .replace(/(^|[\s(])_(?=\S)(.+?)(?<=\S)_(?=$|[\s).,!?;:])/g, "$1<em>$2</em>")
    .replace(/~~(?=\S)(.+?)(?<=\S)~~/g, "<s>$1</s>");
  s = linkify(s);
  return s.replace(/\u0000(\d+)\u0000/g, (_m, i: string) => `<code>${codes[Number(i)]}</code>`);
}

/** Converts the composer's text to an HTML fragment. `marks`: also convert the formatting marks. */
export function textToComposeHtml(text: string, opts: { marks?: boolean } = {}): string {
  const marks = opts.marks === true;
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  const out: string[] = [];
  let list: "ul" | "ol" | null = null;
  let quote: string[] | null = null;

  const closeList = () => {
    if (list) out.push(`</${list}>`);
    list = null;
  };
  const closeQuote = () => {
    if (quote) {
      out.push(`<blockquote style="margin:0 0 0 .8ex;border-left:2px solid #ccc;padding-left:1ex">${quote.join("<br>")}</blockquote>`);
    }
    quote = null;
  };

  for (const raw of lines) {
    if (marks) {
      const bullet = /^\s*[-*•]\s+(.*)$/.exec(raw);
      const numbered = /^\s*\d+[.)]\s+(.*)$/.exec(raw);
      const quoted = /^\s*>\s?(.*)$/.exec(raw);
      if (bullet || numbered) {
        closeQuote();
        const kind = bullet ? "ul" : "ol";
        if (list !== kind) {
          closeList();
          out.push(`<${kind}>`);
          list = kind;
        }
        out.push(`<li>${inline(escapeHtml((bullet ?? numbered)![1]!), true)}</li>`);
        continue;
      }
      closeList();
      if (quoted) {
        quote ??= [];
        quote.push(inline(escapeHtml(quoted[1]!), true));
        continue;
      }
      closeQuote();
    }
    out.push(raw.trim() === "" ? "<div><br></div>" : `<div>${inline(escapeHtml(raw), marks)}</div>`);
  }
  closeList();
  closeQuote();
  return out.join("");
}

/** Inverse of textToComposeHtml for HTML this composer produced. */
export function composeHtmlToText(fragment: string): string {
  let s = fragment;
  s = s.replace(/<ul>([\s\S]*?)<\/ul>/g, (_m, inner: string) => inner.replace(/<li>([\s\S]*?)<\/li>/g, "<div>- $1</div>"));
  s = s.replace(/<ol>([\s\S]*?)<\/ol>/g, (_m, inner: string) => {
    let n = 0;
    return inner.replace(/<li>([\s\S]*?)<\/li>/g, (_x, item: string) => `<div>${++n}. ${item}</div>`);
  });
  s = s.replace(/<blockquote[^>]*>([\s\S]*?)<\/blockquote>/g, (_m, inner: string) =>
    inner
      .split("<br>")
      .map((l) => `<div>&gt; ${l}</div>`)
      .join(""),
  );
  s = s
    .replace(/<strong>([\s\S]*?)<\/strong>/g, "**$1**")
    .replace(/<em>([\s\S]*?)<\/em>/g, "_$1_")
    .replace(/<s>([\s\S]*?)<\/s>/g, "~~$1~~")
    .replace(/<code>([\s\S]*?)<\/code>/g, "`$1`")
    .replace(/<a [^>]*>([\s\S]*?)<\/a>/g, "$1")
    .replace(/<div><br><\/div>/g, "\n")
    .replace(/<div>([\s\S]*?)<\/div>/g, "$1\n")
    .replace(/<[^>]+>/g, "");
  return unescapeEntities(s).replace(/\n$/, "");
}

// ─────────────────────────────────────────────────────────── markers ──

const QUOTE_HINT = /mc-quote|mc-forward|gmail_quote|data-quote|data-mc-tail/i;
const QUOTE_ATTR = /\sdata-(?:quote|mc-tail)(?=[\s=>/])/i;
const QUOTE_CLASS = /\sclass\s*=\s*(["'])(?:(?!\1).)*\b(?:mc-quote|mc-forward|gmail_quote)\b/i;
const SIG_OPEN = /<(div|span)\b[^>]*\sdata-(?:mc-)?signature(?=[\s=>/])[^>]*>/i;
const RICH_TAG = /<(?:img|table|b|strong|i|em|u|a|ul|ol|h[1-6]|font|pre)\b/i;

/** Where the quoted original starts: the first element carrying one of the quote markers. */
function findQuoteStart(html: string): number {
  if (!QUOTE_HINT.test(html)) return -1;
  const re = /<div\b[^>]*>/gi;
  for (let m = re.exec(html); m; m = re.exec(html)) {
    if (QUOTE_ATTR.test(m[0]) || QUOTE_CLASS.test(m[0])) return m.index;
  }
  return -1;
}

/** Index just past the element that opens at `start` (same-name tags are counted, so nesting is fine). */
function elementEnd(html: string, start: number, tag: string): number {
  const re = new RegExp(`<(/?)${tag}\\b[^>]*>`, "gi");
  re.lastIndex = start;
  let depth = 0;
  for (let m = re.exec(html); m; m = re.exec(html)) {
    depth += m[1] ? -1 : 1;
    if (depth <= 0) return re.lastIndex;
  }
  return html.length;
}

function visibleText(html: string): string {
  return html
    .replace(/<[^>]*>/g, " ")
    .replace(/&nbsp;/g, " ")
    .replace(/(^|\s)--(\s|$)/g, " ")
    .trim();
}

export interface DraftParts {
  /** The user's text, as the editor shows it. */
  text: string;
  /** The text carries formatting marks that are converted when saving. */
  marks: boolean;
  /** The user took the signature off this message. */
  signatureOff: boolean;
  /** Quoted original or forwarded message, wrapper included, exactly as it will be sent. "" when none. */
  quoteHtml: string;
  /** An older draft whose quoted part carries its own signature: none is added. */
  quoteHasSignature: boolean;
  /** The text was formatted in another app; editing it here keeps the words, not the formatting. */
  foreign: boolean;
}

/**
 * Splits a draft's HTML back into editable text, the signature choice and the quoted original.
 * Drafts written here round-trip exactly; text from other apps is converted to plain text.
 * The quoted original is never touched: everything from its first tag on is kept as is.
 */
export function splitDraftHtml(html: string): DraftParts {
  const empty: DraftParts = { text: "", marks: false, signatureOff: false, quoteHtml: "", quoteHasSignature: false, foreign: false };
  if (!html || !html.trim()) return empty;

  let lead = html;
  let quoteHtml = "";
  let quoteHasSignature = false;

  const q = findQuoteStart(html);
  if (q >= 0) {
    lead = html.slice(0, q);
    quoteHtml = html.slice(q).trim();
    const legacy = /^<div data-mc-tail="1">(?:\s*<br\s*\/?>)?/i.exec(quoteHtml);
    if (legacy) {
      // Older versions of this app wrapped "signature + quote" as one block: take it apart.
      const close = quoteHtml.lastIndexOf("</div>");
      const inner = (close > legacy[0].length ? quoteHtml.slice(legacy[0].length, close) : quoteHtml.slice(legacy[0].length)).trim();
      const q2 = findQuoteStart(inner);
      if (q2 >= 0) {
        // The signature that sat in front of the quote is dropped: the composer adds the sender's own.
        quoteHtml = inner.slice(q2).trim();
      } else {
        quoteHasSignature = SIG_OPEN.test(inner);
        quoteHtml = inner ? `<div class="mc-quote">${inner}</div>` : "";
      }
    }
  }

  let bodyHtml = lead;
  let signatureOff = false;
  const sig = SIG_OPEN.exec(lead);
  if (sig) {
    const end = elementEnd(lead, sig.index, sig[1]!.toLowerCase());
    // Only the explicit marker means "taken off"; an empty block is a sender without a signature.
    signatureOff = /\sdata-mc-signature\s*=\s*["']none["']/i.test(sig[0]) || (sig[1]!.toLowerCase() === "span" && visibleText(lead.slice(sig.index, end)) === "");
    bodyHtml = lead.slice(0, sig.index);
    // Anything after the signature goes out with the quote (demo format: attribution + blockquote).
    const rest = lead.slice(end).trim();
    if (rest) quoteHtml = q >= 0 ? `${rest}${quoteHtml}` : `<div class="mc-quote">${rest}</div>`;
  } else if (q < 0 && !html.includes(BODY_OPEN)) {
    // No markers at all (another app's draft): a blockquote is the quoted original, from its
    // "… wrote:" line on when there is one. Text written here is never cut: a blockquote in
    // it is the user's own.
    const bq = html.search(/<blockquote/i);
    if (bq >= 0) {
      const before = html.slice(0, bq);
      const lastBlock = Math.max(before.lastIndexOf("<p"), before.lastIndexOf("<div"));
      const cut = lastBlock >= 0 && /wrote:|forwarded message/i.test(visibleText(before.slice(lastBlock))) ? lastBlock : bq;
      bodyHtml = html.slice(0, cut);
      const rest = html.slice(cut).trim();
      quoteHtml = rest ? `<div class="mc-quote">${rest}</div>` : "";
    }
  }

  const wrapped = /^\s*<div data-mc-body="1">([\s\S]*)<\/div>\s*$/.exec(bodyHtml);
  if (wrapped) {
    const inner = wrapped[1]!;
    return {
      text: composeHtmlToText(inner),
      marks: /<(?:strong|em|s|code|ul|ol|blockquote)\b/.test(inner),
      signatureOff,
      quoteHtml,
      quoteHasSignature,
      foreign: false,
    };
  }
  return { text: htmlToText(bodyHtml).trim(), marks: false, signatureOff, quoteHtml, quoteHasSignature, foreign: RICH_TAG.test(bodyHtml) };
}

/**
 * Splits what the server prepared for a reply or forward (empty paragraph, signature, quoted
 * original) so the composer owns the signature and keeps the quote untouched.
 */
export function splitPrefillHtml(html: string): { quoteHtml: string; quoteHasSignature: boolean } {
  const parts = splitDraftHtml(html);
  if (parts.quoteHtml) return { quoteHtml: parts.quoteHtml, quoteHasSignature: parts.quoteHasSignature };
  // Nothing recognizable: keep all of it, minus leading empty paragraphs.
  const rest = html.replace(/^(\s|<p>(\s|<br\s*\/?>)*<\/p>|<br\s*\/?>)+/i, "").trim();
  if (!rest) return { quoteHtml: "", quoteHasSignature: false };
  return { quoteHtml: `<div class="mc-quote">${rest}</div>`, quoteHasSignature: SIG_OPEN.test(rest) };
}

/** Full draft body: the user's text, the signature block and the quoted original, in that order. */
export function buildDraftHtml(p: {
  text: string;
  marks?: boolean;
  /** The sender's signature; leave out when the quoted part carries one already. */
  signatureHtml?: string;
  signatureId?: string | null;
  signatureOff?: boolean;
  quoteHtml?: string;
}): string {
  const body = `${BODY_OPEN}${textToComposeHtml(p.text, { marks: p.marks })}</div>`;
  let sig = "";
  if (p.signatureOff) sig = SIG_REMOVED;
  else if (p.signatureHtml?.trim()) sig = `<div class="mc-signature" data-mc-signature="${escapeAttr(p.signatureId || "1")}">${p.signatureHtml}</div>`;
  const quote = p.quoteHtml?.trim() ?? "";
  // The quote must open with its marker element, or the next split would glue the part in
  // front of the marker to the user's text.
  return `${body}${sig}${quote && findQuoteStart(quote) !== 0 ? `<div class="mc-quote">${quote}</div>` : quote}`;
}

/** Only the user's text as HTML (for checks that must not look at the signature or the quote). */
export function bodyOnlyHtml(text: string, marks: boolean): string {
  return textToComposeHtml(text, { marks });
}

/**
 * A short preview of the user's own text in a draft: never the signature or the quoted
 * original, and never more than the first few thousand characters of markup.
 */
export function draftSnippet(html: string, max = 200): string {
  if (!html) return "";
  let end = html.length;
  const q = findQuoteStart(html);
  if (q >= 0) end = q;
  const sig = SIG_OPEN.exec(end < html.length ? html.slice(0, end) : html);
  if (sig) end = sig.index;
  else if (q < 0 && !html.includes(BODY_OPEN)) {
    const bq = html.search(/<blockquote/i);
    if (bq >= 0) end = bq;
  }
  const body = html.slice(0, Math.min(end, 6000)).replace(/<[^>]*$/, "");
  return htmlToText(body).replace(/\s+/g, " ").trim().slice(0, max);
}

/** The quoted original as text a person can edit: the attribution line, then "> " lines. */
export function quoteAsEditableText(quoteHtml: string): string {
  if (!quoteHtml.trim()) return "";
  if (/mc-forward|forwarded message/i.test(quoteHtml.slice(0, 400))) return htmlToText(quoteHtml);
  const attribution = /<div class="mc-attribution">([\s\S]*?)<\/div>/i.exec(quoteHtml);
  const rest = attribution ? quoteHtml.replace(attribution[0], "") : quoteHtml;
  const quoted = htmlToText(rest)
    .split("\n")
    .map((l) => (l ? `> ${l}` : ">"))
    .join("\n");
  return attribution ? `${htmlToText(attribution[1]!)}\n${quoted}` : quoted;
}

/** A quote built on the device from text only (no markup of the original is trusted or sent). */
export function plainQuoteHtml(opts: { attribution: string; text: string }): string {
  const lines = opts.text.replace(/\r\n?/g, "\n").trimEnd().split("\n").map(escapeHtml).join("<br>\n");
  return (
    `<div class="mc-quote">\n<div class="mc-attribution">${escapeHtml(opts.attribution)}</div>\n` +
    `<blockquote type="cite" style="margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex">\n${lines}\n</blockquote>\n</div>`
  );
}
