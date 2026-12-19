import { Stack } from "expo-router";
import { Platform } from "react-native";

import { deviceNoun } from "@/lib/device";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

// A pairing link that opens the app (signed out) lands on the pairing screen with the welcome
// screen underneath, so "Cancel" and the back swipe have somewhere to go.
export const unstable_settings = { anchor: "index" };

// See (app)/_layout.tsx: before iOS 26 the bar is opaque and has to be painted like the page.
const LEGACY_HEADER = Platform.OS === "ios" && Number.parseInt(String(Platform.Version), 10) < 26;

export default function ConnectLayout() {
  const p = usePalette();
  return (
    <Stack
      screenOptions={{
        headerTintColor: p.accent,
        headerTitleStyle: { color: p.text },
        headerBackButtonDisplayMode: "minimal",
        headerShadowVisible: false,
        headerStyle: LEGACY_HEADER ? { backgroundColor: p.groupedBackground } : undefined,
        contentStyle: { backgroundColor: p.groupedBackground },
      }}
    >
      <Stack.Screen name="index" options={{ headerShown: false }} />
      <Stack.Screen name="hub" options={{ title: t("Connect to your Hub"), headerLargeTitleEnabled: false }} />
      <Stack.Screen
        name="scan"
        options={{ presentation: "fullScreenModal", headerShown: false, contentStyle: { backgroundColor: "#000" } }}
      />
      <Stack.Screen name="pairing" options={{ title: t("Connect this {device}", { device: deviceNoun() }), gestureEnabled: false }} />
    </Stack>
  );
}
