import { isHubUnreachableError, readableMessage } from "@postern/core";
import type { SecurityEvent } from "@postern/protocol";
import { useCallback, useEffect, useState } from "react";
import { ScrollView, StyleSheet } from "react-native";

import { EmptyState, ErrorState, Row, Section, Spinner } from "@/components/ui";
import { useClient } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { useHubOffline } from "@/data/hooks";
import { deviceNoun } from "@/lib/device";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

const LABEL: Record<SecurityEvent["kind"], string> = {
  login: t("Signed in"),
  login_failed: t("Sign-in failed"),
  logout: t("Signed out"),
  device_paired: t("Device connected"),
  device_revoked: t("Device signed out"),
  password_changed: t("Password changed"),
  totp_enabled: t("Two-step sign-in turned on"),
  totp_disabled: t("Two-step sign-in turned off"),
  passkey_added: t("Passkey added"),
  passkey_removed: t("Passkey removed"),
  mailbox_added: t("Mailbox added"),
  mailbox_removed: t("Mailbox removed"),
  export: t("Data exported"),
  vault_access: t("Mailbox sign-ins sent to one of your devices"),
  encryption_enabled: t("Encryption password turned on"),
  encryption_disabled: t("Encryption password turned off"),
  password_recovered: t("New password set with the recovery key"),
  recovery_failed: t("Failed attempt with a recovery key"),
};

export default function SecurityLog() {
  const p = usePalette();
  const client = useClient();
  const df = useDateFormat();
  const [events, setEvents] = useState<SecurityEvent[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const hubOffline = useHubOffline();

  const load = useCallback(async () => {
    try {
      const r = await client.api.account.securityEvents(100);
      setEvents(r.events);
      setError(null);
    } catch (err) {
      setError(err ?? new Error("failed"));
    }
  }, [client]);

  // First load, and again when the Hub comes back (direct mode). "Try again" uses load().
  useEffect(() => {
    if (hubOffline) return;
    let cancelled = false;
    client.api.account.securityEvents(100).then(
      (r) => {
        if (cancelled) return;
        setEvents(r.events);
        setError(null);
      },
      (err: unknown) => {
        if (!cancelled) setError(err ?? new Error("failed"));
      },
    );
    return () => {
      cancelled = true;
    };
  }, [client, hubOffline]);

  const away = hubOffline || isHubUnreachableError(error);

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      {away ? (
        <EmptyState icon="hubOffline" title={t("Can't reach your Hub")} message={t("The security log is kept on your Hub. Mail keeps working on this {device}.", { device: deviceNoun() })} />
      ) : error && !events ? (
        <ErrorState error={error} title={t("The log couldn't be loaded")} onRetry={() => void load()} />
      ) : !events ? (
        <Spinner style={styles.spinner} />
      ) : events.length === 0 ? (
        <EmptyState icon="security" title={t("Nothing yet")} message={t("Sign-ins, new devices and changes to your account show up here.")} />
      ) : (
        <Section>
          {events.map((e, i) => (
            <Row
              key={e.id}
              title={LABEL[e.kind] ?? t("Account activity")}
              // Dates use the same 12/24-hour setting as the rest of the app.
              subtitle={[df.fullDate(e.at), e.deviceName, e.ip, readableMessage(e.detail)?.replace(/\.$/, "")].filter(Boolean).join(" · ")}
              icon={e.kind === "login_failed" ? "warning" : e.kind.startsWith("device") ? "devices" : e.kind.startsWith("mailbox") ? "mail" : "key"}
              iconColor={e.kind === "login_failed" ? p.danger : p.tileGray}
              last={i === events.length - 1}
              numberOfLines={2}
            />
          ))}
        </Section>
      )}
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 }, spinner: { marginTop: 40 } });
