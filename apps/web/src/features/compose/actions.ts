import { ApiError, isValidEmail, type MailClient } from "@postern/core";
import type { Draft, ID, OutboxItem } from "@postern/protocol";
import { toast } from "sonner";
import { errorText } from "../../lib/errors";
import { N_, t } from "../../lib/i18n";
import { dropUndo, pushUndo } from "../../lib/undo";
import type { DraftFields } from "./localDrafts";
import type { ComposeSession } from "./session";
import { sentByMe } from "./shared";
import { compose, dropCompose, isOnScreen, localDrafts, openCompose, parkCompose, sessionByKey, unparkCompose } from "./store";

/**
 * What the composer's buttons do once the window is out of the picture: send, close, discard.
 * Each one says what happened, and none of them lets go of the text before the server has it.
 */

/** How long "Draft discarded · Undo" stays, and how long the draft is kept before it is deleted. */
export const DISCARD_UNDO_MS = 6000;
const SCHEDULED_UNDO_MS = 8000;
/** How long closing a reply waits for its quoted original before saving without it. */
export const QUOTE_WAIT_ON_CLOSE_MS = 4000;

// ───────────────────────────── checks before sending ──

export type SendProblem = { field: "to" | "cc" | "bcc"; message: string } | { field: "quote"; message: string };

/** The first thing that stops this message from being sent, or null. */
export function sendProblem(fields: DraftFields, quoteState: string): SendProblem | null {
  if (!fields.to.length && !fields.cc.length && !fields.bcc.length) return { field: "to", message: t("Add at least one recipient.") };
  for (const field of ["to", "cc", "bcc"] as const) {
    const bad = fields[field].find((a) => !isValidEmail(a.email));
    if (bad) return { field, message: t("“{email}” is not an email address. Fix or remove it.", { email: bad.email }) };
  }
  if (fields.replyMode === "forward" && quoteState === "failed") return { field: "quote", message: t("The message you are forwarding has not loaded. Load it first.") };
  return null;
}

// ───────────────────────────── send ──

export interface SendContext {
  mc: MailClient;
  /** Undo window from Settings (0 = none). */
  undoSeconds: number;
  /** "Send later": when. */
  sendAt?: Date;
  /** How the scheduled time is written in the toast. */
  formatWhen: (d: Date) => string;
  /** Send and archive: archive the conversation once it has gone out. */
  archive?: boolean;
  /** The outbox has the message (not called when it failed or was taken back right away). */
  onSent?: (item: OutboxItem) => void;
}

/**
 * Send. The window closes at once and the message goes out in the background; if that fails
 * the window comes back exactly as it was, with the reason. Calling it twice for the same
 * message (⌘↵ plus a click) sends once.
 */
export async function sendCompose(s: ComposeSession, ctx: SendContext): Promise<void> {
  if (s.view.uploads.length) {
    // Files are still uploading: send as soon as they are all there.
    if (s.view.sendQueued) return;
    s.setSendQueued(true);
    const allUploaded = await s.uploadsSettled();
    if (s.isDisposed || !s.view.sendQueued) return; // canceled meanwhile
    s.setSendQueued(false);
    if (!allUploaded) {
      toast.error(t("Not sent: a file could not be attached. Remove it or attach it again, then send."));
      return;
    }
  }
  if (!s.beginSend()) return;

  const key = s.key;
  const subject = s.view.fields.subject.trim();
  const threadId = s.threadId;
  const scheduled = !!ctx.sendAt;
  const toastId = `send:${s.id}`;
  const windowMs = scheduled ? SCHEDULED_UNDO_MS : ctx.undoSeconds * 1000;
  let item: OutboxItem | null = null;
  let wantUndo = false;
  let takingBack = false;
  let expire: ReturnType<typeof setTimeout> | null = null;

  const forget = () => {
    if (expire) clearTimeout(expire);
    dropUndo(toastId);
  };

  const takeBack = async (quiet: boolean): Promise<void> => {
    if (!item) {
      // Not accepted yet: taken back the moment it is.
      wantUndo = true;
      return;
    }
    if (takingBack) return;
    takingBack = true;
    const sent = item;
    forget();
    toast.dismiss(toastId);
    try {
      const d = await ctx.mc.api.outbox.cancel(sent.id);
      if (d) ctx.mc.store.upsert("draft", d);
      sentByMe.delete(sent.id);
      openCompose({ draftId: d?.id ?? sent.draftId, threadId });
      if (!quiet) toast(scheduled ? t("Not scheduled any more. Your message is open again.") : t("Not sent. Your message is open again."), { id: `${toastId}:back` });
    } catch (e) {
      const offline = e instanceof ApiError && e.isNetwork;
      toast.error(offline ? t("Couldn't take the message back: {error}", { error: errorText(e) }) : t("Too late to undo: the message has already gone out."), { id: `${toastId}:back` });
    }
  };

  parkCompose(key);
  const undoAction = windowMs > 0 ? { label: t("Undo"), onClick: () => void takeBack(false) } : undefined;
  toast(scheduled ? t("Scheduled for {when}", { when: ctx.formatWhen(ctx.sendAt!) }) : t("Sending…"), { id: toastId, duration: windowMs > 0 ? windowMs : 4000, action: undoAction });
  if (windowMs > 0) {
    pushUndo({ id: toastId, label: scheduled ? N_("Scheduled send") : N_("Sending"), undo: () => takeBack(true) });
    expire = setTimeout(() => dropUndo(toastId), windowMs);
  }

  try {
    item = await s.send({ sendAt: ctx.sendAt?.toISOString(), undoSeconds: scheduled ? undefined : ctx.undoSeconds, archive: ctx.archive });
  } catch (e) {
    forget();
    toast.dismiss(toastId);
    unparkCompose(key, { focus: wantUndo });
    if (wantUndo) {
      toast(t("Not sent. Your message is open again."), { id: `${toastId}:back` });
      return;
    }
    const why = s.view.conflict ? t("It was changed on another device. Choose which version to keep, then send again.") : (s.view.sendError ?? errorText(e));
    toast.error(subject ? t("Couldn't send “{subject}”", { subject }) : t("Couldn't send your message"), { id: `${toastId}:failed`, description: `${why} ${t("It is open again, nothing was lost.")}` });
    return;
  }
  sentByMe.add(item.id);
  dropCompose(key);
  if (wantUndo) {
    await takeBack(false);
    return;
  }
  ctx.onSent?.(item);
  // The desktop app holds a scheduled message itself until its Hub can be reached.
  if (scheduled && item.owner === "device") toast(t("Scheduled for {when}", { when: ctx.formatWhen(ctx.sendAt!) }), { id: toastId, description: t("Will be handed to your Hub when it's reachable"), duration: windowMs, action: undoAction });
}

/** "Sends when the files are uploaded" → changed their mind. */
export function cancelQueuedSend(s: ComposeSession): void {
  s.setSendQueued(false);
}

// ───────────────────────────── close ──

/**
 * Close the window and keep the message as a draft. Resolves false when the draft could not be
 * saved: the window then stays open (its banner says why) and nothing claims to be saved.
 */
export async function closeAndKeep(s: ComposeSession, mc: MailClient): Promise<boolean> {
  if (s.view.status !== "ready") {
    dropCompose(s.key);
    return true;
  }
  if (s.view.phase !== "editing") return false;
  if (s.view.uploads.length) return keepAfterUploads(s, mc);
  if (!s.hasUserContent()) {
    // Nothing of the user's in it: don't leave an empty draft behind.
    const id = s.view.draftId;
    const server = s.serverDraft;
    const existedBefore = !!id && !s.createdHere;
    s.suspend();
    dropCompose(s.key);
    if (!id) return true;
    mc.store.remove("draft", id);
    try {
      await mc.api.drafts.remove(id);
      if (existedBefore) toast(t("Empty draft deleted"), { id: `draft:${id}` });
    } catch (e) {
      if (server) mc.store.upsert("draft", server);
      toast.error(t("Couldn't delete the empty draft. It is still in Drafts."), { id: `draft:${id}`, description: errorText(e) });
    }
    return true;
  }
  // A reply typed into before its quoted original arrived: wait a moment for the quote, so the
  // draft is stored with it (it is saved again by itself when it comes).
  if (s.view.quoteState === "loading") await s.whenQuoteSettled(QUOTE_WAIT_ON_CLOSE_MS);
  if (s.isDisposed || s.view.phase !== "editing") return false;
  const unsaved = s.isDirty() || s.view.save === "error" || s.view.save === "saving";
  if (unsaved) {
    const ok = await s.flush();
    if (!ok) return false;
  }
  // The outbox had it: the window is gone and nothing went to Drafts.
  if (s.sentElsewhere) return true;
  const id = s.view.draftId;
  const say = unsaved || s.wroteToServer;
  dropCompose(s.key);
  // Only said when it is true: the server has confirmed this text.
  if (id && say) toast(t("Saved to Drafts"), { id: `draft:${id}`, ...(s.earlierSent ? { description: s.earlierSent } : {}) });
  return true;
}

/**
 * Closed while files are still uploading: the window steps aside, the uploads go on, and the
 * draft is saved once they are in it. A file that fails brings the window back.
 */
async function keepAfterUploads(s: ComposeSession, mc: MailClient): Promise<boolean> {
  const key = s.key;
  const toastId = `uploads:${s.id}`;
  s.setSendQueued(false);
  parkCompose(key);
  toast(t("Saving when the files are uploaded…"), { id: toastId, duration: Infinity });
  const uploaded = await s.uploadsSettled();
  toast.dismiss(toastId);
  // Reopened meanwhile (or signed out): it is in use again.
  if (s.isDisposed || isOnScreen(key)) return false;
  const kept = uploaded && (await closeAndKeep(s, mc));
  if (!kept) unparkCompose(key);
  return kept;
}

// ───────────────────────────── discard ──

const pendingDeletes = new Map<string, () => Promise<void>>();
let pagehideBound = false;

function bindPagehide(): void {
  if (pagehideBound || typeof window === "undefined") return;
  pagehideBound = true;
  // Closing the page inside the undo window: the discard still happens.
  window.addEventListener("pagehide", () => {
    for (const run of [...pendingDeletes.values()]) void run();
  });
}

/**
 * Discard the message. The window closes and the draft leaves the list at once, but it is only
 * deleted when the Undo offer has passed; Undo (button or Z) brings back the window as it was.
 */
export function discardCompose(s: ComposeSession, mc: MailClient): void {
  if (s.view.phase !== "editing") return;
  const key = s.key;
  const id: ID | undefined = s.view.draftId;
  if (!id && !s.hasUserContent() && !s.isDirty() && !s.view.uploads.length && s.view.save !== "saving") {
    // An untouched new message: there is nothing to undo.
    dropCompose(key);
    return;
  }
  s.suspend();
  parkCompose(key);
  if (id) mc.store.remove("draft", id);
  const undoId = `discard:${s.id}`;
  let settled = false;
  let timer: ReturnType<typeof setTimeout> | null = null;

  const finish = async () => {
    if (settled) return;
    settled = true;
    if (timer) clearTimeout(timer);
    pendingDeletes.delete(undoId);
    dropUndo(undoId);
    // A first save may still be on its way: the draft it creates must go too.
    await s.whenIdle();
    const doomed = s.view.draftId ?? id;
    const server = s.serverDraft;
    dropCompose(key);
    if (!doomed) return;
    mc.store.remove("draft", doomed);
    try {
      await mc.api.drafts.remove(doomed);
    } catch (e) {
      if (ApiError.is(e, "not_found")) return;
      if (server) mc.store.upsert("draft", server);
      toast.error(t("Couldn't delete the draft. It is back in Drafts."), { id: undoId, description: errorText(e) });
    }
  };

  const undo = (quiet: boolean) => {
    if (settled) return;
    settled = true;
    if (timer) clearTimeout(timer);
    pendingDeletes.delete(undoId);
    dropUndo(undoId);
    toast.dismiss(undoId);
    const server = s.serverDraft;
    if (server) mc.store.upsert("draft", server);
    s.resume();
    unparkCompose(key, { focus: true });
    if (!quiet) toast(t("Draft is back"), { id: `${undoId}:back`, duration: 2500 });
  };

  timer = setTimeout(() => void finish(), DISCARD_UNDO_MS);
  pendingDeletes.set(undoId, finish);
  bindPagehide();
  pushUndo({ id: undoId, label: N_("Draft discarded"), undo: () => undo(true) });
  toast(t("Draft discarded"), { id: undoId, duration: DISCARD_UNDO_MS, action: { label: t("Undo"), onClick: () => undo(false) } });
}

/**
 * Delete a draft straight from a list (the Drafts view). Same promise as "Discard draft" in the
 * composer: gone from the list at once, deleted only after the Undo offer, back if deleting fails.
 */
export function discardDraft(draft: Draft, mc: MailClient): void {
  const open = compose.get().windows.find((w) => w.draftId === draft.id);
  const session = open ? sessionByKey(open.key) : undefined;
  if (session && session.view.status === "ready") {
    discardCompose(session, mc);
    return;
  }
  if (open) dropCompose(open.key);
  const undoId = `discard:${draft.id}`;
  if (pendingDeletes.has(undoId)) return;
  const kept = localDrafts().get(draft.id, mc.store.getSingleton("user")?.id ?? "");
  localDrafts().remove(draft.id);
  mc.store.remove("draft", draft.id);
  let settled = false;
  let timer: ReturnType<typeof setTimeout> | null = null;

  const finish = async () => {
    if (settled) return;
    settled = true;
    if (timer) clearTimeout(timer);
    pendingDeletes.delete(undoId);
    dropUndo(undoId);
    try {
      await mc.api.drafts.remove(draft.id);
    } catch (e) {
      mc.store.upsert("draft", draft);
      toast.error(t("Couldn't delete the draft. It is back in Drafts."), { id: undoId, description: errorText(e) });
    }
  };

  const undo = (quiet: boolean) => {
    if (settled) return;
    settled = true;
    if (timer) clearTimeout(timer);
    pendingDeletes.delete(undoId);
    dropUndo(undoId);
    toast.dismiss(undoId);
    mc.store.upsert("draft", draft);
    if (kept) localDrafts().write(kept);
    if (!quiet) toast(t("Draft is back"), { id: `${undoId}:back`, duration: 2500 });
  };

  timer = setTimeout(() => void finish(), DISCARD_UNDO_MS);
  pendingDeletes.set(undoId, finish);
  bindPagehide();
  pushUndo({ id: undoId, label: N_("Draft discarded"), undo: () => undo(true) });
  toast(t("Draft discarded"), { id: undoId, duration: DISCARD_UNDO_MS, action: { label: t("Undo"), onClick: () => undo(false) } });
}

/** Tests only. */
export function pendingDiscards(): number {
  return pendingDeletes.size;
}
