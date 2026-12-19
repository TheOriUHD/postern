import { Text as RNText, type StyleProp, type TextStyle } from "react-native";

import { usePalette } from "@/theme/ThemeProvider";
import { type, type TypeName } from "@/theme/typography";

/** The yellow of the "+": brighter on dark backgrounds, darker on light ones (WCAG AA for large text). */
export const PLUS_YELLOW = { dark: "#F5C518", light: "#B38600" } as const;

/**
 * "Postern+": the word in the app's title font and weight, the "+" in yellow, no space.
 * `variant` sets the size (a type ramp style), `fontSize` overrides it. `on` picks the yellow
 * for the background the wordmark sits on when that isn't the page (an inverted button).
 */
export function PlusWordmark({
  variant = "headline",
  fontSize,
  color,
  on,
  style,
  maxFontSizeMultiplier,
}: {
  variant?: TypeName;
  fontSize?: number;
  color?: string;
  on?: "light" | "dark";
  style?: StyleProp<TextStyle>;
  maxFontSizeMultiplier?: number;
}) {
  const p = usePalette();
  const background = on ?? p.scheme;
  const base = type[variant];
  const size = fontSize ? { fontSize, lineHeight: Math.round(fontSize * 1.2) } : null;
  return (
    <RNText
      accessibilityLabel="Postern+"
      accessibilityRole="text"
      maxFontSizeMultiplier={maxFontSizeMultiplier}
      style={[base, { fontWeight: "700", color: color ?? p.text }, size, style]}
    >
      Postern
      <RNText style={{ color: PLUS_YELLOW[background] }}>+</RNText>
    </RNText>
  );
}
