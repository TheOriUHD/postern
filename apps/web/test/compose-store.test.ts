import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("sonner", () => {
  const toast = Object.assign(vi.fn(), { error: vi.fn(), dismiss: vi.fn(), getToasts: vi.fn(() => []) });
  return { toast };
});

import { toast } from "sonner";
import { closeAndKeep, discardCompose, discardDraft, DISCARD_UNDO_MS, sendCompose, sendProblem } from "../src/features/compose/actions";
import { AUTOSAVE_MS } from "../src/features/compose/session";
import { bindComposeClient, closeCompose, compose, maxOpenWindows, openCompose, resetCompose, resetComposeForTests, restoreLocalDrafts, sessionByKey, sessionFor, setLocalDrafts, updateCompose } from "../src/features/compose/store";
import { clearUndo, peekUndo, undoLast } from "../src/lib/undo";
import { fakeHub, offline, settle, type FakeHub } from "./compose-helpers";

let hub: FakeHub;

const windows = () => compose.get().windows;
const said = () => vi.mocked(toast).mock.calls.map((c) => String(c[0]));
const errors = () => vi.mocked(toast.error).mock.calls.map((c) => String(c[0]));
const sendCtx = (over: Partial<Parameters<typeof sendCompose>[1]> = {}) => ({ mc: hub.mc, undoSeconds: 10, formatWhen: () => "tomorrow at 08:00", ...over });

function newMessage(text = "<p>Hello</p>") {
  const key = openCompose({});
  const s = sessionByKey(key)!;
  s.setRecipients("to", [{ email: "ada@example.com" }]);
  s.setBody(text);
  return { key, s };
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.mocked(toast).mockClear();
  vi.mocked(toast.error).mockClear();
  vi.mocked(toast.dismiss).mockClear();
  resetComposeForTests();
  clearUndo();
  hub = fakeHub();
  hub.addIdentity({ id: "idn_1", email: "me@example.com", isDefault: true });
  setLocalDrafts(hub.local);
  bindComposeClient(hub.mc);
});
afterEach(() => {
  vi.useRealTimers();
});

describe("composer windows", () => {
  it("a window is only a view: redrawing, minimizing or going full screen keeps the same message (W-001, W-002)", () => {
    const { key, s } = newMessage("<p>A whole paragraph</p>");
    const win = () => windows().find((w) => w.key === key)!;
    // Every mount asks for the session again and gets the same one.
    expect(sessionFor(win(), hub.mc)).toBe(s);
    updateCompose(key, { minimized: true });
    updateCompose(key, { minimized: false });
    updateCompose(key, { full: true });
    updateCompose(key, { full: false });
    const again = sessionFor(win(), hub.mc);
    expect(again).toBe(s);
    expect(again.body).toBe("<p>A whole paragraph</p>");
    expect(again.view.fields.to).toEqual([{ email: "ada@example.com" }]);
  });

  it("starts loading a reply with the click, not with the first paint", () => {
    hub.addMessage({ id: "msg_1" });
    const key = openCompose({ prefill: { mode: "reply", messageId: "msg_1" }, threadId: "thr_1" });
    expect(hub.calls.prefill).toBe(1);
    expect(sessionByKey(key)!.view.status).toBe("ready");
    // R again on the same message brings the open reply forward instead of opening another.
    const tick = windows()[0]!.focusTick;
    expect(openCompose({ prefill: { mode: "reply", messageId: "msg_1" }, threadId: "thr_1" })).toBe(key);
    expect(windows()).toHaveLength(1);
    expect(windows()[0]!.focusTick).toBe(tick + 1);
    expect(hub.calls.prefill).toBe(1);
  });

  it("opens a draft once, also when its window has only just saved it", async () => {
    const { key, s } = newMessage();
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(windows()[0]!.draftId).toBe(s.id);
    updateCompose(key, { minimized: true });
    expect(openCompose({ draftId: s.id })).toBe(key);
    expect(windows()).toHaveLength(1);
    expect(windows()[0]!.minimized).toBe(false);
  });

  it("shows only as many windows as fit and minimizes the oldest (W-066)", () => {
    expect(maxOpenWindows(390)).toBe(1);
    expect(maxOpenWindows(760)).toBe(1);
    expect(maxOpenWindows(1024)).toBe(2);
    expect(maxOpenWindows(1280)).toBe(2);
    expect(maxOpenWindows(1440)).toBe(3);
    expect(maxOpenWindows(3000)).toBe(3);
    const keys = [openCompose({}), openCompose({}), openCompose({}), openCompose({})];
    expect(windows().map((w) => w.minimized)).toEqual([true, false, false, false]);
    // Bringing the first one back minimizes another, never the one asked for.
    updateCompose(keys[0]!, { minimized: false });
    expect(windows().filter((w) => !w.minimized)).toHaveLength(3);
    expect(windows().find((w) => w.key === keys[0])!.minimized).toBe(false);
  });

  it("closing from anywhere saves first", async () => {
    const { key, s } = newMessage("<p>Not yet saved</p>");
    closeCompose(key);
    expect(windows()).toHaveLength(0);
    await settle();
    expect(hub.server.get(s.id)?.html).toContain("Not yet saved");
    expect(s.isDisposed).toBe(true);
    expect(hub.local.list("usr_1")).toHaveLength(0);
  });

  it("closing while the server can't be reached keeps the text in this browser and brings the window back", async () => {
    hub.failWith("create", offline());
    const { key, s } = newMessage("<p>Offline thoughts</p>");
    closeCompose(key);
    await settle();
    expect(hub.server.size).toBe(0);
    expect(hub.local.list("usr_1").map((c) => c.body)).toEqual(["<p>Offline thoughts</p>"]);
    // The window is back, with the same session and its "not saved" state, not gone quietly.
    expect(windows().map((w) => w.key)).toEqual([key]);
    expect(sessionByKey(key)).toBe(s);
    expect(s.isDisposed).toBe(false);
    expect(s.view.save).toBe("error");
  });
});

describe("unsaved messages come back after a reload", () => {
  it("opens a window for each kept copy, once, without taking the focus", async () => {
    hub.failWith("create", offline());
    const { key, s } = newMessage("<p>Before the reload</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    const id = s.id;
    // The page reloads: memory is gone, the browser copy is not.
    s.dispose({ keepLocal: true });
    resetComposeForTests();
    setLocalDrafts(hub.local);
    bindComposeClient(hub.mc);
    hub.heal();
    expect(key).toBeTruthy();
    expect(restoreLocalDrafts("usr_1")).toBe(1);
    expect(restoreLocalDrafts("usr_1")).toBe(0);
    expect(windows()).toHaveLength(1);
    expect(windows()[0]!.focusTick).toBe(0);
    const back = sessionByKey(windows()[0]!.key)!;
    expect(back.view.restored).toBe(true);
    expect(back.body).toBe("<p>Before the reload</p>");
    await vi.advanceTimersByTimeAsync(10);
    expect(hub.server.get(id)?.html).toContain("Before the reload");
  });

  it("leaves copies alone that another tab is working on, and other people's", () => {
    hub.failWith("create", offline());
    const a = newMessage("<p>a</p>").s;
    a.persistLocalNow();
    const id = a.id;
    a.dispose({ keepLocal: true });
    resetComposeForTests();
    setLocalDrafts(hub.local);
    bindComposeClient(hub.mc);
    expect(restoreLocalDrafts("usr_1", new Set([id]))).toBe(0);
    expect(restoreLocalDrafts("usr_2")).toBe(0);
    expect(windows()).toHaveLength(0);
  });

  it("keeps unsaved text for its writer when the sign-in expires in the middle of a sentence", () => {
    hub.failWith("create", offline());
    newMessage("<p>typed while the session ran out</p>");
    // The app has already forgotten who was signed in by the time the windows are closed.
    hub.setUser(null);
    resetCompose({ keepLocal: true });
    expect(hub.local.list("usr_1").map((c) => c.body)).toEqual(["<p>typed while the session ran out</p>"]);
    expect(hub.local.list("")).toHaveLength(0);
    hub.setUser("usr_1");
    expect(restoreLocalDrafts("usr_1")).toBe(1);
    expect(sessionByKey(windows()[0]!.key)!.body).toBe("<p>typed while the session ran out</p>");
  });

  it("no window carries over to the next person; unsaved text survives only an expired session", () => {
    hub.failWith("create", offline());
    newMessage("<p>mine</p>");
    resetCompose({ keepLocal: true });
    expect(windows()).toHaveLength(0);
    expect(hub.local.list("usr_1").map((c) => c.body)).toEqual(["<p>mine</p>"]);
    restoreLocalDrafts("usr_1");
    expect(windows()).toHaveLength(1);
    // Signed out on purpose: nothing stays behind.
    resetCompose({ keepLocal: false });
    expect(windows()).toHaveLength(0);
    expect(hub.local.list("usr_1")).toHaveLength(0);
  });
});

describe("close: 'Saved to Drafts' only when it is true (W-003, W-067)", () => {
  it("saves, closes and says so", async () => {
    const { key, s } = newMessage("<p>Keep me</p>");
    const closing = closeAndKeep(s, hub.mc);
    await settle();
    expect(await closing).toBe(true);
    expect(windows().some((w) => w.key === key)).toBe(false);
    expect(hub.server.get(s.id)?.html).toContain("Keep me");
    expect(said()).toEqual(["Saved to Drafts"]);
  });

  it("stays open and says nothing of the kind when the save fails", async () => {
    hub.failWith("create", offline());
    const { key, s } = newMessage("<p>Keep me</p>");
    const closing = closeAndKeep(s, hub.mc);
    await settle();
    expect(await closing).toBe(false);
    expect(windows().some((w) => w.key === key)).toBe(true);
    expect(said()).toEqual([]);
    expect(s.view.save).toBe("error");
    expect(s.view.saveError).toMatch(/Can't connect/);
    expect(s.body).toBe("<p>Keep me</p>");
    expect(hub.local.list("usr_1")).toHaveLength(1);
    // Once it works, closing works.
    hub.heal();
    const again = closeAndKeep(s, hub.mc);
    await settle();
    expect(await again).toBe(true);
    expect(said()).toEqual(["Saved to Drafts"]);
  });

  it("says nothing when a draft was only looked at", async () => {
    const { s } = newMessage("<p>Written earlier</p>");
    await closeAndKeep(s, hub.mc);
    vi.mocked(toast).mockClear();
    const writes = hub.calls.create.length + hub.calls.update.length;
    const key = openCompose({ draftId: s.id });
    const again = sessionByKey(key)!;
    expect(again.body).toBe("<p>Written earlier</p>");
    expect(await closeAndKeep(again, hub.mc)).toBe(true);
    expect(said()).toEqual([]);
    expect(hub.calls.create.length + hub.calls.update.length).toBe(writes);
    expect(hub.server.has(s.id)).toBe(true);
  });

  it("leaves no empty draft behind", async () => {
    const key = openCompose({});
    const s = sessionByKey(key)!;
    s.setBody("<p>oops</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.server.size).toBe(1);
    s.setBody("<p></p>");
    const closing = closeAndKeep(s, hub.mc);
    await settle();
    expect(await closing).toBe(true);
    expect(hub.server.size).toBe(0);
    expect(hub.mc.store.get("draft", s.id)).toBeUndefined();
    expect(said()).toEqual([]);
  });

  it("a reply typed into before its quote arrived is stored with the quote when closed", async () => {
    hub.addMessage({ id: "msg_1" });
    hub.prefillAnswer = { html: '<p></p><div class="mc-quote"><div class="mc-attribution">Ada wrote:</div><blockquote>Original</blockquote></div>' };
    const release = hub.hold("prefill");
    const key = openCompose({ prefill: { mode: "reply", messageId: "msg_1" }, threadId: "thr_1" });
    const s = sessionByKey(key)!;
    s.setBody("<p>Quick answer</p>");
    const closing = closeAndKeep(s, hub.mc);
    await settle();
    expect(hub.calls.create).toHaveLength(0);
    release();
    await settle(30);
    expect(await closing).toBe(true);
    const saved = [...hub.server.values()][0]!;
    expect(saved.html).toContain("Quick answer");
    expect(saved.html).toContain('class="mc-quote"');
    expect(said()).toEqual(["Saved to Drafts"]);
  });

  it("closing an untouched reply or new message does nothing at all", async () => {
    hub.addMessage({ id: "msg_1" });
    const key = openCompose({ prefill: { mode: "reply", messageId: "msg_1" } });
    await settle();
    expect(await closeAndKeep(sessionByKey(key)!, hub.mc)).toBe(true);
    const blank = openCompose({});
    expect(await closeAndKeep(sessionByKey(blank)!, hub.mc)).toBe(true);
    expect(hub.calls.create).toHaveLength(0);
    expect(said()).toEqual([]);
    expect(windows()).toHaveLength(0);
  });
});

describe("discard can be undone (W-024)", () => {
  it("removes the draft only after the Undo offer has passed", async () => {
    const { key, s } = newMessage("<p>Maybe not</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    const id = s.id;
    discardCompose(s, hub.mc);
    expect(windows().some((w) => w.key === key)).toBe(false);
    expect(hub.mc.store.get("draft", id)).toBeUndefined();
    expect(said()).toEqual(["Draft discarded"]);
    expect(hub.calls.remove).toHaveLength(0);
    await vi.advanceTimersByTimeAsync(DISCARD_UNDO_MS + 10);
    expect(hub.calls.remove).toEqual([id]);
    expect(hub.server.size).toBe(0);
    expect(s.isDisposed).toBe(true);
  });

  it("Undo (button or Z) brings the window back exactly as it was, unsaved text included", async () => {
    const { key, s } = newMessage("<p>Saved part</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    s.setBody("<p>Saved part and an unsaved part</p>");
    discardCompose(s, hub.mc);
    expect(peekUndo()).toEqual({ label: "Draft discarded" });
    await vi.advanceTimersByTimeAsync(1000);
    await undoLast();
    expect(windows().some((w) => w.key === key)).toBe(true);
    expect(sessionByKey(key)).toBe(s);
    expect(s.body).toBe("<p>Saved part and an unsaved part</p>");
    expect(hub.mc.store.get("draft", s.id)).toBeDefined();
    await vi.advanceTimersByTimeAsync(DISCARD_UNDO_MS + AUTOSAVE_MS);
    expect(hub.calls.remove).toHaveLength(0);
    expect(hub.server.get(s.id)?.html).toContain("an unsaved part");
  });

  it("deletes the draft that a first save still on its way creates, and keeps it out of the list", async () => {
    const { s } = newMessage("<p>Second thoughts</p>");
    const release = hub.hold("create");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(s.view.save).toBe("saving");
    expect(s.view.draftId).toBeUndefined();
    discardCompose(s, hub.mc);
    release();
    await settle();
    // The create landed after the discard: not back in Drafts, and deleted when Undo has passed.
    expect(hub.server.size).toBe(1);
    expect(hub.mc.store.get("draft", s.id)).toBeUndefined();
    await vi.advanceTimersByTimeAsync(DISCARD_UNDO_MS + 10);
    expect(hub.calls.remove).toEqual([s.id]);
    expect(hub.server.size).toBe(0);
  });

  it("puts the draft back in the list when deleting it fails", async () => {
    const { s } = newMessage();
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    hub.failWith("remove", offline());
    discardCompose(s, hub.mc);
    await vi.advanceTimersByTimeAsync(DISCARD_UNDO_MS + 10);
    expect(hub.mc.store.get("draft", s.id)).toBeDefined();
    expect(errors()).toEqual(["Couldn't delete the draft. It is back in Drafts."]);
  });
});

describe("deleting a draft from the Drafts list", () => {
  it("offers Undo, deletes afterwards, and puts the draft back if that fails", async () => {
    const { key, s } = newMessage("<p>List me</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    await closeAndKeep(s, hub.mc);
    expect(windows().some((w) => w.key === key)).toBe(false);
    vi.mocked(toast).mockClear();
    const draft = hub.mc.store.get("draft", s.id)!;
    // Undone: nothing was deleted.
    discardDraft(draft, hub.mc);
    expect(hub.mc.store.get("draft", draft.id)).toBeUndefined();
    expect(said()).toEqual(["Draft discarded"]);
    await undoLast();
    expect(hub.mc.store.get("draft", draft.id)).toBeDefined();
    await vi.advanceTimersByTimeAsync(DISCARD_UNDO_MS + 10);
    expect(hub.calls.remove).toHaveLength(0);
    // Not undone, but the server can't be reached: the draft returns to the list.
    hub.failWith("remove", offline(), 1);
    discardDraft(draft, hub.mc);
    await vi.advanceTimersByTimeAsync(DISCARD_UNDO_MS + 10);
    expect(hub.mc.store.get("draft", draft.id)).toBeDefined();
    expect(errors()).toEqual(["Couldn't delete the draft. It is back in Drafts."]);
    // Third time it goes through.
    discardDraft(draft, hub.mc);
    await vi.advanceTimersByTimeAsync(DISCARD_UNDO_MS + 10);
    expect(hub.server.has(draft.id)).toBe(false);
    expect(hub.mc.store.get("draft", draft.id)).toBeUndefined();
  });

  it("discards through the open window when the draft is being edited", async () => {
    const { key, s } = newMessage("<p>Open and listed</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    discardDraft(hub.mc.store.get("draft", s.id)!, hub.mc);
    expect(windows().some((w) => w.key === key)).toBe(false);
    await undoLast();
    expect(windows().some((w) => w.key === key)).toBe(true);
    expect(s.body).toBe("<p>Open and listed</p>");
  });
});

describe("send (W-014, W-064)", () => {
  it("closes the window at once and sends exactly once, however often Send arrives", async () => {
    const { key, s } = newMessage("<p>Go</p>");
    const a = sendCompose(s, sendCtx());
    const b = sendCompose(s, sendCtx());
    expect(windows().some((w) => w.key === key)).toBe(false);
    expect(said()).toEqual(["Sending…"]);
    await settle(30);
    await Promise.all([a, b]);
    expect(hub.calls.send).toHaveLength(1);
    expect(hub.outbox).toHaveLength(1);
    expect(s.isDisposed).toBe(true);
    expect(errors()).toEqual([]);
  });

  it("brings the window back with the text and the reason when sending fails", async () => {
    const { key, s } = newMessage("<p>Do not lose me</p>");
    s.setSubject("Report");
    hub.failWith("send", offline(), 1);
    hub.failWith("outbox", offline(), 1);
    const sending = sendCompose(s, sendCtx());
    await settle(30);
    await sending;
    expect(windows().some((w) => w.key === key)).toBe(true);
    expect(sessionByKey(key)).toBe(s);
    expect(s.body).toBe("<p>Do not lose me</p>");
    expect(s.view.phase).toBe("editing");
    expect(s.view.sendError).toMatch(/Can't connect/);
    expect(errors()).toEqual(["Couldn't send “Report”"]);
    expect(peekUndo()).toBeNull();
  });

  it("Undo pressed before the Hub has answered still takes the message back", async () => {
    const { s } = newMessage("<p>Too fast</p>");
    const release = hub.hold("send");
    const sending = sendCompose(s, sendCtx());
    await settle(30);
    // Z, or the toast's Undo button.
    const undone = undoLast();
    release();
    await settle(30);
    await Promise.all([sending, undone]);
    expect(hub.calls.cancel).toHaveLength(1);
    expect(hub.outbox).toHaveLength(0);
    // The draft is open again.
    expect(windows()).toHaveLength(1);
    expect(windows()[0]!.draftId).toBe(hub.calls.send[0]);
  });

  it("waits for uploads, then sends without being asked again", async () => {
    const { s } = newMessage("<p>See attached</p>");
    const release = hub.hold("upload");
    const upload = s.upload([new File(["x"], "plan.pdf")], false);
    const sending = sendCompose(s, sendCtx());
    await settle();
    expect(s.view.sendQueued).toBe(true);
    expect(hub.calls.send).toHaveLength(0);
    // A second ⌘↵ while waiting changes nothing.
    void sendCompose(s, sendCtx());
    release();
    await upload;
    await settle(30);
    await sending;
    expect(hub.calls.send).toHaveLength(1);
    expect(hub.calls.create[0]!.attachmentIds).toEqual(["upl_plan.pdf"]);
  });

  it("names what stops a message from going out", () => {
    const base = { identityId: "idn_1", to: [], cc: [], bcc: [], subject: "", attachments: [] };
    expect(sendProblem(base, "none")).toEqual({ field: "to", message: "Add at least one recipient." });
    expect(sendProblem({ ...base, to: [{ email: "ada@example.com" }], cc: [{ email: "anna" }] }, "none")).toEqual({ field: "cc", message: "“anna” is not an email address. Fix or remove it." });
    expect(sendProblem({ ...base, to: [{ email: "ada@example.com" }] }, "ready")).toBeNull();
    expect(sendProblem({ ...base, to: [{ email: "ada@example.com" }], replyMode: "forward" }, "failed")?.field).toBe("quote");
    expect(sendProblem({ ...base, to: [{ email: "ada@example.com" }], replyMode: "reply" }, "failed")).toBeNull();
  });
});
