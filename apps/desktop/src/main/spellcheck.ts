/**
 * Spelling: on or off, and (Windows and Linux) in which languages. macOS
 * checks spelling with the system's own checker, which follows the system's
 * languages by itself.
 */
import { session, type Session } from "electron";
import { loadConfig, saveConfig } from "./config";

/** macOS uses the system spell checker: there is nothing to choose in the app. */
export const SPELLING_SYSTEM_MANAGED = process.platform === "darwin";

const MAX_LANGUAGES = 5;

function available(ses: Session): string[] {
  try {
    return ses.availableSpellCheckerLanguages;
  } catch {
    return [];
  }
}

export function applySpellcheck(ses: Session = session.defaultSession): void {
  const p = loadConfig().prefs.spellcheck;
  ses.setSpellCheckerEnabled(p.enabled);
  if (SPELLING_SYSTEM_MANAGED || !p.languages?.length) return;
  const known = new Set(available(ses));
  const wanted = p.languages.filter((l) => known.has(l));
  if (!wanted.length) return;
  try {
    ses.setSpellCheckerLanguages(wanted);
  } catch (err) {
    console.warn("[spelling] couldn't set languages:", err);
  }
}

export function spellcheckState(ses: Session = session.defaultSession): { enabled: boolean; languages: string[]; available: string[] } {
  let current: string[] = [];
  try {
    current = SPELLING_SYSTEM_MANAGED ? [] : ses.getSpellCheckerLanguages();
  } catch {
    current = [];
  }
  return { enabled: loadConfig().prefs.spellcheck.enabled, languages: current, available: SPELLING_SYSTEM_MANAGED ? [] : available(ses) };
}

export function setSpellcheck(patch: { enabled?: boolean; languages?: string[] }, ses: Session = session.defaultSession): void {
  const cfg = loadConfig();
  const next = { ...cfg.prefs.spellcheck };
  if (typeof patch.enabled === "boolean") next.enabled = patch.enabled;
  if (Array.isArray(patch.languages) && !SPELLING_SYSTEM_MANAGED) {
    const known = new Set(available(ses));
    const wanted = [...new Set(patch.languages.filter((l) => typeof l === "string" && known.has(l)))].slice(0, MAX_LANGUAGES);
    // At least one language stays on: "none" is what the on/off switch is for.
    if (wanted.length) next.languages = wanted;
  }
  cfg.prefs.spellcheck = next;
  saveConfig();
  applySpellcheck(ses);
}

/** Context menu: switch one language on or off. */
export function toggleSpellLanguage(lang: string, ses: Session = session.defaultSession): void {
  const current = spellcheckState(ses).languages;
  const next = current.includes(lang) ? current.filter((l) => l !== lang) : [...current, lang];
  setSpellcheck({ languages: next }, ses);
}

let names: Intl.DisplayNames | null = null;

/** "de-DE" → "German (Germany)". */
export function languageName(code: string): string {
  try {
    names ??= new Intl.DisplayNames(["en"], { type: "language" });
    return names.of(code) ?? code;
  } catch {
    return code;
  }
}
