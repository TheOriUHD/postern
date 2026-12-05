import { htmlToText } from "@postern/core";
import type { Address, Draft, DraftInput, ID, Identity, Message, MessageBody } from "@postern/protocol";

import { buildDraftHtml, escapeHtml, plainQuoteHtml, splitDraftHtml, splitPrefillHtml } from "./composeHtml";
import type { ComposeFields, DraftMeta } from "./localDrafts";

export type { ComposeFields, DraftMeta } from "./localDrafts";

export type ReplyMode = "reply" | "replyAll" | "forward";
export type RecipientKey = "to" | "cc" | "bcc";

export function emptyFields(): ComposeFields {
  return {
    identityId: null,
    to: [],
    cc: [],
    bcc: [],
    subject: "",
    text: "",
    marks: false,
    signatureOff: false,
    quoteHtml: "",
    quoteHasSignature: false,
    attachments: [],
    extraAttachmentIds: [],
    meta: {},
    followUpAt: null,
    pending: { to: "", cc: "", bcc: "" },
  };
}

const bySort = (a: Identity, b: Identity) => a.sortOrder - b.sortOrder;

/** The sender for a message: the chosen one, else the default, else the first. */
export function pickIdentity(identities: Iterable<Identity>, id: ID | null): Identity | undefined {
  const list = [...identities].sort(bySort);
  return list.find((i) => i.id === id) ?? list.find((i) => i.isDefault) ?? list[0];
}

/** The draft exactly as it would be saved and sent right now. */
export function toDraftInput(f: ComposeFields, identity: Identity | undefined): DraftInput {
  const html = buildDraftHtml({
    text: f.text,
    marks: f.marks,
    signatureHtml: f.quoteHasSignature ? undefined : identity?.signatureHtml,
    signatureId: identity?.id,
    signatureOff: f.signatureOff && !f.quoteHasSignature,
    quoteHtml: f.quoteHtml,
  });
  // No `text`: the server derives the plain-text part from the HTML, so both parts say the same.
  return {
    identityId: identity?.id ?? null,
    to: f.to,
    cc: f.cc,
    bcc: f.bcc,
    subject: f.subject,
    html,
    attachmentIds: [...f.attachments.map((a) => a.id), ...f.extraAttachmentIds.filter((id) => !f.attachments.some((a) => a.id === id))],
    ...f.meta,
  };
}

/** Something a person wrote or attached that belongs on the server. */
export function hasServerContent(f: ComposeFields): boolean {
  return f.text.trim() !== "" || f.subject.trim() !== "" || f.to.length + f.cc.length + f.bcc.length > 0 || f.attachments.length > 0;
}

export function hasPendingText(f: ComposeFields): boolean {
  return f.pending.to.trim() !== "" || f.pending.cc.trim() !== "" || f.pending.bcc.trim() !== "";
}

export function metaOf(d: Pick<DraftInput, keyof DraftMeta>): DraftMeta {
  const meta: DraftMeta = {};
  if (d.replyMode) meta.replyMode = d.replyMode;
  if (d.inReplyToMessageId) meta.inReplyToMessageId = d.inReplyToMessageId;
  if (d.forwardOfMessageId) meta.forwardOfMessageId = d.forwardOfMessageId;
  if (d.includeOriginalAttachments) meta.includeOriginalAttachments = true;
  if (d.inReplyToHeader) meta.inReplyToHeader = d.inReplyToHeader;
  if (d.referencesHeader?.length) meta.referencesHeader = d.referencesHeader;
  return meta;
}

/** A saved draft as composer fields. `foreign`: its text was formatted in another app. */
export function fieldsFromDraft(d: Draft): { fields: ComposeFields; foreign: boolean } {
  const parts = splitDraftHtml(d.html);
  return {
    fields: {
      ...emptyFields(),
      identityId: d.identityId,
      to: d.to,
      cc: d.cc,
      bcc: d.bcc,
      subject: d.subject,
      text: parts.text,
      marks: parts.marks,
      signatureOff: parts.signatureOff,
      quoteHtml: parts.quoteHtml,
      quoteHasSignature: parts.quoteHasSignature,
      attachments: d.attachments,
      meta: metaOf(d),
    },
    foreign: parts.foreign,
  };
}

// ───────────────────────────────────── reply / forward from this device ──

// Same prefixes as the Hub (hub/internal/mail/compose/prefill.go), so the subject does not
// change when the server's version arrives.
const REPLY_PREFIX = /^\s*(re|aw|sv|antw|vs|ref|odp|rif|res|atb|ynt)\s*(\[\d+\]|\(\d+\))?\s*[:：]\s*/i;
const FORWARD_PREFIX = /^\s*(fwd?|wg|tr|rv|enc|doorst)\s*(\[\d+\]|\(\d+\))?\s*[:：]\s*/i;

function stripPrefixes(subject: string, re: RegExp): string {
  let s = subject.trim();
  for (let i = 0; i < 20; i++) {
    const m = re.exec(s);
    if (!m) break;
    s = s.slice(m[0].length).trim();
  }
  return s;
}

export function replySubject(subject: string): string {
  return `Re: ${stripPrefixes(subject, REPLY_PREFIX)}`.trim();
}

export function forwardSubject(subject: string): string {
  return `Fwd: ${stripPrefixes(subject, FORWARD_PREFIX)}`.trim();
}

function dedupe(list: Address[], seen: Set<string>): Address[] {
  const out: Address[] = [];
  for (const a of list) {
    const k = a.email.trim().toLowerCase();
    if (!k || seen.has(k)) continue;
    seen.add(k);
    out.push(a);
  }
  return out;
}

/** Who a reply goes to (same rules as the Hub's replyRecipients). */
export function replyRecipients(msg: Message, all: boolean, own: (email: string) => boolean): { to: Address[]; cc: Address[] } {
  const fromSelf = own(msg.from.email);
  const primary = msg.replyTo.length ? msg.replyTo : [msg.from];
  let to: Address[] = [];
  let cc: Address[] = [];
  if (fromSelf) {
    // Replying to our own message continues the conversation with its recipients.
    to = [...msg.to];
    if (all) cc = [...msg.cc];
  } else if (all) {
    to = [...primary, ...msg.to];
    cc = [...msg.cc];
  } else to = [...primary];
  if (all || fromSelf) {
    const fTo = to.filter((a) => !own(a.email));
    const fCc = cc.filter((a) => !own(a.email));
    // A note to self (only own addresses) keeps its recipients.
    if (fTo.length + fCc.length > 0 || !fromSelf) {
      to = fTo;
      cc = fCc;
    }
  }
  if (fromSelf && to.length + cc.length === 0) to = [...primary];
  const seen = new Set<string>();
  to = dedupe(to, seen);
  cc = dedupe(cc, seen);
  if (to.length === 0 && cc.length > 0) {
    to = cc.slice(0, 1);
    cc = cc.slice(1);
  }
  return { to, cc };
}

function trimAngle(s: string | undefined): string {
  return (s ?? "").trim().replace(/^</, "").replace(/>$/, "");
}

const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** "Mon, 2 Jan 2006 at 15:04", like the Hub's quote header. */
function quoteDate(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${DAYS[d.getDay()]}, ${d.getDate()} ${MONTHS[d.getMonth()]} ${d.getFullYear()} at ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function person(a: Address): string {
  return a.name && a.name.toLowerCase() !== a.email.toLowerCase() ? `${a.name} <${a.email}>` : a.email;
}

function bodyText(body: MessageBody | undefined): string {
  if (!body) return "";
  const text = body.text?.trim();
  if (text) return text;
  return body.html ? htmlToText(body.html) : "";
}

/**
 * A reply or forward prepared from what is already on this device, so the composer
 * opens at once. Recipients, subject, sender and threading are the real thing; the
 * quoted original is text only (the copy shown on screen was cleaned for display and
 * must not be sent) until the server's version replaces it.
 */
export function prefillFromDevice(opts: {
  mode: ReplyMode;
  message: Message;
  identities: Identity[];
  ownEmails: ReadonlySet<string>;
  body?: MessageBody;
}): { fields: ComposeFields; hasQuote: boolean } {
  const { mode, message: m } = opts;
  const own = (email: string) => opts.ownEmails.has(email.trim().toLowerCase());
  const fields = emptyFields();

  const sorted = [...opts.identities].sort(bySort);
  const byEmail = (email: string) => sorted.find((i) => i.email.trim().toLowerCase() === email.trim().toLowerCase());
  const identity =
    byEmail(m.from.email) ??
    [...m.to, ...m.cc, ...m.bcc].map((a) => byEmail(a.email)).find((i) => !!i) ??
    sorted.find((i) => i.mailboxId === m.mailboxId && i.isDefault) ??
    sorted.find((i) => i.mailboxId === m.mailboxId);
  fields.identityId = identity?.id ?? null;

  const text = bodyText(opts.body);
  const date = quoteDate(m.date);
  if (mode === "forward") {
    fields.subject = forwardSubject(m.subject);
    fields.meta = { replyMode: "forward", forwardOfMessageId: m.id };
    if (m.attachments.some((a) => !a.inline)) fields.meta.includeOriginalAttachments = true;
    if (text) {
      const head = [
        "---------- Forwarded message ---------",
        `From: ${person(m.from)}`,
        date ? `Date: ${date}` : "",
        `Subject: ${m.subject}`,
        m.to.length ? `To: ${m.to.map(person).join(", ")}` : "",
        m.cc.length ? `Cc: ${m.cc.map(person).join(", ")}` : "",
      ].filter(Boolean);
      fields.quoteHtml = `<div class="mc-forward">${head.map(escapeHtml).join("<br>\n")}<br>\n<br>\n${text.split("\n").map(escapeHtml).join("<br>\n")}\n</div>`;
    }
  } else {
    const r = replyRecipients(m, mode === "replyAll", own);
    fields.to = r.to;
    fields.cc = r.cc;
    fields.subject = replySubject(m.subject);
    fields.meta = { replyMode: mode, inReplyToMessageId: m.id };
    const header = trimAngle(m.messageIdHeader);
    if (header) {
      fields.meta.inReplyToHeader = header;
      fields.meta.referencesHeader = [...m.references, header];
    }
    if (text) fields.quoteHtml = plainQuoteHtml({ attribution: date ? `On ${date}, ${person(m.from)} wrote:` : `${person(m.from)} wrote:`, text });
  }
  return { fields, hasQuote: fields.quoteHtml !== "" };
}

/** What the server prepared for a reply or forward, as composer fields. */
export function fieldsFromPrefill(pre: DraftInput): Pick<
  ComposeFields,
  "identityId" | "to" | "cc" | "bcc" | "subject" | "quoteHtml" | "quoteHasSignature" | "meta" | "extraAttachmentIds"
> {
  const quote = splitPrefillHtml(pre.html);
  return {
    identityId: pre.identityId,
    to: pre.to,
    cc: pre.cc,
    bcc: pre.bcc,
    subject: pre.subject,
    quoteHtml: quote.quoteHtml,
    quoteHasSignature: quote.quoteHasSignature,
    meta: metaOf(pre),
    extraAttachmentIds: pre.attachmentIds ?? [],
  };
}

/** Same people, in any order and spelling of the address. */
export function sameRecipients(a: Address[], b: Address[]): boolean {
  if (a.length !== b.length) return false;
  const keys = new Set(a.map((x) => x.email.trim().toLowerCase()));
  return b.every((x) => keys.has(x.email.trim().toLowerCase()));
}

/** Adds addresses that are not in the list yet. */
export function addAddresses(list: Address[], add: Address[]): Address[] {
  const next = [...list];
  for (const a of add) if (!next.some((x) => x.email.toLowerCase() === a.email.toLowerCase())) next.push(a);
  return next;
}
