import type { AccountSettings } from "@postern/protocol";
import { ScrollView, StyleSheet } from "react-native";

import { ChoiceRow, Section, SwitchRow } from "@/components/ui";
import { useSettings } from "@/data/hooks";
import { useUpdateSettings } from "@/data/settings";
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
      <Section title="Inbox" footer="Split inbox sorts mail into People, Notifications, Newsletters and your own splits. The Screener holds mail from first-time senders until you allow them.">
        <SwitchRow title="Split inbox" value={settings.splitInbox} onValueChange={(v) => void update.account({ splitInbox: v })} />
        <SwitchRow title="Screen new senders" value={settings.screener} onValueChange={(v) => void update.account({ screener: v })} last />
      </Section>
      <Choice
        title="Mark as read"
        field="markReadOnOpen"
        options={[
          { value: "immediately", label: "When opened" },
          { value: "delay", label: "After 2 seconds" },
          { value: "never", label: "Only by hand" },
        ]}
      />
      <Choice
        title="Images in messages"
        footer="Images that are loaded from the internet can tell the sender that you opened their mail. Blocking them stops that."
        field="remoteImages"
        options={[
          { value: "block", label: "Always block" },
          { value: "known", label: "Load from people I know", subtitle: "Senders you've written to or allowed" },
          { value: "allow", label: "Always load" },
        ]}
      />
      <Choice
        title="Default reply"
        field="defaultReply"
        options={[
          { value: "reply", label: "Reply" },
          { value: "replyAll", label: "Reply all" },
        ]}
      />
      <Choice
        title="Undo send"
        footer="A message waits this long before it is sent, so you can take it back."
        field="undoSendSeconds"
        options={[
          { value: 0, label: "Off" },
          { value: 5, label: "5 seconds" },
          { value: 10, label: "10 seconds" },
          { value: 20, label: "20 seconds" },
          { value: 30, label: "30 seconds" },
        ]}
      />
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 } });
