import { useCallback, useEffect, useState } from "react";
import { Alert, AppState, ScrollView, StyleSheet } from "react-native";

import { useSnackbar } from "@/components/Snackbar";
import { Row, Section } from "@/components/ui";
import { useSession } from "@/data/ClientProvider";
import { usePref } from "@/data/prefs";
import { haptic } from "@/lib/haptics";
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
      snack.show({ message: delivery === "delivered" ? "Your Apple Watch is connected" : "Your Apple Watch connects the next time Postern opens on it" });
    } catch (err) {
      haptic.error();
      snack.show({ message: err instanceof WatchSetupError ? err.message : "The watch couldn't be connected.", tone: "error" });
    } finally {
      setBusy(false);
      setStatus(watchStatus());
    }
  }, [session, snack]);

  const disconnect = () =>
    Alert.alert("Disconnect your Apple Watch?", "Postern on the watch is signed out and its mail removed from it. Connect it again any time.", [
      { text: "Cancel", style: "cancel" },
      {
        text: "Disconnect",
        style: "destructive",
        onPress: () => {
          setBusy(true);
          void disconnectWatch(session).finally(() => {
            setBusy(false);
            snack.show({ message: "Your Apple Watch is disconnected" });
          });
        },
      },
    ]);

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Section
        title="Postern on Apple Watch"
        footer={
          problem ??
          "Your Inbox on your wrist: read, reply with dictation or a quick reply, archive, snooze. The watch gets its own sign-in to your Hub, listed in Devices, and uses your iPhone when it can't reach the Hub itself."
        }
      >
        <Row title="Status" value={deviceId ? "Connected" : "Not connected"} last={!session || !!problem} />
        {session && !problem ? (
          deviceId ? (
            <>
              <Row title={busy ? "Connecting…" : "Connect again"} onPress={() => void connect()} disabled={busy} />
              <Row title="Disconnect" destructive last onPress={disconnect} disabled={busy} />
            </>
          ) : (
            <Row title={busy ? "Connecting…" : "Connect Apple Watch"} onPress={() => void connect()} disabled={busy} last />
          )
        ) : null}
      </Section>
      {deviceId && problem ? (
        <Section>
          <Row title="Disconnect" destructive last onPress={disconnect} disabled={busy} />
        </Section>
      ) : null}
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 } });
