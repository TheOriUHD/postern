import { UNIFIED_VIEWS, type EntityStore, type StoreKey } from "@postern/core";
import type { Counts, Folder, FolderRole, ID, Space, Tag } from "@postern/protocol";
import { FlashList } from "@shopify/flash-list";
import { Stack, useFocusEffect, useNavigation, useRouter, type Href } from "expo-router";
import { memo, useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { Pressable, ScrollView, StyleSheet, View, useWindowDimensions } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { ConnectionBanner } from "@/components/ConnectionBanner";
import { HubOfflineBanner } from "@/components/HubOfflineBanner";
import { Icon, type IconName } from "@/components/Icon";
import { Button, Chip, CountBadge, Dot, HeaderButton, Text } from "@/components/ui";
import { useClient, useIsDemo } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { mailboxHealth, mailboxNeedsAttention } from "@/data/health";
import { useConnection, useList, useSettings, useSingleton, useStoreSelect } from "@/data/hooks";
import { usePref } from "@/data/prefs";
import { BUILTIN_VIEWS, compareFolders, folderIcon } from "@/data/views";
import { haptic } from "@/lib/haptics";
import { useColumns } from "@/lib/columns";
import { formatCount, plural, t } from "@/lib/i18n";
import { bySortOrder } from "@/lib/sort";
import { updatedText } from "@/lib/syncLabel";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";

/**
 * Clients that already opened the Inbox once. Consumed at mount, whether or not
 * this screen is focused: a cold start arrives with the Inbox already on top
 * (see +native-intent), and going back to Mailboxes must not push it again.
 * The client stays the same across restarts of the mail service on this device.
 */
const autoOpened = new WeakSet<object>();

// ───────────────────────────────────────────── what the screen subscribes to ──

interface MailboxInfo {
  id: ID;
  email: string;
  name: string;
  color: string;
  /** The provider ("Gmail", "IMAP"), or how far a first download / connection has got. */
  subtitle: string;
  /** Why the mailbox can't update (warn / error), in a sentence; null when it can. */
  problem: string | null;
  tone: "info" | "warn" | "error" | null;
  attention: boolean;
}

interface FolderInfo {
  id: ID;
  name: string;
  role: FolderRole;
  depth: number;
  unread: number;
}

const UNREAD_VIEWS = new Set<string>(["inbox", "starred", "snoozed", "followups", "screener"]);

const MAILBOX_KEYS: readonly StoreKey[] = ["mailbox"];
const FOLDER_KEYS: readonly StoreKey[] = ["folder"];
const OUTBOX_KEYS: readonly StoreKey[] = ["outbox"];
const DRAFT_KEYS: readonly StoreKey[] = ["draft"];

function selectMailboxes(store: EntityStore): MailboxInfo[] {
  return store
    .list("mailbox")
    .sort(bySortOrder)
    .map((m) => {
      const h = mailboxHealth(m);
      return {
        id: m.id,
        email: m.email,
        name: m.displayName || m.email,
        color: m.color,
        subtitle: h && h.tone === "info" ? h.label : m.providerLabel,
        problem: h && h.tone !== "info" ? h.label : null,
        tone: h ? h.tone : null,
        attention: mailboxNeedsAttention(m),
      };
    });
}

function sameMailboxes(a: MailboxInfo[], b: MailboxInfo[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    const x = a[i]!;
    const y = b[i]!;
    if (x.id !== y.id || x.email !== y.email || x.name !== y.name || x.color !== y.color || x.subtitle !== y.subtitle || x.problem !== y.problem || x.tone !== y.tone || x.attention !== y.attention) return false;
  }
  return true;
}

const selectDraftCount = (store: EntityStore) => store.size("draft");

function selectOutbox(store: EntityStore): { scheduled: number; failed: number } {
  let scheduled = 0;
  let failed = 0;
  for (const o of store.values("outbox")) {
    if (o.status === "failed") failed++;
    else if (o.status === "scheduled" && !o.isUndoWindow) scheduled++;
  }
  return { scheduled, failed };
}
const sameOutbox = (a: { scheduled: number; failed: number }, b: { scheduled: number; failed: number }) => a.scheduled === b.scheduled && a.failed === b.failed;

/** Folders of the expanded mailboxes only, in the one folder order. */
function makeFolderSelector(expanded: readonly ID[]): (store: EntityStore) => Map<ID, FolderInfo[]> {
  const wanted = new Set(expanded);
  return (store) => {
    const out = new Map<ID, FolderInfo[]>();
    if (!wanted.size) return out;
    const lists = new Map<ID, Folder[]>();
    for (const f of store.values("folder")) {
      if (!wanted.has(f.mailboxId) || f.hidden || !f.selectable) continue;
      const list = lists.get(f.mailboxId) ?? [];
      list.push(f);
      lists.set(f.mailboxId, list);
    }
    for (const [mid, list] of lists) {
      list.sort(compareFolders);
      out.set(
        mid,
        list.map((f) => {
          let depth = 0;
          let cur = f.parentId ? store.get("folder", f.parentId) : undefined;
          while (cur && depth < 6) {
            depth++;
            cur = cur.parentId ? store.get("folder", cur.parentId) : undefined;
          }
          return { id: f.id, name: f.name, role: f.role, depth, unread: f.role === "spam" || f.role === "drafts" || f.role === "trash" ? 0 : f.unreadCount };
        }),
      );
    }
    return out;
  };
}

function sameFolders(a: Map<ID, FolderInfo[]>, b: Map<ID, FolderInfo[]>): boolean {
  if (a.size !== b.size) return false;
  for (const [k, x] of a) {
    const y = b.get(k);
    if (!y || x.length !== y.length) return false;
    for (let i = 0; i < x.length; i++) {
      const f = x[i]!;
      const g = y[i]!;
      if (f.id !== g.id || f.name !== g.name || f.depth !== g.depth || f.unread !== g.unread || f.role !== g.role) return false;
    }
  }
  return true;
}

// ───────────────────────────────────────────────────────────── rows ──

type Item =
  | { kind: "row"; key: string; icon?: IconName; dot?: string; title: string; count: number; spoken?: string; href?: Href; first: boolean; last: boolean; indent?: number; emphasize?: boolean; warn?: boolean }
  | { kind: "mailbox"; key: string; mailbox: MailboxInfo; unread: number; collapsed: boolean }
  | { kind: "note"; key: string; mailboxId: ID; text: string; tone: "warn" | "error" }
  | { kind: "label"; key: string; title: string };

function groupRows(rows: Omit<Extract<Item, { kind: "row" }>, "kind" | "first" | "last">[]): Item[] {
  return rows.map((r, i) => ({ ...r, kind: "row" as const, first: i === 0, last: i === rows.length - 1 }));
}

// ─────────────────────────────────────────────────────────── screen ──

export default function Mailboxes() {
  const client = useClient();
  const router = useRouter();
  const { sidebar } = useColumns();
  const { width } = useWindowDimensions();
  const navigation = useNavigation();

  // The Inbox at launch after a fresh sign-in (a cold start is seeded with it already, so this
  // screen mounts underneath and only marks itself). It has to be decided on mount: on the
  // first focus it would be the Back from that Inbox, which would open it again.
  const openInbox = useCallback(() => {
    if (navigation.isFocused()) router.push({ pathname: "/list/[view]", params: { view: "inbox", initial: "1" } });
  }, [router, navigation]);
  useEffect(() => {
    if (autoOpened.has(client)) return;
    autoOpened.add(client);
    if (!sidebar) openInbox();
  }, [client, sidebar, openInbox]);
  // Beside the sidebar this screen only repeats it, so the Inbox always covers it there.
  useFocusEffect(
    useCallback(() => {
      if (sidebar) openInbox();
    }, [sidebar, openInbox]),
  );

  const open = useCallback((href: Href) => router.push(href), [router]);

  return (
    <>
      <Stack.Screen
        options={{
          headerLeft: () => <HeaderButton icon="settings" label={t("Settings")} onPress={() => router.push("/settings")} />,
          headerRight: () => (
            <View style={styles.headerRight}>
              <HeaderButton icon="search" label={t("Search")} onPress={() => router.push("/search")} />
              <HeaderButton icon="compose" label={t("New message")} onPress={() => router.push("/compose")} />
            </View>
          ),
        }}
      />
      {/* A row of mailboxes across a whole iPad is mostly gap: held to a readable width. */}
      <MailboxList onOpen={open} gutter={Math.max(0, Math.round((width - 680) / 2))} />
    </>
  );
}

/** The places mail can be: the Mailboxes screen on a phone, the sidebar where there is room. */
export function MailboxList({ onOpen: open, current, gutter = 0 }: { onOpen: (href: Href) => void; current?: string; gutter?: number }) {
  const client = useClient();
  const router = useRouter();
  const p = usePalette();
  const insets = useSafeAreaInsets();
  const demo = useIsDemo();
  const [spaceId, setSpaceId] = usePref("spaceId");
  const [collapsed, setCollapsed] = usePref("collapsed");
  const spaces = useList("space", bySortOrder);
  const allMailboxes = useStoreSelect(selectMailboxes, MAILBOX_KEYS, sameMailboxes);
  const tags = useList("tag", bySortOrder);
  const counts = useSingleton("counts");
  const settings = useSettings();
  const draftCount = useStoreSelect(selectDraftCount, DRAFT_KEYS);
  const outbox = useStoreSelect(selectOutbox, OUTBOX_KEYS, sameOutbox);

  const space = spaces.find((s) => s.id === spaceId) ?? null;
  const mailboxes = useMemo(() => (space ? allMailboxes.filter((m) => space.mailboxIds.includes(m.id)) : allMailboxes), [space, allMailboxes]);
  const expanded = useMemo(() => mailboxes.filter((m) => collapsed[`mb:${m.id}`] === false).map((m) => m.id), [mailboxes, collapsed]);
  const expandedKey = expanded.join(",");
  // The selector (and its subscription) changes only when the set of expanded mailboxes does.
  const folderSelector = useMemo(() => makeFolderSelector(expandedKey ? expandedKey.split(",") : []), [expandedKey]);
  const folders = useStoreSelect(folderSelector, FOLDER_KEYS, sameFolders);

  useEffect(() => {
    client.sync.setCountsScope({ space: spaceId ?? undefined });
  }, [client, spaceId]);

  const toggle = useCallback(
    (id: ID) => {
      haptic.selection();
      const key = `mb:${id}`;
      setCollapsed({ ...collapsed, [key]: !(collapsed[key] ?? true) });
    },
    [collapsed, setCollapsed],
  );

  const items = useMemo<Item[]>(
    () => buildItems({ space, mailboxes, folders, tags, counts, collapsed, screener: settings.screener, draftCount, outbox }),
    [space, mailboxes, folders, tags, counts, collapsed, settings.screener, draftCount, outbox],
  );

  // Mailboxes that can't update: the footer must not say "Updated now" over them.
  const troubled = useMemo(() => allMailboxes.filter((m) => m.problem).length, [allMailboxes]);

  const renderItem = useCallback(
    ({ item }: { item: Item }) => {
      switch (item.kind) {
        case "label":
          return <SectionLabel title={item.title} />;
        case "note":
          return <SectionNote text={item.text} tone={item.tone} onPress={() => open({ pathname: "/settings/mailbox/[id]", params: { id: item.mailboxId } })} />;
        case "mailbox":
          return (
            <MailboxHeader
              mailbox={item.mailbox}
              unread={item.unread}
              collapsed={item.collapsed}
              active={current === `inbox|${item.mailbox.id}`}
              onToggle={toggle}
              onOpen={(id) => open({ pathname: "/list/[view]", params: { view: "inbox", mailbox: id } })}
            />
          );
        case "row":
          return (
            <SidebarRow
              icon={item.icon}
              dot={item.dot}
              title={item.title}
              count={item.count}
              spoken={item.spoken}
              href={item.href}
              onOpen={open}
              first={item.first}
              last={item.last}
              indent={item.indent ?? 0}
              emphasize={!!item.emphasize}
              warn={!!item.warn}
              active={current !== undefined && current === placeOf(item.href)}
            />
          );
      }
    },
    [open, toggle, current],
  );

  const header = (
    <View>
      <ConnectionBanner />
      <HubOfflineBanner />
      {spaces.length > 0 ? <SpaceChips spaces={spaces} selected={space?.id ?? null} onSelect={setSpaceId} /> : null}
      {!demo && allMailboxes.length === 0 ? <AddFirstMailbox onAdd={() => router.push("/settings/add-mailbox")} /> : null}
    </View>
  );

  return (
    <FlashList
      data={items}
      extraData={current}
      keyExtractor={keyOf}
      getItemType={typeOf}
      renderItem={renderItem}
      contentInsetAdjustmentBehavior="automatic"
      contentContainerStyle={gutter ? { paddingHorizontal: gutter } : undefined}
      ListHeaderComponent={header}
      ListFooterComponent={<StatusFooter bottom={insets.bottom} troubled={troubled} />}
      style={{ backgroundColor: p.groupedBackground }}
    />
  );
}

/**
 * What the sidebar marks: the same string for a row and for the screen it opens. Only the
 * view and the mailbox count; the chosen space applies to every unified view alike.
 */
export function placeOf(href: Href | undefined): string {
  if (!href) return "";
  if (typeof href === "string") return href;
  const { view, mailbox } = (href.params ?? {}) as { view?: string; mailbox?: string };
  return view ? `${view}|${mailbox ?? ""}` : String(href.pathname);
}

const keyOf = (item: Item) => item.key;
const typeOf = (item: Item) => item.kind;

function buildItems(input: {
  space: Space | null;
  mailboxes: MailboxInfo[];
  folders: Map<ID, FolderInfo[]>;
  tags: Tag[];
  counts: Counts | null;
  collapsed: Record<string, boolean>;
  screener: boolean;
  draftCount: number;
  outbox: { scheduled: number; failed: number };
}): Item[] {
  const { space, mailboxes, folders, tags, counts, collapsed, screener, draftCount, outbox } = input;
  const out: Item[] = [];
  const scope = space ? { space: space.id } : {};
  const views: Parameters<typeof groupRows>[0] = [];
  for (const v of UNIFIED_VIEWS) {
    if (v.id === "screener" && !screener && (counts?.views.screener?.total ?? 0) === 0) continue;
    const c = v.countKey ? counts?.views[v.countKey] : undefined;
    // Same rule as the web sidebar (viewCount): unread for these views, no counter for the others.
    const count = UNREAD_VIEWS.has(v.id) ? (c?.unread ?? 0) : 0;
    views.push({ key: `v:${v.id}`, icon: BUILTIN_VIEWS[v.id]?.icon ?? "mail", title: v.label, count, spoken: count ? t("{n} unread", { n: formatCount(count) }) : undefined, emphasize: v.id === "inbox", href: { pathname: "/list/[view]", params: { view: v.id, ...scope } } });
    if (v.id === "sent") {
      views.push({ key: "v:drafts", icon: "drafts", title: t("Drafts"), count: draftCount, spoken: plural(draftCount, "{n} draft", "{n} drafts"), href: "/drafts" });
      if (outbox.scheduled + outbox.failed > 0) views.push({ key: "v:scheduled", icon: "scheduled", title: t("Scheduled"), count: outbox.failed > 0 ? outbox.failed : outbox.scheduled, spoken: outbox.failed > 0 ? plural(outbox.failed, "{n} couldn't be sent", "{n} couldn't be sent") : plural(outbox.scheduled, "{n} item", "{n} items"), warn: outbox.failed > 0, href: "/scheduled" });
    }
  }
  out.push(...groupRows(views));

  for (const m of mailboxes) {
    const isCollapsed = collapsed[`mb:${m.id}`] ?? true;
    out.push({ kind: "mailbox", key: `mb:${m.id}`, mailbox: m, unread: counts?.mailboxes[m.id]?.inboxUnread ?? 0, collapsed: isCollapsed });
    // What is wrong with the mailbox is its section's footer (under its folders when they show).
    const note: Item | null = m.problem && (m.tone === "warn" || m.tone === "error") ? { kind: "note", key: `n:${m.id}`, mailboxId: m.id, text: m.problem, tone: m.tone } : null;
    if (!isCollapsed) {
      const list = folders.get(m.id) ?? [];
      if (!list.length) out.push(...groupRows([{ key: `nf:${m.id}`, icon: "folder", title: t("No folders yet"), count: 0 }]));
      else
        out.push(
          ...groupRows(
            list.map((f) => ({ key: `f:${f.id}`, icon: folderIcon(f.role), title: f.name, indent: f.depth, count: f.unread, spoken: t("{n} unread", { n: formatCount(f.unread) }), href: { pathname: "/list/[view]", params: { view: `folder:${f.id}` } } })),
          ),
        );
    }
    if (note) out.push(note);
  }

  if (tags.length) {
    out.push({ kind: "label", key: "l:tags", title: t("Tags") });
    out.push(...groupRows(tags.map((tag) => {
          const unread = counts?.tags[tag.id]?.unread ?? 0;
          return { key: `t:${tag.id}`, dot: tag.color, title: tag.name, count: unread, spoken: t("{n} unread", { n: formatCount(unread) }), href: { pathname: "/list/[view]", params: { view: `tag:${tag.id}` } } };
        })));
  }
  return out;
}

// ───────────────────────────────────────────────────────────── pieces ──

const SpaceChips = memo(function SpaceChips({ spaces, selected, onSelect }: { spaces: Space[]; selected: ID | null; onSelect: (id: ID | null) => void }) {
  const pick = (id: ID | null) => {
    if (id === selected) return;
    haptic.selection();
    onSelect(id);
  };
  return (
    // scrollsToTop off: a second scroll view claiming it would stop the status-bar tap from scrolling the list.
    <ScrollView horizontal scrollsToTop={false} showsHorizontalScrollIndicator={false} contentContainerStyle={styles.spaces} accessibilityRole="tablist">
      <Chip label={t("All mailboxes")} icon="space" selected={!selected} onPress={() => pick(null)} />
      {spaces.map((s) => (
        <Chip key={s.id} label={s.icon && /\p{Extended_Pictographic}/u.test(s.icon) ? `${s.icon} ${s.name}` : s.name} color={s.color} selected={selected === s.id} onPress={() => pick(s.id)} />
      ))}
    </ScrollView>
  );
});

function AddFirstMailbox({ onAdd }: { onAdd: () => void }) {
  const p = usePalette();
  return (
    <View style={[styles.addCard, { backgroundColor: p.surface }]}>
      <Icon name="mail" size={28} color={p.accent} />
      <Text variant="headline" style={styles.center}>
        {t("Add your first mailbox")}
      </Text>
      <Text variant="subhead" tone="secondary" style={styles.center}>
        {t("Connect a mail account and your conversations show up here.")}
      </Text>
      <Button title={t("Add mailbox")} kind="tinted" onPress={onAdd} style={styles.addButton} />
    </View>
  );
}

function SectionLabel({ title }: { title: string }) {
  return (
    <Text variant="title3" style={styles.sectionLabel} accessibilityRole="header">
      {title}
    </Text>
  );
}

/** A grouped section's footer: why a mailbox can't update. Opens the mailbox's settings. */
function SectionNote({ text, tone, onPress }: { text: string; tone: "warn" | "error"; onPress: () => void }) {
  const p = usePalette();
  return (
    <Pressable onPress={onPress} accessibilityRole="button" accessibilityHint={t("Opens the mailbox's settings")} style={({ pressed }) => [styles.note, pressed && styles.pressed]}>
      <Text variant="footnote" style={{ color: tone === "error" ? p.danger : p.warning }}>
        {text}
      </Text>
    </Pressable>
  );
}

/**
 * "Updated 5 minutes ago" under everything; it keeps counting while the screen is open. It
 * only says that when every mailbox could update: otherwise how many can't.
 */
function StatusFooter({ bottom, troubled }: { bottom: number; troubled: number }) {
  const p = usePalette();
  const demo = useIsDemo();
  const connection = useConnection();
  const fmt = useDateFormat();
  const [, tick] = useState(0);
  useEffect(() => {
    const timer = setInterval(() => tick((n) => n + 1), 30_000);
    return () => clearInterval(timer);
  }, []);
  const text = demo
    ? t("Demo mode · sample mail, nothing is sent")
    : connection.status === "offline"
      ? t("Showing saved mail")
      : troubled > 0
        ? plural(troubled, "{n} mailbox can't update", "{n} mailboxes can't update")
        : connection.syncing
        ? t("Checking for mail…")
        : connection.lastSyncAt
          ? updatedText(new Date(connection.lastSyncAt), fmt)
          : t("Connecting…");
  return (
    <Text variant="footnote" tone="secondary" style={[styles.footer, { marginBottom: bottom + space.xxl }, !demo && connection.status !== "offline" && troubled > 0 && { color: p.warning }]} accessibilityLiveRegion="polite">
      {text}
    </Text>
  );
}

const SidebarRow = memo(function SidebarRow({
  icon,
  dot,
  title,
  count,
  spoken,
  href,
  onOpen,
  first,
  last,
  indent,
  emphasize,
  warn,
  active,
}: {
  icon?: IconName;
  dot?: string;
  title: string;
  count: number;
  spoken?: string;
  href?: Href;
  onOpen: (href: Href) => void;
  first: boolean;
  last: boolean;
  indent: number;
  emphasize: boolean;
  warn: boolean;
  active: boolean;
}) {
  const p = usePalette();
  const leading: ReactNode = dot ? <Dot color={dot} size={12} /> : icon ? <Icon name={icon} size={22} color={warn ? p.danger : p.accent} /> : null;
  return (
    <Pressable
      onPress={href ? () => onOpen(href) : undefined}
      disabled={!href}
      accessibilityRole={href ? "button" : "text"}
      accessibilityState={{ selected: active }}
      accessibilityLabel={count > 0 ? t("{title}, {count}", { title, count: spoken ?? formatCount(count) }) : title}
      android_ripple={{ color: p.fill }}
      style={({ pressed }) => [styles.row, { backgroundColor: pressed ? p.fill : active ? p.accentSoft : p.surface }, first && styles.first, last && styles.last]}
    >
      <View style={[styles.rowIcon, { marginLeft: indent * space.lg }]}>{leading}</View>
      <View style={[styles.rowBody, !last && { borderBottomWidth: StyleSheet.hairlineWidth, borderBottomColor: p.separator }]}>
        <Text variant="body" weight={emphasize ? "600" : "400"} numberOfLines={1} style={styles.flex}>
          {title}
        </Text>
        <CountBadge count={count} />
        {href ? <Icon name="chevronRight" size={13} color={p.textTertiary} weight="semibold" /> : null}
      </View>
    </Pressable>
  );
});

const MailboxHeader = memo(function MailboxHeader({
  mailbox,
  unread,
  collapsed,
  active,
  onToggle,
  onOpen,
}: {
  mailbox: MailboxInfo;
  unread: number;
  collapsed: boolean;
  active: boolean;
  onToggle: (id: ID) => void;
  onOpen: (id: ID) => void;
}) {
  const p = usePalette();
  return (
    <View style={[styles.mbHeader, active && { backgroundColor: p.accentSoft, borderRadius: radius.group }]}>
      <Pressable
        onPress={() => onOpen(mailbox.id)}
        style={({ pressed }) => [styles.mbTitle, pressed && styles.pressed]}
        accessibilityRole="button"
        accessibilityState={{ selected: active }}
        accessibilityLabel={
          unread
            ? t("{name} inbox, {unread} unread, {status}", { name: mailbox.name, unread: formatCount(unread), status: mailbox.problem ?? mailbox.subtitle })
            : t("{name} inbox, {status}", { name: mailbox.name, status: mailbox.problem ?? mailbox.subtitle })
        }
        accessibilityHint={mailbox.attention ? t("This mailbox needs your attention") : undefined}
      >
        <Dot color={mailbox.color} size={10} />
        {/* A section header: the address, and the provider underneath. Trouble is the section's footer. */}
        <View style={styles.flex}>
          <Text variant="headline" numberOfLines={1}>
            {mailbox.email}
          </Text>
          <Text variant="footnote" tone="secondary" numberOfLines={1}>
            {mailbox.subtitle}
          </Text>
        </View>
        <CountBadge count={unread} />
      </Pressable>
      <Pressable
        onPress={() => onToggle(mailbox.id)}
        style={({ pressed }) => [styles.disclosure, pressed && styles.pressed]}
        accessibilityRole="button"
        accessibilityLabel={collapsed ? t("Show folders of {email}", { email: mailbox.email }) : t("Hide folders of {email}", { email: mailbox.email })}
        accessibilityState={{ expanded: !collapsed }}
      >
        {/* iOS convention: a chevron that points right while closed and down while open. */}
        <Icon name={collapsed ? "chevronRight" : "chevronDown"} size={15} color={p.accent} weight="semibold" />
      </Pressable>
    </View>
  );
});

const styles = StyleSheet.create({
  headerRight: { flexDirection: "row", gap: 2 },
  spaces: { gap: space.sm, paddingHorizontal: space.lg, paddingTop: space.sm, paddingBottom: space.xs },
  addCard: { marginHorizontal: space.lg, marginTop: 14, borderRadius: radius.group, padding: space.xl, alignItems: "center", gap: space.sm },
  addButton: { alignSelf: "stretch", marginTop: space.xs },
  center: { textAlign: "center" },
  sectionLabel: { marginHorizontal: space.xl, marginTop: 26, marginBottom: space.sm },
  row: { flexDirection: "row", alignItems: "center", paddingLeft: 14, minHeight: 48, marginHorizontal: space.lg },
  first: { marginTop: 14, borderTopLeftRadius: radius.group, borderTopRightRadius: radius.group },
  last: { borderBottomLeftRadius: radius.group, borderBottomRightRadius: radius.group },
  rowIcon: { width: 30, alignItems: "center", marginRight: space.md },
  rowBody: { flex: 1, flexDirection: "row", alignItems: "center", gap: space.sm, paddingRight: 14, paddingVertical: space.md, alignSelf: "stretch" },
  flex: { flex: 1 },
  pressed: { opacity: 0.5 },
  mbHeader: { flexDirection: "row", alignItems: "center", marginTop: space.xxl, marginLeft: space.sm, paddingLeft: space.md, marginRight: space.sm, gap: space.xs },
  mbTitle: { flex: 1, flexDirection: "row", alignItems: "center", gap: 10, minHeight: MIN_TOUCH },
  note: { marginHorizontal: space.xl, marginTop: space.sm, minHeight: MIN_TOUCH - space.md },
  disclosure: { width: MIN_TOUCH, height: MIN_TOUCH, alignItems: "center", justifyContent: "center" },
  footer: { textAlign: "center", marginTop: 28, marginHorizontal: space.xl },
});
