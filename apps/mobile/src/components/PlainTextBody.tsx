import { memo, useMemo } from "react";
import { Platform, StyleSheet, Text as RNText, TextInput } from "react-native";

import { usePalette } from "@/theme/ThemeProvider";
import { type } from "@/theme/typography";

const DETECT: ("link" | "phoneNumber" | "address" | "calendarEvent")[] = ["link", "phoneNumber", "address", "calendarEvent"];
const LINKS = /(https?:\/\/[^\s<>"']*[^\s<>"'.,;:!?)\]]|[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,})/gi;

/**
 * A plain-text message drawn with a native text view instead of a web view:
 * nothing to boot, no height to measure, the app's colours and text size, and
 * the text can be selected.
 *
 * iOS uses a read-only text view (UITextView): range selection plus the
 * system's data detectors, so links, phone numbers, addresses and dates can be
 * tapped and long-pressed like in Mail. Android's selectable text supports
 * ranges too; links are made tappable here.
 */
export const PlainTextBody = memo(function PlainTextBody({ text, onOpenLink }: { text: string; onOpenLink: (url: string) => void }) {
  const p = usePalette();
  if (Platform.OS === "ios") {
    return (
      <TextInput
        value={text}
        editable={false}
        multiline
        scrollEnabled={false}
        dataDetectorTypes={DETECT}
        selectionColor={p.accent}
        style={[type.body, styles.text, { color: p.text }]}
      />
    );
  }
  return <LinkedText text={text} onOpenLink={onOpenLink} />;
});

function LinkedText({ text, onOpenLink }: { text: string; onOpenLink: (url: string) => void }) {
  const p = usePalette();
  const parts = useMemo(() => text.split(LINKS), [text]);
  return (
    <RNText selectable style={[type.body, styles.text, { color: p.text }]}>
      {parts.map((part, i) => {
        // `split` with one capture group puts the matches at the odd positions.
        if (i % 2 === 0) return part;
        const url = part.includes("://") ? part : `mailto:${part}`;
        return (
          <RNText key={i} style={{ color: p.accent }} onPress={() => onOpenLink(url)} accessibilityRole="link">
            {part}
          </RNText>
        );
      })}
    </RNText>
  );
}

const styles = StyleSheet.create({
  text: { padding: 0, paddingTop: 0, paddingBottom: 0 },
});
