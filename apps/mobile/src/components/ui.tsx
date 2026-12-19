import { hueFor, initials, isHubUnreachableError, userMessage, ApiError } from "@postern/core";
import type { Address } from "@postern/protocol";
import { Image as ExpoImage } from "expo-image";
import { memo, useState, type ReactNode } from "react";
import { ActivityIndicator, Platform, type AccessibilityRole, type AccessibilityState, Pressable, Text as RNText, StyleSheet, Switch, View, type PressableProps, type StyleProp, type TextInputProps, type TextProps, type TextStyle, type ViewStyle } from "react-native";
import Animated from "react-native-reanimated";

import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { useSenderPicture } from "@/lib/senderPictures";
import { isLight } from "@/theme/colors";
import { useFontScale } from "@/theme/fontScale";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, motion, radius } from "@/theme/tokens";
import { CHROME_MAX_SCALE, type TypeName, type } from "@/theme/typography";

import { Icon, type IconName } from "./Icon";
import { SteadyTextInput } from "./SteadyTextInput";

// ───────────────────────────────────────────────────────────── Text ──

type Tone = "primary" | "secondary" | "tertiary" | "accent" | "danger" | "inverse";

export function Text({
  variant = "body",
  tone = "primary",
  weight,
  style,
  ...rest
}: TextProps & { variant?: TypeName; tone?: Tone; weight?: TextStyle["fontWeight"] }) {
  const p = usePalette();
  const color =
    tone === "secondary"
      ? p.textSecondary
      : tone === "tertiary"
        ? p.textTertiary
        : tone === "accent"
          ? p.accent
          : tone === "danger"
            ? p.danger
            : tone === "inverse"
              ? p.accentText
              : p.text;
  return <RNText {...rest} style={[type[variant], { color }, weight ? { fontWeight: weight } : null, style]} />;
}

// ─────────────────────────────────────────────────── Press feedback ──

/**
 * Press feedback for custom pressables: a 3% scale on press-in over 120ms
 * (CSS transition on the UI thread). Commit happens on press-out (onPress).
 */
export function PressableScale({
  children,
  style,
  contentStyle,
  disabled,
  ...rest
}: Omit<PressableProps, "style" | "children"> & {
  children: ReactNode;
  style?: StyleProp<ViewStyle>;
  contentStyle?: StyleProp<ViewStyle>;
}) {
  const [pressed, setPressed] = useState(false);
  return (
    <Pressable
      {...rest}
      disabled={disabled}
      style={style}
      onPressIn={(e) => {
        setPressed(true);
        rest.onPressIn?.(e);
      }}
      onPressOut={(e) => {
        setPressed(false);
        rest.onPressOut?.(e);
      }}
      pressRetentionOffset={16}
    >
      <Animated.View style={[press.base, pressed && press.pressed, disabled && styles.disabled, contentStyle]}>
        {children}
      </Animated.View>
    </Pressable>
  );
}

// ────────────────────────────────────────────────────────── Buttons ──

export function Button({
  title,
  onPress,
  kind = "filled",
  icon,
  loading,
  disabled,
  destructive,
  style,
  accessibilityHint,
}: {
  title: string;
  onPress?: () => void;
  kind?: "filled" | "tinted" | "plain" | "outline";
  icon?: IconName;
  loading?: boolean;
  disabled?: boolean;
  destructive?: boolean;
  style?: StyleProp<ViewStyle>;
  accessibilityHint?: string;
}) {
  const p = usePalette();
  const base = destructive ? p.danger : p.accent;
  const bg = kind === "filled" ? base : kind === "tinted" ? (destructive ? p.dangerSoft : p.accentSoft) : "transparent";
  const fg = kind === "filled" ? p.accentText : base;
  return (
    <PressableScale
      onPress={onPress}
      disabled={disabled || loading}
      accessibilityRole="button"
      accessibilityLabel={title}
      accessibilityHint={accessibilityHint}
      accessibilityState={{ disabled: !!(disabled || loading), busy: !!loading }}
      style={style}
      contentStyle={[
        styles.button,
        { backgroundColor: bg },
        kind === "outline" && { borderWidth: StyleSheet.hairlineWidth * 2, borderColor: p.separator },
        kind === "plain" && styles.buttonPlain,
      ]}
    >
      {loading ? (
        <ActivityIndicator color={fg} />
      ) : (
        <>
          {icon ? <Icon name={icon} size={20} color={fg} /> : null}
          <Text variant="headline" style={{ color: fg }} maxFontSizeMultiplier={CHROME_MAX_SCALE}>
            {title}
          </Text>
        </>
      )}
    </PressableScale>
  );
}

/** Icon button for headers and toolbars: 44pt target, symbol tinted with the accent. */
export function HeaderButton({
  icon,
  label,
  onPress,
  color,
  disabled,
  size = 22,
}: {
  icon: IconName;
  label: string;
  onPress: () => void;
  color?: string;
  disabled?: boolean;
  size?: number;
}) {
  const p = usePalette();
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      hitSlop={4}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ disabled: !!disabled }}
      style={({ pressed }) => [styles.headerButton, (pressed || disabled) && { opacity: disabled ? 0.35 : 0.5 }]}
    >
      <Icon name={icon} size={size} color={color ?? p.accent} />
    </Pressable>
  );
}

export function TextButton({ title, onPress, bold, disabled, color }: { title: string; onPress: () => void; bold?: boolean; disabled?: boolean; color?: string }) {
  const p = usePalette();
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      hitSlop={6}
      accessibilityRole="button"
      accessibilityLabel={title}
      accessibilityState={{ disabled: !!disabled }}
      style={({ pressed }) => [styles.textButton, (pressed || disabled) && { opacity: disabled ? 0.35 : 0.5 }]}
    >
      <Text variant={bold ? "headline" : "body"} style={{ color: color ?? p.accent }} maxFontSizeMultiplier={CHROME_MAX_SCALE}>
        {title}
      </Text>
    </Pressable>
  );
}

// ─────────────────────────────────────────────── Grouped list rows ──

export function Section({ title, footer, children, style }: { title?: string; footer?: ReactNode; children: ReactNode; style?: StyleProp<ViewStyle> }) {
  const p = usePalette();
  return (
    <View style={[styles.section, style]}>
      {title ? (
        <Text variant="footnote" tone="secondary" style={styles.sectionTitle} accessibilityRole="header">
          {title}
        </Text>
      ) : null}
      <View style={[styles.sectionBody, { backgroundColor: p.surface }]}>{children}</View>
      {footer ? (
        typeof footer === "string" ? (
          <Text variant="footnote" tone="secondary" style={styles.sectionFooter}>
            {footer}
          </Text>
        ) : (
          footer
        )
      ) : null}
    </View>
  );
}

export const Row = memo(function Row({
  title,
  subtitle,
  value,
  icon,
  iconColor,
  leading,
  trailing,
  onPress,
  chevron,
  destructive,
  disabled,
  last,
  accessibilityLabel,
  accessibilityHint,
  accessibilityRole,
  accessibilityState,
  onAccessibilityActivate,
  numberOfLines = 1,
}: {
  title: string;
  subtitle?: string;
  value?: string;
  icon?: IconName;
  iconColor?: string;
  leading?: ReactNode;
  trailing?: ReactNode;
  onPress?: () => void;
  chevron?: boolean;
  destructive?: boolean;
  disabled?: boolean;
  last?: boolean;
  accessibilityLabel?: string;
  accessibilityHint?: string;
  /** Defaults to "button" for a row with `onPress`; a row without one is read as plain text. */
  accessibilityRole?: AccessibilityRole;
  accessibilityState?: AccessibilityState;
  /**
   * For a row without `onPress` whose control sits in `trailing` (a switch): what a
   * VoiceOver / TalkBack double tap on the row does. The row is one element then.
   */
  onAccessibilityActivate?: () => void;
  numberOfLines?: number;
}) {
  const p = usePalette();
  const content = (
    <View style={styles.row}>
      {leading ??
        (icon ? (
          <View style={[styles.rowIcon, { backgroundColor: iconColor ?? p.accent }]}>
            <Icon name={icon} size={17} color={p.onColor} />
          </View>
        ) : null)}
      <View style={[styles.rowMain, !last && { borderBottomWidth: StyleSheet.hairlineWidth, borderBottomColor: p.separator }]}>
        <View style={styles.rowText}>
          <Text variant="body" numberOfLines={numberOfLines} style={destructive ? { color: p.danger } : undefined}>
            {title}
          </Text>
          {subtitle ? (
            <Text variant="footnote" tone="secondary" numberOfLines={2}>
              {subtitle}
            </Text>
          ) : null}
        </View>
        {value ? (
          <Text variant="body" tone="secondary" numberOfLines={1} style={styles.rowValue}>
            {value}
          </Text>
        ) : null}
        {trailing}
        {chevron ? <Icon name="chevronRight" size={14} color={p.textTertiary} weight="semibold" /> : null}
      </View>
    </View>
  );
  if (!onPress) {
    const activate = onAccessibilityActivate;
    return (
      <View
        accessible
        accessibilityRole={accessibilityRole}
        accessibilityState={accessibilityState}
        accessibilityLabel={accessibilityLabel ?? [title, subtitle, value].filter(Boolean).join(", ")}
        accessibilityHint={accessibilityHint}
        // iOS activates through onAccessibilityTap, Android through the "activate" action.
        onAccessibilityTap={activate && Platform.OS === "ios" ? activate : undefined}
        accessibilityActions={activate && Platform.OS !== "ios" ? ACTIVATE_ACTION : undefined}
        onAccessibilityAction={activate && Platform.OS !== "ios" ? (e) => e.nativeEvent.actionName === "activate" && activate() : undefined}
      >
        {content}
      </View>
    );
  }
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      accessibilityRole={accessibilityRole ?? "button"}
      accessibilityLabel={accessibilityLabel ?? [title, subtitle, value].filter(Boolean).join(", ")}
      accessibilityHint={accessibilityHint}
      accessibilityState={{ ...accessibilityState, disabled: !!disabled }}
      android_ripple={{ color: p.fill }}
      style={({ pressed }) => [pressed && Platform.OS === "ios" && { backgroundColor: p.fill }, disabled && styles.disabled]}
    >
      {content}
    </Pressable>
  );
});

export function SwitchRow({
  title,
  subtitle,
  value,
  onValueChange,
  icon,
  iconColor,
  last,
  disabled,
}: {
  title: string;
  subtitle?: string;
  value: boolean;
  onValueChange: (v: boolean) => void;
  icon?: IconName;
  iconColor?: string;
  last?: boolean;
  disabled?: boolean;
}) {
  const p = usePalette();
  // Every switch row ticks the same way; call sites don't add their own haptic.
  const change = (v: boolean) => {
    haptic.selection();
    onValueChange(v);
  };
  return (
    <Row
      title={title}
      subtitle={subtitle}
      icon={icon}
      iconColor={iconColor}
      last={last}
      numberOfLines={2}
      accessibilityLabel={title}
      accessibilityHint={subtitle}
      // The row is the switch for VoiceOver / TalkBack: it reads "on" / "off" and a double tap toggles it.
      accessibilityRole="switch"
      accessibilityState={{ checked: value, disabled: !!disabled }}
      onAccessibilityActivate={disabled ? undefined : () => change(!value)}
      trailing={<Switch value={value} onValueChange={change} disabled={disabled} trackColor={{ true: p.success }} />}
    />
  );
}

/** Radio-style choice row (checkmark when selected). */
export function ChoiceRow({ title, subtitle, selected, onPress, last }: { title: string; subtitle?: string; selected: boolean; onPress: () => void; last?: boolean }) {
  const p = usePalette();
  return (
    <Row
      title={title}
      subtitle={subtitle}
      // Every choice row ticks the same way; call sites don't add their own haptic.
      onPress={() => {
        if (!selected) haptic.selection();
        onPress();
      }}
      last={last}
      accessibilityRole="radio"
      accessibilityState={{ checked: selected }}
      accessibilityLabel={[title, subtitle].filter(Boolean).join(", ")}
      trailing={selected ? <Icon name="check" size={18} color={p.accent} weight="semibold" /> : <View style={styles.checkSlot} />}
    />
  );
}

// ──────────────────────────────────────────────────── Small pieces ──

export const Avatar = memo(function Avatar({ address, size: baseSize = 40, ring }: { address: Address | undefined; size?: number; ring?: string }) {
  const hue = hueFor(address?.email ?? "?");
  const p = usePalette();
  // Grows with the text size (a little), so initials stay in proportion to the name next to them.
  const size = Math.round(baseSize * useFontScale(1.25));
  const bg = p.scheme === "dark" ? `hsl(${hue}, 45%, 32%)` : `hsl(${hue}, 60%, 88%)`;
  const fg = p.scheme === "dark" ? `hsl(${hue}, 70%, 86%)` : `hsl(${hue}, 55%, 32%)`;
  // A contact's photo or the company's icon when there is one; initials otherwise (and when the
  // picture can't be loaded).
  const picture = useSenderPicture(address?.email);
  const [failed, setFailed] = useState<string | null>(null);
  // The initials stay until the picture has really arrived: a slow or empty answer must not
  // leave a hole in the list.
  const [loaded, setLoaded] = useState<string | null>(null);
  const shown = picture && failed !== picture.uri ? picture : null;
  const ready = !!shown && loaded === shown.uri;
  const site = shown?.kind === "site";
  return (
    <View
      style={[
        styles.avatar,
        { width: size, height: size, borderRadius: size / 2, backgroundColor: ready && site ? "#FFFFFF" : bg, overflow: "hidden" },
        ready && site ? { borderWidth: StyleSheet.hairlineWidth, borderColor: p.separator } : null,
        ring ? { borderWidth: 2, borderColor: ring } : null,
      ]}
      importantForAccessibility="no-hide-descendants"
      accessibilityElementsHidden
    >
      {ready ? null : (
        <RNText style={{ color: fg, fontSize: size * 0.38, fontWeight: "600" }} allowFontScaling={false}>
          {initials(address)}
        </RNText>
      )}
      {shown ? (
        <ExpoImage
          source={{ uri: shown.uri }}
          style={[
            { position: "absolute", opacity: ready ? 1 : 0 },
            site ? { width: size * 0.62, height: size * 0.62 } : { width: size, height: size },
          ]}
          contentFit={site ? "contain" : "cover"}
          cachePolicy="disk"
          recyclingKey={shown.uri}
          onLoad={() => setLoaded(shown.uri)}
          onError={() => setFailed(shown.uri)}
        />
      ) : null}
    </View>
  );
});

export function Dot({ color, size = 8, style }: { color: string; size?: number; style?: StyleProp<ViewStyle> }) {
  return <View style={[{ width: size, height: size, borderRadius: size / 2, backgroundColor: color }, style]} />;
}

export function CountBadge({ count, muted }: { count: number; muted?: boolean }) {
  const p = usePalette();
  if (count <= 0) return null;
  return (
    <Text variant="subhead" style={{ color: muted ? p.textTertiary : p.textSecondary, fontVariant: ["tabular-nums"] }} maxFontSizeMultiplier={CHROME_MAX_SCALE}>
      {count > 9999 ? "9999+" : String(count)}
    </Text>
  );
}

export function Chip({
  label,
  color,
  selected,
  onPress,
  icon,
  onRemove,
  accessibilityLabel,
}: {
  label: string;
  color?: string;
  selected?: boolean;
  onPress?: () => void;
  icon?: IconName;
  onRemove?: () => void;
  accessibilityLabel?: string;
}) {
  const p = usePalette();
  const bg = selected ? (color ?? p.accent) : color ? hexA(color, p.scheme === "dark" ? 0.28 : 0.14) : p.fill;
  const fg = selected ? (color && isLight(color) ? "#111111" : p.onColor) : color ? (p.scheme === "dark" ? p.text : darken(color)) : p.text;
  const body = (
    <View style={[styles.chip, { backgroundColor: bg }]}>
      {icon ? <Icon name={icon} size={13} color={fg} /> : null}
      <Text variant="footnote" weight="500" style={{ color: fg }} numberOfLines={1} maxFontSizeMultiplier={CHROME_MAX_SCALE}>
        {label}
      </Text>
      {onRemove ? (
        <Pressable onPress={onRemove} hitSlop={CHIP_REMOVE_SLOP} accessibilityRole="button" accessibilityLabel={t("Remove {name}", { name: label })} style={({ pressed }) => pressed && styles.pressed}>
          <Icon name="close" size={12} color={fg} weight="bold" />
        </Pressable>
      ) : null}
    </View>
  );
  if (!onPress) return body;
  return (
    <PressableScale
      onPress={onPress}
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel ?? label}
      accessibilityState={{ selected: !!selected }}
      hitSlop={CHIP_SLOP}
    >
      {body}
    </PressableScale>
  );
}

function hexA(hex: string, a: number): string {
  const h = hex.replace("#", "");
  const full = h.length === 3 ? h.split("").map((c) => c + c).join("") : h;
  const n = parseInt(full, 16);
  return `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${a})`;
}

function darken(hex: string): string {
  const h = hex.replace("#", "");
  const full = h.length === 3 ? h.split("").map((c) => c + c).join("") : h;
  const n = parseInt(full, 16);
  const f = (c: number) => Math.round(c * 0.55);
  return `rgb(${f((n >> 16) & 255)},${f((n >> 8) & 255)},${f(n & 255)})`;
}

export function EmptyState({ icon, title, message, action }: { icon: IconName; title: string; message?: string; action?: ReactNode }) {
  const p = usePalette();
  return (
    <View style={styles.empty} accessible accessibilityLabel={[title, message].filter(Boolean).join(". ")}>
      <View style={[styles.emptyIcon, { backgroundColor: p.fill }]}>
        <Icon name={icon} size={30} color={p.textSecondary} />
      </View>
      <Text variant="title3" style={styles.center}>
        {title}
      </Text>
      {message ? (
        <Text variant="subhead" tone="secondary" style={styles.center}>
          {message}
        </Text>
      ) : null}
      {action}
    </View>
  );
}

/**
 * A failed load, shown the same way everywhere: an icon for the kind of problem
 * (no connection, the Hub is away, something else), a plain sentence and a way
 * to try again. Pass the caught error; technical text is never shown.
 */
export function ErrorState({ error, title, fallback, onRetry }: { error: unknown; title: string; fallback?: string; onRetry?: () => void }) {
  const hubAway = isHubUnreachableError(error);
  const offline = error instanceof ApiError && error.isNetwork;
  return (
    <EmptyState
      icon={hubAway ? "hubOffline" : offline ? "offline" : "warning"}
      title={title}
      message={userMessage(error, fallback)}
      action={onRetry ? <Button title={t("Try again")} kind="tinted" onPress={onRetry} style={styles.retry} /> : undefined}
    />
  );
}

export function Field({
  label,
  error,
  style,
  ...input
}: TextInputProps & { label?: string; error?: string | null; style?: StyleProp<ViewStyle> }) {
  const p = usePalette();
  return (
    <View style={[styles.field, style]}>
      {label ? (
        <Text variant="footnote" tone="secondary" style={styles.fieldLabel}>
          {label}
        </Text>
      ) : null}
      <SteadyTextInput
        placeholderTextColor={p.textTertiary}
        selectionColor={p.accent}
        accessibilityLabel={input.accessibilityLabel ?? label ?? input.placeholder}
        {...input}
        style={[
          type.body,
          styles.fieldInput,
          { color: p.text, backgroundColor: p.surface, borderColor: error ? p.danger : p.separator },
        ]}
      />
      {error ? (
        <Text variant="footnote" tone="danger" style={styles.fieldError} accessibilityLiveRegion="polite">
          {error}
        </Text>
      ) : null}
    </View>
  );
}

export function Spinner({ style }: { style?: StyleProp<ViewStyle> }) {
  const p = usePalette();
  return <ActivityIndicator color={p.textSecondary} style={style} />;
}

export function Separator({ inset = 0 }: { inset?: number }) {
  const p = usePalette();
  return <View style={{ marginLeft: inset, height: StyleSheet.hairlineWidth, backgroundColor: p.separator }} />;
}

// Press feedback runs as a Reanimated CSS transition (UI thread, no shared values needed).
const press = {
  base: {
    transform: [{ scale: 1 }],
    transitionProperty: "transform",
    transitionDuration: motion.press,
    transitionTimingFunction: motion.easeOutCss,
  },
  pressed: { transform: [{ scale: 0.97 }] },
} as const;

const ACTIVATE_ACTION = [{ name: "activate" }] as const;
// Chips are 28pt tall by design; the touch area around them is 44pt.
const CHIP_SLOP = { top: 8, bottom: 8, left: 6, right: 6 } as const;
const CHIP_REMOVE_SLOP = { top: 16, bottom: 16, left: 12, right: 14 } as const;

const styles = StyleSheet.create({
  disabled: { opacity: 0.45 },
  button: {
    minHeight: 50,
    borderRadius: 14,
    paddingHorizontal: 20,
    paddingVertical: 12,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    gap: 8,
  },
  buttonPlain: { minHeight: 44, paddingHorizontal: 8 },
  pressed: { opacity: 0.5 },
  headerButton: { minWidth: MIN_TOUCH, minHeight: MIN_TOUCH, alignItems: "center", justifyContent: "center" },
  textButton: { minHeight: MIN_TOUCH, minWidth: MIN_TOUCH, alignItems: "center", justifyContent: "center", paddingHorizontal: 4 },
  checkSlot: { width: 18 },
  retry: { marginTop: 6, alignSelf: "center" },
  section: { marginTop: 22, marginHorizontal: 16 },
  sectionTitle: { marginLeft: 16, marginBottom: 7 },
  sectionBody: { borderRadius: radius.group, overflow: "hidden" },
  sectionFooter: { marginHorizontal: 16, marginTop: 7 },
  row: { flexDirection: "row", alignItems: "center", paddingLeft: 16, minHeight: 50 },
  rowIcon: { minWidth: 30, minHeight: 30, padding: 4, borderRadius: radius.sm, alignItems: "center", justifyContent: "center", marginRight: 12 },
  rowMain: { flex: 1, flexDirection: "row", alignItems: "center", paddingRight: 16, paddingVertical: 11, gap: 8, alignSelf: "stretch" },
  rowText: { flex: 1, gap: 2, justifyContent: "center" },
  rowValue: { maxWidth: "55%" },
  avatar: { alignItems: "center", justifyContent: "center" },
  chip: { flexDirection: "row", alignItems: "center", gap: 5, paddingHorizontal: 10, paddingVertical: 5, borderRadius: 999 },
  empty: { alignItems: "center", justifyContent: "center", paddingHorizontal: 32, paddingVertical: 48, gap: 10 },
  emptyIcon: { width: 64, height: 64, borderRadius: 32, alignItems: "center", justifyContent: "center", marginBottom: 6 },
  center: { textAlign: "center" },
  field: { gap: 6 },
  fieldLabel: { marginLeft: 4 },
  fieldInput: { minHeight: 50, borderRadius: 12, borderWidth: StyleSheet.hairlineWidth * 2, paddingHorizontal: 14, paddingVertical: 12 },
  fieldError: { marginLeft: 4 },
});
