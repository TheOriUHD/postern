import { useLocalSearchParams, useNavigation, useRouter } from "expo-router";
import { useState } from "react";
import { ScrollView, StyleSheet, View } from "react-native";

import { followUpPresets, SchedulePicker, sendLaterPresets, type ScheduleKind } from "@/components/SchedulePicker";
import { Text, TextButton } from "@/components/ui";
import { useThreadActions } from "@/data/actions";
import { FOLLOW_UP } from "@/lib/copy";
import { formatCount, t } from "@/lib/i18n";
import { deliverPick } from "@/lib/pickerBridge";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, space } from "@/theme/tokens";

/**
 * The one time-picking sheet (formSheet): snooze and follow-up for conversations, and
 * "Send later" / follow-up for the composer. The composer passes `pick` (a token from
 * lib/pickerBridge) and gets the time back; it stays open, busy, while the composer acts.
 *
 * Params: `ids` (conversations), `mode` ("snooze" | "followup" | "send" | "remind"), `pick`,
 * `leave` ("1": the conversation behind the sheet closes too, it left the list).
 */
export default function SnoozeSheet() {
  const { ids, mode, pick, leave } = useLocalSearchParams<{ ids?: string; mode?: string; pick?: string; leave?: string }>();
  const router = useRouter();
  const navigation = useNavigation();
  const p = usePalette();
  const actions = useThreadActions();
  const [busy, setBusy] = useState(false);
  const [now] = useState(() => new Date());
  const threadIds = (ids ?? "").split(",").filter(Boolean);

  const kind: ScheduleKind = mode === "send" ? "send" : mode === "remind" || mode === "followup" ? "remind" : "snooze";
  const [presets] = useState(() => (kind === "send" ? sendLaterPresets(now) : kind === "remind" ? followUpPresets(now) : undefined));

  const title =
    kind === "send"
      ? t("Send later")
      : kind === "remind"
        ? FOLLOW_UP
        : threadIds.length > 1
          ? t("Snooze {n} conversations", { n: formatCount(threadIds.length) })
          : t("Snooze until…");
  const hint =
    kind === "remind"
      ? t("You’ll be reminded if nobody has replied by then.")
      : kind === "send"
        ? t("The message waits in Scheduled until then.")
        : undefined;

  const onPick = async (date: Date) => {
    if (busy) return;
    if (pick) {
      setBusy(true);
      const next = await deliverPick(pick, date);
      setBusy(false);
      if (next === "back") router.back();
      return;
    }
    if (kind === "remind") actions.followUp(threadIds, date);
    else actions.snooze(threadIds, date);
    if (leave === "1") router.dismiss(2);
    else router.back();
  };

  return (
    <ScrollView
      style={{ backgroundColor: p.surface }}
      contentContainerStyle={styles.content}
      keyboardShouldPersistTaps="handled"
      keyboardDismissMode="interactive"
    >
      <View style={styles.header}>
        <View style={styles.side}>
          <TextButton title={t("Cancel")} onPress={() => router.back()} disabled={busy} />
        </View>
        <Text variant="headline" accessibilityRole="header" numberOfLines={1} style={styles.title}>
          {title}
        </Text>
        <View style={styles.side} />
      </View>
      {hint ? (
        <Text variant="footnote" tone="secondary" style={styles.hint}>
          {hint}
        </Text>
      ) : null}
      <SchedulePicker
        onPick={(d) => void onPick(d)}
        kind={kind}
        presets={presets}
        busy={busy}
        // The calendar with its time wheels does not fit the half-height sheet: open it fully,
        // or the time and the confirm button are out of sight.
        onCustom={(open) => navigation.setOptions({ sheetAllowedDetents: open ? [1] : [0.62, 1] })}
      />
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  content: { paddingHorizontal: space.lg, paddingTop: space.sm, paddingBottom: space.xxl, gap: space.lg },
  header: { flexDirection: "row", alignItems: "center", minHeight: MIN_TOUCH, marginHorizontal: -space.sm },
  side: { width: 88, alignItems: "flex-start" },
  title: { flex: 1, textAlign: "center" },
  hint: { textAlign: "center", marginTop: -space.sm },
});
