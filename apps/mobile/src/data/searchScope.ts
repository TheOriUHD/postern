import { queryMailboxIds, term, type EntityStore } from "@postern/core";
import type { ThreadListQuery } from "@postern/protocol";
import type { Href } from "expo-router";

import { BUILTIN_VIEWS } from "./views";

/**
 * Where a search looks. Opened from a list, search starts in that list ("In
 * Sent", "In work@example.com"); the scope chip widens it to all mail. The
 * scope is expressed with the search's own operators, so the server decides
 * membership exactly as it does for typed queries.
 */
export interface SearchScope {
  /** The view the search was opened from ("sent", "folder:…", "tag:…"). */
  view?: string;
  mailbox?: string;
  space?: string;
}

/** Views a search can be narrowed to, and the operator that does it. */
const VIEW_OPERATOR: Record<string, string> = {
  inbox: "in:inbox",
  sent: "in:sent",
  archive: "in:archive",
  trash: "in:trash",
  spam: "in:spam",
  starred: "is:starred",
  snoozed: "is:snoozed",
};

/** The search screen for a list: scoped to it when the scope can be expressed. */
export function searchHref(query: ThreadListQuery): Href {
  const params: Record<string, string> = {};
  if (VIEW_OPERATOR[query.view] || query.view.startsWith("folder:") || query.view.startsWith("tag:")) params.scopeView = query.view;
  // A search can be scoped to one mailbox; a set of them searches everywhere.
  if (query.mailbox && queryMailboxIds(query.mailbox).length === 1) params.scopeMailbox = query.mailbox;
  if (query.space) params.scopeSpace = query.space;
  return { pathname: "/search", params };
}

/** Operators that put a query into the scope (empty: everywhere). */
export function scopeTerms(scope: SearchScope, store: EntityStore): string[] {
  const out: string[] = [];
  const view = scope.view;
  if (view) {
    if (VIEW_OPERATOR[view]) out.push(VIEW_OPERATOR[view]);
    else if (view.startsWith("folder:")) {
      const f = store.get("folder", view.slice(7));
      if (f) out.push(term("in", f.path || f.name));
    } else if (view.startsWith("tag:")) {
      const t = store.get("tag", view.slice(4));
      if (t) out.push(term("tag", t.name));
    }
  }
  if (scope.mailbox) {
    const m = store.get("mailbox", scope.mailbox);
    if (m) out.push(term("mailbox", m.email));
  }
  if (scope.space) {
    const s = store.get("space", scope.space);
    if (s) out.push(term("space", s.name));
  }
  return out;
}

/** "Sent", "Clients · work@example.com": what the scope chip says. Null: no scope. */
export function scopeLabel(scope: SearchScope, store: EntityStore): string | null {
  const parts: string[] = [];
  const view = scope.view;
  if (view) {
    if (view.startsWith("folder:")) {
      const f = store.get("folder", view.slice(7));
      if (f) parts.push(f.name);
    } else if (view.startsWith("tag:")) {
      const t = store.get("tag", view.slice(4));
      if (t) parts.push(t.name);
    } else if (VIEW_OPERATOR[view]) parts.push(BUILTIN_VIEWS[view]?.title ?? view);
  }
  if (scope.mailbox) {
    const m = store.get("mailbox", scope.mailbox);
    if (m) parts.push(m.email);
  } else if (scope.space) {
    const s = store.get("space", scope.space);
    if (s) parts.push(s.name);
  }
  return parts.length ? parts.join(" · ") : null;
}
