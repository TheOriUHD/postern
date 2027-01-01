import { ApiError, canSendWithDraft, conflictDraft, htmlToText, joinPlainDraft, newId, plainSignature, plainTextToHtml, quotePlainLines, splitPlainDraft, type MailClient } from "@postern/core";
import { signatureFor, type CloudLink, type ComposePrefillRequest, type Draft, type DraftInput, type ID, type Identity, type OutboxItem, type SendRequest, type Upload } from "@postern/protocol";
import { errorText } from "../../lib/errors";
import { t } from "../../lib/i18n";
import { joinDraftHtml, mapImageSources, quoteForEditing, quoteInner, splitDraftHtml } from "./draftHtml";
import type { DraftFields, LocalDraftCopy, LocalDrafts } from "./localDrafts";
import { localPrefill, type PrefillAnswer } from "./prefill";
import { resolveSignaturePictures, signaturePictureIds } from "./signaturePictures";

/**
 * Everything one composer window knows, kept outside React.
 *
 * The window on screen is only a view of this: it can be minimized, moved between the
 * conversation and the dock, shown full screen or unmounted with the whole mail screen, and
 * come back with the same text, recipients, attachments and pending save. The session owns
 *  - the draft as typed (fields, body, signature, quote),
 *  - the save queue (debounced autosave, one request at a time, retries, conflicts),
 *  - the copy kept in this browser until the server has confirmed the latest text,
 *  - uploads that are still running.
 */
export type SaveState = "idle" | "dirty" | "saving" | "saved" | "error";
export type QuoteState = "none" | "loading" | "ready" | "failed";
export type Phase = "editing" | "sending" | "discarded";

/**
 * The signature a message from `identity` starts with: the new-mail one, or for a reply or
 * forward the reply one (none → an empty marker, so the Hub adds none either), placed above or
 * below the quoted text as the address is set up.
 */
export function autoSignature(identity: Identity | undefined, replyMode?: string | null): { signature: string | null; signatureRemoved: boolean; signatureBelow: boolean } {
  const sig = identity ? signatureFor(identity, replyMode) : "";
  return { signature: sig || null, signatureRemoved: !sig && !!replyMode && !!identity, signatureBelow: !!replyMode && identity?.signaturePlacement === "below" };
}

export interface PendingUpload {
  id: string;
  name: string;
  /** Becomes a picture in the text, not a file of its own. */
  inline?: boolean;
  /** Being put in cloud storage, to be sent as a link. */
  link?: boolean;
}

export interface SessionView {
  status: "loading" | "ready" | "failed";
  loadError: string | null;
  fields: DraftFields;
  signature: string | null;
  signatureRemoved: boolean;
  /** The signature goes after the quoted text (the sender's choice for replies). */
  signatureBelow: boolean;
  quote: string;
  quoteState: QuoteState;
  quoteError: string | null;
  showCc: boolean;
  showQuote: boolean;
  followUp: { at: string; label: string } | null;
  save: SaveState;
  /** Why the last save failed, in plain words. Stays until a save works. */
  saveError: string | null;
  conflict: Draft | null;
  /** Set once the draft exists on the server. */
  draftId: ID | undefined;
  uploads: PendingUpload[];
  smartFrom: ID | null;
  userPickedFrom: boolean;
  /** Opened from the copy kept in this browser: it was still being written when the app was last closed. */
  restored: boolean;
  phase: Phase;
  sendError: string | null;
  /** Send was pressed while files were still uploading; it goes out when they are done. */
  sendQueued: boolean;
  /** Goes up when the body was replaced from outside the editor (another device, a restored copy). */
  bodyEpoch: number;
  /** Plain-text message (COMPOSE-HTML.md §7): the text area instead of the editor, `quote` is plain text. */
  plainText: boolean;
}

export interface SessionSeed {
  key: string;
  draftId?: ID;
  initial?: Partial<DraftInput>;
  prefill?: ComposePrefillRequest;
  threadId?: ID;
}

/** What the editor on screen offers the session (inline pictures arrive while it may be unmounted). */
export interface EditorPort {
  insertImage(src: string, alt?: string): void;
  replaceImageSrc(from: string, to: string): void;
  /** Add HTML at the end of the text (before the signature, which is kept apart). */
  appendHTML?(html: string): void;
}

export type SessionNotice =
  | { kind: "uploadFailed"; name: string; message: string }
  /** The Hub already has this message in its outbox, exactly as it is here: the window is done. */
  | { kind: "alreadySent"; item: OutboxItem };

export interface SessionDeps {
  mc: MailClient;
  local: LocalDrafts;
  /** The draft now has an id on the server (or a new one). */
  onDraftId?: (key: string, id: ID) => void;
  notify?: (n: SessionNotice) => void;
}

export const AUTOSAVE_MS = 1200;
export const LOCAL_WRITE_MS = 300;
/** Waits between automatic save retries; the last one repeats. */
export const RETRY_MS = [3000, 8000, 20_000, 45_000, 60_000];
/** Above this a save can't ride on a closing page (browsers cap such requests at about 64 KB). */
const KEEPALIVE_MAX_BYTES = 56_000;
/** Clocks differ a little between this device and the server. */
const OWN_SAVE_SLACK_MS = 10_000;

const EMPTY_FIELDS: DraftFields = { identityId: null, to: [], cc: [], bcc: [], subject: "", attachments: [] };
const ALL_TOUCHED = ["to", "cc", "bcc", "subject", "attachments", "identity", "body"];

export function bodyHasContent(html: string): boolean {
  return /<img\b/i.test(html) || htmlToText(html).trim().length > 0;
}

function sameAddresses(a: readonly { email: string }[], b: readonly { email: string }[]): boolean {
  return a.length === b.length && a.every((x, i) => x.email.toLowerCase() === b[i]!.email.toLowerCase());
}

/** Is the draft the server holds what this request tried to store? */
function matchesInput(d: Draft, input: DraftInput): boolean {
  return d.sign === input.sign && d.html === input.html && d.subject.trim() === input.subject.trim() && sameAddresses(d.to, input.to) && sameAddresses(d.cc, input.cc) && sameAddresses(d.bcc, input.bcc);
}

const noop = () => undefined;

function outboxItemOf(e: ApiError): OutboxItem | null {
  return (e.details as { item?: OutboxItem } | undefined)?.item ?? null;
}

function earlierVersionMessage(item: OutboxItem): string {
  if (item.status === "sent") return t("An earlier version of this message has already been sent. Your latest changes are not in it.");
  if (item.status === "scheduled" && !item.isUndoWindow) return t("An earlier version of this message is scheduled to be sent. Your latest changes are not in it.");
  return t("An earlier version of this message is already being sent. Your latest changes are not in it.");
}

function byteLength(text: string): number {
  return typeof TextEncoder === "undefined" ? text.length * 3 : new TextEncoder().encode(text).length;
}

let uploadSeq = 0;

export class ComposeSession {
  readonly key: string;
  private _id: ID;
  private readonly mc: MailClient;
  private readonly local: LocalDrafts;
  private readonly deps: SessionDeps;
  /**
   * Who is writing. Fixed when the window opens: the copy kept in this browser must carry it
   * even when it is written while the session is being ended (expired sign-in).
   */
  private readonly owner: string;
  private seed: SessionSeed;
  private v: SessionView;
  private listeners = new Set<() => void>();

  private _body = "<p></p>";
  private _plain = "";
  /** The body with pictures as cid: references: what "changed" is judged by. */
  private mappedBody = "<p></p>";
  /** Display address of an inline picture → its cid: reference. */
  private inlineMap = new Map<string, string>();
  /** The user chose this message's signature (took it off, put one in, edited it): never swapped for them. */
  private sigByUser = false;
  private ownUrls = new Set<string>();

  private rev = 0;
  private savedRev = 0;
  private base: string | undefined;
  private lastServer: Draft | undefined;
  private lastSavedPayload = "";
  /** A save whose answer never arrived: it may or may not have reached the server. */
  private maybeDelivered: DraftInput | null = null;
  private touched = new Set<string>();
  private pristine = true;

  private saveTimer: ReturnType<typeof setTimeout> | null = null;
  private localTimer: ReturnType<typeof setTimeout> | null = null;
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private retryN = 0;
  private inflight: Promise<ID> | null = null;
  /** The text a send handed over and no later save has shown to be still a draft. */
  private handed: string | null = null;
  /** The outbox already had this message: nothing is left to save or send. */
  sentElsewhere: OutboxItem | null = null;
  /** An earlier version went out; this window's text is a new message now. Why, in words. */
  earlierSent: string | null = null;
  private prefillRun: Promise<void> | null = null;
  private smartFor = "";
  private uploadFailures = 0;
  private settleWaiters: Array<() => void> = [];
  private editor: EditorPort | null = null;
  private unsubscribe: Array<() => void> = [];
  private disposed = false;
  /** False when the browser refused the last local copy (private mode, storage full). */
  private localOk = true;
  private writes = 0;
  /** When the copy this window was opened from was written; null once a save has gone through. */
  private copyAt: number | null = null;
  private readonly fromServerOrCopy: boolean;

  /** Where the caret was and whether the window had the focus, for the next time it is shown. */
  selection: { from: number; to: number } | null = null;
  focusRestore: { target: string; at: number } | null = null;
  /** How often the window was put on screen: only the first time takes the focus by itself. */
  mounts = 0;

  constructor(deps: SessionDeps, seed: SessionSeed, restored?: LocalDraftCopy) {
    this.deps = deps;
    this.mc = deps.mc;
    this.local = deps.local;
    this.seed = seed;
    this.key = seed.key;
    this.owner = restored?.userId ?? this.mc.store.getSingleton("user")?.id ?? "";
    this._id = restored?.id ?? seed.draftId ?? newId("draft");
    this.fromServerOrCopy = !!restored || !!seed.draftId;
    this.v = {
      status: "loading",
      loadError: null,
      fields: EMPTY_FIELDS,
      signature: null,
      signatureRemoved: false,
      signatureBelow: false,
      quote: "",
      quoteState: "none",
      quoteError: null,
      showCc: false,
      showQuote: false,
      followUp: null,
      save: "idle",
      saveError: null,
      conflict: null,
      draftId: undefined,
      uploads: [],
      smartFrom: null,
      userPickedFrom: false,
      restored: false,
      phase: "editing",
      sendError: null,
      sendQueued: false,
      bodyEpoch: 0,
      plainText: false,
    };
    this.unsubscribe.push(this.mc.store.subscribe("draft", () => this.onStoreDraft()));
    this.init(restored);
  }

  // ───────────────────────────── reading ──

  /** The draft's id: on the server once saved, reserved for the first save until then. */
  get id(): ID {
    return this._id;
  }

  get view(): SessionView {
    return this.v;
  }

  getView = (): SessionView => this.v;

  subscribe = (l: () => void): (() => void) => {
    this.listeners.add(l);
    return () => {
      this.listeners.delete(l);
    };
  };

  /** Editor HTML as it is right now (for a plain-text message: its lines as paragraphs). */
  get body(): string {
    return this._body;
  }

  /** The user's text of a plain-text message. */
  get plainBody(): string {
    return this._plain;
  }

  get threadId(): ID | undefined {
    return this.seed.threadId;
  }

  get prefill(): ComposePrefillRequest | undefined {
    return this.seed.prefill;
  }

  get isReply(): boolean {
    const f = this.v.fields;
    return !!(f.inReplyToMessageId || f.forwardOfMessageId || this.seed.prefill);
  }

  /** This window started the draft (it was not opened from Drafts or from a kept copy). */
  get createdHere(): boolean {
    return !this.fromServerOrCopy;
  }

  /** At least one save from this window reached the server. */
  get wroteToServer(): boolean {
    return this.writes > 0;
  }

  /** Typed text the server has not confirmed yet. */
  isDirty(): boolean {
    return this.rev !== this.savedRev;
  }

  /** True while unsaved text exists only in memory (the browser refused to store the copy). */
  get unprotected(): boolean {
    return this.isDirty() && !this.localOk;
  }

  /** Did the user put anything into this message that is worth keeping as a draft? */
  hasUserContent(): boolean {
    const f = this.v.fields;
    // A file on its way is content too.
    if (this.v.uploads.length) return true;
    if (bodyHasContent(this._body)) return true;
    const has = (k: string) => this.touched.has(k);
    if (has("attachments") && f.attachments.length) return true;
    if (has("to") && f.to.length) return true;
    if (has("cc") && f.cc.length) return true;
    if (has("bcc") && f.bcc.length) return true;
    return has("subject") && !!f.subject.trim();
  }

  private patch(p: Partial<SessionView>): void {
    let changed = false;
    for (const k of Object.keys(p) as Array<keyof SessionView>) {
      if (!Object.is(p[k], this.v[k])) {
        changed = true;
        break;
      }
    }
    if (!changed) return;
    this.v = { ...this.v, ...p };
    for (const l of [...this.listeners]) l();
  }


  /** "Request read receipts for new messages" (Settings), where the Hub can do it. */
  private defaultReadReceipt(): boolean | undefined {
    if (!this.mc.store.getSingleton("hub")?.capabilities.includes("readReceipts")) return undefined;
    return this.mc.store.getSingleton("settings")?.requestReadReceipts ? true : undefined;
  }

  private identities(): Identity[] {
    return this.mc.store.list("identity").sort((a, b) => a.sortOrder - b.sortOrder);
  }

  // ───────────────────────────── loading ──

  private init(restored?: LocalDraftCopy): void {
    if (restored) {
      this.applyCopy(restored);
      return;
    }
    if (this.seed.draftId) {
      const copy = this.local.get(this.seed.draftId, this.owner);
      const draft = this.mc.store.get("draft", this.seed.draftId);
      if (copy) {
        if (draft) this.lastServer = draft;
        this.applyCopy(copy);
      } else if (draft) this.applyDraft(draft);
      else void this.fetchDraft();
      return;
    }
    if (this.seed.prefill) {
      const msg = this.mc.store.get("message", this.seed.prefill.messageId);
      if (msg) {
        const ownEmails = this.mc.store.list("mailbox").map((m) => m.email);
        const pre = localPrefill(this.seed.prefill.mode, msg, this.identities(), ownEmails);
        const identity = this.identities().find((i) => i.id === pre.identityId);
        this.setBodyQuietly("<p></p>");
        this.patch({
          status: "ready",
          fields: {
            identityId: pre.identityId,
            to: pre.to,
            cc: pre.cc,
            bcc: [],
            subject: pre.subject,
            attachments: [],
            replyMode: pre.replyMode,
            inReplyToMessageId: pre.inReplyToMessageId,
            forwardOfMessageId: pre.forwardOfMessageId,
            includeOriginalAttachments: pre.includeOriginalAttachments,
            inReplyToHeader: pre.inReplyToHeader,
            referencesHeader: pre.referencesHeader,
            requestReadReceipt: this.defaultReadReceipt(),
          },
          ...autoSignature(identity, pre.replyMode),
          showCc: pre.cc.length > 0,
          // A forward is its quote: show it. A reply's stays folded behind "…".
          showQuote: pre.replyMode === "forward",
          quoteState: "loading",
        });
      }
      this.startPrefill();
      return;
    }
    this.applyInitial(this.seed.initial ?? {});
  }

  private applyInitial(input: Partial<DraftInput>): void {
    const plain = !!input.plainText;
    const parts = plain ? { body: "", ...this.plainParts(input.text ?? "", !!input.replyMode) } : splitDraftHtml(input.html ?? "", { reply: !!input.replyMode });
    const identities = this.identities();
    const identityId = input.identityId ?? identities.find((i) => i.isDefault)?.id ?? identities[0]?.id ?? null;
    const identity = identities.find((i) => i.id === identityId);
    if (!plain) this.setBodyQuietly(parts.body);
    this.patch({
      status: "ready",
      fields: {
        identityId,
        to: input.to ?? [],
        cc: input.cc ?? [],
        bcc: input.bcc ?? [],
        subject: input.subject ?? "",
        attachments: [],
        replyMode: input.replyMode,
        inReplyToMessageId: input.inReplyToMessageId,
        forwardOfMessageId: input.forwardOfMessageId,
        includeOriginalAttachments: input.includeOriginalAttachments,
        inReplyToHeader: input.inReplyToHeader,
        referencesHeader: input.referencesHeader,
        requestReadReceipt: input.requestReadReceipt ?? this.defaultReadReceipt(),
        sign: input.sign,
      },
      // A new message gets the sender's signature.
      ...(parts.signature || parts.signatureRemoved
        ? { signature: parts.signature, signatureRemoved: !!parts.signatureRemoved && !plain, signatureBelow: !!parts.signatureBelow }
        : autoSignature(identity, input.replyMode)),
      quote: parts.quote,
      quoteState: parts.quote ? "ready" : "none",
      showCc: !!(input.cc?.length || input.bcc?.length),
      // "New message from {address}" is a choice; Smart From must not undo it.
      userPickedFrom: !!input.identityId,
      plainText: plain,
    });
  }

  private applyDraft(draft: Draft): void {
    const parts = this.partsOf(draft);
    this.lastServer = draft;
    this.base = draft.updatedAt;
    this.touched = new Set(ALL_TOUCHED);
    this.pristine = false;
    this.patch({
      status: "ready",
      loadError: null,
      fields: this.fieldsOf(draft),
      signature: parts.signature,
      signatureRemoved: !!parts.signatureRemoved,
      signatureBelow: !!parts.signatureBelow,
      quote: parts.quote,
      quoteState: parts.quote ? "ready" : "none",
      showCc: draft.cc.length > 0 || draft.bcc.length > 0,
      showQuote: draft.replyMode === "forward",
      draftId: draft.id,
      save: "saved",
      userPickedFrom: true,
      plainText: !!draft.plainText,
    });
    this.lastSavedPayload = JSON.stringify(this.buildInput());
    void this.resolveInlineImages();
  }

  /** A stored draft's parts; the text is set in the session as a side effect. */
  private partsOf(draft: Draft): { signature: string | null; signatureRemoved?: boolean; signatureBelow?: boolean; quote: string } {
    if (draft.plainText) return this.plainParts(draft.text ?? "", !!draft.replyMode);
    const parts = splitDraftHtml(draft.html, { reply: !!draft.replyMode });
    this._plain = "";
    this.setBodyQuietly(parts.body);
    return parts;
  }

  private fieldsOf(draft: Draft): DraftFields {
    return {
      identityId: draft.identityId,
      to: draft.to,
      cc: draft.cc,
      bcc: draft.bcc,
      subject: draft.subject,
      attachments: draft.attachments,
      replyMode: draft.replyMode,
      inReplyToMessageId: draft.inReplyToMessageId,
      forwardOfMessageId: draft.forwardOfMessageId,
      includeOriginalAttachments: draft.includeOriginalAttachments,
      inReplyToHeader: draft.inReplyToHeader,
      referencesHeader: draft.referencesHeader,
      requestReadReceipt: draft.requestReadReceipt,
      sign: draft.sign,
    };
  }

  /** Open with the text this browser kept: it is newer than anything the server has. */
  private applyCopy(copy: LocalDraftCopy): void {
    this.seed = { ...this.seed, threadId: this.seed.threadId ?? copy.threadId, prefill: this.seed.prefill ?? copy.prefill };
    this.touched = new Set(copy.touched);
    this.pristine = false;
    this.base = copy.base;
    this.copyAt = copy.at;
    this.handed = copy.handed ?? null;
    if (copy.plainText) this.setPlainQuietly(copy.body);
    else this.setBodyQuietly(copy.body);
    const refetchQuote = !!copy.quoteDropped && !!this.seed.prefill;
    this.patch({
      status: "ready",
      loadError: null,
      fields: copy.fields,
      signature: copy.signature,
      signatureRemoved: copy.signatureRemoved,
      signatureBelow: !!copy.signatureBelow,
      quote: copy.quote,
      quoteState: refetchQuote ? "loading" : copy.quote ? "ready" : "none",
      showCc: copy.showCc,
      showQuote: copy.fields.replyMode === "forward",
      followUp: copy.followUp,
      draftId: copy.onServer ? copy.id : undefined,
      userPickedFrom: true,
      restored: true,
      save: "dirty",
      plainText: !!copy.plainText,
    });
    // Unsaved by definition: get it to the server right away.
    this.rev = 1;
    this.savedRev = 0;
    this.saveTimer = setTimeout(() => {
      this.saveTimer = null;
      void this.save().catch(noop);
    }, 0);
    if (refetchQuote) this.startPrefill();
    void this.resolveInlineImages();
  }

  private async fetchDraft(): Promise<void> {
    const id = this.seed.draftId!;
    try {
      const draft = (await this.mc.api.drafts.list()).drafts.find((d) => d.id === id);
      if (this.disposed) return;
      if (!draft) {
        this.patch({ status: "failed", loadError: t("This draft is gone. It may have been sent or deleted on another device.") });
        return;
      }
      this.applyDraft(draft);
    } catch (e) {
      if (!this.disposed) this.patch({ status: "failed", loadError: errorText(e) });
    }
  }

  /** Try again after the composer could not open (draft or original message not loaded). */
  retryLoad(): void {
    if (this.v.status !== "failed") return;
    this.patch({ status: "loading", loadError: null });
    if (this.seed.draftId) void this.fetchDraft();
    else if (this.seed.prefill) this.startPrefill();
    else this.applyInitial(this.seed.initial ?? {});
  }

  private startPrefill(): void {
    const req = this.seed.prefill;
    if (!req) return;
    const run = (async () => {
      try {
        const answer = await this.mc.api.compose.prefill(req);
        if (this.disposed) return;
        this.mergePrefill(answer);
      } catch (e) {
        if (this.disposed) return;
        if (this.v.status !== "ready") this.patch({ status: "failed", loadError: errorText(e) });
        else this.patch({ quoteState: "failed", quoteError: errorText(e) });
      }
    })();
    this.prefillRun = run;
    void run.finally(() => {
      if (this.prefillRun === run) this.prefillRun = null;
    });
  }

  /** Fetch the quoted original again after it could not be loaded. */
  retryQuote(): void {
    if (this.v.quoteState !== "failed") return;
    this.patch({ quoteState: "loading", quoteError: null });
    this.startPrefill();
  }

  /** The Hub's answer: take the quote, and everything the user has not changed in the meantime. */
  private mergePrefill(answer: PrefillAnswer): void {
    const plainAnswer = !!this.seed.prefill?.plainText;
    const prev = this._plain;
    const parts = plainAnswer ? { body: "", ...this.plainParts(answer.text ?? "", true) } : splitDraftHtml(answer.html ?? "", { reply: true });
    if (plainAnswer) this.setPlainQuietly(prev);
    const f = this.v.fields;
    const fresh = this.v.status !== "ready";
    const keep = (k: string) => !fresh && this.touched.has(k);
    const identityId = keep("identity") || this.v.userPickedFrom ? f.identityId : (answer.identityId ?? f.identityId);
    let attachments = f.attachments;
    if (answer.attachmentIds?.length) {
      // Forward in the desktop app: the original's files were copied for sending and come back
      // as ids. Without them here the forward would go out with no attachments.
      const original = answer.forwardOfMessageId ? (this.mc.store.get("message", answer.forwardOfMessageId)?.attachments.filter((a) => !a.inline) ?? []) : [];
      const copied: Upload[] = answer.attachmentIds.map((id, i) => ({
        id,
        filename: original[i]?.filename ?? t("Attachment {n}", { n: i + 1 }),
        contentType: original[i]?.contentType ?? "application/octet-stream",
        size: original[i]?.size ?? 0,
      }));
      const known = new Set(copied.map((u) => u.id));
      attachments = [...copied, ...f.attachments.filter((u) => !known.has(u.id))];
    }
    const fields: DraftFields = {
      ...f,
      identityId,
      to: keep("to") ? f.to : (answer.to ?? f.to),
      cc: keep("cc") ? f.cc : (answer.cc ?? f.cc),
      bcc: keep("bcc") ? f.bcc : (answer.bcc ?? f.bcc),
      subject: keep("subject") ? f.subject : (answer.subject ?? f.subject),
      attachments,
      replyMode: answer.replyMode ?? f.replyMode,
      inReplyToMessageId: answer.inReplyToMessageId ?? f.inReplyToMessageId,
      forwardOfMessageId: answer.forwardOfMessageId ?? f.forwardOfMessageId,
      includeOriginalAttachments: answer.attachmentIds?.length ? false : (answer.includeOriginalAttachments ?? f.includeOriginalAttachments),
      inReplyToHeader: answer.inReplyToHeader ?? f.inReplyToHeader,
      referencesHeader: answer.referencesHeader ?? f.referencesHeader,
    };
    // The signature follows the sender the Hub chose, unless the user already decided.
    let sig: Pick<SessionView, "signature" | "signatureRemoved" | "signatureBelow"> = { signature: this.v.signature, signatureRemoved: this.v.signatureRemoved, signatureBelow: this.v.signatureBelow };
    if (!this.sigByUser) {
      const hubWrote = !!(parts.signature || parts.signatureRemoved);
      // What the Hub wrote is for the sender it chose: the reply signature (or its "none"
      // marker), above or below the quote. For another sender, or from an older Hub that wrote
      // none, the signature comes from the sender's settings.
      if (hubWrote && (answer.identityId ?? identityId) === identityId) sig = { signature: parts.signature, signatureRemoved: !!parts.signatureRemoved, signatureBelow: !!parts.signatureBelow };
      else if (fresh || identityId !== f.identityId || !hubWrote) sig = autoSignature(this.identities().find((i) => i.id === identityId), fields.replyMode);
    }
    if (fresh && !plainAnswer) this.setBodyQuietly(parts.body);
    // A plain answer for a window already switched back to rich text (or the other way round).
    let quote = parts.quote;
    if (plainAnswer && !this.v.plainText && this.v.status === "ready") quote = plainQuoteToRich(quote);
    else if (!plainAnswer && this.v.plainText) quote = richQuoteToPlain(quote);
    this.patch({
      status: "ready",
      loadError: null,
      fields,
      ...sig,
      ...(fresh && plainAnswer ? { plainText: true } : {}),
      quote,
      quoteState: quote ? "ready" : "none",
      quoteError: null,
      showCc: this.v.showCc || fields.cc.length > 0 || fields.bcc.length > 0,
      showQuote: this.v.showQuote || fields.replyMode === "forward",
    });
    // Only a message the user has started on is worth saving again with the quote.
    if (!this.pristine || this.v.draftId) this.bump();
  }

  // ───────────────────────────── editing ──

  /** A plain-text draft's text, opened: the user's text, signature (kept as HTML) and plain quote. */
  private plainParts(text: string, reply: boolean): { signature: string | null; signatureRemoved: boolean; signatureBelow?: boolean; quote: string } {
    const parts = splitPlainDraft(text, { reply });
    this.setPlainQuietly(parts.body);
    const sig = parts.signature.replace(/^-- \n?/, "");
    return { signature: sig ? plainTextToHtml(sig) : null, signatureRemoved: !sig, quote: parts.quote };
  }

  private setPlainQuietly(text: string): void {
    this._plain = text;
    this._body = plainTextToHtml(text);
    this.mappedBody = this._body;
  }

  /** From the plain-text area, on every change. */
  setPlainBody(text: string): void {
    if (text === this._plain) return;
    this.setPlainQuietly(text);
    this.touched.add("body");
    this.bump();
  }

  /**
   * Switch between rich and plain text. `text` is the editor's text converted to plain text
   * (switching on); switching off turns each line into a paragraph.
   */
  setPlainText(on: boolean, text = ""): void {
    if (on === this.v.plainText) return;
    if (on) {
      this.setPlainQuietly(text);
      this.patch({ plainText: true, quote: richQuoteToPlain(this.v.quote), quoteState: this.v.quote ? "ready" : this.v.quoteState });
    } else {
      this.setBodyQuietly(plainTextToHtml(this._plain));
      this._plain = "";
      this.patch({ plainText: false, quote: plainQuoteToRich(this.v.quote), bodyEpoch: this.v.bodyEpoch + 1 });
    }
    this.touched.add("body");
    this.bump();
  }

  private setBodyQuietly(html: string): void {
    this._body = html || "<p></p>";
    this.mappedBody = mapImageSources(this._body, this.inlineMap);
  }

  /** From the editor, on every change. Only real changes count (not a picture's address being swapped). */
  setBody(html: string): void {
    const mapped = mapImageSources(html, this.inlineMap);
    this._body = html;
    if (mapped === this.mappedBody) return;
    this.mappedBody = mapped;
    this.touched.add("body");
    this.bump();
  }

  setRecipients(kind: "to" | "cc" | "bcc", list: DraftFields["to"]): void {
    this.touched.add(kind);
    this.patch({ fields: { ...this.v.fields, [kind]: list }, sendError: null });
    this.bump();
    if (kind === "to") this.maybeSmartFrom();
  }

  setSubject(subject: string): void {
    if (subject === this.v.fields.subject) return;
    this.touched.add("subject");
    this.patch({ fields: { ...this.v.fields, subject } });
    this.bump();
  }

  setRequestReadReceipt(on: boolean): void {
    if (!!this.v.fields.requestReadReceipt === on) return;
    this.touched.add("options");
    this.patch({ fields: { ...this.v.fields, requestReadReceipt: on } });
    this.bump();
  }

  /** The person's own choice for this message; until then the certificate decides. */
  setSign(on: boolean): void {
    if (this.v.fields.sign === on) return;
    this.touched.add("options");
    this.patch({ fields: { ...this.v.fields, sign: on }, sendError: null });
    this.bump();
  }

  /** Files that come from elsewhere (a template's files), already uploaded. */
  addAttachments(uploads: Upload[]): void {
    if (!uploads.length) return;
    const known = new Set(this.v.fields.attachments.map((a) => a.id));
    this.touched.add("attachments");
    this.patch({ fields: { ...this.v.fields, attachments: [...this.v.fields.attachments, ...uploads.filter((u) => !known.has(u.id))] } });
    this.bump();
  }

  /**
   * Share a file as a OneDrive / Google Drive link instead of attaching it (capability
   * "cloudLinks"): a file of its own, or an attachment already uploaded (which is then removed).
   * It counts as uploading meanwhile, so a send waits for the link. `linkHtml` writes the paragraph.
   */
  async shareAsLink(mailboxId: ID, source: { file: File } | { upload: Upload }, linkHtml: (link: CloudLink) => string): Promise<boolean> {
    const pid = `u${++uploadSeq}`;
    const name = "file" in source ? source.file.name : source.upload.filename;
    this.patch({ uploads: [...this.v.uploads, { id: pid, name, link: true }] });
    try {
      const link = await this.mc.api.cloudLinks.create(mailboxId, "file" in source ? { file: source.file, filename: source.file.name } : { uploadId: source.upload.id });
      if (this.disposed) return false;
      if ("upload" in source) this.removeAttachment(source.upload.id);
      const html = linkHtml(link);
      if (this.editor?.appendHTML) this.editor.appendHTML(html);
      else {
        this._body = `${this._body}${html}`;
        this.mappedBody = mapImageSources(this._body, this.inlineMap);
        this.touched.add("body");
        this.patch({ bodyEpoch: this.v.bodyEpoch + 1 });
        this.bump();
      }
      return true;
    } catch (e) {
      this.uploadFailures++;
      if (!this.disposed) this.deps.notify?.({ kind: "uploadFailed", name, message: errorText(e) });
      return false;
    } finally {
      if (!this.disposed) {
        this.patch({ uploads: this.v.uploads.filter((x) => x.id !== pid) });
        if (!this.v.uploads.length) {
          const waiting = this.settleWaiters;
          this.settleWaiters = [];
          for (const w of waiting) w();
        }
      }
    }
  }

  removeAttachment(id: ID): void {
    this.touched.add("attachments");
    this.patch({ fields: { ...this.v.fields, attachments: this.v.fields.attachments.filter((a) => a.id !== id) } });
    this.bump();
  }

  /** Stop including the forwarded message's own attachments. */
  dropOriginalAttachments(): void {
    this.patch({ fields: { ...this.v.fields, includeOriginalAttachments: false } });
    this.bump();
  }

  setShowCc(show: boolean): void {
    this.patch({ showCc: show });
  }

  setShowQuote(show: boolean): void {
    this.patch({ showQuote: show });
  }

  setFollowUp(f: { at: string; label: string } | null): void {
    this.patch({ followUp: f });
    if (this.isDirty()) this.scheduleLocal();
  }

  dismissRestored(): void {
    this.patch({ restored: false });
  }

  switchIdentity(id: ID, byUser = true): void {
    const identities = this.identities();
    const next = identities.find((i) => i.id === id);
    if (!next) return;
    const prev = identities.find((i) => i.id === this.v.fields.identityId);
    const mode = this.v.fields.replyMode;
    // Swap the signature if it is still the previous sender's (for this kind of message).
    const prevSig = prev ? signatureFor(prev, mode) : "";
    const untouched = !this.sigByUser && (this.v.signatureRemoved ? !prevSig || !prev : !this.v.signature || this.v.signature === prevSig);
    const sig = untouched ? autoSignature(next, mode) : {};
    if (byUser) this.touched.add("identity");
    this.patch({ fields: { ...this.v.fields, identityId: id }, ...sig, userPickedFrom: this.v.userPickedFrom || byUser });
    if (byUser || !this.pristine) this.bump();
  }

  /** Mailboxes arrived after the window opened: take the default sender. */
  adoptDefaultIdentity(): void {
    if (this.v.fields.identityId || this.v.status !== "ready") return;
    const identities = this.identities();
    const pick = identities.find((i) => i.isDefault) ?? identities[0];
    if (pick) this.switchIdentity(pick.id, false);
  }

  /** Take the signature off this message. */
  removeSignature(): void {
    if (this.v.signatureRemoved) return;
    this.sigByUser = true;
    this.patch({ signatureRemoved: true });
    this.bump();
  }

  /** Put the sender's signature back. */
  restoreSignature(): void {
    const identity = this.identities().find((i) => i.id === this.v.fields.identityId);
    const fallback = identity ? signatureFor(identity, this.v.fields.replyMode) || identity.signatureHtml : "";
    this.sigByUser = true;
    this.patch({ signatureRemoved: false, signature: this.v.signature ?? (fallback || null) });
    this.bump();
  }

  /** Use one of the sender's signatures for this message, or none (`null`). */
  chooseSignature(html: string | null): void {
    this.sigByUser = true;
    if (html === null) this.patch({ signatureRemoved: true });
    else {
      const identity = this.identities().find((i) => i.id === this.v.fields.identityId);
      this.patch({ signature: html, signatureRemoved: false, signatureBelow: this.v.signatureBelow || (!!this.v.fields.replyMode && identity?.signaturePlacement === "below") });
    }
    this.bump();
  }

  /** Hand the signature to the editor so it can be changed for this message; none is added on top. */
  takeSignature(): string {
    const html = this.v.signatureRemoved ? "" : (this.v.signature ?? "");
    this.sigByUser = true;
    this.patch({ signatureRemoved: true });
    this.bump();
    // Its pictures, once the editor has the text.
    if (signaturePictureIds(html).length) setTimeout(() => void this.resolveSignaturePictures(), 0);
    return html;
  }

  /** Send without the quoted original. Returns what was removed, to put it back. */
  removeQuote(): string {
    const quote = this.v.quote;
    this.patch({ quote: "", quoteState: "none", quoteError: null });
    this.bump();
    return quote;
  }

  restoreQuote(quote: string): void {
    this.patch({ quote, quoteState: quote ? "ready" : "none" });
    this.bump();
  }

  /** Hand the quoted original to the editor so it can be edited or answered in between. */
  takeQuote(): { html: string; previous: string } {
    const previous = this.v.quote;
    const html = quoteForEditing(previous);
    this.patch({ quote: "", quoteState: "none" });
    this.bump();
    return { html, previous };
  }

  private maybeSmartFrom(): void {
    const first = this.v.fields.to[0]?.email;
    if (!first || this.isReply || first === this.smartFor) return;
    this.smartFor = first;
    this.mc.api.compose
      .identity({ to: this.v.fields.to })
      .then((r) => {
        if (this.disposed) return;
        this.patch({ smartFrom: r.identityId ?? null });
        if (!r.identityId) return;
        if (!this.v.userPickedFrom) this.switchIdentity(r.identityId, false);
      })
      .catch(noop);
  }

  private bump(): void {
    this.rev++;
    this.pristine = false;
    if (this.v.phase !== "editing") return;
    // "Not saved" stays up until a save works; it must not blink away with every key.
    if (this.v.save !== "saving" && this.v.save !== "error") this.patch({ save: "dirty" });
    this.scheduleLocal();
    this.scheduleSave();
  }

  // ───────────────────────────── inline pictures and attachments ──

  attachEditor(port: EditorPort): void {
    this.editor = port;
  }

  detachEditor(port: EditorPort): void {
    if (this.editor === port) this.editor = null;
  }

  /** A saved draft holds pictures as cid: references; show them from the uploaded files. */
  private async resolveInlineImages(): Promise<void> {
    const inline = this.v.fields.attachments.filter((a) => a.contentId && this._body.includes(`cid:${a.contentId}`));
    for (const up of inline) {
      try {
        const blob = await this.mc.api.uploads.blob(up.id);
        if (this.disposed) return;
        const url = URL.createObjectURL(blob);
        const cid = `cid:${up.contentId}`;
        this.ownUrls.add(url);
        this.inlineMap.set(url, cid);
        this._body = this._body.split(`src="${cid}"`).join(`src="${url}"`);
        if (this.editor) this.editor.replaceImageSrc(cid, url);
        else this.patch({ bodyEpoch: this.v.bodyEpoch + 1 });
      } catch {
        /* the picture stays a placeholder; the reference is kept and still sent */
      }
    }
    await this.resolveSignaturePictures();
  }

  /**
   * Pictures of a signature that became part of the text (/api/v1/uploads/{id}): where the page
   * can't load that address itself, show them from the fetched file. The address is what is saved.
   */
  private async resolveSignaturePictures(): Promise<void> {
    if (!signaturePictureIds(this._body).length) return;
    const shown = await resolveSignaturePictures(this.mc, this._body);
    if (this.disposed) return;
    for (const [url, path] of shown) {
      this.inlineMap.set(url, path);
      if (!this._body.includes(`src="${path}"`)) continue;
      this._body = this._body.split(`src="${path}"`).join(`src="${url}"`);
      if (this.editor) this.editor.replaceImageSrc(path, url);
      else this.patch({ bodyEpoch: this.v.bodyEpoch + 1 });
    }
  }

  async upload(files: File[], inline: boolean): Promise<void> {
    // Every file counts as "uploading" from the start, so a queued send waits for all of them.
    const queue = files.map((file) => ({ file, pid: `u${++uploadSeq}` }));
    this.patch({ uploads: [...this.v.uploads, ...queue.map((q) => ({ id: q.pid, name: q.file.name, inline: inline && q.file.type.startsWith("image/") }))] });
    for (const { file, pid } of queue) {
      if (this.disposed) return;
      try {
        const asPicture = inline && file.type.startsWith("image/");
        const up = await this.mc.api.uploads.create(file, { inline: asPicture });
        if (this.disposed) return;
        if (asPicture && up.contentId) {
          const src = URL.createObjectURL(file);
          this.ownUrls.add(src);
          this.inlineMap.set(src, `cid:${up.contentId}`);
          if (this.editor) this.editor.insertImage(src, file.name);
          else {
            // The window is not on screen right now: the picture goes to the end of the text.
            this._body = `${this._body}<p><img src="${src}" alt="${file.name.replace(/"/g, "&quot;")}"></p>`;
            this.mappedBody = mapImageSources(this._body, this.inlineMap);
            this.patch({ bodyEpoch: this.v.bodyEpoch + 1 });
          }
        }
        this.touched.add("attachments");
        this.patch({ fields: { ...this.v.fields, attachments: [...this.v.fields.attachments, up] } });
        this.bump();
      } catch (e) {
        this.uploadFailures++;
        if (!this.disposed) this.deps.notify?.({ kind: "uploadFailed", name: file.name, message: e instanceof ApiError && e.code === "too_large" ? t("It's too large.") : errorText(e) });
      } finally {
        if (!this.disposed) {
          this.patch({ uploads: this.v.uploads.filter((x) => x.id !== pid) });
          if (!this.v.uploads.length) {
            const waiting = this.settleWaiters;
            this.settleWaiters = [];
            for (const w of waiting) w();
          }
        }
      }
    }
  }

  /** Resolves when no upload is running; true when none failed since the call. */
  async uploadsSettled(): Promise<boolean> {
    const failuresBefore = this.uploadFailures;
    while (this.v.uploads.length && !this.disposed) await new Promise<void>((r) => this.settleWaiters.push(r));
    return this.uploadFailures === failuresBefore;
  }

  setSendQueued(queued: boolean): void {
    this.patch({ sendQueued: queued });
  }

  // ───────────────────────────── saving ──

  private buildInput(): DraftInput {
    const f = this.v.fields;
    if (this.v.plainText) {
      const text = joinPlainDraft({ body: this._plain, signature: this.v.signatureRemoved ? "" : plainSignature(this.v.signature), quote: this.v.quote });
      return {
        identityId: f.identityId,
        to: f.to,
        cc: f.cc,
        bcc: f.bcc,
        subject: f.subject,
        html: "",
        text,
        plainText: true,
        attachmentIds: f.attachments.map((a) => a.id),
        replyMode: f.replyMode,
        inReplyToMessageId: f.inReplyToMessageId,
        forwardOfMessageId: f.forwardOfMessageId,
        includeOriginalAttachments: f.includeOriginalAttachments,
        inReplyToHeader: f.inReplyToHeader,
        referencesHeader: f.referencesHeader,
        requestReadReceipt: f.requestReadReceipt,
        sign: f.sign,
      };
    }
    const html = joinDraftHtml({ body: mapImageSources(this._body, this.inlineMap), signature: this.v.signature, signatureRemoved: this.v.signatureRemoved, signatureBelow: this.v.signatureBelow, quote: this.v.quote });
    // No `text`: the Hub derives a better plain-text part than we could, and saves stay half the size.
    return {
      identityId: f.identityId,
      to: f.to,
      cc: f.cc,
      bcc: f.bcc,
      subject: f.subject,
      html,
      attachmentIds: f.attachments.map((a) => a.id),
      replyMode: f.replyMode,
      inReplyToMessageId: f.inReplyToMessageId,
      forwardOfMessageId: f.forwardOfMessageId,
      includeOriginalAttachments: f.includeOriginalAttachments,
      inReplyToHeader: f.inReplyToHeader,
      referencesHeader: f.referencesHeader,
      requestReadReceipt: f.requestReadReceipt,
      sign: f.sign,
    };
  }

  private scheduleSave(): void {
    if (this.saveTimer) clearTimeout(this.saveTimer);
    this.saveTimer = setTimeout(() => {
      this.saveTimer = null;
      void this.save().catch(noop);
    }, AUTOSAVE_MS);
  }

  private clearTimers(): void {
    if (this.saveTimer) clearTimeout(this.saveTimer);
    if (this.retryTimer) clearTimeout(this.retryTimer);
    this.saveTimer = null;
    this.retryTimer = null;
  }

  /**
   * Save now. One request at a time; resolves to the draft id when the server has stored the
   * text as it was when the request was built. Rejects when the save failed (the text is then
   * still here, in the copy kept in this browser, and a retry is scheduled).
   * `must`: create the draft even when it is empty (sending needs one).
   */
  async save(opts: { force?: boolean; must?: boolean; keepalive?: boolean } = {}): Promise<ID> {
    if (this.v.status !== "ready") throw new Error(t("This message is still loading."));
    if (this.disposed) throw new Error(t("This message window is closed."));
    this.clearTimers();
    while (this.inflight) await this.inflight.catch(noop);
    const rev = this.rev;
    const input = this.buildInput();
    const payload = JSON.stringify(input);
    if (!this.v.draftId && !opts.must && !this.hasUserContent()) {
      // Typed and deleted again before anything was saved: there is nothing to keep.
      this.savedRev = rev;
      this.local.remove(this._id);
      this.patch({ save: "idle", saveError: null });
      return this._id;
    }
    if (this.v.draftId && !opts.force && !this.v.conflict && payload === this.lastSavedPayload) {
      this.confirmSaved(rev);
      return this.v.draftId;
    }
    const run = this.request(input, payload, rev, opts);
    this.inflight = run;
    try {
      return await run;
    } finally {
      if (this.inflight === run) this.inflight = null;
    }
  }

  private async request(input: DraftInput, payload: string, rev: number, opts: { force?: boolean; keepalive?: boolean }): Promise<ID> {
    this.patch({ save: "saving" });
    const write = opts.keepalive && byteLength(payload) < KEEPALIVE_MAX_BYTES ? { keepalive: true } : undefined;
    const drafts = this.mc.api.drafts;
    try {
      let d: Draft;
      if (this.v.draftId) {
        try {
          d = await drafts.update(this.v.draftId, { ...input, baseUpdatedAt: opts.force ? undefined : this.base }, write);
        } catch (e) {
          const theirs = ApiError.is(e, "conflict") ? (e.details as { draft?: Draft } | undefined)?.draft : undefined;
          if (theirs && matchesInput(theirs, input)) {
            // The server already holds exactly this text: a save of ours got through without
            // us hearing back (typically the last save of a page that was closing).
            d = theirs;
          } else if (theirs && this.isOwnEarlierSave(theirs)) {
            // Not another device: an earlier save of ours, whose answer was lost on the way back.
            d = await drafts.update(this.v.draftId, { ...input, baseUpdatedAt: theirs.updatedAt }, write);
          } else if (ApiError.is(e, "not_found")) {
            // Sent or deleted from somewhere else while this window was open. An older Hub answers
            // the same for a message in its outbox: ask it before making a second draft.
            const queued = await this.outboxItemFor(this.v.draftId);
            if (queued) throw new ApiError(409, "already_sending", "", { item: queued });
            // Deleted: the text typed here is kept as a new draft rather than dropped.
            this.local.remove(this._id);
            this._id = newId("draft");
            this.base = undefined;
            this.patch({ draftId: undefined });
            d = await this.createDraft(input, write);
          } else throw e;
        }
      } else d = await this.createDraft(input, write);
      return this.stored(d, payload, rev);
    } catch (e) {
      if (this.disposed) throw e;
      const item = ApiError.is(e, "already_sending") ? outboxItemOf(e) : null;
      if (item) return this.alreadySending(item, input, payload, rev, write);
      const conflict = ApiError.is(e, "conflict") ? ((e.details as { draft?: Draft } | undefined)?.draft ?? null) : null;
      if (e instanceof ApiError && (e.isNetwork || e.code === "timeout")) this.maybeDelivered = input;
      this.patch({ save: "error", saveError: conflict ? null : errorText(e), conflict: conflict ?? this.v.conflict });
      this.persistLocalNow();
      // A conflict waits for the user's choice; anything else that can pass is tried again.
      if (!conflict && e instanceof ApiError && e.isTransient && this.v.phase === "editing") this.scheduleRetry();
      throw e;
    }
  }

  /** The Hub stored this text: it is a draft there. */
  private stored(d: Draft, payload: string, rev: number): ID {
    // Saved after a send that failed, with nothing new in it: "Not sent" stays on screen.
    const unchanged = payload === this.handed;
    this.handed = null;
    this.copyAt = null;
    this.maybeDelivered = null;
    this.writes++;
    this.base = d.updatedAt;
    this.lastServer = d;
    this.lastSavedPayload = payload;
    this.retryN = 0;
    const idChanged = this.v.draftId !== d.id;
    this._id = d.id;
    // A discarded message must not come back into the Drafts list because a save that was
    // already on its way finished afterwards.
    if (this.v.phase !== "discarded") this.mc.store.upsert("draft", d);
    this.patch({ draftId: d.id, conflict: null, saveError: null, sendError: unchanged ? this.v.sendError : null });
    if (idChanged) this.deps.onDraftId?.(this.key, d.id);
    this.confirmSaved(rev);
    return d.id;
  }

  /** This draft's place in the outbox, if it has one. Throws when the Hub can't be asked. */
  private async outboxItemFor(draftId: ID): Promise<OutboxItem | null> {
    const { items } = await this.mc.api.outbox.list();
    return items.find((i) => i.draftId === draftId && i.status !== "canceled") ?? null;
  }

  /**
   * A save met the message in the outbox. Text as it was handed over: the window is done.
   * Changed since: it stays, as a new message, and says that the earlier one is on its way.
   */
  private async alreadySending(item: OutboxItem, input: DraftInput, payload: string, rev: number, write: { keepalive: boolean } | undefined): Promise<ID> {
    if (item.status === "failed") {
      // It did not go out: back to the drafts, with what is here.
      const back = await this.mc.api.outbox.cancel(item.id);
      const d = await this.mc.api.drafts.update(item.draftId, { ...input, baseUpdatedAt: back?.updatedAt }, write);
      const id = this.stored(d, payload, rev);
      // It may be out: only the person's own next Send sends it again.
      const ask = item.maybeSent ? t("It may already have been delivered. Send it again?") : null;
      if (ask && this.v.phase === "sending") throw new Error(ask);
      this.patch({ sendError: ask ?? item.error ?? null });
      return id;
    }
    this.mc.store.upsert("outbox", item);
    if (payload === (this.handed ?? this.lastSavedPayload)) {
      // While sending, `send` takes it from here.
      if (this.v.phase === "sending") return item.draftId;
      this.sentElsewhere = item;
      this.clearTimers();
      this.savedRev = this.rev;
      this.local.remove(this._id);
      this.mc.store.remove("draft", item.draftId);
      this.patch({ save: "saved", saveError: null, sendError: null });
      if (this.v.phase === "editing") this.deps.notify?.({ kind: "alreadySent", item });
      return item.draftId;
    }
    const message = earlierVersionMessage(item);
    this.local.remove(this._id);
    this.mc.store.remove("draft", item.draftId);
    this._id = newId("draft");
    this.base = undefined;
    this.lastSavedPayload = "";
    this.handed = null;
    this.earlierSent = message;
    this.patch({ draftId: undefined });
    const id = this.stored(await this.createDraft(input, write), payload, rev);
    // Never sent on in the same breath: a second message only goes when the person says so.
    if (this.v.phase === "sending") throw new Error(message);
    this.patch({ sendError: message });
    return id;
  }

  private async createDraft(input: DraftInput, write: { keepalive: boolean } | undefined): Promise<Draft> {
    const drafts = this.mc.api.drafts;
    const d = await drafts.create({ ...input, id: this._id }, write);
    // The id may already be taken by an earlier try of ours that reached the server unheard:
    // the server then answers with that older version. Bring it up to date.
    return matchesInput(d, input) ? d : drafts.update(d.id, { ...input, baseUpdatedAt: d.updatedAt }, write);
  }

  /** A newer version on the server that is really an earlier save of this very text. */
  private isOwnEarlierSave(theirs: Draft): boolean {
    if (this.maybeDelivered && matchesInput(theirs, this.maybeDelivered)) return true;
    // Opened from the copy kept in this browser: a version this device wrote before that copy
    // was made is older than what is here.
    if (this.copyAt === null || !theirs.lastDeviceId) return false;
    const written = Date.parse(theirs.updatedAt);
    return theirs.lastDeviceId === this.mc.store.getSingleton("device")?.id && Number.isFinite(written) && written <= this.copyAt + OWN_SAVE_SLACK_MS;
  }

  private confirmSaved(rev: number): void {
    if (rev > this.savedRev) this.savedRev = rev;
    if (this.savedRev === this.rev) {
      if (this.localTimer) clearTimeout(this.localTimer);
      this.localTimer = null;
      this.local.remove(this._id);
      this.localOk = true;
      this.patch({ save: this.v.draftId ? "saved" : "idle", saveError: null });
    } else {
      this.patch({ save: "dirty", saveError: null });
      if (!this.saveTimer && this.v.phase === "editing") this.scheduleSave();
    }
  }

  private scheduleRetry(): void {
    if (this.retryTimer) clearTimeout(this.retryTimer);
    const wait = RETRY_MS[Math.min(this.retryN, RETRY_MS.length - 1)]!;
    this.retryN++;
    this.retryTimer = setTimeout(() => {
      this.retryTimer = null;
      void this.save().catch(noop);
    }, wait);
  }

  /**
   * Save whatever is unsaved, now. Resolves true when the server has everything (or there is
   * nothing to keep), false when the save failed — the text is then still in this session and
   * in the copy kept in this browser.
   */
  async flush(opts: { keepalive?: boolean } = {}): Promise<boolean> {
    if (this.disposed || this.v.status !== "ready" || this.v.phase === "discarded") return true;
    this.persistLocalNow();
    if (!this.isDirty() && !this.inflight && this.v.save !== "error") return true;
    try {
      await this.save({ keepalive: opts.keepalive });
      return !this.isDirty();
    } catch {
      return false;
    }
  }

  /** Resolves once no save is running (its outcome does not matter here). */
  async whenIdle(): Promise<void> {
    while (this.inflight) await this.inflight.catch(noop);
  }

  /**
   * Resolves once the quoted original has arrived or failed, or after `maxMs`. Closing a reply
   * that was typed into before the quote came would otherwise store it without the quote.
   * True when nothing is still on its way.
   */
  async whenQuoteSettled(maxMs: number): Promise<boolean> {
    const run = this.prefillRun;
    if (!run) return true;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const late = new Promise<false>((r) => {
      timer = setTimeout(() => r(false), maxMs);
    });
    const done = await Promise.race([run.then(() => true as const, () => true as const), late]);
    if (timer) clearTimeout(timer);
    return done;
  }

  /** "Try again" after a failed save. */
  retrySave(): Promise<boolean> {
    this.retryN = 0;
    return this.flush();
  }

  // ───────────────────────────── the copy kept in this browser ──

  private scheduleLocal(): void {
    if (this.localTimer) return;
    this.localTimer = setTimeout(() => {
      this.localTimer = null;
      this.persistLocalNow();
    }, LOCAL_WRITE_MS);
  }

  /** Write the copy right now (page is being hidden, a save failed, the window is unmounting). */
  persistLocalNow(): void {
    if (this.disposed || this.v.status !== "ready" || this.v.phase === "discarded") return;
    if (this.localTimer) clearTimeout(this.localTimer);
    this.localTimer = null;
    if (!this.isDirty()) return;
    if (!this.v.draftId && !this.hasUserContent()) {
      this.local.remove(this._id);
      return;
    }
    this.localOk = this.local.write(this.copy());
  }

  private copy(): LocalDraftCopy {
    return {
      v: 1,
      ...(this.handed !== null ? { handed: this.handed } : {}),
      id: this._id,
      userId: this.owner,
      at: 0,
      onServer: !!this.v.draftId,
      base: this.base,
      threadId: this.seed.threadId,
      prefill: this.seed.prefill,
      fields: this.v.fields,
      body: this.v.plainText ? this._plain : mapImageSources(this._body, this.inlineMap),
      ...(this.v.plainText ? { plainText: true } : {}),
      signature: this.v.signature,
      signatureRemoved: this.v.signatureRemoved,
      ...(this.v.signatureBelow ? { signatureBelow: true } : {}),
      quote: this.v.quote,
      showCc: this.v.showCc,
      touched: [...this.touched],
      followUp: this.v.followUp,
    };
  }

  // ───────────────────────────── other devices ──

  private onStoreDraft(): void {
    const id = this.v.draftId;
    if (!id || this.disposed || this.v.phase !== "editing") return;
    const remote = this.mc.store.get("draft", id);
    if (!remote || remote === this.lastServer || !this.base || remote.updatedAt <= this.base) return;
    const deviceId = this.mc.store.getSingleton("device")?.id;
    if (remote.lastDeviceId && remote.lastDeviceId === deviceId) return;
    if (this.isDirty() || this.inflight) {
      this.patch({ conflict: remote });
      return;
    }
    this.adopt(remote);
  }

  /** Replace what is here with a version from the server. */
  private adopt(draft: Draft): void {
    const parts = this.partsOf(draft);
    this.lastServer = draft;
    this.base = draft.updatedAt;
    this.clearTimers();
    this.savedRev = this.rev;
    this.local.remove(this._id);
    this.patch({
      fields: this.fieldsOf(draft),
      signature: parts.signature,
      signatureRemoved: !!parts.signatureRemoved,
      signatureBelow: !!parts.signatureBelow,
      quote: parts.quote,
      quoteState: parts.quote ? "ready" : "none",
      conflict: null,
      save: "saved",
      saveError: null,
      bodyEpoch: this.v.bodyEpoch + 1,
      plainText: !!draft.plainText,
    });
    this.lastSavedPayload = JSON.stringify(this.buildInput());
    void this.resolveInlineImages();
  }

  /** "Use the other version" / "Keep mine" after the draft was changed on another device. */
  resolveConflict(choice: "theirs" | "mine"): Promise<boolean> {
    const theirs = this.v.conflict;
    if (!theirs) return Promise.resolve(true);
    if (choice === "theirs") {
      this.adopt(theirs);
      return Promise.resolve(true);
    }
    this.patch({ conflict: null });
    return this.save({ force: true }).then(
      () => !this.isDirty(),
      () => false,
    );
  }

  // ───────────────────────────── sending and closing ──

  /** Claims the send. False when one is already under way: a second ⌘↵ or click does nothing. */
  beginSend(): boolean {
    if (this.v.phase !== "editing" || this.disposed) return false;
    this.clearTimers();
    this.patch({ phase: "sending", sendError: null, sendQueued: false });
    return true;
  }

  /**
   * After `beginSend`: store the final text, then hand the draft to the outbox. Rejects when it
   * could not be sent; the session is then back in "editing" with everything in place.
   */
  async send(opts: { sendAt?: string; undoSeconds?: number; archive?: boolean }): Promise<OutboxItem> {
    try {
      // The quoted original is part of the message: wait for it if it is still on its way.
      if (this.prefillRun) await this.prefillRun;
      if (this.v.quoteState === "failed" && this.v.fields.replyMode === "forward") throw new Error(t("The message you are forwarding could not be loaded, so there is nothing to forward yet. Try again."));
      const req: SendRequest = { sendAt: opts.sendAt, undoSeconds: opts.undoSeconds, followUpAt: this.v.followUp?.at, ...(opts.archive ? { archive: true } : {}) };
      const item = (await this.sendInOne(req)) ?? (await this.saveThenSend(req));
      this.mc.store.upsert("outbox", item);
      this.local.remove(this._id);
      return item;
    } catch (e) {
      if (!this.disposed) {
        const conflict = ApiError.is(e, "conflict") && !!this.v.conflict;
        this.patch({ phase: "editing", sendError: conflict ? null : errorText(e) });
        if (this.isDirty()) this.persistLocalNow();
        if (this.v.save === "error" && !this.v.conflict) this.scheduleRetry();
      }
      throw e;
    }
  }

  /**
   * Save what is on screen and send it in one request (D-031), where the server says it can.
   * Null: not possible here (an older Hub, the desktop app's engine, a draft not created yet),
   * or the server refused for a reason the ordinary save explains better (a newer version on
   * another device, the draft gone): the caller then saves and sends in two steps, which
   * handles all of that and never sends an older version.
   */
  private async sendInOne(req: SendRequest): Promise<OutboxItem | null> {
    if (!canSendWithDraft(this.mc.store.getSingleton("hub")) || this.v.status !== "ready") return null;
    while (this.inflight) await this.inflight.catch(noop);
    const id = this.v.draftId;
    if (!id) return null;
    const rev = this.rev;
    const input = this.buildInput();
    const payload = JSON.stringify(input);
    this.patch({ save: "saving" });
    this.handed ??= payload;
    try {
      const item = await this.mc.api.drafts.send(id, { ...req, draft: { ...input, baseUpdatedAt: this.v.conflict ? undefined : this.base } });
      this.lastSavedPayload = payload;
      this.maybeDelivered = null;
      this.patch({ conflict: null, saveError: null });
      this.confirmSaved(rev);
      return item;
    } catch (e) {
      try {
        return await this.alreadyQueued(id, e, payload);
      } catch {
        /* not in the outbox */
      }
      // Whether the text reached the server is unknown: a later save that finds exactly it there
      // must not take it for another device's change.
      this.maybeDelivered = input;
      if (e instanceof ApiError && (e.isNetwork || e.code === "timeout" || e.code === "aborted")) {
        // No answer: asking again now would only wait again. The text stays here and in the browser.
        // The retry must really ask the Hub, also when nothing changed since the last save.
        this.lastSavedPayload = "";
        this.patch({ save: "error", saveError: errorText(e) });
        this.persistLocalNow();
        throw e;
      }
      return null;
    }
  }

  /** Store the final text, then send exactly that version (`baseUpdatedAt`: never a newer one saved elsewhere meanwhile). */
  private async saveThenSend(req: SendRequest): Promise<OutboxItem> {
    const id = await this.save({ force: !!this.v.conflict, must: true });
    const payload = this.lastSavedPayload;
    this.handed ??= payload;
    try {
      return await this.mc.api.drafts.send(id, { ...req, baseUpdatedAt: this.base });
    } catch (e) {
      try {
        return await this.alreadyQueued(id, e, payload);
      } catch {
        // Saved on another device between our save and the send: nothing was sent; offer the choice.
        const theirs = conflictDraft(e);
        if (theirs && !this.disposed) this.patch({ conflict: theirs });
        throw e;
      }
    }
  }

  /** The send answer was lost but the message is in the outbox: that is a success, not a retry. */
  private async alreadyQueued(draftId: ID, cause: unknown, payload: string): Promise<OutboxItem> {
    const unsure = cause instanceof ApiError && (cause.isNetwork || cause.code === "timeout" || cause.code === "not_found" || cause.code === "conflict" || cause.code === "already_sending");
    // What is in the outbox is an earlier text than this one: saving says so (see `alreadySending`).
    if (this.handed !== null && this.handed !== payload) throw cause;
    if (!unsure) throw cause;
    try {
      const { items } = await this.mc.api.outbox.list();
      const hit = items.find((i) => i.draftId === draftId && i.status !== "canceled" && i.status !== "failed");
      if (hit) return hit;
    } catch {
      /* can't tell: report the original problem */
    }
    throw cause;
  }

  /** The window was discarded: stop saving. `resume` brings everything back (Undo). */
  suspend(): Draft | undefined {
    this.clearTimers();
    if (this.localTimer) clearTimeout(this.localTimer);
    this.localTimer = null;
    this.local.remove(this._id);
    this.patch({ phase: "discarded" });
    return this.lastServer;
  }

  resume(): void {
    if (this.disposed) return;
    this.patch({ phase: "editing" });
    if (this.isDirty()) {
      this.persistLocalNow();
      this.scheduleSave();
    }
  }

  /** The draft as the server last confirmed it (to put it back in the list after an undone discard). */
  get serverDraft(): Draft | undefined {
    return this.lastServer;
  }

  /** End of life. `keepLocal`: leave the copy in this browser (the text is not on the server). */
  dispose(opts: { keepLocal?: boolean } = {}): void {
    if (this.disposed) return;
    if (opts.keepLocal) this.persistLocalNow();
    this.disposed = true;
    this.clearTimers();
    if (this.localTimer) clearTimeout(this.localTimer);
    this.localTimer = null;
    if (!opts.keepLocal) this.local.remove(this._id);
    for (const u of this.unsubscribe) u();
    this.unsubscribe = [];
    for (const url of this.ownUrls) {
      try {
        URL.revokeObjectURL(url);
      } catch {
        /* not ours any more */
      }
    }
    this.ownUrls.clear();
    const waiting = this.settleWaiters;
    this.settleWaiters = [];
    for (const w of waiting) w();
    this.listeners.clear();
  }

  get isDisposed(): boolean {
    return this.disposed;
  }
}

const QUOTE_STYLE = "margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex";
const escapeHtml = (t: string) => t.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

/** The quoted original as plain text: the attribution line, then the original with "> " (a forward as it is). */
export function richQuoteToPlain(quote: string): string {
  if (!quote) return "";
  const forward = /class\s*=\s*["'][^"']*\bmc-forward\b/i.test(quote);
  const attribution = /<div class="mc-attribution">([\s\S]*?)<\/div>/i.exec(quote)?.[1];
  if (forward || attribution === undefined) return htmlToText(quoteInner(quote));
  const rest = quoteInner(quote).replace(/<div class="mc-attribution">[\s\S]*?<\/div>/i, "");
  return `${htmlToText(attribution)}\n${quotePlainLines(htmlToText(rest))}`;
}

/** A plain quote back as HTML in the Hub's wrappers (switching back to rich text). */
export function plainQuoteToRich(quote: string): string {
  if (!quote) return "";
  const lines = quote.split("\n");
  if (/^-{5,}/.test(lines[0] ?? "")) return `<div class="mc-forward">${lines.map(escapeHtml).join("<br>")}</div>`;
  const [first, ...rest] = lines;
  const body = rest.map((l) => escapeHtml(l.replace(/^> ?/, ""))).join("<br>");
  return `<div class="mc-quote">\n<div class="mc-attribution">${escapeHtml(first ?? "")}</div>\n<blockquote type="cite" style="${QUOTE_STYLE}">\n${body}\n</blockquote>\n</div>`;
}
