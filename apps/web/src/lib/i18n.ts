/**
 * Minimal i18n: strings are written in English and used as keys (gettext style). Missing keys
 * fall back to English. Interpolation: t("Archived {n} conversations", { n: 3 }).
 *
 * Languages: English (built in) and German (`../locales/de`, loaded on demand). The setting is
 * "system" | "en" | "de"; "system" follows the browser's language. Dates, times, numbers and
 * relative times follow the interface language: a German UI says "Gestern", "Mo." and "26.012";
 * an English UI keeps English wording with the regional habits of the system (see englishLocaleFor).
 *
 * Table values that are shown later through t(table[x]) are marked with N_("…") so that the
 * extraction (scripts/i18n-scan.mjs) and the completeness test see them.
 */
import { setNumberLocale } from "@postern/core";

type Catalog = Record<string, string>;

export type Language = "en" | "de";
export const LANGUAGES: ReadonlyArray<{ value: Language; label: string }> = [
  { value: "en", label: "English" },
  { value: "de", label: "Deutsch" },
];

const catalogs: Record<string, Catalog> = {
  en: {},
};

const loaders: Record<string, () => Promise<Catalog>> = {
  de: () => import("../locales/de").then((m) => m.de),
};

let locale: Language = "en";
const listeners = new Set<() => void>();

/** Marks a string that is translated later (`t(table[key])`). Returns it unchanged. */
export function N_<S extends string>(s: S): S {
  return s;
}

function systemLanguage(): string {
  return typeof navigator !== "undefined" ? navigator.language || "en" : "en";
}

/** "system", "de-AT", "en-GB", "fr" … → a language we have: "de" or "en". */
export function resolveLanguage(pref: string | undefined | null, system: string = systemLanguage()): Language {
  const raw = !pref || pref === "system" ? system : pref;
  const base = raw.replace(/_/g, "-").split("-")[0]!.toLowerCase();
  return base === "de" ? "de" : "en";
}

/** What the language setting shows: any German tag counts as "de", any other as "en", unset as "system". */
export function languageChoice(pref: string | undefined | null): "system" | Language {
  if (!pref || pref === "system") return "system";
  return resolveLanguage(pref);
}

/** Loads the catalog of a language (no-op for English and for one already loaded). */
export async function loadCatalog(l: Language): Promise<void> {
  if (catalogs[l]) return;
  const load = loaders[l];
  if (load) catalogs[l] = await load();
}

/**
 * Switch the interface language. Resolves once the catalog is in place; then every subscriber
 * (see `subscribeLocale`) is told, and the app redraws with the new texts.
 */
export async function setLanguage(pref: string | undefined | null): Promise<void> {
  const next = resolveLanguage(pref);
  await loadCatalog(next);
  if (typeof document !== "undefined") document.documentElement.lang = next;
  if (next === locale) return;
  locale = next;
  english = null;
  setNumberLocale(getLocale());
  for (const fn of listeners) fn();
}

/** Synchronous variant for tests and for a catalog that is already loaded. */
export function setLocale(l: string): void {
  const next = resolveLanguage(l);
  if (next !== "en" && !catalogs[next]) return;
  locale = next;
  setNumberLocale(getLocale());
}

export function currentLanguage(): Language {
  return locale;
}

export function subscribeLocale(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

const LANGUAGE_KEY = "postern.language";

/** The language chosen on this device (saved so the next start draws in it before settings arrive). */
export function savedLanguage(): string {
  try {
    return localStorage.getItem(LANGUAGE_KEY) || "system";
  } catch {
    return "system";
  }
}

export function saveLanguage(pref: string): void {
  try {
    if (pref === "system") localStorage.removeItem(LANGUAGE_KEY);
    else localStorage.setItem(LANGUAGE_KEY, pref);
  } catch {
    /* private mode: the account setting still applies */
  }
}

/**
 * English UI: English wording, with the regional habits of the system ("Yesterday", "Mon",
 * "26,012"; day-first and 24-hour outside the US). Any non-English system gets en-GB.
 */
export function englishLocaleFor(system: string | undefined | null): string {
  const parts = (system ?? "").replace(/_/g, "-").split("-").filter(Boolean);
  const lang = parts[0]?.toLowerCase();
  const region = parts.slice(1).find((p) => /^[A-Za-z]{2}$/.test(p))?.toUpperCase();
  if (lang === "en") return region ? `en-${region}` : "en-US";
  return region === "US" ? "en-US" : "en-GB";
}

/** German UI: "Gestern", "Mo.", "26.012". Austria and Switzerland keep their own habits. */
export function germanLocaleFor(system: string | undefined | null): string {
  const parts = (system ?? "").replace(/_/g, "-").split("-").filter(Boolean);
  const region = parts[0]?.toLowerCase() === "de" ? parts.slice(1).find((p) => /^[A-Za-z]{2}$/.test(p))?.toUpperCase() : undefined;
  return region === "AT" || region === "CH" || region === "LI" || region === "LU" ? `de-${region}` : "de-DE";
}

let english: string | null = null;

/** The locale every formatter uses. Always explicit, so nothing falls back to the system language. */
export function getLocale(): string {
  if (locale === "de") return germanLocaleFor(typeof navigator !== "undefined" ? navigator.language : undefined);
  if (!english) english = englishLocaleFor(typeof navigator !== "undefined" ? navigator.language : undefined);
  return english;
}

const CONTEXT = /\|(folder|recipient)$/;

export function t(key: string, vars?: Record<string, string | number>): string {
  // "Archive|folder": the same English word, another German one. The part after the bar never shows.
  const s = catalogs[locale]?.[key] ?? key.replace(CONTEXT, "");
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
  if (/^(Yesterday|Today|Tomorrow|Gestern|Heute|Morgen|Vorgestern|Übermorgen)\b/.test(when)) return when.charAt(0).toLowerCase() + when.slice(1);
  return t("on {day}", { day: when });
}
