import { describe, expect, it } from "vitest";
import { mailboxFilterValue, matchesQuery, queryMailboxIds } from "../src/views";
import { setup } from "./helpers";

describe("a list filtered to several mailboxes", () => {
  it("writes a set the same way whatever the order, and reads it back", () => {
    expect(mailboxFilterValue([])).toBeUndefined();
    expect(mailboxFilterValue(["b", "a", "b"])).toBe("a,b");
    expect(queryMailboxIds("a,b")).toEqual(["a", "b"]);
    expect(queryMailboxIds("a")).toEqual(["a"]);
    expect(queryMailboxIds(undefined)).toEqual([]);
  });

  it("holds the mail of each of its mailboxes and of no other", () => {
    const ctx = setup();
    const pctx = { folders: ctx.store.all("folder"), spaces: ctx.store.all("space"), now: Date.now() };
    const inbox = ctx.hub.allSummaries().filter((t) => matchesQuery(t, { view: "inbox" }, pctx) === true);
    const boxes = [...new Set(inbox.flatMap((t) => t.mailboxIds))];
    expect(boxes.length).toBeGreaterThan(2);
    const [a, b] = boxes as [string, string];
    const set = mailboxFilterValue([b, a]);
    const got = inbox.filter((t) => matchesQuery(t, { view: "inbox", mailbox: set }, pctx) === true);
    const want = inbox.filter((t) => t.mailboxIds.includes(a) || t.mailboxIds.includes(b));
    expect(got.map((t) => t.id)).toEqual(want.map((t) => t.id));
    expect(got.length).toBeLessThan(inbox.length);
    expect(got.length).toBeGreaterThan(inbox.filter((t) => t.mailboxIds.includes(a)).length);
    ctx.client.stop();
    ctx.hub.dispose();
  });
});
