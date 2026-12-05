import type { DateFormat } from "@/data/dateFormat";

import { dateLocale } from "./dates";

let english: boolean | null = null;

/** Whether dates come out in English (the app's own words are English). */
function datesAreEnglish(): boolean {
  if (english === null) {
    try {
      english = new Intl.DateTimeFormat(dateLocale()).resolvedOptions().locale.toLowerCase().startsWith("en");
    } catch {
      english = true;
    }
  }
  return english;
}

/**
 * "Updated 5 minutes ago". When dates follow another language, the English word
 * is not glued to a relative phrase in that language ("Updated vor 5 Minuten"):
 * the time of day says the same ("Updated 10:24").
 */
export function updatedText(at: Date, fmt: DateFormat): string {
  if (datesAreEnglish()) return `Updated ${fmt.relative(at)}`;
  return `Updated ${Date.now() - at.getTime() < 20 * 3600_000 ? fmt.time(at) : fmt.listDate(at)}`;
}
