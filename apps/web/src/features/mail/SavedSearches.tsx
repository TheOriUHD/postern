import type { Split } from "@postern/protocol";
import { Bookmark, BookmarkPlus, Inbox, MoreHorizontal, Paperclip, Pencil, Search, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";
import { toast } from "sonner";
import { useHasCapability, useSingleton, useSorted } from "../../app/hooks";
import { useMC } from "../../app/session";
import { ui, useMailRoute, viewPath } from "../../app/ui";
import { useConfirm } from "../../components/confirm";
import { cx, Dialog, IconButton, Menu, MenuContent, MenuItem, MenuSep, MenuTrigger, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { formatCount, plural, t } from "../../lib/i18n";

/** Splits shown in the sidebar as saved searches, in their order. */
export function savedSearchesOf(splits: readonly Split[]): Split[] {
  return splits.filter((s) => s.placement === "sidebar" && !s.builtin).sort((a, b) => a.sortOrder - b.sortOrder || a.name.localeCompare(b.name));
}

/** Splits that are inbox tabs (everything but the saved searches). */
export function inboxSplitsOf<T extends Pick<Split, "placement">>(splits: readonly T[]): T[] {
  return splits.filter((s) => s.placement !== "sidebar");
}

const closeDrawer = () => ui.set({ sidebarOpen: false });

type DialogMode = { kind: "create"; query: string } | { kind: "rename"; split: Split } | { kind: "query"; split: Split };

/** Name a new saved search, rename one, or change its query. */
export function SavedSearchDialog({ mode, onClose }: { mode: DialogMode | null; onClose: () => void }) {
  const mc = useMC();
  const route = useMailRoute();
  const splits = useSorted("split");
  const [name, setName] = useState("");
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [shownFor, setShownFor] = useState<DialogMode | null>(null);
  if (mode !== shownFor) {
    setShownFor(mode);
    setErr(null);
    setBusy(false);
    if (mode?.kind === "create") {
      setName("");
      setQuery(mode.query);
    } else if (mode) {
      setName(mode.split.name);
      setQuery(mode.split.query ?? "");
    }
  }
  const submit = async () => {
    if (!mode || busy) return;
    const n = name.trim();
    const q = query.trim();
    if (!n) return setErr(t("Give it a name."));
    if (!q) return setErr(t("The search can't be empty."));
    setBusy(true);
    try {
      if (mode.kind === "create") {
        const order = Math.max(0, ...splits.map((s) => s.sortOrder + 1));
        const created = await mc.api.splits.create({ name: n, query: q, enabled: true, sortOrder: order, placement: "sidebar" });
        mc.store.upsert("split", created);
        toast(t("Saved “{name}” in the sidebar.", { name: created.name }), { action: { label: t("Open"), onClick: () => route.goView(`saved:${created.id}`) } });
      } else {
        const next = await mc.api.splits.update(mode.split.id, mode.kind === "rename" ? { name: n } : { query: q });
        mc.store.upsert("split", next);
      }
      onClose();
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  const title = mode?.kind === "create" ? t("Save search") : mode?.kind === "rename" ? t("Rename saved search") : t("Edit search");
  return (
    <Dialog
      open={!!mode}
      onOpenChange={(o) => !o && !busy && onClose()}
      outsideClose={false}
      onSubmit={() => void submit()}
      title={title}
      description={mode?.kind === "create" ? t("It shows in the sidebar with its unread count, on every device.") : undefined}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? <Spinner size={12} /> : null} {mode?.kind === "create" ? t("Save") : t("Save changes")}
          </button>
        </>
      }
    >
      {mode?.kind !== "query" && (
        <div className="field">
          <label htmlFor="ss-name">{t("Name")}</label>
          <input id="ss-name" className="input" value={name} autoFocus maxLength={80} placeholder={t("e.g. Invoices")} onChange={(e) => (setName(e.target.value), setErr(null))} />
        </div>
      )}
      {mode?.kind !== "rename" && (
        <div className="field">
          <label htmlFor="ss-query">{t("Search")}</label>
          <input id="ss-query" className="input mono" value={query} autoFocus={mode?.kind === "query"} spellCheck={false} onChange={(e) => (setQuery(e.target.value), setErr(null))} />
          <span className="hint">{t("Uses the same words and operators as the search box, like from:, has:pdf or is:unread.")}</span>
        </div>
      )}
      {err && (
        <p className="error-text" role="alert">
          {err}
        </p>
      )}
    </Dialog>
  );
}

/** "Save search" next to the search results' title (capability "savedSearches"). */
export function SaveSearchButton({ query }: { query: string }) {
  const available = useHasCapability("savedSearches");
  const [mode, setMode] = useState<DialogMode | null>(null);
  if (!available || !query.trim()) return null;
  return (
    <>
      <IconButton size="sm" label={t("Save search")} onClick={() => setMode({ kind: "create", query })}>
        <BookmarkPlus />
      </IconButton>
      <SavedSearchDialog mode={mode} onClose={() => setMode(null)} />
    </>
  );
}

function SavedRow({ s, active, unread, onEdit, onDelete, onToInbox }: { s: Split; active: boolean; unread: number; onEdit: (m: DialogMode) => void; onDelete: () => void; onToInbox: () => void }) {
  const [menu, setMenu] = useState(false);
  return (
    <div
      className={cx("saved-row", (active || menu) && "is-active-row")}
      onContextMenu={(e) => {
        e.preventDefault();
        setMenu(true);
      }}
    >
      <Link to={viewPath(`saved:${s.id}`)} className={cx("nav-item no-drag", active && "is-active")} aria-current={active ? "page" : undefined} onClick={closeDrawer} title={s.query}>
        <span className="nav-icon">
          <Bookmark />
        </span>
        <span className="nav-label">{s.name}</span>
        {unread > 0 && (
          <span className="nav-count tabular is-unread" aria-label={plural(unread, "{n} unread", "{n} unread")}>
            {formatCount(unread)}
          </span>
        )}
      </Link>
      <Menu open={menu} onOpenChange={setMenu}>
        <MenuTrigger asChild>
          <button type="button" className="saved-more no-drag" aria-label={t("Options for {name}", { name: s.name })}>
            <MoreHorizontal aria-hidden />
          </button>
        </MenuTrigger>
        <MenuContent align="start" side="right">
          <MenuItem icon={<Pencil />} onSelect={() => onEdit({ kind: "rename", split: s })}>
            {t("Rename…")}
          </MenuItem>
          <MenuItem icon={<Search />} onSelect={() => onEdit({ kind: "query", split: s })}>
            {t("Edit search…")}
          </MenuItem>
          <MenuItem icon={<Inbox />} onSelect={onToInbox}>
            {t("Show in Inbox as a tab")}
          </MenuItem>
          <MenuSep />
          <MenuItem icon={<Trash2 />} danger onSelect={onDelete}>
            {t("Delete")}
          </MenuItem>
        </MenuContent>
      </Menu>
    </div>
  );
}

/** The sidebar's "Saved searches" section: smart folders with their unread counts. */
export function SavedSearchesSection() {
  const mc = useMC();
  const route = useMailRoute();
  const available = useHasCapability("savedSearches");
  const splits = useSorted("split");
  const counts = useSingleton("counts");
  const settings = useSingleton("settings");
  const saved = useMemo(() => savedSearchesOf(splits), [splits]);
  const [mode, setMode] = useState<DialogMode | null>(null);
  const [confirm, confirmDialog] = useConfirm();
  if (!available || !saved.length) return null;
  const toInbox = async (s: Split) => {
    try {
      const next = await mc.api.splits.update(s.id, { placement: "inbox", enabled: true });
      mc.store.upsert("split", next);
      if (route.view === `saved:${s.id}`) route.goView("inbox", { split: s.id });
      toast(settings?.splitInbox ? t("“{name}” is now a tab in your Inbox.", { name: s.name }) : t("“{name}” is now a tab in your Inbox. Turn on Split inbox in Settings to see it.", { name: s.name }));
    } catch (e) {
      toast.error(t("Couldn't move it. {reason}", { reason: errorText(e) }));
    }
  };
  const remove = (s: Split) =>
    confirm({
      title: t("Delete “{name}”?", { name: s.name }),
      description: t("Only the saved search goes. The mail it finds stays where it is."),
      confirmLabel: t("Delete"),
      run: async () => {
        await mc.api.splits.remove(s.id);
        mc.store.remove("split", s.id);
        if (route.view === `saved:${s.id}`) route.goView("inbox");
      },
    });
  return (
    <div className="nav-group">
      <div className="nav-heading">{t("Saved searches")}</div>
      {saved.map((s) => (
        <SavedRow key={s.id} s={s} active={route.view === `saved:${s.id}`} unread={counts?.splits[s.id]?.unread ?? 0} onEdit={setMode} onDelete={() => remove(s)} onToInbox={() => void toInbox(s)} />
      ))}
      <SavedSearchDialog mode={mode} onClose={() => setMode(null)} />
      {confirmDialog}
    </div>
  );
}

/** "Attachments" in the sidebar: every file across all mailboxes (capability "attachmentList"). */
export function AttachmentsNavItem() {
  const route = useMailRoute();
  const available = useHasCapability("attachmentList");
  if (!available) return null;
  const active = route.view === "attachments";
  return (
    <Link to={viewPath("attachments")} className={cx("nav-item no-drag", active && "is-active")} aria-current={active ? "page" : undefined} onClick={closeDrawer}>
      <span className="nav-icon">
        <Paperclip />
      </span>
      <span className="nav-label">{t("Attachments")}</span>
    </Link>
  );
}
