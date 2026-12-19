import { useGlobalSearchParams, usePathname, useRouter, type Href } from "expo-router";
import { useCallback } from "react";
import { StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { MailboxList, placeOf } from "@/app/(app)/index";
import { SIDEBAR_WIDTH } from "@/lib/columns";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";

import { HeaderButton, Text } from "./ui";

/** The mailboxes, beside everything else when the window is wide enough. */
export function Sidebar() {
  const router = useRouter();
  const p = usePalette();
  const insets = useSafeAreaInsets();
  const pathname = usePathname();
  const params = useGlobalSearchParams<{ view?: string; mailbox?: string }>();
  const current = pathname.startsWith("/list/") ? `${params.view}|${params.mailbox ?? ""}` : placeOf(pathname as Href);

  // Another place replaces the one on screen; it does not pile on top of it.
  const open = useCallback(
    (href: Href) => {
      const place = placeOf(href);
      if (place.startsWith("/settings")) router.push(href);
      else router.dismissTo(href);
    },
    [router],
  );

  return (
    <View style={[styles.sidebar, { backgroundColor: p.groupedBackground, borderRightColor: p.separator, paddingTop: insets.top, paddingLeft: insets.left }]}>
      <View style={styles.header}>
        <HeaderButton icon="settings" label={t("Settings")} onPress={() => router.push("/settings")} />
        <Text variant="headline" accessibilityRole="header">
          Mailboxes
        </Text>
        <HeaderButton icon="search" label={t("Search all mail")} onPress={() => router.push("/search")} />
      </View>
      <MailboxList onOpen={open} current={current} />
    </View>
  );
}

const styles = StyleSheet.create({
  sidebar: { width: SIDEBAR_WIDTH, borderRightWidth: StyleSheet.hairlineWidth },
  header: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", paddingHorizontal: space.sm, minHeight: 52 },
});
