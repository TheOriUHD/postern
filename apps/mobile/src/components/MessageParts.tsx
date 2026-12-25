import { addressParts, attachmentSize, thumbScales, thumbSize, userMessage } from "@postern/core";
import type { Attachment, CalendarInvite, Message, SecurityWarning } from "@postern/protocol";
import { File } from "expo-file-system";
import { Image } from "expo-image";
import * as Sharing from "expo-sharing";
import { memo, useState, type ReactNode } from "react";
import { ActivityIndicator, PixelRatio, Pressable, StyleSheet, View } from "react-native";

import { useApiBase, useClient, useDownloadHeaders } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { attachmentDir } from "@/lib/attachmentCache";
import { dateLocale } from "@/lib/dates";
import { haptic } from "@/lib/haptics";
import { plural, t } from "@/lib/i18n";
import { actionSheet } from "@/lib/sheet";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";

import { Icon, type IconName } from "./Icon";
import { useSnackbar } from "./Snackbar";
import { Button, Text } from "./ui";

// ─────────────────────────────────────────────────── Warnings ──

export function SecurityWarnings({ warnings }: { warnings: SecurityWarning[] }) {
  const p = usePalette();
  if (!warnings.length) return null;
  const serious = warnings.some((w) => w.kind !== "first_time_sender");
  return (
    <View
      style={[styles.banner, { backgroundColor: serious ? p.dangerSoft : p.fill }]}
      accessible
      accessibilityRole="alert"
      accessibilityLabel={t("Security warning. {warnings}", { warnings: warnings.map((w) => w.message).join(". ") })}
    >
      <Icon name={serious ? "warning" : "info"} size={18} color={serious ? p.danger : p.textSecondary} />
      <View style={styles.flex}>
        {warnings.map((w) => (
          <Text key={w.kind + w.message} variant="footnote" style={serious ? { color: p.danger } : undefined}>
            {w.message}
          </Text>
        ))}
      </View>
    </View>
  );
}

// ───────────────────────────────────────────── Fake-mail warnings ──

/**
 * The banner over a message the Hub marked as probably fake ("scamCheck"): what it is, who really
 * sent it (the owning domain emphasised), why, and the two ways on.
 */
export function RiskBanner({ message, onSpam, onSafe }: { message: Message; /** Absent when it is in Spam already. */ onSpam?: () => void; onSafe: () => void }) {
  const p = usePalette();
  const danger = message.risk === "dangerous";
  const color = danger ? p.danger : p.warning;
  const { rest, domain } = addressParts(message.from.email, message.senderDomain);
  const main = message.warnings.filter((w) => w.kind !== "first_time_sender");
  // "First message from this address" only beside other reasons, and last.
  const reasons = main.length ? [...main, ...message.warnings.filter((w) => w.kind === "first_time_sender")].map((w) => w.message) : [];
  const ai = message.aiCheck && message.aiCheck.verdict !== "legit" ? message.aiCheck : null;
  if (ai) reasons.push(t("AI check: {score} of 100 – {reason}", { score: ai.score, reason: ai.reason }));
  return (
    <View style={[styles.banner, { backgroundColor: danger ? p.dangerSoft : p.fill }]}>
      <Icon name={danger ? "warning" : "warningOutline"} size={20} color={color} />
      <View style={[styles.flex, styles.riskBody]}>
        <Text variant="subhead" weight="700" style={{ color }} accessibilityRole="header">
          {danger ? t("This is probably not from who it says it is") : t("Be careful with this message")}
        </Text>
        <Text variant="footnote" tone="secondary">
          {t("Really sent from:")}
        </Text>
        <Text variant="subhead" tone="secondary" selectable>
          {rest}
          {domain ? (
            <Text variant="subhead" weight="700">
              {domain}
            </Text>
          ) : null}
        </Text>
        {reasons.map((r, i) => (
          <Text key={i} variant="footnote">
            • {r}
          </Text>
        ))}
        {danger ? (
          <Text variant="footnote" tone="secondary">
            {t("Links and pictures in it stay off until you say it is safe.")}
          </Text>
        ) : null}
        <View style={styles.riskActions}>
          {onSpam ? <Button title={t("Move to Spam")} kind={danger ? "filled" : "outline"} onPress={onSpam} /> : null}
          <Button title={t("This is safe")} kind="outline" onPress={onSafe} />
        </View>
      </View>
    </View>
  );
}

// ─────────────────────────────────────────────── Remote images ──

/**
 * "Remote images are blocked" with its two ways out. After a tap it stays, as
 * "Loading images…", until the message with its images is on screen — or says
 * that loading did not work.
 */
export function RemoteImagesBanner({
  trackers,
  state,
  onLoad,
  onAlways,
}: {
  trackers: number;
  state: "blocked" | "loading" | "failed";
  onLoad: () => void;
  /** Absent when the message has no sender address. */
  onAlways?: () => void;
}) {
  const p = usePalette();
  if (state === "loading") {
    return (
      <View style={[styles.banner, styles.bannerCenter, { backgroundColor: p.fill }]} accessible accessibilityRole="progressbar" accessibilityLabel={t("Loading images")} accessibilityLiveRegion="polite">
        <ActivityIndicator size="small" color={p.textSecondary} />
        <Text variant="footnote" tone="secondary" style={styles.flex}>
          {t("Loading images…")}
        </Text>
      </View>
    );
  }
  return (
    <View style={[styles.banner, { backgroundColor: p.fill }]}>
      <Icon name="image" size={18} color={p.textSecondary} />
      <View style={styles.flex}>
        <Text variant="footnote" tone={state === "failed" ? "danger" : "secondary"}>
          {state === "failed"
            ? t("The images couldn't be loaded. Check your connection and try again.")
            : trackers > 0
              ? plural(trackers, "Remote images are blocked to protect your privacy · {n} tracker removed.", "Remote images are blocked to protect your privacy · {n} trackers removed.")
              : t("Remote images are blocked to protect your privacy.")}
        </Text>
        <View style={styles.bannerActions}>
          <Pressable onPress={onLoad} accessibilityRole="button" accessibilityLabel={state === "failed" ? t("Try loading the images again") : t("Load images")} style={({ pressed }) => [styles.bannerAction, pressed && styles.pressed]}>
            <Text variant="footnote" weight="600" tone="accent">
              {state === "failed" ? t("Try again") : t("Load images")}
            </Text>
          </Pressable>
          {onAlways ? (
            <Pressable onPress={onAlways} accessibilityRole="button" accessibilityLabel={t("Always load images from this sender")} style={({ pressed }) => [styles.bannerAction, pressed && styles.pressed]}>
              <Text variant="footnote" weight="600" tone="accent">
                {t("Always from this sender")}
              </Text>
            </Pressable>
          ) : null}
        </View>
      </View>
    </View>
  );
}

// ─────────────────────────────────────────────── Calendar invite ──

const RSVP: { value: "accepted" | "tentative" | "declined"; label: string }[] = [
  { value: "accepted", label: t("Accept") },
  { value: "tentative", label: t("Maybe") },
  { value: "declined", label: t("Decline") },
];

export function InviteCard({ message, invite }: { message: Message; invite: CalendarInvite }) {
  const p = usePalette();
  const client = useClient();
  const snack = useSnackbar();
  const fmt = useDateFormat();
  // What the user just tapped, until the store has it (or the request failed).
  const [chosen, setChosen] = useState<CalendarInvite["myStatus"] | null>(null);
  const status = chosen ?? invite.myStatus;
  const canceled = invite.method === "CANCEL";
  const start = new Date(invite.start);
  const end = invite.end ? new Date(invite.end) : null;
  const when = invite.allDay
    ? new Intl.DateTimeFormat(dateLocale(), { weekday: "long", month: "long", day: "numeric" }).format(start)
    : `${fmt.fullDate(start)}${end ? ` – ${fmt.time(end)}` : ""}`;

  const respond = (value: "accepted" | "tentative" | "declined") => {
    haptic.selection();
    setChosen(value);
    const h = client.commands.respondInvite(message.id, value);
    void h.done.then((r) => {
      setChosen(null);
      if (!r.ok) snack.show({ message: userMessage(r.error?.message, t("Your reply couldn't be sent. Try again.")), tone: "error" });
      else snack.show({ message: t("Replied “{answer}”", { answer: RSVP.find((x) => x.value === value)!.label }) });
    });
  };

  return (
    <View style={[styles.invite, { borderColor: p.separator }]}>
      <View style={styles.inviteHead}>
        <View style={[styles.inviteIcon, { backgroundColor: canceled ? p.dangerSoft : p.accentSoft }]}>
          <Icon name="calendar" size={20} color={canceled ? p.danger : p.accent} />
        </View>
        <View style={styles.flex}>
          <Text variant="headline" style={canceled ? styles.struck : undefined}>
            {invite.summary || t("Invitation")}
          </Text>
          <Text variant="subhead" tone="secondary">
            {when}
          </Text>
          {invite.location ? (
            <Text variant="footnote" tone="secondary" numberOfLines={2}>
              {invite.location}
            </Text>
          ) : null}
          {invite.organizer ? (
            <Text variant="footnote" tone="secondary">
              {t("Organizer: {name}", { name: invite.organizer.name || invite.organizer.email })}
            </Text>
          ) : null}
        </View>
      </View>
      {canceled ? (
        <Text variant="footnote" tone="danger">
          {t("This event was canceled.")}
        </Text>
      ) : invite.method === "REQUEST" ? (
        <View style={styles.rsvp} accessibilityRole="radiogroup">
          {RSVP.map((r) => {
            const on = status === r.value;
            return (
              <Pressable
                key={r.value}
                onPress={() => respond(r.value)}
                accessibilityRole="radio"
                accessibilityLabel={r.label}
                accessibilityState={{ checked: on }}
                style={({ pressed }) => [styles.rsvpButton, { backgroundColor: on ? p.accent : p.fill }, pressed && styles.pressed]}
              >
                <Text variant="subhead" weight="600" style={{ color: on ? p.accentText : p.text }}>
                  {r.label}
                </Text>
              </Pressable>
            );
          })}
        </View>
      ) : null}
    </View>
  );
}

// ─────────────────────────────────────────────── Attachments ──

function iconFor(a: Attachment): IconName {
  if (a.contentType.startsWith("image/")) return "image";
  if (a.contentType === "text/calendar") return "calendar";
  return "document";
}

export const AttachmentList = memo(function AttachmentList({ attachments }: { attachments: Attachment[] }) {
  const files = attachments.filter((a) => !a.inline);
  if (!files.length) return null;
  return (
    <View style={styles.attachments}>
      {files.map((a) => (
        <AttachmentChip key={a.id} attachment={a} />
      ))}
    </View>
  );
});

/** Side of the picture shown in an image attachment's chip, in points. */
const THUMB_PT = 32;

/**
 * A small preview of an image attachment (W-028): the server's thumbnail at this screen's
 * pixel density, never the original. Only for files the server scales down (PNG, JPEG, GIF up
 * to 25 MB); everything else, and any failure, shows the icon. Needs the API's address, which
 * is not known for the first moments after launch, and the app's credentials.
 */
function AttachmentThumb({ attachment, fallback }: { attachment: Attachment; fallback: ReactNode }) {
  const client = useClient();
  const base = useApiBase();
  const headers = useDownloadHeaders();
  const [failed, setFailed] = useState(false);
  const px = thumbSize(THUMB_PT, PixelRatio.get());
  const uri = base && headers.Authorization && thumbScales(attachment) ? client.api.attachments.thumbUrl(attachment.id, px) : null;
  if (failed || !uri || !/^https?:\/\//.test(uri)) return fallback;
  return (
    <Image
      source={{ uri, headers, cacheKey: `attachment-thumb:${attachment.id}:${px}` }}
      style={styles.thumb}
      contentFit="cover"
      transition={120}
      onError={() => setFailed(true)}
      accessible={false}
    />
  );
}

function safeName(name: string): string {
  return name.replace(/[/\\?%*:|"<>\u0000-\u001f]/g, "_").slice(0, 120) || "attachment";
}

/**
 * Tap: the file opens in the system preview (Quick Look), where it can be read,
 * marked up, saved and shared. Touch and hold: the share sheet directly. A
 * file the system cannot preview goes to the share sheet.
 */
function AttachmentChip({ attachment }: { attachment: Attachment }) {
  const p = usePalette();
  const client = useClient();
  const headers = useDownloadHeaders();
  const snack = useSnackbar();
  const [busy, setBusy] = useState(false);

  const fetchFile = async (): Promise<File> => {
    const dir = attachmentDir(attachment.id);
    if (!dir.exists) dir.create({ intermediates: true, idempotent: true });
    const file = new File(dir, safeName(attachment.filename));
    if (file.exists) return file;
    if (headers.Authorization) {
      // Native download with the app's credentials (and an access gateway's headers when
      // the server sits behind one); nothing goes through JS memory.
      await File.downloadFileAsync(client.api.attachments.url(attachment.id, true), file, { headers, idempotent: true });
    } else {
      const blob = await client.api.attachments.blob(attachment.id);
      const bytes = await blobToBytes(blob);
      file.create({ overwrite: true });
      file.write(bytes);
    }
    return file;
  };

  const share = async (file: File) => {
    if (await Sharing.isAvailableAsync()) await Sharing.shareAsync(file.uri, { mimeType: attachment.contentType, dialogTitle: attachment.filename });
    else snack.show({ message: t("This file can't be opened on this device.") });
  };

  const open = async (how: "preview" | "share") => {
    if (busy) return;
    setBusy(true);
    try {
      const file = await fetchFile();
      if (how === "preview" && (await file.canPreview({ mimeType: attachment.contentType }).catch(() => false))) {
        await file.preview({ title: attachment.filename });
      } else await share(file);
    } catch (err) {
      snack.show({ message: t("{name} couldn't be opened. {reason}", { name: attachment.filename, reason: userMessage(err, t("Try again.")) }), tone: "error" });
    } finally {
      setBusy(false);
    }
  };

  const more = () => {
    haptic.longPress();
    actionSheet({
      title: attachment.filename,
      options: [
        { label: t("Preview"), onPress: () => void open("preview") },
        { label: t("Share or save…"), onPress: () => void open("share") },
      ],
    });
  };

  return (
    <Pressable
      onPress={() => void open("preview")}
      onLongPress={more}
      delayLongPress={350}
      accessibilityRole="button"
      accessibilityLabel={t("Attachment {name}, {size}", { name: attachment.filename, size: attachmentSize(attachment) })}
      accessibilityHint={t("Opens a preview. Touch and hold to share or save it.")}
      accessibilityState={{ busy }}
      accessibilityActions={SHARE_ACTION}
      onAccessibilityAction={() => void open("share")}
      style={({ pressed }) => [styles.attachment, { backgroundColor: p.fill }, pressed && styles.pressed]}
    >
      {busy ? (
        <ActivityIndicator size="small" color={p.accent} />
      ) : attachment.contentType.startsWith("image/") ? (
        <AttachmentThumb attachment={attachment} fallback={<Icon name="image" size={18} color={p.accent} />} />
      ) : (
        <Icon name={iconFor(attachment)} size={18} color={p.accent} />
      )}
      <View style={styles.flexShrink}>
        <Text variant="footnote" weight="600" numberOfLines={1}>
          {attachment.filename}
        </Text>
        <Text variant="caption1" tone="secondary">
          {busy ? t("Downloading…") : attachmentSize(attachment)}
        </Text>
      </View>
    </Pressable>
  );
}

const SHARE_ACTION = [{ name: "share", label: t("Share or save") }];

async function blobToBytes(blob: Blob): Promise<Uint8Array> {
  const dataUri: string = await new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result));
    r.onerror = () => reject(r.error ?? new Error("read failed"));
    r.readAsDataURL(blob);
  });
  const b64 = dataUri.slice(dataUri.indexOf(",") + 1);
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

const styles = StyleSheet.create({
  riskBody: { gap: 4 },
  riskActions: { flexDirection: "row", flexWrap: "wrap", gap: space.sm, marginTop: 4 },
  flex: { flex: 1, gap: 2 },
  flexShrink: { flexShrink: 1 },
  pressed: { opacity: 0.6 },
  struck: { textDecorationLine: "line-through" },
  // Notices are full-width tinted bands (the message has a 16 pt inset; they reach the screen
  // edges), like Mail's "Load remote content" bar: no rounded card in a margin.
  banner: { flexDirection: "row", gap: 10, paddingVertical: space.md, paddingHorizontal: space.lg, marginHorizontal: -space.lg, alignItems: "flex-start" },
  bannerCenter: { alignItems: "center" },
  // Text links with a full 44 pt touch height.
  bannerActions: { flexDirection: "row", flexWrap: "wrap", columnGap: space.xl, marginBottom: -space.sm },
  bannerAction: { minHeight: MIN_TOUCH, justifyContent: "center" },
  invite: { paddingVertical: 14, paddingHorizontal: space.lg, marginHorizontal: -space.lg, gap: space.md, borderTopWidth: StyleSheet.hairlineWidth, borderBottomWidth: StyleSheet.hairlineWidth },
  inviteHead: { flexDirection: "row", gap: space.md },
  inviteIcon: { width: 40, height: 40, borderRadius: 10, alignItems: "center", justifyContent: "center" },
  rsvp: { flexDirection: "row", gap: space.sm },
  rsvpButton: { flex: 1, minHeight: MIN_TOUCH, borderRadius: 10, alignItems: "center", justifyContent: "center" },
  attachments: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
  thumb: { width: THUMB_PT, height: THUMB_PT, borderRadius: radius.sm },
  attachment: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.md, minHeight: MIN_TOUCH, paddingVertical: 6, borderRadius: radius.md, maxWidth: "100%" },
});
