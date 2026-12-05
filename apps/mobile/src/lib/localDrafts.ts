import type { Address, DraftInput, ID, Upload } from "@postern/protocol";
import Storage from "expo-sqlite/kv-store";
import { useCallback, useSyncExternalStore } from "react";

/**
 * What is being written, kept on this iPhone until the mail service has confirmed it.
 *
 * The composer writes its current state here a moment after every change and at once
 * when the app leaves the foreground, and removes it when a save or send was confirmed.
 * So text survives a failed save, a closed composer, a backgrounded and a killed app;
 * whatever is left here is offered back in Drafts and in the composer.
 *
 * Storage is the app's small key/value database (synchronous writes: nothing can
 * overtake them). The quoted original can be large and rarely changes, so it lives
 * under its own key and is only rewritten when it changed.
 */

export type DraftMeta = Pick<
  DraftInput,
  "replyMode" | "inReplyToMessageId" | "forwardOfMessageId" | "includeOriginalAttachments" | "inReplyToHeader" | "referencesHeader"
>;

/** Everything the composer shows and sends. */
export interface ComposeFields {
  /** The sender the user chose (or the server suggested); null = the default one. */
  identityId: ID | null;
  to: Address[];
  cc: Address[];
  bcc: Address[];
  subject: string;
  /** The editor's text. */
  text: string;
  /** Formatting marks in the text are converted when saving (the user switched formatting on). */
  marks: boolean;
  /** The user took the signature off this message. */
  signatureOff: boolean;
  /** Quoted original / forwarded message, wrapper included, exactly as it is sent. "" when none. */
  quoteHtml: string;
  /** An older draft whose quoted part carries its own signature. */
  quoteHasSignature: boolean;
  attachments: Upload[];
  /** Attachments the server attached by id only (no details on this device). */
  extraAttachmentIds: ID[];
  meta: DraftMeta;
  /** "Remind me if no reply" time (ISO), sent along with the message. */
  followUpAt: string | null;
  /** Text typed into a recipient field that is not a recipient yet. */
  pending: { to: string; cc: string; bcc: string };
}

export interface LocalDraft {
  v: 1;
  /** Stable for the lifetime of this copy (the draft's id, or the id its first save will use). */
  key: string;
  owner: string;
  updatedAt: number;
  /** The saved draft this continues; null when no save has been confirmed yet. */
  draftId: ID | null;
  /** Id for the first save: stable, so a save that is tried again cannot create a second draft. */
  createId: ID;
  /** A first save was sent at least once (its answer may never have arrived). */
  createTried: boolean;
  /** `updatedAt` of the saved draft these changes were made on. */
  baseUpdatedAt?: string;
  /** The message this replies to or forwards. */
  origin?: { mode: "reply" | "replyAll" | "forward"; messageId: ID };
  /** The server has everything but text still typed in a recipient field. */
  synced?: boolean;
  fields: ComposeFields;
}

/** A local copy without its quoted original (what lists need). */
export type LocalDraftSummary = Omit<LocalDraft, "fields"> & { fields: Omit<ComposeFields, "quoteHtml"> };

const PREFIX = "mailclient.compose.v1/";
const QUOTE_SUFFIX = "#quote";

let cache: Map<string, LocalDraftSummary> | null = null;
let version = 0;
const listeners = new Set<() => void>();
const editing = new Set<string>();

function storageKey(owner: string, key: string): string {
  return `${PREFIX}${owner}/${key}`;
}

function load(): Map<string, LocalDraftSummary> {
  if (cache) return cache;
  const map = new Map<string, LocalDraftSummary>();
  try {
    for (const k of Storage.getAllKeysSync()) {
      if (!k.startsWith(PREFIX) || k.endsWith(QUOTE_SUFFIX)) continue;
      const raw = Storage.getItemSync(k);
      if (!raw) continue;
      try {
        const parsed = JSON.parse(raw) as LocalDraftSummary;
        if (parsed && parsed.v === 1 && parsed.key && parsed.owner && parsed.fields) map.set(k, parsed);
      } catch {
        /* unreadable entry: leave it out */
      }
    }
  } catch {
    /* storage unavailable: behave as if nothing was kept */
  }
  cache = map;
  return map;
}

function changed(): void {
  version += 1;
  memo = null;
  for (const l of [...listeners]) l();
}

/** Who the copies belong to: one account on one copy of the mail (ids differ between copies). */
export function localOwner(userId: string | null | undefined, scope: string): string {
  return `${userId || "local"}:${scope}`;
}

/** Writes a copy. `quoteChanged: false` skips rewriting the (possibly large) quoted original. */
export function writeLocalDraft(draft: LocalDraft, opts: { quoteChanged: boolean } = { quoteChanged: true }): void {
  const sk = storageKey(draft.owner, draft.key);
  const { quoteHtml, ...rest } = draft.fields;
  const summary: LocalDraftSummary = { ...draft, fields: rest };
  try {
    if (opts.quoteChanged) {
      if (quoteHtml) Storage.setItemSync(sk + QUOTE_SUFFIX, quoteHtml);
      else Storage.removeItemSync(sk + QUOTE_SUFFIX);
    }
    Storage.setItemSync(sk, JSON.stringify(summary));
  } catch {
    /* disk full or storage gone: the composer still holds the text */
    return;
  }
  load().set(sk, summary);
  changed();
}

export function removeLocalDraft(owner: string, key: string): void {
  const sk = storageKey(owner, key);
  const had = load().delete(sk);
  try {
    Storage.removeItemSync(sk);
    Storage.removeItemSync(sk + QUOTE_SUFFIX);
  } catch {
    /* non-fatal */
  }
  if (had) changed();
}

/** One copy with its quoted original. */
export function readLocalDraft(owner: string, key: string): LocalDraft | null {
  const sk = storageKey(owner, key);
  const summary = load().get(sk);
  if (!summary) return null;
  let quoteHtml = "";
  try {
    quoteHtml = Storage.getItemSync(sk + QUOTE_SUFFIX) ?? "";
  } catch {
    /* the text matters more than the quote */
  }
  return { ...summary, fields: { ...summary.fields, quoteHtml } };
}

let memo: { owner: string; version: number; list: LocalDraftSummary[] } | null = null;

/** Copies of this owner, newest first. The same array until something changes. */
export function listLocalDrafts(owner: string): LocalDraftSummary[] {
  if (memo && memo.owner === owner && memo.version === version) return memo.list;
  const list: LocalDraftSummary[] = [];
  for (const d of load().values()) if (d.owner === owner) list.push(d);
  list.sort((a, b) => b.updatedAt - a.updatedAt);
  memo = { owner, version, list };
  return list;
}

/** Removes copies that belong to another account (after a different sign-in). */
export function dropForeignLocalDrafts(userId: string): void {
  const mine = `${userId}:`;
  const foreign: LocalDraftSummary[] = [];
  for (const d of load().values()) if (!d.owner.startsWith(mine)) foreign.push(d);
  for (const d of foreign) removeLocalDraft(d.owner, d.key);
}

/** Removes every copy (sign-out). */
export function clearLocalDrafts(): void {
  for (const d of [...load().values()]) removeLocalDraft(d.owner, d.key);
}

function subscribe(cb: () => void): () => void {
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}

export function useLocalDrafts(owner: string): LocalDraftSummary[] {
  const get = useCallback(() => listLocalDrafts(owner), [owner]);
  return useSyncExternalStore(subscribe, get, get);
}

/** A composer has this copy open: nothing else may upload or offer it meanwhile. */
export function setEditing(key: string, on: boolean): void {
  if (on) editing.add(key);
  else editing.delete(key);
}

export function isEditing(key: string): boolean {
  return editing.has(key);
}

/** Whether a copy holds anything worth offering back. */
export function hasContent(f: Omit<ComposeFields, "quoteHtml">): boolean {
  return (
    f.text.trim() !== "" ||
    f.subject.trim() !== "" ||
    f.to.length + f.cc.length + f.bcc.length > 0 ||
    f.attachments.length > 0 ||
    f.pending.to.trim() !== "" ||
    f.pending.cc.trim() !== "" ||
    f.pending.bcc.trim() !== ""
  );
}
