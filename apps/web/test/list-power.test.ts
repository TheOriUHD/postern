import { dateBucket } from "@postern/core";
import { DEFAULT_ACCOUNT_SETTINGS, type HubInfo } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { listParams } from "../src/app/ui";
import { dueLabel, duePresets } from "../src/features/mail/flagMenu";
import { buildItems, rowHeight, rowPositions, setSize } from "../src/features/mail/listModel";
import { longSwipeDistance, swipeAction } from "../src/features/mail/ThreadRow";
import { dateGroupLabel, orderLabels } from "../src/features/mail/ThreadList";

const labels = { pinned: "Pinned", rest: "Everything else" };
const power: Pick<HubInfo, "capabilities"> = { capabilities: ["listPower"] };

describe("list query parameters", () => {
  const s = { ...DEFAULT_ACCOUNT_SETTINGS };

  it("sends nothing to a Hub without listPower", () => {
    expect(listParams({ ...s, sortBy: "size", conversationView: false }, { capabilities: [] }, ["unread"], "inbox")).toEqual({});
    expect(listParams(s, null, ["unread"], "inbox")).toEqual({});
  });

  it("leaves out date / newest first, which is the Hub's default", () => {
    expect(listParams(s, power, [], "inbox")).toEqual({});
    expect(listParams({ ...s, sortOrder: "asc" }, power, [], "inbox")).toEqual({ sort: "date", order: "asc" });
    expect(listParams({ ...s, sortBy: "from", sortOrder: "asc" }, power, [], "inbox")).toEqual({ sort: "from", order: "asc" });
  });

  it("sends filters in one fixed order, so the same filters are the same list", () => {
    expect(listParams(s, power, ["vip", "unread"], "inbox").filter).toBe("unread,vip");
    expect(listParams(s, power, ["unread", "vip"], "inbox").filter).toBe("unread,vip");
  });

  it("asks for messages when conversations are off, except in Snoozed and Follow-ups", () => {
    const off = { ...s, conversationView: false };
    expect(listParams(off, power, [], "inbox").unit).toBe("message");
    expect(listParams(off, power, [], "snoozed").unit).toBeUndefined();
    expect(listParams(off, power, [], "followups").unit).toBeUndefined();
    expect(listParams(s, power, [], "inbox").unit).toBeUndefined();
  });
});

describe("list rows", () => {
  it("adds a date header where the bucket changes, after the pinned rows", () => {
    const group = (id: string) => (id.startsWith("t") ? { key: "today", label: "Today" } : { key: "yesterday", label: "Yesterday" });
    const items = buildItems(["p1", "t1", "t2", "y1"], 1, labels, group);
    expect(items.map((i) => i.key)).toEqual(["h:pinned", "p1", "h:today", "t1", "t2", "h:yesterday", "y1"]);
    // Without groups the pinned section is followed by "Everything else".
    expect(buildItems(["p1", "t1"], 1, labels).map((i) => i.key)).toEqual(["h:pinned", "p1", "h:rest", "t1"]);
  });

  it("numbers rows for aria-posinset, headers not counted", () => {
    const items = buildItems(["a", "b", "c"], 1, labels);
    expect(rowPositions(items)).toEqual([0, 1, 0, 2, 3]);
  });

  it("says the list size when known, -1 while more pages may load", () => {
    expect(setSize(40, undefined, true)).toBe(40);
    expect(setSize(50, 120, false)).toBe(120);
    expect(setSize(50, undefined, false)).toBe(-1);
    // A count lower than what is loaded is stale: unknown.
    expect(setSize(50, 20, false)).toBe(-1);
  });

  it("grows rows with the preview lines; compact rows stay one line", () => {
    expect(rowHeight("comfortable", 2)).toBeGreaterThan(rowHeight("comfortable", 1));
    expect(rowHeight("comfortable", 3) - rowHeight("comfortable", 2)).toBe(rowHeight("comfortable", 2) - rowHeight("comfortable", 1));
    expect(rowHeight("compact", 0)).toBe(rowHeight("compact", 3));
  });
});

describe("date group labels", () => {
  const now = new Date(2026, 11, 17, 12); // Thursday 17 Dec 2026
  const label = (d: Date) => dateGroupLabel(dateBucket(d, now, 1), now);
  it("names the buckets", () => {
    expect(label(new Date(2026, 11, 17, 8))).toBe("Today");
    expect(label(new Date(2026, 11, 16, 8))).toBe("Yesterday");
    expect(label(new Date(2026, 11, 14, 8))).toBe("This week");
    expect(label(new Date(2026, 11, 9, 8))).toBe("Last week");
    expect(label(new Date(2026, 11, 2, 8))).toBe("Earlier this month");
    expect(label(new Date(2026, 9, 2, 8))).toMatch(/October/);
    expect(label(new Date(2026, 9, 2, 8))).not.toMatch(/2026/);
    expect(label(new Date(2026, 0, 2, 8))).toMatch(/January/);
    expect(label(new Date(2025, 11, 20, 8))).toBe("2025");
    // Months of last year, while still within a year: with the year.
    const march = new Date(2026, 2, 10, 12);
    expect(dateGroupLabel(dateBucket(new Date(2025, 9, 2, 8), march, 1), march)).toBe("October 2025");
    expect(label(new Date(2023, 3, 2, 8))).toBe("2023");
  });

  it("words the order for each sort", () => {
    expect(orderLabels("date")).toEqual({ desc: "Newest first", asc: "Oldest first" });
    expect(orderLabels("subject")).toEqual({ asc: "A to Z", desc: "Z to A" });
    expect(orderLabels("size")).toEqual({ desc: "Largest first", asc: "Smallest first" });
  });
});

describe("flag due dates", () => {
  const at = (y: number, m: number, d: number, h = 10) => new Date(y, m, d, h);

  it("offers today, tomorrow, this Friday and next Friday at 17:00", () => {
    const p = duePresets(at(2026, 11, 15)); // Tuesday 10:00
    expect(p.map((x) => x.id)).toEqual(["today", "tomorrow", "thisWeek", "nextWeek"]);
    expect(p.map((x) => x.date.getDate())).toEqual([15, 16, 18, 25]);
    expect(p.every((x) => x.date.getHours() === 17 && x.date.getMinutes() === 0)).toBe(true);
  });

  it("drops today after 17:00 and this week when Friday is tomorrow or past", () => {
    expect(duePresets(at(2026, 11, 17, 18)).map((x) => x.id)).toEqual(["tomorrow", "nextWeek"]); // Thursday evening
    const sat = duePresets(at(2026, 11, 19));
    expect(sat.map((x) => x.id)).toEqual(["today", "tomorrow", "nextWeek"]);
    expect(sat.at(-1)!.date.getDate()).toBe(25);
  });

  it("labels due dates and marks overdue ones", () => {
    const now = at(2026, 11, 15, 12);
    expect(dueLabel(at(2026, 11, 15, 17).toISOString(), now, "en-US")).toEqual({ text: "Due today", overdue: false });
    expect(dueLabel(at(2026, 11, 15, 9).toISOString(), now, "en-US")).toEqual({ text: "Due today", overdue: true });
    expect(dueLabel(at(2026, 11, 16, 17).toISOString(), now, "en-US").text).toBe("Due tomorrow");
    expect(dueLabel(at(2026, 11, 18, 17).toISOString(), now, "en-US").text).toBe("Due Fri");
    expect(dueLabel(at(2026, 11, 10, 17).toISOString(), now, "en-US")).toEqual({ text: "Due Dec 10", overdue: true });
  });
});

describe("swipes", () => {
  const ctx = { swipeLeft: "archive", swipeRight: "read", swipeLeftLong: "trash", swipeRightLong: "same" } as const;
  it("does the long action on a long swipe, the short one when it is 'same'", () => {
    expect(swipeAction("left", false, ctx)).toBe("archive");
    expect(swipeAction("left", true, ctx)).toBe("trash");
    expect(swipeAction("right", true, ctx)).toBe("read");
  });
  it("needs at least 180 px, or most of a wide row", () => {
    expect(longSwipeDistance(300)).toBe(180);
    expect(longSwipeDistance(800)).toBeCloseTo(440);
  });
});
