import { Stack, useFocusEffect, useRouter } from "expo-router";
import { useCallback, useRef, useState } from "react";
import { Linking, ScrollView, StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon } from "@/components/Icon";
import { Button, Dot, Row, Section, SwitchRow, TextButton } from "@/components/ui";
import { useClient, useIsDemo } from "@/data/ClientProvider";
import { useList, useSettings, useSingleton } from "@/data/hooks";
import { bulkSaves, GLOBAL_NOTIFY_LABEL, notifyChoiceLabel, notifyRowValue } from "@/data/mailboxNotify";
import { useUpdateSettings } from "@/data/settings";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { disablePush, enablePush, usePushPermission } from "@/lib/push";
import { bySortOrder } from "@/lib/sort";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";

/**
 * Notifications: this device, the global choice as one entry, then every mailbox. A mailbox
 * opens its own setting; "Select" sets the same one on several at once.
 */
export default function NotificationSettings() {
  const p = usePalette();
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const client = useClient();
  const demo = useIsDemo();
  const settings = useSettings();
  const device = useSingleton("deviceSettings");
  const update = useUpdateSettings();
  const mailboxes = useList("mailbox", bySortOrder);
  const [permission, refreshPermission] = usePushPermission();
  const [status, setStatus] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  /** null: not selecting. */
  const [selected, setSelected] = useState<ReadonlySet<string> | null>(null);
  const savesAtOpen = useRef(bulkSaves);

  // Back from a bulk change that was applied: the selection has done its job.
  useFocusEffect(
    useCallback(() => {
      if (savesAtOpen.current !== bulkSaves) setSelected(null);
      savesAtOpen.current = bulkSaves;
    }, []),
  );

  // The switch shows what really happens: on only when the setting is on AND the system
  // allows notifications. "Never asked" and "denied" are both off.
  const denied = permission === "denied";
  const on = device.notifications && permission === "granted";

  const toggle = async (next: boolean) => {
    setBusy(true);
    setStatus(null);
    try {
      if (!next) {
        await update.device({ notifications: false });
        if (!demo) await disablePush(client).catch(() => undefined);
        return;
      }
      if (demo) {
        setStatus(t("Notifications aren't part of the demo."));
        return;
      }
      // Asks the system if it was never asked; a "no" there can only be changed in the Settings app.
      const res = await enablePush(client, { prompt: true });
      await refreshPermission();
      if (!res.ok) {
        setStatus(res.message);
        // Allowed, but the Hub couldn't be told right now: keep the setting on, it registers by itself later.
        if (res.reason !== "offline" && res.reason !== "error") return;
      }
      await update.device({ notifications: true });
    } finally {
      setBusy(false);
    }
  };

  const choose = (id: string) => {
    haptic.selection();
    setSelected((s) => {
      const next = new Set(s);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  };
  const edit = (ids: string[]) => {
    savesAtOpen.current = bulkSaves;
    router.push({ pathname: "/settings/notifications-mailboxes", params: { ids: ids.join(",") } });
  };

  const selecting = selected !== null;
  const count = mailboxes.filter((m) => selected?.has(m.id)).length;
  const all = count === mailboxes.length;

  return (
    <View style={{ flex: 1, backgroundColor: p.groupedBackground }}>
      <Stack.Screen
        options={{
          title: selecting ? (count === 0 ? t("Select mailboxes") : t("{n} selected", { n: count })) : t("Notifications"),
          headerRight:
            mailboxes.length > 1
              ? () => <TextButton title={selecting ? t("Cancel") : t("Select")} onPress={() => setSelected(selecting ? null : new Set())} />
              : undefined,
        }}
      />
      <ScrollView contentInsetAdjustmentBehavior="automatic" contentContainerStyle={styles.content}>
        {selecting ? null : (
          <>
            <Section
              title={t("This device")}
              footer={
                status ??
                (denied
                  ? t("Notifications are turned off for Postern in the Settings app. Turn them on there to get notified about new mail.")
                  : t("Your Hub lets this device know when mail arrives. Unless previews are on, Apple and Google only learn that something arrived, not who sent it."))
              }
            >
              <SwitchRow title={t("Notifications")} value={on} onValueChange={(v) => void toggle(v)} disabled={busy || permission === null || denied} last={false} />
              <SwitchRow title={t("Sound")} value={device.sound} onValueChange={(v) => void update.device({ sound: v })} disabled={!on} last={!denied} />
              {denied ? <Row title={t("Open Settings")} subtitle={t("Allow notifications for Postern")} icon="openExternal" iconColor={p.tileGray} onPress={() => void Linking.openSettings()} chevron last /> : null}
            </Section>

            <Section footer={t("What every mailbox does unless it has its own setting. Previews and quiet hours are here too.")}>
              <Row title={t("Global notifications")} value={GLOBAL_NOTIFY_LABEL[settings.notifyMode]} chevron last onPress={() => router.push("/settings/notifications-global")} />
            </Section>
          </>
        )}

        {mailboxes.length > 0 ? (
          <Section title={t("Mailboxes")}>
            {mailboxes.map((m, i) => {
              const checked = !!selected?.has(m.id);
              return (
                <Row
                  key={m.id}
                  title={m.email}
                  value={notifyRowValue(m.notify)}
                  leading={
                    <View style={styles.leading}>
                      {selecting ? <Icon name={checked ? "checkCircle" : "circle"} size={22} color={checked ? p.accent : p.textTertiary} fixed /> : null}
                      <Dot color={m.color} size={14} />
                    </View>
                  }
                  chevron={!selecting}
                  last={i === mailboxes.length - 1}
                  accessibilityRole={selecting ? "checkbox" : "button"}
                  accessibilityState={selecting ? { checked } : undefined}
                  accessibilityLabel={`${m.email}, ${notifyChoiceLabel(m.notify)}`}
                  onPress={() => (selecting ? choose(m.id) : edit([m.id]))}
                />
              );
            })}
          </Section>
        ) : null}

        {selecting ? (
          <View style={styles.selectAll}>
            <TextButton title={all ? t("Deselect all") : t("Select all")} onPress={() => setSelected(new Set(all ? [] : mailboxes.map((m) => m.id)))} />
          </View>
        ) : null}
      </ScrollView>

      {selecting ? (
        <View style={[styles.bar, { paddingBottom: Math.max(insets.bottom, space.lg) }]}>
          <Button
            title={t("Notification settings")}
            disabled={count === 0}
            onPress={() => edit(mailboxes.filter((m) => selected.has(m.id)).map((m) => m.id))}
          />
        </View>
      ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  content: { paddingBottom: 40 },
  leading: { flexDirection: "row", alignItems: "center", gap: 12, marginRight: 14 },
  selectAll: { alignItems: "center", marginTop: space.md },
  bar: { paddingHorizontal: space.lg, paddingTop: space.md },
});
