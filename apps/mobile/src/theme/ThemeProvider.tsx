import { DarkTheme, DefaultTheme, ThemeProvider as NavigationThemeProvider, type Theme } from "expo-router";
import { createContext, use, useCallback, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from "react";
import * as SystemUI from "expo-system-ui";
import { AccessibilityInfo, Appearance, Platform, useColorScheme } from "react-native";

import { useMaybeClient } from "@/data/ClientProvider";

import { DEFAULT_ACCENT, makePalette, type Palette } from "./colors";

const PaletteContext = createContext<Palette>(makePalette("light"));

const NO_SUBSCRIBE = () => () => undefined;

/** The system's "Increase Contrast" (iOS) or "High contrast text" (Android) setting, kept current. */
function useIncreasedContrast(): boolean {
  const [on, setOn] = useState(false);
  useEffect(() => {
    let alive = true;
    const read = Platform.OS === "ios" ? AccessibilityInfo.isDarkerSystemColorsEnabled() : AccessibilityInfo.isHighTextContrastEnabled();
    void read.then(
      (v) => {
        if (alive) setOn(v);
      },
      () => undefined,
    );
    const sub = AccessibilityInfo.addEventListener(Platform.OS === "ios" ? "darkerSystemColorsChanged" : "highTextContrastChanged", (v: boolean) => setOn(v));
    return () => {
      alive = false;
      sub.remove();
    };
  }, []);
  return on;
}

/**
 * Applies the account's theme and accent (synced settings) on top of the
 * system appearance. Forcing light/dark also re-themes native chrome
 * (headers, sheets, alerts) through Appearance.setColorScheme.
 */
export function AppThemeProvider({ children }: { children: ReactNode }) {
  const client = useMaybeClient();
  const subscribe = useCallback((cb: () => void) => (client ? client.store.subscribe("settings", cb) : () => undefined), [client]);
  const get = useCallback(() => (client ? client.store.getSingleton("settings") : null), [client]);
  const settings = useSyncExternalStore(client ? subscribe : NO_SUBSCRIBE, get, get);
  const pref = settings?.theme ?? "system";
  const accent = settings?.accent ?? DEFAULT_ACCENT;

  useEffect(() => {
    Appearance.setColorScheme(pref === "system" ? "unspecified" : pref);
  }, [pref]);

  const system = useColorScheme();
  const scheme: "light" | "dark" = pref === "system" ? (system === "dark" ? "dark" : "light") : pref;
  const highContrast = useIncreasedContrast();
  const palette = useMemo(() => makePalette(scheme, accent, highContrast), [scheme, accent, highContrast]);

  // The native root view shows through during fades, rotation and sign-in / sign-out:
  // keep it the colour of the page so dark mode has no white flashes.
  const rootColor = palette.background;
  useEffect(() => {
    void SystemUI.setBackgroundColorAsync(rootColor).catch(() => undefined);
  }, [rootColor]);

  const navTheme = useMemo<Theme>(() => {
    const base = scheme === "dark" ? DarkTheme : DefaultTheme;
    return {
      ...base,
      colors: {
        ...base.colors,
        primary: palette.accent,
        background: palette.background,
        card: palette.background,
        text: palette.text,
        border: palette.separator,
      },
    };
  }, [scheme, palette]);

  return (
    <PaletteContext value={palette}>
      <NavigationThemeProvider value={navTheme}>{children}</NavigationThemeProvider>
    </PaletteContext>
  );
}

export function usePalette(): Palette {
  return use(PaletteContext);
}
