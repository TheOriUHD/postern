import { ApiError, userMessage } from "@postern/core";
import { useCallback, useEffect, useRef, useState } from "react";
import { AppState, Modal, ScrollView, StyleSheet, View } from "react-native";

import { onEngineLockMessage } from "@/data/accountLock";
import { useClient, useClientRoute, useIsDemo } from "@/data/ClientProvider";
import { engineLocked, giveEngineAccountKey } from "@/data/engine";
import { useAppCovered } from "@/data/lockState";
import { deviceNoun } from "@/lib/device";
import { keepAccountKey, storedAccountKey, unlockHubWithKey } from "@/lib/deviceKeys";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { radius, space } from "@/theme/tokens";

import { Icon } from "./Icon";
import { Button, Field, Text } from "./ui";

/**
 * What is asked of the user while the Hub keeps their data locked:
 * - "password": the mail engine on this device unlocks it with the password (it derives the keys
 *   here; the Hub never sees the password) and this device keeps the account key from then on;
 * - "elsewhere": mail comes through the Hub (no engine on this device), which can't derive the
 *   keys: another device or the Hub's web app has to unlock it.
 */
type Need = "password" | "elsewhere";

const WRONG_PASSWORD = t("That password doesn't unlock your data.");

/**
 * Zero-access (docs/dev/ZERO-ACCESS.md, "The engine unlocks"): after a Hub restart the user's
 * data stays locked until a device unlocks it. With the account key on this device that happens
 * without the user (the engine was given it at start; mail through the Hub is unlocked from
 * here). Only without the key, or with an old one, does this screen ask for the password.
 */
export function AccountUnlock() {
  const client = useClient();
  const demo = useIsDemo();
  const route = useClientRoute();
  const direct = route?.mode === "direct";
  const ready = route !== null && route.baseUrl !== "";
  const covered = useAppCovered();
  const p = usePalette();
  const [locked, setLocked] = useState(false);
  const [hidden, setHidden] = useState(false);
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  /**
   * Where the stored key was already handed over in this lock episode (the engine or the Hub): a
   * new "locked" from there means it didn't work.
   */
  const keyTried = useRef<"direct" | "hub" | null>(null);
  const checking = useRef(false);

  const unlocked = useCallback(() => {
    keyTried.current = null;
    setLocked(false);
    setHidden(false);
    setPassword("");
    setError(null);
  }, []);

  const onLocked = useCallback(async () => {
    if (demo || checking.current) return;
    checking.current = true;
    try {
      const key = await storedAccountKey();
      if (key && keyTried.current !== (direct ? "direct" : "hub")) {
        keyTried.current = direct ? "direct" : "hub";
        if (direct) {
          // The engine unlocks with it and says so ("account.unlocked"), or says "locked" again.
          if (await giveEngineAccountKey(key)) return;
        } else {
          const result = await unlockHubWithKey();
          if (result === "unlocked" || result === "notLocked") {
            unlocked();
            void client.sync.pull().catch(() => undefined);
            return;
          }
          // The Hub didn't answer: try again at the next sign of the lock.
          if (result === "failed") {
            keyTried.current = null;
            return;
          }
        }
      }
      setLocked(true);
    } finally {
      checking.current = false;
    }
  }, [client, demo, direct, unlocked]);

  // The Hub's (or the engine's) hello says "locked", a request was answered 423, or the engine
  // reports whether it could unlock.
  useEffect(() => {
    if (demo) return;
    const offHello = client.sync.events.on("locked", () => void onLocked());
    const offApi = client.api.events.on("locked", () => void onLocked());
    // Newer core reports the engine's "account.unlocked" itself; the socket hook below covers older.
    const offUnlocked = client.sync.events.on("unlocked", unlocked);
    const offEngine = onEngineLockMessage((locked) => {
      if (locked) void onLocked();
      else unlocked();
    });
    return () => {
      offHello();
      offApi();
      offUnlocked();
      offEngine();
    };
  }, [client, demo, onLocked, unlocked]);

  // The engine's own state: once it is up, and whenever the app comes back to the front (where a
  // screen dismissed with "Not now" comes back too).
  useEffect(() => {
    if (demo || !ready) return;
    const check = () => {
      if (direct && engineLocked()) void onLocked();
    };
    const timer = setTimeout(check, 1500);
    const sub = AppState.addEventListener("change", (state) => {
      if (state !== "active") return;
      setHidden(false);
      check();
    });
    return () => {
      clearTimeout(timer);
      sub.remove();
    };
  }, [demo, direct, ready, onLocked]);

  const submit = async () => {
    if (!password || busy) return;
    setBusy(true);
    setError(null);
    try {
      const res = await client.api.request<{ accountKey?: string }>("POST", "/engine/unlock", { body: { password }, timeoutMs: 60_000 });
      if (res?.accountKey) await keepAccountKey(res.accountKey);
      haptic.success();
      unlocked();
      void client.sync.pull().catch(() => undefined);
    } catch (err) {
      haptic.error();
      setError(err instanceof ApiError && err.status === 403 ? WRONG_PASSWORD : userMessage(err, t("Your data couldn't be unlocked. Try again.")));
    } finally {
      setBusy(false);
    }
  };

  const checkAgain = async () => {
    setBusy(true);
    setError(null);
    try {
      const enc = await client.api.account.encryption();
      if (!enc.locked) {
        unlocked();
        void client.sync.pull().catch(() => undefined);
      } else setError(t("Your data is still locked."));
    } catch (err) {
      setError(userMessage(err, t("Your Hub can't be reached right now.")));
    } finally {
      setBusy(false);
    }
  };

  // What is asked depends on where mail comes from now (it can move between the engine and the Hub).
  const need: Need = direct ? "password" : "elsewhere";
  const visible = locked && !hidden && !covered && !demo;
  if (!visible) return null;

  return (
    <Modal visible animationType="slide" presentationStyle="fullScreen" statusBarTranslucent onRequestClose={() => setHidden(true)}>
      <ScrollView
        style={{ backgroundColor: p.groupedBackground }}
        contentContainerStyle={styles.container}
        keyboardShouldPersistTaps="handled"
        accessibilityViewIsModal
      >
        <View style={[styles.card, { backgroundColor: p.surface }]}>
          <View style={[styles.icon, { backgroundColor: p.accentSoft }]}>
            <Icon name="lock" size={28} color={p.accent} />
          </View>
          <Text variant="title2" style={styles.center} accessibilityRole="header">
            {need === "password" ? t("Unlock your data") : t("Your data is locked")}
          </Text>
          <Text variant="body" tone="secondary" style={styles.center}>
            {need === "password"
              ? t("Your Hub restarted, and your data is locked with your password. Enter it once to unlock it; this {device} then unlocks it by itself.", { device: deviceNoun() })
              : t("Your Hub restarted, and your data is locked with your password. Unlock it in Postern on another device or in your Hub's web app; this {device} can't while its mail comes through the Hub.", { device: deviceNoun() })}
          </Text>
        </View>
        {need === "password" ? (
          <View style={styles.gap}>
            <Field
              label={t("Password")}
              value={password}
              onChangeText={(v) => {
                setPassword(v);
                if (error) setError(null);
              }}
              secureTextEntry
              autoCapitalize="none"
              autoCorrect={false}
              autoComplete="current-password"
              textContentType="password"
              returnKeyType="go"
              onSubmitEditing={() => void submit()}
              autoFocus
              error={error}
            />
            <Button title={t("Unlock")} icon="lock" loading={busy} disabled={!password} onPress={() => void submit()} />
            <Button title={t("Not now")} kind="plain" disabled={busy} onPress={() => setHidden(true)} />
          </View>
        ) : (
          <View style={styles.gap}>
            {error ? (
              <Text variant="footnote" tone="danger" style={styles.center} accessibilityLiveRegion="polite">
                {error}
              </Text>
            ) : null}
            <Button title={t("Check again")} loading={busy} onPress={() => void checkAgain()} />
            <Button title={t("Not now")} kind="plain" disabled={busy} onPress={() => setHidden(true)} />
          </View>
        )}
      </ScrollView>
    </Modal>
  );
}

const styles = StyleSheet.create({
  container: { padding: space.xl, paddingTop: 72, gap: space.xl, maxWidth: 560, width: "100%", alignSelf: "center" },
  card: { borderRadius: radius.xl, padding: space.xxl, alignItems: "center", gap: space.md },
  icon: { width: 60, height: 60, borderRadius: 18, alignItems: "center", justifyContent: "center", marginBottom: space.sm },
  center: { textAlign: "center" },
  gap: { gap: 14 },
});
