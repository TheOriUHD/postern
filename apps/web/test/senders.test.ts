import type { Sender } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { parkedMailLocation } from "../src/app/ui";
import { SETTINGS_SECTIONS } from "../src/features/settings/sections";
import { changeMessage, clearChanges, filterCounts, hasSetting, inverseChange, matchesQuery, screenDecision, sendersToTake, visibleSenders } from "../src/features/settings/senderModel";

const at = "2026-11-01T10:00:00Z";
function sender(email: string, patch: Partial<Sender> = {}): Sender {
  return { id: `snd_${email}`, email, vip: false, blocked: false, allowImages: false, screening: "none", updatedAt: at, ...patch };
}

const ann = sender("ann@example.com", { vip: true });
const bob = sender("Bob@Spam.example", { blocked: true });
const cat = sender("cat@news.example", { allowImages: true });
const dan = sender("dan@example.org", { screening: "blocked" });
const eve = sender("eve@example.org", { screening: "allowed", vip: true });
const fay = sender("fay@example.net", { screening: "pending" });
const gus = sender("gus@example.net");
const all = [gus, eve, dan, cat, bob, ann, fay];

describe("Settings → Senders (W-037)", () => {
  it("lists only senders with something set: VIP, blocked, images, or a Screener decision", () => {
    expect(all.filter(hasSetting).map((s) => s.email)).toEqual(["eve@example.org", "dan@example.org", "cat@news.example", "Bob@Spam.example", "ann@example.com"]);
    // Still waiting in the Screener is not a decision.
    expect(screenDecision(fay)).toBeNull();
    expect(screenDecision(dan)).toBe("block");
    expect(screenDecision(eve)).toBe("allow");
  });

  it("sorts by address, ignoring case, and filters by kind", () => {
    expect(visibleSenders(all).map((s) => s.email)).toEqual(["ann@example.com", "Bob@Spam.example", "cat@news.example", "dan@example.org", "eve@example.org"]);
    expect(visibleSenders(all, { filter: "vip" }).map((s) => s.email)).toEqual(["ann@example.com", "eve@example.org"]);
    expect(visibleSenders(all, { filter: "blocked" }).map((s) => s.email)).toEqual(["Bob@Spam.example"]);
    expect(visibleSenders(all, { filter: "images" }).map((s) => s.email)).toEqual(["cat@news.example"]);
    expect(visibleSenders(all, { filter: "screened" }).map((s) => s.email)).toEqual(["dan@example.org", "eve@example.org"]);
    expect(filterCounts(all)).toEqual({ all: 5, vip: 2, blocked: 1, images: 1, screened: 2 });
  });

  it("searches every word in the address, case-insensitively", () => {
    expect(matchesQuery(bob, "spam")).toBe(true);
    expect(matchesQuery(bob, "BOB example")).toBe(true);
    expect(matchesQuery(bob, "bob news")).toBe(false);
    expect(visibleSenders(all, { query: "example.org" }).map((s) => s.email)).toEqual(["dan@example.org", "eve@example.org"]);
    expect(visibleSenders(all, { query: "  " })).toHaveLength(5);
  });

  it("keeps a row that was cleared on this visit, so it doesn't vanish under the pointer", () => {
    const cleared = sender("ann@example.com");
    expect(visibleSenders([cleared])).toEqual([]);
    expect(visibleSenders([cleared], { keep: new Set([cleared.id]) })).toEqual([cleared]);
  });

  it("takes only new or newer senders from the Hub: a change made here a moment ago wins", () => {
    const local = new Map([[ann.id, { ...ann, vip: false, updatedAt: "2026-11-02T00:00:00Z" }]]);
    const fetched = [ann, { ...bob, updatedAt: at }];
    expect(sendersToTake(local, fetched).map((s) => s.email)).toEqual(["Bob@Spam.example"]);
    expect(sendersToTake(local, [{ ...ann, updatedAt: "2026-11-03T00:00:00Z" }])).toHaveLength(1);
  });

  it("undoes each change by setting back what was there before", () => {
    expect(inverseChange({ kind: "vip", on: false }, ann)).toEqual({ kind: "vip", on: true });
    expect(inverseChange({ kind: "blocked", on: false }, bob)).toEqual({ kind: "blocked", on: true });
    expect(inverseChange({ kind: "images", on: false }, cat)).toEqual({ kind: "images", on: true });
    // The Screener can only switch decisions.
    expect(inverseChange({ kind: "screen", decision: "allow" }, dan)).toEqual({ kind: "screen", decision: "block" });
    expect(inverseChange({ kind: "screen", decision: "block" }, eve)).toEqual({ kind: "screen", decision: "allow" });
    expect(inverseChange({ kind: "screen", decision: "block" }, gus)).toEqual({ kind: "screen", decision: "allow" });
    expect(inverseChange({ kind: "screen", decision: "allow" }, gus)).toBeNull();
  });

  it("Clear switches off VIP, Blocked and Always show images, and leaves the Screener decision", () => {
    expect(clearChanges(sender("x@y.z", { vip: true, blocked: true, allowImages: true, screening: "blocked" }))).toEqual([
      { kind: "vip", on: false },
      { kind: "blocked", on: false },
      { kind: "images", on: false },
    ]);
    expect(clearChanges(dan)).toEqual([]);
  });

  it("says what changed, with the names used everywhere else", () => {
    expect(changeMessage({ kind: "vip", on: true })).toBe("{email} is now a VIP");
    expect(changeMessage({ kind: "vip", on: false })).toBe("{email} is no longer a VIP");
    expect(changeMessage({ kind: "blocked", on: true })).toBe("Blocked {email}. Their mail goes to Spam from now on.");
    expect(changeMessage({ kind: "screen", decision: "block" })).toBe("{email} is screened out");
  });

  it("is a settings section, so it is in the navigation, the palette and the window title", () => {
    const s = SETTINGS_SECTIONS.find((x) => x.id === "senders");
    expect(s).toMatchObject({ label: "Senders", group: "Mail" });
    expect(s?.keywords).toMatch(/vip/);
    expect(s?.keywords).toMatch(/blocked/);
  });
});

describe("the mail screen is mounted from sign-in on (W-019: New message on Settings)", () => {
  it("parks it at the last mail location, with its search", () => {
    expect(parkedMailLocation("/mail/search?q=invoice")).toMatchObject({ pathname: "/mail/search", search: "?q=invoice", hash: "" });
    expect(parkedMailLocation("/mail/inbox/thread-42")).toMatchObject({ pathname: "/mail/inbox/thread-42", search: "" });
  });

  it("falls back to the Inbox for anything that isn't a mail view", () => {
    expect(parkedMailLocation("/settings/senders")).toMatchObject({ pathname: "/mail/inbox", search: "" });
    expect(parkedMailLocation("/mail")).toMatchObject({ pathname: "/mail/inbox" });
    expect(parkedMailLocation("/mail/inbox?")).toMatchObject({ pathname: "/mail/inbox", search: "" });
  });
});
