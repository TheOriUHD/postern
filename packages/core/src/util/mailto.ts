import type { Address } from "@postern/protocol";
import { parseAddressList } from "./address";

export interface MailtoParts {
  to: Address[];
  cc: Address[];
  bcc: Address[];
  subject: string;
  body: string;
  inReplyTo?: string;
}

function decode(s: string): string {
  try {
    return decodeURIComponent(s.replace(/\+/g, "%20"));
  } catch {
    return s;
  }
}

/**
 * Parse a mailto: URL (RFC 6068): mailto:a@b.c,d@e.f?cc=…&bcc=…&subject=…&body=…
 * Header names are case-insensitive; repeated to/cc/bcc are merged.
 */
export function parseMailto(url: string): MailtoParts | null {
  const trimmed = url.trim();
  if (!/^mailto:/i.test(trimmed)) return null;
  const rest = trimmed.slice(7);
  const q = rest.indexOf("?");
  const pathPart = q >= 0 ? rest.slice(0, q) : rest;
  const queryPart = q >= 0 ? rest.slice(q + 1) : "";
  const out: MailtoParts = { to: [], cc: [], bcc: [], subject: "", body: "" };
  if (pathPart) out.to.push(...parseAddressList(decode(pathPart)).valid);
  for (const pair of queryPart.split("&")) {
    if (!pair) continue;
    const eq = pair.indexOf("=");
    const key = decode(eq >= 0 ? pair.slice(0, eq) : pair).toLowerCase();
    const value = decode(eq >= 0 ? pair.slice(eq + 1) : "");
    switch (key) {
      case "to":
        out.to.push(...parseAddressList(value).valid);
        break;
      case "cc":
        out.cc.push(...parseAddressList(value).valid);
        break;
      case "bcc":
        out.bcc.push(...parseAddressList(value).valid);
        break;
      case "subject":
        out.subject = value;
        break;
      case "body":
        out.body = value.replace(/\r\n/g, "\n");
        break;
      case "in-reply-to":
        out.inReplyTo = value;
        break;
    }
  }
  return out;
}

/** Plain text → minimal safe HTML paragraphs (for mailto bodies and quick replies). */
export function textToHtml(text: string): string {
  const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  return text
    .split(/\n{2,}/)
    .map((p) => `<p>${esc(p).replace(/\n/g, "<br>")}</p>`)
    .join("");
}

/** HTML → readable plain text (rough; used for previews, missing-attachment checks, "text" fallback). */
export function htmlToText(html: string): string {
  return html
    .replace(/<(style|script)[^>]*>[\s\S]*?<\/\1>/gi, "")
    .replace(/<br\s*\/?>/gi, "\n")
    .replace(/<\/(p|div|li|h[1-6]|blockquote|tr)>/gi, "\n")
    .replace(/<li[^>]*>/gi, "• ")
    .replace(/<[^>]+>/g, "")
    .replace(/&nbsp;/g, " ")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, "&")
    .replace(/\n{3,}/g, "\n\n")
    .trim();
}

/** True when the message text mentions an attachment ("attached", "see attachment", …) outside quoted text. */
export function mentionsAttachment(html: string): boolean {
  const withoutQuotes = html.replace(/<blockquote[\s\S]*?<\/blockquote>/gi, "");
  const text = htmlToText(withoutQuotes).toLowerCase();
  return /\b(attach(ed|ment|ments|ing)?|enclosed|see the file|i've included the file|anbei|im anhang|ci-joint|pièce jointe|adjunto)\b/.test(text);
}
