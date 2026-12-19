import { isHubUnreachableError, userMessage, type MailClient } from "@postern/core";
import type { Device } from "@postern/protocol";
import { useRouter } from "expo-router";
import { useCallback, useEffect, useState } from "react";
import { Alert, RefreshControl, ScrollView, StyleSheet } from "react-native";

import { useSnackbar } from "@/components/Snackbar";
import { EmptyState, ErrorState, Row, Section, Spinner } from "@/components/ui";
import { useClient } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { useHubOffline, useSingleton } from "@/data/hooks";
import { CONNECT_DEVICE } from "@/lib/copy";
import { clientLabel, deviceNoun } from "@/lib/device";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

const ICON = { ios: "phone", android: "phone", web: "globe", desktop: "laptop", watchos: "watch" } as const;
const RAW_KINDS = new Set(["ios", "android", "web", "desktop", "watchos"]);

/** "Safari on macOS" when the Hub knows it, otherwise the kind of device in words. */
function describe(d: Device): string {
  const platform = d.platform?.trim();
  return platform && !RAW_KINDS.has(platform.toLowerCase()) ? platform : clientLabel(d.client);
}

/** "With Pat's iPhone" for a companion (watch) whose phone is in the list. */
function parentName(d: Device, all: Device[]): string | null {
  if (!d.parentId) return null;
  const parent = all.find((x) => x.id === d.parentId);
  return parent ? t("With {name}", { name: parent.name }) : null;
}

/** The account's devices, most recently active first. */
async function fetchDevices(client: MailClient): Promise<Device[]> {
  const r = await client.api.devices.list();
  const sorted = [...r.devices].sort((a, b) => b.lastSeenAt.localeCompare(a.lastSeenAt));
  // A watch sits right below the phone it was connected through.
  const ids = new Set(sorted.map((d) => d.id));
  const out: Device[] = [];
  for (const d of sorted) {
    if (d.parentId && ids.has(d.parentId)) continue;
    out.push(d, ...sorted.filter((c) => c.parentId === d.id));
  }
  return out;
}

export default function DevicesSettings() {
  const p = usePalette();
  const client = useClient();
  const router = useRouter();
  const snack = useSnackbar();
  const df = useDateFormat();
  const me = useSingleton("device");
  const [devices, setDevices] = useState<Device[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [refreshing, setRefreshing] = useState(false);
  const hubOffline = useHubOffline();

  // Pull to refresh and "Try again".
  const load = useCallback(async () => {
    try {
      setDevices(await fetchDevices(client));
      setError(null);
    } catch (err) {
      setError(err ?? new Error("failed"));
    }
  }, [client]);

  // First load, and again when the Hub comes back.
  useEffect(() => {
    if (hubOffline) return;
    let cancelled = false;
    fetchDevices(client).then(
      (list) => {
        if (cancelled) return;
        setDevices(list);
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

  const signOutDevice = (d: Device) => {
    const companions = devices?.filter((x) => x.parentId === d.id) ?? [];
    const names = companions.length > 1 ? companions.map((c) => c.name).reduce((a, b) => t("{a} and {b}", { a, b })) : "";
    const message =
      companions.length === 0
        ? t("That device loses access at once, and the mail saved on it is removed the next time it connects.")
        : companions.length === 1
          ? t("That device loses access at once, and the mail saved on it is removed the next time it connects. {names} connected through it is signed out too.", { names: companions[0]!.name })
          : t("That device loses access at once, and the mail saved on it is removed the next time it connects. {names} connected through it are signed out too.", { names });
    Alert.alert(t("Sign out “{name}”?", { name: d.name }), message, [
      { text: t("Cancel"), style: "cancel" },
      {
        text: t("Sign out"),
        style: "destructive",
        onPress: async () => {
          haptic.medium();
          try {
            await client.api.devices.revoke(d.id);
            setDevices((list) => list?.filter((x) => x.id !== d.id && x.parentId !== d.id) ?? null);
            snack.show({ message: t("{name} was signed out", { name: d.name }) });
          } catch (err) {
            haptic.error();
            snack.show({ message: userMessage(err, t("That device couldn't be signed out. Try again.")), tone: "error" });
          }
        },
      },
    ]);
  };

  // The list lives on the Hub: while it can't be reached, say that calmly instead of an error.
  const away = hubOffline || isHubUnreachableError(error);

  return (
    <ScrollView
      contentInsetAdjustmentBehavior="automatic"
      style={{ backgroundColor: p.groupedBackground }}
      contentContainerStyle={styles.content}
      refreshControl={
        <RefreshControl
          refreshing={refreshing}
          onRefresh={async () => {
            setRefreshing(true);
            await load();
            setRefreshing(false);
          }}
        />
      }
    >
      <Section footer={t("Use this to sign in on another phone, computer or browser.")}>
        <Row title={CONNECT_DEVICE} icon="qrCode" iconColor={p.tileGreen} chevron last onPress={() => router.push("/settings/pair")} />
      </Section>
      {away ? (
        <EmptyState icon="hubOffline" title={t("Can't reach your Hub")} message={t("The list of your devices is kept on your Hub. Mail keeps working on this {device}.", { device: deviceNoun() })} />
      ) : error && !devices ? (
        <ErrorState error={error} title={t("The list couldn't be loaded")} onRetry={() => void load()} />
      ) : !devices ? (
        <Spinner style={styles.spinner} />
      ) : (
        <Section title={t("Signed-in devices")} footer={t("Tap a device to sign it out. Signing out one device never affects the others.")}>
          {devices.map((d, i) => {
            const current = d.id === me?.id || d.current;
            return (
              <Row
                key={d.id}
                title={current ? t("{name} (this device)", { name: d.name }) : d.name}
                subtitle={[describe(d), parentName(d, devices), current ? t("Active now") : df.relative(d.lastSeenAt), d.pushEnabled ? t("Notifications on") : null]
                  .filter(Boolean)
                  .join(" · ")}
                icon={ICON[d.client] ?? "phone"}
                iconColor={current ? p.success : p.tileGray}
                last={i === devices.length - 1}
                onPress={current ? undefined : () => signOutDevice(d)}
                accessibilityHint={current ? undefined : t("Signs this device out")}
              />
            );
          })}
        </Section>
      )}
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 }, spinner: { marginTop: 40 } });
