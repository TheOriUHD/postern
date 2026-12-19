import type { MailClient } from "@postern/core";
import type { Mailbox, MailboxGrant } from "@postern/protocol";
import { toast } from "sonner";
import { errorText } from "../../lib/errors";
import { t } from "../../lib/i18n";

export type Grant = "calendar" | "mailSettings" | MailboxGrant;

/** Remembers which mailbox went to Google or Microsoft for an extra permission (read back in App's OAuthReturn). */
export const GRANT_KEY = "mc-grant";

/** Gmail and Outlook can be asked for this extra permission (and don't have it yet). */
export function canGrant(mb: Pick<Mailbox, "calendar" | "mailSettings" | "grants">, grant: Grant): boolean {
  if (grant === "calendar" || grant === "mailSettings") return mb[grant] === "available";
  return !!mb.grants?.available.includes(grant) && !mb.grants.granted.includes(grant);
}

/**
 * "Connect calendar" / "Allow Postern to change mailbox settings": the same sign-in as a reconnect,
 * asking for one more permission. The browser goes to Google or Microsoft and comes back to
 * `returnTo` (the page the user is on). The desktop app finishes in the system browser.
 */
export async function startGrant(mc: MailClient, engine: unknown, mb: Mailbox, grant: Grant, returnTo: string = location.pathname + location.search): Promise<void> {
  if (mb.provider !== "gmail" && mb.provider !== "microsoft") return;
  try {
    // Loaded here: app/client sets up the session when imported, which tests of the mail list don't want.
    const { openExternal, providerSignInInBrowser } = await import("../../app/client");
    const r = await mc.api.mailboxes.oauthStart({ provider: mb.provider, mailboxId: mb.id, loginHint: mb.email, returnTo, grants: [grant] });
    if (providerSignInInBrowser(engine)) {
      openExternal(r.authUrl);
      toast(t("Finish signing in to {provider} in your browser.", { provider: mb.providerLabel }));
      return;
    }
    try {
      sessionStorage.setItem(GRANT_KEY, JSON.stringify({ id: mb.id, grant }));
    } catch {
      /* private mode */
    }
    location.assign(r.authUrl);
  } catch (e) {
    toast.error(t("Couldn't open the {provider} sign-in. {reason}", { provider: mb.providerLabel, reason: errorText(e) }));
  }
}
