import { getLocales } from "expo-localization";

import de from "@/locales/de";

import { numberLocale, setLanguage, type Language } from "./i18nCore";

export { CONTEXT_SEPARATOR, formatCount, getLanguage, plural, t, tc } from "./i18nCore";
export type { Language } from "./i18nCore";

/** The device's first language that Postern has text for ("de"), else English. */
export function deviceLanguage(): Language {
  try {
    for (const l of getLocales()) {
      const code = l.languageCode?.toLowerCase();
      if (code === "de") return "de";
      if (code === "en") return "en";
    }
  } catch {
    // No locale information: English.
  }
  return "en";
}

/** The device's region ("DE", "PL"), for dates and numbers. */
export function deviceRegion(): string | null {
  try {
    return getLocales()[0]?.regionCode ?? null;
  } catch {
    return null;
  }
}

/** Chosen once per launch. Importing this module is what sets the language, so import it before using t() at module level. */
setLanguage(deviceLanguage(), de);

export function appNumberLocale(): string {
  return numberLocale(deviceRegion());
}
