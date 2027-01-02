import { EntityStore } from "@postern/core";
import type { Folder, Split, ThreadSummary } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { buildItems, itemIndexOf, rowRange, viewTotal, withSearchSections } from "../src/features/mail/listModel";
import { inboxSplitsOf, savedSearchesOf } from "../src/features/mail/SavedSearches";
import { archivedRowsFor, filterArchivedSearchRows, hasFreeText, hidesArchivedSearchRows, visibleSearchResults } from "../src/features/mail/SearchResults";

const labels = { top: "Top results", rest: "All results", server: "Found on the server" };

describe("search result sections", () => {
  it("put top results above the list and server finds below it", () => {
    const items = withSearchSections(buildItems(["a", "b", "c"], 0, { pinned: "", rest: "" }), ["c"], ["x"], labels);
    expect(items.map((i) => i.key)).toEqual(["h:top", "top:c", "h:all", "a", "b", "c", "h:server", "srv:x"]);
    // The list proper wins over the "Top results" copy.
    expect(itemIndexOf(items, "c")).toBe(5);
    expect(itemIndexOf(items, "x")).toBe(7);
    // The rows on screen are counted in the list's own ids, extras left out.
    expect(rowRange(items, 0, 4)).toEqual({ first: 0, last: 1 });
    expect(rowRange(items, 0, 1)).toBeNull();
  });

  it("leave a plain list alone", () => {
    const base = buildItems(["a"], 0, { pinned: "", rest: "" });
    expect(withSearchSections(base, [], [], labels)).toBe(base);
  });

  it("filters both top and server extra results from the live store without hiding mixed conversations", () => {
    const folders = new Map<string, Folder>([["inbox", { role: "inbox" } as Folder], ["trash", { role: "trash" } as Folder], ["spam", { role: "spam" } as Folder]]);
    const ctx = { folders, spaces: new Map(), now: Date.now() };
    const row = (id: string, folderIds: string[], mailboxIds = ["work"]) => ({ id, folderIds, mailboxIds } as ThreadSummary);
    const threads = new Map([
      ["a", row("a", ["inbox"])], ["b", row("b", ["trash"])], ["c", row("c", ["inbox", "trash"])],
      ["d", row("d", ["spam"])], ["e", row("e", ["unknown", "trash"])], ["other-mailbox", row("other-mailbox", ["inbox"], ["personal"])],
    ]);
    const ids = [...threads.keys(), "deleted"];
    expect(visibleSearchResults(ids, "invoice", { mailbox: "work" }, threads, ctx)).toEqual(["a", "c", "e"]);
    expect(visibleSearchResults(ids, "invoice in:trash", { mailbox: "work" }, threads, ctx)).toEqual(["a", "b", "c", "d", "e"]);
    // Undo or rejected move: when the store restores the original summary, the extra returns.
    threads.set("b", row("b", ["inbox"]));
    expect(visibleSearchResults(ids, "invoice", { mailbox: "work" }, threads, ctx)).toContain("b");
  });

  it("only suppresses rows processed by Archive in this ordinary search, preserving explicit folders", () => {
    const store = new EntityStore();
    const row = (id: string, inInbox: boolean, messageCount = 1, messageId?: string) => ({ id, messageId, inInbox, messageCount } as ThreadSummary);
    store.upsert("thread", row("a", true));
    store.upsert("thread", row("already", false));
    store.upsert("thread", row("mixed", true, 2));
    store.upsert("messageRow", row("a", true, 1, "ma"));
    store.upsert("messageRow", row("mixed", true, 1, "m1"));
    store.upsert("messageRow", row("mixed", true, 1, "m2"));
    const thread = archivedRowsFor(store, { type: "thread.archive", id: "command-1", threadIds: ["a", "already"] });
    expect([...thread.threads]).toEqual(["a"]);
    const message = archivedRowsFor(store, { type: "message.archive", id: "command-2", messageIds: ["m1"] });
    expect([...message.messages]).toEqual(["m1"]);
    expect([...message.threads]).toEqual([]); // other message stays searchable
    expect([...archivedRowsFor(store, { type: "message.archive", id: "command-3", messageIds: ["ma"] }).threads]).toEqual(["a"]);
    const records = new Map([["command-1", thread], ["command-2", message]]);
    expect(filterArchivedSearchRows(["a", "already", "mixed"], records, store, false)).toEqual(["already", "mixed"]);
    expect(filterArchivedSearchRows(["ma", "m1", "m2"], records, store, true)).toEqual(["m2"]);
    records.delete("command-1");
    expect(filterArchivedSearchRows(["a", "already", "mixed"], records, store, false)).toEqual(["a", "already", "mixed"]);
    expect(hidesArchivedSearchRows({ view: "search", q: "invoice" })).toBe(true);
    for (const q of ["invoice in:archive", "in:all invoice", "invoice OR in:inbox", "IN:sent invoice"])
      expect(hidesArchivedSearchRows({ view: "search", q })).toBe(false);
    expect(hidesArchivedSearchRows({ view: "archive", q: "invoice" })).toBe(false);
  });

  it("rank only queries with words of their own", () => {
    expect(hasFreeText("invoice from:anna")).toBe(true);
    expect(hasFreeText("from:anna has:pdf -spam")).toBe(false);
    expect(hasFreeText("OR")).toBe(false);
    expect(hasFreeText(undefined)).toBe(false);
  });
});

describe("saved searches", () => {
  const split = (id: string, placement?: "inbox" | "sidebar", sortOrder = 0, builtin = false): Split => ({ id, name: id, builtin, enabled: true, sortOrder, placement, query: "x" });

  it("list the sidebar splits in order, and keep them out of the inbox tabs", () => {
    const all = [split("people", undefined, 0, true), split("s2", "sidebar", 5), split("tab", "inbox", 3), split("s1", "sidebar", 4)];
    expect(savedSearchesOf(all).map((s) => s.id)).toEqual(["s1", "s2"]);
    expect(inboxSplitsOf(all).map((s) => s.id)).toEqual(["people", "tab"]);
  });

  it("know their total from the counts", () => {
    const counts = { views: {}, splits: { s1: { total: 7, unread: 2 } }, mailboxes: {}, tags: {} };
    expect(viewTotal({ view: "saved:s1", counts, loaded: 3, complete: false })).toBe(7);
  });
});
