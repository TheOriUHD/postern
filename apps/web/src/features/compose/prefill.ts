import type { Address, DraftInput, ID, Identity, Message } from "@postern/protocol";

/**
 * What a reply or forward starts with, worked out from the message already on this device, so
 * the editor opens at once. The Hub's own answer (`/compose/prefill`: quoted text, Smart From)
 * follows in the background and replaces whatever the user has not touched.
 *
 * Mirrors `hub/internal/mail/compose/prefill.go`.
 */
export type ReplyMode = "reply" | "replyAll" | "forward";

// Subject prefixes: case-insensitive, optional "[n]"/"(n)" counter, ASCII or full-width colon.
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

/** "Re: <subject>" without stacking ("Re: Re:", "AW: Re:", "RE[2]:" all collapse). */
export function replySubject(subject: string): string {
  return `Re: ${stripPrefixes(subject, REPLY_PREFIX)}`.trim();
}

/** "Fwd: <subject>" without stacking ("Fwd: Fw:", "WG:" collapse; reply prefixes are kept). */
export function forwardSubject(subject: string): string {
  return `Fwd: ${stripPrefixes(subject, FORWARD_PREFIX)}`.trim();
}

function normalize(list: readonly Address[]): Address[] {
  const out: Address[] = [];
  for (const a of list) {
    const email = (a.email ?? "").trim();
    if (!email) continue;
    const name = a.name?.trim();
    out.push(name ? { name, email } : { email });
  }
  return out;
}

function dedupe(list: Address[], seen: Set<string>): Address[] {
  const out: Address[] = [];
  for (const a of list) {
    const k = a.email.toLowerCase();
    if (seen.has(k)) continue;
    seen.add(k);
    out.push(a);
  }
  return out;
}

export function replyRecipients(msg: Pick<Message, "from" | "to" | "cc" | "replyTo">, all: boolean, own: (email: string) => boolean): { to: Address[]; cc: Address[] } {
  const fromSelf = own(msg.from.email);
  const primary = msg.replyTo.length ? msg.replyTo : [msg.from];
  // Replying to our own message continues the conversation with its recipients.
  let to = normalize(fromSelf ? msg.to : all ? [...primary, ...msg.to] : primary);
  let cc = normalize(all ? msg.cc : []);
  if (all || fromSelf) {
    const fTo = to.filter((a) => !own(a.email));
    const fCc = cc.filter((a) => !own(a.email));
    // A note to self (only own addresses) keeps its recipients.
    if (fTo.length + fCc.length > 0 || !fromSelf) {
      to = fTo;
      cc = fCc;
    }
  }
  if (fromSelf && to.length + cc.length === 0) to = normalize(primary);
  const seen = new Set<string>();
  to = dedupe(to, seen);
  cc = dedupe(cc, seen);
  if (!to.length && cc.length) {
    to = cc.slice(0, 1);
    cc = cc.slice(1);
  }
  return { to, cc };
}

const trimAngle = (s: string | undefined) => (s ?? "").trim().replace(/^<|>$/g, "");

/** The sender to answer from: the address the mail was written to, else the mailbox's own. */
export function pickIdentity(msg: Pick<Message, "to" | "cc" | "mailboxId">, identities: readonly Identity[]): Identity | undefined {
  const byEmail = new Map(identities.map((i) => [i.email.toLowerCase(), i] as const));
  for (const a of [...msg.to, ...msg.cc]) {
    const hit = byEmail.get(a.email.toLowerCase());
    if (hit) return hit;
  }
  const mine = identities.filter((i) => i.mailboxId === msg.mailboxId);
  return mine.find((i) => i.isDefault) ?? mine[0] ?? identities.find((i) => i.isDefault) ?? identities[0];
}

export interface LocalPrefill {
  identityId: ID | null;
  to: Address[];
  cc: Address[];
  subject: string;
  replyMode: ReplyMode;
  inReplyToMessageId?: ID;
  forwardOfMessageId?: ID;
  includeOriginalAttachments?: boolean;
  inReplyToHeader?: string;
  referencesHeader?: string[];
}

export function localPrefill(mode: ReplyMode, msg: Message, identities: readonly Identity[], ownEmails: readonly string[]): LocalPrefill {
  const mine = new Set(ownEmails.map((e) => e.toLowerCase()));
  for (const i of identities) mine.add(i.email.toLowerCase());
  const own = (email: string) => mine.has(email.trim().toLowerCase());
  const identity = pickIdentity(msg, identities);
  if (mode === "forward") {
    return {
      identityId: identity?.id ?? null,
      to: [],
      cc: [],
      subject: forwardSubject(msg.subject),
      replyMode: mode,
      forwardOfMessageId: msg.id,
      includeOriginalAttachments: msg.attachments.some((a) => !a.inline) || undefined,
    };
  }
  const { to, cc } = replyRecipients(msg, mode === "replyAll", own);
  const header = trimAngle(msg.messageIdHeader);
  return {
    identityId: identity?.id ?? null,
    to,
    cc,
    subject: replySubject(msg.subject),
    replyMode: mode,
    inReplyToMessageId: msg.id,
    ...(header ? { inReplyToHeader: header, referencesHeader: [...msg.references, header] } : {}),
  };
}

/** The fields of a Hub prefill answer the composer cares about. */
export type PrefillAnswer = Partial<DraftInput>;
