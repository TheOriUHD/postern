import { addDays, loadSnoozeParser, parseSnooze, snoozePresets } from "@postern/core";
import { useEffect, useMemo, useState } from "react";
import { ActivityIndicator, Pressable, StyleSheet, View } from "react-native";

import { useDateFormat } from "@/data/dateFormat";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";
import { type } from "@/theme/typography";

import { DateTimePicker, roundToPickerStep } from "./DateTimePicker";
import { Icon, type IconName } from "./Icon";
import { SteadyTextInput } from "./SteadyTextInput";
import { Button, Text, TextButton } from "./ui";

export interface SchedulePreset {
  id: string;
  label: string;
  date: Date;
}

export type ScheduleKind = "snooze" | "send" | "remind";

// One glyph per kind of time, so the rows can be told apart at a glance.
const PRESET_ICONS: Record<string, IconName> = {
  laterToday: "snoozed",
  thisEvening: "moon",
  tomorrow: "sunrise",
  thisWeekend: "weekend",
  nextWeek: "calendar",
  nextMonth: "calendarClock",
  inAnHour: "snoozed",
  tomorrowMorning: "sunrise",
  tomorrowAfternoon: "sun",
  monday: "calendar",
  in3Days: "calendar",
  inAWeek: "calendarClock",
  in2Weeks: "calendarClock",
};

function at(d: Date, hours: number): Date {
  const x = new Date(d);
  x.setHours(hours, 0, 0, 0);
  return x;
}

/** Suggestions for "Send later". */
export function sendLaterPresets(now: Date): SchedulePreset[] {
  const daysToMonday = ((8 - now.getDay()) % 7) || 7;
  return [
    { id: "inAnHour", label: t("In an hour"), date: roundToPickerStep(new Date(now.getTime() + 3600_000)) },
    { id: "tomorrowMorning", label: t("Tomorrow morning"), date: at(addDays(now, 1), 8) },
    { id: "tomorrowAfternoon", label: t("Tomorrow afternoon"), date: at(addDays(now, 1), 13) },
    { id: "monday", label: t("Monday morning"), date: at(addDays(now, daysToMonday), 8) },
  ];
}

/** Suggestions for a follow-up ("remind me if nobody replies"). */
export function followUpPresets(now: Date): SchedulePreset[] {
  return [
    { id: "tomorrow", label: t("Tomorrow"), date: at(addDays(now, 1), 9) },
    { id: "in3Days", label: t("In 3 days"), date: at(addDays(now, 3), 9) },
    { id: "inAWeek", label: t("In a week"), date: at(addDays(now, 7), 9) },
    { id: "in2Weeks", label: t("In two weeks"), date: at(addDays(now, 14), 9) },
  ];
}

function confirmLabel(kind: ScheduleKind, when: string): string {
  if (kind === "snooze") return t("Snooze until {when}", { when });
  if (kind === "send") return t("Send {when}", { when });
  return t("Remind me {when}", { when });
}

/**
 * Picking a time for snooze, send later and follow-up reminders.
 *
 * Suggestions first; "Pick date and time" opens a calendar with time wheels; the
 * text field is a shortcut for people who like to type ("fri 3pm", "in 2 hours").
 * The field sits at the top with its result right below, so both stay above the
 * keyboard in a half-height sheet.
 */
export function SchedulePicker({
  onPick,
  kind = "snooze",
  presets: given,
  busy = false,
  onCustom,
}: {
  onPick: (date: Date) => void;
  kind?: ScheduleKind;
  /** Suggestions to show instead of the snooze ones. */
  presets?: SchedulePreset[];
  /** The choice is being carried out: nothing else can be picked. */
  busy?: boolean;
  /** The calendar was opened (true) or closed. It needs more room than the suggestions. */
  onCustom?: (open: boolean) => void;
}) {
  const p = usePalette();
  const dates = useDateFormat();
  const [text, setText] = useState("");
  const [parserReady, setParserReady] = useState(false);
  const [mode, setMode] = useState<"suggestions" | "custom">("suggestions");
  const [opened] = useState(() => new Date());
  const [custom, setCustom] = useState(() => {
    const d = addDays(opened, 1);
    d.setHours(8, 0, 0, 0);
    return d;
  });
  const [chosen, setChosen] = useState<number | null>(null);
  // "Now" for what is shown; moves on while the sheet stays open.
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 20_000);
    return () => clearInterval(timer);
  }, []);

  useEffect(() => {
    let alive = true;
    // The full phrase parser loads on demand; a small built-in one answers until then.
    void loadSnoozeParser().then(
      () => {
        if (alive) setParserReady(true);
      },
      () => undefined,
    );
    return () => {
      alive = false;
    };
  }, []);

  const presets = useMemo(() => given ?? snoozePresets(opened), [given, opened]);
  const parsed = useMemo(() => {
    void parserReady; // parse again once the full parser is there
    return text.trim() ? parseSnooze(text, new Date(now)) : null;
  }, [text, parserReady, now]);
  // "13:00" in the user's format tells whether the clock is 12- or 24-hour.
  const hour12 = useMemo(() => !dates.time(new Date(2020, 0, 1, 13, 0)).includes("13"), [dates]);

  const pick = (d: Date) => {
    if (busy) return;
    if (d.getTime() <= Date.now()) {
      // The sheet was left open past this time: show the current state instead of picking the past.
      haptic.error();
      setNow(Date.now());
      return;
    }
    haptic.success();
    setChosen(d.getTime());
    onPick(d);
  };

  if (mode === "custom") {
    const inPast = custom.getTime() <= now;
    return (
      <View style={styles.wrap}>
        <View style={styles.backRow}>
          <TextButton
            title={t("Suggestions")}
            onPress={() => {
              setMode("suggestions");
              onCustom?.(false);
            }}
            disabled={busy}
          />
        </View>
        <DateTimePicker value={custom} onChange={setCustom} minimumDate={opened} hour12={hour12} />
        <Button
          title={confirmLabel(kind, dates.futureDate(custom))}
          onPress={() => pick(custom)}
          disabled={inPast}
          loading={busy}
          accessibilityHint={inPast ? t("Pick a time that is still ahead") : undefined}
        />
        {inPast ? (
          <Text variant="footnote" tone="secondary" style={styles.center} accessibilityLiveRegion="polite">
            {t("That time has passed. Pick a later one.")}
          </Text>
        ) : null}
      </View>
    );
  }

  return (
    <View style={styles.wrap}>
      <View style={[styles.inputRow, { backgroundColor: p.fill }]}>
        <Icon name="keyboard" size={18} color={p.textSecondary} />
        <SteadyTextInput
          value={text}
          onChangeText={setText}
          placeholder={t("Type a time, like “fri 3pm”")}
          placeholderTextColor={p.textTertiary}
          style={[type.body, styles.input, { color: p.text }]}
          returnKeyType="done"
          onSubmitEditing={() => parsed && pick(parsed)}
          editable={!busy}
          autoCorrect={false}
          autoCapitalize="none"
          clearButtonMode="while-editing"
          accessibilityLabel={t("Type a time")}
          selectionColor={p.accent}
        />
      </View>
      {text.trim() ? (
        <Pressable
          onPress={() => parsed && pick(parsed)}
          disabled={!parsed || busy}
          accessibilityRole="button"
          accessibilityLabel={parsed ? confirmLabel(kind, dates.futureDate(parsed)) : t("Time not recognized. Try “tomorrow 8am”, or pick a date below.")}
          accessibilityState={{ disabled: !parsed || busy }}
          style={({ pressed }) => [styles.parsed, { backgroundColor: parsed ? p.accentSoft : p.fill }, pressed && { opacity: 0.6 }]}
        >
          <Text variant="body" weight="600" tone={parsed ? "accent" : "secondary"} style={styles.center}>
            {parsed ? confirmLabel(kind, dates.futureDate(parsed)) : t("Try “tomorrow 8am” or “in 2 hours”, or pick a date below")}
          </Text>
        </Pressable>
      ) : null}
      {/* A plain list (icon, label, time on the right), like a system menu: no cards. */}
      <View>
        {presets.map((pr) => {
          const working = busy && chosen === pr.date.getTime();
          return (
            <Pressable
              key={pr.id}
              onPress={() => pick(pr.date)}
              disabled={busy}
              accessibilityRole="button"
              accessibilityLabel={t("{label}, {when}", { label: pr.label, when: dates.futureDate(pr.date) })}
              accessibilityState={{ disabled: busy, busy: working }}
              style={({ pressed }) => [styles.preset, { borderBottomColor: p.separator }, pressed && { backgroundColor: p.fill }, busy && !working && styles.dim]}
            >
              <View style={styles.presetIcon}>{working ? <ActivityIndicator color={p.accent} /> : <Icon name={PRESET_ICONS[pr.id] ?? "calendar"} size={20} color={p.accent} />}</View>
              <Text variant="body" numberOfLines={1} style={styles.flex}>
                {pr.label}
              </Text>
              <Text variant="subhead" tone="secondary" numberOfLines={1} style={styles.presetTime}>
                {dates.futureDate(pr.date)}
              </Text>
            </Pressable>
          );
        })}
      </View>
      <Pressable
        onPress={() => {
          haptic.selection();
          setCustom((c) => (c.getTime() > Date.now() ? c : roundToPickerStep(new Date(Date.now() + 3600_000))));
          setMode("custom");
          onCustom?.(true);
        }}
        disabled={busy}
        accessibilityRole="button"
        accessibilityLabel={t("Pick date and time")}
        style={({ pressed }) => [styles.customRow, pressed && { backgroundColor: p.fill }, busy && styles.dim]}
      >
        <View style={styles.presetIcon}>
          <Icon name="calendar" size={20} color={p.accent} />
        </View>
        <Text variant="body" style={styles.flex}>
          {t("Pick date and time")}
        </Text>
        <Icon name="chevronRight" size={14} color={p.textTertiary} weight="semibold" />
      </Pressable>
    </View>
  );
}

const styles = StyleSheet.create({
  wrap: { gap: space.md },
  flex: { flex: 1 },
  center: { textAlign: "center" },
  dim: { opacity: 0.5 },
  backRow: { flexDirection: "row", marginTop: -space.sm, marginLeft: -space.xs },
  inputRow: { flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.md, borderRadius: radius.md, minHeight: 46 },
  input: { flex: 1, paddingVertical: 10 },
  parsed: { paddingHorizontal: space.md, paddingVertical: 14, borderRadius: radius.md, minHeight: MIN_TOUCH, justifyContent: "center" },
  preset: { flexDirection: "row", alignItems: "center", gap: space.md, minHeight: 50, borderBottomWidth: StyleSheet.hairlineWidth },
  presetIcon: { width: 28, alignItems: "center" },
  presetTime: { maxWidth: "50%", textAlign: "right" },
  customRow: { flexDirection: "row", alignItems: "center", gap: space.md, minHeight: 50, marginTop: -space.md },
});
