/**
 * Which language the shell speaks (the texts: shared/i18n.ts): the account's language setting as
 * the web app last showed it (preload reports <html lang>, kept in the config), else the system's.
 * POSTERN_LANG overrides both (development, smoke tests).
 */
import { app } from "electron";
import { loadConfig } from "./config";
import { setLanguageSource, type ShellLanguage } from "../shared/i18n.ts";

export function shellLanguage(): ShellLanguage {
  const l = (process.env.POSTERN_LANG || loadConfig().prefs.language || app.getLocale() || "en").toLowerCase();
  return l.startsWith("de") ? "de" : "en";
}

setLanguageSource(shellLanguage);

export { formatSize, tr, trc } from "../shared/i18n.ts";
