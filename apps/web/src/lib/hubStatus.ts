import type { EngineStatus } from "@postern/core";
import type { OutboxItem } from "@postern/protocol";
import { N_, plural, t } from "./i18n";

/** Apps that fetch mail themselves keep working without their Hub: what the sidebar says about the link to it. */
export interface HubStatusText {
  tone: "offline" | "syncing";
  /** Short line, e.g. "Hub offline · 3 changes waiting". */
  label: string;
  /** The label's two parts: "Hub offline" and "3 changes waiting" (detail may be empty). */
  title: string;
  detail: string;
  /** Tooltip: what still works and what happens next. */
  tip: string;
}

/** null when there's nothing to say (served by the Hub, or connected with nothing queued). */
export function hubStatusText(s: EngineStatus | null | undefined): HubStatusText | null {
  if (!s) return null;
  const n = s.pendingChanges;
  if (!s.hubOnline) {
    const title = t("Hub offline");
    const detail = n > 0 ? plural(n, "{n} change waiting", "{n} changes waiting") : "";
    return {
      tone: "offline",
      label: detail ? `${title} · ${detail}` : title,
      title,
      detail,
      tip:
        t("Your Hub can't be reached right now. Mail keeps working on this computer — reading, sending and organizing.") +
        " " +
        (n > 0 ? plural(n, "Your {n} change syncs automatically when it's back.", "Your {n} changes sync automatically when it's back.") : t("Changes you make sync automatically when it's back.")),
    };
  }
  if (n > 0) {
    return {
      tone: "syncing",
      label: t("Syncing…"),
      title: t("Syncing…"),
      detail: plural(n, "{n} change", "{n} changes"),
      tip: plural(n, "Sending {n} change made while your Hub was offline.", "Sending {n} changes made while your Hub was offline."),
    };
  }
  return null;
}

/** Who sends an outbox item, for ones this device sends itself; null for the Hub's. */
export function outboxOwnerNote(item: Pick<OutboxItem, "owner" | "status" | "isUndoWindow">, hubOffline: boolean): string | null {
  if (item.owner !== "device") return null;
  const note = t("Sends from this device");
  if (item.status === "scheduled" && !item.isUndoWindow && hubOffline) return `${note} · ${t("Will be handed to your Hub when it's reachable")}`;
  return note;
}

/** Shown wherever connecting Google is offered while this device's Hub is away. */
export const GOOGLE_NEEDS_HUB = N_("Connecting Google needs your Hub, which can't be reached right now");
