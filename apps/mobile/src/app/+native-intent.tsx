import { mailtoParam } from "@/lib/mailtoParam";

/**
 * Rewrites incoming deep links before routing:
 * - postern://pair?hub=…&code=…  → the pairing screen
 * - postern://auth?code=…        → the app-login redirect; the auth session
 *   consumes it, so just stay on the Hub sign-in screen.
 * Expo Go delivers the same links as exp://host/--/pair?….
 * - mailto:…                      → a new message, filled in from the link
 *
 * A launch from the home screen (no link) starts in the unified Inbox with the
 * Mailboxes screen one step back, like Mail on iOS: the stack is created that
 * way (the `(app)` layout's anchor puts Mailboxes underneath), so the first frame
 * already is the Inbox and going back slides like any other screen. When signed
 * out, the `(app)` routes are guarded and the app opens the welcome screen instead.
 */
export const LAUNCH_ROUTE = "/list/inbox";

export function redirectSystemPath({ path, initial }: { path: string; initial: boolean }): string {
  try {
    // No "//" after the scheme, so it must be caught before the rest is taken apart.
    if (/^mailto:/i.test(path)) return `/compose?mailto=${mailtoParam(path)}`;
    let rest = path.replace(/^[a-z][a-z0-9+.-]*:\/\//i, "");
    const dashes = rest.indexOf("/--/");
    if (dashes >= 0) rest = rest.slice(dashes + 4);
    rest = rest.replace(/^\/+/, "");
    if (initial && rest === "") return LAUNCH_ROUTE;
    const m = /^(pair|auth)\/?(\?.*)?$/i.exec(rest);
    if (!m) return path;
    if (m[1]!.toLowerCase() === "pair") return `/connect/pairing${m[2] ?? ""}`;
    return "/connect/hub";
  } catch {
    return path;
  }
}
