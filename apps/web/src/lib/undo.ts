/**
 * The "undo last action" stack behind the Z / ⌘Z shortcut.
 *
 * Every undoable thing the user does lands here: mail commands are captured where they are
 * queued (see `captureUndo`), other features add their own with `pushUndo` (for example
 * "Undo send"). Things done in the same instant (mute = mute + archive) undo together.
 */

export interface UndoEntry {
  /** Stable id; pushing the same id again replaces the entry (and may add a label). */
  id: string;
  /** What gets undone, as shown to the user: "Archived", "Moved to Trash". */
  label?: string;
  undo: () => void | Promise<void>;
}

interface Step {
  entries: UndoEntry[];
  at: number;
}

/** How long after an action Z still undoes it. Long enough to notice a mistake, short enough not to surprise. */
export const UNDO_WINDOW_MS = 60_000;
const MAX_STEPS = 20;

let stack: Step[] = [];
let open: Step | null = null;
let now: () => number = () => Date.now();
const listeners = new Set<() => void>();

function changed(): void {
  for (const l of [...listeners]) l();
}

/** Add an undoable action. Calls made in the same tick become one step. */
export function pushUndo(entry: UndoEntry): void {
  for (const s of stack) {
    const i = s.entries.findIndex((e) => e.id === entry.id);
    if (i >= 0) {
      s.entries[i] = { ...s.entries[i]!, ...entry, label: entry.label ?? s.entries[i]!.label };
      changed();
      return;
    }
  }
  if (!open) {
    const step: Step = { entries: [], at: now() };
    open = step;
    stack.push(step);
    if (stack.length > MAX_STEPS) stack = stack.slice(-MAX_STEPS);
    void Promise.resolve().then(() => {
      if (open === step) open = null;
    });
  }
  open.entries.push(entry);
  changed();
}

/** Forget an action (it was undone some other way, e.g. the toast's Undo button). */
export function dropUndo(id: string): void {
  let hit = false;
  for (const s of stack) {
    const before = s.entries.length;
    s.entries = s.entries.filter((e) => e.id !== id);
    if (s.entries.length !== before) hit = true;
  }
  if (!hit) return;
  stack = stack.filter((s) => s.entries.length > 0 || s === open);
  changed();
}

function fresh(): Step[] {
  const cutoff = now() - UNDO_WINDOW_MS;
  stack = stack.filter((s) => s.at >= cutoff && (s.entries.length > 0 || s === open));
  return stack;
}

/** The label of what Z would undo right now, or null when there is nothing. */
export function peekUndo(): { label?: string } | null {
  const s = fresh().at(-1);
  if (!s || !s.entries.length) return null;
  return { label: s.entries.find((e) => e.label)?.label };
}

/**
 * Undo the most recent step. Resolves to what was undone (with its label), or null when
 * there was nothing to undo.
 */
export async function undoLast(): Promise<{ label?: string } | null> {
  const steps = fresh();
  const step = steps.pop();
  if (open === step) open = null;
  if (!step || !step.entries.length) return null;
  changed();
  // Last done, first undone.
  for (const e of [...step.entries].reverse()) await e.undo();
  return { label: step.entries.find((e) => e.label)?.label };
}

export function clearUndo(): void {
  stack = [];
  open = null;
  changed();
}

export function subscribeUndo(l: () => void): () => void {
  listeners.add(l);
  return () => {
    listeners.delete(l);
  };
}

/** Tests only. */
export function setUndoClock(fn: (() => number) | null): void {
  now = fn ?? (() => Date.now());
}

// ───────────────────────────── mail commands ──

interface HandleLike {
  id: string;
  canUndo: boolean;
  undo(): Promise<void>;
}

interface CommandLike {
  type: string;
  threadIds?: readonly string[];
  [k: string]: unknown;
}

/**
 * Which commands Z undoes — the same ones that show an "Undo" toast. Reading a conversation
 * (marked read when opened) and starring are not on the list: undoing them by surprise after an
 * archive would undo the wrong thing.
 */
export function undoLabel(cmd: CommandLike): string | null {
  const many = (cmd.threadIds?.length ?? 1) > 1;
  switch (cmd.type) {
    case "thread.archive":
      return "Archived";
    case "thread.moveToInbox":
      return "Moved to Inbox";
    case "thread.trash":
    case "message.trash":
      return "Moved to Trash";
    case "thread.spam":
      return cmd.spam === false ? "Moved to Inbox" : "Reported as spam";
    case "thread.move":
      return "Moved";
    case "thread.snooze":
      return cmd.until ? "Snoozed" : "Unsnoozed";
    case "thread.followUp":
      return cmd.at ? "Follow-up set" : "Follow-up removed";
    case "thread.tag":
      return cmd.add === false ? "Tag removed" : "Tagged";
    case "thread.pin":
      return cmd.pinned === false ? "Unpinned" : "Pinned";
    case "thread.mute":
      return cmd.muted === false ? "Unmuted" : "Muted";
    case "thread.markRead":
      return many ? (cmd.read === false ? "Marked as unread" : "Marked as read") : null;
    case "sender.vip":
      return cmd.vip === false ? "Removed from VIPs" : "Marked as VIP";
    case "sender.block":
      return cmd.blocked === false ? "Unblocked" : "Blocked";
    default:
      return null;
  }
}

/** Put one queued command on the stack, if Z should undo it. */
function record(command: CommandLike, handle: HandleLike, undoable: boolean): void {
  const label = undoable && handle.canUndo ? undoLabel(command) : null;
  if (!label) return;
  const undo = handle.undo.bind(handle);
  // The caller holds this same handle: its "Undo" button then also takes the action off the stack.
  handle.undo = async () => {
    dropUndo(handle.id);
    await undo();
  };
  pushUndo({ id: handle.id, label, undo });
}

interface OutboxLike {
  enqueue: (input: CommandLike, opts?: { undoable?: boolean }) => HandleLike;
  events?: { on?: (name: "enqueued", cb: (e: { command: CommandLike; handle: HandleLike; undoable: boolean }) => void) => () => void };
  __undoCaptured?: boolean;
}

/**
 * Record every undoable mail command at the one place they are all queued: the Outbox's
 * `enqueued` event (core), or, with an older core, a wrapper around `enqueue`. The event fires
 * before `enqueue` returns, so the handle the caller gets is the one recorded here.
 */
export function captureUndo(outbox: object): void {
  const target = outbox as OutboxLike;
  if (target.__undoCaptured) return;
  target.__undoCaptured = true;
  if (typeof target.events?.on === "function") {
    target.events.on("enqueued", ({ command, handle, undoable }) => record(command, handle, undoable));
    return;
  }
  const original = target.enqueue.bind(target);
  target.enqueue = (input, opts) => {
    const handle = original(input, opts);
    record(input, handle, opts?.undoable !== false);
    return handle;
  };
}
