import { userMessage, type MailClient } from "@postern/core";
import type { AccountSettings, Mailbox } from "@postern/protocol";

import { t, tc } from "@/lib/i18n";

/** What one mailbox notifies about. "default" follows the global choice. */
export type MailboxNotify = Mailbox["notify"];

export const MAILBOX_NOTIFY: MailboxNotify[] = ["default", "all", "people", "vip", "none"];

export const GLOBAL_NOTIFY_LABEL: Record<AccountSettings["notifyMode"], string> = {
  all: t("All new mail"),
  people: t("People only"),
  vip: t("VIPs only"),
  none: t("Off"),
};

export function notifyChoiceLabel(value: MailboxNotify): string {
  return value === "default" ? t("Use global setting") : GLOBAL_NOTIFY_LABEL[value];
}

/** The short value at the end of a mailbox row. */
export function notifyRowValue(value: MailboxNotify): string {
  return value === "default" ? t("Global") : value === "vip" ? t("VIPs") : value === "people" ? t("People only") : value === "all" ? tc("notify value", "All") : t("Off");
}

/** Counts bulk saves, so the list can leave its selection mode once one happened. */
export let bulkSaves = 0;

/**
 * Sets the same choice on several mailboxes. Rows change at once; the ones that couldn't be
 * saved go back, and the first error is returned as a sentence.
 */
export async function setMailboxNotify(client: MailClient, mailboxes: Mailbox[], notify: MailboxNotify): Promise<string | null> {
  bulkSaves++;
  let failed: string | null = null;
  await Promise.all(
    mailboxes
      .filter((m) => m.notify !== notify)
      .map(async (before) => {
        client.store.upsert("mailbox", { ...before, notify });
        try {
          client.store.upsert("mailbox", await client.api.mailboxes.update(before.id, { notify }));
        } catch (err) {
          client.store.upsert("mailbox", before);
          failed ??= userMessage(err, t("That choice couldn't be saved. Try again."));
        }
      }),
  );
  return failed;
}
