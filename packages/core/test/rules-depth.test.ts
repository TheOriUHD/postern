import { describe, expect, it } from "vitest";
import { ApiError } from "../src/api";
import { FakeHub } from "../src/fake";
import { apiFor } from "./helpers";

function hub() {
  const h = new FakeHub({ start: "signedIn" });
  return { h, api: apiFor(h) };
}

const base = { enabled: true, query: "", mailboxIds: [], conditions: [], exceptions: [], match: "all" as const, actions: { markRead: true }, steps: [], stopProcessing: false };

describe("rule triggers and Quick Steps (FakeHub)", () => {
  it("keeps the trigger fields and starts a manual rule live even with a sending step", async () => {
    const { api } = hub();
    const r = await api.rules.create({ ...base, name: "Hand on", trigger: "manual", steps: [{ type: "forward", to: ["a@b.de"] }], quickStep: { toolbar: true, shortcut: 7, icon: "forward" } });
    expect(r.trigger).toBe("manual");
    expect(r.mode).toBe("live");
    expect(r.quickStep).toEqual({ toolbar: true, shortcut: 7, icon: "forward" });
    const p = await api.rules.create({ ...base, name: "Sweep", trigger: "periodic", intervalMinutes: 120, conditions: [{ kind: "age", op: "older", count: 3, unit: "weeks" }] });
    expect(p.intervalMinutes).toBe(120);
  });

  it("refuses a used shortcut, “older than” on new mail, and drops the Quick Step when the trigger changes", async () => {
    const { api } = hub();
    const e = await api.rules.create({ ...base, name: "Again", trigger: "manual", quickStep: { toolbar: false, shortcut: 1 } }).catch((x: unknown) => x);
    expect(e).toBeInstanceOf(ApiError);
    expect((e as ApiError).message).toMatch(/^quickStep\.shortcut: Shortcut 1 is already used by the Quick Step “Read later”/);
    const old = await api.rules.create({ ...base, name: "Old", conditions: [{ kind: "age", op: "older", count: 1, unit: "days" }] }).catch((x: unknown) => x);
    expect((old as ApiError).message).toMatch(/^conditions\.0:/);
    const changed = await api.rules.update("rul_qs_done", { trigger: "newMail", conditions: [{ kind: "is_automated", value: true }] });
    expect(changed.quickStep).toBeUndefined();
  });

  it("runs a Quick Step on conversations and logs it as manual", async () => {
    const { h, api } = hub();
    const tid = h.allSummaries().find((t) => t.unreadCount > 0 && t.inInbox)!.id;
    const res = await api.rules.run("rul_qs_done", { threadIds: [tid] });
    expect(res).toEqual({ matched: 1 });
    expect(h.allSummaries().find((t) => t.id === tid)!.unreadCount).toBe(0);
    const act = await api.rules.activity({ ruleId: "rul_qs_done" });
    expect(act.items[0]!.trigger).toBe("manual");
    const bad = await api.rules.run("rul_qs_done", {}).catch((x: unknown) => x);
    expect((bad as ApiError).status).toBe(400);
  });

  it("runs a rule on a folder and lists what doesn't run on mail that's already there", async () => {
    const { h, api } = hub();
    const inbox = [...h.folders.values()].find((f) => f.mailboxId === "mbx_work" && f.role === "inbox")!;
    const r = await api.rules.create({ ...base, name: "Forward all", trigger: "manual", mode: "test", mailboxIds: ["mbx_work"], steps: [{ type: "forward", to: ["x@y.de"] }], actions: { markRead: true } });
    const res = await api.rules.run(r.id, { folderId: inbox.id, includeSubfolders: true });
    expect(res.simulated).toBe(true);
    expect(res.notRun).toEqual(["forward"]);
    expect(res.matched).toBeGreaterThan(0);
  });
});

describe("import, server filters, out of office (FakeHub)", () => {
  const gmail = `<?xml version='1.0' encoding='UTF-8'?><feed xmlns='http://www.w3.org/2005/Atom' xmlns:apps='http://schemas.google.com/apps/2006'>
<entry><apps:property name='from' value='bills@power.example'/><apps:property name='label' value='Bills'/><apps:property name='shouldArchive' value='true'/></entry>
<entry><apps:property name='shouldStar' value='true'/></entry></feed>`;

  it("previews a Gmail export without saving, then imports in Test", async () => {
    const { h, api } = hub();
    const before = h.rules.size;
    const prev = await api.rules.import({ content: gmail, filename: "mailFilters.xml", mailboxId: "mbx_personal", dryRun: true });
    expect(prev.format).toBe("gmail");
    expect(prev.rules).toHaveLength(1);
    expect(prev.skipped[0]!.reason).toBe("It applies to all mail");
    expect(prev.warnings.some((w) => w.message.includes("“Bills” will be created"))).toBe(true);
    expect(h.rules.size).toBe(before);
    const done = await api.rules.import({ content: gmail, filename: "mailFilters.xml", mailboxId: "mbx_personal" });
    expect(done.created).toBe(1);
    expect(h.rules.size).toBe(before + 1);
    expect([...h.folders.values()].some((f) => f.name === "Bills")).toBe(true);
    const empty = await api.rules.import({ content: " " }).catch((x: unknown) => x);
    expect((empty as ApiError).message).toBe("The file is empty");
  });

  it("asks for the settings permission at Gmail and lists Outlook's rules", async () => {
    const { api } = hub();
    expect((await api.mailboxes.serverFilters("mbx_personal")).needsPermission).toBe(true);
    const work = await api.mailboxes.serverFilters("mbx_work");
    expect(work.source).toBe("graph");
    expect(work.filters.length).toBeGreaterThan(0);
  });

  it("saves out of office with a range and says when it is active", async () => {
    const { api } = hub();
    const start = new Date(Date.now() - 3600_000).toISOString();
    const end = new Date(Date.now() + 86400_000).toISOString();
    const o = await api.mailboxes.setOutOfOffice("mbx_work", { enabled: true, start, end, subject: "ignored", message: "Away" });
    expect(o).toMatchObject({ enabled: true, active: true, via: "graph", subject: "" });
    const bad = await api.mailboxes.setOutOfOffice("mbx_work", { enabled: true, start: end, end: start, subject: "", message: "x" }).catch((x: unknown) => x);
    expect((bad as ApiError).message).toMatch(/^end:/);
  });
});

describe("calendar invites (FakeHub)", () => {
  it("answers with what happened in the calendar, proposes a time, removes a canceled event", async () => {
    const { h, api } = hub();
    const invite = [...h.messages.values()].find((m) => m.invite?.summary.startsWith("Design review"))!;
    const [r] = (await api.commands([{ id: "c1", type: "invite.respond", messageId: invite.id, response: "accepted", comment: "See you" }])).results;
    expect(r!.data).toEqual({ status: "accepted", sent: true, calendar: "updated" });
    const c = await api.messages.inviteConflicts(invite.id);
    expect(c.calendar).toBe("connected");
    expect(c.conflicts[0]!.summary).toBe("Hiring sync with Amara");
    const [p] = (await api.commands([{ id: "c2", type: "invite.propose", messageId: invite.id, start: invite.invite!.end!, end: invite.invite!.start }])).results;
    expect(p!.ok).toBe(false);
    const canceled = [...h.messages.values()].find((m) => m.invite?.method === "CANCEL")!;
    const [x] = (await api.commands([{ id: "c3", type: "invite.removeEvent", messageId: canceled.id }])).results;
    expect(x!.data).toEqual({ sent: false, calendar: "not_connected" });
    expect(await (await api.messages.inviteIcs(canceled.id)).text()).toContain("STATUS:CANCELLED");
  });
});
