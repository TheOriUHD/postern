import type { ThreadSummary } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { FakeHub } from "../src/fake";
import { contrastRatio, readableTextColor, relativeLuminance } from "../src/util/contrast";
import { dateBucket, localeWeekStart } from "../src/util/dateGroups";
import { snoozePresets } from "../src/util/snooze";
import { compareThreads, filterValue, matchesQuery, parseFilters } from "../src/views";
import { apiFor, setup, until } from "./helpers";

const cmdId = () => Math.random().toString(36).slice(2);

describe("snooze presets with the user's times", () => {
  // Wednesday 2026-11-04 10:30.
  const NOW = new Date(2026, 10, 4, 10, 30);
  const times = { morning: "07:15", evening: "20:00", weekend: "sun", weekendTime: "10:30" } as const;

  it("uses morning, evening and the weekend day and time", () => {
    const p = snoozePresets(NOW, times);
    const by = (id: string) => p.find((x) => x.id === id)!.date;
    expect([by("tomorrow").getHours(), by("tomorrow").getMinutes()]).toEqual([7, 15]);
    expect(by("thisEvening").getHours()).toBe(20);
    expect(by("thisWeekend").getDay()).toBe(0);
    expect([by("thisWeekend").getHours(), by("thisWeekend").getMinutes()]).toEqual([10, 30]);
    expect(by("nextWeek").getDay()).toBe(1);
    expect(by("nextWeek").getHours()).toBe(7);
    expect(by("nextMonth").getHours()).toBe(7);
  });

  it("keeps the defaults without times, and ignores broken ones", () => {
    const def = snoozePresets(NOW);
    expect(def.find((x) => x.id === "tomorrow")!.date.getHours()).toBe(8);
    const broken = snoozePresets(NOW, { morning: "soon", evening: "25:99", weekend: "sat", weekendTime: "" });
    expect(broken.find((x) => x.id === "tomorrow")!.date.getHours()).toBe(8);
    expect(broken.find((x) => x.id === "thisEvening")!.date.getHours()).toBe(18);
  });

  it("offers this evening only while it is more than an hour away", () => {
    expect(snoozePresets(new Date(2026, 10, 4, 19, 30), times).map((x) => x.id)).not.toContain("thisEvening");
    expect(snoozePresets(new Date(2026, 10, 4, 18, 30), times).map((x) => x.id)).toContain("thisEvening");
  });
});

describe("date buckets", () => {
  const now = new Date(2026, 11, 17, 12); // Thursday
  const kind = (d: Date, ws = 1) => dateBucket(d, now, ws).kind;

  it("sorts dates into today, yesterday, this week, last week, this month, months and years", () => {
    expect(kind(new Date(2026, 11, 17, 0, 5))).toBe("today");
    expect(kind(new Date(2026, 11, 16, 23))).toBe("yesterday");
    expect(kind(new Date(2026, 11, 14, 9))).toBe("thisWeek"); // Monday
    expect(kind(new Date(2026, 11, 13, 9))).toBe("lastWeek"); // Sunday before
    expect(kind(new Date(2026, 11, 7, 9))).toBe("lastWeek");
    expect(kind(new Date(2026, 11, 2, 9))).toBe("thisMonth");
    expect(dateBucket(new Date(2026, 6, 2), now).key).toBe("m:2026-6");
    expect(dateBucket(new Date(2024, 6, 2), now)).toMatchObject({ kind: "year", key: "y:2024" });
  });

  it("starts the week on Sunday where the locale does", () => {
    // Sunday 13 Dec: last week with Monday weeks, this week with Sunday weeks.
    expect(kind(new Date(2026, 11, 13, 9), 0)).toBe("thisWeek");
    expect(localeWeekStart("en-US")).toBe(0);
    expect(localeWeekStart("de-DE")).toBe(1);
  });

  it("puts a future date (a clock off by a bit) under today", () => {
    expect(kind(new Date(2026, 11, 17, 18))).toBe("today");
  });
});

describe("tag chip contrast", () => {
  it("computes WCAG contrast", () => {
    expect(contrastRatio("#000000", "#ffffff")).toBeCloseTo(21, 0);
    expect(contrastRatio("#777777", "#777777")).toBeCloseTo(1, 5);
    expect(relativeLuminance([255, 255, 255])).toBeCloseTo(1, 5);
  });

  it("picks dark or light text that reads at 4.5:1 or better", () => {
    for (const bg of ["#ff3b30", "#ff9500", "#ffcc00", "#34c759", "#007aff", "#af52de", "#8e8e93", "#3b6cf6", "#17181c", "#ffffff", "#f5e663", "#0e7490", "#abc"]) {
      const fg = readableTextColor(bg)!;
      expect(fg, bg).toMatch(/^#/);
      expect(contrastRatio(fg, bg), `${fg} on ${bg}`).toBeGreaterThanOrEqual(4.5 - 1e-9);
    }
    expect(readableTextColor("#ffcc00")).toBe("#1c1c1e");
    expect(readableTextColor("#17181c")).toBe("#ffffff");
    expect(readableTextColor("var(--accent)")).toBeNull();
  });
});

describe("quick filters and sorting (client side)", () => {
  const t = (p: Partial<ThreadSummary>): ThreadSummary =>
    ({
      id: p.id ?? "t",
      subject: "",
      snippet: "",
      participants: [],
      lastFrom: { email: "a@x" },
      lastMessageAt: "2026-12-01T10:00:00Z",
      messageCount: 1,
      unreadCount: 0,
      draftCount: 0,
      flagged: false,
      pinned: false,
      muted: false,
      hasAttachments: false,
      isVip: false,
      inInbox: true,
      folderIds: [],
      mailboxIds: [],
      tagIds: [],
      ...p,
    }) as ThreadSummary;

  it("writes filters in one order and reads them back", () => {
    expect(filterValue(["vip", "unread", "flagged"])).toBe("unread,flagged,vip");
    expect(filterValue([])).toBeUndefined();
    expect(parseFilters("vip,unread,bogus")).toEqual(["vip", "unread"]);
  });

  it("ANDs filters on top of the view", () => {
    const q = { view: "inbox" as const, filter: "unread,flagged" };
    const ctx = { folders: new Map(), spaces: new Map() } as unknown as Parameters<typeof matchesQuery>[2];
    expect(matchesQuery(t({ unreadCount: 1, flagged: true }), q, ctx)).not.toBe(false);
    expect(matchesQuery(t({ unreadCount: 1 }), q, ctx)).toBe(false);
    expect(matchesQuery(t({ flagged: true }), q, ctx)).toBe(false);
  });

  it("sorts by sender, subject and size, newest first on ties", () => {
    const a = t({ id: "a", lastFrom: { email: "zed@x", name: "Anna" }, subject: "Re: banana", size: 10, lastMessageAt: "2026-12-01T10:00:00Z" });
    const b = t({ id: "b", lastFrom: { email: "bob@x" }, subject: "apple", size: 30, lastMessageAt: "2026-12-02T10:00:00Z" });
    const c = t({ id: "c", lastFrom: { email: "bob@x" }, subject: "Cherry", size: 20, lastMessageAt: "2026-12-03T10:00:00Z" });
    const ids = (sort: "from" | "subject" | "size" | "date", order: "asc" | "desc") => [a, b, c].sort((x, y) => compareThreads(x, y, { view: "inbox", sort, order })).map((x) => x.id);
    expect(ids("from", "asc")).toEqual(["a", "c", "b"]); // anna, bob (newest first), bob
    expect(ids("subject", "asc")).toEqual(["b", "a", "c"]); // apple, banana (Re: dropped), cherry
    expect(ids("subject", "desc")).toEqual(["c", "a", "b"]);
    expect(ids("size", "desc")).toEqual(["b", "c", "a"]);
    expect(ids("date", "asc")).toEqual(["a", "b", "c"]);
    expect(ids("date", "desc")).toEqual(["c", "b", "a"]);
  });
});

describe("FakeHub list power", () => {
  async function signedIn() {
    const hub = new FakeHub({ start: "signedIn" });
    const api = apiFor(hub);
    return { hub, api };
  }

  async function all(api: ReturnType<typeof apiFor>, q: Parameters<ReturnType<typeof apiFor>["threads"]["list"]>[0]) {
    const out: ThreadSummary[] = [];
    let cursor: string | undefined;
    for (let i = 0; i < 50; i++) {
      const page = await api.threads.list({ ...q, ...(cursor ? { cursor } : {}), limit: 7 });
      out.push(...page.threads);
      if (!page.nextCursor) break;
      cursor = page.nextCursor;
    }
    return out;
  }

  it("offers listPower", async () => {
    const { api } = await signedIn();
    const info = await api.info();
    expect(info.capabilities).toContain("listPower");
  });

  it("sorts every page the same way as one long list", async () => {
    const { api } = await signedIn();
    for (const [sort, order] of [["from", "asc"], ["subject", "desc"], ["size", "desc"], ["date", "asc"]] as const) {
      const paged = await all(api, { view: "all", sort, order });
      const sorted = [...paged].sort((x, y) => compareThreads(x, y, { view: "all", sort, order }));
      expect(paged.map((x) => x.id), `${sort} ${order}`).toEqual(sorted.map((x) => x.id));
      expect(new Set(paged.map((x) => x.id)).size).toBe(paged.length);
    }
  });

  it("filters by unread, flagged and attachments together", async () => {
    const { api } = await signedIn();
    const everything = await all(api, { view: "all" });
    const unread = await all(api, { view: "all", filter: "unread" });
    expect(unread.length).toBeGreaterThan(0);
    expect(unread.every((x) => x.unreadCount > 0)).toBe(true);
    expect(unread.length).toBe(everything.filter((x) => x.unreadCount > 0).length);
    const both = await all(api, { view: "all", filter: "unread,attachments" });
    expect(both.every((x) => x.unreadCount > 0 && x.hasAttachments)).toBe(true);
    const flagged = await all(api, { view: "all", filter: "flagged" });
    expect(flagged.every((x) => x.flagged)).toBe(true);
  });

  it("lists one row per message, newest first, keyed by message id", async () => {
    const { api } = await signedIn();
    const rows = await all(api, { view: "all", unit: "message" });
    const threads = await all(api, { view: "all" });
    expect(rows.length).toBeGreaterThan(threads.length);
    expect(rows.every((r) => !!r.messageId && r.messageCount === 1)).toBe(true);
    expect(new Set(rows.map((r) => r.messageId)).size).toBe(rows.length);
    const times = rows.map((r) => Date.parse(r.lastMessageAt));
    expect([...times].sort((a, b) => b - a)).toEqual(times);
  });

  it("refuses an unknown sort", async () => {
    const { api } = await signedIn();
    await expect(api.threads.list({ view: "inbox", sort: "colour" as never })).rejects.toBeTruthy();
  });

  it("keeps a flag's colour and due date, and drops them when unflagged", async () => {
    const { api } = await signedIn();
    const [first] = (await api.threads.list({ view: "inbox" })).threads;
    const id = first!.id;
    const due = "2026-12-24T16:00:00.000Z";
    await api.commands([{ id: cmdId(), type: "thread.flag", threadIds: [id], flagged: true, color: 4, dueAt: due }]);
    let th = (await api.threads.get(id)).thread;
    expect([th.flagged, th.flagColor, th.flagDueAt]).toEqual([true, 4, due]);
    await api.commands([{ id: cmdId(), type: "thread.flag", threadIds: [id], flagged: true, dueAt: null }]);
    th = (await api.threads.get(id)).thread;
    expect([th.flagColor, th.flagDueAt]).toEqual([4, undefined]);
    await api.commands([{ id: cmdId(), type: "thread.flag", threadIds: [id], flagged: false }]);
    th = (await api.threads.get(id)).thread;
    expect([th.flagged, th.flagColor, th.flagDueAt]).toEqual([false, undefined, undefined]);
  });

  it("empties the Trash and says how many conversations went", async () => {
    const { api } = await signedIn();
    const ids = (await api.threads.list({ view: "inbox" })).threads.slice(0, 2).map((x) => x.id);
    await api.commands([{ id: cmdId(), type: "thread.trash", threadIds: ids }]);
    expect((await all(api, { view: "trash" })).length).toBeGreaterThanOrEqual(2);
    const res = await api.commands([{ id: cmdId(), type: "view.empty", view: "trash" }]);
    expect(res.results[0]!.ok).toBe(true);
    expect((res.results[0] as { data?: { count?: number } }).data?.count).toBeGreaterThanOrEqual(2);
    expect(await all(api, { view: "trash" })).toEqual([]);
  });
});

describe("message lists in the client", () => {
  it("keys rows by message, keeps them out of conversations, and shows conversation tags at once", async () => {
    const s = setup();
    await s.client.start();
    const q = { view: "inbox" as const, unit: "message" as const };
    const unsub = s.client.cache.subscribe(q, () => undefined);
    try {
      await until(() => s.client.cache.getState(q).loaded);
      const ids = s.client.cache.getState(q).ids;
      expect(ids.length).toBeGreaterThan(0);
      const row = s.store.get("messageRow", ids[0]!)!;
      expect(row.messageId).toBe(ids[0]);
      // The conversation list's cache is untouched by message rows.
      expect(s.store.get("thread", ids[0]!)).toBeUndefined();
      const tag = [...s.store.all("tag").values()][0]!;
      const had = row.tagIds.includes(tag.id);
      s.client.commands.tag([row.id], tag.id, !had);
      await until(() => s.store.get("messageRow", ids[0]!)!.tagIds.includes(tag.id) === !had);
    } finally {
      unsub();
      s.client.stop();
      s.hub.dispose();
    }
  });
});
