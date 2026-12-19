import { appNumberLocale } from "./i18n";

/**
 * The one locale every date formatter in the app uses (pass it as `locale` to core's `format*`
 * functions).
 *
 * It follows the language of the app's text, never the system's on its own: German text gets German
 * dates and relative words ("Gestern", "vor 5 Minuten"), English text gets English words with the
 * device's region ("en-PL": English words, the region's date order and clock), so a list never
 * mixes "Yesterday" with "pon." and "4 mar". Hermes without Intl.RelativeTimeFormat gets the small
 * implementation in lib/polyfills.ts, which has words for both languages.
 */
export function dateLocale(): string {
  return appNumberLocale();
}
