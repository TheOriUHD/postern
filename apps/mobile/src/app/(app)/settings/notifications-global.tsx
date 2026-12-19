import { ScrollView, StyleSheet } from "react-native";

import { ChoiceRow, Row, Section, SwitchRow } from "@/components/ui";
import { useDateFormat } from "@/data/dateFormat";
import { useSettings } from "@/data/hooks";
import { useUpdateSettings } from "@/data/settings";
import { t } from "@/lib/i18n";
import { actionSheet } from "@/lib/sheet";
import { usePalette } from "@/theme/ThemeProvider";

/** Whole hours offered for quiet hours; exact minutes can be set in the web app. */
const START_HOURS = [19, 20, 21, 22, 23, 0, 1];
const END_HOURS = [5, 6, 7, 8, 9, 10];

function atHour(hour: number): Date {
  const d = new Date();
  d.setHours(hour, 0, 0, 0);
  return d;
}

/** "22:00" → a Date today at that time, for display in the user's clock format. */
function parseClock(value: string): Date {
  const [h, m] = value.split(":").map((x) => Number.parseInt(x, 10));
  const d = new Date();
  d.setHours(Number.isFinite(h) ? h! : 0, Number.isFinite(m) ? m! : 0, 0, 0);
  return d;
}

/** The global choice, previews and quiet hours. */
export default function GlobalNotificationSettings() {
  const p = usePalette();
  const settings = useSettings();
  const update = useUpdateSettings();
  const df = useDateFormat();

  const pickHour = (which: "start" | "end") => {
    const hours = which === "start" ? START_HOURS : END_HOURS;
    const labels = hours.map((h) => df.time(atHour(h)));
    const apply = (hour: number) => void update.account({ quietHours: { ...settings.quietHours, [which]: `${String(hour).padStart(2, "0")}:00` } });
    // The system sheet on iOS, the app's bottom sheet on Android (it holds every hour).
    actionSheet({
      title: which === "start" ? t("Quiet hours start at") : t("Quiet hours end at"),
      options: hours.map((h, i) => ({ label: labels[i]!, onPress: () => apply(h) })),
    });
  };

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Section title={t("Notify me about")} footer={t("For every mailbox that has no setting of its own, on all your devices.")}>
        <ChoiceRow title={t("All new mail")} selected={settings.notifyMode === "all"} onPress={() => void update.account({ notifyMode: "all" })} />
        <ChoiceRow title={t("VIPs only")} selected={settings.notifyMode === "vip"} onPress={() => void update.account({ notifyMode: "vip" })} />
        <ChoiceRow title={t("Off")} selected={settings.notifyMode === "none"} last onPress={() => void update.account({ notifyMode: "none" })} />
      </Section>

      <Section footer={t("Shows the sender and subject in notifications on phones. That text then passes through Apple or Google.")}>
        <SwitchRow title={t("Show previews on phones")} value={settings.notifyPreviewOnMobile} onValueChange={(v) => void update.account({ notifyPreviewOnMobile: v })} last />
      </Section>

      <Section
        title={t("Quiet hours")}
        footer={t("No notifications during quiet hours, on all your devices. Times to the minute can be set in the web app.")}
      >
        <SwitchRow
          title={t("Quiet hours")}
          value={settings.quietHours.enabled}
          onValueChange={(v) => void update.account({ quietHours: { ...settings.quietHours, enabled: v } })}
          last={!settings.quietHours.enabled}
        />
        {settings.quietHours.enabled ? (
          <>
            <Row
              title={t("From")}
              value={df.time(parseClock(settings.quietHours.start))}
              chevron
              onPress={() => pickHour("start")}
              accessibilityHint={t("Choose when quiet hours start")}
            />
            <Row
              title={t("Until")}
              value={df.time(parseClock(settings.quietHours.end))}
              chevron
              onPress={() => pickHour("end")}
              accessibilityHint={t("Choose when quiet hours end")}
              last
            />
          </>
        ) : null}
      </Section>
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 } });
