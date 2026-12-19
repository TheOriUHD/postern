import { userMessage } from "@postern/core";
import * as WebBrowser from "expo-web-browser";
import { useState } from "react";
import { ScrollView, StyleSheet } from "react-native";

import { useSnackbar } from "@/components/Snackbar";
import { Button, Field, Row, Section, Text } from "@/components/ui";
import { useClient, useSession } from "@/data/ClientProvider";
import { useHubOffline, useSingleton } from "@/data/hooks";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";

export default function AccountSettings() {
  const p = usePalette();
  const client = useClient();
  const snack = useSnackbar();
  const { state } = useSession();
  const user = useSingleton("user");
  const [name, setName] = useState(user?.name ?? "");
  const [saving, setSaving] = useState(false);
  const hubOffline = useHubOffline();
  const hubUrl = state.status === "signedIn" && state.session.mode === "hub" ? state.session.hubUrl : null;
  const changed = !!name.trim() && name.trim() !== user?.name;

  const save = async () => {
    if (!changed || saving) return;
    setSaving(true);
    try {
      const u = await client.api.account.update({ name: name.trim() });
      client.store.setSingleton("user", u);
      haptic.success();
      snack.show({ message: t("Name updated") });
    } catch (err) {
      haptic.error();
      snack.show({ message: userMessage(err, t("Your name couldn't be saved. Try again.")), tone: "error" });
    } finally {
      setSaving(false);
    }
  };

  return (
    <ScrollView
      contentInsetAdjustmentBehavior="automatic"
      style={{ backgroundColor: p.groupedBackground }}
      contentContainerStyle={styles.content}
      keyboardShouldPersistTaps="handled"
      keyboardDismissMode="interactive"
    >
      <Field label={t("Name")} value={name} onChangeText={setName} autoCapitalize="words" textContentType="name" returnKeyType="done" onSubmitEditing={save} />
      <Button title={t("Save")} loading={saving} disabled={hubOffline || !changed} onPress={save} />
      {hubOffline ? (
        <Text variant="footnote" tone="secondary" style={styles.note}>
          {t("Your Hub can't be reached right now. Your account lives there, so your name can be changed once it's back. Mail keeps working.")}
        </Text>
      ) : null}
      <Section style={styles.section} footer={t("Your password, passkeys and two-step sign-in are changed in your Hub's web app.")}>
        <Row title={t("Email")} value={user?.email} />
        <Row title={t("Role")} value={user?.role === "admin" ? t("Administrator") : t("Member")} />
        <Row title={t("Two-step sign-in")} value={user?.totpEnabled ? t("On") : t("Off")} />
        <Row title={t("Passkeys")} value={String(user?.passkeyCount ?? 0)} last={!hubUrl} />
        {hubUrl ? <Row title={t("Open the web app")} icon="openExternal" iconColor={p.tileGray} chevron last onPress={() => void WebBrowser.openBrowserAsync(`${hubUrl}/settings`)} /> : null}
      </Section>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  content: { padding: space.lg, gap: space.md, paddingBottom: 40 },
  section: { marginHorizontal: 0 },
  note: { textAlign: "center", marginHorizontal: space.sm },
});
