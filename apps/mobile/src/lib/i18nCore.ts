/**
 * Minimal i18n, the same idea as apps/web/src/lib/i18n.ts: the English text is the key
 * (gettext style), a German catalog translates it, and a missing entry shows the English text.
 *
 *   t("Archive")                         plain
 *   t("Moved {n} to {folder}", { n, folder })   placeholders in {braces}
 *   tc("verb", "Archive")               same English word, different German: catalog key "verb\u0004Archive"
 *   plural(n, "{n} conversation", "{n} conversations")   both forms are catalog keys
 *
 * This file has no native imports, so tests run it directly. lib/i18n.ts picks the language.
 */
export type Language = "en" | "de";
export type Catalog = Readonly<Record<string, string>>;

/** Separates a context from the English text in a catalog key (the ASCII "end of transmission" control). */
export const CONTEXT_SEPARATOR = "\u0004";

let language: Language = "en";
let catalog: Catalog = {};

export function setLanguage(lang: Language, strings: Catalog): void {
  language = lang;
  catalog = lang === "en" ? {} : strings;
}

export function getLanguage(): Language {
  return language;
}

/** The locale for Intl and toLocaleString: German keeps de-DE, English keeps the device's region (see lib/dates.ts). */
export function numberLocale(region?: string | null): string {
  if (language === "de") return region && /^(DE|AT|CH|LI|LU|BE)$/.test(region) ? `de-${region}` : "de-DE";
  return region && /^[A-Z]{2}$/.test(region) ? `en-${region}` : "en-US";
}

function fill(s: string, vars?: Record<string, string | number>): string {
  if (!vars) return s;
  return s.replace(/\{(\w+)\}/g, (_, k: string) => (vars[k] === undefined ? `{${k}}` : String(vars[k])));
}

export function t(key: string, vars?: Record<string, string | number>): string {
  return fill(catalog[key] ?? key, vars);
}

/** Like t(), for English text that translates differently in different places. */
export function tc(context: string, key: string, vars?: Record<string, string | number>): string {
  return fill(catalog[context + CONTEXT_SEPARATOR + key] ?? catalog[key] ?? key, vars);
}

/** A count as people read it: "26,012" in English, "26.012" in German. */
export function formatCount(n: number): string {
  try {
    return n.toLocaleString(numberLocale());
  } catch {
    return String(n);
  }
}

/** English and German both have two forms: 1 is singular, everything else (including 0) is plural. `{n}` is the count. */
export function plural(n: number, one: string, other: string, vars?: Record<string, string | number>): string {
  return t(n === 1 ? one : other, { ...vars, n: formatCount(n) });
}
