import { displayName, formatFutureDate, formatListDate, isSnoozed, type DateFormatOptions } from "@postern/core";
import { FLAG_COLORS, type AccountSettings, type ID, type Tag, type ThreadSummary } from "@postern/protocol";
import { memo } from "react";
import { Pressable, StyleSheet, View, type AccessibilityActionEvent } from "react-native";

import { FOLLOW_UP } from "@/lib/copy";
import { plural, t, tc } from "@/lib/i18n";
import { useFontScale } from "@/theme/fontScale";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";
import { CHROME_MAX_SCALE, type } from "@/theme/typography";

import { Icon } from "./Icon";
import { Avatar, Chip, Dot, Text } from "./ui";

/**
 * What every row of one list shares. Built once per list and kept stable: it
 * holds only what rows show (colours, the user's own addresses), so a mailbox's
 * sync status changing does not re-render rows.
 */
export interface ThreadRowContext {
  /** The user's own addresses, lowercase. */
  myEmails: ReadonlySet<string>;
  mailboxColors: ReadonlyMap<ID, string>;
  tags: ReadonlyMap<ID, Tag>;
  /** Locale and 12/24-hour setting for core's `format*` functions. */
  dates: DateFormatOptions;
  density: AccountSettings["density"];
  showMailboxColors: boolean;
  view: string;
  /** The Hub checks for fake mail ("scamCheck"): rows carry its mark. */
  scamCheck?: boolean;
}

export interface RowAccessibilityAction {
  name: string;
  label: string;
}

/** Rows with a chip line are taller: they recycle among themselves (FlashList `getItemType`). */
export function threadRowType(thread: ThreadSummary | undefined): "chips" | "plain" {
  if (!thread) return "plain";
  return thread.tagIds.length > 0 || !!thread.followUpAt || !!thread.snoozedUntil || thread.screened ? "chips" : "plain";
}

/**
 * One thread in a list. Unread threads use a heavier weight and an accent dot;
 * the mailbox colour sits next to the date so mixed unified inboxes stay scannable.
 * Purely presentational: it re-renders when its thread object, its selection
 * state or the list's shared context changes.
 */
export const ThreadRow = memo(function ThreadRow({
  thread,
  ctx,
  selected,
  current,
  selecting,
  onPress,
  onLongPress,
  onPressIn,
  actions,
  onAction,
}: {
  thread: ThreadSummary;
  ctx: ThreadRowContext;
  selected: boolean;
  current?: boolean;
  selecting: boolean;
  onPress: (id: ID) => void;
  onLongPress?: (id: ID) => void;
  onPressIn?: (id: ID) => void;
  /** Swipe and selection actions for VoiceOver's actions rotor. */
  actions?: readonly RowAccessibilityAction[];
  onAction?: (name: string) => void;
}) {
  const p = usePalette();
  // The unread dot and the check sit on the first text line at every text size.
  const lineScale = useFontScale(3.2);
  // The same width the avatar takes (it grows a little with the text size), so the check replaces it without a shift.
  const leadSize = Math.round(40 * Math.min(1.25, lineScale));
  const unread = thread.unreadCount > 0;
  const compact = ctx.density === "compact";
  const sentView = ctx.view === "sent";
  const sender = sentView ? t("To: {name}", { name: recipientsLabel(thread, ctx.myEmails) }) : participantsLabel(thread, ctx.myEmails);
  const date = formatListDate(thread.lastMessageAt, ctx.dates);
  const tags = thread.tagIds.length ? thread.tagIds.map((id) => ctx.tags.get(id)).filter((t): t is Tag => !!t) : NO_TAGS;
  const mailboxColors = ctx.showMailboxColors ? thread.mailboxIds.map((id) => ctx.mailboxColors.get(id)).filter((c): c is string => !!c) : NO_COLORS;
  const snoozed = isSnoozed(thread);
  // A conversation color (rule or by hand) tints the whole row, stronger while selected.
  const tint = thread.color !== undefined ? `${FLAG_COLORS[thread.color]}${selected || current ? "59" : "33"}` : null;

  const risk = ctx.scamCheck ? thread.risk : undefined;
  const riskName = risk === "dangerous" ? t("Possible scam") : risk ? t("Suspicious") : null;

  const a11y = [
    unread ? t("Unread") : null,
    riskName,
    thread.flagged ? t("Starred") : null,
    thread.pinned ? t("Pinned") : null,
    sentView ? sender : t("From {name}", { name: sender }),
    thread.subject || t("No subject"),
    thread.snippet,
    date,
    thread.messageCount > 1 ? plural(thread.messageCount, "{n} message", "{n} messages") : null,
    thread.hasAttachments ? t("Has attachments") : null,
    thread.draftCount > 0 ? t("Has a draft") : null,
    selecting ? (selected ? t("Selected") : t("Not selected")) : null,
  ]
    .filter(Boolean)
    .join(", ");

  return (
    <Pressable
      onPress={() => onPress(thread.id)}
      onPressIn={onPressIn ? () => onPressIn(thread.id) : undefined}
      onLongPress={onLongPress ? () => onLongPress(thread.id) : undefined}
      delayLongPress={350}
      accessibilityRole="button"
      accessibilityLabel={a11y}
      accessibilityHint={selecting ? t("Toggles selection") : onLongPress ? t("Opens the conversation. Touch and hold to select.") : t("Opens the conversation.")}
      accessibilityState={{ selected: selected || !!current }}
      accessibilityActions={actions}
      onAccessibilityAction={onAction ? (e: AccessibilityActionEvent) => onAction(e.nativeEvent.actionName) : undefined}
      android_ripple={{ color: p.fill }}
      style={({ pressed }) => [styles.row, { backgroundColor: tint ?? (selected || current ? p.accentSoft : p.background) }, pressed && !selecting && !tint && { backgroundColor: p.fill }]}
    >
      <View style={styles.lead}>
        {/* Compact rows have no avatar column: the check takes the dot's place, so nothing shifts when selection starts. */}
        <View style={[styles.unreadSlot, { height: Math.round(type.headline.lineHeight * lineScale) }, compact && styles.unreadSlotCompact]}>
          {selecting && compact ? (
            <Icon name={selected ? "checkCircle" : "circle"} size={20} color={selected ? p.accent : p.textTertiary} fixed />
          ) : unread && !selecting ? (
            <Dot color={p.accent} size={10} />
          ) : null}
        </View>
        {compact ? null : selecting ? (
          <View style={[styles.check, { width: leadSize, height: leadSize }]}>
            <Icon name={selected ? "checkCircle" : "circle"} size={24} color={selected ? p.accent : p.textTertiary} fixed />
          </View>
        ) : (
          <Avatar address={sentView ? firstOther(thread, ctx.myEmails) : thread.lastFrom} size={40} />
        )}
      </View>

      <View style={[styles.body, { borderBottomColor: p.separator }]}>
        <View style={styles.line}>
          {risk ? <Icon name={risk === "dangerous" ? "warning" : "warningOutline"} size={14} color={risk === "dangerous" ? p.danger : p.warning} /> : null}
          {riskName ? (
            <Text variant="caption1" weight="600" numberOfLines={1} style={[styles.riskWord, { color: risk === "dangerous" ? p.danger : p.warning }]}>
              {riskName}
            </Text>
          ) : null}
          {thread.isVip ? <Icon name="starFill" size={13} color={p.star} /> : null}
          <Text variant="headline" weight={unread ? "700" : "500"} numberOfLines={1} style={styles.flex}>
            {sender}
          </Text>
          {thread.messageCount > 1 ? (
            <Text variant="footnote" tone="secondary" maxFontSizeMultiplier={CHROME_MAX_SCALE}>
              {thread.messageCount}
            </Text>
          ) : null}
          {mailboxColors.length ? (
            <View style={styles.dots}>
              {mailboxColors.slice(0, 3).map((c, i) => (
                <Dot key={`${c}${i}`} color={c} size={7} />
              ))}
            </View>
          ) : null}
          <Text variant="footnote" tone={unread ? "accent" : "secondary"} maxFontSizeMultiplier={CHROME_MAX_SCALE}>
            {date}
          </Text>
        </View>

        <View style={styles.line}>
          {thread.pinned ? <Icon name="pinFill" size={12} color={p.warning} /> : null}
          <Text variant="subhead" weight={unread ? "600" : "400"} numberOfLines={1} style={styles.flex}>
            {thread.subject || "(no subject)"}
          </Text>
          {thread.hasAttachments ? <Icon name="attach" size={14} color={p.textSecondary} /> : null}
          {thread.flagged ? <Icon name="starFill" size={14} color={p.star} /> : null}
          {thread.muted ? <Icon name="mute" size={13} color={p.textTertiary} /> : null}
        </View>

        {thread.snippet || thread.draftCount > 0 ? (
          <Text variant="subhead" tone="secondary" numberOfLines={compact ? 1 : 2}>
            {thread.draftCount > 0 ? (
              <Text variant="subhead" tone="danger">
                Draft{thread.snippet ? " · " : ""}
              </Text>
            ) : null}
            {thread.snippet}
          </Text>
        ) : null}

        {snoozed || thread.followUpAt || tags.length || thread.screened ? (
          <View style={styles.chips}>
            {snoozed ? <Chip icon="snoozed" label={formatFutureDate(thread.snoozedUntil!, ctx.dates)} color={p.swipeSnooze} /> : null}
            {thread.followUpAt ? <Chip icon="alarm" label={t("{followUp} {when}", { followUp: FOLLOW_UP, when: formatFutureDate(thread.followUpAt, ctx.dates) })} color={p.warning} /> : null}
            {thread.screened ? <Chip icon="screener" label={t("New sender")} /> : null}
            {tags.slice(0, 3).map((t) => (
              <Chip key={t.id} label={t.name} color={t.color} />
            ))}
          </View>
        ) : null}
      </View>
    </Pressable>
  );
});

const NO_TAGS: readonly Tag[] = [];
const NO_COLORS: readonly string[] = [];

function participantsLabel(t: ThreadSummary, me: ReadonlySet<string>): string {
  const names: string[] = [];
  for (const a of t.participants) {
    const n = me.has(a.email.toLowerCase()) ? tc("in a list", "me") : displayName(a);
    if (!names.includes(n)) names.push(n);
  }
  if (names.length === 0) return displayName(t.lastFrom);
  if (names.length <= 2) return names.join(", ");
  return `${names[0]} … ${names[names.length - 1]}`;
}

function recipientsLabel(t: ThreadSummary, me: ReadonlySet<string>): string {
  const names: string[] = [];
  for (const a of t.sentTo?.length ? t.sentTo : t.participants) {
    if (me.has(a.email.toLowerCase())) continue;
    const n = displayName(a);
    if (!names.includes(n)) names.push(n);
  }
  return names.join(", ") || tc("in a list", "me");
}

function firstOther(t: ThreadSummary, me: ReadonlySet<string>) {
  return t.participants.find((a) => !me.has(a.email.toLowerCase())) ?? t.lastFrom;
}

const styles = StyleSheet.create({
  // The word gives way before the sender's name does.
  riskWord: { flexShrink: 20, maxWidth: "45%" },
  row: { flexDirection: "row", paddingLeft: space.xs },
  lead: { flexDirection: "row", alignItems: "flex-start", paddingTop: 11 },
  unreadSlot: { width: 18, alignItems: "center", justifyContent: "center" },
  unreadSlotCompact: { width: 24 },
  check: { alignItems: "center", justifyContent: "center" },
  body: { flex: 1, paddingLeft: 10, paddingRight: space.lg, paddingVertical: 11, gap: 2, borderBottomWidth: StyleSheet.hairlineWidth },
  line: { flexDirection: "row", alignItems: "center", gap: 6 },
  flex: { flex: 1 },
  dots: { flexDirection: "row", gap: 3 },
  chips: { flexDirection: "row", flexWrap: "wrap", gap: 6, marginTop: 6 },
});
