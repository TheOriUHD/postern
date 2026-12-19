import { memo, useState } from "react";
import { ActivityIndicator, Pressable, StyleSheet, View } from "react-native";

import { FOLLOW_UP } from "@/lib/copy";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";

import { Icon } from "./Icon";
import { Dot, Text, TextButton } from "./ui";

/** The sending address. Tapping it offers the others. */
export const FromRow = memo(function FromRow({
  label,
  color,
  note,
  onPress,
  disabled,
}: {
  label: string;
  color?: string;
  /** Why this address (it was picked for the recipients). */
  note?: string;
  onPress: () => void;
  disabled: boolean;
}) {
  const p = usePalette();
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      accessibilityRole="button"
      accessibilityLabel={t("From {label}", { label })}
      accessibilityHint={note ? t("{note}. Double tap to change", { note }) : t("Double tap to change the sending address")}
      style={({ pressed }) => [styles.fieldRow, { borderBottomColor: p.separator }, pressed && { backgroundColor: p.fill }]}
    >
      <Text variant="body" tone="secondary" style={styles.fieldLabel}>
        {t("From:")}
      </Text>
      {color ? <Dot color={color} size={8} /> : null}
      <View style={styles.flex}>
        <Text variant="body" numberOfLines={1}>
          {label}
        </Text>
        {note ? (
          <Text variant="caption1" tone="secondary" numberOfLines={1}>
            {note}
          </Text>
        ) : null}
      </View>
      <Icon name="chevronDown" size={13} color={p.textTertiary} />
    </Pressable>
  );
});

/** "Follow-up: Tue 3 Dec, 09:00 if nobody replies" with change and remove. */
export const FollowUpRow = memo(function FollowUpRow({ when, onChange, onRemove, disabled }: { when: string; onChange: () => void; onRemove: () => void; disabled: boolean }) {
  const p = usePalette();
  return (
    <View style={[styles.noteRow, { backgroundColor: p.fill }]}>
      <Pressable
        onPress={onChange}
        disabled={disabled}
        accessibilityRole="button"
        accessibilityLabel={t("{followUp} {when} if nobody replies", { followUp: FOLLOW_UP, when })}
        accessibilityHint={t("Double tap to change the time")}
        style={styles.noteMain}
      >
        <Icon name="alarm" size={16} color={p.warning} />
        <Text variant="footnote" style={styles.flex}>
          {t("{followUp} {when} if nobody replies", { followUp: FOLLOW_UP, when })}
        </Text>
      </Pressable>
      <Pressable onPress={onRemove} disabled={disabled} accessibilityRole="button" accessibilityLabel={t("Remove follow-up")} style={styles.iconTarget}>
        <Icon name="close" size={13} color={p.textSecondary} weight="semibold" />
      </Pressable>
    </View>
  );
});

/** The sender's signature under the text, which can be taken off or edited for this message. */
export const SignatureBlock = memo(function SignatureBlock({
  text,
  off,
  editable,
  onRemove,
  onRestore,
  onEdit,
}: {
  text: string;
  off: boolean;
  editable: boolean;
  onRemove: () => void;
  onRestore: () => void;
  onEdit: () => void;
}) {
  if (off) {
    return (
      <View style={styles.blockRow}>
        <Text variant="footnote" tone="secondary" style={styles.flex}>
          {t("No signature on this message")}
        </Text>
        <TextButton title={t("Add signature")} onPress={onRestore} disabled={!editable} />
      </View>
    );
  }
  return (
    <View style={styles.block}>
      <Text variant="subhead" tone="secondary" numberOfLines={6} accessibilityLabel={t("Signature: {text}", { text })}>
        {text}
      </Text>
      <View style={styles.blockActions}>
        <TextButton title={t("Edit")} onPress={onEdit} disabled={!editable} />
        <TextButton title={t("Remove")} onPress={onRemove} disabled={!editable} />
      </View>
    </View>
  );
});

const PREVIEW_LINES = 4;

/**
 * The quoted original (or the forwarded message) below the text: a plain-text preview, so
 * nothing from the sender is loaded or drawn in the app. It is sent as the original.
 */
export const QuoteBlock = memo(function QuoteBlock({
  preview,
  forward,
  loading,
  problem,
  editable,
  onEdit,
  onRemove,
  onRetry,
}: {
  preview: string;
  forward: boolean;
  /** The server's version is on its way. */
  loading: boolean;
  /** The server's version could not be loaded. */
  problem?: string;
  editable: boolean;
  onEdit: () => void;
  onRemove: () => void;
  onRetry: () => void;
}) {
  const p = usePalette();
  const [open, setOpen] = useState(false);
  const hideLabel = forward ? t("Hide forwarded message") : t("Hide quoted text");
  const showLabel = forward ? t("Show forwarded message") : t("Show quoted text");
  return (
    <View style={styles.quoteWrap}>
      {loading ? (
        <View style={styles.loadingRow} accessibilityLiveRegion="polite">
          <ActivityIndicator size="small" color={p.textSecondary} />
          <Text variant="footnote" tone="secondary">
            {forward ? t("Loading the message you're forwarding…") : t("Loading the message you're answering…")}
          </Text>
        </View>
      ) : null}
      {problem ? (
        <View style={[styles.problem, { backgroundColor: p.warningSoft }]} accessibilityRole="alert">
          <Text variant="footnote" style={styles.flex}>
            {problem}
          </Text>
          <TextButton title={t("Try again")} onPress={onRetry} bold />
        </View>
      ) : null}
      {preview ? (
        <>
          <Pressable
            onPress={() => {
              haptic.selection();
              setOpen((o) => !o);
            }}
            accessibilityRole="button"
            accessibilityLabel={open ? hideLabel : showLabel}
            accessibilityState={{ expanded: open }}
            style={[styles.quote, { borderLeftColor: p.separator }]}
          >
            <Text variant="subhead" tone="secondary" numberOfLines={open ? undefined : PREVIEW_LINES}>
              {preview}
            </Text>
            <Text variant="footnote" tone="accent" style={styles.more}>
              {open ? hideLabel : showLabel}
            </Text>
          </Pressable>
          <View style={styles.blockActions}>
            <TextButton title={forward ? t("Edit forwarded text") : t("Edit quoted text")} onPress={onEdit} disabled={!editable} />
            {forward ? null : <TextButton title={t("Remove")} onPress={onRemove} disabled={!editable} />}
          </View>
        </>
      ) : null}
    </View>
  );
});

/** One quiet line under the message: where the text is kept right now. */
export function SaveStatusLine({ text }: { text: string }) {
  return (
    <Text variant="caption1" tone="secondary" style={styles.status} accessibilityLiveRegion="polite">
      {text}
    </Text>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  fieldRow: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.lg, minHeight: 48, borderBottomWidth: StyleSheet.hairlineWidth },
  fieldLabel: { minWidth: 34 },
  noteRow: { flexDirection: "row", alignItems: "center", marginHorizontal: space.lg, marginTop: 10, paddingLeft: space.md, borderRadius: radius.md },
  noteMain: { flex: 1, flexDirection: "row", alignItems: "center", gap: space.sm, minHeight: MIN_TOUCH },
  iconTarget: { width: MIN_TOUCH, height: MIN_TOUCH, alignItems: "center", justifyContent: "center" },
  block: { paddingHorizontal: space.lg, paddingTop: space.xs },
  blockRow: { flexDirection: "row", alignItems: "center", paddingHorizontal: space.lg },
  blockActions: { flexDirection: "row", justifyContent: "flex-end", columnGap: space.lg, paddingHorizontal: space.lg },
  quoteWrap: { marginTop: space.md, gap: space.xs },
  loadingRow: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.lg, minHeight: 32 },
  problem: { flexDirection: "row", alignItems: "center", gap: space.sm, marginHorizontal: space.lg, paddingLeft: space.md, paddingRight: space.xs, borderRadius: radius.md },
  quote: { marginHorizontal: space.lg, paddingLeft: space.md, borderLeftWidth: 3 },
  more: { marginTop: space.xs, minHeight: 24 },
  status: { textAlign: "center", marginTop: space.lg, paddingHorizontal: space.lg },
});
