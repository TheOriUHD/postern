import { plusPlanName, plusStepUp, userMessage } from "@postern/core";
import type { PlusDeleteAccountRequest, PlusDeleteAccountResponse, PlusStatus } from "@postern/protocol";
import * as WebBrowser from "expo-web-browser";
import { useState } from "react";
import { Alert, Modal, ScrollView, StyleSheet, View } from "react-native";

import { usePlusDeleteAccount, usePlusStatus } from "@/data/plus";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { formatPlusDate } from "@/lib/plusDates";
import { usePalette } from "@/theme/ThemeProvider";
import { radius, space } from "@/theme/tokens";

import { Icon } from "./Icon";
import { PlusWordmark } from "./PlusWordmark";
import { Button, Field, Row, Section, Text } from "./ui";

/** The Status row's words for a Postern+ status. */
export function plusStatusText(s: PlusStatus): string {
  switch (s.status) {
    case "trial":
      return s.trialEndsAt ? t("Kostenloser Testzeitraum bis {date}", { date: formatPlusDate(s.trialEndsAt) }) : t("Aktiv");
    case "active":
      return s.periodEndsAt ? t("Aktiv, verlängert sich am {date}", { date: formatPlusDate(s.periodEndsAt) }) : t("Aktiv");
    case "past_due":
      return t("Zahlung ausstehend");
    case "canceled":
      return s.periodEndsAt ? t("Endet am {date}", { date: formatPlusDate(s.periodEndsAt) }) : t("Gekündigt");
    case "read_only":
      return t("Nur lesen");
  }
}

/** What the step-up sheet asks for: the password, a 2FA code (or the browser), or only the browser. */
type StepUp = "password" | "code" | "browser";

/**
 * Settings → the Postern+ account (only on a Postern+ Hub): plan, status, "Manage account" in the
 * browser, and deleting the account (Google Play / App Store: deletion inside the app). After a
 * deletion the app signs out through `onSignOut` (the settings screen's own sign-out path).
 */
export function PlusAccountSection({ onSignOut }: { onSignOut: () => void }) {
  const p = usePalette();
  const status = usePlusStatus();
  const deleteAccount = usePlusDeleteAccount();
  const [stepUp, setStepUp] = useState<StepUp | null>(null);
  const [busy, setBusy] = useState(false);
  if (!status) return null;

  const member = status.role === "member";

  const deleted = (res: PlusDeleteAccountResponse) => {
    haptic.success();
    setStepUp(null);
    const date = formatPlusDate(res.deletesAt);
    Alert.alert(
      (member ? t("Du hast den Familientarif verlassen") : t("Konto gelöscht")),
      (member ? t("Dein Benutzer wird bis zum {date} gelöscht. Du bist jetzt abgemeldet.", { date: date }) : t("Dein Hub ist gestoppt, und bis zum {date} wird alles gelöscht. Wir haben dir eine Bestätigung per E-Mail geschickt. Du bist jetzt abgemeldet.", { date: date })),
      [{ text: t("OK") }],
    );
    onSignOut();
  };

  /**
   * One try. Resolves with an inline error for the step-up sheet, or null when it is done
   * (deleted, or the sheet moved on to another step).
   */
  const attempt = async (req: PlusDeleteAccountRequest): Promise<string | null> => {
    setBusy(true);
    try {
      deleted(await deleteAccount(req));
      return null;
    } catch (err) {
      const need = plusStepUp(err);
      if (need) {
        // A password that didn't confirm: say so where it was typed.
        if (req.password !== undefined && need.password) return need.message;
        if (need.password) setStepUp("password");
        // Without a password to offer: a 2FA code or the browser, and after a refused code only the browser.
        else setStepUp(req.code !== undefined ? "browser" : "code");
        return null;
      }
      haptic.error();
      if (stepUp) return userMessage(err, t("Versuch es noch einmal."));
      Alert.alert(t("Konto konnte nicht gelöscht werden"), userMessage(err, t("Versuch es noch einmal.")));
      return null;
    } finally {
      setBusy(false);
    }
  };

  const confirmDelete = () => {
    Alert.alert(
      (member ? t("Familientarif verlassen?") : t("Dein Postern+-Konto löschen?")),
      (member ? t("Dein Benutzer auf diesem Hub wird mit seinen Postfächern und Einstellungen gelöscht. Der Rest der Familie nutzt Postern+ weiter. Deine E-Mails bei deinen Anbietern bleiben unberührt.") : t("Dein Hub wird sofort gestoppt. Deine Postfächer, Einstellungen und die dort gespeicherten E-Mails werden gelöscht, Backups innerhalb von 30 Tagen. Auch Familienmitglieder verlieren den Zugang. Deine E-Mails bei deinen Anbietern, etwa Gmail, bleiben unberührt.")),
      [
        { text: t("Abbrechen"), style: "cancel" },
        { text: (member ? t("Verlassen") : t("Konto löschen")), style: "destructive", onPress: () => void attempt({}) },
      ],
    );
  };

  const openPortal = (path = "") => void WebBrowser.openBrowserAsync(`${status.portalUrl.replace(/\/+$/, "")}${path}`).catch(() => undefined);

  return (
    <>
      <View style={styles.header} accessibilityRole="header">
        <PlusWordmark variant="footnote" color={p.textSecondary} />
      </View>
      <Section
        style={styles.section}
        footer={status.status === "read_only" ? `${t("Die Synchronisierung ist pausiert. Verwalte dein Konto, um weiterzumachen.")} ${t("Öffnet dein Postern+-Konto im Browser.")}` : t("Öffnet dein Postern+-Konto im Browser.")}
      >
        {status.free ? null : <Row title={t("Tarif")} value={plusPlanName(status.plan)} />}
        {status.free && status.status !== "read_only" ? null : <Row title={t("Status")} subtitle={plusStatusText(status)} />}
        {member ? <Row title={t("Mitglied eines Familientarifs")} icon="person" iconColor={p.tileGray} /> : null}
        <Row title={t("Konto verwalten")} icon="openExternal" iconColor={p.tileGray} chevron last onPress={() => openPortal()} />
      </Section>
      <Section>
        <Row
          title={(member ? t("Familientarif verlassen") : t("Konto löschen"))}
          icon="trash"
          iconColor={p.danger}
          destructive
          disabled={busy}
          last
          onPress={confirmDelete}
        />
      </Section>
      {stepUp ? (
        <StepUpSheet
          need={stepUp}
          busy={busy}
          onSubmit={(value) => attempt(stepUp === "password" ? { password: value } : { code: value })}
          onBrowser={() => {
            setStepUp(null);
            openPortal("/delete");
          }}
          onCancel={() => setStepUp(null)}
        />
      ) : null}
    </>
  );
}

function StepUpSheet({
  need,
  busy,
  onSubmit,
  onBrowser,
  onCancel,
}: {
  need: StepUp;
  busy: boolean;
  onSubmit: (value: string) => Promise<string | null>;
  onBrowser: () => void;
  onCancel: () => void;
}) {
  const p = usePalette();
  const [value, setValue] = useState("");
  const [error, setError] = useState<string | null>(null);

  const submit = async () => {
    const v = value.trim();
    if (!v || busy) return;
    const e = await onSubmit(need === "password" ? value : v);
    if (e) {
      haptic.error();
      setError(e);
      setValue("");
    }
  };

  const message = need === "password" ? t("Gib dein Passwort ein, um fortzufahren.") : need === "code" ? t("Gib einen Code aus deiner Authenticator-App ein oder schließ den Vorgang im Browser ab.") : t("Schließ das Löschen deines Kontos im Browser ab.");
  return (
    <Modal visible animationType="slide" presentationStyle="fullScreen" statusBarTranslucent onRequestClose={onCancel}>
      <ScrollView
        style={{ backgroundColor: p.groupedBackground }}
        contentContainerStyle={styles.container}
        keyboardShouldPersistTaps="handled"
        accessibilityViewIsModal
      >
        <View style={[styles.card, { backgroundColor: p.surface }]}>
          <View style={[styles.icon, { backgroundColor: p.dangerSoft }]}>
            <Icon name="shield" size={28} color={p.danger} />
          </View>
          <Text variant="title2" style={styles.center} accessibilityRole="header">
            {t("Bestätige, dass du es bist")}
          </Text>
          <Text variant="body" tone="secondary" style={styles.center}>
            {message}
          </Text>
        </View>
        <View style={styles.gap}>
          {need === "browser" ? null : (
            <>
              <Field
                key={need}
                label={need === "password" ? t("Passwort") : t("2FA-Code")}
                value={value}
                onChangeText={(t) => {
                  setValue(t);
                  if (error) setError(null);
                }}
                secureTextEntry={need === "password"}
                autoCapitalize="none"
                autoCorrect={false}
                autoComplete={need === "password" ? "current-password" : "one-time-code"}
                textContentType={need === "password" ? "password" : "oneTimeCode"}
                keyboardType={need === "code" ? "number-pad" : "default"}
                returnKeyType="go"
                onSubmitEditing={() => void submit()}
                autoFocus
                error={error}
              />
              <Button title={t("Bestätigen")} destructive loading={busy} disabled={!value.trim()} onPress={() => void submit()} />
            </>
          )}
          {need === "password" ? null : (
            <Button title={t("Im Browser fortfahren")} icon="openExternal" kind={need === "browser" ? "filled" : "tinted"} disabled={busy} onPress={onBrowser} />
          )}
          <Button title={t("Abbrechen")} kind="plain" disabled={busy} onPress={onCancel} />
        </View>
      </ScrollView>
    </Modal>
  );
}

const styles = StyleSheet.create({
  header: { marginTop: 22, marginHorizontal: 32, marginBottom: 7 },
  section: { marginTop: 0 },
  container: { padding: space.xl, paddingTop: 72, gap: space.xl, maxWidth: 560, width: "100%", alignSelf: "center" },
  card: { borderRadius: radius.xl, padding: space.xxl, alignItems: "center", gap: space.md },
  icon: { width: 60, height: 60, borderRadius: 18, alignItems: "center", justifyContent: "center", marginBottom: space.sm },
  center: { textAlign: "center" },
  gap: { gap: 14 },
});
