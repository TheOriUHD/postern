import { userMessage } from "@postern/core";
import type { Mailbox, UpdateMailboxRequest } from "@postern/protocol";
import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { useRef, useState } from "react";
import { Alert, ScrollView, StyleSheet } from "react-native";

import { useSnackbar } from "@/components/Snackbar";
import { ChoiceRow, EmptyState, Row, Section, SwitchRow, Text } from "@/components/ui";
import { useClient, useClientRoute } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { mailboxHealth } from "@/data/health";
import { useHubOffline } from "@/data/hooks";
import { useEntity } from "@/data/selectors";
import { deviceNoun } from "@/lib/device";
import { haptic } from "@/lib/haptics";
import { usePalette } from "@/theme/ThemeProvider";

const NOTIFY: { value: Mailbox["notify"]; label: string }[] = [
  { value: "default", label: "Same as my other mailboxes" },
  { value: "all", label: "All new mail" },
  { value: "vip", label: "VIPs only" },
  { value: "none", label: "Never" },
];

export default function MailboxDetail() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const p = usePalette();
  const client = useClient();
  const router = useRouter();
  const snack = useSnackbar();
  const df = useDateFormat();
  const mailbox = useEntity("mailbox", id);
  const direct = useClientRoute()?.mode === "direct";
  const hubOffline = useHubOffline();
  const [resyncing, setResyncing] = useState(false);
  /** The newest change the user made here: only its answer is applied. */
  const latest = useRef(0);

  if (!mailbox) return <EmptyState icon="inbox" title="This mailbox was removed" />;
  const health = mailboxHealth(mailbox);
  const needsHub = mailbox.provider === "gmail" && hubOffline;

  // The row shows the new value at once. If saving fails it goes back and a snackbar says why.
  const patch = async (req: UpdateMailboxRequest, optimistic: Partial<Mailbox>, failed: string) => {
    const ticket = ++latest.current;
    const before = mailbox;
    client.store.upsert("mailbox", { ...before, ...optimistic });
    try {
      const m = await client.api.mailboxes.update(before.id, req);
      // An older answer must not undo a newer choice; sync brings the final state anyway.
      if (latest.current === ticket) client.store.upsert("mailbox", m);
    } catch (err) {
      if (latest.current === ticket) client.store.upsert("mailbox", before);
      haptic.error();
      snack.show({ id: "mailbox-error", message: userMessage(err, failed), tone: "error" });
    }
  };

  const reauth = () => router.push({ pathname: "/settings/add-mailbox", params: { email: mailbox.email, reauth: mailbox.id } });

  const resync = () => {
    Alert.alert(
      "Download this mailbox again?",
      `Postern fetches all mail of ${mailbox.email} again. That can take a while for a large mailbox. Nothing is deleted.`,
      [
        { text: "Cancel", style: "cancel" },
        {
          text: "Download again",
          onPress: async () => {
            setResyncing(true);
            try {
              await client.api.mailboxes.resync(mailbox.id);
              snack.show({ message: "Downloading this mailbox again. Progress is shown under Status." });
            } catch (err) {
              haptic.error();
              snack.show({ message: userMessage(err, "The download couldn't be started. Try again."), tone: "error" });
            } finally {
              setResyncing(false);
            }
          },
        },
      ],
    );
  };

  const remove = () => {
    Alert.alert(`Remove ${mailbox.email}?`, "Its mail is removed from your Hub and all your devices. Nothing is deleted at your mail provider.", [
      { text: "Cancel", style: "cancel" },
      {
        text: "Remove",
        style: "destructive",
        onPress: async () => {
          haptic.medium();
          try {
            await client.api.mailboxes.remove(mailbox.id);
            client.store.remove("mailbox", mailbox.id);
            router.back();
            snack.show({ message: `${mailbox.email} removed` });
          } catch (err) {
            haptic.error();
            snack.show({ message: userMessage(err, "The mailbox couldn't be removed. Try again."), tone: "error" });
          }
        },
      },
    ]);
  };

  // One sentence under the status rows: what is wrong, in the server's own plain words.
  const statusNote = mailbox.status === "degraded" ? health?.label : mailbox.status === "auth_error" ? mailbox.statusMessage?.trim() || undefined : undefined;

  return (
    <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={styles.content}>
      <Stack.Screen options={{ title: mailbox.displayName || mailbox.email }} />
      <Section title="Status" footer={statusNote}>
        <Row title="Address" value={mailbox.email} />
        <Row title="Provider" value={mailbox.providerLabel} />
        <Row title="Mail" value={health ? health.short : "Up to date"} last={!mailbox.lastSyncAt && mailbox.backfill.done} />
        {!mailbox.backfill.done ? <Row title="Downloaded so far" value={`${Math.round(mailbox.backfill.progress * 100)}%`} last={!mailbox.lastSyncAt} /> : null}
        {mailbox.lastSyncAt ? <Row title="Last updated" value={df.relative(mailbox.lastSyncAt)} last /> : null}
      </Section>
      {mailbox.status === "auth_error" ? (
        <Section
          footer={
            needsHub
              ? "Your mail provider no longer accepts the saved sign-in. Signing in to Google again needs your Hub, and it can't be reached right now."
              : "Your mail provider no longer accepts the saved sign-in. Sign in again and mail picks up where it stopped."
          }
        >
          <Row title="Sign in again" icon="key" iconColor={p.danger} chevron last onPress={reauth} disabled={needsHub} />
        </Section>
      ) : null}
      <Section title="Notifications">
        {NOTIFY.map((o, i) => (
          <ChoiceRow
            key={o.value}
            title={o.label}
            selected={mailbox.notify === o.value}
            last={i === NOTIFY.length - 1}
            onPress={() => {
              if (mailbox.notify !== o.value) void patch({ notify: o.value }, { notify: o.value }, "That choice couldn't be saved. Try again.");
            }}
          />
        ))}
      </Section>
      <Section footer="While paused, no new mail is fetched for this mailbox. Everything already here stays.">
        <SwitchRow
          title="Pause this mailbox"
          value={mailbox.status === "paused"}
          onValueChange={(v) =>
            void patch(
              { paused: v },
              // Unpausing: the mailbox reconnects first; sync reports the real state a moment later.
              { status: v ? "paused" : "connecting" },
              v ? "The mailbox couldn't be paused. Try again." : "The mailbox couldn't be resumed. Try again.",
            )
          }
          last
        />
      </Section>
      <Section footer="Use this if mail is missing or out of step with your mail provider.">
        <Row title={resyncing ? "Starting…" : "Download all mail again"} icon="sync" iconColor={p.tileGray} onPress={resync} disabled={resyncing} last />
      </Section>
      <Section>
        <Row title="Remove mailbox" destructive last onPress={remove} />
      </Section>
      <Text variant="footnote" tone="secondary" style={styles.note}>
        {direct
          ? `The sign-in for this mailbox is kept encrypted on your Hub and on this ${deviceNoun()}.`
          : `The sign-in for this mailbox is kept encrypted on your Hub, not on this ${deviceNoun()}.`}
      </Text>
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 }, note: { textAlign: "center", marginTop: 20, marginHorizontal: 24 } });
