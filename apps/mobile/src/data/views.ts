import type { EntityStore } from "@postern/core";
import type { Folder, FolderRole, ViewId } from "@postern/protocol";

import type { IconName } from "@/components/Icon";
import { t, tc } from "@/lib/i18n";

export const BUILTIN_VIEWS: Record<string, { title: string; icon: IconName; empty: string }> = {
  inbox: { title: t("Inbox"), icon: "inbox", empty: t("You're all caught up.") },
  starred: { title: t("Starred"), icon: "starred", empty: t("Star conversations to find them here.") },
  snoozed: { title: t("Snoozed"), icon: "snoozed", empty: t("Snoozed conversations come back when it's time.") },
  followups: { title: t("Follow-ups"), icon: "followups", empty: t("Conversations with a follow-up show up here.") },
  screener: { title: t("Screener"), icon: "screener", empty: t("First-time senders wait here until you decide.") },
  sent: { title: t("Sent"), icon: "sent", empty: t("Nothing sent yet.") },
  all: { title: t("All mail"), icon: "all", empty: t("No mail yet.") },
  archive: { title: tc("view", "Archive"), icon: "archive", empty: t("Archived conversations land here.") },
  spam: { title: t("Spam"), icon: "spam", empty: t("No spam.") },
  trash: { title: t("Trash"), icon: "trash", empty: t("Trash is empty.") },
  search: { title: tc("view", "Search"), icon: "search", empty: t("No results.") },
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
  if (view.startsWith("folder:")) return store.get("folder", view.slice(7))?.name ?? t("Folder");
  if (view.startsWith("tag:")) return store.get("tag", view.slice(4))?.name ?? t("Tag");
  return BUILTIN_VIEWS[view]?.title ?? t("Mail");
}

export function viewIcon(view: ViewId | string): IconName {
  if (view.startsWith("folder:")) return "folder";
  if (view.startsWith("tag:")) return "tag";
  return BUILTIN_VIEWS[view]?.icon ?? "mail";
}

export function viewEmpty(view: ViewId | string): string {
  if (view.startsWith("folder:")) return t("This folder is empty.");
  if (view.startsWith("tag:")) return t("No conversations with this tag.");
  return BUILTIN_VIEWS[view]?.empty ?? t("Nothing here.");
}
