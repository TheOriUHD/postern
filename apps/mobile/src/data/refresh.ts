import type { MailClient } from "@postern/core";
import type { ThreadListQuery } from "@postern/protocol";

/**
 * Pull to refresh for a list. Core's `refresh(query)` asks the mail provider for
 * new mail first (`POST /mailboxes/check`, only the list's mailbox when it shows
 * one), then fetches changes and refreshes the list; the spinner never stays
 * longer than its cap (8 s). What the provider check finds arrives through the
 * change feed a moment later and is merged into the list in place.
 *
 * `ok` is false when the refresh did not go through (the list says so quietly).
 * A refresh that only ran into the cap is not a failure: it is still running.
 */
export async function refreshList(client: MailClient, query: ThreadListQuery): Promise<{ ok: boolean }> {
  try {
    const result = await client.refresh(query);
    return { ok: result.ok || result.timedOut };
  } catch {
    return { ok: false };
  }
}
