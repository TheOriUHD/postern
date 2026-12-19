import type { Subscription, UnsubscribeResult } from "@postern/protocol";
import { t } from "../../lib/i18n";

/** "Shop News", or the address when the list has no name. */
export function subscriptionName(s: Pick<Subscription, "name" | "email">): string {
  return s.name.trim() || s.email;
}

export function matchesSubscription(s: Subscription, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return [s.name, s.email, s.listId ?? ""].some((v) => v.toLowerCase().includes(q));
}

export type SubscriptionFilter = "all" | "active" | "unsubscribed";

/** Rows to show: search and filter; the Hub's order (most mail lately first) stays. */
export function visibleSubscriptions(subs: readonly Subscription[], query: string, filter: SubscriptionFilter): Subscription[] {
  return subs.filter((s) => matchesSubscription(s, query) && (filter === "all" || (filter === "unsubscribed") === !!s.unsubscribedAt));
}

/**
 * What a finished unsubscribe says, by how it went. Only "url" leaves something to do:
 * the sender's page opens, and the user finishes there.
 */
export function unsubscribeOutcome(data: unknown): { text: string; openUrl?: string } {
  const r = (data ?? {}) as Partial<UnsubscribeResult>;
  if (r.method === "url" && r.url) return { text: t("The sender's unsubscribe page is open in a new tab. Finish there."), openUrl: r.url };
  if (r.method === "mailto_sent") {
    return {
      text: r.to
        ? t("Unsubscribe email sent to {to}. You shouldn't get more mail from this list.", { to: r.to })
        : t("Unsubscribe email sent. You shouldn't get more mail from this list."),
    };
  }
  return { text: t("Unsubscribed. You shouldn't get more mail from this list.") };
}

export type BulkAction = "unsubscribe" | "unsubscribeArchive" | "archive" | "block";

/** What a bulk action can do: the lists it unsubscribes from, the conversations it archives, the senders it blocks. */
export function planBulk(subs: readonly Subscription[], action: BulkAction): { unsubscribe: Subscription[]; archive: string[]; block: string[] } {
  const unsubscribe = action === "unsubscribe" || action === "unsubscribeArchive" ? subs.filter((s) => !!s.threadId) : [];
  const archive = action === "archive" || action === "unsubscribeArchive" ? [...new Set(subs.flatMap((s) => s.inboxThreadIds))] : [];
  const block = action === "block" ? [...new Set(subs.filter((s) => !s.blocked).map((s) => s.email))] : [];
  return { unsubscribe, archive, block };
}
