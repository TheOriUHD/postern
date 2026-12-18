import "@/lib/polyfills";

import { Stack } from "expo-router";
import * as SplashScreen from "expo-splash-screen";
import { StatusBar } from "expo-status-bar";
import * as SystemUI from "expo-system-ui";
import { useEffect } from "react";
import { Appearance, Platform, StyleSheet } from "react-native";
import { GestureHandlerRootView } from "react-native-gesture-handler";
import { KeyboardProvider } from "react-native-keyboard-controller";

import { AccountUnlock } from "@/components/AccountUnlock";
import { AppLock } from "@/components/AppLock";
import { ActionSheetHost } from "@/components/ActionSheetHost";
import { SnackbarProvider } from "@/components/Snackbar";
import { ClientProvider, useSession } from "@/data/ClientProvider";
import { SessionBridges } from "@/data/SessionBridges";
import { makePalette } from "@/theme/colors";
import { AppThemeProvider, usePalette } from "@/theme/ThemeProvider";

void SplashScreen.preventAutoHideAsync().catch(() => undefined);
SplashScreen.setOptions({ duration: 200, fade: true });

// The native root view is white in both schemes (app.json has one colour). Give it the
// scheme's background before the first frame, while the splash still covers it, so dark
// mode never shows white behind a fading splash or a transition. The theme provider keeps
// it in step afterwards.
void SystemUI.setBackgroundColorAsync(makePalette(Appearance.getColorScheme() === "dark" ? "dark" : "light").background).catch(() => undefined);

export default function RootLayout() {
  return (
    <GestureHandlerRootView style={styles.flex}>
      <KeyboardProvider>
        <ClientProvider>
          <AppThemeProvider>
            <SnackbarProvider>
              <RootNavigator />
            </SnackbarProvider>
          </AppThemeProvider>
        </ClientProvider>
      </KeyboardProvider>
    </GestureHandlerRootView>
  );
}

function RootNavigator() {
  const { state } = useSession();
  const p = usePalette();

  // "loading" only lasts as long as reading the session and the saved mail from this
  // device: nothing on the network, and not the start of the in-app mail service.
  useEffect(() => {
    if (state.status !== "loading") void SplashScreen.hideAsync().catch(() => undefined);
  }, [state.status]);

  if (state.status === "loading") return null;
  const signedIn = state.status === "signedIn";

  return (
    <>
      <StatusBar style={p.scheme === "dark" ? "light" : "dark"} />
      <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: p.background } }}>
        <Stack.Protected guard={signedIn}>
          <Stack.Screen name="(app)" />
        </Stack.Protected>
        <Stack.Protected guard={!signedIn}>
          <Stack.Screen name="connect" />
        </Stack.Protected>
      </Stack>
      {signedIn ? (
        <>
          <SessionBridges />
          {/* Zero-access: asks for the password only when this device can't unlock the Hub itself. */}
          <AccountUnlock />
          {/* In the same first frame as the navigator: with App Lock on, no mail shows before the lock. */}
          <AppLock />
        </>
      ) : null}
      {Platform.OS === "android" ? <ActionSheetHost /> : null}
    </>
  );
}

const styles = StyleSheet.create({ flex: { flex: 1 } });
