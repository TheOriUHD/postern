import { Platform, type TextStyle } from "react-native";

/**
 * Text styles mirroring the iOS Dynamic Type ramp at the default size.
 * `allowFontScaling` stays on everywhere, so these scale with the user's text
 * size setting; layouts never hard-code heights derived from them.
 */
// No letterSpacing anywhere: the system font (San Francisco) applies its own size-specific tracking.
// Adding the old iOS tracking table on top tightens text twice and makes it look squished.
export const type = {
  largeTitle: { fontSize: 34, lineHeight: 41, fontWeight: "700" },
  title1: { fontSize: 28, lineHeight: 34, fontWeight: "700" },
  title2: { fontSize: 22, lineHeight: 28, fontWeight: "700" },
  title3: { fontSize: 20, lineHeight: 25, fontWeight: "600" },
  headline: { fontSize: 17, lineHeight: 22, fontWeight: "600" },
  body: { fontSize: 17, lineHeight: 22, fontWeight: "400" },
  callout: { fontSize: 16, lineHeight: 21, fontWeight: "400" },
  subhead: { fontSize: 15, lineHeight: 20, fontWeight: "400" },
  footnote: { fontSize: 13, lineHeight: 18, fontWeight: "400" },
  caption1: { fontSize: 12, lineHeight: 16, fontWeight: "400" },
  caption2: { fontSize: 11, lineHeight: 13, fontWeight: "400" },
} satisfies Record<string, TextStyle>;

export type TypeName = keyof typeof type;

export const mono = Platform.select({ ios: "Menlo", default: "monospace" });

/** Cap for chrome text (chips, badges) so it grows but never breaks layout. */
export const CHROME_MAX_SCALE = 1.6;
