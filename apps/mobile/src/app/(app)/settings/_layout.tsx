import { Stack, useRouter } from "expo-router";
import { Platform } from "react-native";

import { TextButton } from "@/components/ui";
import { CONNECT_DEVICE } from "@/lib/copy";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

export const unstable_settings = { anchor: "index" };

// See (app)/_layout.tsx: before iOS 26 the bar is opaque and has to be painted like the page.
const LEGACY_HEADER = Platform.OS === "ios" && Number.parseInt(String(Platform.Version), 10) < 26;

export default function SettingsLayout() {
  const p = usePalette();
  const router = useRouter();
  const ios = Platform.OS === "ios";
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
      <Stack.Screen
        name="index"
        options={{
          title: t("Settings"),
          headerLargeTitleEnabled: ios,
          headerRight: () => <TextButton title={t("Done")} bold onPress={() => router.dismiss()} />,
        }}
      />
      <Stack.Screen name="account" options={{ title: t("Account") }} />
      <Stack.Screen name="devices" options={{ title: t("Devices") }} />
      <Stack.Screen name="watch" options={{ title: t("Apple Watch") }} />
      <Stack.Screen name="security" options={{ title: t("Security log") }} />
      <Stack.Screen name="mailboxes" options={{ title: t("Mailboxes") }} />
      <Stack.Screen name="mailbox/[id]" options={{ title: t("Mailbox") }} />
      <Stack.Screen name="add-mailbox" options={{ title: t("Add mailbox") }} />
      <Stack.Screen name="notifications" options={{ title: t("Notifications") }} />
      <Stack.Screen name="notifications-global" options={{ title: t("Global notifications") }} />
      <Stack.Screen name="notifications-mailboxes" options={{ title: t("Mailbox") }} />
      <Stack.Screen name="appearance" options={{ title: t("Appearance") }} />
      <Stack.Screen name="swipe" options={{ title: t("Swipe actions") }} />
      <Stack.Screen name="reading" options={{ title: t("Reading & sending") }} />
      <Stack.Screen name="pair" options={{ title: CONNECT_DEVICE }} />
      <Stack.Screen name="about" options={{ title: t("About") }} />
    </Stack>
  );
}
