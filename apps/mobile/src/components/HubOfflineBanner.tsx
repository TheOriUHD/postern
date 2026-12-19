import { useEffect } from "react";
import { AccessibilityInfo, StyleSheet } from "react-native";
import Animated, { FadeIn, FadeOut } from "react-native-reanimated";

import { useClientRoute } from "@/data/ClientProvider";
import { useEngineStatus } from "@/data/hooks";
import { useDeviceOnline } from "@/data/rnLifecycle";
import { plural, t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { motion, space } from "@/theme/tokens";

import { Icon } from "./Icon";
import { Text } from "./ui";

const ENTER = FadeIn.duration(motion.enter).easing(motion.easeOut);
const EXIT = FadeOut.duration(motion.exit);

const LINE = t("Can't reach your Hub — mail still works, changes sync later");

/**
 * Mail is loaded on this device and the Hub can't be reached (DIRECT-MODE.md §11):
 * a slim, calm note. Mail keeps working; settings changes are queued and sync
 * when the Hub is back. Shown only when exactly that is the case: not while the
 * phone itself is offline (ConnectionBanner says so), and not when mail comes
 * through the Hub (then nothing works without it, and ConnectionBanner says that).
 */
export function HubOfflineBanner() {
  const p = usePalette();
  const status = useEngineStatus();
  const direct = useClientRoute()?.mode === "direct";
  const deviceOnline = useDeviceOnline();
  const show = direct && deviceOnline && !!status && !status.hubOnline;
  const n = status?.pendingChanges ?? 0;
  const label = n > 0 ? plural(n, "Can't reach your Hub. Mail still works, changes sync later. {n} change waiting.", "Can't reach your Hub. Mail still works, changes sync later. {n} changes waiting.") : t("Can't reach your Hub. Mail still works, changes sync later.");

  // iOS has no live regions: say it once when the note appears.
  useEffect(() => {
    if (show) AccessibilityInfo.announceForAccessibility(t("Can't reach your Hub. Mail still works, changes sync later."));
  }, [show]);

  if (!show) return null;
  return (
    <Animated.View
      entering={ENTER}
      exiting={EXIT}
      style={styles.banner}
      accessible
      accessibilityRole="text"
      accessibilityLiveRegion="polite"
      accessibilityLabel={label}
    >
      <Icon name="hubOffline" size={14} color={p.textSecondary} />
      <Text variant="footnote" tone="secondary" numberOfLines={2} style={styles.flex}>
        {LINE}
      </Text>
    </Animated.View>
  );
}

const styles = StyleSheet.create({
  // A plain status line at the text inset, like ConnectionBanner and the lists' status line.
  banner: { flexDirection: "row", gap: space.sm, alignItems: "center", paddingHorizontal: space.lg, paddingVertical: space.sm },
  flex: { flex: 1 },
});
