import type { Counts } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import {
  afterRemoval,
  anchoredScrollTop,
  buildItems,
  emptyKind,
  extendSelection,
  HEADER_HEIGHT,
  itemIndexOf,
  markAllReadPlan,
  itemOffset,
  keptSelection,
  neighbours,
  pinnedPrefix,
  positionOf,
  replyBelongsTo,
  revealTarget,
  rowRange,
  toggleSelection,
  viewTotal,
} from "../src/features/mail/listModel";

const labels = { pinned: "Pinned", rest: "Everything else" };
const ids = ["a", "b", "c", "d", "e"];

describe("the conversation list", () => {
  it("adds section headers only around pinned rows", () => {
    expect(buildItems(ids, 0, labels).map((i) => i.key)).toEqual(ids);
    const items = buildItems(ids, 2, labels);
    expect(items.map((i) => i.key)).toEqual(["h:pinned", "a", "b", "h:rest", "c", "d", "e"]);
    expect(pinnedPrefix(ids, (id) => id === "a" || id === "b" || id === "d")).toBe(2);
  });

  it("reports the rows on screen as row indices, skipping headers", () => {
    const items = buildItems(ids, 2, labels);
    // items 0..3 = header, a, b, header → rows 0..1
    expect(rowRange(items, 0, 3)).toEqual({ first: 0, last: 1 });
    expect(rowRange(items, 3, 6)).toEqual({ first: 2, last: 4 });
    expect(rowRange(items, 0, 0)).toBeNull();
    expect(rowRange([], 0, 5)).toBeNull();
  });

  it("measures offsets with header and row heights", () => {
    const items = buildItems(ids, 2, labels);
    expect(itemOffset(items, 4, 82)).toBe(HEADER_HEIGHT * 2 + 82 * 2);
    expect(itemIndexOf(items, "c")).toBe(4);
    expect(itemIndexOf(items, "zz")).toBe(-1);
  });

  it("W-007: scrolls only when the cursor itself moves, never for a row picked with the pointer", () => {
    expect(revealTarget(null, "c", null)).toBe("c");
    // Rows loading, a refresh: the cursor did not change.
    expect(revealTarget("c", "c", null)).toBeNull();
    // A click: the row is under the pointer already.
    expect(revealTarget("a", "c", "c")).toBeNull();
    expect(revealTarget("c", null, null)).toBeNull();
  });

  it("keeps the first visible row in place when rows arrive above it", () => {
    const before = buildItems(["c", "d", "e"], 0, labels);
    // Scrolled so that "d" is the first visible row, 10px into it.
    const anchor = { key: "d", within: 10 };
    expect(itemOffset(before, 1, 82) + 10).toBe(92);
    const after = buildItems(["x", "y", "c", "d", "e"], 0, labels);
    expect(anchoredScrollTop(anchor, 92, after, 82)).toBe(82 * 3 + 10);
    // At the very top, new mail simply appears.
    expect(anchoredScrollTop(anchor, 0, after, 82)).toBeNull();
    // The anchored row went away: leave the position alone.
    expect(anchoredScrollTop({ key: "gone", within: 0 }, 300, after, 82)).toBeNull();
  });

  it("grows a selection by range and toggles single rows", () => {
    expect([...extendSelection(ids, new Set(), "b", "d")]).toEqual(["b", "c", "d"]);
    expect([...extendSelection(ids, new Set(["a"]), "d", "b")].sort()).toEqual(["a", "b", "c", "d"]);
    expect([...extendSelection(ids, new Set(), null, "c")]).toEqual(["c"]);
    expect([...toggleSelection(new Set(["a"]), "a")]).toEqual([]);
  });

  it("moves on to the next or previous conversation after one leaves", () => {
    expect(afterRemoval(ids, "c", ["c"], "next")).toBe("d");
    expect(afterRemoval(ids, "c", ["c"], "previous")).toBe("b");
    expect(afterRemoval(ids, "e", ["e"], "next")).toBe("d");
    expect(afterRemoval(ids, "c", ["c", "d", "e"], "next")).toBe("b");
    expect(afterRemoval(ids, "c", ["c"], "list")).toBeNull();
    expect(neighbours(ids, "c")).toEqual(["d", "b"]);
    expect(neighbours(ids, "a")).toEqual(["b"]);
  });

  it("R-10: the position counter uses the folder total, not the loaded rows", () => {
    const counts = { views: { inbox: { total: 10995, unread: 28 } }, splits: {}, tags: {}, mailboxes: {} } as unknown as Counts;
    const total = viewTotal({ view: "inbox", counts, loaded: 450, complete: false });
    expect(total).toBe(10995);
    expect(positionOf(1, 450, total, false)).toEqual({ at: 2, of: 10995, more: false });
    // Unknown total (a folder): what is loaded, marked as "more".
    expect(positionOf(1, 450, undefined, false)).toEqual({ at: 2, of: 450, more: true });
    // Fully loaded lists know their size.
    expect(viewTotal({ view: "folder:x", counts, loaded: 12, complete: true })).toBe(12);
    // A lagging counter never reads "451 of 450".
    expect(positionOf(450, 451, 450, false)).toEqual({ at: 451, of: 451, more: true });
    // A mailbox filter: the view total doesn't apply.
    expect(viewTotal({ view: "inbox", mailbox: "m1", counts, loaded: 3, complete: false })).toBeUndefined();
  });

  it("W-045: only a sorted inbox gets the celebration", () => {
    const live = [{ status: "live" }];
    expect(emptyKind({ view: "inbox", ready: false, mailboxes: live, filtered: false })).toBe("loading");
    expect(emptyKind({ view: "inbox", ready: true, mailboxes: [], filtered: false })).toBe("noMailboxes");
    expect(emptyKind({ view: "inbox", ready: true, mailboxes: [{ status: "backfilling" }], filtered: false })).toBe("syncing");
    expect(emptyKind({ view: "inbox", ready: true, mailboxes: [{ status: "auth_error" }], filtered: false })).toBe("reconnect");
    expect(emptyKind({ view: "inbox", ready: true, mailboxes: live, filtered: true })).toBe("filtered");
    expect(emptyKind({ view: "inbox", split: "s", ready: true, mailboxes: live, filtered: false })).toBe("split");
    expect(emptyKind({ view: "inbox", ready: true, mailboxes: live, filtered: false })).toBe("zero");
    expect(emptyKind({ view: "starred", ready: true, mailboxes: live, filtered: false })).toBe("plain");
  });

  it("W-064: finds the replies on their way for a conversation", () => {
    const drafts = new Map([["d1", { threadId: "t1" }]]);
    expect(replyBelongsTo({ draftId: "d1", subject: "Hello" }, "t1", "Other", drafts)).toBe(true);
    expect(replyBelongsTo({ draftId: "d1", subject: "Hello" }, "t2", "Hello", drafts)).toBe(false);
    expect(replyBelongsTo({ draftId: "gone", subject: "Re: Lunch" }, "t1", "lunch", drafts)).toBe(true);
    expect(replyBelongsTo({ draftId: "gone", subject: "" }, "t1", "", drafts)).toBe(false);
  });
});

describe("markAllReadPlan", () => {
  const inboxFolders = [
    { id: "fa", mailboxId: "a" },
    { id: "fb", mailboxId: "b" },
  ];
  it("reads a folder with the folder command", () => {
    expect(markAllReadPlan({ view: "folder:f1", viewCommand: false, inboxFolders })).toEqual({ kind: "folder", folderId: "f1" });
  });
  it("sends the list as it is shown where the Hub knows the view command", () => {
    expect(markAllReadPlan({ view: "inbox", split: "people", mailbox: "a", viewCommand: true, inboxFolders })).toEqual({ kind: "view", query: { view: "inbox", split: "people", mailbox: "a" } });
    expect(markAllReadPlan({ view: "tag:t1", viewCommand: true, inboxFolders })).toEqual({ kind: "view", query: { view: "tag:t1" } });
  });
  it("falls back to each Inbox folder on an older Hub", () => {
    expect(markAllReadPlan({ view: "inbox", viewCommand: false, inboxFolders })).toEqual({ kind: "folders", folderIds: ["fa", "fb"] });
    expect(markAllReadPlan({ view: "inbox", viewCommand: false, inboxFolders, spaceMailboxIds: ["b"] })).toEqual({ kind: "folders", folderIds: ["fb"] });
    expect(markAllReadPlan({ view: "starred", viewCommand: false, inboxFolders })).toBeNull();
  });
  it("isn't offered for search, Sent or local lists", () => {
    for (const view of ["search", "sent", "drafts", "scheduled"]) expect(markAllReadPlan({ view, viewCommand: true, inboxFolders })).toBeNull();
  });
});

describe("printing waits for the conversation", () => {
  it("is ready only with every body fetched and every frame and picture done", async () => {
    const { printable } = await import("../src/features/mail/printReady");
    expect(printable({ loading: 0, frames: [] })).toBe(true);
    expect(printable({ loading: 1, frames: [] })).toBe(false);
    expect(printable({ loading: 0, frames: [{ loaded: false, images: [] }] })).toBe(false);
    expect(printable({ loading: 0, frames: [{ loaded: true, images: [true, false] }] })).toBe(false);
    expect(printable({ loading: 0, frames: [{ loaded: true, images: [true, true] }, { loaded: true, images: [] }] })).toBe(true);
  });
});

describe("marks after the list changed", () => {
  it("drops only the marks without a row", () => {
    expect([...(keptSelection(new Set(["a", "b", "c"]), ["c", "a", "d"]) ?? [])]).toEqual(["a", "c"]);
  });
  it("says nothing changed when every mark has its row", () => {
    expect(keptSelection(new Set(["a"]), ["a", "b"])).toBeNull();
    expect(keptSelection(new Set(), [])).toBeNull();
  });
});
