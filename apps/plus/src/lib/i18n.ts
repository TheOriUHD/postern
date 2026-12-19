/**
 * gettext-style i18n, like the web app: strings are written in English and used as keys.
 * German lives in de.ts; a missing key falls back to English (a test keeps de.ts complete).
 * Interpolation: t("{n} days left", { n: 3 }).
 */
import { de } from "./de";
import type { Lang } from "./types";

const catalogs: Record<Lang, Record<string, string>> = { en: {}, de };

const STORAGE_KEY = "postern-plus-lang";

let lang: Lang = "en";
const listeners = new Set<() => void>();

export function isLang(v: unknown): v is Lang {
  return v === "en" || v === "de";
}

/** The language to start with: ?lang=, then the saved choice, then the browser's languages. */
export function initialLang(search: string = typeof location !== "undefined" ? location.search : ""): Lang {
  const fromUrl = new URLSearchParams(search).get("lang");
  if (isLang(fromUrl)) return fromUrl;
  const saved = savedLang();
  if (saved) return saved;
  const langs = typeof navigator !== "undefined" ? (navigator.languages ?? [navigator.language]) : [];
  for (const l of langs) {
    const base = (l ?? "").toLowerCase().split("-")[0];
    if (base === "de") return "de";
    if (base === "en") return "en";
  }
  return "en";
}

export function savedLang(): Lang | null {
  try {
    const v = localStorage.getItem(STORAGE_KEY);
    return isLang(v) ? v : null;
  } catch {
    return null;
  }
}

export function getLang(): Lang {
  return lang;
}

/** Switches the language; `remember` saves it for the next visit. */
export function setLang(next: Lang, remember = false): void {
  if (remember) {
    try {
      localStorage.setItem(STORAGE_KEY, next);
    } catch {
      /* private mode: the choice lasts for this page */
    }
  }
  if (next === lang) return;
  lang = next;
  if (typeof document !== "undefined") document.documentElement.lang = next;
  for (const l of listeners) l();
}

export function onLangChange(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

/** The locale every formatter uses: German formats in German, English keeps the browser's region. */
export function getLocale(): string {
  if (lang === "de") return "de-DE";
  const nav = typeof navigator !== "undefined" ? navigator.language : "en-US";
  return nav.toLowerCase().startsWith("en") ? nav : "en-GB";
}

export function t(key: string, vars?: Record<string, string | number>): string {
  const s = catalogs[lang][key] ?? key;
  if (!vars) return s;
  return s.replace(/\{(\w+)\}/g, (_, k: string) => String(vars[k] ?? `{${k}}`));
}

/** Singular or plural with Intl.PluralRules; `{n}` is the formatted count. */
export function plural(n: number, one: string, other: string): string {
  const rule = new Intl.PluralRules(getLocale()).select(n);
  return t(rule === "one" ? one : other, { n: n.toLocaleString(getLocale()) });
}

/** For tests: every German entry. */
export function catalog(l: Lang): Readonly<Record<string, string>> {
  return catalogs[l];
}
