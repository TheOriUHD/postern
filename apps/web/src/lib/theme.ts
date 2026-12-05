import type { AccountSettings } from "@postern/protocol";
import { useEffect, useSyncExternalStore } from "react";

const mq = typeof window !== "undefined" ? window.matchMedia("(prefers-color-scheme: dark)") : null;

function subscribeScheme(cb: () => void) {
  mq?.addEventListener("change", cb);
  return () => mq?.removeEventListener("change", cb);
}

export function useSystemDark(): boolean {
  return useSyncExternalStore(subscribeScheme, () => !!mq?.matches, () => false);
}

export function resolveTheme(theme: AccountSettings["theme"], systemDark: boolean): "light" | "dark" {
  return theme === "system" ? (systemDark ? "dark" : "light") : theme;
}

/** Readable text colour on an accent background. */
function inkFor(hex: string): string {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex.trim());
  if (!m) return "#fff";
  const n = parseInt(m[1]!, 16);
  const [r, g, b] = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((c) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  const L = 0.2126 * r + 0.7152 * g + 0.0722 * b;
  return L > 0.45 ? "#17181c" : "#ffffff";
}

const APPEARANCE_KEY = "mc-appearance";

/**
 * Remember the look for the next start. `public/theme-boot.js` reads this before the first
 * paint, so the app opens in the chosen theme, accent and density instead of flashing the
 * system's.
 */
export function saveAppearance(s: Pick<AccountSettings, "theme" | "accent" | "density">): void {
  try {
    localStorage.setItem(APPEARANCE_KEY, JSON.stringify({ theme: s.theme, accent: s.accent, accentInk: inkFor(s.accent), density: s.density }));
  } catch {
    /* private mode */
  }
}

/**
 * Apply theme, accent and density to <html>. While `ready` is false (settings not loaded yet)
 * nothing is touched, so the look set before first paint stays instead of flipping to defaults.
 */
export function useApplyAppearance(s: Pick<AccountSettings, "theme" | "accent" | "density">, ready = true): "light" | "dark" {
  const systemDark = useSystemDark();
  const resolved = resolveTheme(s.theme, systemDark);
  useEffect(() => {
    if (!ready) return;
    const root = document.documentElement;
    root.dataset.theme = resolved;
    root.dataset.density = s.density;
    root.style.setProperty("--accent", s.accent);
    root.style.setProperty("--accent-ink", inkFor(s.accent));
    root.style.removeProperty("background-color");
    root.style.removeProperty("color-scheme");
    // The browser's and the installed app's title bar take the canvas colour of the theme now on screen.
    const canvas = getComputedStyle(root).getPropertyValue("--canvas").trim();
    document.querySelector('meta[name="theme-color"]')?.setAttribute("content", canvas || (resolved === "dark" ? "#0e0f12" : "#eaebee"));
    saveAppearance(s);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready, resolved, s.theme, s.accent, s.density]);
  // The desktop app's window frame and its own screens (starting, connect) follow the choice.
  useEffect(() => {
    if (!ready) return;
    const bridge = typeof window !== "undefined" ? window.mailclientDesktop : undefined;
    if (typeof bridge?.setTheme === "function") bridge.setTheme(s.theme);
  }, [ready, s.theme]);
  return resolved;
}

export function useResolvedTheme(): "light" | "dark" {
  return useSyncExternalStore(
    (cb) => {
      const obs = new MutationObserver(cb);
      obs.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
      return () => obs.disconnect();
    },
    () => (document.documentElement.dataset.theme === "dark" ? "dark" : "light"),
  );
}
