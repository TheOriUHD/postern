import { ApiError, canSendWithDraft, conflictDraft, newId, userMessage, type MailClient } from "@postern/core";
import type { Draft, DraftInput, ID, OutboxItem, SendRequest } from "@postern/protocol";

import { deviceNoun } from "./device";
import { t } from "./i18n";
import { hasPendingText, hasServerContent, pickIdentity, toDraftInput, type ComposeFields } from "./composeModel";
import { isEditing, listLocalDrafts, readLocalDraft, removeLocalDraft, writeLocalDraft, type LocalDraft } from "./localDrafts";

/**
 * One message being written: its fields, what the server has confirmed, and the
 * copy kept on this iPhone in between. No React in here.
 *
 * Rules it enforces:
 * - Every change gets a number (`rev`). The server has confirmed `savedRev`. A save
 *   only counts for the number it was started with, and only when the server said yes.
 * - While `rev` is ahead of `savedRev` (or a recipient is still being typed) the
 *   current state is on disk; it is removed when the server has everything.
 * - Saves run one after the other, so an older save can never land on a newer one.
 * - Send first saves exactly the current state and stops if that save does not
 *   succeed. It never sends "whatever was saved last".
 */

export type SaveStatus =
  /** Nothing is waiting. */
  | { kind: "idle" }
  /** Changes are waiting for the next save. */
  | { kind: "pending" }
  | { kind: "saving" }
  | { kind: "saved" }
  /** The last save did not succeed. `retrying`: it is tried again by itself. */
  | { kind: "failed"; message: string; retrying: boolean }
  /** The draft was changed on another device since it was opened here. */
  | { kind: "conflict"; theirs: Draft | null }
  /** The draft was sent from another device while it was open here. */
  | { kind: "sentElsewhere" };

export interface SessionState {
  status: SaveStatus;
  /** Something on screen is not confirmed by the server. */
  unsaved: boolean;
  /** The user changed something in this session. */
  touched: boolean;
  draftId: ID | null;
  /** Something is written or attached (worth asking about before it is thrown away). */
  content: boolean;
  /** There is at least one recipient, or text in a recipient field that Send will try. */
  addressed: boolean;
}

export type SaveOutcome =
  | { ok: true; rev: number; draft: Draft | null; queued?: OutboxItem }
  | { ok: false; reason: "failed" | "conflict" | "sentElsewhere" | "discarded"; message: string };

export type SendOutcome =
  | { ok: true; item: OutboxItem }
  /**
   * `save`: the message could not be saved, nothing was sent. `changed`: it changed while
   * sending, nothing was sent. `send`: the server refused, nothing was sent. `unknown`: no
   * answer came back and it could not be checked; sending again will not send twice.
   */
  | { ok: false; stage: "save" | "changed" | "send" | "unknown"; message: string };

export type DiscardOutcome = { ok: true } | { ok: false; message: string; draft: Draft | undefined };

export const AUTOSAVE_MS = 1500;
const LOCAL_MS = 400;
const RETRY_MIN_MS = 2000;
const RETRY_MAX_MS = 30_000;

export interface DraftSessionOptions {
  client: MailClient;
  /** Owner of the copies kept on this device (see localOwner). */
  owner: string;
  localKey: string;
  fields: ComposeFields;
  draftId?: ID | null;
  baseUpdatedAt?: string;
  createId?: ID;
  createTried?: boolean;
  origin?: LocalDraft["origin"];
  /** The fields came from a copy on this device that the server does not have yet. */
  unsaved?: boolean;
  /** A copy of this message is on this device already (removed once nothing is left to keep). */
  hasLocalCopy?: boolean;
  /** Milliseconds between the last change and the automatic save (tests shorten it). */
  autosaveMs?: number;
}

export class DraftSession {
  client: MailClient;
  readonly owner: string;
  readonly localKey: string;
  readonly origin: LocalDraft["origin"];

  private current: ComposeFields;
  private rev = 0;
  private savedRev = 0;
  private localRev = -1;
  private localQuote: string | null = null;
  private hasLocal = false;
  private touched = false;

  private draftId: ID | null;
  private createId: ID;
  private createTried: boolean;
  private baseUpdatedAt: string | undefined;
  private forceNext = false;
  private sendUnsure = false;

  private status: SaveStatus = { kind: "idle" };
  private snapshot: SessionState;
  private listeners = new Set<() => void>();

  private queue: Promise<unknown> = Promise.resolve();
  private autosaveTimer: ReturnType<typeof setTimeout> | null = null;
  private localTimer: ReturnType<typeof setTimeout> | null = null;
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private retryMs = RETRY_MIN_MS;
  private autosaveMs: number;

  private closed = false;
  private sent = false;
  private discarded = false;

  constructor(opts: DraftSessionOptions) {
    this.client = opts.client;
    this.owner = opts.owner;
    this.localKey = opts.localKey;
    this.origin = opts.origin;
    this.current = opts.fields;
    this.draftId = opts.draftId ?? null;
    this.baseUpdatedAt = opts.baseUpdatedAt;
    this.createId = opts.createId ?? newId("draft");
    this.createTried = opts.createTried ?? false;
    this.autosaveMs = opts.autosaveMs ?? AUTOSAVE_MS;
    if (opts.unsaved) {
      // Restored from this device: already on disk, not yet on the server.
      this.rev = 1;
      this.localRev = 1;
      this.localQuote = opts.fields.quoteHtml;
      this.hasLocal = true;
      this.touched = true;
      this.status = { kind: "pending" };
    }
    if (opts.hasLocalCopy) this.hasLocal = true;
    this.snapshot = this.compute();
  }

  /** The app now talks to another copy of the mail (this device ↔ the Hub). */
  setClient(client: MailClient): void {
    this.client = client;
  }

  // ─────────────────────────────────────────────────────── reading ──

  get fields(): ComposeFields {
    return this.current;
  }

  get id(): ID | null {
    return this.draftId;
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  getState = (): SessionState => this.snapshot;

  private isUnsaved(): boolean {
    return this.rev !== this.savedRev || hasPendingText(this.current);
  }

  private compute(): SessionState {
    const f = this.current;
    return {
      status: this.status,
      unsaved: this.isUnsaved(),
      touched: this.touched,
      draftId: this.draftId,
      content: hasServerContent(f) || hasPendingText(f),
      addressed: f.to.length + f.cc.length + f.bcc.length > 0 || hasPendingText(f),
    };
  }

  private emit(): void {
    const next = this.compute();
    const prev = this.snapshot;
    if (
      prev.status === next.status &&
      prev.unsaved === next.unsaved &&
      prev.touched === next.touched &&
      prev.draftId === next.draftId &&
      prev.content === next.content &&
      prev.addressed === next.addressed
    )
      return;
    this.snapshot = next;
    for (const l of [...this.listeners]) l();
  }

  private setStatus(status: SaveStatus): void {
    const prev = this.status;
    if (prev.kind === status.kind && prev.kind !== "failed" && prev.kind !== "conflict") {
      this.emit();
      return;
    }
    this.status = status;
    this.emit();
  }

  private get live(): boolean {
    return !this.sent && !this.discarded;
  }

  /** Whether the server should hold a draft for this at all. */
  private worthSaving(): boolean {
    return this.draftId !== null || this.createTried || hasServerContent(this.current);
  }

  // ─────────────────────────────────────────────────────── changing ──

  /** A change made by the user. */
  edit(patch: Partial<ComposeFields>): void {
    if (!this.live) return;
    this.current = { ...this.current, ...patch };
    this.rev += 1;
    this.touched = true;
    this.scheduleLocal();
    const waitsForUser = this.status.kind === "conflict" || this.status.kind === "sentElsewhere";
    if (!waitsForUser) {
      this.retryMs = RETRY_MIN_MS;
      this.scheduleAutosave(this.autosaveMs);
      // Same object while it stays "pending": a keystroke must not re-render the screen.
      if (this.status.kind !== "saving" && this.status.kind !== "pending") this.status = { kind: "pending" };
    }
    this.emit();
  }

  /**
   * Text typed into a recipient field that is not a recipient yet. It is kept on this
   * device (so it survives a killed app) but never saved to the server as it is: it
   * becomes part of the draft only once it is a recipient.
   */
  setPending(key: "to" | "cc" | "bcc", text: string): void {
    if (!this.live || this.current.pending[key] === text) return;
    this.current = { ...this.current, pending: { ...this.current.pending, [key]: text } };
    if (text.trim()) this.touched = true;
    // A new number for the copy on this device only; the server's state is unchanged.
    this.localRev = -1;
    this.scheduleLocal();
    this.emit();
  }

  /**
   * A change that did not come from the user (the server's version of a reply arriving).
   * It only needs saving when the message is being worked on already.
   */
  apply(patch: Partial<ComposeFields>): void {
    if (!this.live) return;
    this.current = { ...this.current, ...patch };
    if (this.touched || this.draftId !== null) {
      this.rev += 1;
      this.scheduleLocal();
      if (this.status.kind !== "conflict" && this.status.kind !== "sentElsewhere") this.scheduleAutosave(this.autosaveMs);
    }
    this.emit();
  }

  /** Replaces everything with a saved draft (the other device's version). */
  adopt(draft: Draft, fields: ComposeFields): void {
    this.cancelTimers();
    this.current = fields;
    this.draftId = draft.id;
    this.baseUpdatedAt = draft.updatedAt;
    this.rev += 1;
    this.savedRev = this.rev;
    this.forceNext = false;
    this.dropLocal();
    this.status = { kind: "idle" };
    this.emit();
  }

  // ─────────────────────────────────────────── copy on this device ──

  private scheduleLocal(): void {
    if (this.localTimer) return;
    this.localTimer = setTimeout(() => {
      this.localTimer = null;
      this.flushLocal();
    }, LOCAL_MS);
  }

  /** Writes the current state to this device now (the app is leaving the foreground). */
  flushLocal(): void {
    if (this.localTimer) clearTimeout(this.localTimer);
    this.localTimer = null;
    if (!this.live) return;
    const keep = this.isUnsaved() && (this.worthSaving() || hasPendingText(this.current));
    if (!keep) {
      this.dropLocal();
      return;
    }
    if (this.localRev === this.rev && this.hasLocal) return;
    const quoteChanged = this.localQuote !== this.current.quoteHtml;
    writeLocalDraft(this.localRecord(), { quoteChanged });
    this.localRev = this.rev;
    this.localQuote = this.current.quoteHtml;
    this.hasLocal = true;
  }

  private localRecord(): LocalDraft {
    return {
      v: 1,
      key: this.localKey,
      owner: this.owner,
      updatedAt: Date.now(),
      draftId: this.draftId,
      createId: this.createId,
      createTried: this.createTried,
      baseUpdatedAt: this.baseUpdatedAt,
      origin: this.origin,
      synced: this.rev === this.savedRev,
      fields: this.current,
    };
  }

  private dropLocal(): void {
    if (this.localTimer) clearTimeout(this.localTimer);
    this.localTimer = null;
    if (!this.hasLocal) return;
    removeLocalDraft(this.owner, this.localKey);
    this.hasLocal = false;
    this.localRev = -1;
    this.localQuote = null;
  }

  // ───────────────────────────────────────────────────────── saving ──

  private run<T>(fn: () => Promise<T>): Promise<T> {
    const next = this.queue.then(fn, fn);
    this.queue = next.catch(() => undefined);
    return next;
  }

  private scheduleAutosave(delay: number): void {
    if (this.autosaveTimer) clearTimeout(this.autosaveTimer);
    if (this.retryTimer) clearTimeout(this.retryTimer);
    this.retryTimer = null;
    if (this.closed || !this.live) return;
    this.autosaveTimer = setTimeout(() => {
      this.autosaveTimer = null;
      void this.run(() => this.doSave("auto"));
    }, delay);
  }

  private scheduleRetry(): void {
    if (this.retryTimer) clearTimeout(this.retryTimer);
    this.retryTimer = null;
    if (this.closed || !this.live) return;
    const delay = this.retryMs;
    this.retryMs = Math.min(RETRY_MAX_MS, this.retryMs * 2);
    this.retryTimer = setTimeout(() => {
      this.retryTimer = null;
      void this.run(() => this.doSave("auto"));
    }, delay);
  }

  private cancelTimers(): void {
    if (this.autosaveTimer) clearTimeout(this.autosaveTimer);
    if (this.retryTimer) clearTimeout(this.retryTimer);
    this.autosaveTimer = null;
    this.retryTimer = null;
  }

  /** Saves shortly, without waiting for a pause in typing (the app is leaving the foreground). */
  saveSoon(): void {
    if (this.rev !== this.savedRev) this.scheduleAutosave(0);
  }

  /** Saves now because the user asked, and reports how it went. */
  save(): Promise<SaveOutcome> {
    this.cancelTimers();
    return this.run(() => this.doSave("explicit"));
  }

  /** "Keep mine": the version on this device replaces the other device's. */
  keepMine(): Promise<SaveOutcome> {
    this.forceNext = true;
    this.status = { kind: "pending" };
    this.emit();
    return this.save();
  }

  /** Keeps what was written as a new draft (the old one was sent or deleted elsewhere). */
  saveAsNew(): Promise<SaveOutcome> {
    this.detach();
    this.status = { kind: "pending" };
    this.emit();
    return this.save();
  }

  private detach(): void {
    this.draftId = null;
    this.baseUpdatedAt = undefined;
    this.createId = newId("draft");
    this.createTried = false;
    this.sendUnsure = false;
    this.rev += 1;
  }

  private identity() {
    return pickIdentity(this.client.store.all("identity").values(), this.current.identityId);
  }

  private async findQueued(draftId: ID): Promise<OutboxItem | undefined> {
    const { items } = await this.client.api.outbox.list();
    return items.find((i) => i.draftId === draftId && i.status !== "canceled");
  }

  private async put(body: DraftInput, force: boolean): Promise<Draft> {
    const api = this.client.api;
    if (this.draftId) {
      return api.drafts.update(this.draftId, { ...body, baseUpdatedAt: force ? undefined : this.baseUpdatedAt });
    }
    const repeated = this.createTried;
    if (!repeated) {
      this.createTried = true;
      // Remember on disk that this id may exist on the server, before asking.
      if (this.hasLocal) {
        writeLocalDraft(this.localRecord(), { quoteChanged: this.localQuote !== this.current.quoteHtml });
        this.localRev = this.rev;
        this.localQuote = this.current.quoteHtml;
      }
    }
    let d = await api.drafts.create({ ...body, id: this.createId });
    // A create that is repeated with an id the server already has answers with the stored
    // draft, untouched (hub/internal/mail/compose/drafts.go existingDraft). Make sure what
    // is stored is what is on screen.
    if (repeated) d = await api.drafts.update(d.id, body);
    return d;
  }

  private async doSave(mode: "auto" | "explicit" | "send"): Promise<SaveOutcome> {
    if (this.discarded) return { ok: false, reason: "discarded", message: "" };
    if (this.sent) return { ok: true, rev: this.rev, draft: null };
    if (mode !== "send") {
      if (this.status.kind === "sentElsewhere") return { ok: false, reason: "sentElsewhere", message: SENT_ELSEWHERE };
      if (this.status.kind === "conflict" && !this.forceNext) return { ok: false, reason: "conflict", message: CONFLICT };
      if (this.rev === this.savedRev || !this.worthSaving()) {
        // Nothing the server lacks (a recipient still being typed stays on this device).
        if (this.status.kind === "pending" || this.status.kind === "failed") this.setStatus(this.draftId ? { kind: "saved" } : { kind: "idle" });
        return { ok: true, rev: this.rev, draft: null };
      }
    }
    const rev = this.rev;
    const body = toDraftInput(this.current, this.identity());
    const force = mode === "send" || this.forceNext;
    this.setStatus({ kind: "saving" });

    let draft: Draft | null = null;
    for (let attempt = 0; attempt < 2 && !draft; attempt++) {
      try {
        draft = await this.put(body, force);
      } catch (err) {
        if (ApiError.is(err, "conflict") && this.draftId) {
          const theirs = (err.details as { draft?: Draft } | undefined)?.draft ?? null;
          this.setStatus({ kind: "conflict", theirs });
          return { ok: false, reason: "conflict", message: CONFLICT };
        }
        if (ApiError.is(err, "not_found") && this.draftId && attempt === 0) {
          // Not a draft on the server any more: sent, or deleted on another device.
          const gone = this.draftId;
          let queued: OutboxItem | undefined;
          try {
            queued = await this.findQueued(gone);
          } catch (lookup) {
            return this.failed(lookup, mode);
          }
          if (queued) {
            // Our own Send got through earlier although its answer never arrived.
            if (this.sendUnsure) return { ok: true, rev, draft: null, queued };
            this.setStatus({ kind: "sentElsewhere" });
            return { ok: false, reason: "sentElsewhere", message: SENT_ELSEWHERE };
          }
          // Deleted elsewhere while it is being written here: keep it, as a new draft.
          this.client.store.remove("draft", gone);
          this.draftId = null;
          this.baseUpdatedAt = undefined;
          this.createId = newId("draft");
          this.createTried = false;
          continue;
        }
        return this.failed(err, mode);
      }
    }
    if (!draft) return this.failed(new Error("save"), mode);

    this.draftId = draft.id;
    this.baseUpdatedAt = draft.updatedAt;
    this.savedRev = rev;
    this.forceNext = false;
    this.retryMs = RETRY_MIN_MS;
    if (!this.discarded) this.client.store.upsert("draft", draft);
    if (this.isUnsaved()) {
      // Typing went on meanwhile (or a recipient is half-typed): the copy on this device stays.
      if (this.rev !== this.savedRev) {
        this.status = { kind: "pending" };
        if (!this.autosaveTimer) this.scheduleAutosave(this.autosaveMs);
      } else {
        // Only a half-typed recipient is left: note on disk that the server has the rest.
        this.status = { kind: "saved" };
        if (this.hasLocal) {
          writeLocalDraft(this.localRecord(), { quoteChanged: this.localQuote !== this.current.quoteHtml });
          this.localRev = this.rev;
          this.localQuote = this.current.quoteHtml;
        }
      }
    } else {
      this.dropLocal();
      this.status = { kind: "saved" };
    }
    this.emit();
    return { ok: true, rev, draft };
  }

  private failed(err: unknown, mode: "auto" | "explicit" | "send"): SaveOutcome {
    const transient = !(err instanceof ApiError) || err.isTransient || err.code === "gateway";
    const retrying = transient && mode !== "send" && !this.closed;
    const message = userMessage(err, t("This draft couldn't be saved."));
    this.status = { kind: "failed", message, retrying };
    this.emit();
    // Make sure the text is on disk now, not after the next pause in typing.
    this.flushLocal();
    if (retrying) this.scheduleRetry();
    return { ok: false, reason: "failed", message };
  }

  // ──────────────────────────────────────────────────────── sending ──

  /**
   * Saves exactly what is on screen, then queues it. The caller locks the form first,
   * so nothing can change in between; if something did, nothing is sent.
   */
  send(req: { sendAt?: Date; undoSeconds: number }): Promise<SendOutcome> {
    this.cancelTimers();
    return this.run(async (): Promise<SendOutcome> => {
      const one = await this.sendInOne(req);
      if (one) return one;
      const saved = await this.doSave("send");
      if (!saved.ok) {
        const message =
          saved.reason === "sentElsewhere"
            ? saved.message
            : t("{message} Nothing was sent. What you wrote is kept on this {device}.", { message: saved.message, device: deviceNoun() });
        return { ok: false, stage: "save", message };
      }
      if (saved.queued) return this.finishSend(saved.queued);
      if (this.rev !== saved.rev || !this.draftId) {
        return { ok: false, stage: "changed", message: t("The message changed while it was being sent. Nothing was sent. Check it and send again.") };
      }
      const id = this.draftId;
      // A server that checks `baseUpdatedAt` refuses to send anything but the version saved a
      // moment ago (an older one ignores it).
      const body: SendRequest = {
        sendAt: req.sendAt?.toISOString(),
        undoSeconds: req.undoSeconds,
        followUpAt: this.current.followUpAt ?? undefined,
        baseUpdatedAt: this.baseUpdatedAt,
      };
      try {
        return this.finishSend(await this.client.api.drafts.send(id, body));
      } catch (err) {
        // The request may have arrived although no answer came back, and "already in the
        // outbox" means an earlier try got through: look before saying it failed.
        const unsure = err instanceof ApiError && (err.isNetwork || err.code === "conflict" || err.status >= 500);
        if (unsure) {
          try {
            const queued = await this.findQueued(id);
            if (queued) return this.finishSend(queued);
            this.sendUnsure = false;
          } catch {
            this.sendUnsure = true;
            this.status = { kind: "saved" };
            this.emit();
            return {
              ok: false,
              stage: "unknown",
              message: t("We couldn't confirm that your message was sent. Check your connection, then send again. It won't go out twice."),
            };
          }
        }
        const theirs = conflictDraft(err);
        if (theirs) {
          // Saved on another device between our save and the send.
          this.setStatus({ kind: "conflict", theirs });
          return { ok: false, stage: "send", message: CHANGED_WHILE_SENDING };
        }
        this.status = { kind: "saved" };
        this.emit();
        return { ok: false, stage: "send", message: t("{message} Nothing was sent. The message is in Drafts.", { message: userMessage(err, t("Your message couldn't be sent.")) }) };
      }
    });
  }

  /**
   * Saves what is on screen and queues it in one request (D-031), where the server says it can
   * (never through the engine on this iPhone, which sends from its own copy). Like the save
   * before an ordinary send, it overwrites the stored draft. Null: not possible here (no draft
   * on the server yet, an older Hub), or refused for a reason the ordinary save-then-send
   * handles and explains (the draft gone, a server error): the caller then does that.
   */
  private async sendInOne(req: { sendAt?: Date; undoSeconds: number }): Promise<SendOutcome | null> {
    const id = this.draftId;
    if (!id || !this.live || !canSendWithDraft(this.client.store.getSingleton("hub"))) return null;
    const rev = this.rev;
    const draft = toDraftInput(this.current, this.identity());
    this.setStatus({ kind: "saving" });
    try {
      const item = await this.client.api.drafts.send(id, {
        sendAt: req.sendAt?.toISOString(),
        undoSeconds: req.undoSeconds,
        followUpAt: this.current.followUpAt ?? undefined,
        draft,
      });
      this.savedRev = rev;
      return this.finishSend(item);
    } catch (err) {
      const unsure = err instanceof ApiError && (err.isNetwork || err.code === "conflict" || err.code === "not_found" || err.status >= 500);
      if (unsure) {
        try {
          const queued = await this.findQueued(id);
          if (queued) return this.finishSend(queued);
        } catch {
          // Can't tell whether it went into the outbox. Sending again cannot send twice (the
          // server answers "already in the outbox" or "not a draft any more", and both are
          // looked up). The text may be stored with a version this iPhone does not know, so
          // the next save overwrites instead of reporting a change from another device.
          this.sendUnsure = true;
          this.forceNext = true;
          this.status = { kind: "pending" };
          this.emit();
          this.flushLocal();
          return {
            ok: false,
            stage: "unknown",
            message: t("We couldn't confirm that your message was sent. Check your connection, then send again. It won't go out twice."),
          };
        }
      }
      const theirs = conflictDraft(err);
      if (theirs) {
        this.setStatus({ kind: "conflict", theirs });
        this.flushLocal();
        return { ok: false, stage: "send", message: CHANGED_WHILE_SENDING };
      }
      this.status = { kind: "pending" };
      this.emit();
      return null;
    }
  }

  private finishSend(item: OutboxItem): SendOutcome {
    this.sent = true;
    this.cancelTimers();
    if (this.localTimer) clearTimeout(this.localTimer);
    this.localTimer = null;
    if (this.hasLocal) removeLocalDraft(this.owner, this.localKey);
    this.hasLocal = false;
    this.client.store.upsert("outbox", item);
    this.client.store.remove("draft", item.draftId);
    this.status = { kind: "idle" };
    this.savedRev = this.rev;
    this.emit();
    return { ok: true, item };
  }

  // ─────────────────────────────────────────────────────── leaving ──

  /**
   * Deletes the draft here and on the server. If the server cannot be told, the draft
   * is put back in the list and the caller is told, so nothing "comes back" unexplained.
   */
  async discard(): Promise<DiscardOutcome> {
    this.discarded = true;
    this.cancelTimers();
    if (this.localTimer) clearTimeout(this.localTimer);
    this.localTimer = null;
    if (this.hasLocal) removeLocalDraft(this.owner, this.localKey);
    this.hasLocal = false;
    this.emit();
    // A save that is on its way would bring the draft back: let it finish first.
    await this.queue.catch(() => undefined);
    const id = this.draftId ?? (this.createTried ? this.createId : null);
    if (!id) return { ok: true };
    return deleteDraft(this.client, id);
  }

  /**
   * The composer is closing and the draft is kept. One last save is tried; until the
   * server has it, the copy on this device stays and is offered again.
   */
  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.cancelTimers();
    if (!this.live) return;
    this.flushLocal();
    if (this.rev !== this.savedRev && this.worthSaving() && this.status.kind !== "conflict" && this.status.kind !== "sentElsewhere") {
      void this.run(() => this.doSave("auto")).then((out) => {
        // Still only on this device: keep trying in the background for a while.
        if (!out.ok && out.reason === "failed") syncLocalDraftsLater(this.client, this.owner);
      });
    }
  }

  /** The composer is open (again): saves run by themselves. */
  open(): void {
    this.closed = false;
  }

  /**
   * Leaves the server alone and forgets the copy on this device (the message was sent from
   * another device; what was written here is not wanted any more).
   */
  abandon(): void {
    this.discarded = true;
    this.cancelTimers();
    if (this.localTimer) clearTimeout(this.localTimer);
    this.localTimer = null;
    if (this.hasLocal) removeLocalDraft(this.owner, this.localKey);
    this.hasLocal = false;
    this.emit();
  }

  /** Stops all timers and nothing else (a session that only existed for one save). */
  dispose(): void {
    this.closed = true;
    this.cancelTimers();
    if (this.localTimer) clearTimeout(this.localTimer);
    this.localTimer = null;
  }
}

const CONFLICT = t("This draft was changed on another device.");
const SENT_ELSEWHERE = t("This message was already sent from another device.");
const CHANGED_WHILE_SENDING = t("This draft was changed on another device just now. Nothing was sent. Choose which version to keep, then send again.");

/** Removes a draft optimistically; puts it back when the server could not be told. */
export async function deleteDraft(client: MailClient, id: ID): Promise<DiscardOutcome> {
  const prev = client.store.get("draft", id);
  client.store.remove("draft", id);
  try {
    await client.api.drafts.remove(id);
    return { ok: true };
  } catch (err) {
    if (ApiError.is(err, "not_found")) return { ok: true };
    if (prev) client.store.upsert("draft", prev);
    return { ok: false, draft: prev, message: userMessage(err, t("The draft couldn't be deleted.")) };
  }
}

let syncing = false;
let laterTimer: ReturnType<typeof setTimeout> | null = null;
let laterDelay = 15_000;

/**
 * Tries `syncLocalDrafts` again after a while, with growing pauses (15 s … 5 min), until
 * nothing is left on this device. Only one timer runs at a time.
 */
export function syncLocalDraftsLater(client: MailClient, owner: string): void {
  if (laterTimer) return;
  laterTimer = setTimeout(() => {
    laterTimer = null;
    void syncLocalDrafts(client, owner).then(() => {
      const left = listLocalDrafts(owner).some((d) => !isEditing(d.key) && !d.synced && hasServerContent({ ...d.fields, quoteHtml: "" }));
      if (left) {
        laterDelay = Math.min(300_000, laterDelay * 2);
        syncLocalDraftsLater(client, owner);
      } else laterDelay = 15_000;
    });
  }, laterDelay);
}

/**
 * Saves copies that were left on this device (a save that failed, an app that was
 * closed mid-sentence) to the server, so they show up as ordinary drafts everywhere.
 * Copies that are open in a composer, or that conflict with a newer version of the
 * draft, are left alone; those stay offered in Drafts.
 */
export async function syncLocalDrafts(client: MailClient, owner: string): Promise<void> {
  if (syncing) return;
  syncing = true;
  try {
    for (const summary of listLocalDrafts(owner)) {
      if (isEditing(summary.key)) continue;
      const local = readLocalDraft(owner, summary.key);
      if (!local || local.synced || !hasServerContent(local.fields)) continue;
      const session = new DraftSession({
        client,
        owner,
        localKey: local.key,
        fields: local.fields,
        draftId: local.draftId,
        baseUpdatedAt: local.baseUpdatedAt,
        createId: local.createId,
        createTried: local.createTried,
        origin: local.origin,
        unsaved: true,
      });
      const out = await session.save();
      // The copy stays on this device unless the save was confirmed.
      session.dispose();
      if (!out.ok && out.reason === "failed") break; // no connection: try again another time
    }
  } finally {
    syncing = false;
  }
}
