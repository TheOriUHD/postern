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
        <Section title="Your mail" footer={mailFooter(route, hubLink)}>
          <Row title="Mail is loaded" value={route.mode === "direct" ? `On this ${deviceNoun()}` : "Through your Hub"} last={!hubLink && !canRetry} />
          {hubLink ? (
            <Row
              title="Your Hub"
              value={hubValue(hubLink)}
              icon={hubLink.hubOnline ? undefined : "hubOffline"}
              iconColor={hubLink.hubOnline ? undefined : p.warning}
              last={!hubLink.lastSyncAt && !canRetry}
            />
          ) : null}
          {hubLink?.lastSyncAt ? <Row title="Last in step with your Hub" value={df.relative(hubLink.lastSyncAt)} last={!canRetry} /> : null}
          {canRetry ? <Row title={retrying ? "Trying…" : `Try loading mail on this ${deviceNoun()} again`} onPress={() => void retry()} disabled={retrying} last /> : null}
        </Section>
      ) : null}
      <Section title="Your Hub">
        <Row title="Name" value={hub?.name ?? "—"} />
        <Row title="Address" value={hubUrl?.replace(/^https?:\/\//, "") ?? "Demo"} last={!hubUrl} />
        {hubUrl ? <Row title="Open your Hub in a browser" chevron last onPress={() => void WebBrowser.openBrowserAsync(hubUrl)} /> : null}
      </Section>
      <Section title="Details" footer="Helpful when you ask someone for help.">
        <Row title="App version" value={`${Application.nativeApplicationVersion ?? "dev"} (${Application.nativeBuildVersion ?? "0"})`} />
        <Row title="Hub version" value={hub?.version ?? "—"} />
        <Row title="Connection" value={connection.status === "online" ? "Connected" : connection.status === "offline" ? "Not connected" : "Connecting…"} last />
      </Section>
      <Text variant="footnote" tone="secondary" style={styles.footer}>
        Postern is free, self-hosted software. Your mail stays between your devices, your Hub and your mail providers.
      </Text>
    </ScrollView>
  );
}

/** Mail is loaded on this device: what the Hub is doing for it right now. */
function hubValue(s: EngineStatus): string {
  const n = s.pendingChanges;
  const waiting = `${n} change${n === 1 ? "" : "s"}`;
  if (!s.hubOnline) return n > 0 ? `Can't be reached · ${waiting} waiting` : "Can't be reached";
  return n > 0 ? `Sending ${waiting}…` : "Connected";
}

function mailFooter(route: ClientRoute, hubLink: EngineStatus | null): string {
  const device = deviceNoun();
  if (route.mode === "direct") {
    if (hubLink && !hubLink.hubOnline) {
      return `Your Hub can't be reached right now. Mail keeps working on this ${device}: reading, sending and organizing. Your changes sync by themselves when the Hub is back. Adding a Google account, connecting devices and account changes need the Hub.`;
    }
    return `This ${device} gets mail straight from your mail providers, so mail keeps working when your Hub can't be reached. Your Hub keeps your devices, rules and settings in step.`;
  }
  if (route.fallback?.code === ENGINE_UNAVAILABLE) return "This version of the app loads mail through your Hub.";
  if (route.fallback) return `Mail couldn't be loaded on this ${device} just now, so it comes through your Hub. The app tries again by itself whenever you open it.`;
  return "Mail is loaded through your Hub.";
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 }, footer: { textAlign: "center", marginHorizontal: 24, marginTop: 20 } });
