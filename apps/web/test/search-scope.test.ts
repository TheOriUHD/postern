import { describe, expect, it } from "vitest";
import { hasScope, scopedQuery, searchScope, unscopedQuery } from "../src/features/mail/searchModel";

describe("search scope", () => {
  it("searches the list you are in", () => {
    expect(scopedQuery("invoice", "sent")).toBe("in:sent invoice");
    expect(scopedQuery("invoice", "archive")).toBe("in:archive invoice");
    expect(scopedQuery("invoice", "starred")).toBe("is:starred invoice");
    expect(scopedQuery("invoice", "folder:fld_1")).toBe("in:fld_1 invoice");
    expect(scopedQuery("invoice", "tag:tg_1")).toBe("tag:tg_1 invoice");
  });
  it("leaves the inbox, all mail and explicit places alone", () => {
    expect(scopedQuery("invoice", "inbox")).toBe("invoice");
    expect(scopedQuery("invoice", "all")).toBe("invoice");
    expect(scopedQuery("in:trash invoice", "sent")).toBe("in:trash invoice");
    expect(scopedQuery("from:a@b.c", "search")).toBe("from:a@b.c");
    expect(searchScope("inbox")).toBe("");
  });
  it("can widen to all mail", () => {
    expect(unscopedQuery("in:sent invoice from:x@y.z")).toBe("invoice from:x@y.z");
    expect(hasScope("in:sent invoice")).toBe(true);
    expect(hasScope("invoice")).toBe(false);
    expect(hasScope("in:sent")).toBe(false); // nothing would be left to search for
  });
});
