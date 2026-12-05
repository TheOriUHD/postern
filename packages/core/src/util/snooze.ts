import { addDays } from "./dates";

export interface SnoozePreset {
  id: "laterToday" | "thisEvening" | "tomorrow" | "thisWeekend" | "nextWeek" | "nextMonth";
  label: string;
  date: Date;
}

/** Hour used when a parsed date names a day but no time ("tomorrow", "next monday"). */
export const DEFAULT_SNOOZE_HOUR = 8;

function at(d: Date, hour: number, minute = 0): Date {
  const x = new Date(d);
  x.setHours(hour, minute, 0, 0);
  return x;
}

/** Snooze presets relative to `now`. Presets that would be in the past (or redundant) are omitted. */
export function snoozePresets(now: Date = new Date()): SnoozePreset[] {
  // Whoever shows presets is about to offer a text field too: get the parser ready meanwhile.
  void loadSnoozeParser();
  const out: SnoozePreset[] = [];
  const hour = now.getHours();
  const dow = now.getDay(); // 0 Sun … 6 Sat

  if (hour < 18) {
    const later = new Date(now.getTime() + 3 * 3600_000);
    later.setMinutes(0, 0, 0);
    if (later.getHours() >= hour + 2 && later.getDate() === now.getDate()) {
      out.push({ id: "laterToday", label: "Later today", date: later });
    }
  }
  if (hour < 17) out.push({ id: "thisEvening", label: "This evening", date: at(now, 18) });
  out.push({ id: "tomorrow", label: "Tomorrow", date: at(addDays(now, 1), DEFAULT_SNOOZE_HOUR) });
  if (dow >= 1 && dow <= 4) {
    out.push({ id: "thisWeekend", label: "This weekend", date: at(addDays(now, 6 - dow), 9) });
  }
  // Next Monday that is at least two days away, so "Next week" never equals "Tomorrow" (e.g. on Sundays).
  let daysToMonday = ((8 - dow) % 7) || 7;
  if (daysToMonday < 2) daysToMonday += 7;
  out.push({ id: "nextWeek", label: "Next week", date: at(addDays(now, daysToMonday), DEFAULT_SNOOZE_HOUR) });
  const nextMonth = new Date(now);
  nextMonth.setMonth(nextMonth.getMonth() + 1);
  out.push({ id: "nextMonth", label: "In a month", date: at(nextMonth, DEFAULT_SNOOZE_HOUR) });
  return out;
}

// ─────────────────────────────── natural-language parsing ──

type Chrono = typeof import("chrono-node");
let chrono: Chrono | null = null;
let loading: Promise<void> | null = null;

/**
 * Load the full natural-language date parser (chrono-node). It is a large module, so it is not
 * part of the start-up bundle: it is fetched the first time presets are shown or a text is
 * parsed. Until it has arrived `parseSnooze` understands the common phrases by itself.
 * Resolves when the full parser is in use (or could not be loaded; then it is retried later).
 */
export function loadSnoozeParser(): Promise<void> {
  if (chrono) return Promise.resolve();
  loading ??= import("chrono-node").then(
    (m) => {
      chrono = m;
    },
    () => {
      loading = null;
    },
  );
  return loading;
}

/** True once the full parser is loaded. */
export function snoozeParserReady(): boolean {
  return chrono !== null;
}

interface Parsed {
  date: Date;
  /** The text named a time of day. */
  hour: boolean;
  second: boolean;
}

const WEEKDAYS = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];
const MONTHS = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"];
const NUMBER_WORDS: Record<string, number> = { a: 1, an: 1, one: 1, two: 2, three: 3, four: 4, five: 5, six: 6, seven: 7, eight: 8, nine: 9, ten: 10 };

/**
 * The phrases people type most: "tomorrow 9am", "friday at 5pm", "next monday", "in 3 days",
 * "in 2 hours", "dec 24 3pm", "24 dec", "2026-12-24", "today 18:00", "9:30am".
 */
function parseBasic(text: string, now: Date): Parsed | null {
  let s = text.toLowerCase().replace(/[,.]/g, " ").replace(/\s+/g, " ").trim();

  const rel = /^(?:in|after)\s+(\d+|[a-z]+)\s*(min|mins|minute|minutes|h|hr|hrs|hour|hours|d|day|days|w|wk|week|weeks|month|months)$/.exec(s);
  if (rel) {
    const n = /^\d+$/.test(rel[1]!) ? Number(rel[1]) : NUMBER_WORDS[rel[1]!];
    if (!n) return null;
    const unit = rel[2]!;
    const date = new Date(now);
    if (unit.startsWith("min")) return { date: new Date(now.getTime() + n * 60_000), hour: true, second: false };
    if (unit.startsWith("h")) return { date: new Date(now.getTime() + n * 3600_000), hour: true, second: false };
    if (unit.startsWith("month")) date.setMonth(date.getMonth() + n);
    else date.setDate(date.getDate() + n * (unit.startsWith("w") ? 7 : 1));
    return { date, hour: false, second: false };
  }

  let hour: number | null = null;
  let minute = 0;
  const time = /(?:\bat\s+)?\b(\d{1,2})(?::(\d{2}))?\s*(am|pm)\b|(?:\bat\s+)?\b(\d{1,2}):(\d{2})\b|\b(noon|midnight)\b/.exec(s);
  if (time) {
    if (time[6]) hour = time[6] === "noon" ? 12 : 0;
    else if (time[3]) {
      hour = (Number(time[1]) % 12) + (time[3] === "pm" ? 12 : 0);
      minute = Number(time[2] ?? 0);
    } else {
      hour = Number(time[4]);
      minute = Number(time[5]);
    }
    if (hour > 23 || minute > 59) return null;
    s = (s.slice(0, time.index) + " " + s.slice(time.index + time[0].length)).trim();
  }
  s = s
    .replace(/\b(on|at|this|the)\b/g, " ")
    .replace(/\s+/g, " ")
    .trim();

  let date: Date | null = null;
  let m: RegExpExecArray | null;
  if (s === "") {
    if (hour === null) return null;
    date = new Date(now);
    if (at(date, hour, minute).getTime() <= now.getTime()) date = addDays(date, 1);
  } else if (s === "today") date = new Date(now);
  else if (s === "tonight") {
    date = new Date(now);
    hour ??= 20;
  } else if (s === "tomorrow" || s === "tmrw" || s === "tmr") date = addDays(now, 1);
  else if (s === "next week") date = addDays(now, 7);
  else if (s === "next month") {
    date = new Date(now);
    date.setMonth(date.getMonth() + 1);
  } else if ((m = /^(next\s+)?(sun|mon|tue|wed|thu|fri|sat)[a-z]*$/.exec(s))) {
    const dow = WEEKDAYS.indexOf(m[2]!);
    if (m[1]) {
      // "next friday": that weekday in the week after this one.
      const base = addDays(now, 7);
      date = addDays(base, dow - base.getDay());
    } else date = addDays(now, (dow - now.getDay() + 7) % 7 || 7);
  } else if ((m = /^(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\s+(\d{1,2})(?:st|nd|rd|th)?(?:\s+(\d{4}))?$/.exec(s)) || (m = /^(\d{1,2})(?:st|nd|rd|th)?\s+(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*(?:\s+(\d{4}))?$/.exec(s))) {
    const monthFirst = Number.isNaN(Number(m[1]));
    const month = MONTHS.indexOf((monthFirst ? m[1] : m[2])!);
    const day = Number(monthFirst ? m[2] : m[1]);
    const year = m[3] ? Number(m[3]) : now.getFullYear();
    date = new Date(year, month, day, now.getHours(), now.getMinutes());
    if (date.getMonth() !== month) return null;
    if (!m[3] && at(date, 23, 59).getTime() < now.getTime()) date.setFullYear(year + 1);
  } else if ((m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(s))) {
    date = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), now.getHours(), now.getMinutes());
    if (date.getMonth() !== Number(m[2]) - 1) return null;
  }
  if (!date) return null;
  if (hour !== null) date.setHours(hour, minute, 0, 0);
  return { date, hour: hour !== null, second: false };
}

/**
 * Parse natural-language snooze/remind times: "tomorrow 9am", "next monday",
 * "in 3 days", "friday at 5pm", "dec 24", "in 2 hours".
 * Day-only expressions default to 08:00. Returns null for unparseable or past input.
 * Synchronous: before the full parser has loaded (see `loadSnoozeParser`) the common phrases
 * are handled by a small built-in one.
 */
export function parseSnooze(text: string, now: Date = new Date()): Date | null {
  const input = text.trim();
  if (!input) return null;
  let parsed: Parsed | null;
  if (chrono) {
    const first = chrono.parse(input, { instant: now, timezone: undefined }, { forwardDate: true })[0];
    parsed = first ? { date: first.start.date(), hour: first.start.isCertain("hour"), second: first.start.isCertain("second") } : null;
  } else {
    void loadSnoozeParser();
    parsed = parseBasic(input, now);
  }
  if (!parsed) return null;
  const date = parsed.date;
  const relativeUnit = /\b(in|after)\s+\d+\s*(min|minute|minutes|hour|hours|hr|hrs|h)\b/i.test(input);
  if (!parsed.hour && !relativeUnit) {
    date.setHours(DEFAULT_SNOOZE_HOUR, 0, 0, 0);
    // "today" with no time and 08:00 already passed → later today is ambiguous; push to tomorrow morning.
    if (date.getTime() <= now.getTime()) date.setDate(date.getDate() + 1);
  }
  if (!parsed.second) date.setSeconds(0, 0);
  if (date.getTime() <= now.getTime()) return null;
  return date;
}

/** `parseSnooze` with the full parser, waiting for it to load first. */
export async function parseSnoozeAsync(text: string, now: Date = new Date()): Promise<Date | null> {
  await loadSnoozeParser();
  return parseSnooze(text, now);
}
