import type { AccountSettings } from "@postern/protocol";
import { ScrollView, StyleSheet } from "react-native";

import { ChoiceRow, Section, SwitchRow } from "@/components/ui";
import { useSettings } from "@/data/hooks";
import { useUpdateSettings } from "@/data/settings";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

function Choice<K extends keyof AccountSettings>({
  title,
  footer,
  field,
  options,
}: {
  title: string;
  footer?: string;
  field: K;
  options: { value: AccountSettings[K]; label: string; subtitle?: string }[];
}) {
  const settings = useSettings();
  const update = useUpdateSettings();
  return (
    <Section title={title} footer={footer}>
      {options.map((o, i) => (
        <ChoiceRow
          key={String(o.value)}
          title={o.label}
          subtitle={o.subtitle}
          selected={settings[field] === o.value}
          last={i === options.length - 1}
          onPress={() => void update.account({ [field]: o.value } as Partial<AccountSettings>)}
        />
      ))}
    </Section>
  );
}

export default function ReadingSettings() {
  const p = usePalette();
  const settings = useSettings();
  const update = useUpdateSettings();
  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Section title={t("Inbox")} footer={t("Split inbox sorts mail into People, Notifications, Newsletters and your own splits. The Screener holds mail from first-time senders until you allow them.")}>
        <SwitchRow title={t("Split inbox")} value={settings.splitInbox} onValueChange={(v) => void update.account({ splitInbox: v })} />
        <SwitchRow title={t("Screen new senders")} value={settings.screener} onValueChange={(v) => void update.account({ screener: v })} last />
      </Section>
      <Choice
        title={t("Mark as read")}
        field="markReadOnOpen"
        options={[
          { value: "immediately", label: t("When opened") },
          { value: "delay", label: t("After 2 seconds") },
          { value: "never", label: t("Only by hand") },
        ]}
      />
      <Choice
        title={t("Images in messages")}
        footer={t("Images that are loaded from the internet can tell the sender that you opened their mail. Blocking them stops that.")}
        field="remoteImages"
        options={[
          { value: "block", label: t("Always block") },
          { value: "known", label: t("Load from people I know"), subtitle: t("Senders you've written to or allowed") },
          { value: "allow", label: t("Always load") },
        ]}
      />
      <Choice
        title={t("Default reply")}
        field="defaultReply"
        options={[
          { value: "reply", label: t("Reply") },
          { value: "replyAll", label: t("Reply all") },
        ]}
      />
      <Choice
        title={t("Undo send")}
        footer={t("A message waits this long before it is sent, so you can take it back.")}
        field="undoSendSeconds"
        options={[
          { value: 0, label: t("Off") },
          { value: 5, label: t("{n} seconds", { n: 5 }) },
          { value: 10, label: t("{n} seconds", { n: 10 }) },
          { value: 20, label: t("{n} seconds", { n: 20 }) },
          { value: 30, label: t("{n} seconds", { n: 30 }) },
        ]}
      />
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 } });
