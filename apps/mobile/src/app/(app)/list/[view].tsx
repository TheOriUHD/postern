import { mailboxFilterValue, queryMailboxIds, type EntityStore, type StoreKey } from "@postern/core";
import type { Counts, ID, Split, ThreadListQuery, ThreadSummary, ViewId } from "@postern/protocol";
import { FlashList, type FlashListRef } from "@shopify/flash-list";
import { Stack, useFocusEffect, useLocalSearchParams, useRouter } from "expo-router";
import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { BackHandler, LayoutAnimation, Platform, RefreshControl, ScrollView, StyleSheet, View } from "react-native";
import { useReducedMotion } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { ThreadScreen, type ThreadPane } from "@/app/(app)/thread/[id]";

import { BULK_BAR, BulkBar } from "@/components/BulkBar";
import { ConnectionBanner } from "@/components/ConnectionBanner";
import { ListEmpty, ListFooter, ListStatus } from "@/components/ListChrome";
import { useSnackbarInset } from "@/components/Snackbar";
import type { SwipeSpec } from "@/components/SwipeableRow";
import { ThreadListRow, type ThreadListEnv } from "@/components/ThreadListRow";
import { threadRowType, type ThreadRowContext } from "@/components/ThreadRow";
import { Chip, EmptyState, HeaderButton, Text, TextButton } from "@/components/ui";
import { useThreadActions, type ThreadActions } from "@/data/actions";
import { useClient } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { NO_MAILBOXES, toggleMailbox } from "@/data/mailboxChips";
import { useCollection, useEntity, useList, useListIds, useListMeta, useMailboxColors, useMyEmails, useSettings, useSingleton, useStableQuery, useStoreSelect } from "@/data/hooks";
import { usePref } from "@/data/prefs";
import { refreshList } from "@/data/refresh";
import { SelectionStore, useSelectedIds, useSelecting } from "@/data/selection";
import { searchHref } from "@/data/searchScope";
import { openThread, rememberOrigin } from "@/data/threadNav";
import { UNIFIED, viewTitle } from "@/data/views";
import { useColumns } from "@/lib/columns";
import { bySortOrder } from "@/lib/sort";
import { haptic } from "@/lib/haptics";
import { formatCount, t } from "@/lib/i18n";
import { actionSheet } from "@/lib/sheet";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";


const keyOf = (id: ID) => id;

// ───────────────────────────────────────────── small derived subscriptions ──

interface MailboxChip {
  id: ID;
  email: string;
  color: string;
}

const MAILBOX_KEYS: readonly StoreKey[] = ["mailbox"];

/** Mailboxes as the filter chips need them. Sync status changes do not produce a new array. */
function selectMailboxChips(store: EntityStore): MailboxChip[] {
  return store
    .list("mailbox")
    .sort(bySortOrder)
    .map((m) => ({ id: m.id, email: m.email, color: m.color }));
}

function sameChips(a: MailboxChip[], b: MailboxChip[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    const x = a[i]!;
    const y = b[i]!;
    if (x.id !== y.id || x.email !== y.email || x.color !== y.color) return false;
  }
  return true;
}

// ─────────────────────────────────────────────────────────────── screen ──

export default function ThreadListRoute() {
  const params = useLocalSearchParams<{ view: string; space?: string; mailbox?: string; title?: string }>();
  // The sidebar swaps the list in place: each one starts with its own filters and nothing open.
  return <ThreadListScreen key={`${params.view}|${params.mailbox ?? ""}|${params.space ?? ""}`} />;
}

function ThreadListScreen() {
  const params = useLocalSearchParams<{ view: string; space?: string; mailbox?: string; title?: string }>();
  const view = (params.view ?? "inbox") as ViewId;
  const client = useClient();
  const router = useRouter();
  const p = usePalette();
  const insets = useSafeAreaInsets();
  const reducedMotion = useReducedMotion();
  const settings = useSettings();
  const actions = useThreadActions();
  const dates = useDateFormat().options;
  const [prefSpace] = usePref("spaceId");
  const mailboxes = useStoreSelect(selectMailboxChips, MAILBOX_KEYS, sameChips);
  const mailboxColors = useMailboxColors();
  const myEmails = useMyEmails();
  const tags = useCollection("tag");
  const splits = useList("split", bySortOrder);

  const unified = UNIFIED.has(view);
  const spaceId = params.space ?? (unified && !params.mailbox ? (prefSpace ?? undefined) : undefined);
  const inSpace = useEntity("space", spaceId);
  const folder = useEntity("folder", view.startsWith("folder:") ? view.slice(7) : undefined);
  // Mailboxes picked in the chips (none: all of them). Several at once where the server takes a set.
  const [mailboxFilter, setMailboxFilter] = useState<readonly ID[]>(NO_MAILBOXES);
  const mailboxSets = useSingleton("hub")?.capabilities.includes("mailboxSets") ?? false;
  const [split, setSplit] = useState<string | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [refreshFailed, setRefreshFailed] = useState(false);

  const filterable = unified && !params.mailbox && mailboxes.length > 1;
  const visibleMailboxes = inSpace ? mailboxes.filter((m) => inSpace.mailboxIds.includes(m.id)) : mailboxes;
  const showSplits = view === "inbox" && settings.splitInbox && splits.some((s) => s.enabled);

  const query = useStableQuery({
    view,
    space: spaceId,
    mailbox: params.mailbox ?? mailboxFilterValue(mailboxFilter),
    split: showSplits && split ? split : undefined,
  });
  const ids = useListIds(query);
  const meta = useListMeta(query);

  // One selection per screen; rows subscribe to their own id in it.
  const selection = useMemo(() => new SelectionStore(), []);
  const selecting = useSelecting(selection);
  useEffect(() => selection.clear(), [selection, query]);
  useSnackbarInset(selecting ? BULK_BAR : 0);

  // ── title and scope ──
  const scopeMailbox = params.mailbox ? mailboxes.find((m) => m.id === params.mailbox) : folder ? mailboxes.find((m) => m.id === folder.mailboxId) : undefined;
  const title = folder?.name ?? params.title ?? viewTitle(view, client.store);
  // Which part of the mail this list shows, when it is not everything: under the title, not in it.
  const scope = scopeMailbox && mailboxes.length > 1 ? scopeMailbox.email : inSpace && unified ? inSpace.name : null;

  // ── rows ──
  const listRef = useRef<FlashListRef<ID>>(null);

  /**
   * The next change of the list is one the user should see happen: rows close
   * the gap a removed row leaves, and mail that arrives while the list is at
   * its top pushes the rows down. Both run natively (LayoutAnimation); FlashList
   * is told first, which also keeps it from holding the scroll position for
   * this one change.
   */
  const animateNextChange = useCallback(() => {
    const list = listRef.current;
    if (!list) return;
    list.prepareForLayoutAnimationRender();
    if (reducedMotion) return;
    LayoutAnimation.configureNext({
      duration: 260,
      update: { type: LayoutAnimation.Types.easeInEaseOut },
      delete: { type: LayoutAnimation.Types.easeInEaseOut, property: LayoutAnimation.Properties.opacity, duration: 160 },
      create: { type: LayoutAnimation.Types.easeInEaseOut, property: LayoutAnimation.Properties.opacity, duration: 200 },
    });
  }, [reducedMotion]);

  // New mail on top. Deep in the list FlashList keeps what is on screen where it is
  // (maintainVisibleContentPosition, its default). At the top that would hide the new
  // row above the first one, so there the list is allowed to move.
  useEffect(() => {
    let head = client.cache.getState(query).ids[0];
    let count = client.cache.getState(query).ids.length;
    return client.cache.subscribe(query, () => {
      const next = client.cache.getState(query).ids;
      const grewOnTop = head !== undefined && next[0] !== head && next.length > count;
      head = next[0];
      count = next.length;
      if (!grewOnTop) return;
      let first = 0;
      try {
        first = listRef.current?.getFirstVisibleIndex() ?? 0;
      } catch {
        return; // not laid out yet
      }
      if (first <= 0) animateNextChange();
    });
  }, [client, query, animateNextChange]);

  /**
   * A filter chip swaps the whole list. FlashList would otherwise keep the row that
   * was first on screen where it is, and that row sits far down in the unfiltered list:
   * the list stays at its top instead.
   */
  const keepTop = useCallback(() => listRef.current?.prepareForLayoutAnimationRender(), []);
  const pickMailbox = useCallback(
    (id: ID) => {
      keepTop();
      setMailboxFilter((now) => toggleMailbox(now, id, visibleMailboxes.length, mailboxSets));
    },
    [keepTop, visibleMailboxes.length, mailboxSets],
  );
  const pickSplit = useCallback(
    (id: string | null) => {
      keepTop();
      setSplit(id);
    },
    [keepTop],
  );

  /** Tell core which rows are on screen: it loads the next page and re-checks stale rows from that. */
  const reportViewport = useCallback(() => {
    const list = listRef.current;
    if (!list) return;
    try {
      const range = list.computeVisibleIndices();
      if (range.endIndex >= 0) client.cache.setViewport(query, Math.max(0, range.startIndex), range.endIndex);
    } catch {
      /* not laid out yet */
    }
  }, [client, query]);

  // After a page arrived (or failed, or the list changed) the same rows may still be on
  // screen without any scroll event: report again so paging never waits for a nudge.
  useEffect(() => {
    const timer = setTimeout(reportViewport, 0);
    return () => clearTimeout(timer);
  }, [reportViewport, ids, meta.loadingMore, meta.loaded]);

  const onEndReached = useCallback(() => {
    // setViewport pages too; this fires earlier during a fast fling. A failed page waits for its retry row.
    if (!client.cache.getState(query).loadMoreError) void client.cache.loadMore(query);
  }, [client, query]);

  const columns = useColumns();
  const [current, setCurrent] = useState<ID | null>(null);
  const pane = useMemo<ThreadPane>(() => ({ show: setCurrent }), []);
  const onOpen = useCallback(
    (id: ID) => {
      if (!columns.split) return openThread(router, id, query);
      rememberOrigin(id, query);
      setCurrent(id);
    },
    [columns.split, router, query],
  );

  const onSwipe = useCallback(
    (spec: SwipeSpec, thread: ThreadSummary) => {
      if (spec.removes) animateNextChange();
      actions.swipe(spec, thread);
    },
    [actions, animateNextChange],
  );

  const scamCheck = useSingleton("hub")?.capabilities.includes("scamCheck") ?? false;
  const ctx = useMemo<ThreadRowContext>(
    () => ({
      myEmails,
      mailboxColors,
      tags,
      dates,
      density: settings.density,
      showMailboxColors: mailboxColors.size > 1 && !params.mailbox && !view.startsWith("folder:"),
      scamCheck,
      view,
    }),
    [myEmails, mailboxColors, tags, dates, settings.density, params.mailbox, view, scamCheck],
  );

  const env = useMemo<ThreadListEnv>(
    () => ({ query, ctx, swipeLeft: settings.swipeLeft, swipeRight: settings.swipeRight, selection, onOpen, onSwipe, current: columns.split ? current : null }),
    [query, ctx, settings.swipeLeft, settings.swipeRight, selection, onOpen, onSwipe, columns.split, current],
  );

  const renderItem = useCallback(({ item }: { item: ID }) => <ThreadListRow id={item} env={env} />, [env]);
  const getItemType = useCallback((id: ID) => threadRowType(client.store.get("thread", id)), [client]);

  const onRefresh = useCallback(() => {
    setRefreshing(true);
    void refreshList(client, query)
      .then((r) => setRefreshFailed(!r.ok))
      .finally(() => setRefreshing(false));
  }, [client, query]);

  // Android back leaves selection mode first.
  useFocusEffect(
    useCallback(() => {
      if (!selecting) return;
      const sub = BackHandler.addEventListener("hardwareBackPress", () => {
        selection.clear();
        return true;
      });
      return () => sub.remove();
    }, [selecting, selection]),
  );

  /** Run a bulk action on the selection, animate the rows that leave, and end selection mode. */
  const runBulk = useCallback(
    (fn: (ids: ID[]) => void, removes: boolean) => {
      const chosen = [...selection.list()];
      if (!chosen.length) return;
      if (removes) animateNextChange();
      fn(chosen);
      selection.clear();
    },
    [selection, animateNextChange],
  );

  const header = useMemo(
    () => (
      <View>
        {scope ? (
          <Text variant="subhead" tone="secondary" numberOfLines={1} style={styles.scope}>
            {scope}
          </Text>
        ) : null}
        <ListStatus query={query} refreshFailed={refreshFailed || !!meta.refreshError} />
        <ConnectionBanner />
        {showSplits ? <SplitChips splits={splits} selected={split} onSelect={pickSplit} space={query.space} mailbox={query.mailbox} /> : null}
        {filterable && visibleMailboxes.length > 1 ? <MailboxChips mailboxes={visibleMailboxes} selected={mailboxFilter} onSelect={pickMailbox} /> : null}
      </View>
    ),
    [scope, query, refreshFailed, meta.refreshError, showSplits, splits, split, filterable, visibleMailboxes, mailboxFilter, pickMailbox, pickSplit],
  );

  const empty = useMemo(() => <ListEmpty query={query} meta={meta} />, [query, meta]);
  const footer = useMemo(
    () => <ListFooter query={query} meta={meta} bottomSpace={selecting ? BULK_BAR + insets.bottom + space.xxl : insets.bottom + space.xxl} />,
    [query, meta, selecting, insets.bottom],
  );
  const refreshControl = useMemo(() => <RefreshControl refreshing={refreshing} onRefresh={onRefresh} tintColor={p.textSecondary} />, [refreshing, onRefresh, p.textSecondary]);
  const listStyle = useMemo(() => ({ backgroundColor: p.background }), [p.background]);

  // A swipe to the right on a row belongs to the row's action. On iOS 26 the system's
  // "swipe back from anywhere" would compete with it, so it is left to the screen edge.
  const rowsSwipeRight = settings.swipeRight !== "none";

  const column = (
    <>
      <FlashList
        ref={listRef}
        data={ids}
        keyExtractor={keyOf}
        renderItem={renderItem}
        getItemType={getItemType}
        contentInsetAdjustmentBehavior="automatic"
        ListHeaderComponent={header}
        ListEmptyComponent={empty}
        ListFooterComponent={footer}
        onViewableItemsChanged={reportViewport}
        viewabilityConfig={VIEWABILITY}
        onMomentumScrollEnd={reportViewport}
        onScrollEndDrag={reportViewport}
        onEndReached={onEndReached}
        onEndReachedThreshold={1.5}
        refreshControl={refreshControl}
        style={listStyle}
      />
      {selecting ? <BulkBar view={view} selection={selection} actions={actions} run={runBulk} /> : null}
    </>
  );

  return (
    <>
      <ListHeader title={title} view={view} query={query} selection={selection} actions={actions} fullScreenBack={!rowsSwipeRight} split={columns.split} sidebar={columns.sidebar} />
      {columns.split ? (
        <View style={styles.columns}>
          <View style={{ width: columns.listWidth, borderRightWidth: StyleSheet.hairlineWidth, borderRightColor: p.separator }}>{column}</View>
          <View style={[styles.detail, { backgroundColor: p.background }]}>
            {current ? <ThreadScreen key={current} id={current} pane={pane} /> : <EmptyState icon="mail" title={t("No conversation selected")} />}
          </View>
        </View>
      ) : (
        column
      )}
    </>
  );
}

/** Report as soon as a row has been on screen for a moment; half-visible rows count. */
const VIEWABILITY = { minimumViewTime: 120, itemVisiblePercentThreshold: 1 } as const;

// ─────────────────────────────────────────────────────────────── header ──

/**
 * The navigation header. Its own component so that the count in the title
 * ("3 selected") follows the selection without re-rendering the list screen.
 * The large title stays on in selection mode: switching it off made every row
 * jump under the finger.
 */
const ListHeader = memo(function ListHeader({
  title,
  view,
  query,
  selection,
  actions,
  fullScreenBack,
  split,
  sidebar,
}: {
  title: string;
  view: ViewId;
  query: ThreadListQuery;
  selection: SelectionStore;
  actions: ThreadActions;
  fullScreenBack: boolean;
  split: boolean;
  sidebar: boolean;
}) {
  const router = useRouter();
  const client = useClient();
  const selecting = useSelecting(selection);
  const selected = useSelectedIds(selection);
  const meta = useListMeta(query);

  const allSelected = meta.count > 0 && selected.length >= meta.count;
  const selectAll = () => {
    haptic.selection();
    selection.set(allSelected ? [] : client.cache.getState(query).ids);
  };

  const openMenu = () => {
    const folderIds = readableFolders(client.store, query);
    actionSheet({
      options: [
        { label: t("Select conversations"), onPress: () => selection.begin() },
        ...(folderIds.length
          ? [
              {
                label: t("Mark all as read"),
                onPress: () =>
                  actionSheet({
                    title: t("Mark everything in {folder} as read?", { folder: title }),
                    message: t("This includes conversations that are not loaded yet."),
                    options: [{ label: t("Mark all as read"), onPress: () => actions.markFoldersRead(folderIds, title) }],
                  }),
              },
            ]
          : []),
      ],
    });
  };

  return (
    <Stack.Screen
      options={{
        title: selecting ? (selected.length ? t("{n} selected", { n: formatCount(selected.length) }) : t("Select conversations")) : title,
        // A large title over two columns belongs to neither; beside the sidebar there is nothing to go back to.
        headerLargeTitleEnabled: Platform.OS === "ios" && !split,
        headerBackVisible: !selecting && !sidebar,
        gestureEnabled: !selecting && !sidebar,
        fullScreenGestureEnabled: fullScreenBack,
        headerLeft: selecting
          ? () => <TextButton title={allSelected ? t("Deselect all") : meta.hasMore ? t("Select first {n}", { n: formatCount(meta.count) }) : t("Select all")} onPress={selectAll} disabled={meta.count === 0} />
          : undefined,
        headerRight: () =>
          selecting ? (
            <TextButton title={t("Done")} bold onPress={() => selection.clear()} />
          ) : (
            <View style={styles.headerRight}>
              <HeaderButton icon="moreCircle" label={t("More actions for {folder}", { folder: title })} onPress={openMenu} />
              <HeaderButton icon="search" label={t("Search {folder}", { folder: title })} onPress={() => router.push(searchHref(query))} />
              <HeaderButton icon="compose" label={t("New message")} onPress={() => router.push("/compose")} />
            </View>
          ),
      }}
    />
  );
});

/** Folders whose messages "Mark all as read" covers for this list (none: the action is not offered). */
function readableFolders(store: EntityStore, query: ThreadListQuery): ID[] {
  if (query.split) return [];
  if (query.view.startsWith("folder:")) return [query.view.slice(7)];
  if (query.view !== "inbox") return [];
  const scope = query.space ? store.get("space", query.space) : undefined;
  const only = queryMailboxIds(query.mailbox);
  const out: ID[] = [];
  for (const f of store.values("folder")) {
    if (f.role !== "inbox") continue;
    if (only.length && !only.includes(f.mailboxId)) continue;
    if (scope && !scope.mailboxIds.includes(f.mailboxId)) continue;
    out.push(f.id);
  }
  return out;
}

// ──────────────────────────────────────────────────────────────── chips ──

/**
 * The counts behind the section chips. The synced ones cover every account, so a
 * list narrowed to one account (or a few) asks the Hub for its own.
 */
function useListCounts(space?: ID, mailbox?: string): Counts | null {
  const client = useClient();
  const all = useSingleton("counts");
  const [narrow, setNarrow] = useState<{ key: string; counts: Counts } | null>(null);
  const key = mailbox ? `${space ?? ""}|${mailbox}` : null;
  useEffect(() => {
    if (!key) return;
    let stale = false;
    client.api.counts({ space, mailbox }).then(
      (counts) => {
        if (!stale) setNarrow({ key, counts });
      },
      () => undefined,
    );
    return () => {
      stale = true;
    };
    // `all` changes whenever the synced counts do: ask again then.
  }, [client, key, space, mailbox, all]);
  if (!key) return all;
  return narrow?.key === key ? narrow.counts : null;
}

const SplitChips = memo(function SplitChips({
  splits,
  selected,
  onSelect,
  space,
  mailbox,
}: {
  splits: Split[];
  selected: string | null;
  onSelect: (id: string | null) => void;
  space?: ID;
  mailbox?: string;
}) {
  const counts = useListCounts(space, mailbox);
  return (
    // scrollsToTop off: with a second scroll view claiming it, tapping the status bar would do nothing.
    <ScrollView horizontal scrollsToTop={false} showsHorizontalScrollIndicator={false} contentContainerStyle={styles.chips} accessibilityRole="tablist">
      <Chip
        label={t("All")}
        selected={!selected}
        onPress={() => {
          haptic.selection();
          onSelect(null);
        }}
      />
      {splits
        .filter((s) => s.enabled)
        .map((s) => {
          const unread = counts?.splits[s.id]?.unread ?? 0;
          return (
            <Chip
              key={s.id}
              label={unread > 0 ? `${s.name} ${formatCount(unread)}` : s.name}
              accessibilityLabel={unread > 0 ? t("{name}, {n} unread", { name: s.name, n: formatCount(unread) }) : s.name}
              selected={selected === s.id}
              onPress={() => {
                haptic.selection();
                onSelect(selected === s.id ? null : s.id);
              }}
            />
          );
        })}
    </ScrollView>
  );
});

const MailboxChips = memo(function MailboxChips({ mailboxes, selected, onSelect }: { mailboxes: MailboxChip[]; selected: readonly ID[]; onSelect: (id: ID) => void }) {
  return (
    <ScrollView horizontal scrollsToTop={false} showsHorizontalScrollIndicator={false} contentContainerStyle={styles.chips}>
      {mailboxes.map((m) => (
        <Chip
          key={m.id}
          label={chipLabel(m.email, mailboxes)}
          color={m.color}
          selected={selected.includes(m.id)}
          accessibilityLabel={selected.length && !selected.includes(m.id) ? t("Also {email}", { email: m.email }) : t("Only {email}", { email: m.email })}
          onPress={() => {
            haptic.selection();
            onSelect(m.id);
          }}
        />
      ))}
    </ScrollView>
  );
});

/** Shortest distinctive label for a mailbox chip: the domain, or the full address when domains repeat. */
function chipLabel(email: string, all: { email: string }[]): string {
  const domain = email.split("@")[1] ?? email;
  const clash = all.filter((m) => m.email.split("@")[1] === domain).length > 1;
  return clash ? email : domain;
}

const styles = StyleSheet.create({
  columns: { flex: 1, flexDirection: "row" },
  detail: { flex: 1, justifyContent: "center" },
  headerRight: { flexDirection: "row", gap: 2 },
  scope: { paddingHorizontal: space.lg, paddingBottom: 2 },
  chips: { gap: space.sm, paddingHorizontal: space.lg, paddingVertical: 6 },
});
