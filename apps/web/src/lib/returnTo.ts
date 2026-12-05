/**
 * Where to go after signing in or setting up. Only a path inside this app is accepted, so a
 * crafted link (`?returnTo=//evil.example`) can't send anyone elsewhere.
 */
export function safeReturnTo(raw: string | null | undefined, fallback = "/mail/inbox"): string {
  if (!raw || !raw.startsWith("/") || raw.startsWith("//") || raw.startsWith("/\\")) return fallback;
  return raw;
}

/**
 * The page an app (desktop or phone) opens to ask for a sign-in. When signing in or creating the
 * first account started there, the flow must come back to it instead of opening the mailbox.
 */
export function isAppLoginPath(path: string): boolean {
  return /^\/app-login(?:[?#]|$)/.test(path);
}

/** "/setup" or "/login", keeping where to return to when it isn't the Inbox. */
export function withReturnTo(page: string, returnTo: string): string {
  return returnTo === "/mail/inbox" ? page : `${page}?returnTo=${encodeURIComponent(returnTo)}`;
}
