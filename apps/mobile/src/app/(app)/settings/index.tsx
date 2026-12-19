import * as Application from "expo-application";
import * as LocalAuthentication from "expo-local-authentication";
import { useRouter } from "expo-router";
import { Alert, ScrollView, StyleSheet, View } from "react-native";

import { PlusAccountSection } from "@/components/PlusAccountSection";
import { Avatar, Row, Section, SwitchRow, Text } from "@/components/ui";
import { useIsDemo, useSession } from "@/data/ClientProvider";
import { mailboxNeedsAttention } from "@/data/health";
import { useList, useSingleton } from "@/data/hooks";
import { noteAppLockEnabledHere, withSystemPrompt } from "@/data/lockState";
import { usePref } from "@/data/prefs";
import { useUpdateSettings } from "@/data/settings";
import { deviceNoun } from "@/lib/device";
import { haptic } from "@/lib/haptics";
import { plural, t } from "@/lib/i18n";
import { bySortOrder } from "@/lib/sort";
import { watchStatus } from "@/lib/watch";
import { usePalette } from "@/theme/ThemeProvider";

export default function SettingsHome() {
  const router = useRouter();
  const p = usePalette();
  const { state, signOut } = useSession();
  const demo = useIsDemo();
  const user = useSingleton("user");
  const hub = useSingleton("hub");
  const deviceSettings = useSingleton("deviceSettings");
  const mailboxes = useList("mailbox", bySortOrder);
  const update = useUpdateSettings();
  const hubUrl = state.status === "signedIn" && state.session.mode === "hub" ? state.session.hubUrl : null;
  const problems = mailboxes.filter((m) => mailboxNeedsAttention(m)).length;
  // Only with a paired Apple Watch (and only on a Hub sign-in: the watch needs a Hub to talk to).
  const [watchDeviceId] = usePref("watchDeviceId");
  const showWatch = !demo && hubUrl !== null && (watchStatus().paired || watchDeviceId !== null);

  const go = (path: Parameters<typeof router.push>[0]) => router.push(path);

  // App Lock is a lock: turning it on or off takes the same proof as opening it, and it is
  // only offered when the device has something to prove with.
  const setAppLock = async (on: boolean) => {
    const level = await LocalAuthentication.getEnrolledLevelAsync().catch(() => LocalAuthentication.SecurityLevel.NONE);
    if (level === LocalAuthentication.SecurityLevel.NONE) {
      if (on) {
        Alert.alert(t("Set a passcode first"), t("App Lock uses Face ID, Touch ID or the passcode of this {device}. Set one up in the Settings app, then turn App Lock on.", { device: deviceNoun() }));
        return;
      }
      // Nothing to check against: let the user switch a lock off that could never open.
      void update.device({ appLock: false });
      return;
    }
    const res = await withSystemPrompt(() =>
      LocalAuthentication.authenticateAsync({ promptMessage: on ? t("Turn on App Lock") : t("Turn off App Lock"), cancelLabel: t("Cancel"), disableDeviceFallback: false }),
    );
    if (!res.success) return;
    // Just proven: turning it on here does not lock the app straight away.
    if (on) noteAppLockEnabledHere();
    void update.device({ appLock: on });
  };

  // Close the settings sheet first, then sign out once it is gone. Flipping the root
  // Stack.Protected guard while the sheet is still presented makes expo-router send POP_TO_TOP
  // to the sheet's own stack, which can't handle it (dev warning + abrupt transition).
  const leaveAndSignOut = (opts?: { remote?: boolean }) => {
    if (router.canGoBack()) {
      router.back();
      setTimeout(() => void signOut(opts), 350);
    } else {
      void signOut(opts);
    }
  };

  const confirmSignOut = () => {
    Alert.alert(
      demo ? t("Leave the demo?") : t("Sign out of this {device}?", { device: deviceNoun() }),
      demo
        ? t("The sample mail is discarded.")
        : watchDeviceId
          ? t("Mail saved on this {device} is removed and your Apple Watch is signed out too. Nothing changes in your mailboxes or on your other devices.", { device: deviceNoun() })
          : t("Mail saved on this {device} is removed. Nothing changes in your mailboxes or on your other devices.", { device: deviceNoun() }),
      [
        { text: t("Cancel"), style: "cancel" },
        {
          text: demo ? t("Leave demo") : t("Sign out"),
          style: "destructive",
          onPress: () => {
            haptic.medium();
            leaveAndSignOut();
          },
        },
      ],
    );
  };

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Section>
        <Row
          title={user?.name || t("Your account")}
          subtitle={[user?.email, hub?.name ?? hubUrl?.replace(/^https?:\/\//, "")].filter(Boolean).join(" · ")}
          leading={
            <View style={styles.avatar}>
              <Avatar address={user ? { name: user.name, email: user.email } : undefined} size={52} />
            </View>
          }
          chevron
          last
          onPress={() => go("/settings/account")}
        />
      </Section>

      {/* Postern+ only: plan, status, managing and deleting the account. The account is gone after
          a deletion, so there is no session to revoke. */}
      {!demo && hubUrl ? <PlusAccountSection onSignOut={() => leaveAndSignOut({ remote: false })} /> : null}

      <Section title={t("Mail")}>
        <Row
          title={t("Mailboxes")}
          icon="inboxFull"
          iconColor={p.accent}
          value={problems ? plural(problems, "{n} needs attention", "{n} need attention") : String(mailboxes.length)}
          chevron
          onPress={() => go("/settings/mailboxes")}
        />
        <Row title={t("Reading & sending")} icon="mail" iconColor={p.tileBlue} chevron onPress={() => go("/settings/reading")} />
        <Row title={t("Swipe actions")} icon="swipe" iconColor={p.tileGreen} chevron onPress={() => go("/settings/swipe")} />
        <Row title={t("Notifications")} icon="notifications" iconColor={p.tileRed} chevron onPress={() => go("/settings/notifications")} />
        <Row title={t("Appearance")} icon="appearance" iconColor={p.tilePurple} chevron last onPress={() => go("/settings/appearance")} />
      </Section>

      <Section title={t("This {device}", { device: deviceNoun() })} footer={t("App Lock asks for Face ID, Touch ID or your passcode when you open Postern.")}>
        <SwitchRow title={t("App Lock")} icon="lock" iconColor={p.tileGraphite} value={deviceSettings.appLock} onValueChange={(v) => void setAppLock(v)} />
        <Row title={t("Devices")} icon="devices" iconColor={p.tileBlue} chevron onPress={() => go("/settings/devices")} />
        {showWatch ? <Row title={t("Apple Watch")} icon="watch" iconColor={p.tileGraphite} chevron onPress={() => go("/settings/watch")} /> : null}
        <Row title={t("Security log")} icon="security" iconColor={p.tileGraphite} chevron last onPress={() => go("/settings/security")} />
      </Section>

      <Section>
        <Row title={t("About")} icon="info" iconColor={p.tileGray} chevron last onPress={() => go("/settings/about")} />
      </Section>

      <Section>
        <Row title={demo ? t("Leave demo") : t("Sign out")} icon="logout" iconColor={p.danger} destructive last onPress={confirmSignOut} />
      </Section>

      <Text variant="footnote" tone="secondary" style={styles.version}>
        {`Postern ${Application.nativeApplicationVersion ?? "dev"}${hub ? ` · Hub ${hub.version}` : ""}`}
      </Text>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  content: { paddingBottom: 40 },
  avatar: { marginRight: 14, paddingVertical: 8 },
  version: { textAlign: "center", marginTop: 24 },
});
