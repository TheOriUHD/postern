import { useCallback, useEffect, useState } from "react";
import { Alert, AppState, ScrollView, StyleSheet } from "react-native";

import { useSnackbar } from "@/components/Snackbar";
import { Row, Section } from "@/components/ui";
import { useSession } from "@/data/ClientProvider";
import { usePref } from "@/data/prefs";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { connectWatch, disconnectWatch, watchProblem, watchStatus, WatchSetupError } from "@/lib/watch";
import { usePalette } from "@/theme/ThemeProvider";

/**
 * Postern on the Apple Watch: connect it (it gets a device sign-in of its own, made here and handed
 * over) or disconnect it. The watch's own "Connect" button asks from the watch side.
 */
export default function WatchSettings() {
  const p = usePalette();
  const snack = useSnackbar();
  const { state } = useSession();
  const session = state.status === "signedIn" && state.session.mode === "hub" ? state.session : null;
  const [deviceId] = usePref("watchDeviceId");
  const [status, setStatus] = useState(watchStatus);
  const [busy, setBusy] = useState(false);

  // A watch paired or the app installed meanwhile: look again when the app comes back.
  useEffect(() => {
    const sub = AppState.addEventListener("change", (s) => {
      if (s === "active") setStatus(watchStatus());
    });
    return () => sub.remove();
  }, []);

  const problem = watchProblem(status);

  const connect = useCallback(async () => {
    if (!session) return;
    setBusy(true);
    try {
      const { delivery } = await connectWatch(session);
      haptic.success();
      snack.show({ message: delivery === "delivered" ? t("Your Apple Watch is connected") : t("Your Apple Watch connects the next time Postern opens on it") });
    } catch (err) {
      haptic.error();
      snack.show({ message: err instanceof WatchSetupError ? err.message : t("The watch couldn't be connected."), tone: "error" });
    } finally {
      setBusy(false);
      setStatus(watchStatus());
    }
  }, [session, snack]);

  const disconnect = () =>
    Alert.alert(t("Disconnect your Apple Watch?"), t("Postern on the watch is signed out and its mail removed from it. Connect it again any time."), [
      { text: t("Cancel"), style: "cancel" },
      {
        text: t("Disconnect"),
        style: "destructive",
        onPress: () => {
          setBusy(true);
          void disconnectWatch(session).finally(() => {
            setBusy(false);
            snack.show({ message: t("Your Apple Watch is disconnected") });
          });
        },
      },
    ]);

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Section
        title={t("Postern on Apple Watch")}
        footer={
          problem ??
          t("Your Inbox on your wrist: read, reply with dictation or a quick reply, archive, snooze. The watch gets its own sign-in to your Hub, listed in Devices, and uses your iPhone when it can't reach the Hub itself.")
        }
      >
        <Row title={t("Status")} value={deviceId ? t("Connected") : t("Not connected")} last={!session || !!problem} />
        {session && !problem ? (
          deviceId ? (
            <>
              <Row title={busy ? t("Connecting…") : t("Connect again")} onPress={() => void connect()} disabled={busy} />
              <Row title={t("Disconnect")} destructive last onPress={disconnect} disabled={busy} />
            </>
          ) : (
            <Row title={busy ? t("Connecting…") : t("Connect Apple Watch")} onPress={() => void connect()} disabled={busy} last />
          )
        ) : null}
      </Section>
      {deviceId && problem ? (
        <Section>
          <Row title={t("Disconnect")} destructive last onPress={disconnect} disabled={busy} />
        </Section>
      ) : null}
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 } });
