import { dateBucket, listedIn, localeWeekStart, shallowEqual, threadSortKey, type ListState } from "@postern/core";
import type { Counts, ID, ListColumn, ListOrder, ListSort, Mailbox, QuickFilter, ThreadListQuery } from "@postern/protocol";
import { useVirtualizer } from "@tanstack/react-virtual";
import { AlarmClock, Archive, ArrowDownUp, AtSign, Check, CheckCheck, ChevronDown, CircleAlert, FolderInput, Inbox, ListChecks, ListFilter, Lock, Mail, MailOpen, Menu as MenuIcon, MoreHorizontal, RefreshCw, ScanLine, ShieldAlert, Square, SquarePen, Star, Tag as TagIcon, Trash2, X } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type MouseEvent } from "react";
import { toast } from "sonner";
import { useCollection, useConnection, useDateFormat, useHasCapability, useListIds, useListSelect, useMyEmails, useSettings, useShortcutKeys, useSingleton, useStableQuery } from "../../app/hooks";
import { useMC } from "../../app/session";
import { clearSelection, setSidebarCollapsed, toggleQuickFilter, ui, useMailRoute, type AnyView } from "../../app/ui";
import { NudgesSection } from "./Nudges";
import { cx, IconButton, Keys, Menu, MenuChips, MenuContent, MenuItem, MenuLabel, MenuSep, MenuTrigger, Spinner } from "../../components/ui";
import { useConfirm } from "../../components/confirm";
import { useUpdateSettings } from "../settings/common";
import { errorText } from "../../lib/errors";
import { formatCount, getLocale, N_, plural, t } from "../../lib/i18n";
import { openCompose } from "../compose/store";
import { useMarkAllRead, useThreadActions } from "./actions";
import { EmptyView } from "./EmptyView";
import { folderName } from "./folderModel";
import { ColorSubmenu } from "./colorMenu";
import { dueLabel, FLAG_COLOR_NAMES, FlagSubmenu } from "./flagMenu";
import { ColumnHeader } from "./ColumnHeader";
import { behindSubject, fitWidths, gridTemplate, isPhone, loadWidths, normalizeColumns, saveWidths, shownColumns } from "./columns";
import { keptSelection, anchoredScrollTop, buildItems, emptyKind, extendSelection, HEADER_HEIGHT, TABLE_HEAD_HEIGHT, TABLE_ROW_HEIGHT, TABLE_SECTION_HEIGHT, itemIndexOf, pinnedPrefix, revealTarget, rowHeight, rowPositions, rowRange, setSize, toggleSelection, viewTotal, withSearchSections, type ListItem, type ScrollAnchor } from "./listModel";
import { openRow, openRowKey, rowSummary } from "./rows";
import { useRowMenu } from "./RowMenu";
import { inboxSplitsOf, SaveSearchButton } from "./SavedSearches";
import { SearchBar } from "./SearchBar";
import { SearchChips } from "./SearchChips";
import { hasScope, resultCount, searchTerms, unscopedQuery } from "./searchModel";
import { filterArchivedSearchRows, ServerSearchFooter, useArchivedSearchRows, useServerSearch, useTopResults } from "./SearchResults";
import { outboxSummary } from "./sidebarModel";
import { ThreadRow, type RowContext } from "./ThreadRow";
import { OutOfOfficeBanner } from "../settings/OutOfOffice";

export function viewTitle(view: AnyView, folders: ReturnType<typeof useCollection<"folder">>, tags: ReturnType<typeof useCollection<"tag">>, q?: string): string {
  if (view.startsWith("folder:")) {
    const folder = folders.get(view.slice(7));
    return folder ? folderName(folder) : t("Folder");
  }
  if (view.startsWith("tag:")) return tags.get(view.slice(4))?.name ?? t("Tag");
  const names: Record<string, string> = {
    inbox: t("Inbox"),
    starred: t("Starred"),
    snoozed: t("Snoozed"),
    followups: t("Follow-ups"),
    screener: t("Screener"),
    sent: t("Sent"),
    all: t("All mail"),
    archive: t("Archive|folder"),
    spam: t("Spam"),
    trash: t("Trash"),
    drafts: t("Drafts"),
    scheduled: t("Scheduled"),
    attachments: t("Attachments"),
    search: q ? `“${q}”` : t("Search"),
  };
  return names[view] ?? view;
}

/** "Top results" show above a search's list only when it holds more conversations than this. */
const TOP_MIN_LIST = 5;

/** "Select all" loads at most this many more pages before it selects (a page is ~100 conversations). */
const SELECT_ALL_MAX_PAGES = 100;

/** What the list screen needs to know about its list, besides the rows. Re-renders only when one of these changes. */
interface ListMeta {
  loaded: boolean;
  /** The first load failed and nothing is shown. */
  error: ListState["error"] | null;
  loadingMore: boolean;
  loadMoreError: ListState["loadMoreError"] | null;
  refreshing: boolean;
  refreshError: ListState["refreshError"] | null;
  /** Every row of the view is loaded. */
  complete: boolean;
}

const listMeta = (s: ListState): ListMeta => ({
  loaded: s.loaded,
  error: s.status === "error" && !s.ids.length ? (s.error ?? null) : null,
  loadingMore: s.loadingMore,
  loadMoreError: s.loadMoreError ?? null,
  refreshing: s.refreshing,
  refreshError: s.refreshError ?? null,
  complete: s.loaded && !s.nextCursor,
});

/** A spinner that only shows when the work takes longer than a moment, so quick background refreshes don't flicker. */
function useDelayed(on: boolean, ms = 300): boolean {
  const [shown, setShown] = useState(false);
  useEffect(() => {
    if (!on) {
      setShown(false);
      return;
    }
    const timer = setTimeout(() => setShown(true), ms);
    return () => clearTimeout(timer);
  }, [on, ms]);
  return shown;
}

/**
 * Short legend names that still tell mailboxes apart: the domain when it is unique, otherwise the
 * part before the @, and the provider too when the same address is connected twice.
 */
export function spectrumNames(mailboxes: Pick<Mailbox, "id" | "email" | "providerLabel">[]): Map<ID, string> {
  const count = (keys: string[]) => keys.reduce((m, k) => m.set(k, (m.get(k) ?? 0) + 1), new Map<string, number>());
  const lower = mailboxes.map((m) => m.email.toLowerCase());
  // Count distinct addresses: one address connected twice still has a unique name.
  const distinct = [...new Set(lower)];
  const domains = count(distinct.map((e) => e.split("@")[1] ?? e));
  const locals = count(distinct.map((e) => e.split("@")[0] ?? e));
  const emails = count(lower);
  const out = new Map<ID, string>();
  mailboxes.forEach((m, i) => {
    const e = lower[i]!;
    const [local = m.email, domain = m.email] = m.email.split("@");
    let name = domains.get(e.split("@")[1] ?? e) === 1 ? domain : locals.get(e.split("@")[0] ?? e) === 1 ? local : m.email;
    if ((emails.get(e) ?? 0) > 1) name = `${name} · ${m.providerLabel}`;
    out.set(m.id, name);
  });
  return out;
}

/**
 * The counts behind the section tabs. The synced ones cover every account (of the Space on
 * screen), so a list narrowed to one account or a few asks the Hub for its own.
 */
function useListCounts(counts: Counts | null, space?: ID | null, mailbox?: string): Counts | null {
  const mc = useMC();
  const [narrow, setNarrow] = useState<{ key: string; counts: Counts } | null>(null);
  const key = mailbox ? `${space ?? ""}|${mailbox}` : null;
  useEffect(() => {
    if (!key) return;
    let stale = false;
    mc.api.counts({ space: space ?? undefined, mailbox }).then(
      (c) => {
        if (!stale) setNarrow({ key, counts: c });
      },
      () => undefined,
    );
    return () => {
      stale = true;
    };
    // `counts` changes whenever the synced ones do: ask again then.
  }, [mc, key, space, mailbox, counts]);
  if (!key) return counts;
  return narrow?.key === key ? narrow.counts : null;
}

/**
 * Inbox sections. They filter the list rather than switch panels, so they are toggle buttons, not
 * tabs. When they don't fit, the row scrolls sideways: the cut edge fades, and the active one is
 * kept in view.
 */
function SplitTabs({ counts, split, onPick }: { counts: Counts | null; split?: string; onPick: (s: string | null) => void }) {
  const splits = useCollection("split");
  // Saved searches (placement "sidebar") live in the sidebar, never as an inbox tab.
  const enabled = useMemo(() => inboxSplitsOf([...splits.values()]).filter((s) => s.enabled).sort((a, b) => a.sortOrder - b.sortOrder), [splits]);
  const ref = useRef<HTMLDivElement>(null);
  const [edges, setEdges] = useState({ start: false, end: false });

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const update = () => {
      const start = el.scrollLeft > 1;
      const end = el.scrollLeft + el.clientWidth < el.scrollWidth - 1;
      setEdges((e) => (e.start === start && e.end === end ? e : { start, end }));
    };
    update();
    el.addEventListener("scroll", update, { passive: true });
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => {
      el.removeEventListener("scroll", update);
      ro.disconnect();
    };
  }, [enabled.length]);

  // Keep the active section in view (picked from the keyboard or a link while scrolled away).
  useEffect(() => {
    const active = ref.current?.querySelector<HTMLElement>(".split-tab.is-active");
    active?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [split]);

  if (!enabled.length) return null;
  return (
    <div ref={ref} className={cx("split-tabs", edges.start && "fade-start", edges.end && "fade-end")} role="group" aria-label={t("Inbox sections")}>
      <button type="button" aria-pressed={!split} className={cx("split-tab", !split && "is-active")} onClick={() => onPick(null)}>
        {t("Everything")}
      </button>
      {enabled.map((s) => {
        const n = counts?.splits[s.id]?.unread ?? 0;
        return (
          <button key={s.id} type="button" aria-pressed={split === s.id} className={cx("split-tab", split === s.id && "is-active")} onClick={() => onPick(s.id)}>
            {t(s.name)}
            {n > 0 && (
              <span className="split-n tabular" aria-label={t("{n} unread", { n: formatCount(n) })}>
                {formatCount(n)}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}

function BulkBar({ ids, view, loaded, complete }: { ids: ID[]; view: string; loaded: readonly ID[]; complete: boolean }) {
  const actions = useThreadActions();
  const mc = useMC();
  const [confirm, confirmDialog] = useConfirm();
  const kArchive = useShortcutKeys("thread.archive");
  const kTrash = useShortcutKeys("thread.trash");
  const kSnooze = useShortcutKeys("thread.snooze");
  const kMove = useShortcutKeys("thread.move");
  const kTag = useShortcutKeys("thread.tag");
  const kStar = useShortcutKeys("thread.star");
  const kSpam = useShortcutKeys("thread.spam");
  const canArchive = view !== "search" || ids.some((id) => rowSummary(mc.store, id)?.inInbox);
  const allUnread = ids.every((id) => (rowSummary(mc.store, id)?.unreadCount ?? 0) > 0);
  // The same rule as actions.star: all starred means the item takes the stars off.
  const allStarred = ids.length > 0 && ids.every((id) => rowSummary(mc.store, id)?.flagged);
  const inTrashOrSpam = view === "trash" || view === "spam";
  // Message rows (conversations off): "Delete forever" would take whole conversations, so it isn't offered.
  const messages = ids.some((id) => !!mc.store.get("messageRow", id));
  const all = ids.length >= loaded.length;
  return (
    <div className="bulk-bar" role="toolbar" aria-label={t("Selected conversations")}>
      {/* Actions on the left; the count and the X on the right, where the select button was. */}
      {inTrashOrSpam || !canArchive ? (
        <IconButton label={t("Move to Inbox")} onClick={() => actions.moveToInbox(ids)}>
          <Inbox />
        </IconButton>
      ) : (
        <IconButton label={t("Archive")} keys={kArchive} onClick={() => actions.archive(ids)}>
          <Archive />
        </IconButton>
      )}
      {inTrashOrSpam && !messages ? (
        <IconButton
          label={t("Delete forever")}
          onClick={() =>
            confirm({
              title: plural(ids.length, "Delete {n} conversation forever?", "Delete {n} conversations forever?"),
              description: t("They are removed from your mail provider too. This can't be undone."),
              confirmLabel: t("Delete forever"),
              run: () => actions.deleteForever(ids),
            })
          }
        >
          <Trash2 />
        </IconButton>
      ) : (
        <IconButton label={t("Move to Trash")} keys={kTrash} onClick={() => actions.trash(ids)}>
          <Trash2 />
        </IconButton>
      )}
      <IconButton label={allUnread ? t("Mark as read") : t("Mark as unread")} onClick={() => actions.markRead(ids, allUnread)}>
        {allUnread ? <MailOpen /> : <Mail />}
      </IconButton>
      <IconButton label={t("Snooze")} keys={kSnooze} onClick={() => ui.set({ picker: { kind: "snooze", threadIds: ids } })}>
        <AlarmClock />
      </IconButton>
      <Menu>
        <MenuTrigger asChild>
          <IconButton label={t("More actions")}>
            <MoreHorizontal />
          </IconButton>
        </MenuTrigger>
        <MenuContent align="end">
          <MenuItem icon={<Star />} right={kStar ? <ShortcutHint keys={kStar} /> : undefined} onSelect={() => actions.star(ids)}>
            {allStarred ? t("Unstar") : t("Star")}
          </MenuItem>
          <FlagSubmenu ids={ids} actions={actions} />
          <ColorSubmenu ids={ids} actions={actions} />
          <MenuItem icon={<FolderInput />} right={kMove ? <ShortcutHint keys={kMove} /> : undefined} onSelect={() => ui.set({ picker: { kind: "move", threadIds: ids } })}>
            {t("Move to folder…")}
          </MenuItem>
          <MenuItem icon={<TagIcon />} right={kTag ? <ShortcutHint keys={kTag} /> : undefined} onSelect={() => ui.set({ picker: { kind: "tag", threadIds: ids } })}>
            {t("Tag…")}
          </MenuItem>
          <MenuSep />
          {view === "spam" ? (
            <MenuItem icon={<Inbox />} onSelect={() => actions.spam(ids, false)}>
              {t("Not spam")}
            </MenuItem>
          ) : (
            <MenuItem icon={<ShieldAlert />} right={kSpam ? <ShortcutHint keys={kSpam} /> : undefined} onSelect={() => actions.spam(ids, true)}>
              {t("Report spam")}
            </MenuItem>
          )}
        </MenuContent>
      </Menu>
      <span className="grow" />
      {!all && (
        <button
          type="button"
          className="link-btn bulk-all"
          aria-label={complete ? t("Select all {n}", { n: formatCount(loaded.length) }) : t("Select all {n} loaded", { n: formatCount(loaded.length) })}
          onClick={() => ui.set({ selection: new Set(loaded) })}
        >
          {t("All {n}", { n: formatCount(loaded.length) })}
        </button>
      )}
      <span className="bulk-count tabular" aria-live="polite">
        {plural(ids.length, "{n} selected", "{n} selected")}
      </span>
      <IconButton label={t("Clear selection")} keys="esc" onClick={clearSelection}>
        <X />
      </IconButton>
      {confirmDialog}
    </div>
  );
}

/** Key caps at the end of a menu row, in the user's own bindings. */
export function ShortcutHint({ keys }: { keys: string }) {
  return <Keys keys={keys} />;
}

/** Messages that could not be sent: visible from every list until they are dealt with. */
function FailedSends() {
  const outbox = useCollection("outbox");
  const route = useMailRoute();
  const { failed } = useMemo(() => outboxSummary(outbox.values()), [outbox]);
  if (!failed) return null;
  return (
    <button type="button" className="failed-banner" onClick={() => route.goView("scheduled")}>
      <CircleAlert aria-hidden />
      <span>{plural(failed, "{n} message couldn't be sent.", "{n} messages couldn't be sent.")}</span>
      <span className="failed-banner-action">{t("Review")}</span>
    </button>
  );
}

/** The button left of the search: opens the slide-in sidebar on narrow windows, brings a collapsed sidebar back on wide ones. */
export function SidebarButton() {
  const collapsed = ui.useStore((s) => s.sidebarCollapsed);
  const keys = useShortcutKeys("app.sidebar");
  return (
    <IconButton
      className="only-narrow list-menu-btn"
      label={collapsed ? t("Show sidebar") : t("Open menu")}
      keys={collapsed ? keys : undefined}
      onClick={() => {
        const narrow = typeof window !== "undefined" && window.matchMedia("(max-width: 980px)").matches;
        if (!narrow && collapsed) setSidebarCollapsed(false);
        else ui.set({ sidebarOpen: true });
      }}
    >
      <MenuIcon />
    </IconButton>
  );
}

/** Phones: "New message" sits in the header instead of floating over the rows. */
export function PhoneComposeButton() {
  return (
    <IconButton className="only-phone" label={t("New message")} onClick={() => openCompose({})}>
      <SquarePen />
    </IconButton>
  );
}

const stableJoin = (xs: readonly string[]) => xs.join("\u0000");

/** "Mark all as read" in the list header: every unread conversation of the list on screen, not only the loaded rows. */
function MarkAllReadButton() {
  const run = useMarkAllRead();
  if (!run) return null;
  return (
    <IconButton size="sm" label={t("Mark all as read")} onClick={run}>
      <MailOpen />
    </IconButton>
  );
}

/** `maxPreviewLines`: a list below a low message shows fewer preview lines, so five conversations fit. */
export function ThreadList({ maxPreviewLines }: { maxPreviewLines?: number } = {}) {
  const mc = useMC();
  const route = useMailRoute();
  const settings = useSettings();
  const counts = useSingleton("counts");
  const listCounts = useListCounts(counts, route.spaceId, route.mailbox);
  const conn = useConnection();
  const mailboxes = useCollection("mailbox");
  const tags = useCollection("tag");
  const folders = useCollection("folder");
  const spaces = useCollection("space");
  const splits = useCollection("split");
  const myEmails = useMyEmails();
  const fmt = useDateFormat();
  const query: ThreadListQuery = useStableQuery(route.query);
  const rawIds = useListIds(query);
  const archived = useArchivedSearchRows(query);
  const ids = useMemo(() => filterArchivedSearchRows(rawIds, archived, mc.store, query.unit === "message"), [rawIds, archived, mc, query.unit]);
  const meta = useListSelect(query, listMeta, shallowEqual);
  const selection = ui.useStore((s) => s.selection);
  const focusedId = ui.useStore((s) => s.focusedId);
  const actions = useThreadActions();
  const parentRef = useRef<HTMLDivElement>(null);
  const compact = settings.density === "compact";
  const previewLines = Math.min(settings.previewLines ?? 2, maxPreviewLines ?? 3);
  // The table: only when chosen, offered by the Hub and the list is wide enough for it.
  const listColumnsCap = useHasCapability("listColumns");
  const wantsTable = listColumnsCap && settings.listLayout === "columns";
  const paneRef = useRef<HTMLElement>(null);
  /** Where the list was scrolled to while it could last be seen. */
  const leftAt = useRef(0);
  const [listWidth, setListWidth] = useState(0);
  useLayoutEffect(() => {
    const el = paneRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    // Behind an open message the list is hidden: it comes back where it was, whatever happened meanwhile.
    let hidden = false;
    const measure = () => {
      if (!el.clientWidth) {
        hidden = true;
        return;
      }
      setListWidth(el.clientWidth);
      if (hidden && parentRef.current && leftAt.current) parentRef.current.scrollTop = leftAt.current;
      hidden = false;
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  // A table at every width (columns leave it one by one); only phones have rows.
  const table = wantsTable && listWidth > 0 && !isPhone();
  const setting = useMemo(() => normalizeColumns(settings.listColumns), [settings.listColumns]);
  const columnsKey = table ? shownColumns(setting, listWidth).join(",") : "";
  const columns = useMemo(() => (columnsKey ? (columnsKey.split(",") as ListColumn[]) : null), [columnsKey]);
  const behindKey = table ? behindSubject(setting, listWidth).join(",") : "";
  const behind = useMemo(() => (behindKey ? (behindKey.split(",") as ListColumn[]) : []), [behindKey]);
  // A narrow list's title keeps its room: the account button shrinks to its sign, then check for
  // mail and mark as read move into the select menu.
  const narrowHead = listWidth > 0 && listWidth < 470;
  const foldHead = listWidth > 0 && listWidth < 400;
  const [savedWidths, setSavedWidths] = useState(loadWidths);
  const widths = useMemo(() => (columns ? fitWidths(columns, savedWidths, listWidth) : {}), [columns, savedWidths, listWidth]);
  // What is on screen is kept along with the dragged column, so nothing else moves when it is let go.
  const resizeColumn = (col: ListColumn, w: number) => {
    const next = { ...savedWidths, ...widths, [col]: w };
    setSavedWidths(next);
    saveWidths(next);
  };
  const rowH = table ? TABLE_ROW_HEIGHT[compact ? "compact" : "comfortable"] : rowHeight(settings.density, previewLines);
  const headerH = table ? TABLE_SECTION_HEIGHT : HEADER_HEIGHT;
  const headH = table ? TABLE_HEAD_HEIGHT : 0;
  const messageMode = query.unit === "message";
  const rows = messageMode ? "messageRow" : "thread";

  const space = route.spaceId ? spaces.get(route.spaceId) : undefined;
  const sortedMailboxes = useMemo(() => [...mailboxes.values()].filter((m) => !space || space.mailboxIds.includes(m.id)).sort((a, b) => a.sortOrder - b.sortOrder), [mailboxes, space]);

  // Search: "Top results" above the list, and what "Search on server" found below it.
  const isSearch = route.view === "search";
  const searchScopeArgs = { space: route.spaceId ?? undefined, mailbox: route.mailbox };
  const rawTopIds = useTopResults(isSearch ? route.q : undefined, searchScopeArgs);
  const topIds = useMemo(() => filterArchivedSearchRows(rawTopIds, archived, mc.store, false), [rawTopIds, archived, mc]);
  const server = useServerSearch(isSearch ? route.q : undefined, searchScopeArgs);
  const serverExtra = useMemo(() => {
    if (server.state.status !== "done") return [];
    const have = new Set(ids);
    return filterArchivedSearchRows(server.state.ids, archived, mc.store, false).filter((id) => !have.has(id));
  }, [server.state, ids, archived, mc]);
  const navIds = useMemo(() => (serverExtra.length ? [...ids, ...serverExtra] : ids), [ids, serverExtra]);

  useEffect(() => {
    ui.set({ listIds: navIds });
    if (!meta.loaded) return;
    const kept = keptSelection(ui.get().selection, topIds.length ? [...navIds, ...topIds] : navIds);
    if (kept) ui.set({ selection: kept });
  }, [navIds, topIds, meta.loaded]);

  // A short list needs no best-of above it: the top results would only repeat it.
  const top = useMemo(() => (meta.complete && ids.length <= TOP_MIN_LIST ? [] : topIds), [meta.complete, ids.length, topIds]);

  const isInbox = route.view === "inbox";
  const pinned = useMemo(() => (isInbox ? pinnedPrefix(ids, (id) => !!mc.store.get(rows, id)?.pinned) : 0), [ids, isInbox, mc, rows]);
  // Date headers in lists sorted by date ("Today", "Yesterday", "Last week"…), newest or oldest first.
  const byDate = !query.sort || query.sort === "date";
  const dateGroups = settings.dateGroups !== false && byDate;
  const baseItems = useMemo(() => {
    const labels = { pinned: t("Pinned"), rest: t("Everything else") };
    if (!dateGroups) return buildItems(ids, pinned, labels);
    const now = new Date();
    const weekStart = localeWeekStart(getLocale());
    const group = (id: ID) => {
      const th = mc.store.get(rows, id);
      if (!th) return null;
      const b = dateBucket(new Date(threadSortKey(listedIn(th, route.view))), now, weekStart);
      return { key: b.key, label: dateGroupLabel(b, now) };
    };
    return buildItems(ids, pinned, labels, group);
  }, [ids, pinned, dateGroups, mc, rows, route.view]);
  const items = useMemo(
    () => withSearchSections(baseItems, top, serverExtra, { top: t("Top results"), rest: t("All results"), server: t("Found on the server") }),
    [baseItems, top, serverExtra],
  );
  const positions = useMemo(() => rowPositions(items), [items]);
  const itemsRef = useRef<ListItem[]>(items);
  itemsRef.current = items;
  const queryRef = useRef(query);
  queryRef.current = query;
  const visibleIdsRef = useRef(ids), rawIdsRef = useRef(rawIds);
  visibleIdsRef.current = ids;
  rawIdsRef.current = rawIds;

  /** Tell the list cache which rows are on screen: it loads the next page and re-checks stale rows there. */
  const report = useCallback(
    (range: { startIndex: number; endIndex: number } | null) => {
      if (!range) return;
      const r = rowRange(itemsRef.current, range.startIndex, range.endIndex);
      if (r) {
        const visible = visibleIdsRef.current, raw = rawIdsRef.current;
        if (visible === raw) mc.cache.setViewport(queryRef.current, r.first, r.last);
        else {
          const first = raw.indexOf(visible[r.first]!), last = raw.indexOf(visible[r.last]!);
          if (first >= 0 && last >= first) mc.cache.setViewport(queryRef.current, first, last);
        }
      }
    },
    [mc],
  );

  const virtualizer = useVirtualizer({
    count: items.length,
    getScrollElement: () => parentRef.current,
    estimateSize: (i) => (itemsRef.current[i]?.kind === "header" ? headerH : rowH),
    // The table's header is stuck over the top of the scroller.
    scrollMargin: headH,
    scrollPaddingStart: headH,
    overscan: 8,
    getItemKey: (i) => itemsRef.current[i]?.key ?? i,
    onChange: (v) => report(v.range),
  });

  // Before the paint: switching between rows and the table must not show one frame of wrong places.
  useLayoutEffect(() => {
    virtualizer.measure();
  }, [rowH, headerH, virtualizer]);

  // If a processed search page is entirely hidden, there may still be more hits to process.
  useEffect(() => {
    if (archived.size && rawIds.length && !ids.length && !meta.complete && !meta.loadingMore && !meta.loadMoreError) void mc.cache.loadMore(query);
  }, [mc, query, archived.size, rawIds.length, ids.length, meta.complete, meta.loadingMore, meta.loadMoreError]);

  // New rows (a page arrived, a refresh): the range may not have moved, but what it covers did.
  useEffect(() => {
    report(virtualizer.range);
  }, [items, query, report, virtualizer]);

  // ── keep what the user looks at in place ──
  // Rows that arrive above the first visible row (new mail while scrolled down) would push the
  // list down; the position is moved with them. At the very top new mail simply appears.
  const anchorRef = useRef<ScrollAnchor | null>(null);
  const takeAnchor = useCallback(() => {
    const el = parentRef.current;
    // Hidden, the scroller reads 0: that is not where the person is.
    if (!el || !el.clientHeight) return;
    leftAt.current = el.scrollTop;
    const list = itemsRef.current;
    let top = 0;
    for (const it of list) {
      const h = it.kind === "header" ? headerH : rowH;
      if (top + h > el.scrollTop) {
        anchorRef.current = { key: it.key, within: el.scrollTop - top };
        return;
      }
      top += h;
    }
    anchorRef.current = null;
  }, [rowH, headerH]);
  useLayoutEffect(() => {
    const el = parentRef.current;
    if (!el || !el.clientHeight) return;
    const next = anchoredScrollTop(anchorRef.current, el.scrollTop, items, rowH, headerH);
    if (next !== null) el.scrollTop = next;
    takeAnchor();
  }, [items, rowH, headerH, takeAnchor]);
  useEffect(() => {
    const el = parentRef.current;
    if (!el) return;
    el.addEventListener("scroll", takeAnchor, { passive: true });
    return () => el.removeEventListener("scroll", takeAnchor);
  }, [takeAnchor]);

  // ── scroll the cursor into view, only when the cursor itself moves ──
  // J / K, Newer / Older and "go to the next one after archiving" move it; rows loading, a
  // refresh or new mail never do, and neither does a row picked with the pointer.
  const pickedRef = useRef<ID | null>(null);
  const prevCursorRef = useRef<ID | null>(null);
  const pendingRevealRef = useRef<ID | null>(null);
  const cursor = focusedId ?? route.threadId;
  useEffect(() => {
    const target = revealTarget(prevCursorRef.current, cursor, pickedRef.current);
    prevCursorRef.current = cursor;
    pickedRef.current = null;
    pendingRevealRef.current = null;
    if (!target) return;
    const idx = itemIndexOf(itemsRef.current, target);
    if (idx >= 0) virtualizer.scrollToIndex(idx, { align: "auto" });
    // A conversation opened by link whose row has not arrived yet: once, when it does.
    else pendingRevealRef.current = target;
  }, [cursor, virtualizer]);
  useEffect(() => {
    const target = pendingRevealRef.current;
    if (!target) return;
    const idx = itemIndexOf(items, target);
    if (idx < 0) return;
    pendingRevealRef.current = null;
    virtualizer.scrollToIndex(idx, { align: "center" });
  }, [items, virtualizer]);

  // A different list: start at its top with nothing selected.
  const placeKey = `${route.view}|${route.split ?? ""}|${route.mailbox ?? ""}|${route.q ?? ""}|${route.spaceId ?? ""}`;
  const firstPlace = useRef(true);
  useEffect(() => {
    if (firstPlace.current) {
      firstPlace.current = false;
      return;
    }
    parentRef.current?.scrollTo({ top: 0 });
    anchorRef.current = null;
    leftAt.current = 0;
    clearSelection();
    ui.set({ focusedId: null });
  }, [placeKey]);

  const routeRef = useRef(route);
  routeRef.current = route;
  const onOpen = useCallback((id: ID, e: MouseEvent, touch: boolean) => {
    const route = routeRef.current;
    const s = ui.get();
    // Selecting on a phone (after a long press): taps add and remove instead of opening.
    if (e.metaKey || e.ctrlKey || (touch && s.selection.size > 0)) {
      ui.set({ selection: toggleSelection(s.selection, id), anchorId: id });
      return;
    }
    if (e.shiftKey) {
      ui.set({ selection: extendSelection(s.listIds, s.selection, s.anchorId ?? route.threadId ?? s.focusedId, id), anchorId: s.anchorId ?? id });
      return;
    }
    if (s.selection.size) clearSelection();
    pickedRef.current = id;
    ui.set({ anchorId: id });
    openRow(mc.store, route, id);
  }, [mc]);

  const onToggleSelect = useCallback((id: ID, range: boolean) => {
    const s = ui.get();
    if (range && s.anchorId) ui.set({ selection: extendSelection(s.listIds, s.selection, s.anchorId, id) });
    else ui.set({ selection: toggleSelection(s.selection, id), anchorId: id });
  }, []);

  const onSnooze = useCallback((id: ID) => ui.set({ picker: { kind: "snooze", threadIds: [id] } }), []);

  // Row context: one object for as long as what it holds is the same. A mailbox's download
  // progress or a new identity must not re-render every row.
  const colorKey = stableJoin([...mailboxes.values()].map((m) => `${m.id}=${m.color}`));
  const mailboxColors = useMemo(() => new Map([...mailboxes.values()].map((m) => [m.id, m.color])), [colorKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const nameKey = stableJoin([...mailboxes.values()].map((m) => `${m.id}=${m.email}=${m.providerLabel}`));
  const mailboxNames = useMemo(() => spectrumNames([...mailboxes.values()]), [nameKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const meKey = stableJoin(myEmails);
  const me = useMemo(() => myEmails, [meKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const terms = useMemo(() => (route.view === "search" ? searchTerms(route.q) : []), [route.view, route.q]);
  const ctx = useMemo<RowContext>(
    () => ({
      mailboxColors,
      tags,
      me,
      view: route.view,
      compact,
      terms,
      swipeLeft: settings.swipeLeft,
      swipeRight: settings.swipeRight,
      swipeLeftLong: settings.swipeLeftLong ?? "same",
      swipeRightLong: settings.swipeRightLong ?? "same",
      rows,
      previewLines,
      showAvatars: settings.showAvatars !== false,
      columns,
      behind,
      mailboxNames,
      bySize: query.sort === "size",
      inTrashOrSpam: route.view === "trash" || route.view === "spam",
      dueLabel: (d) => dueLabel(d),
      flagNames: FLAG_COLOR_NAMES.map((n) => t(n)),
      listDate: fmt.list,
      futureDate: fmt.future,
      prefetch: (id) => mc.prefetchThread(id),
    }),
    [mailboxColors, tags, me, route.view, compact, terms, settings.swipeLeft, settings.swipeRight, settings.swipeLeftLong, settings.swipeRightLong, rows, previewLines, settings.showAvatars, query.sort, fmt, mc, columns, behind, mailboxNames],
  );

  // ── refresh ──
  const [manual, setManual] = useState(false);
  const spinning = useDelayed(meta.refreshing || manual);
  const refresh = () => {
    setManual(true);
    void mc
      .refresh(query)
      .then((r) => {
        if (!r.ok && !r.timedOut) {
          const err = mc.cache.getState(query).refreshError;
          toast.error(t("Couldn't check for new mail. {reason}", { reason: errorText(err) }), { id: "list-refresh" });
        }
      })
      .finally(() => setManual(false));
  };

  const savedSplit = route.view.startsWith("saved:") ? splits.get(route.view.slice(6)) : undefined;
  const title = route.view.startsWith("saved:") ? (savedSplit?.name ?? t("Saved search")) : viewTitle(route.view, folders, tags, route.q);
  const filterMailbox = route.mailbox ? mailboxes.get(route.mailbox) : undefined;
  const total = viewTotal({ view: route.view, split: route.split, mailbox: route.mailbox, counts, loaded: ids.length, complete: meta.complete, narrowed: !!query.filter || messageMode });
  const unread = isInbox ? (route.split ? listCounts?.splits[route.split]?.unread : filterMailbox ? counts?.mailboxes[filterMailbox.id]?.inboxUnread : counts?.views.inbox?.unread) : undefined;
  let sub: string | null = null;
  if (route.view === "search") {
    if (meta.loaded) {
      const r = resultCount(ids.length, meta.complete);
      sub = r.n === 0 ? t("No results") : r.more ? t("{n}+ results", { n: formatCount(r.n) }) : plural(r.n, "{n} result", "{n} results");
    }
  } else if (isInbox) {
    if (unread) sub = plural(unread, "{n} unread", "{n} unread");
  } else if (typeof total === "number" && total > 0) {
    sub = messageMode ? plural(total, "{n} message", "{n} messages") : plural(total, "{n} conversation", "{n} conversations");
  }

  const ready = meta.loaded && (mailboxes.size > 0 || !!conn.lastSyncAt);
  const feeding = filterMailbox ? [filterMailbox] : sortedMailboxes;
  const kind = emptyKind({ view: route.view, split: route.split, ready, mailboxes: feeding, filtered: !!filterMailbox });

  const loadingList = !meta.loaded && !meta.error;
  // Only when it takes a while: a folder or tab seen for the first time answers within a moment,
  // and a skeleton that shows for that long is a blink.
  const showSkeleton = useDelayed(loadingList) && loadingList;
  // Zero-access, Hub restarted: no rows can load until the password unlocks the data.
  const lockedUi = ui.useStore((u) => u.locked);
  const locked = lockedUi || meta.error?.code === "locked";
  const vItems = virtualizer.getVirtualItems();

  // ── the select menu ──
  const selectFirst = (n: number) => ui.set({ selection: new Set(ids.slice(0, n)) });
  /** The rows fully on screen right now. */
  const selectVisible = () => {
    const el = parentRef.current;
    if (!el) return;
    const top = el.scrollTop + headH;
    const bottom = el.scrollTop + el.clientHeight;
    const out: ID[] = [];
    for (const v of virtualizer.getVirtualItems()) {
      const it = items[v.index];
      if (it?.kind === "row" && v.start >= top - 1 && v.end <= bottom + 1) out.push(it.id);
    }
    if (out.length) ui.set({ selection: new Set(out) });
  };
  const [selectingAll, setSelectingAll] = useState(false);
  /** Every conversation of the view: loads the pages not loaded yet first (up to a sane limit). */
  const selectAll = async () => {
    setSelectingAll(true);
    try {
      for (let page = 0; page < SELECT_ALL_MAX_PAGES; page++) {
        const s = mc.cache.getState(query);
        if (!s.nextCursor || s.loadMoreError) break;
        await mc.cache.loadMore(query);
      }
      const s = mc.cache.getState(query);
      const visible = filterArchivedSearchRows(s.ids, archived, mc.store, query.unit === "message");
      ui.set({ selection: new Set(visible) });
      if (s.nextCursor) toast(t("Selected the first {n}. Select again for more.", { n: formatCount(visible.length) }));
    } finally {
      setSelectingAll(false);
    }
  };
  const rowMenu = useRowMenu(parentRef);
  const activeDescendant = cursor && itemIndexOf(items, cursor) >= 0 ? `row-${cursor}` : undefined;
  // The row standing for the open conversation (in message lists: the message that opened it).
  const activeKey = messageMode ? openRowKey(mc.store, route.threadId, focusedId) : route.threadId;
  const size = setSize(ids.length, total, meta.complete);
  const filters = ui.useStore((u) => u.quickFilters);
  const power = useHasCapability("listPower");
  const updateSettings = useUpdateSettings();
  const emptyable = (route.view === "trash" || route.view === "spam") && ids.length > 0 && power;

  return (
    <section ref={paneRef} className={cx("list-pane", table && "is-table")} aria-label={title}>
      <header className="list-head drag-region">
        <div className="list-search-row">
          <SidebarButton />
          <SearchBar />
          <PhoneComposeButton />
        </div>
        <FailedSends />
        {(route.view === "trash" || route.view === "spam") && <DeleteForeverPrompt />}
        <OutOfOfficeBanner />
        {selection.size > 0 ? (
          <>
            <BulkBar ids={[...selection]} view={route.view} loaded={ids} complete={meta.complete} />
            {/* Ctrl/⌘ A takes what is loaded: the rest of the list is one click away. */}
            {!meta.complete && ids.length > 0 && ids.every((id) => selection.has(id)) && (
              <div className="select-rest" role="status">
                <button type="button" className="link-btn" disabled={selectingAll} onClick={() => void selectAll()}>
                  {selectingAll && <Spinner size={12} />}{" "}
                  {typeof total === "number" && total > ids.length ? t("Select all {n} in {place}", { n: formatCount(total), place: title }) : t("Select all in {place}", { place: title })}
                </button>
              </div>
            )}
          </>
        ) : (
          <div className="list-title-row">
            <div className="list-heading">
              <h1 className="list-title">{title}</h1>
              {sub && (
                <span className="list-sub tabular" aria-live={route.view === "search" ? "polite" : undefined}>
                  {sub}
                </span>
              )}
            </div>
            {route.view !== "search" && sortedMailboxes.length > 1 && <AccountMenu compact={narrowHead} mailboxes={sortedMailboxes} active={route.mailbox} onPick={(id) => route.setFilter({ mailbox: id })} />}
            {route.view !== "search" && power && <FilterMenu filters={filters} />}
            {route.view !== "search" && power && <SortMenu />}
            {ids.length > 0 && !foldHead && <MarkAllReadButton />}
            {route.view === "search" && <SaveSearchButton query={route.q ?? ""} />}
            {!(foldHead && ids.length > 0) && (
              <IconButton size="sm" className={cx("refresh-btn", spinning && "is-spinning")} label={spinning ? t("Checking for new mail…") : t("Check for new mail")} aria-busy={spinning} onClick={refresh}>
                <RefreshCw />
              </IconButton>
            )}
            {ids.length > 0 && (
              <Menu>
                <MenuTrigger asChild>
                  <button type="button" className="select-all" aria-label={t("Select…")} aria-busy={selectingAll} disabled={selectingAll}>
                    {selectingAll ? <Spinner size={14} /> : <Square aria-hidden />}
                    <ChevronDown aria-hidden className="select-all-chev" />
                  </button>
                </MenuTrigger>
                <MenuContent align="end">
                  <MenuChips
                    icon={<ListChecks aria-hidden />}
                    label={t("Select")}
                    options={[10, 25, 50, 100].map((n) => ({ label: formatCount(n), ariaLabel: t("Select the first {n}", { n: formatCount(n) }), onSelect: () => selectFirst(n) }))}
                  />
                  <MenuItem icon={<ScanLine />} onSelect={selectVisible}>
                    {t("Select visible")}
                  </MenuItem>
                  <MenuItem icon={<CheckCheck />} onSelect={() => void selectAll()}>
                    {meta.complete ? t("Select all {n}", { n: formatCount(ids.length) }) : t("Select all")}
                  </MenuItem>
                  {foldHead && <FoldedHeadItems onRefresh={refresh} />}
                </MenuContent>
              </Menu>
            )}
          </div>
        )}
        {route.view === "search" && selection.size === 0 && <SearchChips />}
        {route.view === "search" && (hasScope(route.q) || filterMailbox) && (
          <div className="filter-row">
            <button type="button" className="btn btn-sm btn-ghost" onClick={() => route.goView("search", { q: unscopedQuery(route.q ?? "") })}>
              {t("Search all mail instead")}
            </button>
          </div>
        )}
        {route.view === "search" && filterMailbox && sortedMailboxes.length > 1 && (
          <div className="filter-row">
            <AccountMenu mailboxes={sortedMailboxes} active={route.mailbox} onPick={(id) => route.setFilter({ mailbox: id })} />
          </div>
        )}
        <ActiveFilters filters={power ? filters : []} />
        {emptyable && selection.size === 0 && (
          <div className="empty-folder-bar">
            <EmptyFolderButton view={route.view as "trash" | "spam"} mailbox={route.mailbox} total={total} complete={meta.complete} />
          </div>
        )}
        {isInbox && settings.splitInbox && <SplitTabs counts={listCounts} split={route.split} onPick={(s) => route.setFilter({ split: s })} />}
        {isInbox && !route.split && !route.mailbox && <NudgesSection refreshKey={`${ids.length}:${ids[0] ?? ""}`} />}
      </header>
      <div
        ref={parentRef}
        className="list-scroll"
        role={table ? "grid" : "listbox"}
        aria-rowcount={table ? (size < 0 ? -1 : size + 1) : undefined}
        style={columns ? ({ "--cols": gridTemplate(columns, widths), "--col-head-h": `${headH}px` } as React.CSSProperties) : undefined}
        tabIndex={0}
        aria-label={title}
        aria-multiselectable="true"
        aria-busy={loadingList}
        aria-activedescendant={activeDescendant}
        onContextMenu={rowMenu.onContextMenu}
        onFocus={(e) => {
          // Reached with Tab: put the cursor on a row so J / K / Enter have something to work on.
          if (e.target !== e.currentTarget || ui.get().focusedId || !e.currentTarget.matches(":focus-visible")) return;
          const first = (messageMode ? openRowKey(mc.store, route.threadId) : route.threadId) ?? ids[0];
          if (first) ui.set({ focusedId: first });
        }}
      >
        {columns && !locked && (
          <ColumnHeader
            columns={columns}
            setting={setting}
            widths={widths}
            listWidth={listWidth}
            gridRef={parentRef}
            sortBy={settings.sortBy ?? "date"}
            sortOrder={settings.sortOrder ?? "desc"}
            sortable={power && route.view !== "search"}
            fromLabel={route.view === "sent" ? t("To") : t("From")}
            onSettings={(account) => void updateSettings({ account })}
            onResize={resizeColumn}
            onResetWidths={() => {
              saveWidths({});
              setSavedWidths({});
            }}
          />
        )}
        {showSkeleton && !locked && <ListSkeleton compact={compact} height={rowH} />}
        {locked && <LockedList />}
        {meta.error && !locked && (
          <div className="list-error" role="alert">
            <p>{meta.error.isNetwork ? t("You're offline and nothing from this list is saved on this device yet.") : t("Couldn't load these conversations. {reason}", { reason: errorText(meta.error) })}</p>
            <button type="button" className="btn btn-sm" onClick={() => void mc.cache.load(query, { force: true })}>
              {t("Try again")}
            </button>
          </div>
        )}
        {meta.loaded && !ids.length && !meta.error && !locked && filters.length > 0 && power ? (
          <div className="list-filtered-empty" role="status">
            <p>{t("Nothing here matches the filter.")}</p>
            <button type="button" className="btn btn-sm" onClick={() => ui.set({ quickFilters: [] })}>
              {t("Clear filter")}
            </button>
          </div>
        ) : null}
        {meta.loaded && !ids.length && !serverExtra.length && !meta.error && !locked && !(filters.length > 0 && power) && <EmptyView kind={kind} view={route.view} q={route.q} mailboxes={feeding} filterMailbox={filterMailbox} onClearFilter={() => route.setFilter({ mailbox: null })} />}
        {/* Locked: nothing of the mail shows, not even what this device has saved. */}
        {items.length > 0 && !locked && (
          <div className="vlist" role={table ? "rowgroup" : "presentation"} style={{ height: virtualizer.getTotalSize() }}>
            {vItems.map((v) => {
              const it = items[v.index];
              if (!it) return null;
              return (
                <div key={v.key} className="vrow" role="presentation" style={{ transform: `translateY(${v.start - headH}px)`, height: v.size }}>
                  {it.kind === "header" ? (
                    <div className="list-section" role={table ? "row" : "presentation"}>
                      {table ? <span role="gridcell">{it.label}</span> : it.label}
                    </div>
                  ) : <ThreadRow id={it.id} rowindex={table ? (positions[v.index] ?? 0) + 1 : undefined} active={activeKey === it.id} posinset={positions[v.index] ?? 0} setsize={size} ctx={ctx} onOpen={onOpen} onToggleSelect={onToggleSelect} actions={actions} onSnooze={onSnooze} />}
                </div>
              );
            })}
          </div>
        )}
        {isSearch && server.available && meta.loaded && !meta.error && !locked && (meta.complete || !ids.length) && <ServerSearchFooter state={server.state} extra={serverExtra.length} onRun={server.run} />}
        {ids.length > 0 && (meta.loadingMore || meta.loadMoreError) && (
          <div className="list-more" role={meta.loadMoreError ? "alert" : undefined}>
            {meta.loadMoreError ? (
              <>
                <span>{meta.loadMoreError.isNetwork ? t("Couldn't load older conversations while offline.") : t("Couldn't load older conversations.")}</span>
                <button type="button" className="btn btn-sm" onClick={() => void mc.cache.loadMore(query)}>
                  {t("Try again")}
                </button>
              </>
            ) : (
              <Spinner size={14} label={t("Loading older conversations")} />
            )}
          </div>
        )}
      </div>
      {rowMenu.menu}
    </section>
  );
}

/** "Today", "Yesterday", "This week"… "November", "December 2025", "2024". */
export function dateGroupLabel(b: ReturnType<typeof dateBucket>, now: Date): string {
  switch (b.kind) {
    case "today":
      return t("Today");
    case "yesterday":
      return t("Yesterday");
    case "thisWeek":
      return t("This week");
    case "lastWeek":
      return t("Last week");
    case "thisMonth":
      return t("Earlier this month");
    case "month":
      return new Intl.DateTimeFormat(getLocale(), { month: "long", ...(b.year !== now.getFullYear() ? { year: "numeric" } : {}) }).format(new Date(b.year, b.month, 1));
    case "year":
      return String(b.year);
  }
}

const SORTS: Array<{ value: ListSort; label: string }> = [
  { value: "date", label: N_("Date") },
  { value: "from", label: N_("Sender") },
  { value: "subject", label: N_("Subject") },
  { value: "size", label: N_("Size") },
];

/** How the two directions of a sort read: newest/oldest, A–Z/Z–A, largest/smallest. */
export function orderLabels(sort: ListSort): Record<ListOrder, string> {
  if (sort === "date") return { desc: t("Newest first"), asc: t("Oldest first") };
  if (sort === "size") return { desc: t("Largest first"), asc: t("Smallest first") };
  return { asc: t("A to Z"), desc: t("Z to A") };
}

/** Where an open message goes (the same setting as Settings, Appearance, Reading pane). */
const PANES: Array<{ value: "right" | "bottom" | "off"; label: string }> = [
  { value: "right", label: N_("Beside the list") },
  { value: "bottom", label: N_("Below the list") },
  { value: "off", label: N_("In place of the list") },
];

/** The list's order and layout (synced: every device shows the same). */
/** "All accounts ▾": narrows the list on screen to one connected mailbox (the URL keeps it per tab). */
function SortMenu() {
  const settings = useSettings();
  const update = useUpdateSettings();
  const sort = settings.sortBy ?? "date";
  const order = settings.sortOrder ?? "desc";
  const set = (sortBy: ListSort, sortOrder: ListOrder) => void update({ account: { sortBy, sortOrder } });
  const current = SORTS.find((x) => x.value === sort)!;
  const dirs = orderLabels(sort);
  const changed = sort !== "date" || order !== "desc";
  const columnsCap = useHasCapability("listColumns");
  const columns = settings.listLayout === "columns";
  return (
    <Menu>
      <MenuTrigger asChild>
        <IconButton size="sm" className={cx("sort-btn", changed && "is-on")} label={t("Sort: {by}, {order}", { by: t(current.label), order: dirs[order] })}>
          <ArrowDownUp />
        </IconButton>
      </MenuTrigger>
      <MenuContent align="end">
        <MenuLabel>{t("Sort by")}</MenuLabel>
        {SORTS.map((x) => (
          // A text sort starts A to Z; date and size start newest / largest.
          <MenuItem key={x.value} icon={sort === x.value ? <Check /> : <span className="menu-icon-space" />} onSelect={() => set(x.value, x.value === sort ? order : x.value === "from" || x.value === "subject" ? "asc" : "desc")}>
            {t(x.label)}
          </MenuItem>
        ))}
        <MenuSep />
        {(["desc", "asc"] as const)
          .slice()
          .sort((a, b) => (sort === "from" || sort === "subject" ? (a === "asc" ? -1 : 1) - (b === "asc" ? -1 : 1) : 0))
          .map((o) => (
            <MenuItem key={o} icon={order === o ? <Check /> : <span className="menu-icon-space" />} onSelect={() => set(sort, o)}>
              {dirs[o]}
            </MenuItem>
          ))}
        {/* Phones show the list or the message, never both. */}
        {matchMedia("(min-width: 761px)").matches && (
          <>
            <MenuSep />
            <MenuLabel>{t("Message position")}</MenuLabel>
            {PANES.map((p) => (
              <MenuItem key={p.value} icon={settings.readingPane === p.value ? <Check /> : <span className="menu-icon-space" />} onSelect={() => void update({ account: { readingPane: p.value } })}>
                {t(p.label)}
              </MenuItem>
            ))}
            {columnsCap && (
              <>
                <MenuSep />
                <MenuItem icon={columns ? <Check /> : <span className="menu-icon-space" />} onSelect={() => void update({ account: { listLayout: columns ? "rows" : "columns" } })}>
                  {t("Use column layout")}
                </MenuItem>
              </>
            )}
          </>
        )}
      </MenuContent>
    </Menu>
  );
}

const QUICK_FILTERS: Array<{ value: QuickFilter; label: string }> = [
  { value: "unread", label: N_("Unread") },
  { value: "flagged", label: N_("Flagged") },
  { value: "tome", label: N_("To me") },
  { value: "attachments", label: N_("Attachments") },
  { value: "vip", label: N_("VIPs") },
];

/** Which account the list shows: a button of its own, named, where it is looked for. */
function AccountMenu({ mailboxes, active, compact, onPick }: { mailboxes: Mailbox[]; active?: ID; compact?: boolean; onPick: (id: ID | null) => void }) {
  const current = mailboxes.find((m) => m.id === active);
  const names = spectrumNames(mailboxes);
  return (
    <Menu>
      <MenuTrigger asChild>
        <button type="button" className={cx("account-menu-btn", current && "is-on")} aria-label={t("Account: {name}", { name: current ? current.email : t("All accounts") })} title={compact ? (current?.email ?? t("All accounts")) : undefined}>
          {current && <span className="dot" style={{ "--dot": current.color } as React.CSSProperties} />}
          {compact ? !current && <AtSign aria-hidden className="account-menu-icon" /> : <span className="account-menu-label">{current ? (names.get(current.id) ?? current.email) : t("All accounts")}</span>}
          <ChevronDown aria-hidden />
        </button>
      </MenuTrigger>
      <MenuContent align="end">
        <MenuItem icon={!current ? <Check /> : <span className="menu-icon-space" />} onSelect={() => onPick(null)}>
          {t("All accounts")}
        </MenuItem>
        <MenuSep />
        {mailboxes.map((m) => (
          <MenuItem key={m.id} icon={current?.id === m.id ? <Check /> : <span className="dot" style={{ "--dot": m.color } as React.CSSProperties} />} onSelect={() => onPick(m.id)}>
            {m.email}
          </MenuItem>
        ))}
      </MenuContent>
    </Menu>
  );
}

/** In a narrow list: what left the header's row, as menu items. */
function FoldedHeadItems({ onRefresh }: { onRefresh: () => void }) {
  const markAll = useMarkAllRead();
  return (
    <>
      <MenuSep />
      {markAll && (
        <MenuItem icon={<MailOpen />} onSelect={markAll}>
          {t("Mark all as read")}
        </MenuItem>
      )}
      <MenuItem icon={<RefreshCw />} onSelect={onRefresh}>
        {t("Check for new mail")}
      </MenuItem>
    </>
  );
}

/** The quick filters. What is on shows as removable tokens under the title. */
function FilterMenu({ filters }: { filters: readonly QuickFilter[] }) {
  return (
    <Menu>
      <MenuTrigger asChild>
        <IconButton size="sm" className={cx("filter-btn", filters.length > 0 && "is-on")} label={t("Filter the list")}>
          <ListFilter />
        </IconButton>
      </MenuTrigger>
      <MenuContent align="end">
        <MenuLabel>{t("Show only")}</MenuLabel>
        {QUICK_FILTERS.map((f) => (
          <MenuItem key={f.value} icon={filters.includes(f.value) ? <Check /> : <span className="menu-icon-space" />} onSelect={() => toggleQuickFilter(f.value)}>
            {t(f.label)}
          </MenuItem>
        ))}
      </MenuContent>
    </Menu>
  );
}

/** The quick filters that are on, each removable. */
function ActiveFilters({ filters }: { filters: readonly QuickFilter[] }) {
  if (!filters.length) return null;
  return (
    <div className="filter-row">
      {QUICK_FILTERS.filter((f) => filters.includes(f.value)).map((f) => (
        <button key={f.value} type="button" className="filter-token" onClick={() => toggleQuickFilter(f.value)} aria-label={t("Clear the filter")}>
          <span className="filter-token-label">{t(f.label)}</span>
          <X aria-hidden />
        </button>
      ))}
    </div>
  );
}

/** "Empty Trash" / "Empty Spam": everything in there is deleted for good, after asking. */
function EmptyFolderButton({ view, mailbox, total, complete }: { view: "trash" | "spam"; mailbox?: string; total: number | undefined; complete: boolean }) {
  const actions = useThreadActions();
  const [confirm, dialog] = useConfirm();
  const n = typeof total === "number" ? total : undefined;
  const label = view === "trash" ? t("Empty Trash") : t("Empty Spam");
  return (
    <>
      <button
        type="button"
        className="btn btn-sm btn-ghost empty-folder-btn"
        onClick={() =>
          confirm({
            title: label,
            description:
              n !== undefined && (complete || n > 0)
                ? view === "trash"
                  ? plural(n, "Permanently delete the {n} conversation in Trash? This can't be undone.", "Permanently delete all {n} conversations in Trash? This can't be undone.")
                  : plural(n, "Permanently delete the {n} conversation in Spam? This can't be undone.", "Permanently delete all {n} conversations in Spam? This can't be undone.")
                : view === "trash"
                  ? t("Permanently delete everything in Trash? This can't be undone.")
                  : t("Permanently delete everything in Spam? This can't be undone."),
            confirmLabel: t("Delete forever"),
            run: () => actions.emptyView(view, mailbox),
          })
        }
      >
        <Trash2 aria-hidden />
        {label}
      </button>
      {dialog}
    </>
  );
}

/** Shift+Delete in Trash or Spam (Outlook keys): asks, then deletes those conversations for good. */
function DeleteForeverPrompt() {
  const ids = ui.useStore((s) => s.deleteForeverIds);
  const actions = useThreadActions();
  const mc = useMC();
  const [confirm, dialog] = useConfirm();
  useEffect(() => {
    if (!ids?.length) return;
    ui.set({ deleteForeverIds: null });
    const n = new Set(ids.map((id) => mc.store.get("messageRow", id)?.id ?? id)).size;
    confirm({
      title: plural(n, "Delete {n} conversation forever?", "Delete {n} conversations forever?"),
      description: t("They are removed from your mail provider too. This can't be undone."),
      confirmLabel: t("Delete forever"),
      run: () => actions.deleteForever(ids),
    });
  }, [ids, confirm, actions, mc]);
  return <>{dialog}</>;
}

function ListSkeleton({ compact, height }: { compact: boolean; height: number }) {
  const h = height;
  return (
    <div className="list-skeleton" aria-hidden>
      {Array.from({ length: 9 }, (_, i) => (
        <div key={i} className="skeleton-row" style={{ height: h }}>
          <div className="skeleton" style={{ width: `${30 + ((i * 17) % 30)}%`, height: 11 }} />
          {!compact && <div className="skeleton" style={{ width: `${55 + ((i * 23) % 35)}%`, height: 11 }} />}
          {!compact && <div className="skeleton skeleton-faint" style={{ width: `${70 + ((i * 13) % 25)}%`, height: 9 }} />}
        </div>
      ))}
    </div>
  );
}

/** The list while the data is locked: what's going on, and (with the dialog put away) a way back to it. */
function LockedList() {
  const open = ui.useStore((u) => u.unlockOpen);
  return (
    <div className="list-locked" role="status">
      <Lock aria-hidden />
      <p className="list-locked-title">{t("Your mail is locked")}</p>
      <p>{open ? t("Enter your encryption password to unlock it.") : t("Unlock it with your encryption password to see your mail.")}</p>
      {!open && (
        <button type="button" className="btn btn-sm btn-primary" onClick={() => ui.set({ unlockOpen: true, locked: true })}>
          <Lock aria-hidden /> {t("Unlock")}
        </button>
      )}
    </div>
  );
}
