import { Stack, useRouter } from "expo-router";
import { Platform } from "react-native";

import { TextButton } from "@/components/ui";
import { CONNECT_DEVICE } from "@/lib/copy";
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
          title: "Settings",
          headerLargeTitleEnabled: ios,
          headerRight: () => <TextButton title="Done" bold onPress={() => router.dismiss()} />,
        }}
      />
      <Stack.Screen name="account" options={{ title: "Account" }} />
      <Stack.Screen name="devices" options={{ title: "Devices" }} />
      <Stack.Screen name="watch" options={{ title: "Apple Watch" }} />
      <Stack.Screen name="security" options={{ title: "Security log" }} />
      <Stack.Screen name="mailboxes" options={{ title: "Mailboxes" }} />
      <Stack.Screen name="mailbox/[id]" options={{ title: "Mailbox" }} />
      <Stack.Screen name="add-mailbox" options={{ title: "Add mailbox" }} />
      <Stack.Screen name="notifications" options={{ title: "Notifications" }} />
      <Stack.Screen name="notifications-global" options={{ title: "Global notifications" }} />
      <Stack.Screen name="notifications-mailboxes" options={{ title: "Mailbox" }} />
      <Stack.Screen name="appearance" options={{ title: "Appearance" }} />
      <Stack.Screen name="swipe" options={{ title: "Swipe actions" }} />
      <Stack.Screen name="reading" options={{ title: "Reading & sending" }} />
      <Stack.Screen name="pair" options={{ title: CONNECT_DEVICE }} />
      <Stack.Screen name="about" options={{ title: "About" }} />
    </Stack>
  );
}
