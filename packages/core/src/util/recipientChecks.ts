import type { Address } from "@postern/protocol";
import { domainOf, isFreemailDomain, siteDomainOf } from "./address";

/**
 * Checks on the recipients of a message before it is sent: people outside the sender's
 * organisation, Reply all to many people, Bcc hints. Pure, so every platform's composer shows
 * the same thing (PosternKit and Postern.Core have the same rules).
 */

/** Reply all to this many people (To + Cc + Bcc) or more says how many. */
export const REPLY_ALL_MANY = 10;
/** More visible recipients (To + Cc) than this from different organisations suggests Bcc. */
export const BCC_SUGGEST_OVER = 15;

/**
 * The organisation a sending address belongs to: its registrable domain ("mail.example.co.uk" →
 * "example.co.uk"), or null for public mail services (gmail.com, gmx.de, …), where everybody
 * else is "outside" and a warning would only be noise.
 */
export function organisationOf(email: string): string | null {
  const site = siteDomainOf(email);
  if (!site || !site.includes(".") || isFreemailDomain(site) || isFreemailDomain(domainOf(email))) return null;
  return site;
}

/** Whether `email` is outside the organisation of the sending address `from`. */
export function isExternalRecipient(email: string, from: string): boolean {
  const org = organisationOf(from);
  if (!org) return false;
  const site = siteDomainOf(email);
  return !!site && site !== org;
}

export interface RecipientCheckInput {
  /** The sending identity's address. */
  from: string;
  to: readonly Address[];
  cc: readonly Address[];
  bcc: readonly Address[];
  /** AccountSettings.warnExternalRecipients. */
  warnExternal: boolean;
  /** The composer was opened as Reply all. */
  replyAll?: boolean;
  /** Reply all: the To and Cc of the message replied to. */
  original?: { to: readonly Address[]; cc: readonly Address[] };
  /** The user's own addresses (all mailboxes and aliases), for the Bcc check. */
  myEmails?: readonly string[];
}

export interface RecipientCheck {
  /** The sender's organisation (null for gmail.com and the like: no external warning). */
  organisation: string | null;
  /** Recipients outside the organisation (lower-case addresses, each once); empty when the warning is off. */
  external: string[];
  /** All recipients, each address once. */
  total: number;
  /** Reply all to REPLY_ALL_MANY or more people: how many, else null. */
  replyAllMany: number | null;
  /** Reply all to a message the user got only by Bcc. */
  wasBcc: boolean;
  /** Many visible recipients from different organisations: suggest Bcc. */
  suggestBcc: boolean;
}

function uniqueEmails(lists: ReadonlyArray<readonly Address[]>): string[] {
  const seen = new Set<string>();
  for (const l of lists) for (const a of l) {
    const e = a.email.trim().toLowerCase();
    if (e) seen.add(e);
  }
  return [...seen];
}

export function checkRecipients(input: RecipientCheckInput): RecipientCheck {
  const all = uniqueEmails([input.to, input.cc, input.bcc]);
  const visible = uniqueEmails([input.to, input.cc]);
  const organisation = organisationOf(input.from);
  const external = input.warnExternal && organisation ? all.filter((e) => isExternalRecipient(e, input.from)) : [];
  const replyAllMany = input.replyAll && all.length >= REPLY_ALL_MANY ? all.length : null;
  let wasBcc = false;
  if (input.replyAll && input.original && input.myEmails?.length) {
    const mine = new Set(input.myEmails.map((e) => e.trim().toLowerCase()));
    const addressed = uniqueEmails([input.original.to, input.original.cc]);
    wasBcc = !addressed.some((e) => mine.has(e));
  }
  // Colleagues at one company see each other's addresses anyway; strangers shouldn't.
  const sites = new Set(visible.map((e) => siteDomainOf(e)));
  const suggestBcc = visible.length > BCC_SUGGEST_OVER && sites.size > 1;
  return { organisation, external, total: all.length, replyAllMany, wasBcc, suggestBcc };
}
