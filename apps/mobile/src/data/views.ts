import type { EntityStore } from "@postern/core";
import type { Folder, FolderRole, ViewId } from "@postern/protocol";

import type { IconName } from "@/components/Icon";

export const BUILTIN_VIEWS: Record<string, { title: string; icon: IconName; empty: string }> = {
  inbox: { title: "Inbox", icon: "inbox", empty: "You're all caught up." },
  starred: { title: "Starred", icon: "starred", empty: "Star conversations to find them here." },
  snoozed: { title: "Snoozed", icon: "snoozed", empty: "Snoozed conversations come back when it's time." },
  followups: { title: "Follow-ups", icon: "followups", empty: "Conversations with a follow-up show up here." },
  screener: { title: "Screener", icon: "screener", empty: "First-time senders wait here until you decide." },
  sent: { title: "Sent", icon: "sent", empty: "Nothing sent yet." },
  all: { title: "All mail", icon: "all", empty: "No mail yet." },
  archive: { title: "Archive", icon: "archive", empty: "Archived conversations land here." },
  spam: { title: "Spam", icon: "spam", empty: "No spam." },
  trash: { title: "Trash", icon: "trash", empty: "Trash is empty." },
  search: { title: "Search", icon: "search", empty: "No results." },
};

/** Views that span every mailbox (as opposed to one folder or one tag). */
export const UNIFIED = new Set<string>(["inbox", "starred", "snoozed", "followups", "screener", "sent", "all", "archive", "spam", "trash"]);

/** One folder order for the Mailboxes screen and the Move sheet. */
const ROLE_ORDER: Partial<Record<FolderRole, number>> = { inbox: 0, starred: 1, important: 2, drafts: 3, sent: 4, archive: 5, all: 6, spam: 7, trash: 8 };

export function compareFolders(a: Folder, b: Folder): number {
  const ra = ROLE_ORDER[a.role] ?? 50;
  const rb = ROLE_ORDER[b.role] ?? 50;
  if (ra !== rb) return ra - rb;
  return a.path.localeCompare(b.path);
}

const ROLE_ICON: Partial<Record<FolderRole, IconName>> = {
  inbox: "inbox",
  sent: "sent",
  drafts: "drafts",
  archive: "archive",
  trash: "trash",
  spam: "spam",
  all: "all",
  starred: "starred",
  important: "flag",
};

export function folderIcon(role: FolderRole): IconName {
  return ROLE_ICON[role] ?? "folder";
}

export function viewTitle(view: ViewId | string, store: EntityStore): string {
  if (view.startsWith("folder:")) return store.get("folder", view.slice(7))?.name ?? "Folder";
  if (view.startsWith("tag:")) return store.get("tag", view.slice(4))?.name ?? "Tag";
  return BUILTIN_VIEWS[view]?.title ?? "Mail";
}

export function viewIcon(view: ViewId | string): IconName {
  if (view.startsWith("folder:")) return "folder";
  if (view.startsWith("tag:")) return "tag";
  return BUILTIN_VIEWS[view]?.icon ?? "mail";
}

export function viewEmpty(view: ViewId | string): string {
  if (view.startsWith("folder:")) return "This folder is empty.";
  if (view.startsWith("tag:")) return "No conversations with this tag.";
  return BUILTIN_VIEWS[view]?.empty ?? "Nothing here.";
}
