import { queryMailboxIds, type EntityStore, type StoreKey } from "@postern/core";
import type { ID, ThreadListQuery } from "@postern/protocol";
import { useRouter } from "expo-router";
import { memo, useEffect, useMemo, useState } from "react";
import { ActivityIndicator, Pressable, StyleSheet, View } from "react-native";

import { useClient, useIsDemo } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { mailboxHealth } from "@/data/health";
import { useConnection, useStoreSelect, type ListMeta } from "@/data/hooks";
import { viewEmpty, viewIcon } from "@/data/views";
import { t } from "@/lib/i18n";
import { updatedText } from "@/lib/syncLabel";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, space } from "@/theme/tokens";

import { Icon } from "./Icon";
import { Button, EmptyState, ErrorState, Spinner, Text } from "./ui";

// ───────────────────────────────────────────── what the mailboxes are doing ──

interface SyncSummary {
  /** Mailboxes this list draws from. */
  count: number;
  /** Mailboxes of the account, whatever the list shows. */
  total: number;
  /** Lowest download progress (percent) among mailboxes still fetching their mail; null when none is. */
  downloading: number | null;
  connecting: boolean;
  /** A mailbox that needs the user (sign-in) or cannot sync. */
  attentionId: ID | null;
  attentionText: string | null;
  attentionTone: "warn" | "error" | null;
}

const SYNC_KEYS: readonly StoreKey[] = ["mailbox", "space"];

function makeSyncSelector(mailbox: string | undefined, spaceId: ID | undefined): (store: EntityStore) => SyncSummary {
  return (store) => {
    const scope = spaceId ? store.get("space", spaceId) : undefined;
    const only = queryMailboxIds(mailbox);
    const out: SyncSummary = { count: 0, total: store.size("mailbox"), downloading: null, connecting: false, attentionId: null, attentionText: null, attentionTone: null };
    for (const m of store.values("mailbox")) {
      if (only.length && !only.includes(m.id)) continue;
      if (scope && !scope.mailboxIds.includes(m.id)) continue;
      out.count++;
      if (m.status === "backfilling") out.downloading = Math.min(out.downloading ?? 100, Math.round((m.backfill?.progress ?? 0) * 100));
      if (m.status === "connecting") out.connecting = true;
      const h = mailboxHealth(m);
      if (!h || h.tone === "info") continue;
      if (out.attentionTone === "error") continue;
      out.attentionId = m.id;
      out.attentionTone = h.tone;
      out.attentionText = m.status === "auth_error" ? t("{email} needs you to sign in again.", { email: m.email }) : m.status === "paused" ? t("{email} is paused.", { email: m.email }) : h.label;
    }
    return out;
  };
}

function sameSummary(a: SyncSummary, b: SyncSummary): boolean {
  return (
    a.count === b.count &&
    a.total === b.total &&
    a.downloading === b.downloading &&
    a.connecting === b.connecting &&
    a.attentionId === b.attentionId &&
    a.attentionText === b.attentionText &&
    a.attentionTone === b.attentionTone
  );
}

function useSyncSummary(query: ThreadListQuery): SyncSummary {
  const selector = useMemo(() => makeSyncSelector(query.mailbox, query.space), [query.mailbox, query.space]);
  return useStoreSelect(selector, SYNC_KEYS, sameSummary);
}

// ─────────────────────────────────────────────────────────── status line ──

/**
 * One quiet line at the top of a list that says what is going on with the mail
 * in it: still downloading, checking, when it was last updated, or that the
 * last refresh did not go through. It subscribes on its own, so its changes
 * (every few seconds while mail downloads) re-render this line and nothing else.
 */
export const ListStatus = memo(function ListStatus({ query, refreshFailed }: { query: ThreadListQuery; refreshFailed: boolean }) {
  const p = usePalette();
  const router = useRouter();
  const demo = useIsDemo();
  const connection = useConnection();
  const summary = useSyncSummary(query);
  const fmt = useDateFormat();
  // "Updated 5 minutes ago" has to keep counting while the screen is open.
  const [, tick] = useState(0);
  useEffect(() => {
    const timer = setInterval(() => tick((n) => n + 1), 30_000);
    return () => clearInterval(timer);
  }, []);

  let text: string | null = null;
  let busy = false;
  let tone: "secondary" | "warn" | "error" = "secondary";
  let onPress: (() => void) | undefined;

  if (demo) text = t("Demo mode · sample mail, nothing is sent");
  else if (summary.attentionTone === "error" && summary.attentionId) {
    text = summary.attentionText;
    tone = "error";
    const id = summary.attentionId;
    onPress = () => router.push({ pathname: "/settings/mailbox/[id]", params: { id } });
  } else if (refreshFailed) {
    text = t("Couldn't refresh. Pull down to try again.");
    tone = "warn";
  } else if (summary.downloading !== null) {
    text = t("Downloading your mail · {n}%", { n: summary.downloading });
    busy = true;
  } else if (summary.attentionText) {
    text = summary.attentionText;
    tone = "warn";
  } else if (connection.status === "offline") text = t("Showing saved mail");
  else if (summary.connecting || connection.status === "connecting") {
    text = t("Connecting…");
    busy = true;
  } else if (connection.syncing) {
    text = t("Checking for mail…");
    busy = true;
  } else if (connection.lastSyncAt) text = updatedText(new Date(connection.lastSyncAt), fmt);

  if (!text) return null;
  const color = tone === "error" ? p.danger : tone === "warn" ? p.warning : p.textSecondary;
  const line = (
    <View style={styles.status} accessible accessibilityRole={onPress ? "button" : "text"} accessibilityLabel={text} accessibilityLiveRegion="polite">
      {busy ? <ActivityIndicator size="small" color={p.textTertiary} style={styles.statusSpinner} /> : tone !== "secondary" ? <Icon name={tone === "error" ? "error" : "syncProblem"} size={14} color={color} /> : null}
      <Text variant="footnote" style={[styles.flexShrink, { color }]} numberOfLines={2}>
        {text}
      </Text>
      {onPress ? <Icon name="chevronRight" size={11} color={color} weight="semibold" /> : null}
    </View>
  );
  if (!onPress) return line;
  return (
    <Pressable onPress={onPress} style={({ pressed }) => [styles.statusPress, pressed && styles.pressed]} accessibilityRole="button" accessibilityLabel={text}>
      {line}
    </Pressable>
  );
});

// ───────────────────────────────────────────────────────────── empty ──

/**
 * What a list shows instead of rows. It never claims "nothing here" while that
 * is not known: no mailbox yet, mail still downloading, the first load running
 * and a failed load each get their own state.
 */
export const ListEmpty = memo(function ListEmpty({ query, meta, searching }: { query: ThreadListQuery; meta: ListMeta; searching?: boolean }) {
  const client = useClient();
  const router = useRouter();
  const demo = useIsDemo();
  const summary = useSyncSummary(query);
  const view = query.view;

  if (meta.loadError) {
    return (
      <ErrorState
        error={meta.loadError}
        title={searching ? t("Search didn't work") : t("Couldn't load this list")}
        fallback={t("Something went wrong. Try again.")}
        onRetry={() => void client.cache.load(query, { force: true })}
      />
    );
  }
  if (!meta.loaded) {
    return (
      <View style={styles.loading} accessible accessibilityLabel={searching ? t("Searching") : t("Loading")}>
        <Spinner />
      </View>
    );
  }
  if (searching) return <EmptyState icon="search" title={t("No results")} message={t("Try fewer words, or check the spelling.")} />;
  if (!demo && summary.total === 0) {
    return (
      <EmptyState
        icon="mail"
        title={t("Add your first mailbox")}
        message={t("Connect a mail account and your conversations show up here.")}
        action={<Button title={t("Add mailbox")} kind="tinted" onPress={() => router.push("/settings/add-mailbox")} style={styles.emptyAction} />}
      />
    );
  }
  if (summary.downloading !== null) {
    return <EmptyState icon="sync" title={t("Downloading your mail…")} message={t("{n}% so far. Conversations show up here as they arrive.", { n: summary.downloading })} />;
  }
  if (summary.connecting) return <EmptyState icon="sync" title={t("Connecting to your mailbox…")} message={t("Your mail shows up here in a moment.")} />;
  return <EmptyState icon={viewIcon(view)} title={view === "inbox" ? t("Inbox zero") : t("Nothing here")} message={viewEmpty(view)} />;
});

// ───────────────────────────────────────────────────────────── footer ──

/**
 * The end of a list: a spinner while the next page loads, and — when that page
 * failed — a row that says so and loads it again. `bottomSpace` keeps the last
 * row clear of the home indicator or a bottom bar.
 */
export const ListFooter = memo(function ListFooter({ query, meta, bottomSpace }: { query: ThreadListQuery; meta: ListMeta; bottomSpace: number }) {
  const client = useClient();
  const p = usePalette();
  return (
    <View style={{ paddingBottom: bottomSpace }}>
      {meta.loadMoreError ? (
        <Pressable
          onPress={() => void client.cache.loadMore(query)}
          accessibilityRole="button"
          accessibilityLabel={t("Couldn't load more conversations. Try again")}
          style={({ pressed }) => [styles.retry, pressed && { backgroundColor: p.fill }]}
        >
          <Icon name="refresh" size={16} color={p.accent} />
          <View style={styles.flexShrink}>
            <Text variant="subhead">{t("Couldn't load more conversations.")}</Text>
            <Text variant="subhead" tone="accent" weight="600">
              {t("Try again")}
            </Text>
          </View>
        </Pressable>
      ) : meta.loadingMore ? (
        <Spinner style={styles.more} />
      ) : null}
    </View>
  );
});

const styles = StyleSheet.create({
  flexShrink: { flexShrink: 1 },
  pressed: { opacity: 0.5 },
  status: { flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: space.lg, paddingTop: 2, paddingBottom: space.sm },
  statusPress: { minHeight: MIN_TOUCH, justifyContent: "center" },
  statusSpinner: { transform: [{ scale: 0.7 }], marginHorizontal: -3 },
  loading: { paddingTop: 80, alignItems: "center" },
  emptyAction: { marginTop: space.sm, alignSelf: "stretch" },
  more: { paddingVertical: space.xxl },
  retry: { flexDirection: "row", alignItems: "center", gap: space.md, paddingHorizontal: space.lg, paddingVertical: space.md, minHeight: MIN_TOUCH + 8 },
});
