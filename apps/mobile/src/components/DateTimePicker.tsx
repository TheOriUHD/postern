import { memo, useMemo, useRef, useState } from "react";
import { Pressable, StyleSheet, View, type AccessibilityActionEvent } from "react-native";
import Animated, { useAnimatedScrollHandler, useSharedValue } from "react-native-reanimated";
import { scheduleOnRN } from "react-native-worklets";

import { dateLocale } from "@/lib/dates";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";

import { Icon } from "./Icon";
import { Text } from "./ui";

/**
 * Date and time picker built from the app's own parts: a month calendar and
 * scroll wheels for the time. The project ships no native date-picker module
 * (and none may be added), so this follows the system picker's layout and
 * behaviour instead: tap a day, spin the wheels, each step ticks.
 *
 * The wheels are native scroll views snapping to rows; which row is in the
 * middle is worked out on the UI thread, so the tick lands in the frame the row
 * changes.
 */

const ROW = 40;
const MINUTE_STEP = 5;

// Regions whose week starts on Sunday; everywhere else it starts on Monday.
const SUNDAY_FIRST = new Set(["US", "CA", "MX", "BR", "JP", "KR", "TW", "HK", "IL", "IN", "PH", "ZA", "AU", "CO", "PE", "VE", "SA", "TH", "ID", "PK", "EG"]);

function weekStartsOn(): 0 | 1 {
  try {
    const locale = dateLocale() ?? new Intl.DateTimeFormat().resolvedOptions().locale;
    const region = locale.split(/[-_]/).find((p) => /^[A-Z]{2}$/.test(p));
    return region && SUNDAY_FIRST.has(region) ? 0 : 1;
  } catch {
    return 1;
  }
}

interface Formats {
  month: Intl.DateTimeFormat;
  weekday: Intl.DateTimeFormat;
  day: Intl.DateTimeFormat;
  start: 0 | 1;
}
let formats: Formats | null = null;
function getFormats(): Formats {
  if (!formats) {
    const locale = dateLocale();
    formats = {
      month: new Intl.DateTimeFormat(locale, { month: "long", year: "numeric" }),
      weekday: new Intl.DateTimeFormat(locale, { weekday: "narrow" }),
      day: new Intl.DateTimeFormat(locale, { weekday: "long", month: "long", day: "numeric" }),
      start: weekStartsOn(),
    };
  }
  return formats;
}

const pad = (n: number) => String(n).padStart(2, "0");
const HOURS_24 = Array.from({ length: 24 }, (_, i) => pad(i));
const HOURS_12 = ["12", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"];
const MINUTES = Array.from({ length: 60 / MINUTE_STEP }, (_, i) => pad(i * MINUTE_STEP));
const MERIDIEM = ["AM", "PM"];

/** The next time on the picker's minute grid. */
export function roundToPickerStep(d: Date): Date {
  const x = new Date(d);
  x.setSeconds(0, 0);
  const rest = x.getMinutes() % MINUTE_STEP;
  if (rest) x.setMinutes(x.getMinutes() + (MINUTE_STEP - rest));
  return x;
}

export function DateTimePicker({
  value,
  onChange,
  minimumDate,
  hour12,
}: {
  value: Date;
  onChange: (update: (prev: Date) => Date) => void;
  /** Days before this one cannot be chosen. */
  minimumDate: Date;
  hour12: boolean;
}) {
  const p = usePalette();
  const [view, setView] = useState(() => ({ year: value.getFullYear(), month: value.getMonth() }));

  // Updates are functions of the previous value: two wheels can tick in the same frame, and
  // neither may work from a date the other has already changed.
  const selectDay = (year: number, month: number, day: number) => {
    haptic.selection();
    onChange((prev) => {
      const next = new Date(prev);
      next.setFullYear(year, month, day);
      return next;
    });
  };
  const setHour = (index: number) => {
    onChange((prev) => {
      const next = new Date(prev);
      next.setHours(hour12 ? (index % 12) + (prev.getHours() >= 12 ? 12 : 0) : index);
      return next;
    });
  };
  const setMinute = (index: number) => {
    onChange((prev) => {
      const next = new Date(prev);
      next.setMinutes(index * MINUTE_STEP);
      return next;
    });
  };
  const setMeridiem = (index: number) => {
    onChange((prev) => {
      const next = new Date(prev);
      next.setHours((prev.getHours() % 12) + (index === 1 ? 12 : 0));
      return next;
    });
  };
  const move = (delta: number) => {
    haptic.selection();
    setView((v) => {
      const d = new Date(v.year, v.month + delta, 1);
      return { year: d.getFullYear(), month: d.getMonth() };
    });
  };

  return (
    <View style={styles.wrap}>
      <MonthGrid
        year={view.year}
        month={view.month}
        selectedYear={value.getFullYear()}
        selectedMonth={value.getMonth()}
        selectedDay={value.getDate()}
        minYear={minimumDate.getFullYear()}
        minMonth={minimumDate.getMonth()}
        minDay={minimumDate.getDate()}
        onSelect={selectDay}
        onMove={move}
      />
      <View style={[styles.timeRow, { backgroundColor: p.surface }]}>
        <Text variant="body" style={styles.timeLabel}>
          {t("Time")}
        </Text>
        <View style={styles.wheels}>
          <View pointerEvents="none" style={[styles.band, { backgroundColor: p.fill }]} />
          <Wheel items={hour12 ? HOURS_12 : HOURS_24} index={hour12 ? value.getHours() % 12 : value.getHours()} onIndex={setHour} label={t("Hour")} width={56} />
          <Text variant="title3" style={styles.colon} accessibilityElementsHidden importantForAccessibility="no">
            :
          </Text>
          <Wheel items={MINUTES} index={Math.min(MINUTES.length - 1, Math.floor(value.getMinutes() / MINUTE_STEP))} onIndex={setMinute} label={t("Minute")} width={56} />
          {hour12 ? <Wheel items={MERIDIEM} index={value.getHours() >= 12 ? 1 : 0} onIndex={setMeridiem} label={t("AM or PM")} width={60} /> : null}
        </View>
      </View>
    </View>
  );
}

const MonthGrid = memo(function MonthGrid({
  year,
  month,
  selectedYear,
  selectedMonth,
  selectedDay,
  minYear,
  minMonth,
  minDay,
  onSelect,
  onMove,
}: {
  year: number;
  month: number;
  selectedYear: number;
  selectedMonth: number;
  selectedDay: number;
  minYear: number;
  minMonth: number;
  minDay: number;
  onSelect: (year: number, month: number, day: number) => void;
  onMove: (delta: number) => void;
}) {
  const p = usePalette();
  const f = getFormats();
  const grid = useMemo(() => {
    const first = new Date(year, month, 1);
    const offset = (first.getDay() - f.start + 7) % 7;
    const days = new Date(year, month + 1, 0).getDate();
    const cells: (number | null)[] = [];
    for (let i = 0; i < 42; i++) {
      const day = i - offset + 1;
      cells.push(day >= 1 && day <= days ? day : null);
    }
    const weeks: (number | null)[][] = [];
    for (let i = 0; i < 42; i += 7) weeks.push(cells.slice(i, i + 7));
    // 2023-01-01 was a Sunday.
    const names = Array.from({ length: 7 }, (_, i) => f.weekday.format(new Date(2023, 0, 1 + f.start + i)));
    return { weeks, names, title: f.month.format(first) };
  }, [year, month, f]);

  const atMinMonth = year < minYear || (year === minYear && month <= minMonth);
  const now = new Date();
  const today = now.getFullYear() === year && now.getMonth() === month ? now.getDate() : -1;

  return (
    <View style={[styles.calendar, { backgroundColor: p.surface }]}>
      <View style={styles.monthRow}>
        <Text variant="headline" style={styles.monthTitle} accessibilityRole="header">
          {grid.title}
        </Text>
        <Pressable
          onPress={() => onMove(-1)}
          disabled={atMinMonth}
          accessibilityRole="button"
          accessibilityLabel={t("Previous month")}
          accessibilityState={{ disabled: atMinMonth }}
          style={({ pressed }) => [styles.monthButton, (pressed || atMinMonth) && { opacity: atMinMonth ? 0.3 : 0.5 }]}
        >
          <View style={styles.flip}>
            <Icon name="chevronRight" size={17} color={p.accent} weight="semibold" />
          </View>
        </Pressable>
        <Pressable
          onPress={() => onMove(1)}
          accessibilityRole="button"
          accessibilityLabel={t("Next month")}
          style={({ pressed }) => [styles.monthButton, pressed && { opacity: 0.5 }]}
        >
          <Icon name="chevronRight" size={17} color={p.accent} weight="semibold" />
        </Pressable>
      </View>
      <View style={styles.week} accessibilityElementsHidden importantForAccessibility="no-hide-descendants">
        {grid.names.map((n, i) => (
          <Text key={i} variant="caption1" tone="secondary" weight="600" style={styles.weekday} maxFontSizeMultiplier={1.3}>
            {n}
          </Text>
        ))}
      </View>
      {grid.weeks.map((week, w) => (
        <View key={w} style={styles.week}>
          {week.map((day, i) => {
            if (day === null) return <View key={i} style={styles.cell} />;
            const before = year < minYear || (year === minYear && (month < minMonth || (month === minMonth && day < minDay)));
            const selected = year === selectedYear && month === selectedMonth && day === selectedDay;
            return (
              <Pressable
                key={i}
                onPress={() => onSelect(year, month, day)}
                disabled={before}
                accessibilityRole="button"
                accessibilityLabel={f.day.format(new Date(year, month, day))}
                accessibilityState={{ selected, disabled: before }}
                style={styles.cell}
              >
                <View style={[styles.day, selected && { backgroundColor: p.accent }]}>
                  <Text
                    variant="body"
                    weight={selected || day === today ? "600" : "400"}
                    style={{ color: selected ? p.accentText : before ? p.textTertiary : day === today ? p.accent : p.text }}
                    maxFontSizeMultiplier={1.3}
                  >
                    {day}
                  </Text>
                </View>
              </Pressable>
            );
          })}
        </View>
      ))}
    </View>
  );
});

const Wheel = memo(function Wheel({
  items,
  index,
  onIndex,
  label,
  width,
}: {
  items: string[];
  index: number;
  onIndex: (index: number) => void;
  label: string;
  width: number;
}) {
  const p = usePalette();
  const list = useRef<Animated.ScrollView>(null);
  const count = items.length;
  const live = useSharedValue(index);
  // Where the wheel starts; later changes come from the wheel itself.
  const [initialOffset] = useState(() => ({ x: 0, y: index * ROW }));

  const tick = (i: number) => {
    haptic.selection();
    onIndex(i);
  };

  const onScroll = useAnimatedScrollHandler({
    onScroll: (e) => {
      const i = Math.min(count - 1, Math.max(0, Math.round(e.contentOffset.y / ROW)));
      if (i !== live.get()) {
        live.set(i);
        scheduleOnRN(tick, i);
      }
    },
  });

  const go = (i: number) => {
    if (i < 0 || i >= count) return;
    list.current?.scrollTo({ y: i * ROW, animated: true });
  };

  const onAccessibilityAction = (e: AccessibilityActionEvent) => {
    if (e.nativeEvent.actionName === "increment") go(index + 1);
    else if (e.nativeEvent.actionName === "decrement") go(index - 1);
  };

  return (
    <View
      style={[styles.wheel, { width }]}
      accessible
      accessibilityRole="adjustable"
      accessibilityLabel={label}
      accessibilityValue={{ text: items[index] ?? "" }}
      accessibilityActions={WHEEL_ACTIONS}
      onAccessibilityAction={onAccessibilityAction}
    >
      <Animated.ScrollView
        ref={list}
        onScroll={onScroll}
        scrollEventThrottle={16}
        contentOffset={initialOffset}
        snapToInterval={ROW}
        decelerationRate="fast"
        showsVerticalScrollIndicator={false}
        nestedScrollEnabled
        scrollsToTop={false}
        contentContainerStyle={styles.wheelContent}
      >
        {items.map((label2, i) => (
          <Pressable key={label2} onPress={() => go(i)} style={styles.wheelRow} accessible={false}>
            <Text
              variant="title3"
              weight={i === index ? "600" : "400"}
              style={[styles.wheelText, { color: i === index ? p.text : p.textTertiary }]}
              maxFontSizeMultiplier={1.2}
            >
              {label2}
            </Text>
          </Pressable>
        ))}
      </Animated.ScrollView>
    </View>
  );
});

const WHEEL_ACTIONS = [
  { name: "increment", label: t("Next") },
  { name: "decrement", label: t("Previous") },
] as const;

const styles = StyleSheet.create({
  wrap: { gap: space.md },
  calendar: { borderRadius: radius.xl, paddingHorizontal: space.sm, paddingTop: space.xs, paddingBottom: space.sm },
  monthRow: { flexDirection: "row", alignItems: "center", minHeight: MIN_TOUCH },
  monthTitle: { flex: 1, paddingLeft: space.sm },
  monthButton: { width: MIN_TOUCH, height: MIN_TOUCH, alignItems: "center", justifyContent: "center" },
  flip: { transform: [{ scaleX: -1 }] },
  week: { flexDirection: "row" },
  weekday: { flex: 1, textAlign: "center", paddingVertical: 4 },
  cell: { flex: 1, height: MIN_TOUCH, alignItems: "center", justifyContent: "center" },
  day: { width: 38, height: 38, borderRadius: 19, alignItems: "center", justifyContent: "center" },
  timeRow: { flexDirection: "row", alignItems: "center", borderRadius: radius.xl, paddingLeft: space.lg, paddingRight: space.sm },
  timeLabel: { flex: 1 },
  wheels: { flexDirection: "row", alignItems: "center", height: ROW * 3 },
  band: { position: "absolute", left: 0, right: 0, top: ROW, height: ROW, borderRadius: radius.md },
  colon: { width: 10, textAlign: "center" },
  wheel: { height: ROW * 3 },
  wheelContent: { paddingVertical: ROW },
  wheelRow: { height: ROW, alignItems: "center", justifyContent: "center" },
  wheelText: { fontVariant: ["tabular-nums"] },
});
