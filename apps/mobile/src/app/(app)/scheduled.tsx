import { readableMessage, userMessage } from "@postern/core";
import type { OutboxItem } from "@postern/protocol";
import { FlashList } from "@shopify/flash-list";
import { useRouter } from "expo-router";
import { useCallback, useMemo } from "react";
import { Pressable, StyleSheet, View } from "react-native";

import { Icon } from "@/components/Icon";
import { useSnackbar } from "@/components/Snackbar";
import { EmptyState, Text } from "@/components/ui";
import { useClient } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { useCollection, useHubOffline } from "@/data/hooks";
import { deviceNoun } from "@/lib/device";
import { haptic } from "@/lib/haptics";
import { actionSheet } from "@/lib/sheet";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";

/** Where a message waits: only said when it matters (it stays on this iPhone for now). */
function ownerNote(item: OutboxItem, hubOffline: boolean): string | null {
  if (item.owner !== "device") return null;
  if (item.status === "scheduled" && hubOffline) return `On this ${deviceNoun()} for now. It moves to your Hub when the Hub can be reached, so it’s sent even if your ${deviceNoun()} is off.`;
  return `Sent from this ${deviceNoun()}`;
}

function failure(item: OutboxItem): string {
  return readableMessage(item.error ?? "") ?? "Something went wrong while sending.";
}

/** Messages waiting to be sent later, and sends that failed. */
export default function Scheduled() {
  const client = useClient();
  const router = useRouter();
  const p = usePalette();
  const snack = useSnackbar();
  const dates = useDateFormat();
  const outbox = useCollection("outbox");
  const hubOffline = useHubOffline();
  const data = useMemo(
    () => [...outbox.values()].filter((o) => (o.status === "scheduled" && !o.isUndoWindow) || o.status === "failed").sort((a, b) => a.sendAt.localeCompare(b.sendAt)),
    [outbox],
  );

  const sendNow = useCallback(
    (item: OutboxItem) => {
      client.api.outbox.sendNow(item.id).then(
        (o) => {
          haptic.success();
          client.store.upsert("outbox", o);
          snack.show({ message: "Sending…" });
        },
        (err: unknown) => {
          haptic.error();
          snack.show({ message: userMessage(err, "The message couldn’t be sent."), tone: "error" });
        },
      );
    },
    [client, snack],
  );

  const editAsDraft = useCallback(
    (item: OutboxItem) => {
      client.api.outbox.cancel(item.id).then(
        (d) => {
          client.store.upsert("draft", d);
          client.store.remove("outbox", item.id);
          router.push({ pathname: "/compose", params: { draftId: d.id } });
        },
        (err: unknown) => {
          haptic.error();
          snack.show({ message: userMessage(err, "It couldn’t be turned back into a draft. It may already be on its way."), tone: "error" });
        },
      );
    },
    [client, router, snack],
  );

  const manage = useCallback(
    (item: OutboxItem) => {
      const failed = item.status === "failed";
      actionSheet({
        title: item.subject || "No subject",
        message: failed ? `Not sent: ${failure(item)}` : `Scheduled for ${dates.futureDate(item.sendAt)}`,
        tintColor: p.accent,
        options: [
          { label: failed ? "Try Again Now" : "Send Now", onPress: () => sendNow(item) },
          { label: "Edit as Draft", onPress: () => editAsDraft(item) },
        ],
      });
    },
    [dates, p.accent, sendNow, editAsDraft],
  );

  const renderItem = useCallback(
    ({ item }: { item: OutboxItem }) => {
      const failed = item.status === "failed";
      const when = failed ? `Not sent: ${failure(item)}` : dates.futureDate(item.sendAt);
      const note = ownerNote(item, hubOffline);
      const to = item.to.map((a) => a.name || a.email).join(", ");
      return (
        <Pressable
          onPress={() => manage(item)}
          accessibilityRole="button"
          accessibilityLabel={`${to || "No recipients"}, ${item.subject || "no subject"}, ${failed ? when : `scheduled for ${when}`}`}
          accessibilityHint="Double tap for options"
          style={({ pressed }) => [styles.row, { backgroundColor: pressed ? p.fill : p.background, borderBottomColor: p.separator }]}
        >
          <Icon name={failed ? "error" : "scheduled"} size={22} color={failed ? p.danger : p.accent} />
          <View style={styles.flex}>
            <Text variant="headline" numberOfLines={1}>
              {to || "No recipients"}
            </Text>
            <Text variant="subhead" numberOfLines={1}>
              {item.subject || "No subject"}
            </Text>
            <Text variant="footnote" style={{ color: failed ? p.danger : p.textSecondary }}>
              {when}
            </Text>
            {note ? (
              <Text variant="footnote" tone="secondary" numberOfLines={3}>
                {note}
              </Text>
            ) : null}
          </View>
        </Pressable>
      );
    },
    [dates, hubOffline, manage, p],
  );

  return (
    <FlashList
      data={data}
      keyExtractor={(o) => o.id}
      renderItem={renderItem}
      contentInsetAdjustmentBehavior="automatic"
      style={{ backgroundColor: p.background }}
      ListEmptyComponent={<EmptyState icon="scheduled" title="Nothing scheduled" message="Messages you send later wait here until it’s time." />}
    />
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: "row", gap: 14, alignItems: "center", paddingHorizontal: space.lg, paddingVertical: space.md, borderBottomWidth: StyleSheet.hairlineWidth },
  flex: { flex: 1, gap: 2 },
});
