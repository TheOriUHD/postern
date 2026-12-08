import { newId, parseMailto, type MailClient } from "@postern/core";
import type { Draft, ID } from "@postern/protocol";

import { emptyFields, fieldsFromDraft, prefillFromDevice, type ComposeFields, type ReplyMode } from "./composeModel";
import { readLocalDraft, type LocalDraft } from "./localDrafts";
import { mailtoFromParam } from "./mailtoParam";

export type ComposeMode = "new" | ReplyMode;

export interface ComposeParams {
  mode?: string;
  messageId?: string;
  draftId?: string;
  /** A mailto: link, packed by `mailtoParam`. */
  mailto?: string;
  /** A copy kept on this iPhone that was never saved (Drafts → "Not saved yet"). */
  local?: string;
}

/** Everything the composer needs to open, worked out without waiting for the network. */
export interface ComposeInit {
  mode: ComposeMode;
  localKey: string;
  fields: ComposeFields;
  draftId: ID | null;
  baseUpdatedAt?: string;
  createId?: ID;
  createTried?: boolean;
  origin?: LocalDraft["origin"];
  /** Opened from a copy on this iPhone (say so). */
  restored: boolean;
  /** The server lacks something that is on screen (save it soon). */
  unsaved: boolean;
  /** A copy of this message is kept on this iPhone already. */
  hasLocalCopy: boolean;
  /** The draft's text was formatted in another app (the words are kept, the formatting is not). */
  foreign: boolean;
  /** Ask the server for its version of the reply or forward (quote, threading, sender). */
  prefill: { mode: ReplyMode; messageId: ID } | null;
  /** The original message was on this iPhone: recipients and subject are already there. */
  fromDevice: boolean;
}

function isReplyMode(m: string | undefined): m is ReplyMode {
  return m === "reply" || m === "replyAll" || m === "forward";
}

function modeOf(fields: ComposeFields): ComposeMode {
  const m = fields.meta.replyMode;
  return isReplyMode(m) ? m : "new";
}

function fromLocal(local: LocalDraft): ComposeInit {
  return {
    mode: local.origin?.mode ?? modeOf(local.fields),
    localKey: local.key,
    fields: local.fields,
    draftId: local.draftId,
    baseUpdatedAt: local.baseUpdatedAt,
    createId: local.createId,
    createTried: local.createTried,
    origin: local.origin,
    restored: true,
    unsaved: !local.synced,
    hasLocalCopy: true,
    foreign: false,
    prefill: null,
    fromDevice: true,
  };
}

/** A saved draft, unless this iPhone holds newer changes to it. */
export function initFromDraft(owner: string, draft: Draft): ComposeInit {
  const local = readLocalDraft(owner, draft.id);
  if (local && !local.synced) return fromLocal(local);
  const { fields, foreign } = fieldsFromDraft(draft);
  // Text still typed in a recipient field when the app was closed comes back too.
  if (local?.synced) fields.pending = local.fields.pending;
  return {
    mode: modeOf(fields),
    localKey: draft.id,
    fields,
    draftId: draft.id,
    baseUpdatedAt: draft.updatedAt,
    restored: !!local?.synced && Object.values(local.fields.pending).some((t) => t.trim() !== ""),
    unsaved: false,
    hasLocalCopy: !!local,
    foreign,
    prefill: null,
    fromDevice: true,
  };
}

/**
 * The composer's starting point. `"fetch"`: a draft that is not on this iPhone yet must be
 * loaded first (the only case that waits).
 */
export function initialCompose(client: MailClient, owner: string, params: ComposeParams): ComposeInit | "fetch" {
  if (params.local) {
    const local = readLocalDraft(owner, params.local);
    if (local) return fromLocal(local);
    // Saved meanwhile (the copy is removed once the server has it): open the draft.
    const saved = client.store.get("draft", params.local);
    if (saved) return initFromDraft(owner, saved);
  }

  if (params.draftId) {
    const draft = client.store.get("draft", params.draftId);
    if (draft) return initFromDraft(owner, draft);
    const local = readLocalDraft(owner, params.draftId);
    if (local) return fromLocal(local);
    return "fetch";
  }

  const createId = newId("draft");
  const base = { localKey: createId, draftId: null, createId, restored: false, unsaved: false, hasLocalCopy: false, foreign: false } as const;

  if (isReplyMode(params.mode) && params.messageId) {
    const mode = params.mode;
    const messageId = params.messageId;
    const origin = { mode, messageId };
    const message = client.store.get("message", messageId);
    if (message) {
      const store = client.store;
      const ownEmails = new Set<string>();
      for (const i of store.values("identity")) ownEmails.add(i.email.trim().toLowerCase());
      for (const m of store.values("mailbox")) ownEmails.add(m.email.trim().toLowerCase());
      const { fields } = prefillFromDevice({
        mode,
        message,
        identities: store.list("identity"),
        ownEmails,
        body: client.peekBody(messageId),
      });
      return { ...base, mode, fields, origin, prefill: { mode, messageId }, fromDevice: true };
    }
    const fields = emptyFields();
    fields.meta = mode === "forward" ? { replyMode: mode, forwardOfMessageId: messageId } : { replyMode: mode, inReplyToMessageId: messageId };
    return { ...base, mode, fields, origin, prefill: { mode, messageId }, fromDevice: false };
  }

  const fields = emptyFields();
  if (params.mailto) {
    const link = mailtoFromParam(params.mailto);
    const m = link ? parseMailto(link) : null;
    if (m) {
      fields.to = m.to;
      fields.cc = m.cc;
      fields.bcc = m.bcc;
      fields.subject = m.subject;
      fields.text = m.body;
    }
  }
  return { ...base, mode: "new", fields, prefill: null, fromDevice: true };
}
