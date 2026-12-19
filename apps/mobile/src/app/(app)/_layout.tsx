import { Stack, usePathname, useRouter } from "expo-router";
import { useEffect, useRef } from "react";
import { Platform, StyleSheet, View } from "react-native";
import { useReducedMotion } from "react-native-reanimated";

import { Sidebar } from "@/components/Sidebar";
import { useClient } from "@/data/ClientProvider";
import { useColumns } from "@/lib/columns";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

// Mailboxes is always the bottom of the stack: a launch straight into the Inbox
// (see +native-intent) and deep links get it underneath, so Back has somewhere to go.
export const unstable_settings = { anchor: "index" };

const sheet = {
  presentation: "formSheet",
  sheetGrabberVisible: true,
  sheetCornerRadius: 24,
  headerShown: false,
} as const;

// Before iOS 26 a header without large title is an opaque bar in the navigation theme's card
// colour (white), which sits on top of the grey grouped pages. Paint it like the page there.
// From iOS 26 on the system's glass bar lets the page show through; setting a colour would
// replace it, so nothing is set.
const LEGACY_HEADER = Platform.OS === "ios" && Number.parseInt(String(Platform.Version), 10) < 26;

/**
 * The client is only ever replaced when mail has to come from another copy (this device ↔
 * the Hub): thread ids differ there, so what is open no longer exists. Go back to the
 * start instead of leaving dead screens. A message being written is left alone.
 * (A restart of the mail service on this device keeps the client, and with it every screen.)
 * Its own component, so the layout does not re-render on every navigation.
 */
function ResetOnClientSwap() {
  const router = useRouter();
  const pathname = usePathname();
  const client = useClient();
  const shown = useRef(client);
  const composing = pathname.startsWith("/compose");
  useEffect(() => {
    // While composing, the reset waits (the effect runs again when compose closes), so the
    // screens under it are not left pointing at threads of the other copy.
    if (shown.current === client || composing) return;
    shown.current = client;
    if (router.canDismiss()) router.dismissTo("/");
  }, [client, composing, router]);
  return null;
}

export default function AppLayout() {
  const p = usePalette();
  const reduced = useReducedMotion();
  const { split, sidebar } = useColumns();
  const ios = Platform.OS === "ios";
  const groupedHeader = LEGACY_HEADER ? { backgroundColor: p.groupedBackground } : undefined;

  return (
    <>
      <ResetOnClientSwap />
      {/* The same tree with and without the sidebar, so turning an iPad keeps every screen. */}
      <View style={styles.columns}>
        {sidebar ? <Sidebar /> : null}
        <View style={styles.main}>
          <Stack
            screenOptions={{
              headerTintColor: p.accent,
              headerTitleStyle: { color: p.text },
              headerLargeTitleEnabled: false,
              headerBackButtonDisplayMode: "minimal",
              headerShadowVisible: false,
              animation: reduced ? "fade" : "default",
              contentStyle: { backgroundColor: p.background },
            }}
            screenListeners={({ route, navigation }) => ({
              // An Inbox that was opened without animation at launch (`initial`) forgets that once
              // it is on screen, so going back from it slides like every other screen.
              transitionEnd: (e) => {
                const params = route.params as { initial?: string } | undefined;
                if (!e.data.closing && route.name === "list/[view]" && params?.initial) navigation.setParams({ initial: undefined });
              },
            })}
          >
            <Stack.Screen
              name="index"
              options={{ title: t("Mailboxes"), headerLargeTitleEnabled: ios, contentStyle: { backgroundColor: p.groupedBackground }, headerStyle: groupedHeader }}
            />
            <Stack.Screen
              name="list/[view]"
              options={({ route }) => ({
                headerLargeTitleEnabled: ios,
                headerBackButtonDisplayMode: "default",
                animation: (route.params as { initial?: string } | undefined)?.initial ? "none" : reduced ? "fade" : "default",
              })}
            />
            <Stack.Screen name="thread/[id]" options={{ title: "", headerStyle: groupedHeader }} />
            <Stack.Screen name="search" options={{ title: t("Search") }} />
            <Stack.Screen name="drafts" options={{ title: t("Drafts"), headerLargeTitleEnabled: ios, headerBackVisible: !sidebar, gestureEnabled: !sidebar }} />
            <Stack.Screen name="scheduled" options={{ title: t("Scheduled"), headerLargeTitleEnabled: ios, headerBackVisible: !sidebar, gestureEnabled: !sidebar }} />
            {/* Full screen on a wide screen: in a sheet that stops short of the bottom edge, the bar
                above the keyboard floats too high and covers the line being typed. */}
            <Stack.Screen name="compose" options={{ presentation: split ? "fullScreenModal" : "modal", headerShown: true }} />
            <Stack.Screen name="snooze" options={{ ...sheet, sheetAllowedDetents: [0.62, 1] }} />
            <Stack.Screen name="move" options={{ ...sheet, sheetAllowedDetents: [0.6, 1] }} />
            <Stack.Screen name="tags" options={{ ...sheet, sheetAllowedDetents: [0.5, 1] }} />
            {/* Fixed detents: with "fit to contents" a long list of actions ran off the screen and could not scroll. */}
            <Stack.Screen name="actions" options={{ ...sheet, sheetAllowedDetents: [0.6, 1] }} />
            <Stack.Screen name="settings" options={{ presentation: "modal", headerShown: false }} />
          </Stack>
        </View>
      </View>
    </>
  );
}

const styles = StyleSheet.create({
  columns: { flex: 1, flexDirection: "row" },
  main: { flex: 1 },
});
