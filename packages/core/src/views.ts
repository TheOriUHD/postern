import type { Folder, FolderRole, ID, InboxCategory, Space, ThreadListQuery, ThreadSummary, ViewId } from "@postern/protocol";

export interface PredicateContext {
  folders: ReadonlyMap<ID, Folder>;
  spaces: ReadonlyMap<ID, Space>;
  now: number;
}

const CATEGORIES: InboxCategory[] = ["people", "notifications", "newsletters"];

export function isCategory(s: string | undefined): s is InboxCategory {
  return !!s && (CATEGORIES as string[]).includes(s);
}

export function isSnoozed(t: ThreadSummary, now = Date.now()): boolean {
  return !!t.snoozedUntil && Date.parse(t.snoozedUntil) > now;
}

export function hasRole(t: ThreadSummary, role: FolderRole, folders: ReadonlyMap<ID, Folder>): boolean {
  for (const id of t.folderIds) if (folders.get(id)?.role === role) return true;
  return false;
}

export function parseView(view: ViewId): { kind: "folder" | "tag"; id: ID } | { kind: "builtin"; id: string } {
  if (view.startsWith("folder:")) return { kind: "folder", id: view.slice(7) };
  if (view.startsWith("tag:")) return { kind: "tag", id: view.slice(4) };
  return { kind: "builtin", id: view };
}

/** The mailboxes a list query's `mailbox` names: one id, or several joined by commas. Empty: no filter. */
export function queryMailboxIds(mailbox: string | undefined): ID[] {
  return mailbox ? mailbox.split(",").filter(Boolean) : [];
}

/** A set of mailboxes as a query's `mailbox` (sorted, so the same set is the same list). */
export function mailboxFilterValue(ids: readonly ID[]): string | undefined {
  return ids.length ? [...new Set(ids)].sort().join(",") : undefined;
}

/**
 * Client-side view membership: does thread `t` belong in the result of `query`?
 * Returns undefined when the client can't decide (search, custom splits, unknown space) —
 * callers then keep the current state and revalidate from the Hub.
 */
export function matchesQuery(t: ThreadSummary, query: ThreadListQuery, ctx: PredicateContext): boolean | undefined {
  if (query.mailbox && !queryMailboxIds(query.mailbox).some((m) => t.mailboxIds.includes(m))) return false;
  if (query.space) {
    const space = ctx.spaces.get(query.space);
    if (!space) return undefined;
    if (!t.mailboxIds.some((m) => space.mailboxIds.includes(m))) return false;
  }
  const f = ctx.folders;
  const trash = hasRole(t, "trash", f);
  const spam = hasRole(t, "spam", f);
  const snoozed = isSnoozed(t, ctx.now);
  const v = parseView(query.view);
  if (v.kind === "folder") return t.folderIds.includes(v.id);
  if (v.kind === "tag") return t.tagIds.includes(v.id) && !trash && !spam;
  switch (v.id) {
    case "inbox": {
      const inInbox = t.inInbox && !snoozed && !t.screened && !trash && !spam;
      if (!inInbox) return false;
      if (!query.split) return true;
      if (isCategory(query.split)) return t.category === query.split;
      return undefined;
    }
    case "starred":
      return t.flagged && !trash && !spam;
    case "snoozed":
      return snoozed;
    case "followups":
      return !!t.followUpAt;
    case "screener":
      return t.screened && !trash && !spam;
    case "sent":
      return hasRole(t, "sent", f);
    case "archive":
      return (
        !t.inInbox &&
        !trash &&
        !spam &&
        !snoozed &&
        !t.screened &&
        t.folderIds.some((id) => {
          const r = f.get(id)?.role;
          return r === "archive" || r === "all" || r === "custom" || r === "important" || r === "starred";
        })
      );
    case "all":
      return !trash && !spam;
    case "spam":
      return spam;
    case "trash":
      return trash;
    default:
      return undefined;
  }
}

/**
 * The key the server orders thread lists by: `ThreadSummary.sortKey` = the later of
 * lastMessageAt and the moment a snooze or follow-up brought the thread back. It is compared as
 * a string, exactly like the Hub's `ORDER BY sort_key` does. Older engines don't send it; then
 * lastMessageAt is the best the client knows.
 */
export function threadSortKey(t: ThreadSummary): string {
  return t.sortKey || t.lastMessageAt;
}

/**
 * Everything a thread's position in a list depends on. While it is unchanged the row stays
 * where it is (a read / star / tag change must not move a row).
 */
export function sortSignature(t: ThreadSummary): string {
  return `${t.pinned ? 1 : 0}|${threadSortKey(t)}|${t.snoozedUntil ?? ""}|${t.followUpAt ?? ""}`;
}

/**
 * Ordering used by the Hub for every view: pinned first (inbox only), then sort key desc, id desc
 * (`ORDER BY [pinned DESC,] sort_key DESC, id DESC`).
 */
export function compareThreads(a: ThreadSummary, b: ThreadSummary, view: ViewId): number {
  if (view === "inbox" && a.pinned !== b.pinned) return a.pinned ? -1 : 1;
  const ka = threadSortKey(a);
  const kb = threadSortKey(b);
  if (ka !== kb) return ka < kb ? 1 : -1;
  return a.id < b.id ? 1 : a.id > b.id ? -1 : 0;
}

/** Unified views shown in the sidebar, in order. */
export const UNIFIED_VIEWS: ReadonlyArray<{ id: ViewId; label: string; countKey?: "inbox" | "starred" | "snoozed" | "followups" | "screener" | "spam" | "drafts" | "scheduled" }> = [
  { id: "inbox", label: "Inbox", countKey: "inbox" },
  { id: "starred", label: "Starred", countKey: "starred" },
  { id: "snoozed", label: "Snoozed", countKey: "snoozed" },
  { id: "followups", label: "Follow-ups", countKey: "followups" },
  { id: "screener", label: "Screener", countKey: "screener" },
  { id: "sent", label: "Sent" },
  { id: "all", label: "All mail" },
  { id: "archive", label: "Archive" },
  { id: "spam", label: "Spam", countKey: "spam" },
  { id: "trash", label: "Trash" },
];
