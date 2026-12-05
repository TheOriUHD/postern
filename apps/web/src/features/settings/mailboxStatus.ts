import type { Mailbox } from "@postern/protocol";
import { plural, t } from "../../lib/i18n";

export interface MailboxStatusText {
  /** A plain sentence about the mailbox: what is happening and, when needed, what to do. */
  text: string;
  tone: "ok" | "warn" | "error" | "muted";
  /** The provider's own wording, for people who want to dig. Shown only behind "Technical details". */
  details?: string;
}

/** Mailbox sync state in words. Server messages ("imap: … i/o timeout") never appear as the status itself. */
export function mailboxStatusText(m: Pick<Mailbox, "status" | "statusMessage" | "backfill">): MailboxStatusText {
  switch (m.status) {
    case "live":
      return { text: t("Up to date"), tone: "ok" };
    case "backfilling":
      return { text: t("Downloading mail, {pct}% done", { pct: Math.round((m.backfill?.progress ?? 0) * 100) }), tone: "muted" };
    case "connecting":
      return { text: t("Connecting…"), tone: "muted" };
    case "degraded":
      return { text: t("Having trouble getting new mail. Trying again automatically."), tone: "warn", details: m.statusMessage || undefined };
    case "auth_error":
      return { text: t("The sign-in no longer works. Reconnect to keep getting mail."), tone: "error", details: m.statusMessage || undefined };
    case "paused":
      return { text: t("Paused. No new mail is fetched."), tone: "muted" };
    default:
      return { text: t("Checking…"), tone: "muted" };
  }
}

/** How far behind a mailbox is: "under a minute", "5 minutes", "3 hours", "2 days". */
export function formatLag(seconds: number): string {
  if (seconds < 60) return t("under a minute");
  if (seconds < 3600) return plural(Math.round(seconds / 60), "{n} minute", "{n} minutes");
  if (seconds < 86400) return plural(Math.round(seconds / 3600), "{n} hour", "{n} hours");
  return plural(Math.round(seconds / 86400), "{n} day", "{n} days");
}
