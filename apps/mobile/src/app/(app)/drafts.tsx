import type { Address, Draft } from "@postern/protocol";
import { FlashList } from "@shopify/flash-list";
import { useRouter } from "expo-router";
import { useCallback, useEffect, useMemo, useState } from "react";
import { Pressable, RefreshControl, StyleSheet, View } from "react-native";

import { SwipeableRow } from "@/components/SwipeableRow";
import { useSnackbar } from "@/components/Snackbar";
import { Dot, EmptyState, Text } from "@/components/ui";
import { useClient } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { useCollection } from "@/data/hooks";
import { draftSnippet } from "@/lib/composeHtml";
import { deviceNoun } from "@/lib/device";
import { useDraftOwner } from "@/lib/draftOwner";
import { syncLocalDrafts } from "@/lib/draftSession";
import { restoreDraft, trashDraft, usePendingDraftDeletes } from "@/lib/draftTrash";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { dropForeignLocalDrafts, readLocalDraft, removeLocalDraft, useLocalDrafts, writeLocalDraft, type LocalDraftSummary } from "@/lib/localDrafts";
import { usePalette } from "@/theme/ThemeProvider";
import { radius, space } from "@/theme/tokens";

interface Row {
  key: string;
  /** Saved draft id; null for a message only kept on this iPhone. */
  draftId: string | null;
  localKey: string | null;
  to: Address[];
  subject: string;
  snippet: string;
  updatedAt: number;
  identityId: string | null;
  /** This iPhone holds changes the server doesn't have yet. */
  unsaved: boolean;
  draft?: Draft;
}

function names(list: Address[]): string {
  return list.map((a) => a.name || a.email).join(", ");
}

/** The spoken label of a row: who it is to, the subject, whether it is saved, and when. */
function draftLabel(to: string, subject: string, unsaved: boolean, when: string): string {
  const who = to || t("no recipients");
  const what = subject || t("no subject");
  return unsaved
    ? t("Draft to {to}, {subject}, not saved yet, {when}", { to: who, subject: what, when })
    : t("Draft to {to}, {subject}, {when}", { to: who, subject: what, when });
}

function localSnippet(text: string): string {
  return text.replace(/\s+/g, " ").trim().slice(0, 200);
}

/** Drafts from every device, plus messages kept on this iPhone that aren't saved yet. */
export default function Drafts() {
  const client = useClient();
  const router = useRouter();
  const p = usePalette();
  const snack = useSnackbar();
  const dates = useDateFormat();
  const { owner, userId } = useDraftOwner();
  const drafts = useCollection("draft");
  const identities = useCollection("identity");
  const mailboxes = useCollection("mailbox");
  const deleting = usePendingDraftDeletes();
  const local = useLocalDrafts(owner);
  const [refreshing, setRefreshing] = useState(false);

  // Copies left on this iPhone (a save that failed, an app that was closed) go to the server now.
  useEffect(() => {
    dropForeignLocalDrafts(userId);
    void syncLocalDrafts(client, owner);
  }, [client, owner, userId]);

  // One snippet per draft, worked out when the draft changes, never per render (M-058).
  const serverRows = useMemo(() => {
    const out = new Map<string, Row>();
    for (const d of drafts.values()) {
      out.set(d.id, {
        key: d.id,
        draftId: d.id,
        localKey: null,
        to: d.to,
        subject: d.subject,
        snippet: draftSnippet(d.html),
        updatedAt: Date.parse(d.updatedAt) || 0,
        identityId: d.identityId,
        unsaved: false,
        draft: d,
      });
    }
    return out;
  }, [drafts]);

  const data = useMemo(() => {
    const rows = new Map(serverRows);
    for (const l of local as LocalDraftSummary[]) {
      if (l.synced) continue;
      const id = l.draftId ?? (rows.has(l.key) ? l.key : null);
      const base = id ? rows.get(id) : undefined;
      rows.set(base?.key ?? `local:${l.key}`, {
        key: base?.key ?? `local:${l.key}`,
        draftId: base?.draftId ?? null,
        localKey: l.key,
        to: l.fields.to,
        subject: l.fields.subject,
        snippet: localSnippet(l.fields.text),
        updatedAt: Math.max(l.updatedAt, base?.updatedAt ?? 0),
        identityId: l.fields.identityId ?? base?.identityId ?? null,
        unsaved: true,
        draft: base?.draft,
      });
    }
    return [...rows.values()].filter((r) => !r.draftId || !deleting.has(r.draftId)).sort((a, b) => b.updatedAt - a.updatedAt);
  }, [serverRows, local, deleting]);

  const remove = useCallback(
    (row: Row) => {
      haptic.medium();
      const copy = row.localKey ? readLocalDraft(owner, row.localKey) : null;
      if (row.localKey) removeLocalDraft(owner, row.localKey);
      if (row.draft) trashDraft(client, row.draft, (message) => snack.show({ message, tone: "error" }));
      snack.show({
        message: t("Draft deleted"),
        actionLabel: t("Undo"),
        persistent: false,
        onAction: () => {
          if (row.draftId) restoreDraft(row.draftId);
          if (copy) writeLocalDraft(copy);
        },
      });
    },
    [client, owner, snack],
  );

  const open = useCallback(
    (row: Row) => {
      if (row.draftId) router.push({ pathname: "/compose", params: { draftId: row.draftId } });
      else if (row.localKey) router.push({ pathname: "/compose", params: { local: row.localKey } });
    },
    [router],
  );

  const refresh = useCallback(async () => {
    setRefreshing(true);
    try {
      await syncLocalDrafts(client, owner);
      const { drafts: list } = await client.api.drafts.list();
      for (const d of list) client.store.upsert("draft", d);
    } catch {
      // The list on screen stays; the next sync brings the rest.
    } finally {
      setRefreshing(false);
    }
  }, [client, owner]);

  const renderItem = useCallback(
    ({ item }: { item: Row }) => {
      const identity = item.identityId ? identities.get(item.identityId) : undefined;
      const color = identity && mailboxes.size > 1 ? mailboxes.get(identity.mailboxId)?.color : undefined;
      const to = names(item.to);
      const when = item.updatedAt ? dates.listDate(new Date(item.updatedAt)) : "";
      return (
        <SwipeableRow rowKey={item.key} trailing={{ action: "trash", label: t("Delete"), icon: "trash", color: p.swipeTrash, removes: true }} onCommit={() => remove(item)}>
          <Pressable
            onPress={() => open(item)}
            accessibilityRole="button"
            accessibilityLabel={draftLabel(to, item.subject, item.unsaved, when)}
            accessibilityActions={[{ name: "delete", label: t("Delete") }]}
            onAccessibilityAction={(e) => {
              if (e.nativeEvent.actionName === "delete") remove(item);
            }}
            style={({ pressed }) => [styles.row, { backgroundColor: pressed ? p.fill : p.background, borderBottomColor: p.separator }]}
          >
            <View style={styles.line}>
              <Text variant="headline" numberOfLines={1} style={styles.flex}>
                {to || t("No recipients")}
              </Text>
              {color ? <Dot color={color} size={7} /> : null}
              <Text variant="footnote" tone="secondary">
                {when}
              </Text>
            </View>
            <Text variant="subhead" numberOfLines={1}>
              {item.subject || t("No subject")}
            </Text>
            {item.snippet ? (
              <Text variant="subhead" tone="secondary" numberOfLines={2}>
                {item.snippet}
              </Text>
            ) : null}
            {item.unsaved ? (
              <View style={[styles.badge, { backgroundColor: p.warningSoft }]}>
                <Text variant="caption1" weight="600" style={{ color: p.warning }}>
                  {t("Not saved yet · kept on this {device}", { device: deviceNoun() })}
                </Text>
              </View>
            ) : null}
          </Pressable>
        </SwipeableRow>
      );
    },
    [identities, mailboxes, dates, p, remove, open],
  );

  return (
    <FlashList
      data={data}
      keyExtractor={(r) => r.key}
      renderItem={renderItem}
      contentInsetAdjustmentBehavior="automatic"
      style={{ backgroundColor: p.background }}
      refreshControl={<RefreshControl refreshing={refreshing} onRefresh={() => void refresh()} />}
      ListEmptyComponent={<EmptyState icon="drafts" title={t("No drafts")} message={t("Drafts you start on any device show up here.")} />}
    />
  );
}

const styles = StyleSheet.create({
  row: { paddingHorizontal: space.lg, paddingVertical: space.md, gap: 2, borderBottomWidth: StyleSheet.hairlineWidth },
  line: { flexDirection: "row", alignItems: "center", gap: space.sm },
  flex: { flex: 1 },
  badge: { alignSelf: "flex-start", marginTop: space.xs, paddingHorizontal: space.sm, paddingVertical: 2, borderRadius: radius.sm },
});
