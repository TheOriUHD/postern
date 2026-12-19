import type { Counts, Folder } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { enterAction, highlightParts, resultCount, searchBoxValue, searchTerms, wordPrefixScore } from "../src/features/mail/searchModel";
import { buildTree, folderShowsUnread, footerStatus, outboxRows, outboxSummary, placeFitsSpace, viewCount } from "../src/features/mail/sidebarModel";

describe("search box", () => {
  const items = [
    { kind: "operator", insert: "list:" },
    { kind: "contact", insert: "from:anna@example.com" },
  ];

  it("W-017: Enter searches for what is typed unless a suggestion was picked with the arrows", () => {
    expect(enterAction({ value: "list", items, highlighted: -1, open: true })).toEqual({ kind: "submit", query: "list" });
    expect(enterAction({ value: "anna", items, highlighted: 1, open: true })).toEqual({ kind: "apply", index: 1, thenSubmit: true });
    // An operator still needs its value.
    expect(enterAction({ value: "li", items, highlighted: 0, open: true })).toEqual({ kind: "apply", index: 0, thenSubmit: false });
    expect(enterAction({ value: "  ", items: [], highlighted: -1, open: false })).toEqual({ kind: "none" });
  });

  it("R-09: the box is empty outside the search results", () => {
    expect(searchBoxValue("search", "migration")).toBe("migration");
    expect(searchBoxValue("inbox", "migration")).toBe("");
  });

  it("R-13: marks the words of a query, not its filters", () => {
    expect(searchTerms('budget from:anna "next week" has:attachment -spam older_than:30d')).toEqual(["next week", "budget"]);
    // subject: and body: values are marked; OR / AND, negated terms and other operators never.
    expect(searchTerms('subject:review OR body:"draft plan" AND -subject:old to:bob has:pdf')).toEqual(["draft plan", "review"]);
    expect(highlightParts("The Budget for next week", ["next week", "budget"])).toEqual([
      { text: "The ", hit: false },
      { text: "Budget", hit: true },
      { text: " for ", hit: false },
      { text: "next week", hit: true },
    ]);
    expect(highlightParts("nothing", ["zz"])).toEqual([{ text: "nothing", hit: false }]);
    expect(resultCount(50, false)).toEqual({ n: 50, more: true });
    expect(resultCount(12, true)).toEqual({ n: 12, more: false });
  });

  it("W-070: pickers match like the palette: word starts first, then anywhere", () => {
    expect(wordPrefixScore("Projects/Archive 2024", "arch")).toBeGreaterThan(wordPrefixScore("Search things", "arch"));
    expect(wordPrefixScore("Projects/Archive", "xyz")).toBe(0);
    expect(wordPrefixScore("anything", "")).toBe(1);
  });
});

describe("sidebar", () => {
  const counts = { views: { inbox: { unread: 28, total: 900 }, starred: { unread: 0, total: 1200 }, spam: { unread: 4, total: 4 } }, splits: {}, tags: {}, mailboxes: {} } as unknown as Counts;

  it("R-11: every number means unread conversations", () => {
    expect(viewCount("inbox", counts)).toEqual({ kind: "unread", n: 28 });
    expect(viewCount("starred", counts)).toBeNull();
    // Spam and trash are not unread lists.
    expect(viewCount("spam", counts)).toBeNull();
  });

  it("W-022: the Scheduled entry shows for failed sends alone", () => {
    const s = outboxSummary([{ status: "failed", isUndoWindow: false }]);
    expect(s.show).toBe(true);
    expect(s.count).toEqual({ kind: "failed", n: 1 });
    expect(outboxSummary([{ status: "scheduled", isUndoWindow: true }]).show).toBe(false);
    const rows = outboxRows([
      { status: "scheduled", isUndoWindow: false, sendAt: "2026-12-02" },
      { status: "failed", isUndoWindow: false, sendAt: "2026-12-03" },
      { status: "failed", isUndoWindow: false, sendAt: "2026-12-01" },
    ]);
    expect(rows.failed.map((r) => r.sendAt)).toEqual(["2026-12-01", "2026-12-03"]);
    expect(rows.scheduled).toHaveLength(1);
  });

  it("W-035: the footer reflects mailboxes, not only the connection", () => {
    expect(footerStatus({ status: "online" }, [{ status: "live", backfill: { progress: 1 } } as never]).kind).toBe("ok");
    expect(footerStatus({ status: "online" }, [{ status: "auth_error" } as never]).kind).toBe("reconnect");
    // Locked data (Hub restarted): not "No mailboxes yet", which the empty store would say.
    expect(footerStatus({ status: "online" }, [], true).kind).toBe("locked");
    expect(footerStatus({ status: "offline" }, [], true).kind).toBe("offline");
    expect(footerStatus({ status: "online" }, [{ status: "backfilling", backfill: { progress: 0.5 } } as never])).toEqual({ kind: "downloading", tone: "muted", n: 50 });
    expect(footerStatus({ status: "offline" }, [{ status: "auth_error" } as never]).kind).toBe("offline");
  });

  it("WB-02: with no mailbox the footer says so instead of \"Up to date\"", () => {
    expect(footerStatus({ status: "online" }, []).kind).toBe("none");
    expect(footerStatus({ status: "connecting" }, []).kind).toBe("connecting");
  });

  it("builds folder trees with orphans and loops kept", () => {
    const f = (id: string, parentId?: string) => ({ id, parentId, name: id, sortOrder: 0 }) as unknown as Folder;
    const rows = buildTree([f("b", "a"), f("a"), f("c", "missing"), f("x", "y"), f("y", "x")]);
    expect(rows.map((r) => [r.folder.id, r.depth])).toEqual([
      ["a", 0],
      ["b", 1],
      ["c", 0],
      ["x", 0],
      ["y", 0],
    ]);
  });

  it("W-096: a folder of a mailbox outside the new space does not fit it", () => {
    const folderMailbox = (id: string) => (id === "f1" ? "m1" : "m2");
    expect(placeFitsSpace({ view: "folder:f1", spaceMailboxIds: ["m2"], folderMailbox })).toBe(false);
    expect(placeFitsSpace({ view: "folder:f2", spaceMailboxIds: ["m2"], folderMailbox })).toBe(true);
    expect(placeFitsSpace({ view: "inbox", mailbox: "m1", spaceMailboxIds: ["m2"], folderMailbox })).toBe(false);
    expect(placeFitsSpace({ view: "inbox", spaceMailboxIds: null, folderMailbox })).toBe(true);
  });
});

describe("folderShowsUnread", () => {
  it("counts mail still to read, not Sent, Drafts, Archive, Trash, Spam or All Mail", () => {
    for (const r of ["inbox", "custom", "important", "starred"] as const) expect(folderShowsUnread(r)).toBe(true);
    for (const r of ["sent", "drafts", "archive", "trash", "spam", "all"] as const) expect(folderShowsUnread(r)).toBe(false);
  });
});
