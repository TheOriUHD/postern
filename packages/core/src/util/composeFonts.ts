/**
 * Fonts, sizes and plain-text rules of the compose HTML subset (docs/dev/COMPOSE-HTML.md).
 * One list for every app: PosternKit and Postern.Core carry the same keys, names and stacks,
 * and the Hub checks identity fonts against them (hub/internal/mail/mailapi/fonts.go).
 */
import { htmlToText } from "./mailto";

export interface ComposeFont {
  /** What an identity stores (`Identity.composeFont`). */
  key: string;
  /** Menu name in English (translated in the apps). */
  name: string;
  /** The `font-family` value written, exactly. */
  stack: string;
}

export const COMPOSE_FONTS: readonly ComposeFont[] = [
  { key: "sans", name: "Sans Serif", stack: "Arial, Helvetica, sans-serif" },
  { key: "serif", name: "Serif", stack: "Georgia, 'Times New Roman', serif" },
  { key: "mono", name: "Fixed Width", stack: "'Courier New', Courier, monospace" },
  { key: "arial", name: "Arial", stack: "Arial, sans-serif" },
  { key: "calibri", name: "Calibri", stack: "Calibri, Carlito, sans-serif" },
  { key: "georgia", name: "Georgia", stack: "Georgia, serif" },
  { key: "helvetica", name: "Helvetica", stack: "Helvetica, Arial, sans-serif" },
  { key: "times", name: "Times New Roman", stack: "'Times New Roman', Times, serif" },
  { key: "trebuchet", name: "Trebuchet MS", stack: "'Trebuchet MS', sans-serif" },
  { key: "verdana", name: "Verdana", stack: "Verdana, Geneva, sans-serif" },
];

export interface ComposeSize {
  /** px; 0 = normal (nothing written). */
  px: number;
  name: string;
}

export const COMPOSE_SIZES: readonly ComposeSize[] = [
  { px: 12, name: "Small" },
  { px: 0, name: "Normal" },
  { px: 18, name: "Large" },
  { px: 24, name: "Huge" },
];

export function composeFontByKey(key: string | undefined | null): ComposeFont | undefined {
  return key ? COMPOSE_FONTS.find((f) => f.key === key) : undefined;
}

/** A font-family list as families: unquoted, trimmed, lower case. */
function families(value: string): string[] {
  return value
    .split(",")
    .map((f) => f.trim().replace(/^["']|["']$/g, "").trim().toLowerCase())
    .filter(Boolean);
}

/**
 * The §4 font a `font-family` value stands for: a whole stack first, then by its first family
 * (Arial and Georgia go to their own stacks, not the generic Sans Serif / Serif ones).
 */
export function composeFontForFamily(value: string): ComposeFont | undefined {
  const fam = families(value);
  if (!fam.length) return undefined;
  const whole = fam.join(",");
  const exact = COMPOSE_FONTS.find((f) => families(f.stack).join(",") === whole);
  if (exact) return exact;
  const first = fam[0];
  const matches = COMPOSE_FONTS.filter((f) => families(f.stack)[0] === first);
  return matches.find((f) => f.key !== "sans" && f.key !== "serif") ?? matches[0];
}

/** The value to write for a `font-family`: its §4 stack, or the value as written (trimmed, double quotes made single). */
export function canonicalFontFamily(value: string): string {
  const font = composeFontForFamily(value);
  if (font) return font.stack;
  return value.trim().replace(/"/g, "'");
}

/** Inline CSS for an identity's compose font (for showing the editor in it); "" for the default. */
export function composeFontStyle(font: string | undefined | null, size: number | undefined | null): string {
  const parts: string[] = [];
  const f = composeFontByKey(font);
  if (f) parts.push(`font-family:${f.stack}`);
  if (size && size > 0) parts.push(`font-size:${size}px`);
  return parts.join(";");
}

// ── plain-text compose (§7)

/** The plain-text form of a signature: "-- " and its text. "" when the signature has no text. */
export function plainSignature(signatureHtml: string | null | undefined): string {
  const text = htmlToText(signatureHtml ?? "").replace(/^\s*--\s*\n/, "").trim();
  return text ? `-- \n${text}` : "";
}

/** Every line prefixed "> " (">" alone for an empty line), as the Hub's plain prefill quotes. */
export function quotePlainLines(text: string): string {
  const t = text.replace(/\r\n?/g, "\n").replace(/^\n+|\n+$/g, "");
  if (!t) return "";
  return t
    .split("\n")
    .map((l) => (l.trimEnd() === "" ? ">" : `> ${l.trimEnd()}`))
    .join("\n");
}

/** Plain text as editor HTML: each line a paragraph (switching back to rich text). */
export function plainTextToHtml(text: string): string {
  const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  if (lines.length === 1 && !lines[0]) return "<p></p>";
  return lines.map((l) => (l ? `<p>${esc(l).replace(/ {2}/g, " &nbsp;")}</p>` : "<p></p>")).join("");
}

/** A plain-text draft's text, split into the user's text, the signature and the quoted original. */
export interface PlainDraftParts {
  body: string;
  /** "-- \n…" or "" */
  signature: string;
  /** Attribution line and "> " lines, or the forward block; "" when none. */
  quote: string;
}

const PLAIN_ATTRIBUTION = /(?:wrote:|\bschrieb\b.*:)\s*$/i;
const PLAIN_FORWARD = /^-{5,}\s*(?:forwarded message|weitergeleitete nachricht)/i;

export function splitPlainDraft(text: string, opts: { reply?: boolean } = {}): PlainDraftParts {
  const lines = (text ?? "").replace(/\r\n?/g, "\n").split("\n");
  const sigAt = lines.findIndex((l) => l === "-- ");
  const isQuoteStart = (i: number) => PLAIN_FORWARD.test(lines[i]!) || (PLAIN_ATTRIBUTION.test(lines[i]!) && /^>/.test(lines[i + 1] ?? ""));
  let quoteAt = -1;
  if (opts.reply || sigAt >= 0) {
    for (let i = sigAt >= 0 ? sigAt + 1 : 0; i < lines.length; i++) {
      if (isQuoteStart(i)) {
        quoteAt = i;
        break;
      }
    }
  }
  const trimLines = (ls: string[]) => ls.join("\n").replace(/^\n+|\s+$/g, "");
  const bodyEnd = sigAt >= 0 ? sigAt : quoteAt >= 0 ? quoteAt : lines.length;
  const body = lines.slice(0, bodyEnd).join("\n").replace(/\n+$/, "");
  const signature = sigAt >= 0 ? trimLines(lines.slice(sigAt, quoteAt >= 0 ? quoteAt : lines.length)) : "";
  const quote = quoteAt >= 0 ? lines.slice(quoteAt).join("\n").replace(/\s+$/, "") : "";
  return { body, signature: signature.startsWith("-- ") ? signature : "", quote };
}

/** The plain-text draft: the user's text, the signature, the quote, each separated by an empty line. */
export function joinPlainDraft(p: PlainDraftParts): string {
  let out = p.body.replace(/\n+$/, "");
  if (p.signature) out += `\n\n${p.signature}`;
  if (p.quote) out += `\n\n${p.quote}`;
  return out;
}
