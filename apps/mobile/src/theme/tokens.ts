import { Platform } from "react-native";
import { Easing, cubicBezier } from "react-native-reanimated";

/**
 * Spacing, radius and motion tokens. New code uses these instead of literals so
 * neighbouring screens line up; existing literals move over as files are touched.
 */
export const space = {
  xs: 4,
  sm: 8,
  md: 12,
  /** Horizontal page padding for lists, grouped sections and forms. */
  lg: 16,
  xl: 20,
  xxl: 24,
} as const;

export const radius = {
  /** Icon tiles. */
  sm: 8,
  /** Text fields, small boxes. */
  md: 12,
  /** Buttons, banners, the snackbar. */
  lg: 14,
  /** Cards. */
  xl: 20,
  /** Grouped sections (iOS 26 uses large, concentric corners). */
  group: Platform.OS === "ios" ? 26 : 20,
  pill: 999,
} as const;

/** Smallest comfortable touch target (Apple HIG). */
export const MIN_TOUCH = 44;

/** One ease-out curve for everything that enters, leaves or settles. */
const EASE_OUT_POINTS = [0.23, 1, 0.32, 1] as const;

export const motion = {
  /** For Reanimated layout animations and `withTiming`. */
  easeOut: Easing.bezier(...EASE_OUT_POINTS),
  /** For Reanimated CSS transitions (`transitionTimingFunction`). */
  easeOutCss: cubicBezier(...EASE_OUT_POINTS),
  /** Press feedback. */
  press: 120,
  /** Leaving the screen. */
  exit: 180,
  /** Entering the screen, moving within it. */
  enter: 240,
} as const;
