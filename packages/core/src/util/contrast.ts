/** Colour contrast (WCAG 2.x): which text colour stays readable on a given background. */

/** "#rgb", "#rrggbb" (or with alpha, ignored) → [r, g, b] 0–255; null for anything else. */
export function parseHexColor(color: string): [number, number, number] | null {
  const m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.exec(color.trim());
  if (!m) return null;
  let hex = m[1]!;
  if (hex.length <= 4) hex = [...hex.slice(0, 3)].map((c) => c + c).join("");
  return [parseInt(hex.slice(0, 2), 16), parseInt(hex.slice(2, 4), 16), parseInt(hex.slice(4, 6), 16)];
}

/** Relative luminance (WCAG): 0 black … 1 white. */
export function relativeLuminance([r, g, b]: [number, number, number]): number {
  const lin = (c: number) => {
    const s = c / 255;
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

/** Contrast ratio between two colours, 1 … 21. NaN when one can't be read. */
export function contrastRatio(a: string, b: string): number {
  const ca = parseHexColor(a);
  const cb = parseHexColor(b);
  if (!ca || !cb) return NaN;
  const la = relativeLuminance(ca);
  const lb = relativeLuminance(cb);
  const [hi, lo] = la > lb ? [la, lb] : [lb, la];
  return (hi + 0.05) / (lo + 0.05);
}

/**
 * Text colour for a background: a soft dark or white when it reaches `min` (WCAG AA, 4.5:1 by
 * default), else pure black or white, whichever contrasts more (one of them always reaches
 * 4.5:1). null when the background isn't a hex colour.
 */
export function readableTextColor(background: string, min = 4.5): string | null {
  if (!parseHexColor(background)) return null;
  const candidates = ["#1c1c1e", "#ffffff"];
  const best = candidates.map((c) => ({ c, r: contrastRatio(background, c) })).sort((x, y) => y.r - x.r)[0]!;
  if (best.r >= min) return best.c;
  return contrastRatio(background, "#000000") >= contrastRatio(background, "#ffffff") ? "#000000" : "#ffffff";
}
