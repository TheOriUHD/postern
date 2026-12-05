import { userMessage } from "@postern/core";
import * as WebBrowser from "expo-web-browser";
import { useState } from "react";
import { ScrollView, StyleSheet } from "react-native";

import { useSnackbar } from "@/components/Snackbar";
import { Button, Field, Row, Section, Text } from "@/components/ui";
import { useClient, useSession } from "@/data/ClientProvider";
import { useHubOffline, useSingleton } from "@/data/hooks";
import { haptic } from "@/lib/haptics";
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
      snack.show({ message: "Name updated" });
    } catch (err) {
      haptic.error();
      snack.show({ message: userMessage(err, "Your name couldn't be saved. Try again."), tone: "error" });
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
      <Field label="Name" value={name} onChangeText={setName} autoCapitalize="words" textContentType="name" returnKeyType="done" onSubmitEditing={save} />
      <Button title="Save" loading={saving} disabled={hubOffline || !changed} onPress={save} />
      {hubOffline ? (
        <Text variant="footnote" tone="secondary" style={styles.note}>
          Your Hub can&apos;t be reached right now. Your account lives there, so your name can be changed once it&apos;s back. Mail keeps working.
        </Text>
      ) : null}
      <Section style={styles.section} footer="Your password, passkeys and two-step sign-in are changed in your Hub's web app.">
        <Row title="Email" value={user?.email} />
        <Row title="Role" value={user?.role === "admin" ? "Administrator" : "Member"} />
        <Row title="Two-step sign-in" value={user?.totpEnabled ? "On" : "Off"} />
        <Row title="Passkeys" value={String(user?.passkeyCount ?? 0)} last={!hubUrl} />
        {hubUrl ? <Row title="Open the web app" icon="openExternal" iconColor={p.tileGray} chevron last onPress={() => void WebBrowser.openBrowserAsync(`${hubUrl}/settings`)} /> : null}
      </Section>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  content: { padding: space.lg, gap: space.md, paddingBottom: 40 },
  section: { marginHorizontal: 0 },
  note: { textAlign: "center", marginHorizontal: space.sm },
});
