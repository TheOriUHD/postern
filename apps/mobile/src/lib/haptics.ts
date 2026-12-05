import * as Haptics from "expo-haptics";
import { Platform } from "react-native";

/**
 * One haptic per user action, fired in the same frame as the visual change.
 * Never the only feedback: every call site also changes something on screen.
 */
const ignore = () => undefined;

export const haptic = {
  /** A value ticked past a step: segmented control, picker, multi-select toggle. */
  selection: () => void Haptics.selectionAsync().catch(ignore),
  /** A swipe passed its commit threshold, a sheet detent caught. */
  light: () => void Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Light).catch(ignore),
  /** A destructive action fired (trash, delete). */
  medium: () => void Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Medium).catch(ignore),
  success: () => void Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success).catch(ignore),
  warning: () => void Haptics.notificationAsync(Haptics.NotificationFeedbackType.Warning).catch(ignore),
  error: () => void Haptics.notificationAsync(Haptics.NotificationFeedbackType.Error).catch(ignore),
  /** Long-press to enter selection mode. */
  longPress: () =>
    void (Platform.OS === "android"
      ? Haptics.performAndroidHapticsAsync(Haptics.AndroidHaptics.Long_Press).catch(ignore)
      : Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Medium).catch(ignore)),
};
