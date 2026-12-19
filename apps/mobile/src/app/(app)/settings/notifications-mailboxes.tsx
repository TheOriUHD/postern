import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { ScrollView, StyleSheet, View } from "react-native";

import { useSnackbar } from "@/components/Snackbar";
import { Button, ChoiceRow, EmptyState, Section } from "@/components/ui";
import { useClient } from "@/data/ClientProvider";
import { useList, useSettings } from "@/data/hooks";
import { GLOBAL_NOTIFY_LABEL, MAILBOX_NOTIFY, notifyChoiceLabel, setMailboxNotify, type MailboxNotify } from "@/data/mailboxNotify";
import { haptic } from "@/lib/haptics";
import { plural, t } from "@/lib/i18n";
import { bySortOrder } from "@/lib/sort";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";

/** The notification setting of one mailbox (saved at once) or of several (saved by "Apply"). */
export default function MailboxNotifications() {
  const { ids } = useLocalSearchParams<{ ids: string }>();
  const p = usePalette();
  const router = useRouter();
  const client = useClient();
  const snack = useSnackbar();
  const settings = useSettings();
  const wanted = new Set((ids ?? "").split(","));
  const mailboxes = useList("mailbox", bySortOrder).filter((m) => wanted.has(m.id));
  const [draft, setDraft] = useState<MailboxNotify | null>(null);
  const [saving, setSaving] = useState(false);

  const first = mailboxes[0];
  if (!first) return <EmptyState icon="inbox" title={t("This mailbox was removed")} />;
  const several = mailboxes.length > 1;
  const shared = mailboxes.every((m) => m.notify === first.notify) ? first.notify : null;
  const shown = several ? (draft ?? shared) : first.notify;

  const save = async (value: MailboxNotify) => {
    setSaving(true);
    const failed = await setMailboxNotify(client, mailboxes, value);
    setSaving(false);
    if (failed) {
      haptic.error();
      snack.show({ id: "notify-error", message: failed, tone: "error" });
    } else if (several) {
      router.back();
      snack.show({ message: plural(mailboxes.length, "Applied to {n} mailbox", "Applied to {n} mailboxes") });
    }
  };

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Stack.Screen options={{ title: several ? plural(mailboxes.length, "{n} mailbox", "{n} mailboxes") : first.displayName || first.email }} />
      <Section
        title={t("Notify me about")}
        footer={[several ? mailboxes.map((m) => m.email).join(", ") : first.email, several && !shared && !draft ? t("They differ at the moment.") : null]
          .filter(Boolean)
          .join(". ")}
      >
        {MAILBOX_NOTIFY.map((value, i) => (
          <ChoiceRow
            key={value}
            title={notifyChoiceLabel(value)}
            subtitle={value === "default" ? t("Now: {mode}", { mode: GLOBAL_NOTIFY_LABEL[settings.notifyMode] }) : undefined}
            selected={shown === value}
            last={i === MAILBOX_NOTIFY.length - 1}
            onPress={() => (several ? setDraft(value) : void save(value))}
          />
        ))}
      </Section>
      {several ? (
        <View style={styles.apply}>
          <Button title={plural(mailboxes.length, "Apply to {n} mailbox", "Apply to {n} mailboxes")} disabled={!draft} loading={saving} onPress={() => draft && void save(draft)} />
        </View>
      ) : null}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  content: { paddingBottom: 40 },
  apply: { marginHorizontal: space.lg, marginTop: space.xl },
});
