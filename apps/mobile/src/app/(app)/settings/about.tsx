import type { EngineStatus } from "@postern/core";
import * as Application from "expo-application";
import * as WebBrowser from "expo-web-browser";
import { useState } from "react";
import { ScrollView, StyleSheet } from "react-native";

import { Row, Section, Text } from "@/components/ui";
import { useClientRoute, useSession, type ClientRoute } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { ENGINE_UNAVAILABLE } from "@/data/engine";
import { useConnection, useEngineStatus, useSingleton } from "@/data/hooks";
import { deviceNoun } from "@/lib/device";
import { plural, t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

export default function About() {
  const p = usePalette();
  const hub = useSingleton("hub");
  const connection = useConnection();
  const df = useDateFormat();
  const { state, retryOnDevice } = useSession();
  const route = useClientRoute();
  const hubLink = useEngineStatus();
  const [retrying, setRetrying] = useState(false);
  const hubUrl = state.status === "signedIn" && state.session.mode === "hub" ? state.session.hubUrl : null;
  const canRetry = route?.mode === "hub" && !!route.fallback && route.fallback.code !== ENGINE_UNAVAILABLE;

  const retry = async () => {
    setRetrying(true);
    try {
      await retryOnDevice();
    } finally {
      setRetrying(false);
    }
  };

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      {route ? (
        <Section title={t("Your mail")} footer={mailFooter(route, hubLink)}>
          <Row title={t("Mail is loaded")} value={route.mode === "direct" ? t("On this {device}", { device: deviceNoun() }) : t("Through your Hub")} last={!hubLink && !canRetry} />
          {hubLink ? (
            <Row
              title={t("Your Hub")}
              value={hubValue(hubLink)}
              icon={hubLink.hubOnline ? undefined : "hubOffline"}
              iconColor={hubLink.hubOnline ? undefined : p.warning}
              last={!hubLink.lastSyncAt && !canRetry}
            />
          ) : null}
          {hubLink?.lastSyncAt ? <Row title={t("Last in step with your Hub")} value={df.relative(hubLink.lastSyncAt)} last={!canRetry} /> : null}
          {canRetry ? <Row title={retrying ? t("Trying…") : t("Try loading mail on this {device} again", { device: deviceNoun() })} onPress={() => void retry()} disabled={retrying} last /> : null}
        </Section>
      ) : null}
      <Section title={t("Your Hub")}>
        <Row title={t("Name")} value={hub?.name ?? "—"} />
        <Row title={t("Address")} value={hubUrl?.replace(/^https?:\/\//, "") ?? t("Demo")} last={!hubUrl} />
        {hubUrl ? <Row title={t("Open your Hub in a browser")} chevron last onPress={() => void WebBrowser.openBrowserAsync(hubUrl)} /> : null}
      </Section>
      <Section title={t("Details")} footer={t("Helpful when you ask someone for help.")}>
        <Row title={t("App version")} value={`${Application.nativeApplicationVersion ?? "dev"} (${Application.nativeBuildVersion ?? "0"})`} />
        <Row title={t("Hub version")} value={hub?.version ?? "—"} />
        <Row title={t("Connection")} value={connection.status === "online" ? t("Connected") : connection.status === "offline" ? t("Not connected") : t("Connecting…")} last />
      </Section>
      <Text variant="footnote" tone="secondary" style={styles.footer}>
        {t("Postern is free, self-hosted software. Your mail stays between your devices, your Hub and your mail providers.")}
      </Text>
    </ScrollView>
  );
}

/** Mail is loaded on this device: what the Hub is doing for it right now. */
function hubValue(s: EngineStatus): string {
  const n = s.pendingChanges;
  if (!s.hubOnline) return n > 0 ? plural(n, "Can't be reached · {n} change waiting", "Can't be reached · {n} changes waiting") : t("Can't be reached");
  return n > 0 ? plural(n, "Sending {n} change…", "Sending {n} changes…") : t("Connected");
}

function mailFooter(route: ClientRoute, hubLink: EngineStatus | null): string {
  const device = deviceNoun();
  if (route.mode === "direct") {
    if (hubLink && !hubLink.hubOnline) {
      return t("Your Hub can't be reached right now. Mail keeps working on this {device}: reading, sending and organizing. Your changes sync by themselves when the Hub is back. Adding a Google account, connecting devices and account changes need the Hub.", { device });
    }
    return t("This {device} gets mail straight from your mail providers, so mail keeps working when your Hub can't be reached. Your Hub keeps your devices, rules and settings in step.", { device });
  }
  if (route.fallback?.code === ENGINE_UNAVAILABLE) return t("This version of the app loads mail through your Hub.");
  if (route.fallback) return t("Mail couldn't be loaded on this {device} just now, so it comes through your Hub. The app tries again by itself whenever you open it.", { device });
  return t("Mail is loaded through your Hub.");
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 }, footer: { textAlign: "center", marginHorizontal: 24, marginTop: 20 } });
