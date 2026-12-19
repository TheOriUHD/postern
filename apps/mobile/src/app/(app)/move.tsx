import type { EntityStore, StoreKey } from "@postern/core";
import type { Folder, ID } from "@postern/protocol";
import { FlashList } from "@shopify/flash-list";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useCallback, useMemo, useState } from "react";
import { Pressable, StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon } from "@/components/Icon";
import { SteadyTextInput } from "@/components/SteadyTextInput";
import { Text, TextButton } from "@/components/ui";
import { useThreadActions } from "@/data/actions";
import { useClient } from "@/data/ClientProvider";
import { useStoreSelect } from "@/data/hooks";
import { compareFolders, folderIcon } from "@/data/views";
import { formatCount, t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";
import { type } from "@/theme/typography";

/** Folders moved to recently (this session), most recent first: they are offered on top. */
const recent: ID[] = [];
function rememberFolder(id: ID): void {
  const at = recent.indexOf(id);
  if (at >= 0) recent.splice(at, 1);
  recent.unshift(id);
  recent.length = Math.min(recent.length, 5);
}

interface Target {
  id: ID;
  name: string;
  path: string;
  role: Folder["role"];
  mailboxId: ID;
  color: string;
}

interface Group {
  mailboxId: ID;
  title: string;
  folders: Target[];
}

type Item = { kind: "header"; key: string; title: string } | { kind: "folder"; key: string; target: Target; first: boolean; last: boolean };

const KEYS: readonly StoreKey[] = ["folder", "mailbox", "thread"];
const MOVABLE = (f: Folder) => f.selectable && !f.hidden && f.role !== "drafts" && f.role !== "all" && f.role !== "starred" && f.role !== "important";

function sameGroups(a: Group[], b: Group[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    const x = a[i]!;
    const y = b[i]!;
    if (x.mailboxId !== y.mailboxId || x.title !== y.title || x.folders.length !== y.folders.length) return false;
    for (let j = 0; j < x.folders.length; j++) {
      const f = x.folders[j]!;
      const g = y.folders[j]!;
      if (f.id !== g.id || f.name !== g.name || f.path !== g.path || f.color !== g.color) return false;
    }
  }
  return true;
}

/**
 * Move sheet: the folders of the mailboxes the selected conversations live in,
 * in the same order as on the Mailboxes screen, with a filter and the folders
 * used last on top. Virtualized: a Gmail account with hundreds of labels opens
 * as fast as one with five.
 */
export default function MoveSheet() {
  const { ids } = useLocalSearchParams<{ ids: string }>();
  const threadIds = useMemo(() => (ids ?? "").split(",").filter(Boolean), [ids]);
  const router = useRouter();
  const client = useClient();
  const p = usePalette();
  const insets = useSafeAreaInsets();
  const actions = useThreadActions();
  const [filter, setFilter] = useState("");

  const selectGroups = useMemo(
    () =>
      (store: EntityStore): Group[] => {
        const mbIds = new Set<ID>();
        for (const id of threadIds) for (const m of store.get("thread", id)?.mailboxIds ?? []) mbIds.add(m);
        if (mbIds.size === 0) for (const m of store.values("mailbox")) mbIds.add(m.id);
        const byMailbox = new Map<ID, Folder[]>();
        for (const f of store.values("folder")) {
          if (!mbIds.has(f.mailboxId) || !MOVABLE(f)) continue;
          const list = byMailbox.get(f.mailboxId) ?? [];
          list.push(f);
          byMailbox.set(f.mailboxId, list);
        }
        return [...mbIds].map((mid) => {
          const m = store.get("mailbox", mid);
          const color = m?.color ?? "#8E8E93";
          return {
            mailboxId: mid,
            title: m?.email ?? t("Mailbox"),
            folders: (byMailbox.get(mid) ?? []).sort(compareFolders).map((f) => ({ id: f.id, name: f.name, path: f.path || f.name, role: f.role, mailboxId: mid, color })),
          };
        });
      },
    [threadIds],
  );
  const groups = useStoreSelect(selectGroups, KEYS, sameGroups);

  const items = useMemo<Item[]>(() => {
    const needle = filter.trim().toLowerCase();
    const several = groups.length > 1;
    const out: Item[] = [];
    const push = (key: string, title: string, list: Target[]) => {
      if (!list.length) return;
      out.push({ kind: "header", key: `h:${key}`, title });
      list.forEach((tg, i) => out.push({ kind: "folder", key: `${key}:${tg.id}`, target: tg, first: i === 0, last: i === list.length - 1 }));
    };
    if (!needle) {
      const all = new Map(groups.flatMap((g) => g.folders.map((f) => [f.id, f] as const)));
      push(
        "recent",
        t("Recent"),
        recent.map((id) => all.get(id)).filter((tg): tg is Target => !!tg),
      );
    }
    for (const g of groups) {
      const list = needle ? g.folders.filter((f) => f.path.toLowerCase().includes(needle)) : g.folders;
      push(g.mailboxId, several || !needle ? g.title : t("Folders"), list);
    }
    return out;
  }, [groups, filter]);

  const pick = useCallback(
    (tg: Target) => {
      rememberFolder(tg.id);
      // A folder belongs to one mailbox: only conversations of that mailbox can go there.
      const movable = threadIds.filter((id) => client.store.get("thread", id)?.mailboxIds.includes(tg.mailboxId) ?? true);
      actions.move(movable, tg.id, tg.name);
      router.back();
    },
    [client, actions, threadIds, router],
  );

  const renderItem = useCallback(
    ({ item }: { item: Item }) => {
      if (item.kind === "header") {
        return (
          <Text variant="footnote" tone="secondary" style={styles.sectionTitle} accessibilityRole="header" numberOfLines={1}>
            {item.title}
          </Text>
        );
      }
      const tg = item.target;
      return (
        <Pressable
          onPress={() => pick(tg)}
          accessibilityRole="button"
          accessibilityLabel={t("Move to {folder}", { folder: tg.path })}
          style={({ pressed }) => [
            styles.row,
            { backgroundColor: pressed ? p.fill : p.surface },
            item.first && styles.first,
            item.last && styles.last,
          ]}
        >
          <View style={[styles.icon, { backgroundColor: tg.color }]}>
            <Icon name={folderIcon(tg.role)} size={16} color={p.onColor} />
          </View>
          <View style={[styles.rowMain, !item.last && { borderBottomWidth: StyleSheet.hairlineWidth, borderBottomColor: p.separator }]}>
            <Text variant="body" numberOfLines={1} style={styles.flex}>
              {tg.path}
            </Text>
          </View>
        </Pressable>
      );
    },
    [p, pick],
  );

  return (
    <View style={[styles.fill, { backgroundColor: p.groupedBackground }]}>
      <View style={styles.header}>
        <TextButton title={t("Cancel")} onPress={() => router.back()} />
        <Text variant="headline" accessibilityRole="header" style={styles.title}>
          {threadIds.length > 1 ? t("Move {n} conversations", { n: formatCount(threadIds.length) }) : t("Move to…")}
        </Text>
        <View style={styles.headerSpacer} />
      </View>
      <View style={[styles.filter, { backgroundColor: p.fill }]}>
        <Icon name="search" size={16} color={p.textSecondary} />
        <SteadyTextInput
          value={filter}
          onChangeText={setFilter}
          placeholder={t("Find a folder")}
          placeholderTextColor={p.textTertiary}
          autoCapitalize="none"
          autoCorrect={false}
          clearButtonMode="while-editing"
          returnKeyType="done"
          selectionColor={p.accent}
          accessibilityLabel={t("Find a folder")}
          style={[type.body, styles.input, { color: p.text }]}
        />
      </View>
      <FlashList
        data={items}
        keyExtractor={keyOf}
        getItemType={typeOf}
        renderItem={renderItem}
        keyboardShouldPersistTaps="handled"
        keyboardDismissMode="on-drag"
        contentContainerStyle={{ paddingBottom: insets.bottom + space.xxl }}
        ListEmptyComponent={
          <Text variant="subhead" tone="secondary" style={styles.empty}>
            {filter.trim() ? t("No folder with that name.") : t("No folders to move to.")}
          </Text>
        }
      />
    </View>
  );
}

const keyOf = (item: Item) => item.key;
const typeOf = (item: Item) => item.kind;

const styles = StyleSheet.create({
  fill: { flex: 1 },
  flex: { flex: 1 },
  header: { flexDirection: "row", alignItems: "center", paddingHorizontal: space.sm, paddingTop: space.md },
  title: { flex: 1, textAlign: "center" },
  // Balances the Cancel button so the title stays centred.
  headerSpacer: { width: 72 },
  filter: { flexDirection: "row", alignItems: "center", gap: space.sm, marginHorizontal: space.lg, marginTop: space.sm, marginBottom: space.xs, paddingHorizontal: 10, minHeight: MIN_TOUCH - 4, borderRadius: radius.md },
  input: { flex: 1, paddingVertical: 8 },
  sectionTitle: { marginHorizontal: space.lg + space.lg, marginTop: space.xl, marginBottom: 6 },
  row: { flexDirection: "row", alignItems: "center", marginHorizontal: space.lg, paddingLeft: space.lg, minHeight: MIN_TOUCH + 4 },
  first: { borderTopLeftRadius: radius.group, borderTopRightRadius: radius.group },
  last: { borderBottomLeftRadius: radius.group, borderBottomRightRadius: radius.group },
  icon: { width: 28, height: 28, borderRadius: radius.sm, alignItems: "center", justifyContent: "center", marginRight: space.md },
  rowMain: { flex: 1, flexDirection: "row", alignItems: "center", alignSelf: "stretch", paddingRight: space.lg },
  empty: { textAlign: "center", marginTop: space.xxl, marginHorizontal: space.xl },
});
