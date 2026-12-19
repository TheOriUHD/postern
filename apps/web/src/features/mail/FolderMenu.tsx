/**
 * Folder management in the sidebar: the folder menu (right-click, the "…" button, Shift+F10),
 * the mailbox menu (new folder, show hidden folders), the name / move / delete dialogs, and the
 * drop targets for conversations and folders. Logic without React is in folderModel.ts.
 */
import type { Folder, ID, Mailbox } from "@postern/protocol";
import { Command } from "cmdk";
import { BellRing, Check, Eye, EyeOff, Folder as FolderIcon, FolderInput, FolderPlus, Inbox, MoreHorizontal, Palette, Pencil, Star, StarOff, Trash2 } from "lucide-react";
import { Dialog as RDialog } from "radix-ui";
import { useEffect, useMemo, useRef, useState, type CSSProperties, type DragEvent, type KeyboardEvent, type ReactNode } from "react";
import { toast } from "sonner";
import { useCollection } from "../../app/hooks";
import { useMC } from "../../app/session";
import { ui, useMailRoute, viewPath, writeLS } from "../../app/ui";
import { useConfirm } from "../../components/confirm";
import { cx, Dialog, Menu, MenuContent, MenuItem, MenuLabel, MenuSep, MenuSub, MenuSubContent, MenuSubTrigger, MenuTrigger, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { N_, t } from "../../lib/i18n";
import { createStore } from "../../lib/store";
import { useThreadActions } from "./actions";
import { canDrag, endDrag, startDrag, useDropTarget, type DragPayload } from "./dnd";
import { refocusMail } from "./focus";
import { canNest, deleteQuestion, FOLDER_COLORS, followFolder, isCustom, moveDestinations, nameProblem, nameTaken } from "./folderModel";
import { wordPrefixScore } from "./searchModel";

const SHOW_HIDDEN_KEY = "mc-show-hidden-folders";

/** Folders whose new mail can notify like the Inbox's (rules and server filters file mail there). */
const NO_FOLDER_NOTIFY: ReadonlyArray<Folder["role"]> = ["inbox", "sent", "drafts", "trash", "spam", "all"];

type FolderDialog = { kind: "create"; mailboxId: ID; parentId?: ID; name?: string; then?: (f: Folder) => void } | { kind: "rename"; folderId: ID } | { kind: "move"; folderId: ID } | null;

export const folderUi = createStore({
  dialog: null as FolderDialog,
  showHidden: (() => {
    try {
      return localStorage.getItem(SHOW_HIDDEN_KEY) === "1";
    } catch {
      return false;
    }
  })(),
  /** The last rename or move: the folder on screen follows it when its id changes (IMAP). */
  renamed: null as { mailboxId: ID; from: string; to: string; at: number } | null,
});

export function setShowHidden(show: boolean): void {
  folderUi.set({ showHidden: show });
  writeLS(SHOW_HIDDEN_KEY, show ? "1" : null);
}

const COLOR_NAMES: Record<(typeof FOLDER_COLORS)[number], string> = {
  "#3b6cf6": N_("Blue"),
  "#e5484d": N_("Red"),
  "#30a46c": N_("Green"),
  "#f5a524": N_("Amber"),
  "#8e4ec6": N_("Purple"),
  "#12a594": N_("Teal"),
  "#d6409f": N_("Pink"),
  "#6e56cf": N_("Violet"),
};

// ───────────────────────────── operations ──

/** Folder changes: sent to the Hub, put in the store at once, and the screen follows along. */
export function useFolderOps() {
  const mc = useMC();
  const route = useMailRoute();
  const routeRef = useRef(route);
  routeRef.current = route;
  return useMemo(() => {
    const prefs = async (f: Folder, patch: { favorite?: boolean; hidden?: boolean; color?: string; notify?: boolean }) => {
      mc.store.upsert("folder", { ...f, ...patch });
      try {
        mc.store.upsert("folder", await mc.api.folders.update(f.id, patch));
      } catch (e) {
        const now = mc.store.get("folder", f.id);
        if (now) mc.store.upsert("folder", { ...now, favorite: f.favorite, hidden: f.hidden, color: f.color, notify: f.notify });
        toast.error(t("Couldn't change the folder. {reason}", { reason: errorText(e) }));
      }
    };
    /** Rename and/or move. IMAP folders come back with a new id: the view follows. */
    const change = async (f: Folder, req: { name?: string; parentId?: ID | null }): Promise<Folder> => {
      const next = await mc.api.folders.rename(f.id, req);
      folderUi.set({ renamed: { mailboxId: f.mailboxId, from: f.path, to: next.path, at: Date.now() } });
      if (next.id !== f.id) mc.store.remove("folder", f.id);
      mc.store.upsert("folder", next);
      const r = routeRef.current;
      if (r.inMail && r.view === `folder:${f.id}` && next.id !== f.id) r.navigate(viewPath(`folder:${next.id}`), { replace: true });
      return next;
    };
    return {
      create: async (mailboxId: ID, name: string, parentId?: ID) => {
        const f = await mc.api.folders.create({ mailboxId, name: name.trim(), ...(parentId ? { parentId } : {}) });
        mc.store.upsert("folder", f);
        return f;
      },
      rename: (f: Folder, name: string) => change(f, { name: name.trim() }),
      move: async (f: Folder, parentId: ID | null) => {
        try {
          const next = await change(f, { parentId });
          const parent = parentId ? mc.store.get("folder", parentId) : null;
          toast(parent ? t("Moved “{name}” into {parent}", { name: f.name, parent: parent.name }) : t("Moved “{name}” to the top level", { name: f.name }));
          return next;
        } catch (e) {
          toast.error(t("Couldn't move the folder. {reason}", { reason: errorText(e) }));
          return null;
        }
      },
      remove: async (f: Folder) => {
        const res = await mc.api.folders.remove(f.id);
        for (const id of res.deletedIds) mc.store.remove("folder", id);
        const r = routeRef.current;
        if (r.inMail && r.view.startsWith("folder:") && res.deletedIds.includes(r.view.slice(7))) r.navigate(viewPath("inbox", { mailbox: f.mailboxId }), { replace: true });
      },
      favorite: (f: Folder, favorite: boolean) => prefs(f, { favorite }),
      hide: (f: Folder, hidden: boolean) => {
        void prefs(f, { hidden });
        if (hidden && !folderUi.get().showHidden)
          toast(t("“{name}” is hidden", { name: f.name }), { action: { label: t("Undo"), onClick: () => void prefs({ ...f, hidden: true }, { hidden: false }) } });
      },
      color: (f: Folder, color: string) => prefs(f, { color }),
      notify: async (f: Folder, notify: boolean) => {
        await prefs(f, { notify });
        if (mc.store.get("folder", f.id)?.notify === notify)
          toast(notify ? t("New mail in {folder} notifies you", { folder: f.name }) : t("No more notifications for {folder}", { folder: f.name }), { id: "folder-notify", duration: 2500 });
      },
    };
  }, [mc]);
}

/**
 * The folder on screen went away (another device renamed or deleted it, or an IMAP rename gave
 * it a new id): go to where it is now, or to its mailbox's inbox.
 */
function useFolderFollower() {
  const route = useMailRoute();
  const folders = useCollection("folder");
  const renamed = folderUi.useStore((s) => s.renamed);
  const seen = useRef<Folder | null>(null);
  const folderId = route.inMail && route.view.startsWith("folder:") ? route.view.slice(7) : null;
  useEffect(() => {
    if (!folderId) {
      seen.current = null;
      return;
    }
    const f = folders.get(folderId);
    if (f) {
      seen.current = f;
      return;
    }
    const gone = seen.current;
    if (!gone || gone.id !== folderId) return; // not loaded yet
    const fresh = renamed && Date.now() - renamed.at < 15_000 ? renamed : null;
    const now = followFolder(gone, folders.values(), fresh);
    if (now) {
      route.navigate(viewPath(`folder:${now.id}`), { replace: true });
      return;
    }
    // A known rename whose new folders haven't arrived yet: wait for them, a little.
    if (fresh && (gone.path === fresh.from || gone.path.startsWith(`${fresh.from}/`))) {
      const timer = setTimeout(() => route.navigate(viewPath("inbox", { mailbox: gone.mailboxId }), { replace: true }), 5000);
      return () => clearTimeout(timer);
    }
    route.navigate(viewPath("inbox", { mailbox: gone.mailboxId }), { replace: true });
  }, [folderId, folders, renamed, route]);
}

// ───────────────────────────── drops ──

export interface Drop {
  accept: (p: DragPayload) => boolean;
  onDrop: (p: DragPayload) => void;
}

/** What dropping conversations (or a folder) on each sidebar entry does. Matches the Mac app. */
export function useMailDrops() {
  const mc = useMC();
  const actions = useThreadActions();
  const ops = useFolderOps();
  return useMemo(() => {
    const ids = (p: DragPayload) => (p.kind === "threads" ? p.ids : []);
    const inMailbox = (threadIds: ID[], mailboxId: ID) => threadIds.every((id) => mc.store.get("thread", id)?.mailboxIds.every((m) => m === mailboxId) ?? false);
    const threads = (run: (threadIds: ID[]) => void): Drop => ({ accept: (p) => p.kind === "threads" && p.ids.length > 0, onDrop: (p) => run(ids(p)) });
    const nestInto = (target: Folder | null, mailbox: Mailbox | undefined) => (p: DragPayload) => {
      if (p.kind !== "folder") return false;
      const f = mc.store.get("folder", p.folderId);
      return !!f && (target ? true : f.mailboxId === mailbox?.id) && canNest(f, target, mc.store.all("folder").values(), mailbox ?? mc.store.get("mailbox", f.mailboxId));
    };
    return {
      /** Built-in lists: Inbox, Starred, Snoozed, Archive, Spam, Trash. */
      view: (view: string): Drop | undefined => {
        switch (view) {
          case "inbox":
            return threads(actions.moveToInbox);
          case "archive":
            return threads(actions.archive);
          case "trash":
            return threads(actions.trash);
          case "spam":
            return threads((x) => actions.spam(x, true));
          case "starred":
            return threads((x) => actions.star(x, true));
          case "snoozed":
            return threads((x) => ui.set({ picker: { kind: "snooze", threadIds: x } }));
          default:
            return undefined;
        }
      },
      /** A folder: conversations move there (trash, spam, archive use their own commands); folders nest. */
      folder: (f: Folder): Drop | undefined => {
        const mailbox = mc.store.get("mailbox", f.mailboxId);
        const takesThreads = f.selectable && !["drafts", "sent", "all", "starred"].includes(f.role);
        if (!takesThreads && !isCustom(f)) return undefined;
        return {
          accept: (p) => (p.kind === "threads" ? takesThreads && p.ids.length > 0 : nestInto(f, mailbox)(p)),
          onDrop: (p) => {
            if (p.kind === "folder") {
              const dragged = mc.store.get("folder", p.folderId);
              if (dragged) void ops.move(dragged, f.id);
              return;
            }
            const x = p.ids;
            const same = inMailbox(x, f.mailboxId);
            if (same && f.role === "trash") actions.trash(x);
            else if (same && f.role === "spam") actions.spam(x, true);
            else if (same && f.role === "archive") actions.archive(x);
            else if (same && f.role === "inbox") actions.moveToInbox(x);
            else actions.move(x, f.id);
          },
        };
      },
      /** The mailbox row is its inbox; a folder dropped there goes to the top level. */
      mailbox: (mb: Mailbox): Drop => ({
        accept: (p) => (p.kind === "threads" ? p.ids.length > 0 : nestInto(null, mb)(p)),
        onDrop: (p) => {
          if (p.kind === "folder") {
            const dragged = mc.store.get("folder", p.folderId);
            if (dragged) void ops.move(dragged, null);
            return;
          }
          if (inMailbox(p.ids, mb.id)) {
            actions.moveToInbox(p.ids);
            return;
          }
          const inbox = [...mc.store.all("folder").values()].find((f) => f.mailboxId === mb.id && f.role === "inbox");
          if (inbox) actions.move(p.ids, inbox.id);
        },
      }),
      tag: (tagId: ID): Drop => threads((x) => actions.tag(x, tagId, true)),
    };
  }, [mc, actions, ops]);
}

/** Drop handlers and the highlight for one sidebar entry. */
export function useDrop(drop: Drop | undefined) {
  return useDropTarget(drop ? drop.accept : null, (p) => drop?.onDrop(p));
}

// ───────────────────────────── menus ──

function ColorMenu({ folder, ops }: { folder: Folder; ops: ReturnType<typeof useFolderOps> }) {
  const current = folder.color ?? "";
  return (
    <MenuSub>
      <MenuSubTrigger icon={<Palette />}>{t("Color")}</MenuSubTrigger>
      <MenuSubContent>
        <MenuItem icon={<span className="dot dot-none" />} right={!current ? <Check size={14} /> : undefined} onSelect={() => void ops.color(folder, "")}>
          {t("No color")}
        </MenuItem>
        {FOLDER_COLORS.map((c) => (
          <MenuItem key={c} icon={<span className="dot" style={{ "--dot": c } as CSSProperties} />} right={current.toLowerCase() === c ? <Check size={14} /> : undefined} onSelect={() => void ops.color(folder, c)}>
            {t(COLOR_NAMES[c])}
          </MenuItem>
        ))}
      </MenuSubContent>
    </MenuSub>
  );
}

function FolderMenuItems({ folder, mailbox, onDelete }: { folder: Folder; mailbox: Mailbox | undefined; onDelete: (f: Folder) => void }) {
  const ops = useFolderOps();
  const showHidden = folderUi.useStore((s) => s.showHidden);
  const custom = isCustom(folder);
  const nests = custom || (folder.role === "inbox" && mailbox?.provider !== "gmail");
  return (
    <>
      <MenuLabel>{folder.path}</MenuLabel>
      {nests && (
        <MenuItem icon={<FolderPlus />} onSelect={() => folderUi.set({ dialog: { kind: "create", mailboxId: folder.mailboxId, parentId: folder.id } })}>
          {t("New subfolder…")}
        </MenuItem>
      )}
      {custom && (
        <>
          <MenuItem icon={<Pencil />} onSelect={() => folderUi.set({ dialog: { kind: "rename", folderId: folder.id } })}>
            {t("Rename…")}
          </MenuItem>
          <MenuItem icon={<FolderInput />} onSelect={() => folderUi.set({ dialog: { kind: "move", folderId: folder.id } })}>
            {t("Move to…")}
          </MenuItem>
        </>
      )}
      {nests && <MenuSep />}
      <MenuItem icon={folder.favorite ? <StarOff /> : <Star />} onSelect={() => void ops.favorite(folder, !folder.favorite)}>
        {folder.favorite ? t("Remove from Favorites") : t("Add to Favorites")}
      </MenuItem>
      <ColorMenu folder={folder} ops={ops} />
      {!NO_FOLDER_NOTIFY.includes(folder.role) && folder.selectable && (
        <MenuItem icon={<BellRing />} right={folder.notify ? <Check size={14} aria-hidden /> : undefined} onSelect={() => void ops.notify(folder, !folder.notify)}>
          {t("Notify about new mail")}
        </MenuItem>
      )}
      <MenuItem icon={folder.hidden ? <Eye /> : <EyeOff />} onSelect={() => ops.hide(folder, !folder.hidden)}>
        {folder.hidden ? t("Show in sidebar") : t("Hide from sidebar")}
      </MenuItem>
      <MenuItem icon={showHidden ? <EyeOff /> : <Eye />} onSelect={() => setShowHidden(!showHidden)}>
        {showHidden ? t("Don't show hidden folders") : t("Show hidden folders")}
      </MenuItem>
      {custom && (
        <>
          <MenuSep />
          <MenuItem icon={<Trash2 />} danger onSelect={() => onDelete(folder)}>
            {t("Delete folder…")}
          </MenuItem>
        </>
      )}
    </>
  );
}

/** Shift+F10 and the context-menu key open the menu, like a right-click. */
const isMenuKey = (e: KeyboardEvent) => e.key === "ContextMenu" || (e.shiftKey && e.key === "F10");

/** A menu that opens from the "…" button, a right-click or the keyboard on the row it belongs to. */
function RowMenu({ label, children, open, setOpen }: { label: string; children: ReactNode; open: boolean; setOpen: (o: boolean) => void }) {
  return (
    <Menu open={open} onOpenChange={setOpen} modal={false}>
      <MenuTrigger asChild>
        <button type="button" className={cx("nav-more no-drag", open && "is-open")} aria-label={label} title={label}>
          <MoreHorizontal aria-hidden />
        </button>
      </MenuTrigger>
      <MenuContent align="start" side="right">
        {children}
      </MenuContent>
    </Menu>
  );
}

/**
 * A folder entry in the sidebar: the link (children), its menu, and drag and drop. Custom
 * folders can be dragged onto other folders; conversations can be dropped on it.
 */
export function FolderRow({ folder, children, drop }: { folder: Folder; children: ReactNode; drop: Drop | undefined }) {
  const mailboxes = useCollection("mailbox");
  const mailbox = mailboxes.get(folder.mailboxId);
  const [open, setOpen] = useState(false);
  const { over, handlers } = useDrop(drop);
  const [confirm, confirmDialog] = useConfirm();
  const ops = useFolderOps();
  const mc = useMC();
  const askDelete = (f: Folder) => {
    const q = deleteQuestion(f, mc.store.all("folder").values(), mailbox);
    confirm({ title: q.title, description: q.description, confirmLabel: t("Delete folder"), run: () => ops.remove(f), done: t("Deleted “{name}”", { name: f.name }) });
  };
  const draggable = canDrag && isCustom(folder);
  return (
    <div
      className={cx("nav-row", over && "is-drop-target", folder.hidden && "is-hidden-folder")}
      onContextMenu={(e) => {
        e.preventDefault();
        setOpen(true);
      }}
      onKeyDown={(e) => {
        if (!isMenuKey(e)) return;
        e.preventDefault();
        setOpen(true);
      }}
      draggable={draggable || undefined}
      onDragStart={draggable ? (e: DragEvent) => startDrag(e, { kind: "folder", folderId: folder.id }, folder.name) : undefined}
      onDragEnd={draggable ? endDrag : undefined}
      {...handlers}
    >
      {children}
      <RowMenu label={t("Actions for {name}", { name: folder.name })} open={open} setOpen={setOpen}>
        <FolderMenuItems folder={folder} mailbox={mailbox} onDelete={askDelete} />
      </RowMenu>
      {confirmDialog}
    </div>
  );
}

/** The mailbox row: its menu (new folder, hidden folders) and drops (its inbox; a folder to the top level). */
export function MailboxRow({ mailbox, children, drop }: { mailbox: Mailbox; children: ReactNode; drop: Drop | undefined }) {
  const [open, setOpen] = useState(false);
  const { over, handlers } = useDrop(drop);
  const showHidden = folderUi.useStore((s) => s.showHidden);
  const folders = useCollection("folder");
  const hiddenCount = useMemo(() => [...folders.values()].filter((f) => f.mailboxId === mailbox.id && f.hidden && f.role !== "inbox").length, [folders, mailbox.id]);
  const inbox = useMemo(() => [...folders.values()].find((f) => f.mailboxId === mailbox.id && f.role === "inbox"), [folders, mailbox.id]);
  const ops = useFolderOps();
  return (
    <div
      className={cx("mb-head", over && "is-drop-target")}
      onContextMenu={(e) => {
        e.preventDefault();
        setOpen(true);
      }}
      onKeyDown={(e) => {
        if (!isMenuKey(e)) return;
        e.preventDefault();
        setOpen(true);
      }}
      {...handlers}
    >
      {children}
      <RowMenu label={t("Actions for {name}", { name: mailbox.email })} open={open} setOpen={setOpen}>
        <MenuLabel>{mailbox.email}</MenuLabel>
        <MenuItem icon={<FolderPlus />} onSelect={() => folderUi.set({ dialog: { kind: "create", mailboxId: mailbox.id } })}>
          {t("New folder…")}
        </MenuItem>
        {inbox && mailbox.provider !== "gmail" && (
          <MenuItem icon={<Inbox />} onSelect={() => folderUi.set({ dialog: { kind: "create", mailboxId: mailbox.id, parentId: inbox.id } })}>
            {t("New folder in Inbox…")}
          </MenuItem>
        )}
        {inbox && (
          <MenuItem icon={inbox.favorite ? <StarOff /> : <Star />} onSelect={() => void ops.favorite(inbox, !inbox.favorite)}>
            {inbox.favorite ? t("Remove Inbox from Favorites") : t("Add Inbox to Favorites")}
          </MenuItem>
        )}
        <MenuSep />
        <MenuItem icon={showHidden ? <EyeOff /> : <Eye />} onSelect={() => setShowHidden(!showHidden)} right={hiddenCount ? String(hiddenCount) : undefined}>
          {showHidden ? t("Don't show hidden folders") : t("Show hidden folders")}
        </MenuItem>
      </RowMenu>
    </div>
  );
}

// ───────────────────────────── dialogs ──

function NameDialog({ dialog, onClose }: { dialog: Extract<FolderDialog, { kind: "create" } | { kind: "rename" }>; onClose: () => void }) {
  const mc = useMC();
  const ops = useFolderOps();
  const folders = useCollection("folder");
  const editing = dialog.kind === "rename" ? folders.get(dialog.folderId) : undefined;
  const mailboxId = editing?.mailboxId ?? (dialog.kind === "create" ? dialog.mailboxId : "");
  const parentId = editing ? editing.parentId : dialog.kind === "create" ? dialog.parentId : undefined;
  const parent = parentId ? folders.get(parentId) : undefined;
  const mailbox = mc.store.get("mailbox", mailboxId);
  const [name, setName] = useState(() => (editing ? editing.name : dialog.kind === "create" ? (dialog.name ?? "") : ""));
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    if (busy) return;
    const problem = nameProblem(name) ?? (nameTaken(folders.values(), mailboxId, parentId, name, editing?.id) ? t("There's already a folder with that name here.") : null);
    if (problem) {
      setErr(problem);
      return;
    }
    if (editing && name.trim() === editing.name) {
      onClose();
      return;
    }
    setBusy(true);
    try {
      if (editing) {
        await ops.rename(editing, name);
        toast(t("Renamed to “{name}”", { name: name.trim() }));
      } else {
        const f = await ops.create(mailboxId, name, parentId);
        if (dialog.kind === "create" && dialog.then) dialog.then(f);
        else toast(t("Created “{name}”", { name: f.name }));
      }
      onClose();
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  const where = parent ? t("Inside {folder} in {mailbox}.", { folder: parent.path, mailbox: mailbox?.email ?? "" }) : t("At the top level of {mailbox}.", { mailbox: mailbox?.email ?? "" });
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={editing ? t("Rename folder") : parent ? t("New subfolder") : t("New folder")}
      description={editing ? undefined : where}
      outsideClose={false}
      onSubmit={() => void submit()}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || !name.trim()}>
            {busy ? <Spinner size={12} /> : null} {editing ? t("Rename") : t("Create folder")}
          </button>
        </>
      }
    >
      <div className="field">
        <label htmlFor="folder-name">{t("Name")}</label>
        <input
          id="folder-name"
          className="input"
          value={name}
          autoFocus
          onFocus={(e) => e.currentTarget.select()}
          maxLength={200}
          spellCheck={false}
          aria-invalid={err ? true : undefined}
          aria-describedby={err ? "folder-name-err" : undefined}
          onChange={(e) => {
            setName(e.target.value);
            setErr(null);
          }}
        />
        {err && (
          <p className="error-text" id="folder-name-err" role="alert">
            {err}
          </p>
        )}
      </div>
    </Dialog>
  );
}

function MoveFolderDialog({ folderId, onClose }: { folderId: ID; onClose: () => void }) {
  const folders = useCollection("folder");
  const mailboxes = useCollection("mailbox");
  const ops = useFolderOps();
  const showHidden = folderUi.useStore((s) => s.showHidden);
  const folder = folders.get(folderId);
  const mailbox = folder ? mailboxes.get(folder.mailboxId) : undefined;
  const dest = useMemo(() => (folder ? moveDestinations(folder, folders.values(), mailbox, showHidden) : { topLevel: false, parents: [] }), [folder, folders, mailbox, showHidden]);
  if (!folder) return null;
  const pick = (parentId: ID | null) => {
    onClose();
    void ops.move(folder, parentId);
  };
  return (
    <RDialog.Root open onOpenChange={(o) => !o && onClose()}>
      <RDialog.Portal>
        <RDialog.Overlay className="dialog-overlay picker-overlay" />
        <RDialog.Content className="picker" aria-describedby={undefined} onCloseAutoFocus={() => refocusMail()}>
          <RDialog.Title className="sr-only">{t("Move “{name}” to…", { name: folder.name })}</RDialog.Title>
          <Command className="cmdk" label={t("Move “{name}” to…", { name: folder.name })} loop filter={wordPrefixScore}>
            <Command.Input className="cmdk-input" placeholder={t("Move “{name}” to…", { name: folder.name })} autoFocus />
            <Command.List className="cmdk-list">
              <Command.Empty className="cmdk-empty">{t("No folder with that name")}</Command.Empty>
              <Command.Group heading={mailbox?.email} className="cmdk-group">
                {dest.topLevel && (
                  <Command.Item value={t("Top level")} className="cmdk-item" onSelect={() => pick(null)}>
                    <FolderIcon className="cmdk-icon" />
                    <span>{t("Top level")}</span>
                  </Command.Item>
                )}
                {dest.parents.map((p) => (
                  <Command.Item key={p.id} value={p.path} className="cmdk-item" onSelect={() => pick(p.id)}>
                    {p.role === "inbox" ? <Inbox className="cmdk-icon" /> : <FolderIcon className="cmdk-icon" style={p.color ? { color: p.color } : undefined} />}
                    <span>{p.path}</span>
                  </Command.Item>
                ))}
              </Command.Group>
            </Command.List>
          </Command>
        </RDialog.Content>
      </RDialog.Portal>
    </RDialog.Root>
  );
}

/** The folder dialogs and the follower, mounted once next to the pickers. */
export function FolderDialogs() {
  useFolderFollower();
  const dialog = folderUi.useStore((s) => s.dialog);
  const close = () => folderUi.set({ dialog: null });
  if (!dialog) return null;
  if (dialog.kind === "move") return <MoveFolderDialog folderId={dialog.folderId} onClose={close} />;
  return <NameDialog key={dialog.kind === "rename" ? dialog.folderId : `${dialog.mailboxId}:${dialog.parentId ?? ""}`} dialog={dialog} onClose={close} />;
}
