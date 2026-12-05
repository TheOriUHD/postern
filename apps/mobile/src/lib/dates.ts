import { RELATIVE_TIME_LANGUAGES } from "./polyfills";

let resolved = false;
let locale: string | undefined;

/**
 * The one locale every date formatter in the app uses (pass it as `locale` to
 * core's `format*` functions).
 *
 * `undefined` means "the system locale": dates, weekdays and relative words
 * ("Gestern", "vor 5 Minuten") all follow the iPhone's language and region.
 * That needs relative words in that language; where the app has none (see
 * lib/polyfills.ts), everything is pinned to English with the system's region
 * ("en-PL": English words, the region's date order and clock), so a list never
 * mixes "Yesterday" with "pon." and "4 mar".
 */
export function dateLocale(): string | undefined {
  if (resolved) return locale;
  resolved = true;
  if (!RELATIVE_TIME_LANGUAGES) return locale;
  try {
    const parts = new Intl.DateTimeFormat().resolvedOptions().locale.split(/[-_]/);
    const lang = (parts[0] ?? "en").toLowerCase();
    if (!RELATIVE_TIME_LANGUAGES.includes(lang)) {
      const region = parts.slice(1).find((p) => /^[A-Z]{2}$/.test(p));
      locale = region ? `en-${region}` : "en-US";
    }
  } catch {
    locale = "en-US";
  }
  return locale;
}
