import type { SwipeAction } from "@postern/protocol";
import { useEffect, useLayoutEffect, useRef, type ReactNode } from "react";
import { StyleSheet, View, useWindowDimensions } from "react-native";
import { GestureDetector, usePanGesture } from "react-native-gesture-handler";
import Animated, { useAnimatedReaction, useAnimatedStyle, useSharedValue, withSpring, withTiming, type SharedValue } from "react-native-reanimated";
import { scheduleOnRN } from "react-native-worklets";

import { haptic } from "@/lib/haptics";
import { usePalette } from "@/theme/ThemeProvider";
import { motion } from "@/theme/tokens";

import { Icon, type IconName } from "./Icon";
import { Text } from "./ui";

export interface SwipeSpec {
  /** "inbox" is what the Archive swipe turns into for a conversation that is not in the inbox. */
  action: Exclude<SwipeAction, "none"> | "inbox";
  label: string;
  icon: IconName;
  color: string;
  /**
   * The row leaves the list it is shown in (archive in the Inbox, Trash): it
   * slides off, then the action runs. `false`: the action runs and the row
   * springs back (mark read, star, archive in a list the thread stays in).
   */
  removes: boolean;
}

/** Finger travel before the swipe takes over from scrolling. */
const ACTIVATE = 14;
/** Stands in for "no limit" in an offset range. */
const FAR = 100_000;
/**
 * Touches that start this close to the leading screen edge belong to the
 * navigator's back gesture, never to the row.
 */
const EDGE_GUARD = 24;
/**
 * After a row slid off and its action ran, it is normally gone from the list.
 * If it is still (or again) there after this long — the list keeps the thread,
 * or the action was undone into the same cell — it comes back instead of
 * staying a blank coloured row.
 */
const SETTLE_AFTER_MS = 450;

// Where a flick was headed (Apple's exponential decay), so a short fast swipe commits.
function project(velocity: number, decelerationRate = 0.998): number {
  "worklet";
  return ((velocity / 1000) * decelerationRate) / (1 - decelerationRate);
}

// Past the edge of an unassigned side the row resists instead of stopping dead.
function rubberband(overshoot: number, dimension: number, constant = 0.55): number {
  "worklet";
  return (overshoot * dimension * constant) / (dimension + constant * Math.abs(overshoot));
}

/**
 * Swipe-to-commit row. Swiping right reveals `leading` (settings.swipeRight),
 * swiping left reveals `trailing` (settings.swipeLeft). Crossing the commit
 * threshold ticks a light haptic and enlarges the icon; releasing past it (by
 * distance or by flick velocity) commits. Everything runs on the UI thread;
 * only the commit itself hops back to JS.
 *
 * A side without an action never takes the gesture, so that swipe stays with
 * the navigator (back). VoiceOver users reach the same actions through the
 * row's accessibility actions (see ThreadRow).
 */
export function SwipeableRow({
  rowKey,
  leading,
  trailing,
  onCommit,
  enabled = true,
  children,
}: {
  rowKey: string;
  leading?: SwipeSpec;
  trailing?: SwipeSpec;
  onCommit: (spec: SwipeSpec) => void;
  enabled?: boolean;
  children: ReactNode;
}) {
  const { width } = useWindowDimensions();
  const threshold = Math.min(160, width * 0.32);
  const x = useSharedValue(0);
  const start = useSharedValue(0);
  const armed = useSharedValue(0); // -1, 0, 1
  const settle = useRef<ReturnType<typeof setTimeout> | null>(null);

  const cancelSettle = () => {
    if (settle.current) clearTimeout(settle.current);
    settle.current = null;
  };

  // Recycled rows (FlashList) must start closed for their new thread.
  useLayoutEffect(() => {
    if (settle.current) clearTimeout(settle.current);
    settle.current = null;
    x.set(0);
    armed.set(0);
  }, [rowKey, x, armed]);

  useEffect(
    () => () => {
      if (settle.current) clearTimeout(settle.current);
    },
    [],
  );

  const hasLeading = !!leading;
  const hasTrailing = !!trailing;
  const leadingRemoves = !!leading?.removes;
  const trailingRemoves = !!trailing?.removes;

  const commit = (side: 1 | -1, slidOff: boolean) => {
    const spec = side === 1 ? leading : trailing;
    if (!spec) {
      x.set(withSpring(0, { duration: 300, dampingRatio: 1 }));
      return;
    }
    onCommit(spec);
    if (!slidOff) return;
    // The row is off-screen. Usually the list removes it now; if it does not, bring it back.
    cancelSettle();
    settle.current = setTimeout(() => {
      settle.current = null;
      // Only if it is still parked off-screen (not while a new swipe has it).
      if (Math.abs(x.get()) >= width - 1) x.set(withSpring(0, { duration: 360, dampingRatio: 1 }));
    }, SETTLE_AFTER_MS);
  };

  const pan = usePanGesture({
    enabled: enabled && (hasLeading || hasTrailing),
    // Only the sides that have an action take the gesture.
    activeOffsetX: [hasTrailing ? -ACTIVATE : -FAR, hasLeading ? ACTIVATE : FAR],
    failOffsetX: [hasTrailing ? -FAR : -ACTIVATE, hasLeading ? FAR : ACTIVATE],
    failOffsetY: [-10, 10],
    hitSlop: { left: -EDGE_GUARD },
    onActivate: () => {
      "worklet";
      start.set(x.get());
    },
    onUpdate: (e) => {
      "worklet";
      let next = start.get() + e.translationX;
      if (next > 0 && !hasLeading) next = rubberband(next, width, 0.15);
      if (next < 0 && !hasTrailing) next = rubberband(next, width, 0.15);
      x.set(next);
    },
    onDeactivate: (e) => {
      "worklet";
      const projected = x.get() + project(e.velocityX);
      const side = projected > threshold && hasLeading ? 1 : projected < -threshold && hasTrailing ? -1 : 0;
      if (side === 0 || e.canceled) {
        x.set(withSpring(0, { duration: 300, dampingRatio: 1, velocity: e.velocityX }));
        return;
      }
      const removes = side === 1 ? leadingRemoves : trailingRemoves;
      if (removes) {
        x.set(
          withTiming(side * width, { duration: 200, easing: motion.easeOut }, (finished) => {
            if (finished) scheduleOnRN(commit, side, true);
          }),
        );
      } else {
        scheduleOnRN(commit, side, false);
        x.set(withSpring(0, { duration: 400, dampingRatio: 0.8, velocity: e.velocityX }));
      }
    },
  });

  // One haptic each time the commit threshold is crossed, in the frame it happens.
  useAnimatedReaction(
    () => (x.get() > threshold && hasLeading ? 1 : x.get() < -threshold && hasTrailing ? -1 : 0),
    (cur, prev) => {
      if (cur !== prev) {
        armed.set(cur);
        if (cur !== 0 && prev !== null) scheduleOnRN(haptic.light);
      }
    },
  );

  const rowStyle = useAnimatedStyle(() => ({ transform: [{ translateX: x.get() }] }));

  return (
    <View style={styles.container}>
      {leading ? <ActionLayer spec={leading} side={1} x={x} armed={armed} /> : null}
      {trailing ? <ActionLayer spec={trailing} side={-1} x={x} armed={armed} /> : null}
      <GestureDetector gesture={pan}>
        <Animated.View style={rowStyle}>{children}</Animated.View>
      </GestureDetector>
    </View>
  );
}

function ActionLayer({ spec, side, x, armed }: { spec: SwipeSpec; side: 1 | -1; x: SharedValue<number>; armed: SharedValue<number> }) {
  const p = usePalette();
  const layerStyle = useAnimatedStyle(() => ({ opacity: side === 1 ? (x.get() > 0 ? 1 : 0) : x.get() < 0 ? 1 : 0 }));
  const iconStyle = useAnimatedStyle(() => {
    const on = armed.get() === side;
    return {
      transform: [{ scale: withTiming(on ? 1.18 : 0.92, { duration: 150, easing: motion.easeOut }) }],
      opacity: withTiming(on ? 1 : 0.75, { duration: 150 }),
    };
  });
  return (
    <Animated.View
      style={[StyleSheet.absoluteFill, styles.layer, { backgroundColor: spec.color }, side === 1 ? styles.left : styles.right, layerStyle]}
      importantForAccessibility="no-hide-descendants"
      accessibilityElementsHidden
    >
      <Animated.View style={[styles.actionContent, iconStyle]}>
        <Icon name={spec.icon} size={24} color={p.onColor} weight="semibold" fixed />
        <Text variant="caption1" weight="600" style={{ color: p.onColor }} maxFontSizeMultiplier={1.3}>
          {spec.label}
        </Text>
      </Animated.View>
    </Animated.View>
  );
}

const styles = StyleSheet.create({
  container: { overflow: "hidden" },
  layer: { flexDirection: "row", alignItems: "center" },
  left: { justifyContent: "flex-start", paddingLeft: 24 },
  right: { justifyContent: "flex-end", paddingRight: 24 },
  actionContent: { alignItems: "center", gap: 3, minWidth: 64 },
});
