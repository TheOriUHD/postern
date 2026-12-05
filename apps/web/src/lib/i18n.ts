/**
 * Minimal i18n: strings are written in English and used as keys
 * (gettext style). Add a catalog per locale to translate; missing keys fall
 * back to English. Interpolation: t("Archived {n} conversations", { n: 3 }).
 */
type Catalog = Record<string, string>;

const catalogs: Record<string, Catalog> = {
  en: {},
};

let locale = "en";

export function setLocale(l: string): void {
  const base = l === "system" ? (typeof navigator !== "undefined" ? navigator.language : "en") : l;
  locale = catalogs[base] ? base : (catalogs[base.split("-")[0] ?? "en"] ? base.split("-")[0]! : "en");
}

/**
 * The interface is written in English, so dates and numbers are too: "Yesterday", "Mon",
 * "26,012" — never "Gestern" next to English labels. An English-speaking system keeps its own
 * regional habits (en-GB, en-AU…); any other system gets day-first dates and a 24-hour clock
 * (en-GB), except in the US.
 */
export function englishLocaleFor(system: string | undefined | null): string {
  const parts = (system ?? "").replace(/_/g, "-").split("-").filter(Boolean);
  const lang = parts[0]?.toLowerCase();
  const region = parts.slice(1).find((p) => /^[A-Za-z]{2}$/.test(p))?.toUpperCase();
  if (lang === "en") return region ? `en-${region}` : "en-US";
  return region === "US" ? "en-US" : "en-GB";
}

let english: string | null = null;

/** The locale every formatter uses. Always explicit, so nothing falls back to the system language. */
export function getLocale(): string {
  if (locale !== "en") return locale;
  if (!english) english = englishLocaleFor(typeof navigator !== "undefined" ? navigator.language : undefined);
  return english;
}

export function t(key: string, vars?: Record<string, string | number>): string {
  const s = catalogs[locale]?.[key] ?? key;
  if (!vars) return s;
  return s.replace(/\{(\w+)\}/g, (_, k: string) => String(vars[k] ?? `{${k}}`));
}

/** A count as people read it: "26,012". One way everywhere. */
export function formatCount(n: number): string {
  return n.toLocaleString(getLocale());
}

/** Pick singular/plural form with Intl.PluralRules; `{n}` is replaced by the count. */
export function plural(n: number, one: string, other: string): string {
  const rule = new Intl.PluralRules(locale).select(n);
  return t(rule === "one" ? one : other, { n: formatCount(n) });
}

/**
 * A date inside a sentence: "synced {when}" reads "synced yesterday" or "synced at 14:32",
 * not "synced Yesterday" / "synced 14:32". Pass the output of a list/future date formatter.
 */
export function inSentence(when: string): string {
  if (!when) return when;
  if (/^\d{1,2}[:.]\d{2}/.test(when)) return t("at {time}", { time: when });
  if (/^(Yesterday|Today|Tomorrow)\b/.test(when)) return when.charAt(0).toLowerCase() + when.slice(1);
  if (/^(Mon|Tue|Wed|Thu|Fri|Sat|Sun)\b/.test(when)) return t("on {day}", { day: when });
  return t("on {day}", { day: when });
}
