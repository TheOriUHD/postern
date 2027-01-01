import type { AccountSettings } from "@postern/protocol";

export type TimeFormat = AccountSettings["timeFormat"];

export interface DateFormatOptions {
  timeFormat?: TimeFormat;
  locale?: string;
  now?: Date;
}

function hour12(tf: TimeFormat | undefined): boolean | undefined {
  if (tf === "12h") return true;
  if (tf === "24h") return false;
  return undefined;
}

type Unit = "second" | "minute" | "hour" | "day" | "month" | "year";
type RelativeFormatter = { format(value: number, unit: Unit): string };

// Constructing an Intl formatter is far more expensive than using one, and list rows format a
// date on every render: keep one per (locale, options).
const dateFormatters = new Map<string, Intl.DateTimeFormat>();
const relativeFormatters = new Map<string, RelativeFormatter>();

function dateFormatter(locale: string | undefined, options: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
  let key = locale ?? "";
  for (const k of Object.keys(options) as Array<keyof Intl.DateTimeFormatOptions>) {
    if (options[k] !== undefined) key += `|${k}=${String(options[k])}`;
  }
  let f = dateFormatters.get(key);
  if (!f) {
    f = new Intl.DateTimeFormat(locale, options);
    dateFormatters.set(key, f);
  }
  return f;
}

/**
 * Intl.RelativeTimeFormat with an English fallback for runtimes that lack it
 * (Hermes/React Native without a polyfill).
 */
function relativeFormatter(locale: string | undefined): RelativeFormatter {
  const key = locale ?? "";
  let f = relativeFormatters.get(key);
  if (!f) {
    f = makeRelativeFormatter(locale);
    relativeFormatters.set(key, f);
  }
  return f;
}

function makeRelativeFormatter(locale: string | undefined): RelativeFormatter {
  const RTF = (globalThis as { Intl?: { RelativeTimeFormat?: typeof Intl.RelativeTimeFormat } }).Intl?.RelativeTimeFormat;
  if (typeof RTF === "function") {
    try {
      return new RTF(locale, { numeric: "auto" });
    } catch {
      /* fall through */
    }
  }
  return {
    format(value: number, unit: Unit): string {
      if (unit === "day" && value === 0) return "today";
      if (unit === "day" && value === 1) return "tomorrow";
      if (unit === "day" && value === -1) return "yesterday";
      if (unit === "second" && value === 0) return "now";
      const n = Math.abs(value);
      const label = `${n} ${unit}${n === 1 ? "" : "s"}`;
      return value < 0 ? `${label} ago` : `in ${label}`;
    },
  };
}

function resolveLocale(locale?: string): string | undefined {
  if (!locale || locale === "system") return undefined;
  return locale;
}

export function startOfDay(d: Date): Date {
  const x = new Date(d);
  x.setHours(0, 0, 0, 0);
  return x;
}

export function addDays(d: Date, n: number): Date {
  const x = new Date(d);
  x.setDate(x.getDate() + n);
  return x;
}

export function daysBetween(a: Date, b: Date): number {
  return Math.round((startOfDay(b).getTime() - startOfDay(a).getTime()) / 86_400_000);
}

export function formatTime(date: Date | string, opts: DateFormatOptions = {}): string {
  const d = typeof date === "string" ? new Date(date) : date;
  return dateFormatter(resolveLocale(opts.locale), {
    hour: opts.timeFormat === "24h" ? "2-digit" : "numeric",
    minute: "2-digit",
    hour12: hour12(opts.timeFormat),
  }).format(d);
}

/**
 * Compact date for thread lists: time today, "Yesterday", weekday within a week,
 * "Mar 4" this year, "Mar 4, 2024" otherwise.
 */
export function formatListDate(date: Date | string, opts: DateFormatOptions = {}): string {
  const d = typeof date === "string" ? new Date(date) : date;
  if (Number.isNaN(d.getTime())) return "";
  const now = opts.now ?? new Date();
  const locale = resolveLocale(opts.locale);
  const diff = daysBetween(d, now);
  if (diff === 0) return formatTime(d, opts);
  if (diff === 1) return capitalize(relativeFormatter(locale).format(-1, "day"));
  if (diff > 1 && diff < 7) return dateFormatter(locale, { weekday: "short" }).format(d);
  if (d.getFullYear() === now.getFullYear()) {
    return dateFormatter(locale, { month: "short", day: "numeric" }).format(d);
  }
  return dateFormatter(locale, { month: "short", day: "numeric", year: "numeric" }).format(d);
}

/** Full timestamp for message headers: "Tue, Mar 4, 2026, 10:24". */
export function formatFullDate(date: Date | string, opts: DateFormatOptions = {}): string {
  const d = typeof date === "string" ? new Date(date) : date;
  const now = opts.now ?? new Date();
  return dateFormatter(resolveLocale(opts.locale), {
    weekday: "short",
    month: "short",
    day: "numeric",
    year: d.getFullYear() === now.getFullYear() ? undefined : "numeric",
    hour: "numeric",
    minute: "2-digit",
    hour12: hour12(opts.timeFormat),
  }).format(d);
}

/** Human date for future events like snoozes: "Today, 18:00", "Tomorrow, 08:00", "Sat, 09:00", "Mar 12, 08:00". */
export function formatFutureDate(date: Date | string, opts: DateFormatOptions = {}): string {
  const d = typeof date === "string" ? new Date(date) : date;
  const now = opts.now ?? new Date();
  const locale = resolveLocale(opts.locale);
  const time = formatTime(d, opts);
  const diff = daysBetween(now, d);
  const rtf = relativeFormatter(locale);
  if (diff === 0) return `${capitalize(rtf.format(0, "day"))}, ${time}`;
  if (diff === 1) return `${capitalize(rtf.format(1, "day"))}, ${time}`;
  if (diff > 1 && diff < 7) return `${dateFormatter(locale, { weekday: "short" }).format(d)}, ${time}`;
  const sameYear = d.getFullYear() === now.getFullYear();
  const day = dateFormatter(locale, { month: "short", day: "numeric", year: sameYear ? undefined : "numeric" }).format(d);
  return `${day}, ${time}`;
}

/** "3 minutes ago", "in 2 days". */
export function formatRelative(date: Date | string, opts: DateFormatOptions = {}): string {
  const d = typeof date === "string" ? new Date(date) : date;
  const now = opts.now ?? new Date();
  const rtf = relativeFormatter(resolveLocale(opts.locale));
  const sec = Math.round((d.getTime() - now.getTime()) / 1000);
  const abs = Math.abs(sec);
  if (abs < 45) return rtf.format(0, "second");
  if (abs < 45 * 60) return rtf.format(Math.round(sec / 60), "minute");
  if (abs < 22 * 3600) return rtf.format(Math.round(sec / 3600), "hour");
  if (abs < 26 * 86400) return rtf.format(Math.round(sec / 86400), "day");
  if (abs < 320 * 86400) return rtf.format(Math.round(sec / (30 * 86400)), "month");
  return rtf.format(Math.round(sec / (365 * 86400)), "year");
}

let numberLocale: string | undefined;

/** The locale sizes are written in ("1,2 MB" in German): the interface language, set by the app. */
export function setNumberLocale(locale: string | undefined): void {
  numberLocale = locale;
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  const digits = v < 10 ? 1 : 0;
  return `${v.toLocaleString(numberLocale ?? "en-US", { minimumFractionDigits: digits, maximumFractionDigits: digits, useGrouping: false })} ${units[i]}`;
}

function capitalize(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1);
}

export function toISO(d: Date): string {
  return d.toISOString();
}
