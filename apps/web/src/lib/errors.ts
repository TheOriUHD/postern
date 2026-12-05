import { ApiError, isHubUnreachableError } from "@postern/core";
import { t } from "./i18n";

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
    if (e.status >= 500 || e.code === "internal") return t("Something went wrong on your Hub. Try again in a moment.");
    return readable(e.message) ?? generic;
  }
  if (e instanceof Error) return readable(e.message) ?? generic;
  return typeof e === "string" ? (readable(e) ?? generic) : generic;
}

const TECHNICAL = /failed to fetch|load failed|networkerror|request failed|^http \d|^\w*error\b|^typeerror|unexpected token|is not a function|undefined|null\b|[{}<>]|\b[45]\d\d\b|^\w+_\w+$|i\/o timeout|econn|dial tcp|^imap:|^smtp:/i;

/** A message fit to show as is: a sentence, not a stack trace or status code. Otherwise null. */
export function readable(message: string | null | undefined): string | null {
  const m = (message ?? "").trim();
  if (!m || m.length > 220 || TECHNICAL.test(m)) return null;
  const s = m.charAt(0).toUpperCase() + m.slice(1);
  return /[.!?…]$/.test(s) ? s : `${s}.`;
}

/** True when a lazy-loaded part of the app could not be fetched (usually: the app was updated). */
export function isChunkLoadError(e: unknown): boolean {
  const m = e instanceof Error ? `${e.name} ${e.message}` : String(e);
  return /ChunkLoadError|dynamically imported module|Importing a module script failed|error loading dynamically imported|Unable to preload CSS/i.test(m);
}
