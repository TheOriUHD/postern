import { useState } from "react";
import { Linking, ScrollView, StyleSheet } from "react-native";

import { ChoiceRow, Row, Section, SwitchRow } from "@/components/ui";
import { useClient, useIsDemo } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { useSettings, useSingleton } from "@/data/hooks";
import { useUpdateSettings } from "@/data/settings";
import { disablePush, enablePush, usePushPermission } from "@/lib/push";
import { actionSheet } from "@/lib/sheet";
import { usePalette } from "@/theme/ThemeProvider";

/** Whole hours offered for quiet hours; exact minutes can be set in the web app. */
const START_HOURS = [19, 20, 21, 22, 23, 0, 1];
const END_HOURS = [5, 6, 7, 8, 9, 10];

function atHour(hour: number): Date {
  const d = new Date();
  d.setHours(hour, 0, 0, 0);
  return d;
}

/** "22:00" → a Date today at that time, for display in the user's clock format. */
function parseClock(value: string): Date {
  const [h, m] = value.split(":").map((x) => Number.parseInt(x, 10));
  const d = new Date();
  d.setHours(Number.isFinite(h) ? h! : 0, Number.isFinite(m) ? m! : 0, 0, 0);
  return d;
}

export default function NotificationSettings() {
  const p = usePalette();
  const client = useClient();
  const demo = useIsDemo();
  const settings = useSettings();
  const device = useSingleton("deviceSettings");
  const update = useUpdateSettings();
  const df = useDateFormat();
  const [permission, refreshPermission] = usePushPermission();
  const [status, setStatus] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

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
        setStatus("Notifications aren't part of the demo.");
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

  const pickHour = (which: "start" | "end") => {
    const hours = which === "start" ? START_HOURS : END_HOURS;
    const labels = hours.map((h) => df.time(atHour(h)));
    const apply = (hour: number) => void update.account({ quietHours: { ...settings.quietHours, [which]: `${String(hour).padStart(2, "0")}:00` } });
    // The system sheet on iOS, the app's bottom sheet on Android (it holds every hour).
    actionSheet({
      title: which === "start" ? "Quiet hours start at" : "Quiet hours end at",
      options: hours.map((h, i) => ({ label: labels[i]!, onPress: () => apply(h) })),
    });
  };

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Section
        title="This device"
        footer={
          status ??
          (denied
            ? "Notifications are turned off for Postern in the Settings app. Turn them on there to get notified about new mail."
            : "Your Hub lets this device know when mail arrives. Unless previews are on, Apple and Google only learn that something arrived, not who sent it.")
        }
      >
        <SwitchRow title="Notifications" value={on} onValueChange={(v) => void toggle(v)} disabled={busy || permission === null || denied} last={false} />
        <SwitchRow title="Sound" value={device.sound} onValueChange={(v) => void update.device({ sound: v })} disabled={!on} last={!denied} />
        {denied ? <Row title="Open Settings" subtitle="Allow notifications for Postern" icon="openExternal" iconColor={p.tileGray} onPress={() => void Linking.openSettings()} chevron last /> : null}
      </Section>

      <Section title="Notify me about" footer="Applies to all your devices. A mailbox can have its own choice under Settings → Mailboxes.">
        <ChoiceRow title="All new mail" selected={settings.notifyMode === "all"} onPress={() => void update.account({ notifyMode: "all" })} />
        <ChoiceRow title="VIPs only" selected={settings.notifyMode === "vip"} onPress={() => void update.account({ notifyMode: "vip" })} />
        <ChoiceRow title="Nothing" selected={settings.notifyMode === "none"} last onPress={() => void update.account({ notifyMode: "none" })} />
      </Section>

      <Section footer="Shows the sender and subject in notifications on phones. That text then passes through Apple or Google.">
        <SwitchRow title="Show previews on phones" value={settings.notifyPreviewOnMobile} onValueChange={(v) => void update.account({ notifyPreviewOnMobile: v })} last />
      </Section>

      <Section
        title="Quiet hours"
        footer="No notifications during quiet hours, on all your devices. Times to the minute can be set in the web app."
      >
        <SwitchRow
          title="Quiet hours"
          value={settings.quietHours.enabled}
          onValueChange={(v) => void update.account({ quietHours: { ...settings.quietHours, enabled: v } })}
          last={!settings.quietHours.enabled}
        />
        {settings.quietHours.enabled ? (
          <>
            <Row
              title="From"
              value={df.time(parseClock(settings.quietHours.start))}
              chevron
              onPress={() => pickHour("start")}
              accessibilityHint="Choose when quiet hours start"
            />
            <Row
              title="Until"
              value={df.time(parseClock(settings.quietHours.end))}
              chevron
              onPress={() => pickHour("end")}
              accessibilityHint="Choose when quiet hours end"
              last
            />
          </>
        ) : null}
      </Section>
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 } });
