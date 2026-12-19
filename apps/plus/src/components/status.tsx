import { date, daysUntil } from "../lib/format";
import { plural, t } from "../lib/i18n";
import type { HubStatus, SubStatus, Subscription } from "../lib/types";
import { Badge } from "./ui";

export function subStatusLabel(s: SubStatus | null | undefined): string {
  switch (s) {
    case "trial":
      return t("Free trial");
    case "active":
      return t("Active");
    case "past_due":
      return t("Payment due");
    case "canceled":
      return t("Cancelled");
    case "read_only":
      return t("Read-only");
    case "deleted":
      return t("Deleted");
    default:
      return t("No plan");
  }
}

export function SubStatusBadge({ status }: { status: SubStatus | null | undefined }) {
  const tone = status === "active" ? "ok" : status === "trial" ? "accent" : status === "past_due" || status === "canceled" ? "warn" : status === "read_only" || status === "deleted" ? "danger" : "neutral";
  return <Badge tone={tone}>{subStatusLabel(status)}</Badge>;
}

export function hubStatusLabel(s: HubStatus | null | undefined): string {
  switch (s) {
    case "provisioning":
      return t("Starting");
    case "running":
      return t("Running");
    case "stopped":
      return t("Stopped");
    case "deleting":
      return t("Being deleted");
    case "failed":
      return t("Failed");
    default:
      return t("No Hub");
  }
}

export function HubStatusBadge({ status }: { status: HubStatus | null | undefined }) {
  const tone = status === "running" ? "ok" : status === "provisioning" ? "accent" : status === "failed" ? "danger" : "warn";
  return <Badge tone={tone}>{hubStatusLabel(status)}</Badge>;
}

/** One sentence on what the subscription's state means for the person right now. */
export function subSummary(sub: Subscription, now: number = Date.now()): string {
  switch (sub.status) {
    case "trial": {
      const left = daysUntil(sub.trialEndsAt, now);
      return left > 0 ? plural(left, "{n} day left in your free trial.", "{n} days left in your free trial.") : t("Your free trial ends today.");
    }
    case "active":
      if (sub.cancelAtPeriodEnd && sub.periodEndsAt) return t("Your plan ends on {date}. Until then everything keeps working.", { date: date(sub.periodEndsAt) });
      return sub.periodEndsAt ? t("Renews on {date}.", { date: date(sub.periodEndsAt) }) : t("Your plan is active.");
    case "past_due":
      return sub.graceEndsAt
        ? t("The last payment failed. Update your payment method by {date}, or your Hub becomes read-only.", { date: date(sub.graceEndsAt) })
        : t("The last payment failed. Update your payment method to keep your Hub running.");
    case "canceled":
      return sub.periodEndsAt ? t("Your plan ends on {date}. Until then everything keeps working.", { date: date(sub.periodEndsAt) }) : t("Your plan is cancelled.");
    case "read_only":
      return sub.readOnlyEndsAt
        ? t("Your Hub is read-only: mail doesn't sync and you can't send. Subscribe by {date}, or your Hub and its data are deleted.", { date: date(sub.readOnlyEndsAt) })
        : t("Your Hub is read-only: mail doesn't sync and you can't send. Subscribe to keep it.");
    case "deleted":
      return t("This plan has ended and its Hub was deleted.");
  }
}
