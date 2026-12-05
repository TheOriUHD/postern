import { formatFullDate, formatFutureDate, formatListDate, formatRelative, formatTime, type DateFormatOptions } from "@postern/core";
import { useMemo } from "react";

import { dateLocale } from "@/lib/dates";

import { useSettings } from "./hooks";

type DateInput = Date | string;

export interface DateFormat {
  /** Options for core's `format*` functions: the app's one locale and the 12/24-hour setting. */
  options: DateFormatOptions;
  /** "10:24" */
  time(date: DateInput): string;
  /** Lists: time today, "Yesterday", weekday, "Mar 4". */
  listDate(date: DateInput): string;
  /** "Tue, Mar 4, 10:24" */
  fullDate(date: DateInput): string;
  /** Snoozes and schedules: "Tomorrow, 08:00". */
  futureDate(date: DateInput): string;
  /** "5 minutes ago" */
  relative(date: DateInput): string;
}

/**
 * Date formatters bound to the user's time format (Settings → Appearance) and to
 * the app's one date locale, so every screen shows the same clock and language.
 */
export function useDateFormat(): DateFormat {
  const timeFormat = useSettings().timeFormat;
  return useMemo(() => {
    const options: DateFormatOptions = { timeFormat, locale: dateLocale() };
    return {
      options,
      time: (d) => formatTime(d, options),
      listDate: (d) => formatListDate(d, options),
      fullDate: (d) => formatFullDate(d, options),
      futureDate: (d) => formatFutureDate(d, options),
      relative: (d) => formatRelative(d, options),
    };
  }, [timeFormat]);
}
