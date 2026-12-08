import { formatBytes } from "@postern/core";
import type { Upload } from "@postern/protocol";
import { SymbolView, type SymbolViewProps } from "expo-symbols";
import { memo, useImperativeHandle, useRef, useState, type ReactNode, type Ref } from "react";
import { ActivityIndicator, Pressable, StyleSheet, View, type TextInputInstance, type TextInputSelectionChangeEvent } from "react-native";

import { FOLLOW_UP } from "@/lib/copy";
import { haptic } from "@/lib/haptics";
import { useFontScale } from "@/theme/fontScale";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";
import { type } from "@/theme/typography";

import { Icon, type IconName } from "./Icon";
import { SteadyTextInput } from "./SteadyTextInput";
import { Text, TextButton } from "./ui";

// ─────────────────────────────────────────────────────────── glyphs ──

// Symbols only the composer uses (the shared icon set is not ours to extend).
const GLYPHS = {
  send: { ios: "arrow.up", android: "arrow_upward" },
  sendLater: { ios: "calendar.badge.clock", android: "schedule_send" },
} as const satisfies Record<string, Exclude<SymbolViewProps["name"], string>>;

function Glyph({ name, size, color, weight }: { name: keyof typeof GLYPHS; size: number; color: string; weight?: SymbolViewProps["weight"] }) {
  const scaled = Math.round(size * useFontScale());
  return (
    <SymbolView
      name={GLYPHS[name]}
      size={scaled}
      tintColor={color}
      weight={weight}
      resizeMode="scaleAspectFit"
      style={{ width: scaled, height: scaled }}
      accessible={false}
      importantForAccessibility="no-hide-descendants"
    />
  );
}

// ─────────────────────────────────────────────────────────── header ──

/** Send later and Send, for the navigation bar. Send is a filled button, like Mail's. */
export const ComposeHeaderActions = memo(function ComposeHeaderActions({
  canSend,
  sending,
  onSend,
  onSendLater,
}: {
  canSend: boolean;
  sending: boolean;
  onSend: () => void;
  onSendLater: () => void;
}) {
  const p = usePalette();
  const off = !canSend || sending;
  return (
    <View style={styles.headerRight}>
      <Pressable
        onPress={onSendLater}
        disabled={off}
        accessibilityRole="button"
        accessibilityLabel="Send later"
        accessibilityHint={canSend ? undefined : "Add a recipient first"}
        accessibilityState={{ disabled: off }}
        style={({ pressed }) => [styles.headerTarget, (pressed || off) && { opacity: off ? 0.35 : 0.5 }]}
      >
        <Glyph name="sendLater" size={22} color={p.accent} />
      </Pressable>
      <Pressable
        onPress={onSend}
        disabled={off}
        accessibilityRole="button"
        accessibilityLabel={sending ? "Sending" : "Send"}
        accessibilityHint={canSend ? undefined : "Add a recipient first"}
        accessibilityState={{ disabled: off, busy: sending }}
        style={({ pressed }) => [styles.headerTarget, pressed && { opacity: 0.6 }]}
      >
        <View style={[styles.sendButton, { backgroundColor: canSend ? p.accent : p.fill }]}>
          {sending ? <ActivityIndicator color={p.accentText} size="small" /> : <Glyph name="send" size={17} color={canSend ? p.accentText : p.textTertiary} weight="bold" />}
        </View>
      </Pressable>
    </View>
  );
});

// ─────────────────────────────────────────────────────────── inputs ──

export interface BodyEditorHandle {
  focus(): void;
  setText(text: string): void;
  /** Adds text at the end, on a new paragraph when something is there already. */
  append(text: string): void;
  /**
   * Turns the lines under the cursor into a bulleted list, or back. The bullet is the
   * character itself ("• "): what is on screen is exactly what is sent.
   */
  toggleBullets(): void;
}

const BULLET = "• ";

/**
 * The message text. It holds its own state, so a keystroke re-renders this one
 * input and nothing else on the screen; the composer hears about the text through
 * `onChangeText` and never renders because of it.
 */
export const BodyEditor = memo(function BodyEditor({
  ref,
  initialText,
  onChangeText,
  onFocusChange,
  placeholder,
  autoFocus,
  editable,
}: {
  ref?: Ref<BodyEditorHandle>;
  initialText: string;
  onChangeText: (text: string) => void;
  onFocusChange: (focused: boolean) => void;
  placeholder: string;
  autoFocus?: boolean;
  editable: boolean;
}) {
  const p = usePalette();
  const [text, setTextState] = useState(initialText);
  const typed = useRef(initialText);
  const selection = useRef({ start: initialText.length, end: initialText.length });
  const input = useRef<TextInputInstance>(null);

  const change = (t: string) => {
    typed.current = t;
    setTextState(t);
    onChangeText(t);
  };

  // Return at the end of a bulleted line starts the next bullet; return on an empty bullet ends the list.
  const onType = (t: string) => {
    const prev = typed.current;
    const { start } = selection.current;
    if (t.length === prev.length + 1 && t[start] === "\n" && t.slice(0, start) === prev.slice(0, start)) {
      const lineStart = prev.lastIndexOf("\n", start - 1) + 1;
      const line = prev.slice(lineStart, start);
      if (line.startsWith(BULLET)) {
        if (line === BULLET) {
          change(prev.slice(0, lineStart) + prev.slice(start));
          requestAnimationFrame(() => input.current?.setSelection(lineStart, lineStart));
          return;
        }
        const next = `${t.slice(0, start + 1)}${BULLET}${t.slice(start + 1)}`;
        change(next);
        const caret = start + 1 + BULLET.length;
        requestAnimationFrame(() => input.current?.setSelection(caret, caret));
        return;
      }
    }
    change(t);
  };

  useImperativeHandle(ref, () => ({
    focus: () => input.current?.focus(),
    setText: (t: string) => {
      typed.current = t;
      setTextState(t);
    },
    append: (add: string) => {
      const cur = typed.current;
      change(cur.trim() ? `${cur.replace(/\s+$/, "")}\n\n${add}` : add);
    },
    toggleBullets: () => {
      const cur = typed.current;
      const { start, end } = selection.current;
      const lineStart = cur.lastIndexOf("\n", start - 1) + 1;
      const nl = cur.indexOf("\n", end);
      const lineEnd = nl < 0 ? cur.length : nl;
      const lines = cur.slice(lineStart, lineEnd).split("\n");
      const allBulleted = lines.every((l) => l.startsWith(BULLET));
      const next = lines.map((l) => (allBulleted ? l.slice(BULLET.length) : l.startsWith(BULLET) ? l : BULLET + l));
      const replaced = next.join("\n");
      change(cur.slice(0, lineStart) + replaced + cur.slice(lineEnd));
      haptic.selection();
      const caret = lineStart + replaced.length;
      requestAnimationFrame(() => input.current?.setSelection(caret, caret));
    },
  }));

  return (
    <SteadyTextInput
      ref={input}
      value={text}
      onChangeText={onType}
      onSelectionChange={(e: TextInputSelectionChangeEvent) => {
        selection.current = e.nativeEvent.selection;
      }}
      onFocus={() => onFocusChange(true)}
      onBlur={() => onFocusChange(false)}
      multiline
      scrollEnabled={false}
      textAlignVertical="top"
      placeholder={placeholder}
      placeholderTextColor={p.textTertiary}
      style={[type.body, styles.body, { color: p.text }]}
      selectionColor={p.accent}
      autoFocus={autoFocus}
      editable={editable}
      accessibilityLabel="Message"
    />
  );
});

export interface SubjectFieldHandle {
  focus(): void;
  setText(text: string): void;
}

export const SubjectField = memo(function SubjectField({
  ref,
  initialText,
  onChangeText,
  onSubmit,
  editable,
}: {
  ref?: Ref<SubjectFieldHandle>;
  initialText: string;
  onChangeText: (text: string) => void;
  onSubmit: () => void;
  editable: boolean;
}) {
  const p = usePalette();
  const [text, setText] = useState(initialText);
  const input = useRef<TextInputInstance>(null);
  useImperativeHandle(ref, () => ({ focus: () => input.current?.focus(), setText }));
  return (
    <View style={[styles.fieldRow, { borderBottomColor: p.separator }]}>
      <Text variant="body" tone="secondary" style={styles.fieldLabel}>
        Subject:
      </Text>
      <SteadyTextInput
        ref={input}
        value={text}
        onChangeText={(t) => {
          setText(t);
          onChangeText(t);
        }}
        style={[type.body, styles.flex, styles.subject, { color: p.text }]}
        selectionColor={p.accent}
        accessibilityLabel="Subject"
        returnKeyType="next"
        onSubmitEditing={onSubmit}
        submitBehavior="submit"
        editable={editable}
      />
    </View>
  );
});

// ───────────────────────────────────────────────────────── notices ──

/** A short message inside the composer with up to two actions (errors, restored text, conflicts). */
export function Notice({
  tone = "info",
  icon,
  children,
  actions,
}: {
  tone?: "info" | "warning" | "danger";
  icon?: IconName;
  children: ReactNode;
  actions?: { title: string; onPress: () => void; bold?: boolean; destructive?: boolean; disabled?: boolean }[];
}) {
  const p = usePalette();
  const bg = tone === "danger" ? p.dangerSoft : tone === "warning" ? p.warningSoft : p.fill;
  const fg = tone === "danger" ? p.danger : tone === "warning" ? p.warning : p.textSecondary;
  return (
    <View style={[styles.notice, { backgroundColor: bg }]} accessibilityRole={tone === "info" ? undefined : "alert"}>
      <View style={styles.noticeText}>
        {icon ? <Icon name={icon} size={17} color={fg} style={styles.noticeIcon} /> : null}
        <Text variant="footnote" style={styles.flex}>
          {children}
        </Text>
      </View>
      {actions?.length ? (
        <View style={styles.noticeActions}>
          {actions.map((a) => (
            <TextButton key={a.title} title={a.title} onPress={a.onPress} bold={a.bold} disabled={a.disabled} color={a.destructive ? p.danger : undefined} />
          ))}
        </View>
      ) : null}
    </View>
  );
}

// ───────────────────────────────────────────────────── attachments ──

export interface PendingUpload {
  key: string;
  filename: string;
  size: number;
  /** 0…1 while it uploads. */
  progress: number;
  /** Bytes sent are known (otherwise only "working" is shown). */
  measured: boolean;
  state: "uploading" | "failed";
  message?: string;
}

export const AttachmentList = memo(function AttachmentList({
  attachments,
  uploads,
  editable,
  onRemove,
  onRetry,
  onCancel,
}: {
  attachments: Upload[];
  uploads: PendingUpload[];
  editable: boolean;
  onRemove: (id: string) => void;
  onRetry: (key: string) => void;
  onCancel: (key: string) => void;
}) {
  const p = usePalette();
  if (!attachments.length && !uploads.length) return null;
  return (
    <View style={styles.attachments}>
      {attachments.map((a) => (
        <View key={a.id} style={[styles.attachment, { backgroundColor: p.fill }]}>
          <Icon name={a.contentType.startsWith("image/") ? "image" : "document"} size={18} color={p.accent} />
          <View style={styles.attachmentText}>
            <Text variant="footnote" weight="600" numberOfLines={1}>
              {a.filename}
            </Text>
            <Text variant="caption1" tone="secondary">
              {formatBytes(a.size)}
            </Text>
          </View>
          <Pressable
            onPress={() => onRemove(a.id)}
            disabled={!editable}
            accessibilityRole="button"
            accessibilityLabel={`Remove ${a.filename}`}
            style={({ pressed }) => [styles.chipButton, pressed && { opacity: 0.5 }]}
          >
            <Icon name="closeCircle" size={20} color={p.textTertiary} />
          </Pressable>
        </View>
      ))}
      {uploads.map((u) => (
        <View
          key={u.key}
          style={[styles.attachment, { backgroundColor: u.state === "failed" ? p.dangerSoft : p.fill }]}
          accessible={u.state === "uploading"}
          accessibilityLabel={u.state === "uploading" ? `Uploading ${u.filename}${u.measured ? `, ${Math.round(u.progress * 100)} percent` : ""}` : undefined}
        >
          {u.state === "uploading" ? <ActivityIndicator size="small" color={p.accent} /> : <Icon name="error" size={18} color={p.danger} />}
          <View style={styles.attachmentText}>
            <Text variant="footnote" weight="600" numberOfLines={1}>
              {u.filename}
            </Text>
            {u.state === "uploading" ? (
              <>
                <Text variant="caption1" tone="secondary" style={styles.tabular}>
                  {u.measured ? `${Math.round(u.progress * 100)}%${u.size ? ` of ${formatBytes(u.size)}` : ""}` : "Uploading…"}
                </Text>
                <View style={[styles.track, { backgroundColor: p.separator }]}>
                  <View style={[styles.bar, { backgroundColor: p.accent, width: `${Math.max(4, Math.round(u.progress * 100))}%` }]} />
                </View>
              </>
            ) : (
              <Text variant="caption1" tone="danger" numberOfLines={2}>
                {u.message ?? "Not attached."}
              </Text>
            )}
          </View>
          {u.state === "failed" ? <TextButton title="Retry" onPress={() => onRetry(u.key)} bold /> : null}
          <Pressable
            onPress={() => onCancel(u.key)}
            accessibilityRole="button"
            accessibilityLabel={u.state === "failed" ? `Remove ${u.filename}` : `Cancel upload of ${u.filename}`}
            style={({ pressed }) => [styles.chipButton, pressed && { opacity: 0.5 }]}
          >
            <Icon name="close" size={14} color={p.textSecondary} weight="semibold" />
          </Pressable>
        </View>
      ))}
    </View>
  );
});

// ────────────────────────────────────────────────────────── toolbar ──

/**
 * The bar above the keyboard. No bold or italic: the message text is plain, and a
 * button that types marks like "**" is not formatting. The list button types the bullet
 * itself, which is what the recipient sees.
 */
export const ComposeToolbar = memo(function ComposeToolbar({
  bottomInset,
  bodyFocused,
  disabled,
  hasTemplates,
  reminderSet,
  onBullets,
  onTemplates,
  onReminder,
  onAttach,
}: {
  bottomInset: number;
  bodyFocused: boolean;
  disabled: boolean;
  hasTemplates: boolean;
  reminderSet: boolean;
  onBullets: () => void;
  onTemplates: () => void;
  onReminder: () => void;
  onAttach: () => void;
}) {
  const p = usePalette();
  return (
    <View style={[styles.toolbar, { backgroundColor: p.surfaceElevated, borderTopColor: p.separator, paddingBottom: Math.max(bottomInset, 4) }]}>
      {/* Acts on the message text: only while the cursor is in it. */}
      <ToolButton label="Bulleted list" hint={bodyFocused ? undefined : "Put the cursor in the message first"} onPress={onBullets} disabled={disabled || !bodyFocused} icon="list" />
      <View style={styles.flex} />
      {hasTemplates ? <ToolButton label="Insert template" onPress={onTemplates} disabled={disabled} icon="template" /> : null}
      <ToolButton label={reminderSet ? `${FOLLOW_UP}, set` : FOLLOW_UP} onPress={onReminder} active={reminderSet} disabled={disabled} icon="alarm" />
      <ToolButton label="Attach" onPress={onAttach} disabled={disabled} icon="attach" />
    </View>
  );
});

/** Height of the toolbar above the bottom inset (for scroll padding). */
export const TOOLBAR_HEIGHT = MIN_TOUCH + 8;

function ToolButton({
  icon,
  label,
  hint,
  onPress,
  active,
  disabled,
  children,
}: {
  icon?: IconName;
  label: string;
  hint?: string;
  onPress: () => void;
  active?: boolean;
  disabled?: boolean;
  children?: ReactNode;
}) {
  const p = usePalette();
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityHint={hint}
      accessibilityState={{ selected: !!active, disabled: !!disabled }}
      style={({ pressed }) => [styles.toolButton, active && { backgroundColor: p.accentSoft }, (pressed || disabled) && { opacity: disabled ? 0.35 : 0.5 }]}
    >
      {children ?? (icon ? <Icon name={icon} size={20} color={active ? p.accent : p.textSecondary} /> : null)}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  headerRight: { flexDirection: "row", alignItems: "center" },
  headerTarget: { minWidth: MIN_TOUCH, minHeight: MIN_TOUCH, alignItems: "center", justifyContent: "center" },
  sendButton: { width: 34, height: 34, borderRadius: 17, alignItems: "center", justifyContent: "center" },
  fieldRow: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.lg, minHeight: 48, borderBottomWidth: StyleSheet.hairlineWidth },
  fieldLabel: { minWidth: 34 },
  subject: { paddingVertical: 12 },
  body: { minHeight: 180, paddingHorizontal: space.lg, paddingTop: 14, paddingBottom: 14 },
  notice: { marginHorizontal: space.md, marginTop: space.sm, paddingHorizontal: space.md, paddingTop: 10, paddingBottom: 4, borderRadius: radius.md },
  noticeText: { flexDirection: "row", gap: space.sm, paddingBottom: 6 },
  noticeIcon: { marginTop: 1 },
  noticeActions: { flexDirection: "row", justifyContent: "flex-end", flexWrap: "wrap", columnGap: space.lg },
  attachments: { gap: space.sm, paddingHorizontal: space.lg, paddingVertical: space.sm },
  attachment: { flexDirection: "row", alignItems: "center", gap: 10, paddingLeft: space.md, paddingRight: space.xs, minHeight: 52, borderRadius: radius.md },
  attachmentText: { flex: 1, gap: 1, paddingVertical: 6 },
  chipButton: { width: MIN_TOUCH, height: MIN_TOUCH, alignItems: "center", justifyContent: "center" },
  tabular: { fontVariant: ["tabular-nums"] },
  track: { height: 3, borderRadius: 2, overflow: "hidden", marginTop: 3 },
  bar: { height: 3, borderRadius: 2 },
  toolbar: { flexDirection: "row", alignItems: "center", paddingHorizontal: space.xs, paddingTop: 4, borderTopWidth: StyleSheet.hairlineWidth },
  toolButton: { width: MIN_TOUCH, height: MIN_TOUCH, alignItems: "center", justifyContent: "center", borderRadius: radius.md },
});
