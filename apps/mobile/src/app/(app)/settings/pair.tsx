import { isHubUnreachableError } from "@postern/core";
import type { PairingCode } from "@postern/protocol";
import { useCallback, useEffect, useState } from "react";
import { ScrollView, StyleSheet, View } from "react-native";
import QRCode from "react-native-qrcode-svg";

import { Button, EmptyState, ErrorState, Spinner, Text } from "@/components/ui";
import { useClient, useIsDemo } from "@/data/ClientProvider";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";
import { mono } from "@/theme/typography";

/**
 * Connect a device: shows a one-time QR code. The new device scans it and asks
 * to connect; this device then gets the request (handled app-wide) to approve.
 */
export default function ConnectDevice() {
  const p = usePalette();
  const client = useClient();
  const demo = useIsDemo();
  const [code, setCode] = useState<PairingCode | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [now, setNow] = useState(() => Date.now());

  const create = useCallback(async () => {
    setError(null);
    setCode(null);
    try {
      setCode(await client.api.pairing.create());
    } catch (err) {
      setError(err ?? new Error("failed"));
    }
  }, [client]);

  // The first code, when the screen opens. "New code" and "Try again" use create().
  useEffect(() => {
    let cancelled = false;
    client.api.pairing.create().then(
      (c) => {
        if (!cancelled) setCode(c);
      },
      (err: unknown) => {
        if (!cancelled) setError(err ?? new Error("failed"));
      },
    );
    return () => {
      cancelled = true;
    };
  }, [client]);

  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);

  const remaining = code ? Math.max(0, Math.round((Date.parse(code.expiresAt) - now) / 1000)) : 0;
  const expired = !!code && remaining === 0;

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Text variant="body" tone="secondary" style={styles.center}>
        {t("On the new device, open Postern and choose “Scan QR code”. You'll be asked to approve it here.")}
      </Text>
      {error ? (
        isHubUnreachableError(error) ? (
          <EmptyState
            icon="hubOffline"
            title={t("Can't reach your Hub")}
            message={t("Connecting a device needs your Hub. Try again once it's back.")}
            action={<Button title={t("Try again")} kind="tinted" onPress={() => void create()} />}
          />
        ) : (
          <ErrorState error={error} title={t("No code could be made")} fallback={t("Try again in a moment.")} onRetry={() => void create()} />
        )
      ) : null}
      {!code && !error ? <Spinner style={styles.spinner} /> : null}
      {code ? (
        <View style={styles.qrWrap}>
          <View
            style={[styles.qr, expired && styles.expired]}
            accessible
            accessibilityRole="image"
            accessibilityLabel={t("QR code to connect a device. Code {code}", { code: code.code.split("").join(" ") })}
          >
            <QRCode value={code.qr} size={232} backgroundColor="#FFFFFF" color="#0B0B0F" quietZone={14} ecl="M" />
          </View>
          <Text variant="title2" style={{ fontFamily: mono, letterSpacing: 3 }} selectable>
            {code.code}
          </Text>
          <Text variant="footnote" tone={expired ? "danger" : "secondary"} accessibilityLiveRegion="polite">
            {expired ? t("This code has run out.") : t("Valid for {time}", { time: `${Math.floor(remaining / 60)}:${String(remaining % 60).padStart(2, "0")}` })}
          </Text>
          {expired ? <Button title={t("New code")} onPress={() => void create()} /> : null}
          <Text variant="footnote" tone="secondary" style={styles.center} selectable>
            {demo
              ? t("No camera on the other device? Choose “Enter the code instead” there, or open {url}. (Codes from the demo don't work on real devices.)", { url: code.url })
              : t("No camera on the other device? Choose “Enter the code instead” there, or open {url}.", { url: code.url })}
          </Text>
        </View>
      ) : null}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  content: { padding: space.xl, gap: space.xl, alignItems: "stretch" },
  center: { textAlign: "center" },
  spinner: { marginTop: 40 },
  qrWrap: { alignItems: "center", gap: space.md },
  qr: { padding: 6, backgroundColor: "#FFFFFF", borderRadius: 24 },
  expired: { opacity: 0.25 },
});
