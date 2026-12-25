import { serverSentence } from "../../lib/errors";
import type { CalendarInvite, InviteActionResult, InviteConflicts } from "@postern/protocol";
import { getLocale, N_, plural, t } from "../../lib/i18n";
import { fromLocalInput, toLocalInput } from "../settings/outOfOfficeModel";

/**
 * The invite card's words and helpers (no React; tested in test/invites.test.ts).
 */

export type InviteAnswer = "accepted" | "tentative" | "declined";

const ANSWER: Record<InviteAnswer, string> = { accepted: N_("Going"), tentative: N_("Maybe"), declined: N_("Can't go") };
export const answerLabel = (a: InviteAnswer): string => t(ANSWER[a]);

/** The toast after answering: "Answered: Going. Updated your calendar." */
export function answerToast(answer: InviteAnswer, res: InviteActionResult | undefined, opts: { proposed?: boolean } = {}): string {
  let s = opts.proposed ? t("Proposed a new time. Answered: {answer}.", { answer: answerLabel(answer) }) : t("Answered: {answer}.", { answer: answerLabel(answer) });
  if (res?.calendar === "updated") s += " " + t("Updated your calendar.");
  else if (res?.calendar === "failed") s += " " + t("Your calendar wasn't updated. {reason}", { reason: res.calendarError ?? "" }).trim();
  if (res && !res.sent && !opts.proposed) s += " " + t("Nothing was sent to the organizer.");
  return s;
}

/** The toast after "Remove from calendar". */
export function removeToast(res: InviteActionResult | undefined): { text: string; ok: boolean } {
  switch (res?.calendar) {
    case "updated":
      return { text: t("Removed from your calendar."), ok: true };
    case "not_found":
      return { text: t("The event isn't in your calendar."), ok: true };
    case "not_connected":
      return { text: t("Postern can't change this calendar yet. Connect the calendar, or remove the event there yourself."), ok: false };
    case "unsupported":
      return { text: t("This mailbox has no calendar Postern can change. Remove the event in your calendar app."), ok: false };
    case "failed":
      return { text: t("The event wasn't removed. {reason}", { reason: res.calendarError ?? "" }).trim(), ok: false };
    default:
      return { text: t("Done."), ok: true };
  }
}

const weekdayName = (code: string): string => {
  const idx = ["SU", "MO", "TU", "WE", "TH", "FR", "SA"].indexOf(code.slice(-2));
  if (idx < 0) return code;
  // 2023-01-01 was a Sunday.
  return new Date(2023, 0, 1 + idx).toLocaleDateString(getLocale(), { weekday: "long" });
};

/** "Every week", "Every 2 weeks on Monday", "Every day", "Every month", "Every year"; null when the rule can't be read. */
export function rruleSummary(rrule: string | undefined): string | null {
  if (!rrule) return null;
  const parts = new Map(rrule.split(";").map((p) => p.split("=") as [string, string]));
  const freq = parts.get("FREQ");
  const n = Math.max(1, Number(parts.get("INTERVAL") ?? 1) || 1);
  const words: Record<string, [string, string]> = {
    DAILY: [N_("Every day"), N_("Every {n} days")],
    WEEKLY: [N_("Every week"), N_("Every {n} weeks")],
    MONTHLY: [N_("Every month"), N_("Every {n} months")],
    YEARLY: [N_("Every year"), N_("Every {n} years")],
  };
  const w = freq ? words[freq] : undefined;
  if (!w) return null;
  let s = n === 1 ? t(w[0]) : plural(n, w[1], w[1]);
  const byday = parts.get("BYDAY");
  if (freq === "WEEKLY" && byday) {
    const days = byday.split(",");
    const weekdays = ["MO", "TU", "WE", "TH", "FR"];
    s = days.length === 5 && weekdays.every((d) => days.includes(d)) && n === 1 ? t("Every weekday") : t("{every} on {days}", { every: s, days: days.map(weekdayName).join(", ") });
  }
  if (parts.get("COUNT")) s += ", " + plural(Number(parts.get("COUNT")), "{n} time", "{n} times");
  return s;
}

/** "10:00–11:00" (or "All day") for a busy time on the card. */
export function timeRange(start: string, end: string, allDay: boolean, hour12?: boolean): string {
  if (allDay) return t("All day");
  const f = new Intl.DateTimeFormat(getLocale(), { hour: "numeric", minute: "2-digit", hour12 });
  return f.formatRange(new Date(start), new Date(end));
}

/** The conflicts line: what to say and how it looks. null: nothing to show (no calendar for this mailbox). */
export function conflictLine(c: InviteConflicts | null, hour12?: boolean): { tone: "busy" | "free" | "connect" | "error"; text: string } | null {
  if (!c) return null;
  if (c.calendar === "unsupported") return null;
  if (c.calendar === "not_connected") return { tone: "connect", text: t("Connect your calendar to see conflicts.") };
  if (c.error) return { tone: "error", text: t("Your calendar couldn't be read. {reason}", { reason: serverSentence(c.error) ?? "" }).trim() };
  if (!c.conflicts.length) return { tone: "free", text: t("No conflicts") };
  const list = c.conflicts.map((x) => `${x.summary || t("Busy")} ${timeRange(x.start, x.end, x.allDay, hour12)}`).join(", ");
  return { tone: "busy", text: t("Conflicts with: {events}", { events: list }) };
}

/** "Propose new time": start and end as the date-time fields hold them, starting out as the invite's. */
export function proposalDefaults(inv: Pick<CalendarInvite, "start" | "end">): { start: string; end: string } {
  const start = toLocalInput(inv.start);
  const end = toLocalInput(inv.end ?? new Date(Date.parse(inv.start) + 3600_000).toISOString());
  return { start, end };
}

/** The proposal as ISO instants, or a problem to show. */
export function proposalTimes(p: { start: string; end: string }): { start: string; end: string } | { problem: string } {
  const start = fromLocalInput(p.start);
  const end = fromLocalInput(p.end);
  if (!start || !end) return { problem: t("Pick a start and an end.") };
  if (Date.parse(end) <= Date.parse(start)) return { problem: t("The end must be after the start.") };
  return { start, end };
}

/** A file name for "Add to Calendar": the event's title, made safe. */
export function icsFileName(summary: string): string {
  const base = summary.replace(/[\\/:*?"<>|\r\n]+/g, " ").replace(/\s+/g, " ").trim().slice(0, 60);
  return `${base || "invite"}.ics`;
}
