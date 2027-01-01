/**
 * Folder management without React: which folders can be changed, where a folder may go, what
 * deleting one does, the folders a conversation can be moved to (recent ones first), and which
 * folders the sidebar shows (favorites, hidden ones).
 */
import type { Folder, FolderRole, ID, Mailbox } from "@postern/protocol";
import { N_, plural, t } from "../../lib/i18n";
import { buildTree, type TreeRow } from "./sidebarModel";

/** The same colours as tags. */
export const FOLDER_COLORS = ["#3b6cf6", "#e5484d", "#30a46c", "#f5a524", "#8e4ec6", "#12a594", "#d6409f", "#6e56cf"] as const;

/** Only the user's own folders can be renamed, moved or deleted; inbox, sent, trash… stay. */
export function isCustom(f: Pick<Folder, "role">): boolean {
  return f.role === "custom";
}

/** Gmail labels can't go under the inbox; IMAP, Outlook and JMAP folders can. */
export function canHoldFolders(f: Pick<Folder, "role">, mailbox: Pick<Mailbox, "provider"> | undefined): boolean {
  return f.role === "custom" || (f.role === "inbox" && mailbox?.provider !== "gmail");
}

/** The folder and every folder below it. */
export function subtreeIds(folders: Iterable<Folder>, rootId: ID): Set<ID> {
  const list = [...folders];
  const out = new Set<ID>([rootId]);
  for (let grew = true; grew; ) {
    grew = false;
    for (const f of list) {
      if (!out.has(f.id) && f.parentId && out.has(f.parentId)) {
        out.add(f.id);
        grew = true;
      }
    }
  }
  return out;
}

/**
 * Where `folder` can be moved to inside its mailbox: folders that can hold folders, except
 * itself, its subfolders and the parent it is already in. Hidden folders only when they are
 * shown. `topLevel` says whether "Top level" is a move (it isn't when the folder is already there).
 */
export function moveDestinations(folder: Folder, folders: Iterable<Folder>, mailbox: Pick<Mailbox, "provider"> | undefined, showHidden = false): { topLevel: boolean; parents: Folder[] } {
  const list = [...folders].filter((f) => f.mailboxId === folder.mailboxId);
  const own = subtreeIds(list, folder.id);
  const parents = list
    .filter((f) => !own.has(f.id) && f.id !== folder.parentId && canHoldFolders(f, mailbox) && (showHidden || !f.hidden))
    .sort((a, b) => (a.role === "inbox" ? -1 : b.role === "inbox" ? 1 : a.path.localeCompare(b.path)));
  return { topLevel: !!folder.parentId, parents };
}

/** Can a dragged folder be dropped onto `target` (null: the mailbox itself, the top level)? */
export function canNest(folder: Folder, target: Folder | null, folders: Iterable<Folder>, mailbox: Pick<Mailbox, "provider"> | undefined): boolean {
  if (!isCustom(folder)) return false;
  if (!target) return !!folder.parentId;
  if (target.mailboxId !== folder.mailboxId || target.id === folder.parentId) return false;
  if (!canHoldFolders(target, mailbox)) return false;
  return !subtreeIds(folders, folder.id).has(target.id);
}

/** Is `name` already used next to where the folder would go? (The Hub answers 409 too.) */
export function nameTaken(folders: Iterable<Folder>, mailboxId: ID, parentId: ID | undefined, name: string, except?: ID): boolean {
  const n = name.trim().toLowerCase();
  for (const f of folders) if (f.id !== except && f.mailboxId === mailboxId && (f.parentId ?? undefined) === parentId && f.name.toLowerCase() === n) return true;
  return false;
}

/** What's wrong with a name, or null. Mirrors the Hub's rules. */
export function nameProblem(name: string): string | null {
  const n = name.trim();
  if (!n) return t("Enter a folder name.");
  if (n.length > 200) return t("That name is too long.");
  if (/[/\\]/.test(n)) return t("A folder name can't contain / or \\.");
  return null;
}

/** The question a delete asks: what goes, and what happens to the mail. */
export function deleteQuestion(folder: Folder, folders: Iterable<Folder>, mailbox: Pick<Mailbox, "folderDelete"> | undefined): { title: string; description: string; subfolders: number } {
  const subfolders = subtreeIds(folders, folder.id).size - 1;
  const what = subfolders ? plural(subfolders, "“{name}” and its {n} subfolder are deleted.", "“{name}” and its {n} subfolders are deleted.").replace("{name}", folder.name) : t("“{name}” is deleted.", { name: folder.name });
  const mail = mailbox?.folderDelete === "keep" ? t("Conversations keep their other labels and stay in All Mail.") : t("Its mail moves to the trash.");
  return { title: t("Delete “{name}”?", { name: folder.name }), description: `${what} ${mail}`, subfolders };
}

const NOT_A_TARGET: ReadonlySet<FolderRole> = new Set(["drafts", "sent", "all", "starred"]);

/** Folders a conversation can be moved into (any mailbox): selectable, not Sent/Drafts/All Mail, not hidden. */
export function isMoveTarget(f: Folder): boolean {
  return f.selectable && !NOT_A_TARGET.has(f.role) && !f.hidden;
}

// ───────────────────────────── recent move targets ──

export const RECENTS_KEY = "mc-move-recent";
export const RECENTS_MAX = 5;

/** The newest first, each once, at most `max`. */
export function pushRecent(list: readonly ID[], id: ID, max = RECENTS_MAX): ID[] {
  return [id, ...list.filter((x) => x !== id)].slice(0, max);
}

export function readRecents(): ID[] {
  try {
    const v = JSON.parse(localStorage.getItem(RECENTS_KEY) ?? "[]") as unknown;
    return Array.isArray(v) ? v.filter((x): x is ID => typeof x === "string").slice(0, RECENTS_MAX) : [];
  } catch {
    return [];
  }
}

export function rememberMoveTarget(id: ID): void {
  try {
    localStorage.setItem(RECENTS_KEY, JSON.stringify(pushRecent(readRecents(), id)));
  } catch {
    /* private mode */
  }
}

/** Recent targets that still exist and can be moved to, in order. */
export function recentTargets(recents: readonly ID[], folders: { get(id: ID): Folder | undefined }): Folder[] {
  return recents.map((id) => folders.get(id)).filter((f): f is Folder => !!f && isMoveTarget(f));
}

// ───────────────────────────── sidebar ──

/** A mailbox's folders in the sidebar: system folders by order, then the user's as a tree. Hidden ones only when shown. */
export function sidebarFolders(folders: readonly Folder[], showHidden: boolean): { system: Folder[]; custom: TreeRow[] } {
  const visible = folders.filter((f) => (showHidden || !f.hidden) && f.role !== "inbox");
  return {
    system: visible.filter((f) => f.role !== "custom").sort((a, b) => a.sortOrder - b.sortOrder),
    custom: buildTree(visible.filter((f) => f.role === "custom")),
  };
}

/** The Favorites section: favorite folders of the mailboxes on screen, in mailbox order. */
export function favoriteFolders(folders: Iterable<Folder>, mailboxes: ReadonlyArray<Pick<Mailbox, "id">>, showHidden: boolean): Folder[] {
  const order = new Map(mailboxes.map((m, i) => [m.id, i]));
  return [...folders]
    .filter((f) => f.favorite && order.has(f.mailboxId) && (showHidden || !f.hidden))
    .sort((a, b) => order.get(a.mailboxId)! - order.get(b.mailboxId)! || a.sortOrder - b.sortOrder || a.path.localeCompare(b.path));
}

/**
 * The folder on screen went away (renamed on IMAP, where the id follows the name; moved; or
 * deleted). Where to go: the folder at its new path when a rename is known, else the same path
 * (renamed elsewhere and back), else nothing (the caller goes to the mailbox's inbox).
 */
export function followFolder(gone: Pick<Folder, "mailboxId" | "path">, folders: Iterable<Folder>, rename?: { mailboxId: ID; from: string; to: string } | null): Folder | null {
  let path = gone.path;
  if (rename && rename.mailboxId === gone.mailboxId) {
    if (path === rename.from) path = rename.to;
    else if (path.startsWith(`${rename.from}/`)) path = rename.to + path.slice(rename.from.length);
  }
  for (const f of folders) if (f.mailboxId === gone.mailboxId && f.path === path) return f;
  return null;
}

const ROLE_NAMES: Partial<Record<Folder["role"], string>> = {
  inbox: N_("Inbox"),
  sent: N_("Sent"),
  drafts: N_("Drafts"),
  archive: N_("Archive|folder"),
  trash: N_("Trash"),
  spam: N_("Spam"),
  all: N_("All mail"),
};

/** The app's own name for a standard folder ("Trash" for the provider's "Deleted Items"); its own name for the rest. */
export function folderName(f: Pick<Folder, "role" | "name">): string {
  const role = ROLE_NAMES[f.role];
  return role ? t(role) : f.name;
}

/** The same for a list of targets, where the rest show their whole path. */
export function folderLabel(f: Pick<Folder, "role" | "path" | "name">): string {
  return ROLE_NAMES[f.role] ? folderName(f) : f.path || f.name;
}
