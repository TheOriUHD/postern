import type { SwipeAction } from "@postern/protocol";
import { ScrollView, StyleSheet } from "react-native";

import { ChoiceRow, Section } from "@/components/ui";
import { useSettings } from "@/data/hooks";
import { useUpdateSettings } from "@/data/settings";
import { STAR, TRASH } from "@/lib/copy";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

// The same names the swipe itself, the toolbars and the menus use.
const OPTIONS: { value: SwipeAction; label: string }[] = [
  { value: "archive", label: t("Archive") },
  { value: "trash", label: TRASH },
  { value: "read", label: t("Mark as read or unread") },
  { value: "flag", label: STAR },
  { value: "snooze", label: t("Snooze") },
  { value: "none", label: t("Nothing") },
];

export default function SwipeSettings() {
  const p = usePalette();
  const settings = useSettings();
  const update = useUpdateSettings();
  const pick = (field: "swipeLeft" | "swipeRight", value: SwipeAction) => void update.account({ [field]: value });
  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Section title={t("Swipe right")} footer={t("A full swipe on a conversation does this.")}>
        {OPTIONS.map((o, i) => (
          <ChoiceRow key={o.value} title={o.label} selected={settings.swipeRight === o.value} last={i === OPTIONS.length - 1} onPress={() => pick("swipeRight", o.value)} />
        ))}
      </Section>
      <Section title={t("Swipe left")} footer={t("These choices apply to Postern on all your devices.")}>
        {OPTIONS.map((o, i) => (
          <ChoiceRow key={o.value} title={o.label} selected={settings.swipeLeft === o.value} last={i === OPTIONS.length - 1} onPress={() => pick("swipeLeft", o.value)} />
        ))}
      </Section>
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 } });
