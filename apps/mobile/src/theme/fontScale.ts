import { useSyncExternalStore } from "react";
import { Dimensions, PixelRatio } from "react-native";

/**
 * The user's text size setting (Dynamic Type) as a factor, for things that are
 * not text but should grow with it: icons, avatars. One listener for the app.
 */
let scale = PixelRatio.getFontScale();
let watching = false;
const listeners = new Set<() => void>();

function subscribe(cb: () => void): () => void {
  if (!watching) {
    watching = true;
    // The value read at import may be stale by now (nothing was listening yet).
    scale = PixelRatio.getFontScale();
    Dimensions.addEventListener("change", ({ window }: { window: { fontScale?: number } }) => {
      if (!window.fontScale || window.fontScale === scale) return;
      scale = window.fontScale;
      for (const l of [...listeners]) l();
    });
  }
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}
const get = () => scale;

/** Icons grow with the text size up to this factor, so fixed slots around them still fit. */
export const ICON_MAX_SCALE = 1.3;

/** The text size factor, never below 1 and capped at `max`. */
export function useFontScale(max: number = ICON_MAX_SCALE): number {
  const s = useSyncExternalStore(subscribe, get, get);
  return Math.min(max, Math.max(1, s));
}
