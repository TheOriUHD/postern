import { useEffect, useState, useSyncExternalStore } from "react";
import { AccessibilityInfo, ActivityIndicator, Pressable, StyleSheet, View } from "react-native";
import Animated, { FadeIn, FadeOut } from "react-native-reanimated";

import { useClientRoute, useMailStarting, useSession } from "@/data/ClientProvider";
import { ENGINE_UNAVAILABLE } from "@/data/engine";
import { useConnection, usePendingCommands } from "@/data/hooks";
import { CONNECT_DEVICE_PATH } from "@/lib/copy";
import { deviceNoun } from "@/lib/device";
import { plural, t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, motion, space } from "@/theme/tokens";

import { Icon, type IconName } from "./Icon";
import { Text } from "./ui";

const ENTER = FadeIn.duration(motion.enter).easing(motion.easeOut);
const EXIT = FadeOut.duration(motion.exit);

/** A start that takes less than this shows nothing at all. */
const STARTING_NOTE_AFTER_MS = 1500;

// "Showing mail from your Hub" was closed by the user: closed on every screen, until the app restarts.
let fallbackDismissed = false;
const dismissListeners = new Set<() => void>();
const subscribeDismissed = (cb: () => void) => {
  dismissListeners.add(cb);
  return () => {
    dismissListeners.delete(cb);
  };
};
const getDismissed = () => fallbackDismissed;
function dismissFallback(): void {
  fallbackDismissed = true;
  for (const l of [...dismissListeners]) l();
}

// The banner is on every mail list, and the stack keeps the lists below the visible one mounted
// (Mailboxes under the Inbox at launch): each copy would announce the same sentence.
let lastSpoken: { text: string; at: number } | null = null;
function announceOnce(text: string): void {
  const now = Date.now();
  if (lastSpoken && lastSpoken.text === text && now - lastSpoken.at < 5000) return;
  lastSpoken = { text, at: now };
  AccessibilityInfo.announceForAccessibility(text);
}

type Notice =
  | { kind: "offline" | "hub" | "gateway"; icon: IconName; title: string; body: string }
  | { kind: "fallback"; icon: IconName; title: string; body: string }
  | { kind: "starting" };

/**
 * What stands between the user and up-to-date mail, in one calm banner — or nothing.
 *
 * - "You're offline": only when this device has no network.
 * - "Can't reach your Hub": only when mail comes through the Hub and the Hub does not answer.
 * - "Showing mail from your Hub": mail could not be loaded on this device.
 * - "Getting your mail ready…": the mail service on this device takes long to start.
 *
 * Each one goes away by itself as soon as it is no longer true.
 */
export function ConnectionBanner() {
  const p = usePalette();
  const c = useConnection();
  const pending = usePendingCommands();
  const route = useClientRoute();
  const starting = useMailStarting();
  const { retryOnDevice } = useSession();
  const [retrying, setRetrying] = useState(false);
  const dismissed = useSyncExternalStore(subscribeDismissed, getDismissed, getDismissed);

  const direct = route?.mode === "direct";
  const offline = c.status === "offline";
  const deviceOffline = offline && c.offlineReason === "device";
  // In direct mode the other end is the mail service inside this app: when it does not
  // answer it is starting or restarting, which is not "offline".
  const waiting = direct && !deviceOffline && (starting || offline);
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    if (!waiting) return;
    const timer = setTimeout(() => setSlow(true), STARTING_NOTE_AFTER_MS);
    return () => {
      clearTimeout(timer);
      setSlow(false);
    };
  }, [waiting]);

  let notice: Notice | null = null;
  if (deviceOffline) {
    notice = {
      kind: "offline",
      icon: "offline",
      title: t("You're offline"),
      body:
        pending > 0
          ? plural(pending, "Showing saved mail. {n} change will be sent when you're back online.", "Showing saved mail. {n} changes will be sent when you're back online.")
          : t("Showing saved mail. Changes are sent when you're back online."),
    };
  } else if (offline && !direct && c.offlineReason === "gateway") {
    notice = {
      kind: "gateway",
      icon: "hubOffline",
      title: t("Can't reach your Hub"),
      body: t("The protection in front of your Hub is turning this {device} away. Connect it again from the web app: {path}.", { device: deviceNoun(), path: CONNECT_DEVICE_PATH }),
    };
  } else if (offline && !direct) {
    notice = {
      kind: "hub",
      icon: "hubOffline",
      title: t("Can't reach your Hub"),
      body:
        pending > 0
          ? plural(pending, "Showing saved mail. {n} change will be sent when it's back.", "Showing saved mail. {n} changes will be sent when it's back.")
          : t("Showing saved mail. Changes are sent when it's back."),
    };
  } else if (route?.mode === "hub" && route.fallback && route.fallback.code !== ENGINE_UNAVAILABLE && !dismissed) {
    notice = {
      kind: "fallback",
      icon: "info",
      title: t("Showing mail from your Hub"),
      body: t("Mail couldn't be loaded on this {device} just now, so this is your Hub's copy.", { device: deviceNoun() }),
    };
  } else if (waiting && slow) {
    notice = { kind: "starting" };
  }

  // iOS has no live regions: say it once when a banner appears.
  const spoken = notice ? (notice.kind === "starting" ? t("Getting your mail ready") : t("{title}. {body}", { title: notice.title, body: notice.body })) : null;
  useEffect(() => {
    if (spoken) announceOnce(spoken);
  }, [spoken]);

  if (!notice) return null;

  if (notice.kind === "starting") {
    return (
      <Animated.View entering={ENTER} exiting={EXIT} style={styles.slim} accessible accessibilityRole="text" accessibilityLabel={t("Getting your mail ready")}>
        <ActivityIndicator size="small" color={p.textSecondary} />
        <Text variant="footnote" tone="secondary" numberOfLines={1} style={styles.flex}>
          {t("Getting your mail ready…")}
        </Text>
      </Animated.View>
    );
  }

  const retry = async () => {
    if (retrying) return;
    setRetrying(true);
    try {
      await retryOnDevice();
    } finally {
      setRetrying(false);
    }
  };

  return (
    <Animated.View entering={ENTER} exiting={EXIT} style={styles.banner} accessibilityLiveRegion="polite">
      <Icon name={notice.icon} size={16} color={p.textSecondary} style={styles.icon} />
      <View style={styles.flex}>
        <View accessible accessibilityRole="text">
          <Text variant="footnote" weight="600">
            {notice.title}
          </Text>
          <Text variant="footnote" tone="secondary">
            {notice.body}
          </Text>
        </View>
        {notice.kind === "fallback" ? (
          <Pressable
            onPress={() => void retry()}
            disabled={retrying}
            accessibilityRole="button"
            accessibilityLabel={t("Try again")}
            accessibilityState={{ busy: retrying, disabled: retrying }}
            hitSlop={8}
            style={({ pressed }) => [styles.retry, pressed && styles.pressed]}
          >
            {retrying ? <ActivityIndicator size="small" color={p.accent} /> : null}
            <Text variant="footnote" weight="600" tone="accent">
              {retrying ? t("Trying…") : t("Try again")}
            </Text>
          </Pressable>
        ) : null}
      </View>
      {notice.kind === "fallback" ? (
        <Pressable
          onPress={dismissFallback}
          accessibilityRole="button"
          accessibilityLabel={t("Hide this note")}
          style={({ pressed }) => [styles.close, pressed && styles.pressed]}
        >
          <Icon name="close" size={12} color={p.textSecondary} weight="bold" />
        </Pressable>
      ) : null}
    </Animated.View>
  );
}

const styles = StyleSheet.create({
  // One look for every status note, on every screen: a plain line at the 16 pt text inset (the
  // way the Inbox shows "Updated now"), not a card in a margin.
  banner: { flexDirection: "row", gap: 10, alignItems: "flex-start", paddingHorizontal: space.lg, paddingVertical: space.md },
  slim: { flexDirection: "row", gap: space.sm, alignItems: "center", paddingHorizontal: space.lg, paddingVertical: space.sm },
  icon: { marginTop: 1 },
  flex: { flex: 1 },
  retry: { flexDirection: "row", alignItems: "center", gap: 6, alignSelf: "flex-start", minHeight: 32, marginTop: 2 },
  close: { width: MIN_TOUCH, height: MIN_TOUCH, margin: -space.md, alignItems: "center", justifyContent: "center" },
  pressed: { opacity: 0.5 },
});
