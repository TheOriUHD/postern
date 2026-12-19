import { ApiClient, ApiError, decodeEdgeHeaders, userMessage } from "@postern/core";
import type { PairingClaim } from "@postern/protocol";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useCallback, useEffect, useState } from "react";
import { ActivityIndicator, ScrollView, StyleSheet, View } from "react-native";

import { Icon } from "@/components/Icon";
import { Button, Text } from "@/components/ui";
import { useSession } from "@/data/ClientProvider";
import { CONNECT_DEVICE_PATH } from "@/lib/copy";
import { CLIENT_KIND, deviceName, deviceNoun } from "@/lib/device";
import { devicePublicKey } from "@/lib/deviceKeys";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { hubHost, isInsecurePublicHub, isPrivateHost, normalizeHubUrl, wasTypedPairing } from "@/lib/session";
import { usePalette } from "@/theme/ThemeProvider";
import { radius, space } from "@/theme/tokens";
import { mono } from "@/theme/typography";

type Phase =
  | { kind: "claiming" }
  | { kind: "waiting"; claim: PairingClaim }
  | { kind: "approved" }
  | { kind: "failed"; message: string; retry: boolean };

const POLL_MS = 2000;
const EXPIRED = t("The request ran out of time before it was approved. Try again.");

export default function Pairing() {
  const p = usePalette();
  const router = useRouter();
  const params = useLocalSearchParams<{ hub?: string; code?: string; edge?: string }>();
  const hub = params.hub ? normalizeHubUrl(params.hub) : null;
  const code = params.code?.trim() ?? "";
  // The access key from the QR code: without it a Hub behind an access check can't be reached at all.
  const edgeParam = params.edge ?? "";
  const { signIn } = useSession();
  const [phase, setPhase] = useState<Phase>({ kind: "claiming" });
  const [attempt, setAttempt] = useState(0);
  const [name] = useState(deviceName);
  // A link or QR code can come from anyone: nothing is sent to the Hub it names until the user
  // has seen which Hub that is and said yes.
  const [confirmed, setConfirmed] = useState(() => !!hub && wasTypedPairing(hub, code));

  const run = useCallback(
    (signal: AbortSignal) => {
      if (!hub || !code) return;
      const edge = decodeEdgeHeaders(edgeParam);
      const api = new ApiClient({ baseUrl: hub, client: CLIENT_KIND, auth: { kind: "bearer", token: null }, getRetries: 0, edgeHeaders: edge });
      void (async () => {
        let claim: PairingClaim;
        try {
          // Zero-access: the approving device seals the account key to this device's key.
          const publicKey = await devicePublicKey();
          claim = await api.pairing.claim({ code, client: CLIENT_KIND, deviceName: name, ...(publicKey ? { publicKey } : {}) });
        } catch (err) {
          if (signal.aborted) return;
          haptic.error();
          const message =
            err instanceof ApiError && (err.code === "not_found" || err.code === "gone")
              ? t("This code has expired or was already used. Make a new one on your other device: {path}.", { path: CONNECT_DEVICE_PATH })
              : err instanceof ApiError && err.code === "gateway"
                ? t("Your Hub has an extra access check in front of it. Scan the QR code from the Hub's web app ({path}): it lets this {device} through.", { path: CONNECT_DEVICE_PATH, device: deviceNoun() })
                : err instanceof ApiError && err.isNetwork
                  ? t("Can't reach {host}. Is this {device} on a network that can reach your Hub?", { host: hub.replace(/^https?:\/\//, ""), device: deviceNoun() })
                  : userMessage(err, t("That didn't work. Try again."));
          setPhase({ kind: "failed", message, retry: true });
          return;
        }
        if (signal.aborted) return;
        setPhase({ kind: "waiting", claim });
        const deadline = Date.parse(claim.expiresAt) || Date.now() + 5 * 60_000;
        let auth: NonNullable<Awaited<ReturnType<typeof api.pairing.status>>["auth"]> | null = null;
        let sealedAccountKey: string | undefined;
        while (!signal.aborted && !auth) {
          await new Promise((r) => setTimeout(r, POLL_MS));
          if (signal.aborted) return;
          if (Date.now() > deadline) {
            setPhase({ kind: "failed", message: EXPIRED, retry: true });
            return;
          }
          try {
            const status = await api.pairing.status(claim.claimId, claim.pollToken);
            if (signal.aborted) return;
            if (status.status === "approved" && status.auth) {
              auth = status.auth;
              sealedAccountKey = status.sealedAccountKey ?? status.auth.sealedAccountKey;
            } else if (status.status === "denied") {
              haptic.error();
              setPhase({ kind: "failed", message: t("The request was declined on your other device."), retry: false });
              return;
            } else if (status.status === "expired") {
              setPhase({ kind: "failed", message: EXPIRED, retry: true });
              return;
            }
          } catch (err) {
            // Transient network errors: keep polling until the deadline.
            if (err instanceof ApiError && !err.isTransient) {
              setPhase({ kind: "failed", message: userMessage(err, t("That didn't work. Try again.")), retry: true });
              return;
            }
          }
        }
        if (!auth || signal.aborted) return;
        // Approved: the polling is over. Signing in (the first start on this device) is its own
        // step, and if it fails the screen says so instead of waiting for the request to expire.
        setPhase({ kind: "approved" });
        haptic.success();
        try {
          await signIn(hub, { ...auth, edgeHeaders: auth.edgeHeaders ?? edge ?? undefined, ...(sealedAccountKey ? { sealedAccountKey } : {}) });
        } catch (err) {
          if (signal.aborted) return;
          haptic.error();
          setPhase({
            kind: "failed",
            message: t("Your other device approved this {device}, but setting it up didn't finish. {detail}", { device: deviceNoun(), detail: userMessage(err, t("Scan a new code to try again.")) }),
            // The code is used up: a new one is needed.
            retry: false,
          });
        }
      })();
    },
    [hub, code, edgeParam, name, signIn],
  );

  const invalid = !hub || !code;
  const shown: Phase = invalid ? { kind: "failed", message: t("This code is incomplete. Scan the QR code again."), retry: false } : phase;

  useEffect(() => {
    if (!confirmed) return;
    const ctrl = new AbortController();
    run(ctrl.signal);
    return () => ctrl.abort();
  }, [run, attempt, confirmed]);

  const cancel = () => (router.canGoBack() ? router.back() : router.replace("/connect"));

  if (!invalid && !confirmed && hub) {
    const insecure = hub.startsWith("http://");
    return (
      <ScrollView style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.container} contentInsetAdjustmentBehavior="automatic">
        <View style={[styles.card, { backgroundColor: p.surface }]}>
          <Icon name="server" size={36} color={p.accent} />
          <Text variant="title2" style={styles.center} accessibilityRole="header">
            {t("Connect to this Hub?")}
          </Text>
          <Text variant="title3" weight="700" style={styles.center} selectable>
            {hubHost(hub)}
          </Text>
          <Text variant="body" tone="secondary" style={styles.center}>
            {t("This {device} will sign in to the Hub at this address and show its mail. Continue only if it is your Hub, the one whose QR code or link you just opened.", { device: deviceNoun() })}
          </Text>
          {insecure ? (
            <Text variant="footnote" weight="600" style={[styles.center, { color: isPrivateHost(hub) ? p.warning : p.danger }]}>
              {isInsecurePublicHub(hub)
                ? t("Not encrypted (HTTP) over the internet: anyone on the way could read your mail. Only continue if you know why this Hub has no HTTPS.")
                : t("Not encrypted (HTTP). Fine on your own network.")}
            </Text>
          ) : null}
        </View>
        <View style={styles.actions}>
          <Button title={t("Continue")} kind={isInsecurePublicHub(hub) ? "tinted" : "filled"} destructive={isInsecurePublicHub(hub)} onPress={() => setConfirmed(true)} />
          <Button title={t("Cancel")} kind="plain" onPress={cancel} />
        </View>
      </ScrollView>
    );
  }

  return (
    <ScrollView
      style={{ backgroundColor: p.groupedBackground }}
      contentContainerStyle={styles.container}
      contentInsetAdjustmentBehavior="automatic"
    >
      <View style={[styles.card, { backgroundColor: p.surface }]}>
        {shown.kind === "failed" ? (
          <Icon name="warning" size={40} color={p.warning} />
        ) : shown.kind === "approved" ? (
          <Icon name="checkCircle" size={44} color={p.success} />
        ) : (
          <ActivityIndicator size="large" color={p.accent} />
        )}
        <Text variant="title2" style={styles.center} accessibilityRole="header" accessibilityLiveRegion="polite">
          {shown.kind === "claiming"
            ? t("Contacting your Hub…")
            : shown.kind === "waiting"
              ? t("Approve on your other device")
              : shown.kind === "approved"
                ? t("Approved")
                : t("Couldn't connect this {device}", { device: deviceNoun() })}
        </Text>
        <Text variant="body" tone="secondary" style={styles.center}>
          {shown.kind === "failed"
            ? shown.message
            : shown.kind === "approved"
              ? t("Setting up your mailboxes… The first time can take up to half a minute.")
              : t("A request from “{name}” is waiting. Confirm it on the device that shows the QR code.", { name })}
        </Text>
        {shown.kind === "approved" ? <ActivityIndicator color={p.textSecondary} /> : null}
        {shown.kind === "waiting" || shown.kind === "claiming" ? (
          <View style={[styles.codeBox, { backgroundColor: p.fill }]} accessible accessibilityLabel={t("Code {code}", { code: code.split("").join(" ") })}>
            <Text variant="title3" style={{ fontFamily: mono, letterSpacing: 2 }}>
              {code}
            </Text>
          </View>
        ) : null}
        {hub ? (
          <Text variant="subhead" weight="600" tone="secondary" style={styles.center}>
            {hub.replace(/^https?:\/\//, "")}
          </Text>
        ) : null}
      </View>

      {shown.kind === "failed" ? (
        <View style={styles.actions}>
          {shown.retry ? (
            <Button
              title={t("Try again")}
              onPress={() => {
                setPhase({ kind: "claiming" });
                setAttempt((a) => a + 1);
              }}
            />
          ) : null}
          <Button title={t("Scan another code")} kind={shown.retry ? "tinted" : "filled"} onPress={() => router.replace("/connect/scan")} />
        </View>
      ) : shown.kind === "approved" ? null : (
        <Button title={t("Cancel")} kind="plain" onPress={cancel} />
      )}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  container: { padding: space.xl, gap: space.xl, maxWidth: 560, width: "100%", alignSelf: "center" },
  card: { borderRadius: radius.xl + 2, padding: 28, alignItems: "center", gap: space.md },
  center: { textAlign: "center" },
  codeBox: { paddingHorizontal: 18, paddingVertical: 10, borderRadius: radius.md, marginTop: space.xs },
  actions: { gap: space.md },
});
