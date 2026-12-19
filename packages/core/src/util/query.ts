/**
 * Search query helpers for the Hub's Gmail-like query language
 * (see the protocol's SearchSuggestion docs). The Hub parses queries; these
 * helpers build and tokenize them on the client (chips, highlighting, FakeHub).
 */

export const SEARCH_OPERATORS: ReadonlyArray<{ op: string; example: string; description: string }> = [
  { op: "from:", example: "from:alice", description: "Sender name or address" },
  { op: "to:", example: "to:me@example.com", description: "Recipient" },
  { op: "cc:", example: "cc:bob", description: "Copied recipient" },
  { op: "subject:", example: "subject:invoice", description: "Words in the subject" },
  { op: "body:", example: "body:invoice", description: "Words in the message text" },
  { op: "has:attachment", example: "has:attachment", description: "Has attachments" },
  { op: "has:pdf", example: "has:pdf", description: "Has a PDF" },
  { op: "has:document", example: "has:document", description: "Has a document (Word, Pages, OpenDocument)" },
  { op: "has:spreadsheet", example: "has:spreadsheet", description: "Has a spreadsheet" },
  { op: "has:presentation", example: "has:presentation", description: "Has a presentation" },
  { op: "has:image", example: "has:image", description: "Has a picture" },
  { op: "has:invite", example: "has:invite", description: "Calendar invitations" },
  { op: "has:link", example: "has:link", description: "Contains links" },
  { op: "filename:", example: "filename:pdf", description: "Attachment name or type" },
  { op: "is:unread", example: "is:unread", description: "Unread conversations" },
  { op: "is:starred", example: "is:starred", description: "Starred conversations" },
  { op: "is:vip", example: "is:vip", description: "From VIPs" },
  { op: "is:snoozed", example: "is:snoozed", description: "Snoozed conversations" },
  { op: "is:pinned", example: "is:pinned", description: "Pinned conversations" },
  { op: "in:", example: "in:archive", description: "inbox, sent, archive, trash, spam, drafts, all or a folder" },
  { op: "mailbox:", example: "mailbox:me@work.com", description: "One mailbox" },
  { op: "space:", example: "space:Work", description: "One space" },
  { op: "tag:", example: "tag:Clients", description: "Tagged conversations" },
  { op: "category:", example: "category:newsletters", description: "people, notifications or newsletters" },
  { op: "after:", example: "after:2026-01-01", description: "Sent after a date" },
  { op: "before:", example: "before:2026-01-31", description: "Sent before a date" },
  { op: "newer_than:", example: "newer_than:7d", description: "Within a period (d, w, m, y)" },
  { op: "older_than:", example: "older_than:1y", description: "Older than a period" },
  { op: "larger:", example: "larger:5M", description: "Bigger than a size" },
  { op: "smaller:", example: "smaller:100K", description: "Smaller than a size" },
  { op: "list:", example: "list:news.example.com", description: "Mailing list" },
];

export interface QueryToken {
  /** Operator without colon ("from"), or undefined for free text. */
  op?: string;
  value: string;
  negated: boolean;
  /** true for the bare word OR. */
  or?: boolean;
  /** Source span in the original string. */
  start: number;
  end: number;
}

/** Quote a value when it contains whitespace or special characters. */
export function quoteTerm(value: string): string {
  if (/^[^\s"():]+$/.test(value)) return value;
  return `"${value.replace(/"/g, '\\"')}"`;
}

export function term(op: string, value: string): string {
  return `${op}:${quoteTerm(value)}`;
}

/** Tokenize a query (operators, quoted phrases, negation, OR). Parentheses are dropped. */
export function tokenizeQuery(q: string): QueryToken[] {
  const tokens: QueryToken[] = [];
  let i = 0;
  while (i < q.length) {
    while (i < q.length && /[\s()]/.test(q[i]!)) i++;
    if (i >= q.length) break;
    const start = i;
    let negated = false;
    if (q[i] === "-") {
      negated = true;
      i++;
    }
    let op: string | undefined;
    const opMatch = /^([a-z_]+):/i.exec(q.slice(i));
    if (opMatch) {
      op = opMatch[1]!.toLowerCase();
      i += opMatch[0].length;
    }
    let value = "";
    if (q[i] === '"') {
      i++;
      while (i < q.length && q[i] !== '"') {
        if (q[i] === "\\" && i + 1 < q.length) i++;
        value += q[i];
        i++;
      }
      i++; // closing quote
    } else {
      while (i < q.length && !/[\s()]/.test(q[i]!)) {
        value += q[i];
        i++;
      }
    }
    if (!op && !negated && value === "OR") {
      tokens.push({ value, negated: false, or: true, start, end: i });
      continue;
    }
    tokens.push({ op, value, negated, start, end: i });
  }
  return tokens;
}

export interface QueryParts {
  text?: string;
  from?: string;
  to?: string;
  subject?: string;
  hasAttachment?: boolean;
  isUnread?: boolean;
  isStarred?: boolean;
  in?: string;
  mailbox?: string;
  space?: string;
  tag?: string;
  after?: string; // YYYY-MM-DD
  before?: string;
}

/** Build a query string from structured parts (search filters UI, "search from this sender"). */
export function buildQuery(parts: QueryParts): string {
  const out: string[] = [];
  if (parts.from) out.push(term("from", parts.from));
  if (parts.to) out.push(term("to", parts.to));
  if (parts.subject) out.push(term("subject", parts.subject));
  if (parts.hasAttachment) out.push("has:attachment");
  if (parts.isUnread) out.push("is:unread");
  if (parts.isStarred) out.push("is:starred");
  if (parts.in) out.push(term("in", parts.in));
  if (parts.mailbox) out.push(term("mailbox", parts.mailbox));
  if (parts.space) out.push(term("space", parts.space));
  if (parts.tag) out.push(term("tag", parts.tag));
  if (parts.after) out.push(`after:${parts.after}`);
  if (parts.before) out.push(`before:${parts.before}`);
  if (parts.text?.trim()) out.push(parts.text.trim());
  return out.join(" ");
}

/**
 * Words of a query to mark in results: positive free text and the values of subject: and body:.
 * Operators, OR / AND and negated terms are never marked.
 */
export function queryHighlightTerms(q: string): string[] {
  return tokenizeQuery(q)
    .filter((t) => !t.negated && !t.or && (!t.op || t.op === "subject" || t.op === "body") && !(!t.op && /^(or|and)$/i.test(t.value)))
    .map((t) => t.value)
    .filter((v) => v.length > 1);
}

/** The token being typed at the end of the input (for operator autocomplete). */
export function currentToken(q: string, caret = q.length): { start: number; text: string } {
  let start = caret;
  let inQuote = false;
  for (let i = 0; i < caret; i++) if (q[i] === '"') inQuote = !inQuote;
  while (start > 0) {
    const ch = q[start - 1]!;
    if (!inQuote && /\s/.test(ch)) break;
    start--;
  }
  return { start, text: q.slice(start, caret) };
}

/** Replace the token at the caret with `insert` and return the new query. */
export function replaceCurrentToken(q: string, insert: string, caret = q.length): string {
  const { start } = currentToken(q, caret);
  const before = q.slice(0, start);
  const after = q.slice(caret).replace(/^\S*/, "");
  const spacer = insert.endsWith(":") ? "" : " ";
  return `${before}${insert}${spacer}${after.trimStart()}`;
}
