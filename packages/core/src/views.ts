import type { Folder, FolderRole, ID, InboxCategory, ListOrder, ListSort, QuickFilter, Space, ThreadListQuery, ThreadSummary, ViewId } from "@postern/protocol";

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
  const filtered = matchesFilters(t, parseFilters(query.filter));
  if (filtered === false) return false;
  const inView = matchesView(t, query, ctx);
  if (inView === false) return false;
  if (inView === undefined || filtered === undefined) return undefined;
  return true;
}

/** The quick filters of a query's `filter` (comma separated; unknown words are ignored). */
export function parseFilters(filter: string | undefined): QuickFilter[] {
  if (!filter) return [];
  const known: QuickFilter[] = ["unread", "flagged", "attachments", "tome", "vip"];
  return filter.split(",").filter((f): f is QuickFilter => (known as string[]).includes(f));
}

/** Quick filters as a query's `filter`: in a fixed order, so the same set is the same list. undefined: none. */
export function filterValue(filters: readonly QuickFilter[]): string | undefined {
  const order: QuickFilter[] = ["unread", "flagged", "attachments", "tome", "vip"];
  const set = new Set(filters);
  const out = order.filter((f) => set.has(f));
  return out.length ? out.join(",") : undefined;
}

/**
 * Do the quick filters hold for `t`? All must (AND). undefined: only the server can tell
 * ("To me" needs the recipients, which a summary does not carry).
 */
export function matchesFilters(t: ThreadSummary, filters: readonly QuickFilter[]): boolean | undefined {
  let unknown = false;
  for (const f of filters) {
    if (f === "unread" && !(t.unreadCount > 0)) return false;
    if (f === "flagged" && !t.flagged) return false;
    if (f === "attachments" && !t.hasAttachments) return false;
    if (f === "vip" && !t.isVip) return false;
    if (f === "tome") unknown = true;
  }
  return unknown ? undefined : true;
}

function matchesView(t: ThreadSummary, query: ThreadListQuery, ctx: PredicateContext): boolean | undefined {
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
    case "search": {
      // Ordinary Hub search excludes conversations wholly in Trash/Spam. The full-text
      // predicate is still server-only. Be conservative with folder operators, including
      // grouped/negated junk expressions, and with mixed or unknown folder memberships.
      const q = query.q;
      const mayIncludeJunk = !!q && /\bin\s*:/i.test(q) && /\b(?:trash|spam|junk|bin)\b/i.test(q);
      if (q && !mayIncludeJunk && t.folderIds.length > 0 && t.folderIds.every((id) => {
        const role = f.get(id)?.role;
        return role === "trash" || role === "spam";
      })) return false;
      return undefined;
    }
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
 * A row as `view` lists it: Sent goes by the time and the words of the user's own message, not
 * of a reply that came later, and by the people it went to (`sentTo`, on Hubs that send it).
 * Unchanged in every other view.
 */
export function listedIn(t: ThreadSummary, view: string): ThreadSummary {
  if (view !== "sent") return t;
  if (t.sentTo?.length) t = { ...t, participants: t.sentTo };
  if (t.messageId || !t.sentAt) return t;
  return { ...t, sortKey: t.sentAt, lastMessageAt: t.sentAt, snippet: t.sentSnippet ?? t.snippet };
}

/** How a list is ordered: the query's `sort` and `order` (date, newest first when absent). */
export interface ListOrdering {
  view: ViewId;
  sort?: ListSort;
  order?: ListOrder;
}

function ordering(o: ViewId | ListOrdering): Required<ListOrdering> {
  if (typeof o === "string") return { view: o, sort: "date", order: "desc" };
  return { view: o.view, sort: o.sort ?? "date", order: o.order ?? "desc" };
}

/** A row's own key: the message in message lists (conversations off), else the conversation. */
export function rowKey(t: ThreadSummary): ID {
  return t.messageId ?? t.id;
}

/** The sender a list sorted "by sender" orders by: the newest message's sender, name or else address, lower case. */
export function senderSortKey(t: ThreadSummary): string {
  const f = t.lastFrom;
  return ((f?.name?.trim() || f?.email || "") as string).toLowerCase();
}

/** The subject a list sorted "by subject" orders by: without "Re:" / "Fwd:" prefixes, lower case. */
export function subjectSortKey(t: ThreadSummary): string {
  return (t.subject ?? "")
    .replace(/^\s*((re|fwd?|aw|wg|sv|antw)\s*(\[\d+\])?\s*:\s*)+/i, "")
    .trim()
    .toLowerCase();
}

/**
 * Everything a thread's position in a list depends on. While it is unchanged the row stays
 * where it is (a read / star / tag change must not move a row).
 */
export function sortSignature(t: ThreadSummary, sort: ListSort = "date"): string {
  const base = `${t.pinned ? 1 : 0}|${threadSortKey(t)}|${t.sentAt ?? ""}|${t.snoozedUntil ?? ""}|${t.followUpAt ?? ""}`;
  if (sort === "from") return `${base}|${senderSortKey(t)}`;
  if (sort === "subject") return `${base}|${subjectSortKey(t)}`;
  if (sort === "size") return `${base}|${t.size ?? 0}`;
  return base;
}

/**
 * Ordering used by the Hub for every view: pinned first (inbox only), then the chosen sort
 * (default: sort key desc), ties by the newest first and then by row id desc
 * (`ORDER BY [pinned DESC,] sort_key DESC, id DESC` for the default).
 * `o` is a view (date, newest first) or the query's view + sort + order.
 */
export function compareThreads(a: ThreadSummary, b: ThreadSummary, o: ViewId | ListOrdering): number {
  const { view, sort, order } = ordering(o);
  if (view === "inbox" && a.pinned !== b.pinned) return a.pinned ? -1 : 1;
  const dir = order === "asc" ? -1 : 1;
  const ka = threadSortKey(listedIn(a, view));
  const kb = threadSortKey(listedIn(b, view));
  if (sort === "from" || sort === "subject") {
    const sa = sort === "from" ? senderSortKey(a) : subjectSortKey(a);
    const sb = sort === "from" ? senderSortKey(b) : subjectSortKey(b);
    // Descending = Z→A; the server compares the same way (plain code points, lower case).
    if (sa !== sb) return sa < sb ? dir : -dir;
    if (ka !== kb) return ka < kb ? 1 : -1;
  } else if (sort === "size") {
    const za = a.size ?? 0;
    const zb = b.size ?? 0;
    if (za !== zb) return za < zb ? dir : -dir;
    if (ka !== kb) return ka < kb ? 1 : -1;
  } else if (ka !== kb) return ka < kb ? dir : -dir;
  const ia = rowKey(a);
  const ib = rowKey(b);
  return ia < ib ? dir : ia > ib ? -dir : 0;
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
