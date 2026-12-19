import { useRouter } from "expo-router";
import { ScrollView, StyleSheet, View } from "react-native";

import { Button, Dot, EmptyState, Row, Section } from "@/components/ui";
import { useClientRoute } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { mailboxHealth, mailboxNeedsAttention } from "@/data/health";
import { useList } from "@/data/hooks";
import { deviceNoun } from "@/lib/device";
import { t } from "@/lib/i18n";
import { bySortOrder } from "@/lib/sort";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";

/** Mailbox list with sync health. */
export default function MailboxesSettings() {
  const p = usePalette();
  const router = useRouter();
  const df = useDateFormat();
  const mailboxes = useList("mailbox", bySortOrder);
  // Where mail is fetched decides what is true about it.
  const direct = useClientRoute()?.mode === "direct";
  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      {mailboxes.length === 0 ? (
        <EmptyState icon="inbox" title={t("No mailboxes yet")} message={t("Add Gmail, Outlook, iCloud, Fastmail or any other mail account. All of them show up in one inbox.")} />
      ) : (
        <Section
          footer={
            direct
              ? t("This {device} gets mail straight from your mail providers. Your Hub does too, so rules, send-later and notifications keep working while the {device} is off.", { device: deviceNoun() })
              : t("Your Hub gets the mail, so new mail, rules and send-later keep working while this {device} is off.", { device: deviceNoun() })
          }
        >
          {mailboxes.map((m, i) => {
            const health = mailboxHealth(m);
            return (
              <Row
                key={m.id}
                title={m.email}
                subtitle={health ? health.label : [m.providerLabel, m.lastSyncAt ? df.relative(m.lastSyncAt) : null].filter(Boolean).join(" · ")}
                leading={<Dot color={m.color} size={14} style={styles.dot} />}
                trailing={mailboxNeedsAttention(m) ? <View style={[styles.alert, { backgroundColor: health?.tone === "error" ? p.danger : p.warning }]} /> : null}
                chevron
                last={i === mailboxes.length - 1}
                accessibilityHint={mailboxNeedsAttention(m) ? t("Needs attention") : undefined}
                onPress={() => router.push({ pathname: "/settings/mailbox/[id]", params: { id: m.id } })}
              />
            );
          })}
        </Section>
      )}
      <View style={styles.add}>
        <Button title={t("Add mailbox")} icon="add" kind="tinted" onPress={() => router.push("/settings/add-mailbox")} />
      </View>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  content: { paddingBottom: 40 },
  dot: { marginRight: 14 },
  alert: { width: 10, height: 10, borderRadius: 5 },
  add: { marginHorizontal: space.lg, marginTop: space.xl },
});
