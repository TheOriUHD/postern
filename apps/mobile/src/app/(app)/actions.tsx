import { displayName, hasRole, type EntityStore, type StoreKey } from "@postern/core";
import type { Href } from "expo-router";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useEffect, useMemo } from "react";
import { ScrollView, StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon, type IconName } from "@/components/Icon";
import { Row, Section, Text } from "@/components/ui";
import { isBlocked, useThreadActions } from "@/data/actions";
import { useStoreSelect, useThread } from "@/data/hooks";
import { MOVE_TO_TRASH } from "@/lib/copy";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";

/**
 * What a tap does:
 * - "open": another screen takes this sheet's place (one native transition: the
 *   sheet goes, the next one comes, no timers);
 * - "run": the action runs and the sheet closes. Actions that are "done with
 *   this conversation" (Trash, spam, delete) close the conversation as well —
 *   the conversation screen does that itself, once the sheet has gone (see
 *   `finishesThread`), so nothing here pops it a second time;
 * - "ask": the action asks first (a system action sheet over this one) and
 *   closes this sheet once confirmed.
 */
type Item =
  | { title: string; icon: IconName; destructive?: boolean; kind: "open"; href: Href }
  | { title: string; icon: IconName; destructive?: boolean; kind: "run"; run: () => void }
  | { title: string; icon: IconName; destructive?: boolean; kind: "ask"; run: (done: () => void) => void };

const SENDER_KEYS: readonly StoreKey[] = ["sender", "contact"];

/** Thread actions sheet (formSheet, fixed detents, scrolls). */
export default function ThreadActionsSheet() {
  const { id } = useLocalSearchParams<{ id: string; messageId?: string }>();
  const router = useRouter();
  const p = usePalette();
  const insets = useSafeAreaInsets();
  const actions = useThreadActions();
  const thread = useThread(id);
  const email = thread?.lastFrom.email ?? "";
  const selectBlocked = useMemo(() => (store: EntityStore) => (email ? isBlocked(store, email) : false), [email]);
  const blocked = useStoreSelect(selectBlocked, SENDER_KEYS);
  const selectPlace = useMemo(
    () =>
      (store: EntityStore): "spam" | "trash" | "other" => {
        const th = store.get("thread", id);
        if (!th) return "other";
        const folders = store.all("folder");
        return hasRole(th, "spam", folders) ? "spam" : hasRole(th, "trash", folders) ? "trash" : "other";
      },
    [id],
  );
  const place = useStoreSelect(selectPlace, THREAD_KEYS);
  const inSpam = place === "spam";
  const inTrash = place === "trash";

  // The conversation is gone (deleted elsewhere): an empty sheet helps nobody.
  useEffect(() => {
    if (!thread && router.canGoBack()) router.back();
  }, [thread, router]);
  if (!thread) return null;

  const sender = thread.lastFrom;
  const ids = [id];

  // Reply, Reply all and Forward are not repeated here: they sit under every message and in
  // the toolbar. This sheet is for organizing.
  const organize: Item[] = [
    {
      title: thread.unreadCount > 0 ? t("Mark as read") : t("Mark as unread"),
      icon: thread.unreadCount > 0 ? "markRead" : "markUnread",
      kind: "run",
      run: () => actions.markRead(ids, thread.unreadCount > 0),
    },
    { title: thread.pinned ? t("Unpin") : t("Pin to top"), icon: "pin", kind: "run", run: () => actions.pin(ids, !thread.pinned) },
    { title: t("Snooze…"), icon: "snoozed", kind: "open", href: { pathname: "/snooze", params: { ids: id, mode: "snooze" } } },
    thread.followUpAt
      ? { title: t("Remove follow-up"), icon: "alarm", kind: "run", run: () => actions.followUp(ids, null) }
      : { title: t("Follow-up…"), icon: "alarm", kind: "open", href: { pathname: "/snooze", params: { ids: id, mode: "followup" } } },
    { title: t("Move…"), icon: "move", kind: "open", href: { pathname: "/move", params: { ids: id } } },
    { title: t("Tags…"), icon: "tag", kind: "open", href: { pathname: "/tags", params: { ids: id } } },
    { title: thread.muted ? t("Unmute") : t("Mute conversation"), icon: "mute", kind: "run", run: () => actions.mute(ids, !thread.muted) },
  ];

  const danger: Item[] = [
    inSpam
      ? { title: t("Not spam"), icon: "inbox", kind: "run", run: () => actions.spam(ids, false) }
      : { title: t("Report spam"), icon: "spam", kind: "run", run: () => actions.spam(ids, true) },
    inTrash || inSpam
      ? { title: t("Delete forever"), icon: "trash", destructive: true, kind: "ask", run: (done) => actions.deleteForever(ids, done) }
      : { title: MOVE_TO_TRASH, icon: "trash", destructive: true, kind: "run", run: () => actions.trash(ids) },
  ];

  const people: Item[] = [
    thread.isVip
      ? { title: t("Remove {name} from VIPs", { name: displayName(sender) }), icon: "vip", kind: "run", run: () => actions.vip(sender, false) }
      : { title: t("Mark {name} as VIP", { name: displayName(sender) }), icon: "vip", kind: "run", run: () => actions.vip(sender, true) },
    blocked
      ? { title: t("Unblock {email}", { email: sender.email }), icon: "block", kind: "run", run: () => actions.block(sender, false) }
      : { title: t("Block {email}", { email: sender.email }), icon: "block", destructive: true, kind: "ask", run: (done) => actions.block(sender, true, done) },
  ];

  const close = () => {
    if (router.canGoBack()) router.back();
  };

  const tap = (item: Item) => {
    if (item.kind === "open") {
      // Replacing the sheet: the native stack dismisses it and presents the next screen in one go.
      router.replace(item.href);
      return;
    }
    if (item.kind === "ask") {
      item.run(close);
      return;
    }
    item.run();
    close();
  };

  return (
    <ScrollView style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={[styles.content, { paddingBottom: insets.bottom + space.md }]}>
      <View style={styles.header}>
        <Text variant="headline" numberOfLines={2} style={styles.title} accessibilityRole="header">
          {thread.subject || t("(no subject)")}
        </Text>
      </View>
      {[organize, danger, people]
        .filter((g) => g.length)
        .map((group, gi) => (
          <Section key={gi} style={styles.section}>
            {group.map((item, i) => (
              <Row
                key={item.title}
                title={item.title}
                // A menu of actions, not navigation: plain tinted symbols, no coloured tiles.
                leading={
                  <View style={styles.icon}>
                    <Icon name={item.icon} size={20} color={item.destructive ? p.danger : p.accent} />
                  </View>
                }
                destructive={item.destructive}
                last={i === group.length - 1}
                onPress={() => tap(item)}
              />
            ))}
          </Section>
        ))}
    </ScrollView>
  );
}

const THREAD_KEYS: readonly StoreKey[] = ["thread", "folder"];

const styles = StyleSheet.create({
  content: { paddingTop: 18 },
  header: { paddingHorizontal: space.xxl },
  title: { textAlign: "center" },
  section: { marginTop: 14 },
  icon: { width: 28, alignItems: "center", marginRight: space.md },
});
