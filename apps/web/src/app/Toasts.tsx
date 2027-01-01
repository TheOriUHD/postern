import { useEffect, useState } from "react";
import { Toaster, useSonner } from "sonner";

/** What a toast must never lie on: the composer's Send, the reply buttons, a dialog's buttons. */
const KEEP_CLEAR = ".composer-foot, .composer .format-bar, .reply-bar, .dialog-footer";
const REST = 20;
const GAP = 8;
/** As wide as .toast, plus a little. */
const WIDTH = 372;

export interface Box {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

/**
 * How far above the window's lower edge the toasts start so that they cover none of `controls`.
 * A control higher up than half the window is left alone: the toasts stay below it.
 */
export function toastOffset(controls: readonly Box[], width: number, height: number): number {
  const half = Math.min(WIDTH, width) / 2;
  const left = width / 2 - half;
  const right = width / 2 + half;
  const near = controls.filter((r) => r.bottom > r.top && r.right > left && r.left < right && r.bottom > height - 160 && r.top < height && r.top > height / 2);
  let offset = REST;
  // Lowest first: clearing one may put the toasts onto the next one up.
  for (const r of near.sort((a, b) => b.bottom - a.bottom)) if (r.bottom > height - offset - 60) offset = Math.max(offset, Math.ceil(height - r.top + GAP));
  return offset;
}

/** The app's toasts, lifted over whatever controls are at the bottom of the window. */
export function AppToaster() {
  const { toasts } = useSonner();
  const showing = toasts.length > 0;
  const [offset, setOffset] = useState(REST);
  useEffect(() => {
    if (!showing) return;
    const measure = () => setOffset(toastOffset([...document.querySelectorAll(KEEP_CLEAR)].map((el) => el.getBoundingClientRect()), window.innerWidth, window.innerHeight));
    measure();
    // The composer opens, grows and closes under a toast that is already there.
    const timer = setInterval(measure, 200);
    return () => clearInterval(timer);
  }, [showing]);
  return <Toaster position="bottom-center" gap={8} offset={{ bottom: offset }} mobileOffset={{ bottom: offset }} visibleToasts={4} style={{ zIndex: "var(--z-toast)" }} toastOptions={{ unstyled: true, classNames: { toast: "toast" } }} />;
}
