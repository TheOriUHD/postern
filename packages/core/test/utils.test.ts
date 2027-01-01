import { describe, expect, it, vi } from "vitest";
import { formatAddress, initials, parseAddress, parseAddressList } from "../src/util/address";
import { formatBytes, formatFutureDate, formatListDate, formatRelative, formatTime, setNumberLocale } from "../src/util/dates";
import { parseMailto } from "../src/util/mailto";
import { mentionsAttachment } from "../src/util/compose";
import { buildQuery, currentToken, replaceCurrentToken, tokenizeQuery } from "../src/util/query";
import { parseSnooze, snoozePresets } from "../src/util/snooze";

// Wednesday 2026-11-04 10:30 local time.
const NOW = new Date(2026, 10, 4, 10, 30, 0);

describe("snooze parsing", () => {
  it("parses day + time expressions", () => {
    const d = parseSnooze("tomorrow 9am", NOW)!;
    expect(d.getDate()).toBe(5);
    expect(d.getHours()).toBe(9);
    expect(d.getMinutes()).toBe(0);
  });

  it("defaults day-only expressions to 8:00", () => {
    const d = parseSnooze("next monday", NOW)!;
    expect(d.getDay()).toBe(1);
    expect(d > NOW).toBe(true);
    expect(d.getHours()).toBe(8);
    const t = parseSnooze("tomorrow", NOW)!;
    expect(t.getDate()).toBe(5);
    expect(t.getHours()).toBe(8);
  });

  it("parses relative offsets", () => {
    const d = parseSnooze("in 3 days", NOW)!;
    expect(d.getDate()).toBe(7);
    expect(d.getHours()).toBe(8);
    const h = parseSnooze("in 2 hours", NOW)!;
    expect(h.getTime() - NOW.getTime()).toBe(2 * 3600_000);
  });

  it("handles weekday names and explicit times", () => {
    const d = parseSnooze("friday at 5pm", NOW)!;
    expect(d.getDay()).toBe(5);
    expect(d.getHours()).toBe(17);
  });

  it("rejects garbage and the past", () => {
    expect(parseSnooze("banana", NOW)).toBeNull();
    expect(parseSnooze("", NOW)).toBeNull();
    expect(parseSnooze("yesterday 9am", NOW)).toBeNull();
  });

  it("offers sensible presets", () => {
    const p = snoozePresets(NOW);
    const ids = p.map((x) => x.id);
    expect(ids).toEqual(["laterToday", "thisEvening", "tomorrow", "thisWeekend", "nextWeek", "nextMonth"]);
    expect(p.find((x) => x.id === "laterToday")!.date.getHours()).toBe(13);
    expect(p.find((x) => x.id === "thisWeekend")!.date.getDay()).toBe(6);
    expect(p.find((x) => x.id === "nextWeek")!.date.getDay()).toBe(1);
    const evening = snoozePresets(new Date(2026, 10, 4, 20, 0));
    expect(evening.map((x) => x.id)).not.toContain("laterToday");
    expect(evening.map((x) => x.id)).not.toContain("thisEvening");
    const saturday = snoozePresets(new Date(2026, 10, 7, 9, 0));
    expect(saturday.map((x) => x.id)).not.toContain("thisWeekend");
    // On Sunday, "Next week" must not collapse onto "Tomorrow" (Monday).
    const sunday = snoozePresets(new Date(2026, 10, 8, 9, 0));
    const tomorrow = sunday.find((x) => x.id === "tomorrow")!.date;
    const nextWeek = sunday.find((x) => x.id === "nextWeek")!.date;
    expect(nextWeek.getDay()).toBe(1);
    expect(nextWeek.getTime() - tomorrow.getTime()).toBe(7 * 86400_000);
  });
});

describe("date formatting", () => {
  it("formats list dates relative to now", () => {
    expect(formatListDate(new Date(2026, 10, 4, 8, 5), { now: NOW, timeFormat: "24h", locale: "en-GB" })).toBe("08:05");
    expect(formatListDate(new Date(2026, 10, 3, 8, 5), { now: NOW, locale: "en" })).toBe("Yesterday");
    expect(formatListDate(new Date(2026, 10, 1, 8, 5), { now: NOW, locale: "en" })).toBe("Sun");
    expect(formatListDate(new Date(2026, 2, 4), { now: NOW, locale: "en" })).toBe("Mar 4");
    expect(formatListDate(new Date(2024, 2, 4), { now: NOW, locale: "en" })).toBe("Mar 4, 2024");
  });

  it("respects the 12h/24h preference", () => {
    const d = new Date(2026, 10, 4, 15, 7);
    expect(formatTime(d, { timeFormat: "24h", locale: "en-US" })).toBe("15:07");
    expect(formatTime(d, { timeFormat: "12h", locale: "en-US" })).toMatch(/^3:07\sPM$/);
  });

  it("formats future dates for snooze labels", () => {
    expect(formatFutureDate(new Date(2026, 10, 5, 8, 0), { now: NOW, timeFormat: "24h", locale: "en" })).toBe("Tomorrow, 08:00");
  });

  it("degrades gracefully without Intl.RelativeTimeFormat (Hermes)", () => {
    const original = Intl.RelativeTimeFormat;
    (Intl as { RelativeTimeFormat?: unknown }).RelativeTimeFormat = undefined;
    try {
      expect(formatListDate(new Date(2026, 10, 3, 8, 5), { now: NOW, locale: "en" })).toBe("Yesterday");
      expect(formatFutureDate(new Date(2026, 10, 5, 8, 0), { now: NOW, timeFormat: "24h", locale: "en" })).toBe("Tomorrow, 08:00");
      expect(formatRelative(new Date(NOW.getTime() - 3 * 3600_000), { now: NOW })).toBe("3 hours ago");
    } finally {
      (Intl as { RelativeTimeFormat?: unknown }).RelativeTimeFormat = original;
    }
  });

  it("formats sizes", () => {
    expect(formatBytes(500)).toBe("500 B");
    expect(formatBytes(1536)).toBe("1.5 KB");
    expect(formatBytes(3_120_000)).toBe("3.0 MB");
    setNumberLocale("de-DE");
    expect(formatBytes(1_258_291)).toBe("1,2 MB");
    setNumberLocale(undefined);
  });
});

describe("addresses", () => {
  it("parses and formats", () => {
    expect(parseAddress("Ada Lovelace <ada@example.com>")).toEqual({ name: "Ada Lovelace", email: "ada@example.com" });
    expect(parseAddress('"Lovelace, Ada" <ada@example.com>')).toEqual({ name: "Lovelace, Ada", email: "ada@example.com" });
    expect(parseAddress("ada@example.com")).toEqual({ email: "ada@example.com" });
    expect(parseAddress("not an email")).toBeNull();
    expect(formatAddress({ name: "Lovelace, Ada", email: "ada@example.com" })).toBe('"Lovelace, Ada" <ada@example.com>');
    const list = parseAddressList('"Lovelace, Ada" <ada@example.com>, bob@example.com; nope');
    expect(list.valid.map((a) => a.email)).toEqual(["ada@example.com", "bob@example.com"]);
    expect(list.invalid).toEqual(["nope"]);
    expect(initials({ name: "Grace Brewster Hopper", email: "g@h.io" })).toBe("GH");
  });
});

describe("pasted addresses", () => {
  const emails = (s: string) => parseAddressList(s).valid.map((a) => a.email);

  it("drops spaces, invisible characters and wrappers", () => {
    for (const s of ["   jane@example.test", "\u00a0\u200bjane@example.test \n", "\tjane@example.test, ", "jane@example.test.", "<jane@example.test>", "<jane@example.test", "mailto:jane@example.test?subject=Hi"]) {
      expect(parseAddressList(s)).toEqual({ valid: [{ email: "jane@example.test" }], invalid: [] });
    }
  });

  it("keeps addresses with only a space between them", () => {
    expect(emails('"Shah, Priya" <priya@x.test>  sam@x.test')).toEqual(["priya@x.test", "sam@x.test"]);
    expect(emails("Ann <a@x.test> Ben <b@x.test>")).toEqual(["a@x.test", "b@x.test"]);
    expect(emails("a@x.test Bob <b@x.test>")).toEqual(["a@x.test", "b@x.test"]);
    expect(parseAddressList("jane@x.test <jane@x.test>").valid).toEqual([{ email: "jane@x.test" }]);
  });

  it("keeps names and splits lists", () => {
    expect(parseAddressList("  Jane Doe <jane@example.test> ").valid).toEqual([{ name: "Jane Doe", email: "jane@example.test" }]);
    expect(parseAddressList("Doe, Jane <jane@example.test>").valid).toEqual([{ name: "Doe, Jane", email: "jane@example.test" }]);
    expect(emails("a@x.test, b@x.test; c@x.test\nd@x.test e@x.test")).toEqual(["a@x.test", "b@x.test", "c@x.test", "d@x.test", "e@x.test"]);
    expect(parseAddressList(" jane ")).toEqual({ valid: [], invalid: ["jane"] });
    expect(parseAddressList("Jane, bob@x.test")).toEqual({ valid: [{ email: "bob@x.test" }], invalid: ["Jane"] });
  });
});

describe("mailto", () => {
  it("parses recipients and headers", () => {
    const m = parseMailto("mailto:ada@example.com,bob@example.com?cc=carol@example.com&subject=Hello%20there&body=Line%201%0D%0ALine%202")!;
    expect(m.to.map((a) => a.email)).toEqual(["ada@example.com", "bob@example.com"]);
    expect(m.cc.map((a) => a.email)).toEqual(["carol@example.com"]);
    expect(m.subject).toBe("Hello there");
    expect(m.body).toBe("Line 1\nLine 2");
    expect(parseMailto("https://example.com")).toBeNull();
  });

  it("detects missing attachments outside quoted text", () => {
    expect(mentionsAttachment("<p>See the attached report</p>")).toBe(true);
    expect(mentionsAttachment("<p>Thanks!</p><blockquote>attached is the file</blockquote>")).toBe(false);
  });
});

describe("query helpers", () => {
  it("tokenizes operators, phrases, negation and OR", () => {
    const t = tokenizeQuery('from:alice "quarterly report" -is:read OR has:attachment');
    expect(t.map((x) => [x.op ?? "", x.value, x.negated, !!x.or])).toEqual([
      ["from", "alice", false, false],
      ["", "quarterly report", false, false],
      ["is", "read", true, false],
      ["", "OR", false, true],
      ["has", "attachment", false, false],
    ]);
  });

  it("builds queries and completes tokens", () => {
    expect(buildQuery({ from: "Ada Lovelace", hasAttachment: true, text: "budget" })).toBe('from:"Ada Lovelace" has:attachment budget');
    expect(currentToken("from:ali")).toEqual({ start: 0, text: "from:ali" });
    expect(replaceCurrentToken("budget fr", "from:")).toBe("budget from:");
    expect(replaceCurrentToken("budget from:al", "from:alice@x.com")).toBe("budget from:alice@x.com ");
  });
});

describe("snooze parser is loaded on demand (W-093, M-061)", () => {
  it("understands the common phrases before the full parser has arrived, with the same result", async () => {
    vi.resetModules();
    const fresh = await import("../src/util/snooze");
    expect(fresh.snoozeParserReady()).toBe(false);
    const phrases = ["tomorrow 9am", "tomorrow", "next monday", "in 3 days", "in 2 hours", "in 45 minutes", "friday at 5pm", "friday", "dec 24", "dec 24 3pm", "24 dec", "today 6pm", "next week", "2026-12-24", "banana", "yesterday 9am", ""];
    const basic = phrases.map((p) => fresh.parseSnooze(p, NOW)?.toString() ?? null);
    expect(fresh.snoozeParserReady()).toBe(false); // still the built-in one: nothing was awaited
    expect(basic.slice(0, 3)).toEqual([new Date(2026, 10, 5, 9, 0).toString(), new Date(2026, 10, 5, 8, 0).toString(), new Date(2026, 10, 9, 8, 0).toString()]);
    expect(basic.slice(-3)).toEqual([null, null, null]);

    await fresh.loadSnoozeParser();
    expect(fresh.snoozeParserReady()).toBe(true);
    const full = phrases.map((p) => fresh.parseSnooze(p, NOW)?.toString() ?? null);
    expect(basic).toEqual(full);
    // Only the full parser knows the rarer forms.
    expect(fresh.parseSnooze("the day after tomorrow at noon", NOW)?.getDate()).toBe(6);
    expect((await fresh.parseSnoozeAsync("in two weeks", NOW))?.getDate()).toBe(18);
  });

  it("showing presets starts loading the parser", async () => {
    vi.resetModules();
    const fresh = await import("../src/util/snooze");
    fresh.snoozePresets(NOW);
    await fresh.loadSnoozeParser();
    expect(fresh.snoozeParserReady()).toBe(true);
  });
});

describe("date formatters are reused (M-053)", () => {
  it("builds each Intl formatter once, not once per row", () => {
    const Original = Intl.DateTimeFormat;
    let made = 0;
    (Intl as { DateTimeFormat: unknown }).DateTimeFormat = function (this: unknown, ...args: ConstructorParameters<typeof Intl.DateTimeFormat>) {
      made++;
      return new Original(...args);
    };
    try {
      const out = new Set<string>();
      for (let i = 0; i < 300; i++) {
        out.add(formatListDate(new Date(2026, 10, 4 - (i % 40), 8, i % 60), { now: NOW, locale: "fr-CA", timeFormat: "24h" }));
        out.add(formatFutureDate(new Date(2026, 10, 5 + (i % 20), 8, 0), { now: NOW, locale: "fr-CA", timeFormat: "24h" }));
      }
      expect(out.size).toBeGreaterThan(40);
      expect(made).toBeLessThanOrEqual(5);
    } finally {
      (Intl as { DateTimeFormat: unknown }).DateTimeFormat = Original;
    }
  });
});
