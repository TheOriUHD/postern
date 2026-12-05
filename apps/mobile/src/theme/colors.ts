/**
 * Colour tokens. Values follow the iOS system palette so custom views sit
 * naturally next to native headers, sheets and lists; Android uses the same
 * tokens (the app has its own visual language rather than stock Material).
 */
export interface Palette {
  scheme: "light" | "dark";
  background: string; // screen background (plain lists)
  groupedBackground: string; // screen background behind grouped sections
  surface: string; // cards, grouped rows
  surfaceElevated: string; // sheets, snackbars, chips
  fill: string; // subtle filled controls, search fields
  text: string;
  textSecondary: string;
  textTertiary: string;
  separator: string;
  accent: string;
  accentText: string; // text on accent
  accentSoft: string; // tinted backgrounds (selection, chips)
  danger: string;
  warning: string;
  success: string;
  star: string;
  overlay: string;
  // Swipe action backgrounds.
  swipeArchive: string;
  swipeTrash: string;
  swipeRead: string;
  swipeFlag: string;
  swipeSnooze: string;
  // Tinted backgrounds for destructive / cautionary controls and banners.
  dangerSoft: string;
  warningSoft: string;
  /** Text and glyphs on a saturated colour (icon tiles, swatches, the camera view). */
  onColor: string;
  // Snackbar: a dark bar in both schemes, so it reads as "above" the page.
  snackBackground: string;
  snackText: string;
  snackAction: string;
  snackDanger: string;
  // Settings icon tiles (system-like, independent of the accent).
  tileBlue: string;
  tileGreen: string;
  tileRed: string;
  tilePurple: string;
  tileGray: string;
  tileGraphite: string;
}

export const DEFAULT_ACCENT = "#3B6CF6";

/**
 * `highContrast`: the system's "Increase Contrast" (iOS) / "High contrast text" (Android) is on.
 * Secondary and tertiary text and the hairlines get darker (lighter in dark mode).
 */
export function makePalette(scheme: "light" | "dark", accent: string = DEFAULT_ACCENT, highContrast = false): Palette {
  const base = basePalette(scheme, accent);
  if (!highContrast) return base;
  return scheme === "dark"
    ? { ...base, textSecondary: "#D1D1D6", textTertiary: "#AEAEB2", separator: "rgba(142,142,147,0.9)" }
    : { ...base, textSecondary: "#3F424B", textTertiary: "#5C5F69", separator: "rgba(60,60,67,0.45)" };
}

function basePalette(scheme: "light" | "dark", accent: string): Palette {
  const a = normalizeHex(accent) ?? DEFAULT_ACCENT;
  if (scheme === "dark") {
    return {
      scheme,
      background: "#000000",
      groupedBackground: "#000000",
      surface: "#1C1C1E",
      surfaceElevated: "#2C2C2E",
      fill: "rgba(118,118,128,0.24)",
      text: "#F5F5F7",
      textSecondary: "#A1A1AA",
      // Placeholders, chevrons and other decoration only: anything that carries meaning uses textSecondary.
      textTertiary: "#83838C",
      separator: "rgba(84,84,88,0.6)",
      accent: lighten(a, 0.18),
      accentText: "#FFFFFF",
      accentSoft: withAlpha(lighten(a, 0.18), 0.22),
      danger: "#FF453A",
      warning: "#FF9F0A",
      success: "#30D158",
      star: "#FFD60A",
      overlay: "rgba(0,0,0,0.5)",
      swipeArchive: "#30A46C",
      swipeTrash: "#E5484D",
      swipeRead: lighten(a, 0.1),
      swipeFlag: "#F5A524",
      swipeSnooze: "#8E4EC6",
      dangerSoft: "rgba(255,69,58,0.2)",
      warningSoft: "rgba(255,159,10,0.2)",
      onColor: "#FFFFFF",
      snackBackground: "#3A3A3C",
      snackText: "#FFFFFF",
      snackAction: lighten(a, 0.35),
      snackDanger: "#FF8A80",
      tileBlue: "#0A84FF",
      tileGreen: "#30A46C",
      tileRed: "#E5484D",
      tilePurple: "#8E4EC6",
      tileGray: "#8E8E93",
      tileGraphite: "#636366",
    };
  }
  return {
    scheme,
    background: "#FFFFFF",
    groupedBackground: "#F2F2F7",
    surface: "#FFFFFF",
    surfaceElevated: "#FFFFFF",
    fill: "rgba(118,118,128,0.12)",
    text: "#0B0B0F",
    textSecondary: "#6B6F7B",
    // Placeholders, chevrons and other decoration only: anything that carries meaning uses textSecondary.
    textTertiary: "#8A8D96",
    separator: "rgba(60,60,67,0.18)",
    accent: a,
    accentText: "#FFFFFF",
    accentSoft: withAlpha(a, 0.12),
    danger: "#E5484D",
    warning: "#E58A00",
    success: "#2F9E5B",
    star: "#F5B400",
    overlay: "rgba(0,0,0,0.3)",
    swipeArchive: "#30A46C",
    swipeTrash: "#E5484D",
    swipeRead: a,
    swipeFlag: "#F5A524",
    swipeSnooze: "#8E4EC6",
    dangerSoft: "rgba(229,72,77,0.13)",
    warningSoft: "rgba(229,138,0,0.14)",
    onColor: "#FFFFFF",
    snackBackground: "#1C1C1E",
    snackText: "#FFFFFF",
    snackAction: lighten(a, 0.45),
    snackDanger: "#FF8A80",
    tileBlue: "#0A84FF",
    tileGreen: "#30A46C",
    tileRed: "#E5484D",
    tilePurple: "#8E4EC6",
    tileGray: "#8E8E93",
    tileGraphite: "#636366",
  };
}

export function normalizeHex(hex: string | undefined): string | null {
  if (!hex) return null;
  const m = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(hex.trim());
  if (!m) return null;
  let h = m[1]!;
  if (h.length === 3) h = h.split("").map((c) => c + c).join("");
  return `#${h.toUpperCase()}`;
}

function toRgb(hex: string): [number, number, number] {
  const h = (normalizeHex(hex) ?? DEFAULT_ACCENT).slice(1);
  return [parseInt(h.slice(0, 2), 16), parseInt(h.slice(2, 4), 16), parseInt(h.slice(4, 6), 16)];
}

export function withAlpha(hex: string, alpha: number): string {
  const [r, g, b] = toRgb(hex);
  return `rgba(${r},${g},${b},${alpha})`;
}

export function lighten(hex: string, amount: number): string {
  const [r, g, b] = toRgb(hex);
  const mix = (c: number) => Math.round(c + (255 - c) * amount);
  return `#${[mix(r), mix(g), mix(b)].map((c) => c.toString(16).padStart(2, "0")).join("")}`.toUpperCase();
}

/** Relative luminance check used to pick readable text on coloured badges. */
export function isLight(hex: string): boolean {
  const [r, g, b] = toRgb(hex);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b > 160;
}
