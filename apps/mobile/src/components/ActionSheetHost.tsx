import { useSyncExternalStore } from "react";
import { Modal, Pressable, ScrollView, StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { t } from "@/lib/i18n";
import { closeAndroidSheet, getAndroidSheet, subscribeAndroidSheet } from "@/lib/sheet";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";

import { Text } from "./ui";

/**
 * Android's action sheet (React Native core has none, and an alert drops every
 * option past the third): a bottom sheet with one row per option and Cancel.
 * Mounted once at the root; `actionSheet()` in lib/sheet opens it. On iOS the
 * system action sheet is used and this renders nothing.
 */
export function ActionSheetHost() {
  const sheet = useSyncExternalStore(subscribeAndroidSheet, getAndroidSheet, getAndroidSheet);
  const p = usePalette();
  const insets = useSafeAreaInsets();

  const choose = (run?: () => void) => {
    closeAndroidSheet();
    // After the sheet is gone: the option may open a screen or another sheet.
    if (run) setTimeout(run, 0);
  };

  return (
    <Modal visible={!!sheet} transparent animationType="slide" statusBarTranslucent navigationBarTranslucent onRequestClose={() => choose()}>
      <Pressable style={[styles.backdrop, { backgroundColor: p.overlay }]} onPress={() => choose()} accessibilityRole="button" accessibilityLabel={sheet?.cancelLabel ?? t("Cancel")} />
      {sheet ? (
        <View style={[styles.sheet, { backgroundColor: p.surfaceElevated, paddingBottom: insets.bottom + space.sm }]} accessibilityViewIsModal>
          {sheet.title || sheet.message ? (
            <View style={[styles.head, { borderBottomColor: p.separator }]}>
              {sheet.title ? (
                <Text variant="subhead" weight="600" tone="secondary" numberOfLines={2} accessibilityRole="header">
                  {sheet.title}
                </Text>
              ) : null}
              {sheet.message ? (
                <Text variant="footnote" tone="secondary">
                  {sheet.message}
                </Text>
              ) : null}
            </View>
          ) : null}
          <ScrollView bounces={false} style={styles.list}>
            {sheet.options.map((o, i) => (
              <Pressable
                key={`${i}:${o.label}`}
                onPress={() => choose(o.onPress)}
                disabled={o.disabled}
                android_ripple={{ color: p.fill }}
                accessibilityRole="button"
                accessibilityState={{ disabled: !!o.disabled }}
                style={[styles.option, o.disabled && styles.disabled]}
              >
                <Text variant="body" style={o.destructive ? { color: p.danger } : undefined}>
                  {o.label}
                </Text>
              </Pressable>
            ))}
          </ScrollView>
          <Pressable onPress={() => choose()} android_ripple={{ color: p.fill }} accessibilityRole="button" style={[styles.option, styles.cancel, { borderTopColor: p.separator }]}>
            <Text variant="body" weight="600" tone="accent">
              {sheet.cancelLabel ?? t("Cancel")}
            </Text>
          </Pressable>
        </View>
      ) : null}
    </Modal>
  );
}

const styles = StyleSheet.create({
  backdrop: { position: "absolute", top: 0, left: 0, right: 0, bottom: 0 },
  sheet: { position: "absolute", left: 0, right: 0, bottom: 0, borderTopLeftRadius: radius.xl, borderTopRightRadius: radius.xl, paddingTop: space.sm, maxHeight: "80%" },
  head: { paddingHorizontal: space.lg, paddingVertical: space.md, gap: 2, borderBottomWidth: StyleSheet.hairlineWidth },
  list: { flexGrow: 0 },
  option: { minHeight: MIN_TOUCH + 8, justifyContent: "center", paddingHorizontal: space.lg },
  cancel: { borderTopWidth: StyleSheet.hairlineWidth },
  disabled: { opacity: 0.4 },
});
