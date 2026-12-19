/**
 * The conversation list's logic, free of React and the DOM so it can be tested on its own:
 * what the virtual list contains, where a row sits, which rows are on screen, when the list may
 * scroll by itself, how a selection grows, where to go after a conversation leaves the list and
 * what the position counter says.
 */
import type { Counts, ID, OutboxItem } from "@postern/protocol";

/**
 * A row's `section` marks the extra rows of a search: "top" (best matches, shown again in the list
 * below) and "server" (found by the mail providers). They are not part of the list's id range.
 */
export type ListItem = { kind: "header"; key: string; label: string } | { kind: "row"; key: string; id: ID; section?: "top" | "server" };

/** Row heights by density, and the height of a section header ("Pinned"). One place for the numbers. */
export const ROW_HEIGHT = { comfortable: 82, compact: 40 } as const;
export const HEADER_HEIGHT = 30;

/** How many rows at the top are pinned (the inbox shows them under their own heading). */
export function pinnedPrefix(ids: readonly ID[], isPinned: (id: ID) => boolean): number {
  let n = 0;
  for (const id of ids) {
    if (!isPinned(id)) break;
    n++;
  }
  return n;
}

/** Rows plus the section headers between them. */
export function buildItems(ids: readonly ID[], pinned: number, labels: { pinned: string; rest: string }): ListItem[] {
  const out: ListItem[] = [];
  if (pinned > 0) out.push({ kind: "header", key: "h:pinned", label: labels.pinned });
  for (let i = 0; i < ids.length; i++) {
    if (pinned > 0 && i === pinned) out.push({ kind: "header", key: "h:rest", label: labels.rest });
    out.push({ kind: "row", key: ids[i]!, id: ids[i]! });
  }
  return out;
}

/**
 * A search's list with its extra sections: "Top results" above (only when there are some), then
 * the newest-first rows under their own heading, then conversations the providers found that the
 * list doesn't have yet.
 */
export function withSearchSections(items: readonly ListItem[], top: readonly ID[], server: readonly ID[], labels: { top: string; rest: string; server: string }): ListItem[] {
  if (!top.length && !server.length) return items as ListItem[];
  const out: ListItem[] = [];
  if (top.length) {
    out.push({ kind: "header", key: "h:top", label: labels.top });
    for (const id of top) out.push({ kind: "row", key: `top:${id}`, id, section: "top" });
    if (items.length) out.push({ kind: "header", key: "h:all", label: labels.rest });
  }
  out.push(...items);
  if (server.length) {
    out.push({ kind: "header", key: "h:server", label: labels.server });
    for (const id of server) out.push({ kind: "row", key: `srv:${id}`, id, section: "server" });
  }
  return out;
}

/** Index of a conversation's item, or -1. Its place in the list proper wins over a "Top results" copy. */
export function itemIndexOf(items: readonly ListItem[], id: ID | null | undefined): number {
  if (!id) return -1;
  let extra = -1;
  for (let i = 0; i < items.length; i++) {
    const it = items[i]!;
    if (it.kind !== "row" || it.id !== id) continue;
    if (!it.section || it.section === "server") return i;
    if (extra < 0) extra = i;
  }
  return extra;
}

/** Distance from the top of the list to the top of item `index`. */
export function itemOffset(items: readonly ListItem[], index: number, rowHeight: number, headerHeight: number = HEADER_HEIGHT): number {
  let top = 0;
  const end = Math.min(index, items.length);
  for (let i = 0; i < end; i++) top += items[i]!.kind === "header" ? headerHeight : rowHeight;
  return top;
}

/**
 * The rows on screen as indices into the id list (headers are not rows), for the list cache's
 * `setViewport`. null when nothing is on screen.
 */
export function rowRange(items: readonly ListItem[], startIndex: number, endIndex: number): { first: number; last: number } | null {
  if (!items.length || endIndex < startIndex) return null;
  const from = Math.max(0, startIndex);
  const to = Math.min(items.length - 1, endIndex);
  const listRow = (it: ListItem) => it.kind === "row" && !it.section;
  let before = 0;
  for (let i = 0; i < from; i++) if (listRow(items[i]!)) before++;
  let first = -1;
  let last = -1;
  let n = before;
  for (let i = from; i <= to; i++) {
    if (!listRow(items[i]!)) continue;
    if (first < 0) first = n;
    last = n;
    n++;
  }
  return first < 0 ? null : { first, last };
}

/**
 * Which conversation the list should scroll into view, if any.
 *
 * Only a change of the cursor itself counts (J / K, Newer / Older, moving on after archiving).
 * Rows loading, a refresh or new mail never scroll the list, and neither does a row the user
 * just clicked: it is under the pointer already. This is what keeps the list where the user
 * scrolled it while a conversation is open.
 */
export function revealTarget(prev: ID | null | undefined, next: ID | null | undefined, pickedByPointer: ID | null | undefined): ID | null {
  if (!next || next === prev) return null;
  if (next === pickedByPointer) return null;
  return next;
}

export interface ScrollAnchor {
  /** Key of the first item on screen. */
  key: string;
  /** How far the top edge of the viewport is below the top of that item. */
  within: number;
}

/**
 * Where to put the scroll position after the items changed, so what the user is looking at stays
 * put when rows are added or removed above it. null: leave the position alone (at the very top
 * new mail should simply appear; a first visible row that itself went away lets the rows below
 * move up, so the next one lands under the pointer).
 */
export function anchoredScrollTop(anchor: ScrollAnchor | null, scrollTop: number, next: readonly ListItem[], rowHeight: number, headerHeight: number = HEADER_HEIGHT): number | null {
  if (!anchor || scrollTop <= 1) return null;
  const index = next.findIndex((it) => it.key === anchor.key);
  if (index < 0) return null;
  const top = itemOffset(next, index, rowHeight, headerHeight) + anchor.within;
  return Math.abs(top - scrollTop) < 1 ? null : top;
}

/** Shift-click / Shift-X: the selection grows by everything between the anchor and `id`. */
export function extendSelection(listIds: readonly ID[], selection: ReadonlySet<ID>, anchor: ID | null, id: ID): Set<ID> {
  const next = new Set(selection);
  const a = anchor ? listIds.indexOf(anchor) : -1;
  const b = listIds.indexOf(id);
  if (a < 0 || b < 0) {
    next.add(id);
    return next;
  }
  const [lo, hi] = a < b ? [a, b] : [b, a];
  for (let i = lo; i <= hi; i++) next.add(listIds[i]!);
  return next;
}

export function toggleSelection(selection: ReadonlySet<ID>, id: ID): Set<ID> {
  const next = new Set(selection);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  return next;
}

/**
 * The conversation to open when the open one leaves the list (archived, trashed, snoozed…).
 * "next" prefers the one below, "previous" the one above, "list" goes back to the list (null).
 */
export function afterRemoval(listIds: readonly ID[], open: ID | null, removed: readonly ID[], mode: "next" | "previous" | "list"): ID | null {
  if (!open || mode === "list") return null;
  const idx = listIds.indexOf(open);
  if (idx < 0) return null;
  const gone = new Set(removed);
  let after: ID | null = null;
  for (let i = idx + 1; i < listIds.length; i++) {
    if (!gone.has(listIds[i]!)) {
      after = listIds[i]!;
      break;
    }
  }
  let before: ID | null = null;
  for (let i = idx - 1; i >= 0; i--) {
    if (!gone.has(listIds[i]!)) {
      before = listIds[i]!;
      break;
    }
  }
  return mode === "next" ? (after ?? before) : (before ?? after);
}

/** The conversations right after and before `id`, for fetching them ahead. */
export function neighbours(listIds: readonly ID[], id: ID | null | undefined): ID[] {
  if (!id) return [];
  const idx = listIds.indexOf(id);
  if (idx < 0) return [];
  const out: ID[] = [];
  if (listIds[idx + 1]) out.push(listIds[idx + 1]!);
  if (idx > 0) out.push(listIds[idx - 1]!);
  return out;
}

/**
 * How many conversations a view holds in all, when that is known: from the counters for the
 * unified views, or from the list itself once its last page is loaded. undefined: not known.
 */
export function viewTotal(input: { view: string; split?: string; mailbox?: string; counts: Counts | null | undefined; loaded: number; complete: boolean }): number | undefined {
  if (input.complete) return input.loaded;
  const { counts, view } = input;
  if (!counts || input.mailbox) return undefined;
  if (view === "inbox" && input.split) return counts.splits[input.split]?.total;
  if (view.startsWith("saved:")) return counts.splits[view.slice(6)]?.total;
  if (view.startsWith("tag:")) return counts.tags[view.slice(4)]?.total;
  const known = counts.views[view as keyof Counts["views"]]?.total;
  return typeof known === "number" ? known : undefined;
}

export interface Position {
  /** 1-based place of the open conversation. */
  at: number;
  /** Total when known; otherwise the number loaded so far. */
  of: number;
  /** True when `of` is only what is loaded and more exist: shown as "450+". */
  more: boolean;
}

/** "2 of 10,995", or "2 of 450+" while the total is not known. null when the conversation is not in the list. */
export function positionOf(index: number, loaded: number, total: number | undefined, complete: boolean): Position | null {
  if (index < 0 || loaded <= 0) return null;
  // A counter can lag behind the list for a moment; never show "451 of 450".
  if (typeof total === "number" && total >= loaded) return { at: index + 1, of: total, more: false };
  return { at: index + 1, of: loaded, more: !complete };
}

export type EmptyKind = "loading" | "noMailboxes" | "syncing" | "reconnect" | "filtered" | "zero" | "split" | "plain";

/**
 * Which empty state an empty list deserves. The celebration ("Nothing left to sort") is only
 * for an inbox that really was sorted: not for an account without mailboxes, a mailbox that is
 * still downloading or cannot sign in, or a view narrowed to one mailbox.
 */
export function emptyKind(input: {
  view: string;
  split?: string;
  /** The account's data is here (signed in and first sync done, or restored). */
  ready: boolean;
  /** Mailboxes that feed this list (those of the current space, or the one in the filter). */
  mailboxes: ReadonlyArray<{ status: string }>;
  filtered: boolean;
}): EmptyKind {
  if (!input.ready) return "loading";
  if (input.view !== "inbox") return "plain";
  if (!input.mailboxes.length && !input.filtered) return "noMailboxes";
  if (input.mailboxes.some((m) => m.status === "connecting" || m.status === "backfilling")) return "syncing";
  if (input.mailboxes.length > 0 && input.mailboxes.every((m) => m.status === "auth_error")) return "reconnect";
  if (input.split) return "split";
  if (input.filtered) return "filtered";
  return "zero";
}

const bareSubject = (s: string) => s.replace(/^\s*((re|fwd?|aw|wg|sv|antw)\s*:\s*)+/i, "").trim().toLowerCase();

/** Is this outgoing message a reply in the conversation? By its draft when the store still has it, else by subject. */
export function replyBelongsTo(o: Pick<OutboxItem, "draftId" | "subject">, threadId: ID, threadSubject: string, drafts: ReadonlyMap<ID, { threadId?: ID }>): boolean {
  const d = drafts.get(o.draftId);
  if (d) return d.threadId === threadId;
  const a = bareSubject(o.subject);
  return !!a && a === bareSubject(threadSubject);
}


/** What "Mark all as read" sends for the list on screen, or null where it isn't offered. */
export type MarkAllReadPlan = { kind: "folder"; folderId: ID } | { kind: "view"; query: { view: string; split?: string; space?: ID; mailbox?: string } } | { kind: "folders"; folderIds: ID[] } | null;

/**
 * "Mark all as read" for a list. A folder is one folder command (every Hub knows it); any other
 * list (the unified Inbox, a split, Starred, a tag…) is one view command where the Hub lists
 * "viewMarkAllRead". An older Hub can still read the unified Inbox folder by folder. Search,
 * Sent and the local lists (Drafts, Scheduled) don't offer it.
 */
export function markAllReadPlan(input: {
  view: string;
  split?: string;
  space?: ID;
  mailbox?: string;
  viewCommand: boolean;
  inboxFolders: ReadonlyArray<{ id: ID; mailboxId: ID }>;
  spaceMailboxIds?: readonly ID[] | null;
}): MarkAllReadPlan {
  const { view } = input;
  if (view.startsWith("folder:")) return { kind: "folder", folderId: view.slice(7) };
  if (view === "search" || view === "sent" || view === "drafts" || view === "scheduled") return null;
  if (input.viewCommand) {
    const query: { view: string; split?: string; space?: ID; mailbox?: string } = { view };
    if (input.split) query.split = input.split;
    if (input.space) query.space = input.space;
    if (input.mailbox) query.mailbox = input.mailbox;
    return { kind: "view", query };
  }
  if (view !== "inbox" || input.split) return null;
  const only = input.mailbox ? new Set(input.mailbox.split(",")) : null;
  const space = input.spaceMailboxIds ? new Set(input.spaceMailboxIds) : null;
  const folderIds = input.inboxFolders.filter((f) => (!only || only.has(f.mailboxId)) && (!space || space.has(f.mailboxId))).map((f) => f.id);
  return folderIds.length ? { kind: "folders", folderIds } : null;
}
