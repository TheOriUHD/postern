import { userMessage } from "@postern/core";
import { Image } from "expo-image";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useEffect, useState } from "react";
import { Alert, ScrollView, StyleSheet, View } from "react-native";
import Animated, { FadeIn, FadeInDown, useReducedMotion } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Button, Text } from "@/components/ui";
import { useSession } from "@/data/ClientProvider";
import { CONNECT_DEVICE_PATH } from "@/lib/copy";
import { deviceNoun } from "@/lib/device";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { motion, radius, space } from "@/theme/tokens";

// First-run only (rare tier): a short staggered fade-up to introduce the three choices.
const enter = (i: number) => FadeInDown.duration(420).delay(80 + i * 60).easing(motion.easeOut);

export default function Welcome() {
  const p = usePalette();
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { state, startDemo } = useSession();
  const reduced = useReducedMotion();
  const [starting, setStarting] = useState(false);
  const notice = state.status === "signedOut" ? state.notice : undefined;
  const params = useLocalSearchParams<{ demo?: string }>();

  // Development builds only: exp://…/--/connect?demo=1 opens the demo directly (simulator automation).
  useEffect(() => {
    if (__DEV__ && params.demo === "1") void startDemo();
  }, [params.demo, startDemo]);

  const demo = async () => {
    setStarting(true);
    try {
      await startDemo();
    } catch (err) {
      setStarting(false);
      Alert.alert(t("The demo couldn't start"), userMessage(err, t("Please try again.")));
    }
  };

  return (
    <ScrollView
      style={{ backgroundColor: p.groupedBackground }}
      contentContainerStyle={[styles.container, { paddingTop: insets.top + 48, paddingBottom: insets.bottom + space.xxl }]}
      contentInsetAdjustmentBehavior="never"
    >
      <Animated.View entering={reduced ? FadeIn.duration(200) : FadeIn.duration(500)} style={styles.hero}>
        <Image
          source={require("@/assets/images/icon.png")}
          style={styles.logo}
          accessibilityIgnoresInvertColors
          accessibilityLabel={t("Postern logo")}
        />
        <Text variant="largeTitle" style={styles.center} accessibilityRole="header">
          Postern
        </Text>
        <Text variant="body" tone="secondary" style={[styles.center, styles.tagline]}>
          {t("All your mailboxes in one place, synced through your own private Hub.")}
        </Text>
      </Animated.View>

      {notice ? (
        <View style={[styles.notice, { backgroundColor: p.surface }]} accessibilityLiveRegion="polite" accessible accessibilityRole="alert">
          <Text variant="subhead">{notice}</Text>
        </View>
      ) : null}

      <View style={styles.actions}>
        <Animated.View entering={reduced ? undefined : enter(0)}>
          <Button
            title={t("Scan QR code")}
            icon="qr"
            onPress={() => router.push("/connect/scan")}
            accessibilityHint={t("Opens the camera to scan the code shown by a device that is already signed in, or by your Hub's web app")}
          />
        </Animated.View>
        <Animated.View entering={reduced ? undefined : enter(1)}>
          <Button title={t("Enter Hub address")} icon="server" kind="tinted" onPress={() => router.push("/connect/hub")} />
        </Animated.View>
        <Animated.View entering={reduced ? undefined : enter(2)}>
          <Button
            title={t("Try the demo")}
            kind="plain"
            loading={starting}
            onPress={demo}
            accessibilityHint={t("Explore the app with sample mailboxes. Nothing is sent.")}
          />
        </Animated.View>
      </View>

      <Text variant="footnote" tone="secondary" style={[styles.center, styles.footer]}>
        {t("Your Hub is the server you or your family run. To connect this {device}, open Postern on a device that is already signed in, or your Hub's web app, and go to {path}.", { device: deviceNoun(), path: CONNECT_DEVICE_PATH })}
      </Text>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  container: { flexGrow: 1, paddingHorizontal: space.xxl, justifyContent: "space-between", gap: 28, maxWidth: 520, width: "100%", alignSelf: "center" },
  hero: { alignItems: "center", gap: 10, marginTop: space.xxl },
  logo: { width: 96, height: 96, borderRadius: 22, marginBottom: 10 },
  center: { textAlign: "center" },
  tagline: { maxWidth: 320 },
  notice: { padding: 14, borderRadius: radius.lg },
  actions: { gap: space.md },
  footer: { paddingHorizontal: space.sm },
});
