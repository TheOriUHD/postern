import { replaceCurrentToken, SEARCH_OPERATORS } from "@postern/core";
import type { ID, SearchSuggestion, ThreadSummary } from "@postern/protocol";
import { FlashList, type FlashListRef } from "@shopify/flash-list";
import { Stack, useFocusEffect, useLocalSearchParams, useNavigation, useRouter } from "expo-router";
import { memo, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { BackHandler, LayoutAnimation, Platform, Pressable, ScrollView, StyleSheet, View, type NativeSyntheticEvent } from "react-native";
import { useReducedMotion } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import type { SearchBarCommands, SearchBarProps } from "react-native-screens";

import { BULK_BAR, BulkBar } from "@/components/BulkBar";
import { Icon, type IconName } from "@/components/Icon";
import { ListEmpty, ListFooter } from "@/components/ListChrome";
import { useSnackbarInset } from "@/components/Snackbar";
import type { SwipeSpec } from "@/components/SwipeableRow";
import { ThreadListRow, type ThreadListEnv } from "@/components/ThreadListRow";
import { threadRowType, type ThreadRowContext } from "@/components/ThreadRow";
import { Chip, Text, TextButton } from "@/components/ui";
import { useThreadActions } from "@/data/actions";
import { useClient } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { useCollection, useListIds, useListMeta, useMailboxColors, useMyEmails, useSettings, useStableQuery, useSingleton } from "@/data/hooks";
import { forgetSearches, rememberSearch, useRecentSearches } from "@/data/recentSearches";
import { scopeLabel, scopeTerms, type SearchScope } from "@/data/searchScope";
import { SelectionStore, useSelectedIds, useSelecting } from "@/data/selection";
import { openThread } from "@/data/threadNav";
import { haptic } from "@/lib/haptics";
import { formatCount, t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, space } from "@/theme/tokens";

/** Plain-language filters for the start screen; each adds its operator to the query. */
const FILTERS: { label: string; op: string; icon: IconName }[] = [
  { label: t("Unread"), op: "is:unread", icon: "markUnread" },
  { label: t("Starred"), op: "is:starred", icon: "starred" },
  { label: t("With attachments"), op: "has:attachment", icon: "attach" },
  { label: t("From VIPs"), op: "is:vip", icon: "vip" },
  { label: t("Last 7 days"), op: "newer_than:7d", icon: "calendarClock" },
  { label: t("Invitations"), op: "has:invite", icon: "calendar" },
];
const KIND_ICON: Record<SearchSuggestion["kind"], IconName> = { contact: "person", folder: "folder", tag: "tag", operator: "filter" };

/** Pause after the last keystroke before a search runs (each one is a full-text search). */
const SEARCH_AFTER_MS = 500;
const SUGGEST_AFTER_MS = 180;

const keyOf = (id: ID) => id;
const NO_SUGGESTIONS: SearchSuggestion[] = [];

export default function Search() {
  const client = useClient();
  const router = useRouter();
  const p = usePalette();
  const params = useLocalSearchParams<{ q?: string; scopeView?: string; scopeMailbox?: string; scopeSpace?: string }>();
  const bar = useRef<SearchBarCommands>(null);
  // What is in the search field, and what was last searched for. Results stay on screen
  // (dimmed) while the next query is typed; nothing flips between two screens.
  const [q, setQ] = useState(params.q ?? "");
  const [submitted, setSubmitted] = useState(params.q?.trim() ?? "");
  // Suggestions belong to the text they were asked for: once the text changes they are gone.
  const [suggested, setSuggested] = useState<{ for: string; list: SearchSuggestion[] }>({ for: "", list: [] });
  const suggestions = suggested.for === q ? suggested.list : NO_SUGGESTIONS;
  const [scoped, setScoped] = useState(!!(params.scopeView || params.scopeMailbox || params.scopeSpace));
  const [showOperators, setShowOperators] = useState(false);
  const recent = useRecentSearches();
  // One selection for the results; the header shows its count.
  const selection = useMemo(() => new SelectionStore(), []);

  // Opened to search: the field takes focus once the screen has slid in (the search bar's own
  // autoFocus runs before the native bar exists and was ignored). A screen opened with a query
  // shows its results instead.
  const navigation = useNavigation();
  const wantsFocus = useRef(!params.q);
  useEffect(() => {
    if (!wantsFocus.current) return;
    const focus = () => {
      if (!wantsFocus.current) return;
      wantsFocus.current = false;
      bar.current?.focus();
    };
    // Also after a while, in case no transition event comes (opened without animation).
    const fallback = setTimeout(focus, 650);
    const off = (navigation as unknown as { addListener: (e: "transitionEnd", cb: (ev: { data?: { closing?: boolean } }) => void) => () => void }).addListener("transitionEnd", (ev) => {
      if (!ev.data?.closing) focus();
    });
    return () => {
      clearTimeout(fallback);
      off();
    };
  }, [navigation]);

  // A new ?q= (deep link, "search this sender") replaces the current query.
  const [paramQ, setParamQ] = useState(params.q);
  if (params.q !== paramQ) {
    setParamQ(params.q);
    setQ(params.q ?? "");
    setSubmitted(params.q?.trim() ?? "");
  }
  useEffect(() => {
    if (!params.q) return;
    const timer = setTimeout(() => bar.current?.setText(params.q ?? ""), 0);
    return () => clearTimeout(timer);
  }, [params.q]);

  const scope: SearchScope = useMemo(
    () => (scoped ? { view: params.scopeView, mailbox: params.scopeMailbox, space: params.scopeSpace } : {}),
    [scoped, params.scopeView, params.scopeMailbox, params.scopeSpace],
  );
  const scopeText = scoped ? scopeLabel(scope, client.store) : null;
  const scopePrefix = scopeTerms(scope, client.store).join(" ");
  const full = submitted ? [scopePrefix, submitted].filter(Boolean).join(" ") : "";
  const stale = q.trim() !== submitted;

  // Suggestions for the word being typed: the old ones go at once, new ones come after a pause.
  useEffect(() => {
    const text = q.trim();
    if (!text) return;
    const ctrl = new AbortController();
    const timer = setTimeout(() => {
      client.api.search
        .suggest(q, ctrl.signal)
        .then((r) => {
          if (!ctrl.signal.aborted) setSuggested({ for: q, list: r.suggestions.slice(0, 8) });
        })
        .catch(() => undefined);
    }, SUGGEST_AFTER_MS);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  }, [client, q]);

  // Search once typing pauses and the query looks complete ("from:" alone is not).
  // Leaving a query cancels its requests (core drops a search nobody waits for).
  useEffect(() => {
    const trimmed = q.trim();
    if (!trimmed || /:\s*$/.test(trimmed)) return;
    const timer = setTimeout(() => setSubmitted(trimmed), SEARCH_AFTER_MS);
    return () => clearTimeout(timer);
  }, [q]);

  const setText = useCallback((text: string, submit: boolean) => {
    setQ(text);
    if (!text.trim()) setSubmitted("");
    bar.current?.setText(text);
    if (submit) setSubmitted(text.trim());
  }, []);

  const applySuggestion = (insert: string) => {
    haptic.selection();
    const next = replaceCurrentToken(q, insert);
    setText(next, !insert.endsWith(":"));
    if (insert.endsWith(":")) bar.current?.focus();
  };

  const addFilter = (op: string) => {
    haptic.selection();
    const has = q.split(/\s+/).includes(op);
    setText(has ? q : `${q.trim()} ${op}`.trim(), true);
  };

  const onChangeText = useCallback((e: NativeSyntheticEvent<{ text: string }>) => {
    const text = e.nativeEvent.text;
    setQ(text);
    // An emptied field is back at the start screen at once.
    if (!text.trim()) setSubmitted("");
  }, []);
  const onSearchButtonPress = useCallback((e: NativeSyntheticEvent<{ text: string }>) => {
    const text = e.nativeEvent.text.trim();
    setSubmitted(text);
    if (text) rememberSearch(client, text);
  }, [client]);

  const searchBar = useMemo<SearchBarProps>(
    () => ({
      ref: bar,
      placeholder: t("Search mail"),
      autoFocus: !params.q,
      autoCapitalize: "none" as const,
      hideWhenScrolling: false,
      obscureBackground: false,
      hideNavigationBar: false,
      placement: "stacked" as const,
      onChangeText,
      onSearchButtonPress,
    }),
    [params.q, onChangeText, onSearchButtonPress],
  );

  const scopeChip = scopeText ? (
    <View style={styles.scopeRow}>
      <Chip
        icon="filter"
        label={t("In {scope}", { scope: scopeText })}
        selected
        accessibilityLabel={t("Searching in {scope}", { scope: scopeText })}
        onRemove={() => {
          haptic.selection();
          setScoped(false);
        }}
      />
    </View>
  ) : null;

  const suggestionRow = suggestions.length ? <SuggestionRow suggestions={suggestions} onPick={applySuggestion} /> : null;

  if (!full) {
    return (
      <>
        <SearchHeader selection={selection} searchBar={searchBar} />
        <ScrollView
          contentInsetAdjustmentBehavior="automatic"
          keyboardShouldPersistTaps="handled"
          keyboardDismissMode={Platform.OS === "ios" ? "interactive" : "on-drag"}
          style={{ backgroundColor: p.background }}
          contentContainerStyle={styles.intro}
        >
          {scopeChip}
          {suggestions.length ? (
            <View>
              {suggestions.map((s) => (
                <Pressable
                  key={`${s.kind}:${s.insert}`}
                  onPress={() => applySuggestion(s.insert)}
                  accessibilityRole="button"
                  accessibilityLabel={s.label}
                  style={({ pressed }) => [styles.listRow, { borderBottomColor: p.separator }, pressed && { backgroundColor: p.fill }]}
                >
                  <Icon name={KIND_ICON[s.kind]} size={18} color={p.textSecondary} />
                  <View style={styles.flex}>
                    <Text variant="body" numberOfLines={1}>
                      {s.label}
                    </Text>
                    {s.insert !== s.label ? (
                      <Text variant="footnote" tone="secondary" numberOfLines={1}>
                        {s.insert}
                      </Text>
                    ) : null}
                  </View>
                </Pressable>
              ))}
            </View>
          ) : null}

          <Text variant="footnote" tone="secondary" style={styles.introLabel} accessibilityRole="header">
            {t("Filters")}
          </Text>
          <View style={styles.chips}>
            {FILTERS.map((f) => (
              <Chip key={f.op} icon={f.icon} label={f.label} onPress={() => addFilter(f.op)} />
            ))}
          </View>

          {recent.length ? (
            <>
              <View style={styles.sectionHead}>
                <Text variant="footnote" tone="secondary" accessibilityRole="header">
                  {t("Recent searches")}
                </Text>
                <TextButton title={t("Clear")} onPress={() => forgetSearches(client)} />
              </View>
              {recent.map((r) => (
                <Pressable
                  key={r}
                  onPress={() => setText(r, true)}
                  accessibilityRole="button"
                  accessibilityLabel={t("Search again for {query}", { query: r })}
                  style={({ pressed }) => [styles.listRow, { borderBottomColor: p.separator }, pressed && { backgroundColor: p.fill }]}
                >
                  <Icon name="history" size={18} color={p.textSecondary} />
                  <Text variant="body" numberOfLines={1} style={styles.flex}>
                    {r}
                  </Text>
                </Pressable>
              ))}
            </>
          ) : null}

          <Pressable
            onPress={() => setShowOperators((v) => !v)}
            accessibilityRole="button"
            accessibilityState={{ expanded: showOperators }}
            style={({ pressed }) => [styles.sectionHead, styles.advanced, pressed && styles.pressed]}
          >
            <Text variant="footnote" tone="secondary" accessibilityRole="header">
              {t("Advanced search")}
            </Text>
            <Icon name={showOperators ? "chevronUp" : "chevronDown"} size={11} color={p.textSecondary} weight="semibold" />
          </Pressable>
          {showOperators
            ? SEARCH_OPERATORS.map((o) => (
                <Pressable
                  key={o.op}
                  onPress={() => applySuggestion(o.op)}
                  accessibilityRole="button"
                  accessibilityLabel={t("{description}: {op}", { description: o.description, op: o.op })}
                  style={({ pressed }) => [styles.listRow, { borderBottomColor: p.separator }, pressed && { backgroundColor: p.fill }]}
                >
                  <View style={styles.flex}>
                    <Text variant="subhead">{o.description}</Text>
                    <Text variant="footnote" tone="accent" weight="600">
                      {o.example}
                    </Text>
                  </View>
                </Pressable>
              ))
            : null}
        </ScrollView>
      </>
    );
  }

  return (
    <>
      <SearchHeader selection={selection} searchBar={searchBar} />
      <Results query={full} stale={stale} selection={selection} header={[scopeChip, suggestionRow]} remember={() => rememberSearch(client, submitted)} router={router} />
    </>
  );
}

/** Compact suggestions above the results: they never replace the results. */
const SuggestionRow = memo(function SuggestionRow({ suggestions, onPick }: { suggestions: SearchSuggestion[]; onPick: (insert: string) => void }) {
  return (
    <ScrollView horizontal scrollsToTop={false} keyboardShouldPersistTaps="handled" showsHorizontalScrollIndicator={false} contentContainerStyle={styles.suggestionRow}>
      {suggestions.map((s) => (
        <Chip key={`${s.kind}:${s.insert}`} icon={KIND_ICON[s.kind]} label={s.label} accessibilityLabel={t("Add {label} to the search", { label: s.label })} onPress={() => onPick(s.insert)} />
      ))}
    </ScrollView>
  );
});

function Results({
  query: q,
  stale,
  selection,
  header,
  remember,
  router,
}: {
  query: string;
  stale: boolean;
  selection: SelectionStore;
  header: ReactNode;
  remember: () => void;
  router: ReturnType<typeof useRouter>;
}) {
  const client = useClient();
  const p = usePalette();
  const insets = useSafeAreaInsets();
  const reducedMotion = useReducedMotion();
  const settings = useSettings();
  const actions = useThreadActions();
  const dates = useDateFormat().options;
  const myEmails = useMyEmails();
  const mailboxColors = useMailboxColors();
  const tags = useCollection("tag");
  const query = useStableQuery({ view: "search", q });
  const ids = useListIds(query);
  const meta = useListMeta(query);
  const listRef = useRef<FlashListRef<ID>>(null);

  const selecting = useSelecting(selection);
  useEffect(() => () => selection.clear(), [selection, query]);
  useSnackbarInset(selecting ? BULK_BAR : 0);

  const animateNextChange = useCallback(() => {
    listRef.current?.prepareForLayoutAnimationRender();
    if (reducedMotion) return;
    LayoutAnimation.configureNext({
      duration: 260,
      update: { type: LayoutAnimation.Types.easeInEaseOut },
      delete: { type: LayoutAnimation.Types.easeInEaseOut, property: LayoutAnimation.Properties.opacity, duration: 160 },
    });
  }, [reducedMotion]);

  const reportViewport = useCallback(() => {
    try {
      const range = listRef.current?.computeVisibleIndices();
      if (range && range.endIndex >= 0) client.cache.setViewport(query, Math.max(0, range.startIndex), range.endIndex);
    } catch {
      /* not laid out yet */
    }
  }, [client, query]);
  useEffect(() => {
    const timer = setTimeout(reportViewport, 0);
    return () => clearTimeout(timer);
  }, [reportViewport, ids, meta.loadingMore, meta.loaded]);

  const onOpen = useCallback(
    (id: ID) => {
      remember();
      openThread(router, id, query);
    },
    [remember, router, query],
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
    () => ({ myEmails, mailboxColors, tags, dates, density: settings.density, showMailboxColors: mailboxColors.size > 1, view: "search", scamCheck }),
    [myEmails, mailboxColors, tags, dates, settings.density, scamCheck],
  );
  const env = useMemo<ThreadListEnv>(
    () => ({ query, ctx, swipeLeft: settings.swipeLeft, swipeRight: settings.swipeRight, selection, onOpen, onSwipe }),
    [query, ctx, settings.swipeLeft, settings.swipeRight, selection, onOpen, onSwipe],
  );
  const renderItem = useCallback(({ item }: { item: ID }) => <ThreadListRow id={item} env={env} />, [env]);
  const getItemType = useCallback((id: ID) => threadRowType(client.store.get("thread", id)), [client]);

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

  const count =
    meta.loaded && meta.count > 0
      ? meta.count === 1 && !meta.hasMore
        ? t("{n} conversation", { n: "1" })
        : t("{n} conversations", { n: `${formatCount(meta.count)}${meta.hasMore ? "+" : ""}` })
      : null;
  const listHeader = (
    <View>
      {header}
      {count ? (
        <Text variant="footnote" tone="secondary" style={styles.count} accessibilityLiveRegion="polite">
          {count}
        </Text>
      ) : null}
    </View>
  );

  return (
    <>
      <View style={[styles.flex, stale && styles.stale]}>
        <FlashList
          ref={listRef}
          data={ids}
          keyExtractor={keyOf}
          renderItem={renderItem}
          getItemType={getItemType}
          contentInsetAdjustmentBehavior="automatic"
          keyboardDismissMode={Platform.OS === "ios" ? "interactive" : "on-drag"}
          keyboardShouldPersistTaps="handled"
          onViewableItemsChanged={reportViewport}
          viewabilityConfig={VIEWABILITY}
          onMomentumScrollEnd={reportViewport}
          ListHeaderComponent={listHeader}
          ListEmptyComponent={<ListEmpty query={query} meta={meta} searching />}
          ListFooterComponent={<ListFooter query={query} meta={meta} bottomSpace={(selecting ? BULK_BAR : 0) + insets.bottom + space.xxl} />}
          style={{ backgroundColor: p.background }}
        />
      </View>
      {selecting ? <BulkBar view="search" selection={selection} actions={actions} run={runBulk} /> : null}
    </>
  );
}

const VIEWABILITY = { minimumViewTime: 120, itemVisiblePercentThreshold: 1 } as const;

/** Title and buttons; in selection mode the count and "Done". The search field stays. */
const SearchHeader = memo(function SearchHeader({ selection, searchBar }: { selection: SelectionStore; searchBar: SearchBarProps }) {
  const selecting = useSelecting(selection);
  const selected = useSelectedIds(selection);
  return (
    <Stack.Screen
      options={{
        title: selecting ? (selected.length ? t("{n} selected", { n: formatCount(selected.length) }) : t("Select conversations")) : t("Search"),
        headerBackVisible: !selecting,
        gestureEnabled: !selecting,
        headerSearchBarOptions: searchBar,
        headerRight: selecting ? () => <TextButton title={t("Done")} bold onPress={() => selection.clear()} /> : undefined,
      }}
    />
  );
});

const styles = StyleSheet.create({
  flex: { flex: 1 },
  pressed: { opacity: 0.5 },
  stale: { opacity: 0.55 },
  intro: { paddingBottom: 40 },
  scopeRow: { flexDirection: "row", paddingHorizontal: space.lg, paddingTop: space.sm, paddingBottom: space.xs },
  introLabel: { marginHorizontal: space.xl, marginTop: space.lg, marginBottom: space.sm },
  sectionHead: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: space.xs, marginHorizontal: space.xl, marginTop: space.lg, minHeight: MIN_TOUCH },
  advanced: { justifyContent: "flex-start" },
  chips: { flexDirection: "row", flexWrap: "wrap", gap: space.sm, paddingHorizontal: space.lg },
  listRow: { flexDirection: "row", alignItems: "center", gap: space.md, paddingHorizontal: space.xl, paddingVertical: 10, minHeight: MIN_TOUCH, borderBottomWidth: StyleSheet.hairlineWidth },
  suggestionRow: { gap: space.sm, paddingHorizontal: space.lg, paddingVertical: 6 },
  count: { marginHorizontal: space.xl, marginVertical: space.sm },
});
