import { describe, expect, it } from "vitest";
import { ApiError } from "../src/api";
import { FakeHub } from "../src/fake";
import { apiFor } from "./helpers";

function hub() {
  const h = new FakeHub({ start: "signedIn" });
  return { h, api: apiFor(h) };
}

describe("rules API beyond the rule list (FakeHub)", () => {
  it("tests a rule with conditions against the newest 50 messages and says what would run", async () => {
    const { api } = hub();
    const r = await api.rules.test({ query: "", mailboxIds: [], conditions: [{ kind: "has_attachments", value: true }], exceptions: [], match: "all", actions: { markRead: true }, steps: [{ type: "unflag" }] });
    expect(r.scanned).toBeGreaterThan(0);
    expect(r.scanned).toBeLessThanOrEqual(50);
    const matched = r.messages.filter((m) => m.matched);
    expect(matched.length).toBe(r.count);
    expect(matched[0]?.actions.map((a) => a.action)).toEqual(["markRead", "unflag"]);
    expect(r.messages.filter((m) => !m.matched).every((m) => m.actions.length === 0)).toBe(true);
  });

  it("refuses an invalid rule with the field path in the message", async () => {
    const { api } = hub();
    const err = await api.rules
      .create({ name: "x", enabled: true, query: "", mailboxIds: [], conditions: [{ kind: "text", part: "subject", op: "regex", value: "(" }], actions: { archive: true }, stopProcessing: false })
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(400);
    expect((err as ApiError).message).toMatch(/^conditions\.0\.value: /);
    const two = await api.rules
      .create({ name: "x", enabled: true, query: "", mailboxIds: [], conditions: [{ kind: "is_reply", value: true }], actions: {}, steps: [{ type: "capture" }, { type: "delete" }], stopProcessing: false })
      .catch((e: unknown) => e);
    expect((two as ApiError).message).toMatch(/^steps\.1: /);
  });

  it("starts a rule with a sending step in test mode", async () => {
    const { api } = hub();
    const r = await api.rules.create({ name: "Bookkeeping", enabled: true, query: "", mailboxIds: [], conditions: [{ kind: "is_reply", value: false }], actions: {}, steps: [{ type: "redirect", to: ["a@b.de"] }], stopProcessing: false });
    expect(r.mode).toBe("test");
    const live = await api.rules.create({ name: "Plain", enabled: true, query: "", mailboxIds: [], conditions: [{ kind: "is_reply", value: false }], actions: {}, steps: [{ type: "markUnread" }], stopProcessing: false });
    expect(live.mode).toBe("live");
    const switched = await api.rules.update(live.id, { steps: [{ type: "forward", to: ["x@y.de"] }] });
    expect(switched.mode).toBe("test");
  });

  it("pages and filters the activity log; undo answers 409 when not reversible", async () => {
    const { api } = hub();
    const first = await api.rules.activity({ limit: 10 });
    expect(first.items).toHaveLength(10);
    expect(first.nextCursor).toBeTruthy();
    const second = await api.rules.activity({ limit: 10, cursor: first.nextCursor });
    expect(second.items[0]!.id).not.toBe(first.items[0]!.id);
    const failed = await api.rules.activity({ outcome: ["failed"] });
    expect(failed.items.every((a) => a.outcome === "failed")).toBe(true);
    const all = (await api.rules.activity({ limit: 200 })).items;
    const fixed = all.find((a) => !a.undoable && !a.undoneAt)!;
    const err = await api.rules.undo(fixed.id).catch((e: unknown) => e);
    expect((err as ApiError).status).toBe(409);
  });

  it("serves captured mail, the queue and alerts, or 501 where the Hub doesn't have them", async () => {
    const { h, api } = hub();
    const captured = await api.rules.captured.list();
    expect(captured.items.length).toBeGreaterThan(0);
    const one = await api.rules.captured.get(captured.items[0]!.id);
    expect(typeof one.text).toBe("string");
    expect(await (await api.rules.captured.eml(one.id)).text()).toMatch(/^From: /);
    const q = await api.rules.queue.list();
    expect(q.attention).toBe(q.items.filter((o) => o.status === "needs_attention").length);
    const stuck = q.items.find((o) => o.status === "needs_attention" && o.errorClass === "rejected")!;
    const moved = await api.rules.queue.recipients(stuck.id, ["books@example.org"]);
    expect(moved.status).toBe("waiting");
    expect((await api.rules.queue.list()).attention).toBe(q.attention - 1);
    expect((await api.alerts.channels()).ntfy.enabled).toBe(true);

    h.ruleData.notImplemented.add("queue");
    const e = await api.rules.queue.list().catch((x: unknown) => x);
    expect((e as ApiError).status).toBe(501);
    expect((e as ApiError).code).toBe("not_implemented");
  });
});
