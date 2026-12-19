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
import { MAILBOX_NOTIFY, notifyChoiceLabel } from "@/data/mailboxNotify";
import { useEntity } from "@/data/selectors";
import { deviceNoun } from "@/lib/device";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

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

  if (!mailbox) return <EmptyState icon="inbox" title={t("This mailbox was removed")} />;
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
      t("Download this mailbox again?"),
      t("Postern fetches all mail of {email} again. That can take a while for a large mailbox. Nothing is deleted.", { email: mailbox.email }),
      [
        { text: t("Cancel"), style: "cancel" },
        {
          text: t("Download again"),
          onPress: async () => {
            setResyncing(true);
            try {
              await client.api.mailboxes.resync(mailbox.id);
              snack.show({ message: t("Downloading this mailbox again. Progress is shown under Status.") });
            } catch (err) {
              haptic.error();
              snack.show({ message: userMessage(err, t("The download couldn't be started. Try again.")), tone: "error" });
            } finally {
              setResyncing(false);
            }
          },
        },
      ],
    );
  };

  const remove = () => {
    Alert.alert(t("Remove {email}?", { email: mailbox.email }), t("Its mail is removed from your Hub and all your devices. Nothing is deleted at your mail provider."), [
      { text: t("Cancel"), style: "cancel" },
      {
        text: t("Remove"),
        style: "destructive",
        onPress: async () => {
          haptic.medium();
          try {
            await client.api.mailboxes.remove(mailbox.id);
            client.store.remove("mailbox", mailbox.id);
            router.back();
            snack.show({ message: t("{email} removed", { email: mailbox.email }) });
          } catch (err) {
            haptic.error();
            snack.show({ message: userMessage(err, t("The mailbox couldn't be removed. Try again.")), tone: "error" });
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
      <Section title={t("Status")} footer={statusNote}>
        <Row title={t("Address")} value={mailbox.email} />
        <Row title={t("Provider")} value={mailbox.providerLabel} />
        <Row title={t("Mail")} value={health ? health.short : t("Up to date")} last={!mailbox.lastSyncAt && mailbox.backfill.done} />
        {!mailbox.backfill.done ? <Row title={t("Downloaded so far")} value={`${Math.round(mailbox.backfill.progress * 100)}%`} last={!mailbox.lastSyncAt} /> : null}
        {mailbox.lastSyncAt ? <Row title={t("Last updated")} value={df.relative(mailbox.lastSyncAt)} last /> : null}
      </Section>
      {mailbox.status === "auth_error" ? (
        <Section
          footer={
            needsHub
              ? t("Your mail provider no longer accepts the saved sign-in. Signing in to Google again needs your Hub, and it can't be reached right now.")
              : t("Your mail provider no longer accepts the saved sign-in. Sign in again and mail picks up where it stopped.")
          }
        >
          <Row title={t("Sign in again")} icon="key" iconColor={p.danger} chevron last onPress={reauth} disabled={needsHub} />
        </Section>
      ) : null}
      <Section title={t("Notifications")}>
        {MAILBOX_NOTIFY.map((value, i) => (
          <ChoiceRow
            key={value}
            title={notifyChoiceLabel(value)}
            selected={mailbox.notify === value}
            last={i === MAILBOX_NOTIFY.length - 1}
            onPress={() => {
              if (mailbox.notify !== value) void patch({ notify: value }, { notify: value }, t("That choice couldn't be saved. Try again."));
            }}
          />
        ))}
      </Section>
      <Section footer={t("While paused, no new mail is fetched for this mailbox. Everything already here stays.")}>
        <SwitchRow
          title={t("Pause this mailbox")}
          value={mailbox.status === "paused"}
          onValueChange={(v) =>
            void patch(
              { paused: v },
              // Unpausing: the mailbox reconnects first; sync reports the real state a moment later.
              { status: v ? "paused" : "connecting" },
              v ? t("The mailbox couldn't be paused. Try again.") : t("The mailbox couldn't be resumed. Try again."),
            )
          }
          last
        />
      </Section>
      <Section footer={t("Use this if mail is missing or out of step with your mail provider.")}>
        <Row title={resyncing ? t("Starting…") : t("Download all mail again")} icon="sync" iconColor={p.tileGray} onPress={resync} disabled={resyncing} last />
      </Section>
      <Section>
        <Row title={t("Remove mailbox")} destructive last onPress={remove} />
      </Section>
      <Text variant="footnote" tone="secondary" style={styles.note}>
        {direct
          ? t("The sign-in for this mailbox is kept encrypted on your Hub and on this {device}.", { device: deviceNoun() })
          : t("The sign-in for this mailbox is kept encrypted on your Hub, not on this {device}.", { device: deviceNoun() })}
      </Text>
    </ScrollView>
  );
}

const styles = StyleSheet.create({ content: { paddingBottom: 40 }, note: { textAlign: "center", marginTop: 20, marginHorizontal: 24 } });
