import type { Command, CommandResult, Contact, FlagColor, Folder, FolderRole, ID, ISODate, Message, ThreadListQuery, ThreadSummary } from "@postern/protocol";
import { ApiError, type ApiClient } from "./api";
import { PERSIST_KEYS, type Persistence } from "./persistence";
import type { EntityStore, Overlay } from "./store";
import { Emitter, Observable } from "./util/emitter";
import { uuid } from "./util/id";
import { matchesQuery } from "./views";

/** A command without its id (the outbox assigns one). */
export type CommandInput = Command extends infer C ? (C extends Command ? Omit<C, "id"> : never) : never;

/** How things looked before a command: what "command.restore" shows while it is on its way. */
export interface Before {
  threads: Array<Pick<ThreadSummary, "id" | "inInbox" | "folderIds" | "pinned"> & { screened?: boolean; unreadCount?: number }>;
  messages: Array<{ id: ID; folderIds?: ID[]; seen?: boolean }>;
}

export interface PendingCommand {
  before?: Before;
  command: Command;
  createdAt: number;
  attempts: number;
}

export interface CommandHandle {
  id: string;
  /** Resolves when the Hub accepted (ok) or rejected the command. Never rejects. */
  done: Promise<CommandResult>;
  /** Whether an inverse exists (or the command can still be canceled locally). */
  canUndo: boolean;
  /** Cancel the command if it hasn't been sent, else send its inverse. */
  undo(): Promise<void>;
}

export interface OutboxEvents {
  /** The Hub rejected a command; its optimistic change was rolled back. */
  failed: { command: Command; error: { code: string; message: string } };
  /** The Hub accepted a command: its change is on the server (and reaches the store with the next sync). */
  confirmed: { command: Command; result: CommandResult };
  /**
   * A command was queued and applied optimistically. `undoable` is false for commands that are
   * themselves an undo (the inverse sent by `handle.undo()`) or were queued with `undoable: false`.
   */
  enqueued: { command: Command; handle: CommandHandle; undoable: boolean };
  [k: string]: unknown;
}

export interface OutboxOptions {
  persistence?: Persistence;
  /**
   * Called after a batch was accepted. The optimistic overlays are dropped once it resolves —
   * unless it resolves `false` or rejects (the sync did not happen: offline, server error). Then
   * they stay, so the change stays visible, and it is asked again later (usually
   * SyncEngine.pullOk).
   */
  awaitSync?: () => Promise<void | boolean>;
  batchDelayMs?: number;
  maxBatch?: number;
  /** First wait before `awaitSync` is asked again after it failed; doubles up to 60 s (default 2 s). */
  settleRetryMs?: number;
}

function foldersByRole(store: EntityStore, mailboxIds: ID[], role: FolderRole): ID[] {
  const out: ID[] = [];
  for (const f of store.values("folder")) if (f.role === role && mailboxIds.includes(f.mailboxId)) out.push(f.id);
  return out;
}

function roleOf(store: EntityStore, folderId: ID): FolderRole | undefined {
  return store.get("folder", folderId)?.role;
}

function withoutRoles(store: EntityStore, folderIds: ID[], roles: FolderRole[]): ID[] {
  return folderIds.filter((id) => {
    const r = roleOf(store, id);
    return !r || !roles.includes(r);
  });
}

function uniq<T>(xs: T[]): T[] {
  return [...new Set(xs)];
}

/** Commands the Hub can take back exactly (capability "commandRestore"). */
function restorable(cmd: Command): boolean {
  switch (cmd.type) {
    case "thread.archive":
    case "thread.moveToInbox":
    case "thread.trash":
    case "thread.spam":
    case "thread.reportPhishing":
    case "thread.move":
    case "thread.markRead":
    case "message.archive":
    case "message.moveToInbox":
    case "message.trash":
    case "message.spam":
    case "message.move":
    case "message.markRead":
      return true;
    case "thread.mute":
      return cmd.muted; // muting archives
    default:
      return false;
  }
}

function beforeOf(cmd: Command, store: EntityStore): Before {
  const read = cmd.type === "thread.markRead" || cmd.type === "message.markRead";
  const threads: Before["threads"] = [];
  const messages: Before["messages"] = [];
  if ("threadIds" in cmd) {
    for (const id of cmd.threadIds) {
      const t = store.get("thread", id);
      if (!t) continue;
      threads.push({ id, inInbox: t.inInbox, folderIds: t.folderIds, pinned: t.pinned, screened: t.screened, ...(read ? { unreadCount: t.unreadCount } : {}) });
    }
  }
  if ("messageIds" in cmd) {
    for (const id of cmd.messageIds) {
      const m = store.get("message", id);
      if (m) messages.push(read ? { id, seen: m.seen } : { id, folderIds: m.folderIds });
    }
  }
  return { threads, messages };
}

/** Whether the Hub in use takes commands back itself. */
export function canRestore(store: EntityStore): boolean {
  return !!store.getSingleton("hub")?.capabilities.includes("commandRestore");
}

/** Build the optimistic overlay for a command from current store state. */
export function overlayFor(cmd: Command, store: EntityStore, before?: Before): Overlay | null {
  const T = (threadIds: ID[], thread: (t: ThreadSummary) => ThreadSummary | null, message?: (m: Message) => Message | null): Overlay => ({
    id: cmd.id,
    threadIds,
    thread,
    message,
  });
  switch (cmd.type) {
    case "command.restore": {
      if (!before) return null;
      const threads = new Map(before.threads.map((t) => [t.id, t]));
      const messages = new Map(before.messages.map((m) => [m.id, m]));
      return {
        id: cmd.id,
        threadIds: [...threads.keys()],
        messageIds: [...messages.keys()],
        thread: (t) => {
          const was = threads.get(t.id);
          if (!was) return t;
          const { id: _id, screened, ...rest } = was;
          return { ...t, ...rest, ...(screened === undefined ? {} : { screened }) };
        },
        message: (m) => {
          const was = messages.get(m.id);
          return was ? { ...m, ...was } : m;
        },
      };
    }
    case "thread.markRead":
      return T(
        cmd.threadIds,
        (t) => ({ ...t, unreadCount: cmd.read ? 0 : Math.max(1, t.unreadCount) }),
        cmd.read ? (m) => (m.seen ? m : { ...m, seen: true }) : undefined,
      );
    case "thread.flag":
      return T(cmd.threadIds, (t) => {
        if (!cmd.flagged) {
          const { flagColor: _c, flagDueAt: _d, ...rest } = t;
          return { ...rest, flagged: false };
        }
        const next: ThreadSummary = { ...t, flagged: true };
        if (cmd.color !== undefined) next.flagColor = cmd.color;
        if (cmd.dueAt === null) delete next.flagDueAt;
        else if (cmd.dueAt !== undefined) next.flagDueAt = cmd.dueAt;
        return next;
      });
    case "thread.color":
      return T(cmd.threadIds, (t) => {
        const { color: _old, ...rest } = t;
        return cmd.color === null ? rest : { ...rest, color: cmd.color };
      });
    case "thread.markSafe":
      // Taking "safe" back can't bring the warning back here: the sync does, with the Hub's verdict.
      return T(
        cmd.threadIds,
        (t) => {
          if (!cmd.safe) return t;
          const { risk: _r, ...rest } = t;
          return rest;
        },
        (m) => {
          if (!cmd.safe) return m.markedSafe ? { ...m, markedSafe: false } : m;
          if (!m.risk) return m;
          const { risk: _r, ...rest } = m;
          return { ...rest, markedSafe: true };
        },
      );
    case "thread.archive":
      return T(cmd.threadIds, (t) => {
        const archive = foldersByRole(store, t.mailboxIds, "archive");
        const kept = withoutRoles(store, t.folderIds, ["inbox"]);
        return { ...t, inInbox: false, folderIds: uniq([...kept, ...archive]) };
      });
    case "thread.moveToInbox":
      return T(cmd.threadIds, (t) => {
        const inbox = foldersByRole(store, t.mailboxIds, "inbox");
        const kept = withoutRoles(store, t.folderIds, ["trash", "spam", "archive"]);
        return { ...t, inInbox: true, screened: false, folderIds: uniq([...kept, ...inbox]) };
      });
    case "thread.trash":
      return T(cmd.threadIds, (t) => ({ ...t, inInbox: false, pinned: false, folderIds: foldersByRole(store, t.mailboxIds, "trash") }));
    case "thread.spam":
      return T(cmd.threadIds, (t) =>
        cmd.spam
          ? { ...t, inInbox: false, pinned: false, folderIds: foldersByRole(store, t.mailboxIds, "spam") }
          : { ...t, inInbox: true, folderIds: uniq([...withoutRoles(store, t.folderIds, ["spam"]), ...foldersByRole(store, t.mailboxIds, "inbox")]) },
      );
    case "thread.reportPhishing":
      return T(cmd.threadIds, (t) => ({ ...t, inInbox: false, pinned: false, folderIds: foldersByRole(store, t.mailboxIds, "spam") }));
    case "thread.notifyReplies":
      return T(cmd.threadIds, (t) => ({ ...t, notifyReplies: cmd.notifyReplies }));
    case "thread.delete":
      return T(cmd.threadIds, () => null);
    case "thread.move": {
      const target = store.get("folder", cmd.folderId);
      return T(cmd.threadIds, (t) => {
        if (!target) return t;
        const kept = t.folderIds.filter((id) => {
          const f = store.get("folder", id);
          return !f || f.mailboxId !== target.mailboxId;
        });
        return { ...t, inInbox: target.role === "inbox", folderIds: uniq([...kept, target.id]) };
      });
    }
    case "thread.tag":
      return T(cmd.threadIds, (t) => ({
        ...t,
        tagIds: cmd.add ? uniq([...t.tagIds, cmd.tagId]) : t.tagIds.filter((x) => x !== cmd.tagId),
      }));
    case "thread.snooze":
      return T(cmd.threadIds, (t) => {
        if (cmd.until) return { ...t, snoozedUntil: cmd.until };
        const { snoozedUntil: _s, ...rest } = t;
        return { ...rest, inInbox: true };
      });
    case "thread.pin":
      return T(cmd.threadIds, (t) => ({ ...t, pinned: cmd.pinned }));
    case "thread.mute":
      return T(cmd.threadIds, (t) => ({ ...t, muted: cmd.muted }));
    case "thread.followUp":
      return T(cmd.threadIds, (t) => {
        if (cmd.at) return { ...t, followUpAt: cmd.at };
        const { followUpAt: _f, ...rest } = t;
        return rest;
      });
    case "message.markRead": {
      const delta = new Map<ID, number>();
      for (const id of cmd.messageIds) {
        const m = store.get("message", id);
        if (!m || m.seen === cmd.read) continue;
        delta.set(m.threadId, (delta.get(m.threadId) ?? 0) + (cmd.read ? -1 : 1));
      }
      return {
        id: cmd.id,
        threadIds: [...delta.keys()],
        messageIds: cmd.messageIds,
        thread: (t) => ({ ...t, unreadCount: Math.max(0, t.unreadCount + (delta.get(t.id) ?? 0)) }),
        message: (m) => (cmd.messageIds.includes(m.id) ? { ...m, seen: cmd.read } : m),
      };
    }
    case "message.flag": {
      const threadIds = uniq(cmd.messageIds.map((id) => store.get("message", id)?.threadId).filter((x): x is ID => !!x));
      return {
        id: cmd.id,
        threadIds,
        messageIds: cmd.messageIds,
        thread: (t) => (cmd.flagged ? { ...t, flagged: true } : t),
        message: (m) => (cmd.messageIds.includes(m.id) ? { ...m, flagged: cmd.flagged } : m),
      };
    }
    case "message.trash": {
      const perThread = new Map<ID, number>();
      for (const id of cmd.messageIds) {
        const m = store.get("message", id);
        if (m) perThread.set(m.threadId, (perThread.get(m.threadId) ?? 0) + 1);
      }
      return {
        id: cmd.id,
        threadIds: [...perThread.keys()],
        messageIds: cmd.messageIds,
        thread: (t) => {
          const n = perThread.get(t.id) ?? 0;
          if (n >= t.messageCount) return null;
          return { ...t, messageCount: t.messageCount - n };
        },
        message: (m) => (cmd.messageIds.includes(m.id) ? null : m),
      };
    }
    case "message.archive":
    case "message.moveToInbox":
    case "message.move":
    case "message.spam": {
      // The conversation's own place is the Hub's to work out; the messages move at once.
      const target = cmd.type === "message.move" ? store.get("folder", cmd.folderId) : undefined;
      return {
        id: cmd.id,
        threadIds: [],
        messageIds: cmd.messageIds,
        message: (m) => {
          if (!cmd.messageIds.includes(m.id)) return m;
          const mb = [m.mailboxId];
          if (cmd.type === "message.archive") return { ...m, folderIds: uniq([...withoutRoles(store, m.folderIds, ["inbox"]), ...foldersByRole(store, mb, "archive")]) };
          if (cmd.type === "message.moveToInbox") return { ...m, folderIds: uniq([...withoutRoles(store, m.folderIds, ["trash", "spam", "archive"]), ...foldersByRole(store, mb, "inbox")]) };
          if (cmd.type === "message.spam")
            return cmd.spam ? { ...m, folderIds: foldersByRole(store, mb, "spam") } : { ...m, folderIds: uniq([...withoutRoles(store, m.folderIds, ["spam"]), ...foldersByRole(store, mb, "inbox")]) };
          if (!target || target.mailboxId !== m.mailboxId) return m;
          return { ...m, folderIds: uniq([...m.folderIds.filter((f) => store.get("folder", f)?.role === "all" || store.get("folder", f)?.role === "sent"), target.id]) };
        },
      };
    }
    case "view.empty": {
      const role = cmd.view === "trash" ? "trash" : "spam";
      const ids = [...store.values("thread")]
        .filter((t) => (!cmd.mailbox || cmd.mailbox.split(",").some((m) => t.mailboxIds.includes(m))) && t.folderIds.some((f) => roleOf(store, f) === role))
        .map((t) => t.id);
      return T(ids, () => null);
    }
    case "folder.markAllRead": {
      const ids = [...store.values("thread")].filter((t) => t.folderIds.includes(cmd.folderId) && t.unreadCount > 0).map((t) => t.id);
      return T(ids, (t) => ({ ...t, unreadCount: 0 }), (m) => (m.seen ? m : { ...m, seen: true }));
    }
    case "view.markAllRead": {
      const ctx = { folders: store.all("folder"), spaces: store.all("space"), now: Date.now() };
      const q = { view: cmd.view, split: cmd.split, space: cmd.space, mailbox: cmd.mailbox } as ThreadListQuery;
      const ids = [...store.values("thread")].filter((t) => t.unreadCount > 0 && matchesQuery(t, q, ctx) === true).map((t) => t.id);
      return T(ids, (t) => ({ ...t, unreadCount: 0 }), (m) => (m.seen ? m : { ...m, seen: true }));
    }
    case "sender.vip": {
      const email = cmd.email.toLowerCase();
      const ids = [...store.values("thread")]
        .filter((t) => t.participants.some((p) => p.email.toLowerCase() === email) || t.lastFrom.email.toLowerCase() === email)
        .map((t) => t.id);
      return T(ids, (t) => ({ ...t, isVip: cmd.vip }));
    }
    case "sender.screen": {
      const email = cmd.email.toLowerCase();
      const ids = [...store.values("thread")]
        .filter((t) => t.screened && t.participants.some((p) => p.email.toLowerCase() === email))
        .map((t) => t.id);
      return T(ids, (t) =>
        cmd.decision === "allow"
          ? { ...t, screened: false, inInbox: true }
          : { ...t, screened: false, inInbox: false, folderIds: foldersByRole(store, t.mailboxIds, "spam") },
      );
    }
    case "invite.respond":
      return {
        id: cmd.id,
        threadIds: [],
        messageIds: [cmd.messageId],
        message: (m) => (m.id === cmd.messageId && m.invite ? { ...m, invite: { ...m.invite, myStatus: cmd.response } } : m),
      };
    case "invite.propose": {
      const status = cmd.response ?? "tentative";
      return {
        id: cmd.id,
        threadIds: [],
        messageIds: [cmd.messageId],
        message: (m) => (m.id === cmd.messageId && m.invite ? { ...m, invite: { ...m.invite, myStatus: status } } : m),
      };
    }
    case "invite.removeEvent":
    case "thread.unsubscribe":
    case "sender.block":
    case "sender.allowImages":
      return null;
  }
}

/**
 * Sender decisions (VIP, block, images, screening) show on the contact / sender entity. Apply
 * them there at once; returns how to take them back, or null when nothing was changed.
 */
function patchSender(cmd: Command, store: EntityStore): (() => void) | null {
  let patch: Partial<Pick<Contact, "vip" | "blocked" | "allowImages" | "screening">>;
  switch (cmd.type) {
    case "sender.vip":
      patch = { vip: cmd.vip };
      break;
    case "sender.block":
      patch = { blocked: cmd.blocked };
      break;
    case "sender.allowImages":
      patch = { allowImages: cmd.allow };
      break;
    case "sender.screen":
      patch = { screening: cmd.decision === "allow" ? "allowed" : "blocked" };
      break;
    default:
      return null;
  }
  const email = cmd.email.toLowerCase();
  const undo: Array<() => void> = [];
  store.transaction(() => {
    for (const c of [...store.values("contact")]) {
      if (!c.emails.some((e) => e.toLowerCase() === email)) continue;
      store.upsert("contact", { ...c, ...patch });
      const applied = store.get("contact", c.id);
      if (applied !== c) undo.push(() => store.get("contact", c.id) === applied && store.upsert("contact", c));
    }
    for (const sn of [...store.values("sender")]) {
      if (sn.email.toLowerCase() !== email) continue;
      store.upsert("sender", { ...sn, ...patch });
      const applied = store.get("sender", sn.id);
      if (applied !== sn) undo.push(() => store.get("sender", sn.id) === applied && store.upsert("sender", sn));
    }
  });
  if (!undo.length) return null;
  return () => store.transaction(() => undo.forEach((u) => u()));
}

function groupBy<T, K>(items: T[], key: (t: T) => K): Map<K, T[]> {
  const m = new Map<K, T[]>();
  for (const it of items) {
    const k = key(it);
    const list = m.get(k);
    if (list) list.push(it);
    else m.set(k, [it]);
  }
  return m;
}

/** Inverse commands that undo `cmd`, computed from the state before it was applied. */
export function inverseOf(cmd: Command, store: EntityStore): CommandInput[] | null {
  const threads = (ids: ID[]) => ids.map((id) => store.get("thread", id)).filter((t): t is ThreadSummary => !!t);
  const ids = (ts: ThreadSummary[]) => ts.map((t) => t.id);
  const nonEmpty = (xs: CommandInput[]) => xs.filter((c) => !("threadIds" in c) || c.threadIds.length > 0);
  const restoreLocation = (ts: ThreadSummary[], ignore: FolderRole[]): CommandInput[] => {
    const out: CommandInput[] = [];
    const inbox = ts.filter((t) => t.inInbox);
    if (inbox.length) out.push({ type: "thread.moveToInbox", threadIds: ids(inbox) });
    const rest = ts.filter((t) => !t.inInbox);
    const byFolder = groupBy(rest, (t) => withoutRoles(store, t.folderIds, ignore)[0] ?? "");
    for (const [folderId, group] of byFolder) {
      if (folderId) out.push({ type: "thread.move", threadIds: ids(group), folderId });
      else out.push({ type: "thread.archive", threadIds: ids(group) });
    }
    return out;
  };
  switch (cmd.type) {
    case "thread.markRead": {
      const changed = threads(cmd.threadIds).filter((t) => (t.unreadCount === 0) !== cmd.read);
      return nonEmpty([{ type: "thread.markRead", threadIds: ids(changed), read: !cmd.read }]);
    }
    case "thread.flag": {
      if (cmd.flagged && (cmd.color !== undefined || cmd.dueAt !== undefined)) {
        // A colour or due date: each conversation gets back exactly what it had.
        const out: CommandInput[] = [];
        const groups = groupBy(threads(cmd.threadIds), (t) => (t.flagged ? `1|${t.flagColor ?? ""}|${t.flagDueAt ?? ""}` : "0"));
        for (const [key, group] of groups) {
          const t = group[0]!;
          if (key === "0") out.push({ type: "thread.flag", threadIds: ids(group), flagged: false });
          else out.push({ type: "thread.flag", threadIds: ids(group), flagged: true, color: t.flagColor ?? 0, dueAt: t.flagDueAt ?? null });
        }
        return out;
      }
      const changed = threads(cmd.threadIds).filter((t) => t.flagged !== cmd.flagged);
      return nonEmpty([{ type: "thread.flag", threadIds: ids(changed), flagged: !cmd.flagged }]);
    }
    case "thread.color": {
      // Each conversation gets back exactly the color it had (or none).
      const changed = threads(cmd.threadIds).filter((t) => (t.color ?? null) !== cmd.color);
      return [...groupBy(changed, (t) => String(t.color ?? ""))].map(([, group]) => ({ type: "thread.color" as const, threadIds: ids(group), color: group[0]!.color ?? null }));
    }
    case "thread.markSafe": {
      // Only conversations that had a warning get it back (one we don't know about may have had one).
      const changed = cmd.threadIds.filter((id) => !cmd.safe || store.get("thread", id)?.risk !== undefined || !store.get("thread", id));
      return nonEmpty([{ type: "thread.markSafe", threadIds: changed, safe: !cmd.safe }]);
    }
    case "thread.archive":
      return nonEmpty([{ type: "thread.moveToInbox", threadIds: ids(threads(cmd.threadIds).filter((t) => t.inInbox)) }]);
    case "thread.moveToInbox":
      return restoreLocation(
        threads(cmd.threadIds).filter((t) => !t.inInbox),
        ["inbox"],
      );
    case "thread.trash":
      return restoreLocation(threads(cmd.threadIds), ["trash"]);
    case "thread.spam":
      return cmd.spam ? restoreLocation(threads(cmd.threadIds), ["spam"]) : nonEmpty([{ type: "thread.spam", threadIds: cmd.threadIds, spam: true }]);
    case "thread.reportPhishing":
      // The report can't be taken back; the move to Spam can.
      return nonEmpty([{ type: "thread.spam", threadIds: cmd.threadIds, spam: false }]);
    case "thread.notifyReplies": {
      const changed = threads(cmd.threadIds).filter((t) => !!t.notifyReplies !== cmd.notifyReplies);
      return nonEmpty([{ type: "thread.notifyReplies", threadIds: ids(changed), notifyReplies: !cmd.notifyReplies }]);
    }
    case "thread.move":
      return restoreLocation(threads(cmd.threadIds), []);
    case "thread.tag": {
      const changed = threads(cmd.threadIds).filter((t) => t.tagIds.includes(cmd.tagId) !== cmd.add);
      return nonEmpty([{ type: "thread.tag", threadIds: ids(changed), tagId: cmd.tagId, add: !cmd.add }]);
    }
    case "thread.snooze": {
      const out: CommandInput[] = [];
      for (const [until, group] of groupBy(threads(cmd.threadIds), (t) => t.snoozedUntil ?? null)) {
        if (until === (cmd.until ?? null)) continue;
        out.push({ type: "thread.snooze", threadIds: ids(group), until: until as ISODate | null });
      }
      return out;
    }
    case "thread.pin": {
      const changed = threads(cmd.threadIds).filter((t) => t.pinned !== cmd.pinned);
      return nonEmpty([{ type: "thread.pin", threadIds: ids(changed), pinned: !cmd.pinned }]);
    }
    case "thread.mute": {
      const changed = threads(cmd.threadIds).filter((t) => t.muted !== cmd.muted);
      return nonEmpty([{ type: "thread.mute", threadIds: ids(changed), muted: !cmd.muted }]);
    }
    case "thread.followUp": {
      const out: CommandInput[] = [];
      for (const [at, group] of groupBy(threads(cmd.threadIds), (t) => t.followUpAt ?? null)) {
        if (at === (cmd.at ?? null)) continue;
        out.push({ type: "thread.followUp", threadIds: ids(group), at: at as ISODate | null });
      }
      return out;
    }
    case "message.markRead": {
      const changed = cmd.messageIds.filter((id) => {
        const m = store.get("message", id);
        return m && m.seen !== cmd.read;
      });
      return changed.length ? [{ type: "message.markRead", messageIds: changed, read: !cmd.read }] : [];
    }
    case "message.flag": {
      const changed = cmd.messageIds.filter((id) => {
        const m = store.get("message", id);
        return m && m.flagged !== cmd.flagged;
      });
      return changed.length ? [{ type: "message.flag", messageIds: changed, flagged: !cmd.flagged }] : [];
    }
    case "message.archive":
      return [{ type: "message.moveToInbox", messageIds: cmd.messageIds }];
    case "message.spam":
      return [{ type: "message.spam", messageIds: cmd.messageIds, spam: !cmd.spam }];
    case "sender.vip":
      return [{ type: "sender.vip", email: cmd.email, vip: !cmd.vip }];
    case "sender.block":
      return [{ type: "sender.block", email: cmd.email, blocked: !cmd.blocked }];
    case "sender.allowImages":
      return [{ type: "sender.allowImages", email: cmd.email, allow: !cmd.allow }];
    default:
      return null;
  }
}

interface Waiter {
  resolve: (r: CommandResult) => void;
}

/**
 * Durable queue of commands with optimistic application. Commands are applied
 * to the store immediately (as overlays), persisted, sent in batches to
 * POST /commands, retried while offline, and rolled back when the Hub rejects them.
 */
export class Outbox {
  readonly events = new Emitter<OutboxEvents>();
  /** Number of commands not yet acknowledged by the Hub. */
  readonly pendingCount = new Observable(0);
  private queue: PendingCommand[] = [];
  private inflight = new Set<string>();
  private waiters = new Map<string, Waiter>();
  private timer: ReturnType<typeof setTimeout> | null = null;
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private retryDelay = 0;
  private sending = false;
  private persistence?: Persistence;
  private awaitSync: () => Promise<void | boolean>;
  private batchDelayMs: number;
  private maxBatch: number;
  private settleRetryMs: number;
  private online = true;
  /** Rollbacks of optimistic contact / sender changes, by command id. */
  private patches = new Map<string, () => void>();
  /** Accepted by the Hub, overlay kept until a sync brought the change in. */
  private unsettled = new Set<{ ids: string[]; timer: ReturnType<typeof setTimeout> | null; retry: () => void }>();
  private generation = 0;

  constructor(
    private api: ApiClient,
    private store: EntityStore,
    opts: OutboxOptions = {},
  ) {
    this.persistence = opts.persistence;
    this.awaitSync = opts.awaitSync ?? (() => Promise.resolve());
    this.batchDelayMs = opts.batchDelayMs ?? 30;
    this.maxBatch = opts.maxBatch ?? 100;
    this.settleRetryMs = opts.settleRetryMs ?? 2000;
  }

  setAwaitSync(fn: () => Promise<void | boolean>): void {
    this.awaitSync = fn;
  }

  /**
   * Reload persisted pending commands (re-applying their overlays) and send them. With
   * `send: false` they are only applied — for painting cached data before the connection exists;
   * a later `restore()` sends them.
   */
  async restore(opts: { send?: boolean } = {}): Promise<void> {
    if (!this.persistence) return;
    const saved = (await this.persistence.get<PendingCommand[]>(PERSIST_KEYS.outbox)) ?? [];
    this.store.transaction(() => {
      for (const p of saved) {
        if (this.queue.some((q) => q.command.id === p.command.id)) continue;
        this.queue.push(p);
        const o = overlayFor(p.command, this.store, p.before);
        if (o) this.store.addOverlay(o);
      }
    });
    this.pendingCount.set(this.queue.length);
    if (opts.send !== false && this.queue.length) this.schedule(0);
  }

  get pending(): readonly PendingCommand[] {
    return this.queue;
  }

  /** Apply optimistically, queue, and return a handle with done/undo. */
  enqueue(input: CommandInput, opts: { undoable?: boolean; before?: Before } = {}): CommandHandle {
    const command = { ...input, id: uuid() } as Command;
    // A Hub that keeps what a command changed takes it back exactly; an older one gets the
    // inverse commands.
    const restore = opts.undoable !== false && canRestore(this.store) && restorable(command);
    const before = restore ? beforeOf(command, this.store) : undefined;
    let inverse: CommandInput[] | null = null;
    if (restore) {
      inverse = [{ type: "command.restore", commandId: command.id }];
      if (command.type === "thread.mute") inverse.unshift({ type: "thread.mute", threadIds: command.threadIds, muted: false });
    } else if (opts.undoable !== false) inverse = inverseOf(command, this.store);
    const overlay = overlayFor(command, this.store, opts.before);
    this.store.transaction(() => {
      if (overlay) this.store.addOverlay(overlay);
      const unpatch = patchSender(command, this.store);
      if (unpatch) this.patches.set(command.id, unpatch);
    });
    this.queue.push({ command, createdAt: Date.now(), attempts: 0, ...(opts.before ? { before: opts.before } : {}) });
    this.pendingCount.set(this.queue.length);
    void this.persist();
    const done = new Promise<CommandResult>((resolve) => this.waiters.set(command.id, { resolve }));
    this.schedule(this.batchDelayMs);
    let undone = false;
    const handle: CommandHandle = {
      id: command.id,
      done,
      canUndo: !!inverse && inverse.length > 0,
      undo: async () => {
        if (undone) return;
        undone = true;
        if (this.cancel(command.id)) return;
        for (const inv of inverse ?? []) this.enqueue(inv, { undoable: false, ...(inv.type === "command.restore" ? { before } : {}) });
      },
    };
    this.events.emit("enqueued", { command, handle, undoable: opts.undoable !== false });
    return handle;
  }

  /** Drop a command that hasn't been sent yet. Returns false if it's already in flight / done. */
  cancel(id: string): boolean {
    if (this.inflight.has(id)) return false;
    const idx = this.queue.findIndex((p) => p.command.id === id);
    if (idx < 0) return false;
    this.queue.splice(idx, 1);
    this.rollback(id);
    this.resolve(id, { id, ok: false, error: { code: "invalid_request", message: "canceled" } });
    this.pendingCount.set(this.queue.length);
    void this.persist();
    return true;
  }

  setOnline(online: boolean): void {
    this.online = online;
    if (online) {
      this.retryDelay = 0;
      this.schedule(0);
      this.retrySync();
    }
  }

  /** Ask `awaitSync` again now for accepted commands whose changes have not been fetched yet. */
  retrySync(): void {
    for (const u of [...this.unsettled]) {
      if (!u.timer) continue; // an attempt is running
      clearTimeout(u.timer);
      u.timer = null;
      u.retry();
    }
  }

  /** Commands the Hub accepted whose optimistic change is still shown because the confirming sync failed. */
  get unsyncedCount(): number {
    let n = 0;
    for (const u of this.unsettled) n += u.ids.length;
    return n;
  }

  /** Undo a command's optimistic changes (rejected, canceled). */
  private rollback(id: string): void {
    this.store.transaction(() => {
      this.store.removeOverlay(id, "rollback");
      const unpatch = this.patches.get(id);
      this.patches.delete(id);
      unpatch?.();
    });
  }

  /**
   * The Hub accepted these commands. Their overlays stay until its change-log entries are in
   * the store — otherwise an archived thread would reappear when the confirming sync fails.
   * `cursor` (CommandBatchResult.cursor): the change-feed position after the batch. With it the
   * overlays go exactly when the store has reached that position — at once if a change hint
   * already brought it there. Without it (older engines): after the next successful sync.
   */
  private settle(ids: string[], cursor?: number): void {
    const gen = this.generation;
    let delay = this.settleRetryMs;
    const entry: { ids: string[]; timer: ReturnType<typeof setTimeout> | null; retry: () => void } = { ids, timer: null, retry: () => undefined };
    const finish = () => {
      this.unsettled.delete(entry);
      this.store.transaction(() => {
        for (const id of ids) {
          this.store.removeOverlay(id, "confirmed");
          this.patches.delete(id);
        }
      });
    };
    const attempt = () => {
      if (gen !== this.generation) return;
      if (cursor !== undefined && this.store.cursor >= cursor) return finish();
      let synced: Promise<void | boolean>;
      try {
        synced = this.awaitSync();
      } catch {
        synced = Promise.resolve(false);
      }
      synced
        .then(
          (r) => r !== false,
          () => false,
        )
        .then((ok) => {
          if (gen !== this.generation) return;
          if (ok && cursor !== undefined && this.store.cursor < cursor) ok = false;
          if (!ok) {
            entry.timer = setTimeout(() => {
              entry.timer = null;
              attempt();
            }, delay);
            delay = Math.min(60_000, delay * 2);
            return;
          }
          finish();
        });
    };
    entry.retry = attempt;
    this.unsettled.add(entry);
    attempt();
  }

  /** Send queued commands now. */
  flush(): Promise<void> {
    if (this.timer) {
      clearTimeout(this.timer);
      this.timer = null;
    }
    return this.send();
  }

  private schedule(delay: number): void {
    if (this.timer) return;
    this.timer = setTimeout(() => {
      this.timer = null;
      void this.send();
    }, delay);
  }

  private async persist(): Promise<void> {
    if (!this.persistence) return;
    try {
      await this.persistence.set(PERSIST_KEYS.outbox, this.queue);
    } catch {
      /* best effort */
    }
  }

  private resolve(id: string, result: CommandResult): void {
    const w = this.waiters.get(id);
    if (w) {
      this.waiters.delete(id);
      w.resolve(result);
    }
  }

  private async send(): Promise<void> {
    if (this.sending || !this.online) return;
    const batch = this.queue.filter((p) => !this.inflight.has(p.command.id)).slice(0, this.maxBatch);
    if (!batch.length) return;
    this.sending = true;
    for (const p of batch) {
      this.inflight.add(p.command.id);
      p.attempts++;
    }
    try {
      const res = await this.api.commands(batch.map((p) => p.command));
      const byId = new Map(res.results.map((r) => [r.id, r]));
      const confirmed: string[] = [];
      this.store.transaction(() => {
        for (const p of batch) {
          const r = byId.get(p.command.id) ?? { id: p.command.id, ok: true };
          this.dequeue(p.command.id);
          if (r.ok) {
            confirmed.push(p.command.id);
            this.events.emit("confirmed", { command: p.command, result: r });
          } else {
            this.rollback(p.command.id);
            this.events.emit("failed", { command: p.command, error: r.error ?? { code: "internal", message: "Rejected by the Hub" } });
          }
          this.resolve(p.command.id, r);
        }
      });
      this.retryDelay = 0;
      void this.persist();
      // Keep overlays until the Hub's own change-log entries for these commands are applied.
      if (confirmed.length) this.settle(confirmed, typeof res.cursor === "number" ? res.cursor : undefined);
    } catch (err) {
      const e = err instanceof ApiError ? err : new ApiError(0, "network", String(err));
      for (const p of batch) this.inflight.delete(p.command.id);
      if (e.isTransient || e.code === "unauthorized" || e.code === "csrf") {
        this.retryDelay = Math.min(60_000, this.retryDelay ? this.retryDelay * 2 : 2000);
        if (this.retryTimer) clearTimeout(this.retryTimer);
        this.retryTimer = setTimeout(() => {
          this.retryTimer = null;
          void this.send();
        }, this.retryDelay);
      } else {
        // Permanent rejection of the whole batch → roll everything back.
        for (const p of batch) {
          this.dequeue(p.command.id);
          this.rollback(p.command.id);
          this.events.emit("failed", { command: p.command, error: { code: e.code, message: e.message } });
          this.resolve(p.command.id, { id: p.command.id, ok: false, error: { code: e.code as never, message: e.message } });
        }
        void this.persist();
      }
    } finally {
      this.sending = false;
      this.pendingCount.set(this.queue.length);
    }
    if (this.queue.some((p) => !this.inflight.has(p.command.id)) && this.retryDelay === 0) this.schedule(0);
  }

  private dequeue(id: string): void {
    this.inflight.delete(id);
    const idx = this.queue.findIndex((p) => p.command.id === id);
    if (idx >= 0) this.queue.splice(idx, 1);
  }

  /** Drop everything (logout). */
  async clear(): Promise<void> {
    this.generation++;
    for (const u of this.unsettled) {
      if (u.timer) clearTimeout(u.timer);
      for (const id of u.ids) this.store.removeOverlay(id);
    }
    this.unsettled.clear();
    this.patches.clear();
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    if (this.retryTimer) clearTimeout(this.retryTimer);
    this.retryTimer = null;
    for (const p of this.queue) this.store.removeOverlay(p.command.id);
    this.queue = [];
    this.inflight.clear();
    this.pendingCount.set(0);
    await this.persistence?.delete(PERSIST_KEYS.outbox);
  }
}

/** Ergonomic, typed wrappers around Outbox.enqueue — `commands.archive(ids)` etc. */
export class Commands {
  constructor(private outbox: Outbox) {}

  markRead = (threadIds: ID[], read = true) => this.outbox.enqueue({ type: "thread.markRead", threadIds, read });
  flag = (threadIds: ID[], flagged = true) => this.outbox.enqueue({ type: "thread.flag", threadIds, flagged });
  /** Flag with a colour and/or a due date (Hubs with "listPower"); `dueAt: null` takes the due date away. */
  flagWith = (threadIds: ID[], opts: { color?: FlagColor; dueAt?: ISODate | null }) =>
    this.outbox.enqueue({ type: "thread.flag", threadIds, flagged: true, ...(opts.color !== undefined ? { color: opts.color } : {}), ...(opts.dueAt !== undefined ? { dueAt: opts.dueAt } : {}) });
  /** Row color in the mail list (Hubs with "threadColor"); null takes it off. */
  color = (threadIds: ID[], color: FlagColor | null) => this.outbox.enqueue({ type: "thread.color", threadIds, color });
  /** "This is safe" on risky mail (Hubs with "scamCheck"); safe: false takes it back. */
  markSafe = (threadIds: ID[], safe = true) => this.outbox.enqueue({ type: "thread.markSafe", threadIds, safe });
  archive = (threadIds: ID[]) => this.outbox.enqueue({ type: "thread.archive", threadIds });
  /** view: "trash" or "spam" when the command comes from that list. */
  moveToInbox = (threadIds: ID[], view?: string) => this.outbox.enqueue({ type: "thread.moveToInbox", threadIds, ...(view ? { view } : {}) });
  trash = (threadIds: ID[]) => this.outbox.enqueue({ type: "thread.trash", threadIds });
  spam = (threadIds: ID[], spam = true) => this.outbox.enqueue({ type: "thread.spam", threadIds, spam });
  deleteForever = (threadIds: ID[]) => this.outbox.enqueue({ type: "thread.delete", threadIds });
  move = (threadIds: ID[], folderId: ID, view?: string) => this.outbox.enqueue({ type: "thread.move", threadIds, folderId, ...(view ? { view } : {}) });
  tag = (threadIds: ID[], tagId: ID, add = true) => this.outbox.enqueue({ type: "thread.tag", threadIds, tagId, add });
  snooze = (threadIds: ID[], until: Date | ISODate | null) =>
    this.outbox.enqueue({ type: "thread.snooze", threadIds, until: until instanceof Date ? until.toISOString() : until });
  pin = (threadIds: ID[], pinned = true) => this.outbox.enqueue({ type: "thread.pin", threadIds, pinned });
  mute = (threadIds: ID[], muted = true) => this.outbox.enqueue({ type: "thread.mute", threadIds, muted });
  notifyReplies = (threadIds: ID[], notifyReplies = true) => this.outbox.enqueue({ type: "thread.notifyReplies", threadIds, notifyReplies });
  /** Moves to Spam and reports (Microsoft) or forwards to AccountSettings.phishingReportAddress. data: {reported, forwarded} */
  reportPhishing = (threadIds: ID[]) => this.outbox.enqueue({ type: "thread.reportPhishing", threadIds });
  followUp = (threadIds: ID[], at: Date | ISODate | null) =>
    this.outbox.enqueue({ type: "thread.followUp", threadIds, at: at instanceof Date ? at.toISOString() : at });
  unsubscribe = (threadId: ID) => this.outbox.enqueue({ type: "thread.unsubscribe", threadId });
  markMessagesRead = (messageIds: ID[], read = true) => this.outbox.enqueue({ type: "message.markRead", messageIds, read });
  flagMessages = (messageIds: ID[], flagged = true) => this.outbox.enqueue({ type: "message.flag", messageIds, flagged });
  trashMessages = (messageIds: ID[]) => this.outbox.enqueue({ type: "message.trash", messageIds });
  archiveMessages = (messageIds: ID[]) => this.outbox.enqueue({ type: "message.archive", messageIds });
  moveMessagesToInbox = (messageIds: ID[]) => this.outbox.enqueue({ type: "message.moveToInbox", messageIds });
  moveMessages = (messageIds: ID[], folderId: ID) => this.outbox.enqueue({ type: "message.move", messageIds, folderId });
  spamMessages = (messageIds: ID[], spam = true) => this.outbox.enqueue({ type: "message.spam", messageIds, spam });
  /** Permanently deletes everything in Trash or Spam (of the given mailboxes, or all). Not undoable. */
  emptyView = (view: "trash" | "spam", mailbox?: string) => this.outbox.enqueue({ type: "view.empty", view, ...(mailbox ? { mailbox } : {}) }, { undoable: false });
  markFolderRead = (folderId: ID) => this.outbox.enqueue({ type: "folder.markAllRead", folderId });
  /** Everything in a list read (capability "viewMarkAllRead"): the unified Inbox, a split, a tag… */
  markViewRead = (q: { view: string; split?: string; space?: ID; mailbox?: string }) => this.outbox.enqueue({ type: "view.markAllRead", ...q });
  vip = (email: string, vip = true) => this.outbox.enqueue({ type: "sender.vip", email, vip });
  block = (email: string, blocked = true) => this.outbox.enqueue({ type: "sender.block", email, blocked });
  allowImages = (email: string, allow = true) => this.outbox.enqueue({ type: "sender.allowImages", email, allow });
  screen = (email: string, decision: "allow" | "block") => this.outbox.enqueue({ type: "sender.screen", email, decision });
  /** Take a command back (capability "commandRestore"). */
  restore = (commandId: string) => this.outbox.enqueue({ type: "command.restore", commandId }, { undoable: false });
  /** comment: a note to the organizer; sendResponse false: record the answer without telling the organizer. */
  respondInvite = (messageId: ID, response: "accepted" | "tentative" | "declined", opts: { comment?: string; sendResponse?: boolean } = {}) =>
    this.outbox.enqueue({
      type: "invite.respond",
      messageId,
      response,
      ...(opts.comment?.trim() ? { comment: opts.comment.trim() } : {}),
      ...(opts.sendResponse === false ? { sendResponse: false } : {}),
    });
  /** Propose a new time to the organizer (answer: Maybe unless `response` says Can't go). */
  proposeInviteTime = (messageId: ID, start: ISODate, end: ISODate, opts: { comment?: string; response?: "tentative" | "declined" } = {}) =>
    this.outbox.enqueue({
      type: "invite.propose",
      messageId,
      start,
      end,
      ...(opts.comment?.trim() ? { comment: opts.comment.trim() } : {}),
      ...(opts.response ? { response: opts.response } : {}),
    });
  /** A canceled invite: take the event out of the mailbox's calendar. */
  removeInviteEvent = (messageId: ID) => this.outbox.enqueue({ type: "invite.removeEvent", messageId }, { undoable: false });
}

export type { Folder };
