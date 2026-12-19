import { addDays, startOfDay } from "./dates";

/**
 * Date headers of a list sorted by date ("Today", "Yesterday", "This week", "Last week",
 * "Earlier this month", then one per month for the past year, then one per year).
 */
export type DateBucket =
  | { kind: "today" | "yesterday" | "thisWeek" | "lastWeek" | "thisMonth"; key: string }
  | { kind: "month"; key: string; year: number; month: number }
  | { kind: "year"; key: string; year: number };

/** First day of the week a date is in; `weekStart` 0 = Sunday … 6 = Saturday. */
export function startOfWeek(d: Date, weekStart: number): Date {
  const day = startOfDay(d);
  const back = (day.getDay() - weekStart + 7) % 7;
  return addDays(day, -back);
}

/**
 * The header a date sorts under, seen from `now` (both local time). Future dates (a snoozed
 * conversation that came back early) count as today.
 */
export function dateBucket(date: Date, now: Date, weekStart = 1): DateBucket {
  const today = startOfDay(now);
  const t = date.getTime();
  if (t >= today.getTime()) return { kind: "today", key: "today" };
  const yesterday = addDays(today, -1);
  if (t >= yesterday.getTime()) return { kind: "yesterday", key: "yesterday" };
  const week = startOfWeek(now, weekStart);
  if (t >= week.getTime()) return { kind: "thisWeek", key: "thisWeek" };
  const lastWeek = addDays(week, -7);
  if (t >= lastWeek.getTime()) return { kind: "lastWeek", key: "lastWeek" };
  const month = new Date(now.getFullYear(), now.getMonth(), 1);
  if (t >= month.getTime()) return { kind: "thisMonth", key: "thisMonth" };
  const y = date.getFullYear();
  const m = date.getMonth();
  const monthsBack = (now.getFullYear() - y) * 12 + (now.getMonth() - m);
  if (monthsBack < 12) return { kind: "month", key: `m:${y}-${m}`, year: y, month: m };
  return { kind: "year", key: `y:${y}`, year: y };
}

/** The first day of the week in a locale (0 = Sunday … 6 = Saturday), from Intl when it knows. */
export function localeWeekStart(locale: string | undefined): number {
  try {
    const loc = new Intl.Locale(locale ?? Intl.DateTimeFormat().resolvedOptions().locale) as Intl.Locale & {
      getWeekInfo?: () => { firstDay: number };
      weekInfo?: { firstDay: number };
    };
    const info = loc.getWeekInfo?.() ?? loc.weekInfo;
    if (info?.firstDay) return info.firstDay % 7;
    const region = loc.maximize().region ?? "";
    // Without week data: Sunday where it is the custom, Monday elsewhere (ISO 8601).
    return ["US", "CA", "MX", "BR", "JP", "IL", "PH", "KR", "TW", "HK", "ZA", "AU", "IN", "SA"].includes(region) ? 0 : 1;
  } catch {
    return 1;
  }
}
