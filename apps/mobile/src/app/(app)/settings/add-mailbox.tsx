import { ApiError, domainOf, isHubUnreachableError, isValidEmail, parseAddress, userMessage } from "@postern/core";
import type { DeviceFlowStart, DiscoverResult, ServerConfig } from "@postern/protocol";
import * as Clipboard from "expo-clipboard";
import { useLocalSearchParams, useRouter } from "expo-router";
import * as WebBrowser from "expo-web-browser";
import { useEffect, useRef, useState } from "react";
import { ActivityIndicator, Platform, Pressable, StyleSheet, View } from "react-native";
import { KeyboardAwareScrollView } from "react-native-keyboard-controller";

import { Icon } from "@/components/Icon";
import { useSnackbar } from "@/components/Snackbar";
import { Button, Field, Section, Text } from "@/components/ui";
import { useClient, useClientRoute, useIsDemo, useSession } from "@/data/ClientProvider";
import { useHubOffline } from "@/data/hooks";
import { deviceNoun } from "@/lib/device";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { keyboardScroll } from "@/lib/keyboardScroll";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";
import { mono } from "@/theme/typography";

const SECURITY: ServerConfig["security"][] = ["tls", "starttls", "none"];

/** iCloud is the one people can't guess, so it gets its steps spelled out and a guide. */
const ICLOUD_GUIDE = "https://docs.posternmail.app/providers/icloud/";
const ICLOUD_DOMAINS = ["icloud.com", "me.com", "mac.com"];
const ICLOUD_STEPS = [
  t("Tap “Create an app password” and sign in to your Apple Account."),
  t("Open Sign-In and Security → App-Specific Passwords, add one and name it Postern."),
  t("Copy the password Apple shows, come back and paste it below. Your normal Apple password won't work."),
];

const GOOGLE_NEEDS_HUB = t("Adding a Google account needs your Hub, and it can't be reached right now.");

/** Close the in-app browser if it is open (iOS; Android closes it itself when the app returns). */
function closeBrowser(): void {
  if (Platform.OS === "ios") void Promise.resolve(WebBrowser.dismissBrowser()).catch(() => undefined);
}

/**
 * Add (or sign in again to) a mailbox, entirely in the app:
 * - Google: the Hub's web app opens in a browser sheet (see `openWebAppForGoogle` for why);
 *   the sheet closes by itself as soon as the mailbox has arrived.
 * - Microsoft: a short code is shown; it is typed on Microsoft's sign-in page.
 * - Everything else: password / app password / API token, with server settings looked up.
 */
export default function AddMailbox() {
  const params = useLocalSearchParams<{ email?: string; reauth?: string }>();
  const p = usePalette();
  const client = useClient();
  const router = useRouter();
  const snack = useSnackbar();
  const demo = useIsDemo();
  const { state } = useSession();
  const hubUrl = state.status === "signedIn" && state.session.mode === "hub" ? state.session.hubUrl : null;
  const direct = useClientRoute()?.mode === "direct";
  const hubOffline = useHubOffline();
  const reauth = params.reauth;

  const [email, setEmail] = useState(params.email ?? "");
  const [found, setFound] = useState<DiscoverResult | null>(null);
  const [native, setNative] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [displayName, setDisplayName] = useState("");
  const [username, setUsername] = useState("");
  const [secret, setSecret] = useState("");
  const [imap, setImap] = useState<ServerConfig>({ host: "", port: 993, security: "tls" });
  const [smtp, setSmtp] = useState<ServerConfig>({ host: "", port: 465, security: "tls" });
  const [advanced, setAdvanced] = useState(false);
  const [deviceFlow, setDeviceFlow] = useState<DeviceFlowStart | null>(null);
  const alive = useRef(true);
  const autoStarted = useRef(false);

  useEffect(
    () => () => {
      alive.current = false;
    },
    [],
  );

  const done = (address: string) => {
    haptic.success();
    snack.show({ message: reauth ? t("Signed in again. Mail picks up where it stopped.") : t("{address} added. Its mail is downloading now.", { address }) });
    router.back();
  };

  /**
   * The Hub can't be reached, but a password mailbox can still be added: this device checks
   * the sign-in itself and tells the Hub later. Google needs the Hub.
   */
  const offlineManual = (address: string) => {
    const domain = domainOf(address);
    if (/^(gmail|googlemail)\.com$/.test(domain)) {
      setError(GOOGLE_NEEDS_HUB);
      return;
    }
    setFound({
      email: address,
      provider: "imap",
      providerLabel: domain,
      authMethods: ["password"],
      help: t("Your Hub can't be reached, so the server settings couldn't be looked up. Check them below. This {device} connects to your mail provider itself and tells your Hub later.", { device: deviceNoun() }),
    });
    setUsername(address);
    setImap({ host: `imap.${domain}`, port: 993, security: "tls" });
    setSmtp({ host: `smtp.${domain}`, port: 465, security: "tls" });
    setNative(true);
    setAdvanced(true);
  };

  const discover = async () => {
    // A pasted address may bring spaces, a name or "mailto:" along.
    const address = parseAddress(email)?.email ?? email.trim();
    if (!isValidEmail(address)) {
      setError(t("Enter the full email address, like you@example.com."));
      return;
    }
    if (address !== email) setEmail(address);
    setBusy(true);
    setError(null);
    try {
      const r = await client.api.mailboxes.discover(address);
      if (!alive.current) return;
      setFound(r);
      setUsername(r.usernameHint ?? address);
      if (r.imap) setImap(r.imap);
      if (r.smtp) setSmtp(r.smtp);
      const oauth = r.authMethods[0] === "oauth" || r.authMethods[0] === "oauth_device";
      setNative(!oauth);
      if (!r.imap && r.provider === "imap") setAdvanced(true);
    } catch (err) {
      if (!alive.current) return;
      if (isHubUnreachableError(err)) offlineManual(address);
      else setError(userMessage(err, t("The settings for this address couldn't be looked up. Try again.")));
    } finally {
      if (alive.current) setBusy(false);
    }
  };

  // "Sign in again" arrives with the address filled in: look it up without another tap (once).
  const startWith = reauth ? params.email : undefined;
  useEffect(() => {
    if (autoStarted.current || !startWith) return;
    autoStarted.current = true;
    void discover();
  });

  const save = async () => {
    if (!found) return;
    setBusy(true);
    setError(null);
    try {
      if (reauth) {
        const m = await client.api.mailboxes.updateCredentials(reauth, found.provider === "jmap" ? { token: secret } : { password: secret, username, imap, smtp });
        client.store.upsert("mailbox", m);
      } else if (found.provider === "jmap" && found.jmapSessionUrl && found.authMethods.includes("token")) {
        const m = await client.api.mailboxes.add({ kind: "jmap", email: email.trim(), displayName: displayName || undefined, sessionUrl: found.jmapSessionUrl, token: secret });
        client.store.upsert("mailbox", m);
      } else {
        const m = await client.api.mailboxes.add({
          kind: "password",
          email: email.trim(),
          displayName: displayName || undefined,
          username: username || undefined,
          password: secret,
          imap,
          smtp,
        });
        client.store.upsert("mailbox", m);
      }
      done(email.trim());
    } catch (err) {
      haptic.error();
      setError(
        err instanceof ApiError && err.code === "auth_failed"
          ? t("Your mail provider didn't accept this sign-in. Many providers want an app password here instead of your normal password.")
          : err instanceof ApiError && err.code === "provider_error" && !isHubUnreachableError(err)
            ? t("Your mail provider's server couldn't be reached. Check the server settings and try again.")
            : userMessage(err, t("The mailbox couldn't be added. Check the details and try again.")),
      );
    } finally {
      if (alive.current) setBusy(false);
    }
  };

  /** True once the mailbox this screen is about is there (new) or accepted its sign-in again. */
  const arrived = (): boolean => {
    const address = email.trim().toLowerCase();
    for (const m of client.store.values("mailbox")) {
      if (reauth ? m.id === reauth && m.status !== "auth_error" : m.email.toLowerCase() === address) return true;
    }
    return false;
  };

  // Google hands the sign-in back to the Hub's web page, and the Hub only accepts it from a
  // browser that is signed in to its web app (a cookie). The phone's browser sheet is not (the
  // app signs in with a device token), so a sign-in started from here can never finish. Until
  // the Hub has a hand-back for apps, Google accounts are added in the web app, opened here in
  // the sheet: it signs in there once, adds the mailbox, and the mailbox reaches this device
  // through sync; the sheet closes by itself when it arrives.
  const openWebAppForGoogle = async () => {
    if (demo || !hubUrl) {
      setError(t("Signing in to a mail provider isn't part of the demo."));
      return;
    }
    setBusy(true);
    setError(null);
    const off = client.store.subscribe("mailbox", () => {
      if (arrived()) closeBrowser();
    });
    try {
      await WebBrowser.openBrowserAsync(`${hubUrl}/settings/mailboxes`);
      // The sheet is closed (by us or by the user). Give sync a moment if it was the user.
      if (!arrived()) await client.sync.pull().catch(() => undefined);
      if (!alive.current) return;
      if (arrived()) done(email.trim());
    } catch (err) {
      if (alive.current) setError(userMessage(err, t("The web app couldn't be opened. Try again.")));
    } finally {
      off();
      if (alive.current) setBusy(false);
    }
  };

  // Microsoft: a short code, typed on Microsoft's sign-in page. No redirect back is needed.
  const startDeviceFlow = async () => {
    if (demo) {
      setError(t("Signing in to a mail provider isn't part of the demo."));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const flow = await client.api.mailboxes.deviceStart({ provider: "microsoft", loginHint: email.trim(), ...(reauth ? { mailboxId: reauth } : {}) });
      if (alive.current) setDeviceFlow(flow);
    } catch (err) {
      haptic.error();
      if (alive.current) setError(userMessage(err, t("The sign-in couldn't be started. Try again.")));
    } finally {
      if (alive.current) setBusy(false);
    }
  };

  // While a code is showing, ask every few seconds whether the sign-in went through.
  useEffect(() => {
    if (!deviceFlow) return;
    let stopped = false;
    const every = Math.max(2, deviceFlow.interval) * 1000;
    const deadline = Date.parse(deviceFlow.expiresAt) || Date.now() + 15 * 60_000;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tick = async () => {
      if (stopped) return;
      if (Date.now() > deadline) {
        setDeviceFlow(null);
        setError(t("That code ran out of time. Start again to get a new one."));
        return;
      }
      try {
        const s = await client.api.mailboxes.deviceStatus(deviceFlow.flowId);
        if (stopped) return;
        if (s.status === "complete") {
          if (s.mailbox) client.store.upsert("mailbox", s.mailbox);
          closeBrowser();
          haptic.success();
          snack.show({
            message: reauth
              ? t("Signed in again. Mail picks up where it stopped.")
              : s.mailbox
                ? t("{address} added. Its mail is downloading now.", { address: s.mailbox.email })
                : t("The mailbox added. Its mail is downloading now."),
          });
          router.back();
          return;
        }
        if (s.status === "expired" || s.status === "error") {
          closeBrowser();
          haptic.error();
          setDeviceFlow(null);
          // The Hub's sentences are plain ("Sign-in was declined.", "You signed in as … but this mailbox is …").
          setError(s.message?.trim() || (s.status === "expired" ? t("That code ran out of time. Start again to get a new one.") : t("Microsoft didn't finish the sign-in. Start again.")));
          return;
        }
      } catch (err) {
        // The sign-in is gone (the Hub restarted): asking again would wait until the code expires.
        if (err instanceof ApiError && err.status === 404) {
          if (stopped) return;
          closeBrowser();
          setDeviceFlow(null);
          setError(t("That sign-in was lost. Start again to get a new code."));
          return;
        }
        /* any other failed check is not the end: ask again */
      }
      timer = setTimeout(() => void tick(), every);
    };
    timer = setTimeout(() => void tick(), every);
    return () => {
      stopped = true;
      if (timer) clearTimeout(timer);
    };
  }, [deviceFlow, client, reauth, router, snack]);

  const openDeviceSignIn = async () => {
    if (!deviceFlow) return;
    await Clipboard.setStringAsync(deviceFlow.userCode).catch(() => undefined);
    haptic.selection();
    snack.show({ message: t("Code copied. Paste it on Microsoft's page.") });
    await WebBrowser.openBrowserAsync(deviceFlow.verificationUri).catch(() => undefined);
  };

  const useToken = found?.provider === "jmap" && found.authMethods.includes("token");
  const viaDeviceCode = found?.authMethods[0] === "oauth_device";
  // Google hands back to the Hub: not while it can't be reached.
  const providerBlocked = hubOffline && !!found && !native && !viaDeviceCode;
  const errorNote = error ? (
    <Text variant="footnote" tone="danger" style={styles.center} accessibilityLiveRegion="polite" accessibilityRole="alert">
      {error}
    </Text>
  ) : null;

  return (
    <KeyboardAwareScrollView
      {...keyboardScroll}
      contentInsetAdjustmentBehavior="automatic"
      style={{ backgroundColor: p.groupedBackground }}
      contentContainerStyle={styles.content}
      keyboardShouldPersistTaps="handled"
      keyboardDismissMode="interactive"
      bottomOffset={40}
    >
      <Field
        label={t("Email address")}
        value={email}
        onChangeText={(text) => {
          setEmail(text);
          setFound(null);
          setDeviceFlow(null);
          setError(null);
        }}
        placeholder="you@example.com"
        autoCapitalize="none"
        autoCorrect={false}
        keyboardType="email-address"
        textContentType="emailAddress"
        autoComplete="email"
        autoFocus={!params.email}
        returnKeyType="next"
        onSubmitEditing={discover}
        editable={!reauth}
      />
      {!found ? (
        <>
          {errorNote}
          <Button title={t("Continue")} loading={busy} disabled={!email.trim()} onPress={discover} />
        </>
      ) : null}

      {found && !native && !deviceFlow ? (
        <View style={[styles.card, { backgroundColor: p.surface }]}>
          <Text variant="headline">{t("Sign in with {provider}", { provider: found.providerLabel })}</Text>
          <Text variant="subhead" tone="secondary">
            {viaDeviceCode
              ? t("You'll get a short code to enter on {provider}'s sign-in page. Postern never sees your password.", { provider: found.providerLabel })
              : reauth
                ? t("{provider} accounts are signed in again in your Hub's web app for now. It opens here: sign in to your Hub if it asks, then choose Sign in again for this mailbox. The mailbox shows up on this {device} by itself, and this page closes. Postern never sees your password.", { provider: found.providerLabel, device: deviceNoun() })
                : t("{provider} accounts are added in your Hub's web app for now. It opens here: sign in to your Hub if it asks, then choose Add mailbox. The mailbox shows up on this {device} by itself, and this page closes. Postern never sees your password.", { provider: found.providerLabel, device: deviceNoun() })}
          </Text>
          {providerBlocked ? (
            <Text variant="subhead" tone="secondary" accessibilityLiveRegion="polite">
              {GOOGLE_NEEDS_HUB}
            </Text>
          ) : null}
          {errorNote}
          <Button
            title={viaDeviceCode ? t("Sign in with {provider}", { provider: found.providerLabel }) : t("Open the web app")}
            icon={viaDeviceCode ? "globe" : "openExternal"}
            loading={busy}
            disabled={providerBlocked}
            onPress={viaDeviceCode ? startDeviceFlow : openWebAppForGoogle}
          />
          {found.authMethods.includes("password") ? (
            <Button
              title={t("Use an app password instead")}
              kind="plain"
              onPress={() => {
                setError(null);
                setNative(true);
              }}
            />
          ) : null}
        </View>
      ) : null}

      {found && deviceFlow ? (
        <View style={[styles.card, { backgroundColor: p.surface }]}>
          <Text variant="headline">{t("Enter this code at {provider}", { provider: found.providerLabel })}</Text>
          <View style={[styles.code, { backgroundColor: p.fill }]} accessible accessibilityLabel={t("Code {code}", { code: deviceFlow.userCode.split("").join(" ") })}>
            <Text variant="title1" style={{ fontFamily: mono, letterSpacing: 3 }} selectable>
              {deviceFlow.userCode}
            </Text>
          </View>
          <Text variant="subhead" tone="secondary">
            {t("The button copies the code and opens {provider}'s sign-in page. Paste the code there and sign in. This screen moves on by itself.", { provider: found.providerLabel })}
          </Text>
          <Button title={t("Copy code and open sign-in")} icon="openExternal" onPress={() => void openDeviceSignIn()} />
          <View style={styles.waiting} accessible accessibilityRole="progressbar" accessibilityLabel={t("Waiting for the sign-in")}>
            <ActivityIndicator color={p.textSecondary} />
            <Text variant="footnote" tone="secondary">
              {t("Waiting for the sign-in…")}
            </Text>
          </View>
        </View>
      ) : null}

      {found && native ? (
        <>
          <View style={[styles.card, { backgroundColor: p.surface }]}>
            <Text variant="headline">{found.providerLabel}</Text>
            {found.providerLabel === "iCloud" ? (
              <>
                {ICLOUD_STEPS.map((step, i) => (
                  <View key={step} style={styles.step} accessible>
                    <Text variant="subhead" weight="600" style={styles.stepNumber}>
                      {i + 1}.
                    </Text>
                    <Text variant="subhead" tone="secondary" style={styles.stepText}>
                      {step}
                    </Text>
                  </View>
                ))}
                {ICLOUD_DOMAINS.includes(domainOf(email.trim()).toLowerCase()) ? null : (
                  <Text variant="subhead" tone="secondary">
                    {t("Your own domain on iCloud+: if signing in fails, use your @icloud.com address as the username.")}
                  </Text>
                )}
              </>
            ) : found.help ? (
              <Text variant="subhead" tone="secondary">
                {found.help}
              </Text>
            ) : null}
            {found.appPasswordUrl ? (
              <Pressable onPress={() => void WebBrowser.openBrowserAsync(found.appPasswordUrl!)} accessibilityRole="link" style={({ pressed }) => [styles.link, pressed && styles.pressed]}>
                <Icon name="openExternal" size={15} color={p.accent} />
                <Text variant="subhead" tone="accent" weight="600">
                  {useToken ? t("Create an API token") : t("Create an app password")}
                </Text>
              </Pressable>
            ) : null}
            {found.providerLabel === "iCloud" ? (
              <Pressable onPress={() => void WebBrowser.openBrowserAsync(ICLOUD_GUIDE)} accessibilityRole="link" style={({ pressed }) => [styles.link, pressed && styles.pressed]}>
                <Icon name="openExternal" size={15} color={p.accent} />
                <Text variant="subhead" tone="accent">
                  {t("Step-by-step guide")}
                </Text>
              </Pressable>
            ) : null}
          </View>
          {!reauth ? <Field label={t("Your name (shown to recipients)")} value={displayName} onChangeText={setDisplayName} autoCapitalize="words" textContentType="name" /> : null}
          {!useToken ? <Field label={t("Username")} value={username} onChangeText={setUsername} autoCapitalize="none" autoCorrect={false} textContentType="username" /> : null}
          <Field
            label={useToken ? t("API token") : t("Password or app password")}
            value={secret}
            onChangeText={setSecret}
            secureTextEntry
            autoCapitalize="none"
            autoCorrect={false}
            textContentType="password"
          />
          {!useToken ? (
            <Pressable
              onPress={() => setAdvanced((a) => !a)}
              accessibilityRole="button"
              accessibilityState={{ expanded: advanced }}
              style={({ pressed }) => [styles.link, pressed && styles.pressed]}
            >
              <Icon name={advanced ? "chevronUp" : "chevronDown"} size={14} color={p.accent} />
              <Text variant="subhead" tone="accent">
                {t("Server settings")}
              </Text>
            </Pressable>
          ) : null}
          {advanced && !useToken ? (
            <Section title={t("Incoming mail (IMAP)")} style={styles.section}>
              <ServerFields value={imap} onChange={setImap} />
            </Section>
          ) : null}
          {advanced && !useToken ? (
            <Section title={t("Outgoing mail (SMTP)")} style={styles.section}>
              <ServerFields value={smtp} onChange={setSmtp} />
            </Section>
          ) : null}
          {/* Above the button, so the keyboard never hides what went wrong. */}
          {errorNote}
          <Button title={reauth ? t("Sign in") : t("Add mailbox")} loading={busy} disabled={!secret || (!useToken && (!imap.host || !smtp.host))} onPress={save} />
          <Text variant="footnote" tone="secondary" style={styles.center}>
            {direct
              ? t("The sign-in is checked first, then kept encrypted on your Hub and on this {device}.", { device: deviceNoun() })
              : t("Your Hub checks the sign-in and keeps it encrypted. It is not kept on this {device}.", { device: deviceNoun() })}
          </Text>
        </>
      ) : null}
    </KeyboardAwareScrollView>
  );
}

function ServerFields({ value, onChange }: { value: ServerConfig; onChange: (v: ServerConfig) => void }) {
  const p = usePalette();
  return (
    <View style={styles.server}>
      <Field label={t("Server")} value={value.host} onChangeText={(host) => onChange({ ...value, host: host.trim() })} autoCapitalize="none" autoCorrect={false} keyboardType="url" />
      <Field label={t("Port")} value={String(value.port || "")} onChangeText={(text) => onChange({ ...value, port: Number(text.replace(/\D/g, "")) || 0 })} keyboardType="number-pad" />
      <View style={styles.segment} accessibilityRole="radiogroup" accessibilityLabel={t("Encryption")}>
        {SECURITY.map((s) => (
          <Pressable
            key={s}
            onPress={() => {
              if (value.security !== s) haptic.selection();
              onChange({ ...value, security: s });
            }}
            accessibilityRole="radio"
            accessibilityState={{ checked: value.security === s }}
            style={[styles.segmentItem, { backgroundColor: value.security === s ? p.accent : p.fill }]}
          >
            <Text variant="footnote" weight="600" style={{ color: value.security === s ? p.accentText : p.text }}>
              {s === "tls" ? "SSL/TLS" : s === "starttls" ? "STARTTLS" : t("None")}
            </Text>
          </Pressable>
        ))}
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  step: { flexDirection: "row", gap: space.sm },
  stepNumber: { width: 18 },
  stepText: { flex: 1 },
  content: { padding: space.lg, gap: 14, paddingBottom: 60 },
  card: { borderRadius: radius.xl - 2, padding: space.lg, gap: 10 },
  code: { alignSelf: "center", paddingHorizontal: space.xl, paddingVertical: space.md, borderRadius: radius.md },
  waiting: { flexDirection: "row", alignItems: "center", justifyContent: "center", gap: space.sm, minHeight: 32 },
  link: { flexDirection: "row", alignItems: "center", gap: 6, minHeight: MIN_TOUCH },
  pressed: { opacity: 0.5 },
  section: { marginHorizontal: 0, marginTop: space.xs },
  server: { padding: space.md, gap: 10 },
  segment: { flexDirection: "row", gap: space.sm },
  segmentItem: { flex: 1, minHeight: MIN_TOUCH, borderRadius: 10, alignItems: "center", justifyContent: "center" },
  center: { textAlign: "center" },
});
