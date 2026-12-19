import { ApiClient, ApiError, decodeEdgeHeaders, userMessage } from "@postern/core";
import { EDGE_PARAM, type EdgeHeaders, type HubInfo } from "@postern/protocol";
import * as Linking from "expo-linking";
import { useLocalSearchParams } from "expo-router";
import * as WebBrowser from "expo-web-browser";
import { useRef, useState } from "react";
import { ActivityIndicator, Alert, Platform, StyleSheet, View } from "react-native";
import { KeyboardAwareScrollView } from "react-native-keyboard-controller";

import { Icon } from "@/components/Icon";
import { Button, Field, Text } from "@/components/ui";
import { useSession } from "@/data/ClientProvider";
import { CLIENT_KIND, deviceName, deviceNoun } from "@/lib/device";
import { devicePublicKey, toBase64Url } from "@/lib/deviceKeys";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { keyboardScroll } from "@/lib/keyboardScroll";
import { createPkce } from "@/lib/pkce";
import { hubHost, isInsecurePublicHub, normalizeHubUrl, parseQuery } from "@/lib/session";
import { usePalette } from "@/theme/ThemeProvider";
import { radius, space } from "@/theme/tokens";

/**
 * info null: the Hub sits behind an access check (Cloudflare Access), which answers for it until
 * the browser has passed it.
 * settingUp: the browser sign-in worked; the first start on this device is under way.
 */
type Step = { kind: "url" } | { kind: "ready"; hub: string; info: HubInfo | null } | { kind: "settingUp"; hub: string; info: HubInfo | null };

function preAuthClient(hub: string, edgeHeaders?: EdgeHeaders | null): ApiClient {
  return new ApiClient({ baseUrl: hub, client: CLIENT_KIND, auth: { kind: "bearer", token: null }, getRetries: 0, edgeHeaders });
}

const NOT_A_HUB = t("There's no Postern Hub at this address. Check the address and try again.");

/**
 * Tries the address as typed; when no scheme was given and https fails, also tries http (LAN Hubs).
 * An http answer from an address on the internet is not used silently: `check` asks first.
 */
async function probe(input: string): Promise<{ hub: string; info: HubInfo | null }> {
  const hub = normalizeHubUrl(input);
  if (!hub) throw new Error(t("That doesn't look like a web address. It should look like mail.example.com."));
  const candidates = [hub];
  if (!/^https?:\/\//i.test(input.trim()) && hub.startsWith("https://")) candidates.push(hub.replace(/^https:/, "http:"));
  let lastErr: unknown;
  for (const base of candidates) {
    try {
      const info = await preAuthClient(base).info();
      if (!info || typeof info.apiVersion !== "number") throw new Error(NOT_A_HUB);
      return { hub: base, info };
    } catch (err) {
      // An access check in front of the Hub: the sign-in browser passes it (email code),
      // and the Hub then lets this phone through.
      if (err instanceof ApiError && err.code === "gateway") return { hub: base, info: null };
      lastErr = err;
    }
  }
  if (lastErr instanceof ApiError && lastErr.isNetwork) {
    throw new Error(t("Can't reach a Hub at this address. Check the address, and that this {device} is on a network that can reach it.", { device: deviceNoun() }));
  }
  if (lastErr instanceof ApiError && lastErr.status === 404) throw new Error(NOT_A_HUB);
  throw new Error(userMessage(lastErr, NOT_A_HUB));
}

/** "Use this Hub without encryption?" Resolves true only for an explicit yes. */
function confirmUnencrypted(host: string): Promise<boolean> {
  return new Promise((resolve) => {
    Alert.alert(
      t("This Hub isn't encrypted"),
      t(
        "{host} answers only over HTTP, without encryption. Your password and your mail would cross the internet readable by anyone on the way, and someone could pose as your Hub. Continue only if you know why this Hub has no HTTPS.",
        { host },
      ),
      [
        { text: t("Cancel"), style: "cancel", onPress: () => resolve(false) },
        { text: t("Connect without encryption"), style: "destructive", onPress: () => resolve(true) },
      ],
      { cancelable: true, onDismiss: () => resolve(false) },
    );
  });
}

/** What the browser sign-in will ask for, as whole sentences (the methods differ per Hub). */
function signInHint(info: HubInfo, device: string): string {
  const passkeys = Boolean(info.auth.passkeys);
  const oidc = info.auth.oidc?.name;
  if (passkeys && oidc) {
    return t("You'll sign in on your Hub's page in a secure browser window with a passkey or your password or {provider}. This {device} then stays signed in.", { provider: oidc, device });
  }
  if (passkeys) return t("You'll sign in on your Hub's page in a secure browser window with a passkey or your password. This {device} then stays signed in.", { device });
  if (oidc) return t("You'll sign in on your Hub's page in a secure browser window with your password or {provider}. This {device} then stays signed in.", { provider: oidc, device });
  return t("You'll sign in on your Hub's page in a secure browser window with your password. This {device} then stays signed in.", { device });
}

export default function ConnectHub() {
  const p = usePalette();
  const params = useLocalSearchParams<{ url?: string }>();
  const { signIn } = useSession();
  const [url, setUrl] = useState(params.url ?? "");
  const [step, setStep] = useState<Step>({ kind: "url" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inflight = useRef(false);

  const check = async () => {
    if (inflight.current) return;
    inflight.current = true;
    setBusy(true);
    setError(null);
    try {
      const { hub, info } = await probe(url);
      // Unencrypted over the internet (anyone on the way could read the password and the mail, or
      // pose as the Hub): only after an explicit yes. Addresses on this device or the local
      // network are allowed as they are.
      if (isInsecurePublicHub(hub) && !(await confirmUnencrypted(hubHost(hub)))) {
        setError(t("{host} can only be reached without encryption (HTTP). Set up HTTPS for your Hub, or connect over your local network.", { host: hubHost(hub) }));
        haptic.error();
        return;
      }
      setStep({ kind: "ready", hub, info });
      haptic.success();
    } catch (err) {
      setError(userMessage(err, NOT_A_HUB));
      haptic.error();
    } finally {
      inflight.current = false;
      setBusy(false);
    }
  };

  const signInWithBrowser = async (hub: string, info: HubInfo | null) => {
    setBusy(true);
    setError(null);
    try {
      const pkce = await createPkce();
      // postern://auth in builds, exp://…/--/auth in Expo Go (the Hub accepts exp:// only in dev mode).
      const redirectUri = Linking.createURL("auth");
      // Zero-access: the sign-in page seals the account key to this device's key.
      const publicKey = await devicePublicKey();
      const q = [
        ["redirect_uri", redirectUri],
        ["state", pkce.state],
        ["code_challenge", pkce.challenge],
        ["code_challenge_method", "S256"],
        ["client", CLIENT_KIND],
        ["device_name", deviceName()],
        ...(publicKey ? [["device_key", toBase64Url(publicKey)]] : []),
      ]
        .map(([k, v]) => `${k}=${encodeURIComponent(v!)}`)
        .join("&");
      const result = await WebBrowser.openAuthSessionAsync(`${hub}/app-login?${q}`, redirectUri, {
        preferEphemeralSession: false,
        showInRecents: true,
      });
      if (result.type !== "success") {
        setBusy(false);
        return;
      }
      const qs = result.url.includes("?") ? result.url.slice(result.url.indexOf("?") + 1).split("#")[0]! : "";
      const params = parseQuery(qs);
      if (params.error) throw new Error(t("The sign-in was canceled. Try again when you're ready."));
      if (params.state !== pkce.state) throw new Error(t("That sign-in didn't match this request. Please try again."));
      if (!params.code) throw new Error(t("Your Hub didn't finish the sign-in. Please try again."));
      // Behind an access check the Hub adds its access key to the redirect: the exchange needs it.
      const edge = decodeEdgeHeaders(params[EDGE_PARAM]);
      const auth = await preAuthClient(hub, edge).auth.appToken({ code: params.code, codeVerifier: pkce.verifier });
      haptic.success();
      // Signed in. The first start on this device can take up to half a minute: say so
      // instead of leaving a spinner in the button.
      setStep({ kind: "settingUp", hub, info });
      await signIn(hub, { ...auth, edgeHeaders: auth.edgeHeaders ?? edge ?? undefined }, info?.name);
    } catch (err) {
      setBusy(false);
      setStep({ kind: "ready", hub, info });
      haptic.error();
      setError(userMessage(err, t("Signing in didn't work. Please try again.")));
    }
  };

  if (step.kind === "ready" || step.kind === "settingUp") {
    const { hub, info } = step;
    const settingUp = step.kind === "settingUp";
    return (
      <KeyboardAwareScrollView
        {...keyboardScroll}
        style={{ backgroundColor: p.groupedBackground }}
        contentContainerStyle={styles.container}
        contentInsetAdjustmentBehavior="automatic"
      >
        <View style={[styles.card, { backgroundColor: p.surface }]}>
          <View style={[styles.hubIcon, { backgroundColor: p.accentSoft }]}>
            <Icon name={settingUp ? "checkCircle" : "server"} size={28} color={settingUp ? p.success : p.accent} />
          </View>
          <Text variant="title2" style={styles.center} accessibilityRole="header" accessibilityLiveRegion="polite">
            {settingUp ? t("Signed in") : info?.name || "Postern Hub"}
          </Text>
          <Text variant="subhead" tone="secondary" style={styles.center} selectable>
            {hub.replace(/^https?:\/\//, "")}
          </Text>
          {settingUp ? (
            <View style={styles.progress} accessible accessibilityRole="progressbar" accessibilityLabel={t("Setting up your mailboxes")}>
              <ActivityIndicator color={p.textSecondary} />
              <Text variant="subhead" tone="secondary" style={styles.center}>
                {t("Setting up your mailboxes… The first time can take up to half a minute.")}
              </Text>
            </View>
          ) : (
            <>
              <Text variant="footnote" tone="secondary" style={styles.center}>
                {info ? t("Hub version {version}", { version: info.version }) : t("Protected by an extra access check")}
              </Text>
              {hub.startsWith("http://") ? (
                <View style={styles.insecure} accessible accessibilityRole="text" accessibilityLabel={t("Not encrypted. This connection uses HTTP.")}>
                  <Icon name="warning" size={13} color={p.warning} />
                  <Text variant="footnote" weight="600" style={{ color: p.warning }}>
                    {t("Not encrypted (HTTP)")}
                  </Text>
                </View>
              ) : null}
            </>
          )}
        </View>

        {settingUp ? null : info?.setupRequired ? (
          <View style={styles.gap}>
            <Text variant="body" style={styles.center}>
              {t("This Hub hasn't been set up yet. Create the admin account in a browser first, then come back.")}
            </Text>
            <Button title={t("Open setup in browser")} icon="openExternal" onPress={() => WebBrowser.openBrowserAsync(`${hub}/setup`)} />
          </View>
        ) : (
          <View style={styles.gap}>
            <Text variant="subhead" tone="secondary" style={styles.center}>
              {info ? signInHint(info, deviceNoun()) : t("You'll first confirm your email address in a secure browser window, then sign in on your Hub's page. This {device} then stays signed in. Scanning the QR code from the Hub's web app skips the email step.", { device: deviceNoun() })}
            </Text>
            {error ? (
              <Text variant="footnote" tone="danger" style={styles.center} accessibilityLiveRegion="polite" accessibilityRole="alert">
                {error}
              </Text>
            ) : null}
            <Button title={t("Sign in with browser")} icon="globe" loading={busy} onPress={() => signInWithBrowser(hub, info)} />
            <Button
              title={t("Use a different Hub")}
              kind="plain"
              disabled={busy}
              onPress={() => {
                setError(null);
                setStep({ kind: "url" });
              }}
            />
          </View>
        )}
      </KeyboardAwareScrollView>
    );
  }

  return (
    <KeyboardAwareScrollView
      {...keyboardScroll}
      style={{ backgroundColor: p.groupedBackground }}
      contentContainerStyle={styles.container}
      contentInsetAdjustmentBehavior="automatic"
      keyboardShouldPersistTaps="handled"
      keyboardDismissMode="interactive"
    >
      <Text variant="body" tone="secondary">
        {t("Enter the address of your Postern Hub, for example mail.example.com or 192.168.1.20:8080.")}
      </Text>
      <Field
        label={t("Hub address")}
        value={url}
        onChangeText={(text) => {
          setUrl(text);
          if (error) setError(null);
        }}
        placeholder="mail.example.com"
        autoCapitalize="none"
        autoCorrect={false}
        autoComplete="url"
        keyboardType={Platform.OS === "ios" ? "url" : "default"}
        textContentType="URL"
        returnKeyType="go"
        onSubmitEditing={check}
        autoFocus
        error={error}
      />
      <Button title={t("Continue")} loading={busy} disabled={!url.trim()} onPress={check} />
    </KeyboardAwareScrollView>
  );
}

const styles = StyleSheet.create({
  container: { padding: space.xl, gap: space.xl, maxWidth: 560, width: "100%", alignSelf: "center" },
  card: { borderRadius: radius.xl, padding: space.xxl, alignItems: "center", gap: 6 },
  hubIcon: { width: 60, height: 60, borderRadius: 18, alignItems: "center", justifyContent: "center", marginBottom: space.sm },
  progress: { alignItems: "center", gap: 10, marginTop: space.md },
  center: { textAlign: "center" },
  insecure: { flexDirection: "row", alignItems: "center", gap: 4 },
  gap: { gap: 14 },
});
