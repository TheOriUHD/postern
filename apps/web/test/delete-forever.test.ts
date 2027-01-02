import { EntityStore } from "@postern/core";
import type { ThreadSummary } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { canDeleteForever } from "../src/features/mail/rows";

// With conversations off a row is one message, but "Delete forever" goes to the hub as its
// conversation: every message of it in Trash or Spam would go, not only the one picked.
describe("delete forever", () => {
  const store = new EntityStore();
  store.upsert("thread", { id: "thr_1" } as ThreadSummary);
  store.upsert("messageRow", { id: "thr_1", messageId: "msg_1" } as unknown as ThreadSummary);

  it("is offered for conversations in Trash and Spam only", () => {
    expect(canDeleteForever(store, "trash", ["thr_1"])).toBe(true);
    expect(canDeleteForever(store, "spam", ["thr_1"])).toBe(true);
    expect(canDeleteForever(store, "inbox", ["thr_1"])).toBe(false);
  });

  it("is not offered for message rows", () => {
    expect(canDeleteForever(store, "trash", ["msg_1"])).toBe(false);
    expect(canDeleteForever(store, "spam", ["thr_1", "msg_1"])).toBe(false);
  });
});
