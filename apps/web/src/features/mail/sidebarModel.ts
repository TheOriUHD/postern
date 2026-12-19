/**
 * Sidebar logic without React: what the numbers next to each entry mean, what the outbox entry
 * shows, the one-line status at the bottom, folder trees, and whether the current place still
 * belongs to the chosen space.
 */
import type { Counts, Folder, ID, Mailbox, OutboxItem } from "@postern/protocol";

/**
 * A sidebar number has one meaning: unread conversations (drawn bold). The two entries that are
 * not conversation lists, Drafts and Scheduled, show how many items they hold instead and are
 * drawn quietly ("items"). Everything else shows no number.
 */
export type NavCount = { kind: "unread"; n: number } | { kind: "items"; n: number } | { kind: "failed"; n: number } | null;

const UNREAD_VIEWS = new Set(["inbox", "starred", "snoozed", "followups", "screener"]);

export function viewCount(view: string, counts: Counts | null | undefined): NavCount {
  if (!counts || !UNREAD_VIEWS.has(view)) return null;
  const n = counts.views[view as keyof Counts["views"]]?.unread ?? 0;
  return n > 0 ? { kind: "unread", n } : null;
}

/**
 * Whether a folder shows its unread count, the same in every app: mail still to read (Inbox, own
 * folders, Important, Starred), not stores of old or unwanted mail (Sent, Drafts, Archive, Trash,
 * Spam, All Mail).
 */
export function folderShowsUnread(role: Folder["role"]): boolean {
  return role === "inbox" || role === "custom" || role === "important" || role === "starred";
}

export interface OutboxSummary {
  /** Sends the user planned for later. */
  scheduled: number;
  /** Sends that did not go out. */
  failed: number;
  /** The entry is in the sidebar whenever there is something to see, failed sends included. */
  show: boolean;
  count: NavCount;
}

export function outboxSummary(items: Iterable<Pick<OutboxItem, "status" | "isUndoWindow">>): OutboxSummary {
  let scheduled = 0;
  let failed = 0;
  for (const o of items) {
    if (o.status === "failed") failed++;
    else if (o.status === "scheduled" && !o.isUndoWindow) scheduled++;
  }
  const count: NavCount = failed > 0 ? { kind: "failed", n: failed } : scheduled > 0 ? { kind: "items", n: scheduled } : null;
  return { scheduled, failed, show: scheduled + failed > 0, count };
}

/** The rows of the Scheduled view: sends that failed first, then planned ones by send time. */
export function outboxRows<T extends Pick<OutboxItem, "status" | "isUndoWindow" | "sendAt">>(items: Iterable<T>): { failed: T[]; scheduled: T[] } {
  const failed: T[] = [];
  const scheduled: T[] = [];
  for (const o of items) {
    if (o.status === "failed") failed.push(o);
    else if (o.status === "scheduled" && !o.isUndoWindow) scheduled.push(o);
  }
  const byTime = (a: T, b: T) => a.sendAt.localeCompare(b.sendAt);
  return { failed: failed.sort(byTime), scheduled: scheduled.sort(byTime) };
}

export type FooterTone = "ok" | "muted" | "warn" | "error";

export interface FooterStatus {
  kind: "offline" | "reconnect" | "trouble" | "downloading" | "connecting" | "locked" | "none" | "ok";
  tone: FooterTone;
  /** Mailboxes concerned (reconnect, trouble) or percent done (downloading). */
  n: number;
}

/**
 * The line under the user's name. It reflects mail, not just the connection: a mailbox that
 * cannot sign in or is still downloading must not read "Up to date".
 */
export function footerStatus(conn: { status: string }, mailboxes: ReadonlyArray<Pick<Mailbox, "status" | "backfill">>, locked = false): FooterStatus {
  if (conn.status === "offline") return { kind: "offline", tone: "warn", n: 0 };
  // Zero-access: nothing (mailboxes included) loads until the data is unlocked.
  if (locked) return { kind: "locked", tone: "warn", n: 0 };
  const reconnect = mailboxes.filter((m) => m.status === "auth_error").length;
  if (reconnect) return { kind: "reconnect", tone: "error", n: reconnect };
  const trouble = mailboxes.filter((m) => m.status === "degraded").length;
  if (trouble) return { kind: "trouble", tone: "warn", n: trouble };
  const loading = mailboxes.filter((m) => m.status === "backfilling" || m.status === "connecting");
  if (loading.length) {
    const pct = Math.round((loading.reduce((s, m) => s + (m.backfill?.progress ?? 0), 0) / loading.length) * 100);
    return { kind: "downloading", tone: "muted", n: pct };
  }
  if (conn.status !== "online") return { kind: "connecting", tone: "muted", n: 0 };
  if (!mailboxes.length) return { kind: "none", tone: "muted", n: 0 };
  return { kind: "ok", tone: "ok", n: 0 };
}

export interface TreeRow {
  folder: Folder;
  depth: number;
}

/** A mailbox's own folders as an indented list (children under their parent, by sort order then name). */
export function buildTree(folders: readonly Folder[]): TreeRow[] {
  const byParent = new Map<string, Folder[]>();
  const ids = new Set(folders.map((f) => f.id));
  for (const f of folders) {
    // A folder whose parent is hidden or missing is shown at the top level.
    const key = f.parentId && ids.has(f.parentId) ? f.parentId : "";
    const list = byParent.get(key);
    if (list) list.push(f);
    else byParent.set(key, [f]);
  }
  const out: TreeRow[] = [];
  const seen = new Set<ID>();
  const walk = (parent: string, depth: number) => {
    const kids = byParent.get(parent);
    if (!kids) return;
    kids.sort((a, b) => a.sortOrder - b.sortOrder || a.name.localeCompare(b.name));
    for (const k of kids) {
      if (seen.has(k.id)) continue;
      seen.add(k.id);
      out.push({ folder: k, depth });
      walk(k.id, depth + 1);
    }
  };
  walk("", 0);
  // Folders caught in a parent loop still get a row.
  for (const f of folders) if (!seen.has(f.id)) out.push({ folder: f, depth: 0 });
  return out;
}

/** Folders grouped by mailbox, once per change of the folder collection. */
export function foldersByMailbox(folders: Iterable<Folder>): Map<ID, Folder[]> {
  const out = new Map<ID, Folder[]>();
  for (const f of folders) {
    const list = out.get(f.mailboxId);
    if (list) list.push(f);
    else out.set(f.mailboxId, [f]);
  }
  return out;
}

/**
 * Does the place the user is at still belong to the space they switched to? A folder or a
 * mailbox filter of a mailbox outside the space would leave an empty list behind.
 */
export function placeFitsSpace(input: { view: string; mailbox?: string; spaceMailboxIds: readonly ID[] | null; folderMailbox: (folderId: ID) => ID | undefined }): boolean {
  const allowed = input.spaceMailboxIds;
  if (!allowed) return true;
  if (input.mailbox && !allowed.includes(input.mailbox)) return false;
  if (input.view.startsWith("folder:")) {
    const mb = input.folderMailbox(input.view.slice(7));
    if (mb && !allowed.includes(mb)) return false;
  }
  return true;
}
