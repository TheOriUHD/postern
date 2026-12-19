import { Pressable, ScrollView, StyleSheet, View } from "react-native";

import { Icon } from "@/components/Icon";
import { ChoiceRow, Section } from "@/components/ui";
import { useSettings } from "@/data/hooks";
import { useUpdateSettings } from "@/data/settings";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { isLight } from "@/theme/colors";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, space } from "@/theme/tokens";

const ACCENTS = [
  { color: "#3B6CF6", name: t("Blue") },
  { color: "#6B4DF2", name: t("Violet") },
  { color: "#E5484D", name: t("Red") },
  { color: "#F76B15", name: t("Orange") },
  { color: "#30A46C", name: t("Green") },
  { color: "#12A594", name: t("Teal") },
  { color: "#D6409F", name: t("Pink") },
  { color: "#646E82", name: t("Graphite") },
] as const;

export default function AppearanceSettings() {
  const p = usePalette();
  const settings = useSettings();
  const update = useUpdateSettings();
  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Section title={t("Theme")}>
        {(
          [
            { value: "system", label: t("Match system") },
            { value: "light", label: t("Light") },
            { value: "dark", label: t("Dark") },
          ] as const
        ).map((o, i) => (
          <ChoiceRow key={o.value} title={o.label} selected={settings.theme === o.value} last={i === 2} onPress={() => void update.account({ theme: o.value })} />
        ))}
      </Section>
      <Section title={t("Accent color")} footer={t("Theme and accent color apply to Postern on all your devices.")}>
        <View style={styles.swatches} accessibilityRole="radiogroup" accessibilityLabel={t("Accent color")}>
          {ACCENTS.map(({ color, name }) => {
            const on = settings.accent.toUpperCase() === color;
            return (
              <Pressable
                key={color}
                onPress={() => {
                  if (!on) haptic.selection();
                  void update.account({ accent: color });
                }}
                accessibilityRole="radio"
                accessibilityState={{ checked: on }}
                accessibilityLabel={name}
                style={({ pressed }) => [styles.swatch, { backgroundColor: color, borderColor: on ? p.text : "transparent" }, pressed && styles.pressed]}
              >
                {on ? <Icon name="check" size={16} color={isLight(color) ? "#111111" : p.onColor} weight="bold" fixed /> : null}
              </Pressable>
            );
          })}
        </View>
      </Section>
      <Section title={t("Density")} footer={t("Compact hides avatars and shows one line of preview.")}>
        <ChoiceRow title={t("Comfortable")} selected={settings.density === "comfortable"} onPress={() => void update.account({ density: "comfortable" })} />
        <ChoiceRow title={t("Compact")} selected={settings.density === "compact"} last onPress={() => void update.account({ density: "compact" })} />
      </Section>
      <Section title={t("Time format")}>
        <ChoiceRow title={t("Match system")} selected={settings.timeFormat === "system"} onPress={() => void update.account({ timeFormat: "system" })} />
        <ChoiceRow title={t("12-hour")} selected={settings.timeFormat === "12h"} onPress={() => void update.account({ timeFormat: "12h" })} />
        <ChoiceRow title={t("24-hour")} selected={settings.timeFormat === "24h"} last onPress={() => void update.account({ timeFormat: "24h" })} />
      </Section>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  content: { paddingBottom: 40 },
  swatches: { flexDirection: "row", flexWrap: "wrap", gap: space.md, padding: space.lg },
  swatch: { width: MIN_TOUCH, height: MIN_TOUCH, borderRadius: MIN_TOUCH / 2, alignItems: "center", justifyContent: "center", borderWidth: 3 },
  pressed: { opacity: 0.7 },
});
