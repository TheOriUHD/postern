import type { Rule } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { menuCommands } from "../src/lib/desktopMenu";
import {
  activeOutOfOffice,
  contactsOnlyLabel,
  fromLocalInput,
  oooDraft,
  oooInput,
  oooProblems,
  toLocalInput,
} from "../src/features/settings/outOfOfficeModel";
import {
  conditionText,
  defaultCondition,
  draftForQuickStep,
  draftFromRule,
  draftProblems,
  notRunOnFolder,
  quickStepKey,
  quickStepKeyLabel,
  quickSteps,
  ruleInputFromDraft,
  runResultText,
  shortcutOwner,
  stepSkippedBy,
  triggerChip,
  withTrigger,
} from "../src/features/settings/ruleModel";

function rule(patch: Partial<Rule> = {}): Rule {
  return {
    id: "rul_1",
    name: "Old newsletters",
    enabled: true,
    query: "",
    mailboxIds: ["mbx_home"],
    conditions: [
      { kind: "is_automated", value: true },
      { kind: "age", op: "older", count: 2, unit: "weeks" },
      { kind: "date_range", from: "2026-01-01" },
    ],
    exceptions: [],
    match: "all",
    mode: "live",
    actions: { archive: true },
    steps: [],
    stopProcessing: false,
    sortOrder: 1,
    matchCount: 0,
    createdAt: "2026-12-01T10:00:00Z",
    updatedAt: "2026-12-01T10:00:00Z",
    trigger: "periodic",
    intervalMinutes: 360,
    folderIds: ["fld_news"],
    ...patch,
  } as Rule;
}

const key = (p: Partial<KeyboardEvent>) => ({ code: "", key: "", ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, ...p }) as KeyboardEvent;

describe("rule triggers in the editor", () => {
  it("keeps a periodic rule's trigger, interval, folders, age and date conditions when saved again", () => {
    const input = ruleInputFromDraft(draftFromRule(rule()));
    expect(input.trigger).toBe("periodic");
    expect(input.intervalMinutes).toBe(360);
    expect(input.folderIds).toEqual(["fld_news"]);
    expect(input.quickStep).toBeUndefined();
    expect(input.conditions).toEqual(rule().conditions);
  });

  it("sends Quick Step options only for a rule run by hand", () => {
    const r = rule({ trigger: "manual", conditions: [], intervalMinutes: undefined, folderIds: undefined, quickStep: { toolbar: true, shortcut: 3, icon: "folder" } });
    const input = ruleInputFromDraft(draftFromRule(r));
    expect(input).toMatchObject({ trigger: "manual", quickStep: { toolbar: true, shortcut: 3, icon: "folder" } });
    expect(input.intervalMinutes).toBeUndefined();
    const back = ruleInputFromDraft(withTrigger(draftFromRule(r), "newMail"));
    expect(back.trigger).toBe("newMail");
    expect(back.quickStep).toBeUndefined();
  });

  it("a new Quick Step needs no condition; a new-mail rule still does", () => {
    const d = { ...draftForQuickStep(), name: "Done", then: draftFromRule(rule()).then };
    expect(Object.keys(draftProblems(d)).filter((k) => k.startsWith("conditions"))).toEqual([]);
    expect(withTrigger(draftFromRule(null), "manual").conditions).toEqual([]);
  });

  it("refuses “Older than” on new mail and an interval out of range", () => {
    const d = draftFromRule(rule({ trigger: "newMail", intervalMinutes: undefined, folderIds: undefined }));
    expect(Object.keys(draftProblems(d)).some((k) => /^conditions\..+\.op$/.test(k))).toBe(true);
    const p = draftFromRule(rule({ intervalMinutes: 5 }));
    expect(draftProblems(p).intervalMinutes).toBeTruthy();
  });

  it("starts a new age condition as “older” only where it can match", () => {
    expect(defaultCondition("age", "periodic")).toMatchObject({ op: "older" });
    expect(defaultCondition("age", "newMail")).toMatchObject({ op: "newer" });
  });

  it("describes age and date conditions", () => {
    expect(conditionText({ kind: "age", op: "older", count: 2, unit: "weeks" })).toBe("Older than 2 weeks");
    expect(conditionText({ kind: "date_range", to: "2026-03-01" })).toMatch(/^Received on or before /);
  });

  it("says which steps a trigger leaves out", () => {
    expect(stepSkippedBy("periodic", { type: "forward", to: "a@b.c" } as never)).toBe("Doesn't run on mail that's already there");
    expect(stepSkippedBy("send", { type: "reply" } as never)).toBe("Doesn't run on mail you sent");
    expect(stepSkippedBy("newMail", { type: "forward", to: "a@b.c" } as never)).toBeNull();
    expect(notRunOnFolder(rule({ steps: [{ type: "forward", to: "a@b.c" } as never, { type: "delete", permanent: true } as never], actions: { category: "Blue" } as never }))).toEqual(["category", "forward", "delete.permanent"]);
  });

  it("labels triggers in the rule list", () => {
    expect(triggerChip(rule())).toBe("Every 6 hours");
    expect(triggerChip(rule({ trigger: "manual", quickStep: { toolbar: false } }))).toBe("Quick Step");
    expect(triggerChip(rule({ trigger: "send" }))).toBe("When I send mail");
    expect(triggerChip(rule({ trigger: "newMail" }))).toBeNull();
  });
});

describe("Quick Steps", () => {
  it("reads ⌃⌘1–9 on a Mac and Ctrl+Shift+1–9 elsewhere, by key position", () => {
    expect(quickStepKey(key({ code: "Digit3", key: "3", ctrlKey: true, metaKey: true }), true)).toBe(3);
    expect(quickStepKey(key({ code: "Digit3", key: "§", ctrlKey: true, shiftKey: true }), false)).toBe(3);
    expect(quickStepKey(key({ code: "Numpad7", key: "7", ctrlKey: true, shiftKey: true }), false)).toBe(7);
    expect(quickStepKey(key({ code: "Digit3", key: "3", metaKey: true }), true)).toBeNull();
    expect(quickStepKey(key({ code: "Digit3", key: "3", ctrlKey: true, shiftKey: true }), true)).toBeNull();
    expect(quickStepKey(key({ code: "Digit0", key: "0", ctrlKey: true, shiftKey: true }), false)).toBeNull();
    expect(quickStepKey(key({ code: "Digit2", key: "2", ctrlKey: true, shiftKey: true, altKey: true }), false)).toBeNull();
    expect(quickStepKeyLabel(4, true)).toBe("⌃⌘4");
    expect(quickStepKeyLabel(4, false)).toBe("Ctrl+Shift+4");
  });

  it("lists rules run by hand that are on, and who owns a shortcut", () => {
    const a = rule({ id: "a", trigger: "manual", sortOrder: 2, quickStep: { toolbar: true, shortcut: 1 } });
    const b = rule({ id: "b", trigger: "manual", sortOrder: 1, quickStep: { toolbar: false } });
    const off = rule({ id: "c", trigger: "manual", enabled: false });
    expect(quickSteps([a, rule(), off, b]).map((r) => r.id)).toEqual(["b", "a"]);
    expect(shortcutOwner([a, b], 1)?.id).toBe("a");
    expect(shortcutOwner([a, b], 1, "a")).toBeUndefined();
  });

  it("says what a run did", () => {
    expect(runResultText("Done", { matched: 2 })).toBe("Done: ran on 2 conversations.");
    expect(runResultText("Done", { matched: 1, simulated: true })).toBe("Done is in Test: it would have run on 1 conversation. Nothing was changed.");
  });

  it("puts Quick Steps in the desktop Message menu with their shortcut", () => {
    const items = menuCommands({ bindings: new Map(), hasTarget: true, available: () => true, compact: false, platform: "darwin", quickSteps: [{ id: "rul_a", name: "Read later", shortcut: 1 }, { id: "rul_b", name: "Done" }] });
    const qs = items.filter((i) => i.id.startsWith("quickstep."));
    expect(qs).toEqual([
      { id: "quickstep.rul_a", label: "Quick Step: Read later", menu: "message", accelerator: "Control+Command+1", separatorBefore: true },
      { id: "quickstep.rul_b", label: "Quick Step: Done", menu: "message" },
    ]);
    const win = menuCommands({ bindings: new Map(), hasTarget: false, available: () => true, compact: false, platform: "win32", quickSteps: [{ id: "rul_a", name: "Read later", shortcut: 1 }] });
    expect(win.find((i) => i.id === "quickstep.rul_a")).toMatchObject({ accelerator: "Control+Shift+1", enabled: false });
  });
});

describe("out of office", () => {
  it("round-trips local date-time fields", () => {
    const iso = "2027-01-09T08:00:00.000Z";
    expect(fromLocalInput(toLocalInput(iso))).toBe(iso);
    expect(fromLocalInput("")).toBeUndefined();
  });

  it("sends only what the provider has", () => {
    const o = { enabled: true, subject: "Away", message: "Back Monday", externalMessage: "Hi", contactsOnly: true, via: "graph" as const, active: true };
    expect(oooInput(oooDraft(o), "graph")).toEqual({ enabled: true, subject: "", message: "Back Monday", externalMessage: "Hi", contactsOnly: true });
    expect(oooInput(oooDraft({ ...o, via: "jmap" }), "jmap")).toEqual({ enabled: true, subject: "Away", message: "Back Monday" });
    expect(contactsOnlyLabel("gmail")).toBe("Only people in my contacts");
    expect(contactsOnlyLabel("sieve")).toBeNull();
  });

  it("checks the message and the dates", () => {
    const d = { enabled: true, start: "2027-01-10T09:00", end: "2027-01-09T09:00", subject: "", message: " ", externalMessage: "", contactsOnly: false };
    expect(Object.keys(oooProblems(d)).sort()).toEqual(["end", "message"]);
  });

  it("finds the mailboxes answering now", () => {
    const mb = (id: string) => ({ id, email: `${id}@x.org` }) as never;
    const map = new Map([["a", { active: true, end: "2027-01-09T08:00:00Z" } as never], ["b", { active: false } as never]]);
    expect(activeOutOfOffice([mb("a"), mb("b"), mb("c")], map)).toEqual([{ mailbox: mb("a"), until: "2027-01-09T08:00:00Z" }]);
  });
});
