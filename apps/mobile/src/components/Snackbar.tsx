import { useFocusEffect, usePathname } from "expo-router";
import { createContext, use, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { AccessibilityInfo, PanResponder, Platform, Pressable, StyleSheet, View } from "react-native";
import { useReanimatedKeyboardAnimation } from "react-native-keyboard-controller";
import Animated, { FadeInDown, FadeOutDown, LinearTransition, useAnimatedStyle } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { FullWindowOverlay } from "react-native-screens";

import { isAppCovered, useAppCovered } from "@/data/lockState";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, motion, radius, space } from "@/theme/tokens";
import { CHROME_MAX_SCALE } from "@/theme/typography";

import { Text } from "./ui";

export interface SnackOptions {
  message: string;
  actionLabel?: string;
  onAction?: () => void;
  /** ms; defaults to 5 s with an action, 3 s without. */
  duration?: number;
  tone?: "default" | "error";
  /**
   * A snack with the same id that is still showing is updated in place instead of
   * adding a second bar ("Opening message…" → "That message isn't here yet").
   */
  id?: string;
  /**
   * Stays until its time is up whatever else is shown, and is never pushed out by
   * newer snacks: for an Undo that cannot be had back any other way (undo send).
   * Defaults to true for a snack that has an action and its own `duration`.
   */
  persistent?: boolean;
}

interface Snack extends SnackOptions {
  key: number;
  actionable: boolean;
  persistent: boolean;
  expiresAt: number;
  /** Already on screen: no entrance animation when the host re-attaches. */
  settled: boolean;
}

interface SnackbarApi {
  /** Show a snack. Several can be visible at once; see SnackbarProvider. */
  show(opts: SnackOptions): void;
  /** Hide the snack with this id; without an id, the newest one that is not persistent. */
  hide(id?: string): void;
  /**
   * Put the visible snacks back on top after something was presented above them
   * that is not a route (a React Native `Modal`): call it from the Modal's `onShow`.
   * Routes (compose, settings, sheets) are handled automatically.
   */
  raise(): void;
}

interface InsetApi {
  register(height: number): () => void;
}

const SnackContext = createContext<SnackbarApi>({ show: () => undefined, hide: () => undefined, raise: () => undefined });
const InsetContext = createContext<InsetApi>({ register: () => () => undefined });

const PLAIN_MS = 3000;
const ACTION_MS = 5000;
/** At most this many bars at once; persistent ones are never the ones to go. */
const MAX_VISIBLE = 3;
/** How long the host stays attached after the last snack left, so its exit can play. */
const LINGER_MS = 320;

// Module scope: layout-animation builders are not rebuilt per render.
const ENTER = FadeInDown.duration(motion.enter).easing(motion.easeOut);
const EXIT = FadeOutDown.duration(motion.exit).easing(motion.easeOut);
const SHIFT = LinearTransition.duration(motion.enter).easing(motion.easeOut);

/** Routes that are presented above the rest of the app (modals and sheets). */
function presentedLayer(pathname: string): string {
  const first = pathname.split("/")[1] ?? "";
  if (first === "compose" || first === "settings") return first;
  if (first === "snooze" || first === "move" || first === "tags" || first === "actions") return `sheet:${first}`;
  if (pathname.startsWith("/connect/scan")) return "scan";
  return "";
}

/**
 * Space to keep free above the bottom safe area on screens that have a bottom bar
 * there, until the screen says so itself with `useSnackbarInset`.
 */
function defaultInset(pathname: string): number {
  if (pathname.startsWith("/thread/")) return 58; // toolbar: Archive, Trash, Move, Snooze, Reply
  if (pathname.startsWith("/list/")) return 64; // bulk bar while selecting
  return 0;
}

/** The composer keeps a formatting bar on top of the keyboard. */
function keyboardAccessory(pathname: string): number {
  return pathname.startsWith("/compose") ? 52 : 0;
}

function place(list: Snack[], snack: Snack): Snack[] {
  if (snack.id !== undefined) {
    const i = list.findIndex((s) => s.id === snack.id);
    if (i >= 0) {
      const next = [...list];
      next[i] = { ...snack, key: list[i]!.key, settled: list[i]!.settled };
      return next;
    }
  }
  // Plain messages don't pile up: a new one takes the place of the last.
  let next = snack.actionable ? list : list.filter((s) => s.actionable);
  next = [...next, snack];
  while (next.length > MAX_VISIBLE) {
    // Make room: a message without an action first, then the oldest Undo. Persistent ones stay.
    let drop = next.findIndex((s) => s !== snack && !s.actionable);
    if (drop < 0) drop = next.findIndex((s) => s !== snack && !s.persistent);
    if (drop < 0) break;
    next = next.filter((_, i) => i !== drop);
  }
  return next;
}

// VoiceOver users need longer to reach an action than a glance takes (kept current by the provider).
let screenReader = false;
/** Gap between the keyboard and the lowest bar. */
const KEYBOARD_GAP = space.sm;

/**
 * Snackbars: short confirmations, with Undo where an action can be taken back.
 *
 * - Shown above everything, including modals and sheets (compose, settings, the
 *   Tags sheet), above the keyboard and above a screen's bottom toolbar.
 * - Up to three at once, the newest at the bottom. A new snack never removes an
 *   Undo that is still valid unless three newer ones are waiting; a `persistent`
 *   snack (undo send) is never removed before its time is up.
 * - Swipe a bar down to dismiss it.
 */
export function SnackbarProvider({ children }: { children: ReactNode }) {
  const [view, setView] = useState<{ snacks: Snack[]; attach: number; lingering: boolean }>({ snacks: [], attach: 0, lingering: false });
  const [insets, setInsets] = useState<{ id: number; height: number }[]>([]);
  const counter = useRef(0);
  const { snacks } = view;

  const show = useCallback((opts: SnackOptions) => {
    counter.current += 1;
    const actionable = !!(opts.actionLabel && opts.onAction);
    let duration = opts.duration ?? (actionable ? ACTION_MS : PLAIN_MS);
    if (screenReader) duration = Math.max(duration, actionable ? 10_000 : 6000);
    const snack: Snack = {
      ...opts,
      key: counter.current,
      actionable,
      persistent: opts.persistent ?? (actionable && opts.duration !== undefined),
      expiresAt: Date.now() + duration,
      settled: false,
    };
    setView((v) => ({ snacks: place(v.snacks, snack), attach: v.attach, lingering: true }));
    // Not while App Lock hides the app: VoiceOver would read mail details out over the lock.
    if (!isAppCovered()) AccessibilityInfo.announceForAccessibility(actionable ? `${opts.message}. ${opts.actionLabel} available.` : opts.message);
  }, []);

  const remove = useCallback((key: number) => {
    setView((v) => (v.snacks.some((s) => s.key === key) ? { ...v, snacks: v.snacks.filter((s) => s.key !== key) } : v));
  }, []);

  const hide = useCallback((id?: string) => {
    setView((v) => {
      const target = id !== undefined ? v.snacks.find((s) => s.id === id) : [...v.snacks].reverse().find((s) => !s.persistent);
      return target ? { ...v, snacks: v.snacks.filter((s) => s !== target) } : v;
    });
  }, []);

  const raise = useCallback(() => {
    setView((v) => (v.snacks.length ? { ...v, snacks: v.snacks.map((s) => (s.settled ? s : { ...s, settled: true })), attach: v.attach + 1 } : v));
  }, []);

  useEffect(() => {
    void AccessibilityInfo.isScreenReaderEnabled().then(
      (on) => {
        screenReader = on;
      },
      () => undefined,
    );
    const sub = AccessibilityInfo.addEventListener("screenReaderChanged", (on) => {
      screenReader = on;
    });
    return () => sub.remove();
  }, []);

  // Each snack leaves when its own time is up.
  useEffect(() => {
    if (snacks.length === 0) return;
    const next = Math.min(...snacks.map((s) => s.expiresAt));
    const timer = setTimeout(
      () => {
        const now = Date.now();
        setView((v) => ({ ...v, snacks: v.snacks.filter((s) => s.expiresAt > now) }));
      },
      Math.max(0, next - Date.now()) + 20,
    );
    return () => clearTimeout(timer);
  }, [snacks]);

  // Keep the host attached while the last bar animates out, then let go of the window.
  const idle = snacks.length === 0 && view.lingering;
  useEffect(() => {
    if (!idle) return;
    const timer = setTimeout(() => setView((v) => (v.snacks.length === 0 && v.lingering ? { ...v, lingering: false } : v)), LINGER_MS);
    return () => clearTimeout(timer);
  }, [idle]);

  // A modal or sheet that opens is presented above what is already in the window: attach
  // the host again (twice: once early, once after the presentation has certainly begun).
  const pathname = usePathname();
  const layer = presentedLayer(pathname);
  useEffect(() => {
    if (!layer) return;
    const early = setTimeout(raise, 120);
    const late = setTimeout(raise, 650);
    return () => {
      clearTimeout(early);
      clearTimeout(late);
    };
  }, [layer, raise]);

  const api = useMemo(() => ({ show, hide, raise }), [show, hide, raise]);

  const insetApi = useMemo<InsetApi>(
    () => ({
      register(height: number) {
        counter.current += 1;
        const id = counter.current;
        setInsets((list) => [...list, { id, height }]);
        return () => setInsets((list) => list.filter((i) => i.id !== id));
      },
    }),
    [],
  );

  const registered = insets[insets.length - 1];
  const covered = useAppCovered();
  const attached = (snacks.length > 0 || view.lingering) && !covered;

  return (
    <SnackContext value={api}>
      <InsetContext value={insetApi}>
        {children}
        {attached ? (
          <SnackHost
            key={view.attach}
            snacks={snacks}
            onRemove={remove}
            bottomInset={registered ? registered.height : defaultInset(pathname)}
            keyboardInset={keyboardAccessory(pathname)}
          />
        ) : null}
      </InsetContext>
    </SnackContext>
  );
}

function SnackHost({
  snacks,
  onRemove,
  bottomInset,
  keyboardInset,
}: {
  snacks: Snack[];
  onRemove: (key: number) => void;
  bottomInset: number;
  keyboardInset: number;
}) {
  const safe = useSafeAreaInsets();
  const keyboard = useReanimatedKeyboardAnimation();
  const bottom = Math.max(safe.bottom, space.sm) + space.md + bottomInset;

  // Ride above the keyboard (and the composer's bar on it) on the UI thread.
  const lift = useAnimatedStyle(() => {
    const height = -keyboard.height.value;
    const needed = height + (KEYBOARD_GAP + keyboardInset) * keyboard.progress.value;
    return { transform: [{ translateY: -Math.max(0, needed - bottom) }] };
  });

  const stack = (
    <View pointerEvents="box-none" style={[StyleSheet.absoluteFill, styles.host]}>
      <Animated.View pointerEvents="box-none" style={[styles.stack, { marginBottom: bottom, paddingLeft: space.lg + safe.left, paddingRight: space.lg + safe.right }, lift]}>
        {snacks.map((snack) => (
          <SnackBar key={snack.key} snack={snack} onRemove={onRemove} />
        ))}
      </Animated.View>
    </View>
  );

  // iOS: a window-level overlay, so the bars are above native modals and sheets too.
  // It must not be an accessibility modal, or VoiceOver could reach nothing else.
  if (Platform.OS === "ios") return <FullWindowOverlay unstable_accessibilityContainerViewIsModal={false}>{stack}</FullWindowOverlay>;
  return stack;
}

function SnackBar({ snack, onRemove }: { snack: Snack; onRemove: (key: number) => void }) {
  const p = usePalette();
  const key = snack.key;

  // A downward flick dismisses the bar; its exit animation runs on the UI thread.
  const pan = useMemo(
    () =>
      PanResponder.create({
        onMoveShouldSetPanResponder: (_, g) => g.dy > 6 && Math.abs(g.dy) > Math.abs(g.dx) * 1.5,
        onPanResponderRelease: (_, g) => {
          if (g.dy > 14 || g.vy > 0.4) onRemove(key);
        },
      }),
    [key, onRemove],
  );

  return (
    <Animated.View
      entering={snack.settled ? undefined : ENTER}
      exiting={EXIT}
      layout={SHIFT}
      style={[styles.snack, { backgroundColor: p.snackBackground }]}
      accessibilityLiveRegion="polite"
      {...pan.panHandlers}
    >
      <Text
        variant="subhead"
        style={[styles.message, { color: snack.tone === "error" ? p.snackDanger : p.snackText }]}
        numberOfLines={3}
        accessibilityRole={snack.tone === "error" ? "alert" : "text"}
      >
        {snack.message}
      </Text>
      {snack.actionLabel && snack.onAction ? (
        <Pressable
          onPress={() => {
            snack.onAction?.();
            onRemove(key);
          }}
          hitSlop={8}
          accessibilityRole="button"
          accessibilityLabel={snack.actionLabel}
          style={({ pressed }) => [styles.action, pressed && styles.pressed]}
        >
          <Text variant="headline" style={{ color: p.snackAction }} maxFontSizeMultiplier={CHROME_MAX_SCALE}>
            {snack.actionLabel}
          </Text>
        </Pressable>
      ) : null}
    </Animated.View>
  );
}

export function useSnackbar(): SnackbarApi {
  return use(SnackContext);
}

/**
 * Tells the snackbar how much room this screen's bottom bar takes above the safe
 * area (0 for none) while the screen is focused, so snacks sit above it instead
 * of on it. Example: `useSnackbarInset(selecting ? 64 : 0)`.
 */
export function useSnackbarInset(height: number): void {
  const { register } = use(InsetContext);
  useFocusEffect(useCallback(() => register(height), [register, height]));
}

const styles = StyleSheet.create({
  host: { justifyContent: "flex-end", alignItems: "center" },
  stack: { alignSelf: "stretch", alignItems: "center", gap: space.sm },
  snack: {
    flexDirection: "row",
    alignItems: "center",
    gap: space.md,
    paddingLeft: 18,
    paddingRight: space.sm,
    paddingVertical: space.xs,
    borderRadius: radius.lg + 2,
    minHeight: 50,
    width: "100%",
    maxWidth: 560,
    shadowColor: "#000",
    shadowOpacity: 0.25,
    shadowRadius: 16,
    shadowOffset: { width: 0, height: 6 },
    elevation: 6,
  },
  message: { flex: 1, paddingVertical: space.sm },
  action: { paddingHorizontal: space.sm, minHeight: MIN_TOUCH, minWidth: MIN_TOUCH, alignItems: "center", justifyContent: "center" },
  pressed: { opacity: 0.6 },
});
