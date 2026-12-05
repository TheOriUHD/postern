import { ApiError } from "@postern/core";
import type { Rule } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import {
  addAction,
  cannotAdd,
  conditionText,
  defaultAction,
  draftFromRule,
  draftProblems,
  errorAt,
  fieldKeyForPath,
  hasSendingStep,
  isNotImplemented,
  parseFieldError,
  ruleInputFromDraft,
  ruleMatchText,
  testable,
  testRequestFromDraft,
  undoFailure,
  type RuleDraft,
} from "../src/features/settings/ruleModel";

const at = "2026-12-01T10:00:00Z";
function rule(patch: Partial<Rule> = {}): Rule {
  return {
    id: "rul_1",
    name: "Invoices",
    enabled: true,
    query: "",
    mailboxIds: ["mbx_work"],
    conditions: [
      { kind: "address", part: "from", op: "domain", value: "acme.com" },
      { kind: "text", part: "subject", op: "contains", value: "invoice" },
      { kind: "header", name: "List-Id", op: "exists" },
      { kind: "has_attachments", value: true },
      { kind: "size", op: "gt", kb: 200 },
      { kind: "received_time", days: [1, 2, 3, 4, 5], from: "18:00", to: "08:00" },
      { kind: "is_reply", value: false },
      { kind: "is_automated", value: true },
    ],
    exceptions: [{ kind: "address", part: "any_recipient", op: "equals", value: "boss@acme.com" }],
    match: "any",
    mode: "test",
    actions: { archive: true, markRead: true, addTagIds: ["tag_a", "tag_b"], category: "notifications", notify: "never" },
    steps: [
      { type: "forward", to: ["books@example.org"], comment: "FYI", asAttachment: true },
      { type: "webhook", url: "https://hooks.example.org/x" },
      { type: "notifyMessage", message: "Invoice in", alertChannels: true },
    ],
    stopProcessing: true,
    sortOrder: 0,
    matchCount: 3,
    createdAt: at,
    ...patch,
  };
}

const typesOf = (d: RuleDraft) => d.then.map((i) => i.a.type);

describe("rule builder: rule ⇄ editor", () => {
  it("round-trips every condition kind, exceptions, all/any, mode, older actions and steps", () => {
    const r = rule();
    const input = ruleInputFromDraft(draftFromRule(r));
    expect(input.conditions).toEqual(r.conditions);
    expect(input.exceptions).toEqual(r.exceptions);
    expect(input.match).toBe("any");
    expect(input.mode).toBe("test");
    expect(input.actions).toEqual(r.actions);
    expect(input.steps).toEqual(r.steps);
    expect(input.stopProcessing).toBe(true);
    expect(input.mailboxIds).toEqual(["mbx_work"]);
  });

  it("shows older actions and steps in one list, one row per tag, steps in their order", () => {
    const d = draftFromRule(rule());
    expect(typesOf(d)).toEqual(["archive", "markRead", "addTag", "addTag", "category", "notify", "forward", "webhook", "notifyMessage"]);
  });

  it("keeps a query-only rule as it is (no conditions added)", () => {
    const r = rule({ query: "from:@acme.com", conditions: [], exceptions: [], steps: [], actions: { archive: true }, mode: "live", match: "all" });
    const input = ruleInputFromDraft(draftFromRule(r));
    expect(input.query).toBe("from:@acme.com");
    expect(input.conditions).toEqual([]);
    expect(input.steps).toEqual([]);
  });

  it("trims what was typed and leaves out empty optional fields", () => {
    const d = draftFromRule(null);
    d.name = "  Shop  ";
    d.conditions[0]!.c = { kind: "address", part: "from", op: "contains", value: "  shop@x.de " };
    const next = addAction(d, { type: "forward", to: [" a@b.de ", ""], comment: "  " });
    const input = ruleInputFromDraft(next);
    expect(input.name).toBe("Shop");
    expect(input.conditions).toEqual([{ kind: "address", part: "from", op: "contains", value: "shop@x.de" }]);
    expect(input.steps).toEqual([{ type: "forward", to: ["a@b.de"] }]);
  });

  it("a new rule starts with one address condition and no steps, in Live", () => {
    const d = draftFromRule(null);
    expect(d.conditions.map((c) => c.c.kind)).toEqual(["address"]);
    expect(d.then).toEqual([]);
    expect(d.mode).toBe("live");
  });
});

describe("rule builder: steps", () => {
  it("switches a rule to Test when the first sending step is added, unless the mode was picked", () => {
    const d = draftFromRule(null);
    const sent = addAction(d, defaultAction("redirect"));
    expect(sent.mode).toBe("test");
    expect(hasSendingStep(sent)).toBe(true);
    const picked = addAction({ ...d, mode: "live", modeTouched: true }, defaultAction("forward"));
    expect(picked.mode).toBe("live");
    // An existing rule that already sends keeps its mode.
    const live = draftFromRule(rule({ mode: "live", actions: {}, steps: [{ type: "forward", to: ["a@b.de"] }] }));
    expect(addAction(live, defaultAction("reply")).mode).toBe("live");
  });

  it("allows only one step that takes the message out of its folder", () => {
    let d = draftFromRule(null);
    d = addAction(d, defaultAction("archive"));
    expect(cannotAdd(d, "capture")).toBe("terminal");
    expect(cannotAdd(d, "delete")).toBe("terminal");
    expect(cannotAdd(d, "redirect")).toBe("terminal");
    expect(cannotAdd(d, "archive")).toBe("already");
    expect(cannotAdd(d, "markRead")).toBeNull();
    expect(cannotAdd(d, "addTag")).toBeNull();
  });

  it("explains a second terminal step, counting the older location actions as one", () => {
    const base = draftFromRule(rule({ steps: [], actions: { archive: true, moveToFolderId: "fld_x" } }));
    expect(draftProblems(base).then).toBeUndefined();
    const two = addAction(base, defaultAction("capture"));
    expect(draftProblems(two).then).toMatch(/Only one step can take the message out of its folder/);
  });

  it("refuses opposite steps together", () => {
    const d = addAction(draftFromRule(rule({ steps: [], actions: { markRead: true } })), defaultAction("markUnread"));
    expect(cannotAdd(draftFromRule(rule({ steps: [], actions: { markRead: true } })), "markUnread")).toBe("conflict");
    expect(draftProblems(d).then).toMatch(/can't be used together/);
  });
});

describe("rule builder: problems and Hub errors at their field", () => {
  it("marks missing values per row, by the row's key", () => {
    let d = draftFromRule(null);
    d = addAction(d, defaultAction("redirect"));
    const key = d.conditions[0]!.key;
    const stepKey = d.then[0]!.key;
    const p = draftProblems(d);
    expect(p.name).toBeTruthy();
    expect(p[`conditions.${key}.value`]).toBe("Enter something to look for.");
    expect(p[`then.${stepKey}.to`]).toBe("Add at least one address.");
    expect(errorAt(p, `conditions.${key}`)).toBe("Enter something to look for.");
    expect(testable(d)).toBe(false);
    d.conditions[0]!.c = { kind: "address", part: "from", op: "regex", value: "([" };
    expect(draftProblems(d)[`conditions.${key}.value`]).toBe("This pattern isn't valid.");
  });

  it("tests on recent mail while a new step is still empty, leaving that step out", () => {
    let d = draftFromRule(rule({ steps: [], actions: { markRead: true } }));
    d = addAction(d, defaultAction("forward"));
    const req = testRequestFromDraft(d);
    expect(req.steps).toEqual([]);
    expect(req.actions).toEqual({ markRead: true });
    expect(testable(d)).toBe(true);
  });

  it("reads the field path from a Hub validation error", () => {
    expect(parseFieldError(new ApiError(400, "invalid_request", "conditions.0.value: must not be empty"))).toEqual({ path: "conditions.0.value", message: "Must not be empty." });
    expect(parseFieldError(new ApiError(400, "invalid_request", "name is required"))).toBeNull();
    expect(parseFieldError(new ApiError(409, "conflict", "steps.0: x"))).toBeNull();
    expect(parseFieldError(new Error("conditions.0.value: x"))).toBeNull();
  });

  it("maps Hub paths to rows: steps are numbered among steps only", () => {
    const d = draftFromRule(rule());
    expect(fieldKeyForPath(d, "conditions.1.value")).toBe(`conditions.${d.conditions[1]!.key}.value`);
    expect(fieldKeyForPath(d, "exceptions.0")).toBe(`exceptions.${d.exceptions[0]!.key}`);
    // Six older-action rows come first; steps.1 is the webhook.
    const webhook = d.then.find((i) => i.a.type === "webhook")!;
    expect(fieldKeyForPath(d, "steps.1.url")).toBe(`then.${webhook.key}.url`);
    expect(fieldKeyForPath(d, "steps.9.url")).toBe("then");
    expect(fieldKeyForPath(d, "conditions.42.value")).toBe("conditions");
    expect(fieldKeyForPath(d, "actions.moveToFolderId")).toBe("then");
    expect(fieldKeyForPath(d, "name")).toBe("name");
    expect(fieldKeyForPath(d, "something.else")).toBe("form");
  });
});

describe("rule pages", () => {
  it("tells a 409 (never) from a 502 (try again) when undoing", () => {
    expect(undoFailure(new ApiError(409, "conflict", "not reversible"))).toMatchObject({ final: true });
    expect(undoFailure(new ApiError(502, "provider_error", "refused"))).toMatchObject({ final: false, text: expect.stringMatching(/mail provider refused/) });
  });

  it("recognises a Hub that doesn't have a part yet", () => {
    expect(isNotImplemented(new ApiError(501, "not_implemented", "Not available on this Hub yet"))).toBe(true);
    expect(isNotImplemented(new ApiError(500, "internal", "boom"))).toBe(false);
  });

  it("describes what a rule matches in plain words", () => {
    expect(conditionText({ kind: "address", part: "from", op: "domain", value: "acme.com" })).toBe("From is at domain “acme.com”");
    expect(conditionText({ kind: "received_time", days: [1, 2], from: "18:00", to: "08:00" })).toBe("Received Mon, Tue, 18:00 to 08:00");
    expect(ruleMatchText({ query: "", match: "all", conditions: [{ kind: "is_reply", value: true }, { kind: "has_attachments", value: false }], exceptions: [{ kind: "is_automated", value: true }] })).toBe(
      "Is a reply and has no attachments, except sent automatically",
    );
  });

  it("writes no em dashes in what the builder says", () => {
    const d = addAction(addAction(draftFromRule(null), defaultAction("capture")), defaultAction("delete"));
    for (const msg of Object.values(draftProblems(d))) expect(msg).not.toMatch(/—/);
  });
});
