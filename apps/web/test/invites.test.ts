import { describe, expect, it } from "vitest";
import { answerToast, conflictLine, icsFileName, proposalDefaults, proposalTimes, removeToast, rruleSummary } from "../src/features/mail/inviteModel";

describe("invite card", () => {
  it("summarises repeat rules", () => {
    expect(rruleSummary("FREQ=WEEKLY")).toBe("Every week");
    expect(rruleSummary("FREQ=WEEKLY;INTERVAL=2;BYDAY=MO")).toBe("Every 2 weeks on Monday");
    expect(rruleSummary("FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR")).toBe("Every weekday");
    expect(rruleSummary("FREQ=DAILY;COUNT=5")).toBe("Every day, 5 times");
    expect(rruleSummary("FREQ=SECONDLY")).toBeNull();
    expect(rruleSummary(undefined)).toBeNull();
  });

  it("says what answering did", () => {
    expect(answerToast("accepted", { sent: true, calendar: "updated" })).toBe("Answered: Going. Updated your calendar.");
    expect(answerToast("declined", { sent: false, calendar: "not_connected" })).toBe("Answered: Can't go. Nothing was sent to the organizer.");
    expect(answerToast("tentative", { sent: true, calendar: "updated" }, { proposed: true })).toBe("Proposed a new time. Answered: Maybe. Updated your calendar.");
    expect(removeToast({ sent: false, calendar: "updated" })).toEqual({ text: "Removed from your calendar.", ok: true });
    expect(removeToast({ sent: false, calendar: "not_connected" }).ok).toBe(false);
  });

  it("shows conflicts, none, or the way to connect", () => {
    expect(conflictLine(null)).toBeNull();
    expect(conflictLine({ calendar: "unsupported", conflicts: [], dayEvents: [] })).toBeNull();
    expect(conflictLine({ calendar: "not_connected", conflicts: [], dayEvents: [] })?.tone).toBe("connect");
    expect(conflictLine({ calendar: "connected", conflicts: [], dayEvents: [] })).toEqual({ tone: "free", text: "No conflicts" });
    const busy = conflictLine({ calendar: "connected", conflicts: [{ start: "2026-12-20T10:00:00Z", end: "2026-12-20T11:00:00Z", allDay: false, summary: "Hiring sync", status: "busy" }], dayEvents: [] }, false);
    expect(busy?.tone).toBe("busy");
    expect(busy?.text).toMatch(/^Conflicts with: Hiring sync /);
  });

  it("checks a proposed time", () => {
    const p = proposalDefaults({ start: "2026-12-20T10:00:00Z", end: "2026-12-20T11:00:00Z" });
    expect(proposalTimes(p)).toEqual({ start: "2026-12-20T10:00:00.000Z", end: "2026-12-20T11:00:00.000Z" });
    expect(proposalTimes({ start: p.end, end: p.start })).toEqual({ problem: "The end must be after the start." });
    expect(proposalTimes({ start: "", end: p.end })).toEqual({ problem: "Pick a start and an end." });
  });

  it("names the calendar file after the event", () => {
    expect(icsFileName("Design review: Q1/Q2")).toBe("Design review Q1 Q2.ics");
    expect(icsFileName("  ")).toBe("invite.ics");
  });
});
