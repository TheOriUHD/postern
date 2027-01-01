import { ApiError, isHubUnreachableError, isMissingRoute, isScriptError, readableMessage, sentence, shownMessage } from "@postern/core";
import { currentLanguage, t } from "./i18n";

/**
 * One place that turns an error into words for a person: what happened and what to do next.
 * Browser and server internals ("Failed to fetch", "Request failed (500)") never reach the screen.
 */
export function errorText(e: unknown, fallback?: string): string {
  const generic = fallback ?? t("Something went wrong. Try again.");
  if (isHubUnreachableError(e)) return t("Your Hub can't be reached right now. Try again once it's back.");
  if (e instanceof ApiError) {
    switch (e.code) {
      case "network":
        return t("Can't connect right now. Check your connection and try again.");
      case "timeout":
        return t("That took too long. Check your connection and try again.");
      case "gateway":
        return t("The access check in front of your Hub turned this request away. Reload the page and sign in again.");
      case "aborted":
        return t("That was canceled.");
      case "unauthorized":
        return t("You've been signed out. Sign in again to continue.");
      case "rate_limited":
        return t("Too many tries. Wait a minute, then try again.");
      case "too_large":
        return t("That's too large to send. Try something smaller.");
      case "csrf":
        return t("This page is out of date. Reload it and try again.");
      case "gone":
        return t("This page is out of date. Reload it and try again.");
      default:
        break;
    }
    if (e.status === 429) return t("Too many tries. Wait a minute, then try again.");
    if (isMissingRoute(e)) return t("Your Hub can't do this yet. Update it to the latest version.");
    if (e.userText) return sentence(e.message);
    // A proxy's error page instead of the Hub's answer: the Hub is away or restarting.
    if (e.code === "internal" && (e.status === 502 || e.status === 503 || e.status === 504 || (e.status >= 520 && e.status <= 530))) return t("Your Hub isn't answering. Try again in a moment.");
    if (e.status >= 500 || e.code === "internal") return t("Something went wrong on your Hub. Try again in a moment.");
    return apiSentence(e) ?? generic;
  }
  // Errors made in this app carry text that is already in the person's language.
  if (e instanceof Error) return isScriptError(e) ? generic : (readable(e.message) ?? generic);
  return typeof e === "string" ? (serverSentence(e) ?? generic) : generic;
}

/** A message fit to show as is: a sentence, not a stack trace or status code. Otherwise null. */
export const readable = readableMessage;

/** The Hub's words for an error answer, when they may be shown; null: say it in the app's own. */
export function apiSentence(e: ApiError): string | null {
  if (isMissingRoute(e)) return t("Your Hub can't do this yet. Update it to the latest version.");
  if (e.userText) return sentence(e.message);
  return shownMessage(e) === null ? null : serverSentence(e.message);
}

let hubTranslates = false;

/** Whether the Hub writes in the person's language (capability "localizedText"). */
export function setHubTranslates(on: boolean): void {
  hubTranslates = on;
}

/**
 * Words that came from the Hub or a mail provider. A Hub that doesn't translate writes English, so
 * another language shows them only when the app has a translation; otherwise null, and the caller
 * says it in its own words.
 */
export function serverSentence(message: string | null | undefined): string | null {
  const m = readable(message);
  if (!m || currentLanguage() === "en") return m;
  for (const key of [(message ?? "").trim(), m]) {
    const translated = t(key);
    if (translated !== key) return translated;
  }
  return hubTranslates ? m : null;
}

/** True when a lazy-loaded part of the app could not be fetched (usually: the app was updated). */
export function isChunkLoadError(e: unknown): boolean {
  const m = e instanceof Error ? `${e.name} ${e.message}` : String(e);
  return /ChunkLoadError|dynamically imported module|Importing a module script failed|error loading dynamically imported|Unable to preload CSS/i.test(m);
}
