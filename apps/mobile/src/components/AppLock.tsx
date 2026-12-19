import { Image } from "expo-image";
import * as LocalAuthentication from "expo-local-authentication";
import { useCallback, useEffect, useRef, useState } from "react";
import { AppState, Modal, Platform, StyleSheet } from "react-native";
import Animated from "react-native-reanimated";
import { FullWindowOverlay } from "react-native-screens";

import { useSingleton } from "@/data/hooks";
import { consumeAppLockEnabledHere, isSystemPromptOpen, setAppCovered } from "@/data/lockState";
import { useClient } from "@/data/ClientProvider";
import { getPrefs, setPrefs, subscribePrefs, usePref } from "@/data/prefs";
import { useUpdateSettings } from "@/data/settings";
import { deviceNoun } from "@/lib/device";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { motion } from "@/theme/tokens";

import { useSnackbar } from "./Snackbar";
import { Button, Text } from "./ui";

/** Re-lock after the app spent this long in the background. */
const RELOCK_AFTER_MS = 60_000;
/** The cover fades away; it never fades in (it has to hide the app at once). */
const FADE_OUT_MS = 160;

/**
 * App Lock (DeviceSettings.appLock): Face ID, Touch ID or the device passcode.
 *
 * The lock is part of the very first frame after launch, so no mail is visible
 * before it. On iOS it lives in a window-level overlay above modals and sheets.
 * The same view, without the "locked" text, hides the app while it is not active
 * (the app switcher shows it instead of mail). It appears at once and fades out.
 */
export function AppLock() {
  const client = useClient();
  const deviceSettings = useSingleton("deviceSettings");
  const user = useSingleton("user");
  const [savedLock] = usePref("appLock");
  // The store knows this device's settings once an account is in it (restored or synced). Until
  // then (an empty cache, a switch to the Hub's copy) the last known setting of this device holds,
  // so an empty store never opens the lock.
  const known = user != null;
  const enabled = known ? deviceSettings.appLock : savedLock;
  const p = usePalette();
  const { device: updateDevice } = useUpdateSettings();
  const snack = useSnackbar();
  const [locked, setLocked] = useState(enabled);
  const [covered, setCovered] = useState(false);
  const [fading, setFading] = useState(false);
  /** Goes up each time the app comes back from the background while locked: ask again. */
  const [returned, setReturned] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const backgroundAt = useRef<number | null>(null);
  const authenticating = useRef(false);
  /** Face ID was offered at least once (not yet when the app was started in the background). */
  const asked = useRef(false);
  const fadeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    if (known && savedLock !== deviceSettings.appLock) setPrefs({ appLock: deviceSettings.appLock });
  }, [known, savedLock, deviceSettings.appLock]);

  // Turned on while the app is open (on another device, or the setting only just arrived in an
  // empty store): lock now. Not when the user turned it on in Settings here, after Face ID.
  useEffect(() => {
    const read = () => (client.store.getSingleton("user") ? client.store.getSingleton("deviceSettings").appLock : getPrefs().appLock);
    let was = read();
    const check = () => {
      const now = read();
      if (now === was) return;
      was = now;
      if (!now) setLocked(false);
      else if (!consumeAppLockEnabledHere()) setLocked(true);
    };
    const offSettings = client.store.subscribe("deviceSettings", check);
    const offUser = client.store.subscribe("user", check);
    const offPrefs = subscribePrefs(check);
    return () => {
      offSettings();
      offUser();
      offPrefs();
    };
  }, [client]);

  const fadeOut = useCallback(() => {
    setFading(true);
    if (fadeTimer.current) clearTimeout(fadeTimer.current);
    fadeTimer.current = setTimeout(() => setFading(false), FADE_OUT_MS + 40);
  }, []);

  useEffect(
    () => () => {
      if (fadeTimer.current) clearTimeout(fadeTimer.current);
    },
    [],
  );

  const unlock = useCallback(async () => {
    if (authenticating.current) return;
    authenticating.current = true;
    setError(null);
    try {
      // Nothing to check against (the passcode was removed after App Lock was turned on):
      // the lock could never open again, and it protects nothing. Turn it off and say so.
      const level = await LocalAuthentication.getEnrolledLevelAsync().catch(() => null);
      if (level === LocalAuthentication.SecurityLevel.NONE) {
        setLocked(false);
        fadeOut();
        setPrefs({ appLock: false });
        void updateDevice({ appLock: false });
        snack.show({ message: t("App Lock was turned off because this {device} has no passcode.", { device: deviceNoun() }), duration: 6000 });
        return;
      }
      const res = await LocalAuthentication.authenticateAsync({
        promptMessage: t("Unlock Postern"),
        cancelLabel: t("Cancel"),
        disableDeviceFallback: false,
      });
      if (res.success) {
        setLocked(false);
        fadeOut();
      } else if (res.error !== "user_cancel" && res.error !== "system_cancel" && res.error !== "app_cancel") {
        setError(res.error === "lockout" ? t("Too many tries. Unlock with your passcode.") : t("That didn't work. Try again."));
      }
    } finally {
      authenticating.current = false;
    }
  }, [fadeOut, snack, updateDevice]);

  useEffect(() => {
    if (!enabled) return;
    const sub = AppState.addEventListener("change", (state) => {
      if (state === "background") {
        backgroundAt.current ??= Date.now();
        setCovered(true);
      } else if (state === "inactive") {
        // Leaving for the app switcher starts here, and the system takes its picture of the
        // app soon after: cover now. Prompts the app opened itself are not "leaving".
        if (!isSystemPromptOpen()) setCovered(true);
      } else if (state === "active") {
        const wasAway = backgroundAt.current !== null;
        const away = backgroundAt.current ? Date.now() - backgroundAt.current : 0;
        backgroundAt.current = null;
        setCovered(false);
        if (away > RELOCK_AFTER_MS) setLocked(true);
        else fadeOut();
        // Back from the background (not merely from a system prompt, such as Face ID's own), or
        // opened for the first time after being started in the background (no prompt yet).
        if (wasAway || !asked.current) setReturned((n) => n + 1);
      }
    });
    return () => sub.remove();
  }, [enabled, fadeOut]);

  // Ask once when the lock comes up and once per return from the background; after a
  // cancelled prompt the "Unlock" button is the way in (no prompt loop).
  useEffect(() => {
    if (!locked || !enabled || AppState.currentState !== "active") return;
    asked.current = true;
    void unlock();
  }, [locked, enabled, returned, unlock]);

  const visible = enabled && (locked || covered);
  useEffect(() => {
    setAppCovered(visible);
    return () => setAppCovered(false);
  }, [visible]);

  if (!visible && !(enabled && fading)) return null;

  const content = (
    <Animated.View
      pointerEvents={visible ? "auto" : "none"}
      style={[
        styles.fill,
        { backgroundColor: p.groupedBackground, opacity: visible ? 1 : 0, transitionProperty: "opacity", transitionDuration: visible ? 0 : FADE_OUT_MS, transitionTimingFunction: motion.easeOutCss },
      ]}
    >
      <Image source={require("@/assets/images/icon.png")} style={styles.logo} accessibilityLabel="Postern" />
      {locked ? (
        <>
          <Text variant="title2" accessibilityRole="header">
            {t("Postern is locked")}
          </Text>
          {error ? (
            <Text variant="subhead" tone="danger" style={styles.center} accessibilityLiveRegion="polite">
              {error}
            </Text>
          ) : null}
          <Button title={t("Unlock")} icon="faceId" onPress={() => void unlock()} style={styles.button} />
        </>
      ) : null}
    </Animated.View>
  );

  if (Platform.OS === "ios") {
    return <FullWindowOverlay unstable_accessibilityContainerViewIsModal={visible}>{content}</FullWindowOverlay>;
  }
  // Android: a full-screen Modal covers dialogs and the compose screen as well.
  return (
    <Modal visible animationType="none" presentationStyle="fullScreen" statusBarTranslucent onRequestClose={() => undefined}>
      {content}
    </Modal>
  );
}

const styles = StyleSheet.create({
  fill: { position: "absolute", top: 0, left: 0, right: 0, bottom: 0, alignItems: "center", justifyContent: "center", gap: 16, padding: 32 },
  logo: { width: 84, height: 84, borderRadius: 20, marginBottom: 8 },
  center: { textAlign: "center" },
  button: { alignSelf: "stretch", maxWidth: 360, marginTop: 8 },
});
