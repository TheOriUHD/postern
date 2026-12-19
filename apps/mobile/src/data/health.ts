import type { Mailbox } from "@postern/protocol";

import { t } from "@/lib/i18n";

export interface MailboxHealth {
  /**
   * One line or sentence for the user. For a mailbox that can't sync this is the
   * server's `statusMessage`, which already is a complete, plain sentence: it is
   * shown as it is, without a prefix.
   */
  label: string;
  /** A few words for narrow places (a value column). */
  short: string;
  tone: "info" | "warn" | "error";
}

/** Shown when a mailbox can't sync and the server gave no sentence. */
export const SYNC_TROUBLE = t("Mail isn't updating right now. Trying again shortly.");

/** A mailbox that could not sync for this long is worth pointing out in Settings. */
const ATTENTION_AFTER_MS = 15 * 60_000;

/** User-facing sync health for a mailbox (null when live and fine). */
export function mailboxHealth(m: Mailbox): MailboxHealth | null {
  switch (m.status) {
    case "connecting":
      return { label: t("Connecting…"), short: t("Connecting…"), tone: "info" };
    case "backfilling": {
      const percent = Math.round((m.backfill?.progress ?? 0) * 100);
      return { label: t("Downloading your mail · {percent}%", { percent }), short: t("Downloading · {percent}%", { percent }), tone: "info" };
    }
    case "degraded":
      return { label: m.statusMessage?.trim() || SYNC_TROUBLE, short: t("Not updating"), tone: "warn" };
    case "auth_error":
      return { label: t("Sign-in needed"), short: t("Sign-in needed"), tone: "error" };
    case "paused":
      return { label: t("Paused"), short: t("Paused"), tone: "warn" };
    default:
      return null;
  }
}

/**
 * True when the user should look at this mailbox: it needs a new sign-in, or it
 * has not been able to sync for a while (a short hiccup is not worth a badge).
 */
export function mailboxNeedsAttention(m: Mailbox, now: number = Date.now()): boolean {
  if (m.status === "auth_error") return true;
  if (m.status !== "degraded") return false;
  const last = m.lastSyncAt ? Date.parse(m.lastSyncAt) : NaN;
  return Number.isNaN(last) || now - last > ATTENTION_AFTER_MS;
}
