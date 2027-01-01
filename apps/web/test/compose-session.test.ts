import { ApiError } from "@postern/core";
import type { Draft, Identity } from "@postern/protocol";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { LOCAL_DRAFT_PREFIX } from "../src/features/compose/localDrafts";
import { AUTOSAVE_MS, ComposeSession, LOCAL_WRITE_MS, RETRY_MS, type SessionSeed } from "../src/features/compose/session";
import { fakeHub, offline, settle, type FakeHub } from "./compose-helpers";

let hub: FakeHub;
let seq = 0;

function open(seed: Partial<SessionSeed> = {}, restored?: Parameters<FakeHub["local"]["write"]>[0]) {
  const ids: string[] = [];
  const notices: string[] = [];
  const s = new ComposeSession({ mc: hub.mc, local: hub.local, onDraftId: (_k, id) => ids.push(id), notify: (n) => void (n.kind === "uploadFailed" && notices.push(n.name)) }, { key: `c${++seq}`, ...seed }, restored);
  return { s, ids, notices };
}

const kept = () => hub.local.list("usr_1");
const serverHtml = (id: string) => hub.server.get(id)?.html;

beforeEach(() => {
  vi.useFakeTimers();
  hub = fakeHub();
  hub.addIdentity({ id: "idn_1", email: "me@example.com", isDefault: true, signatureHtml: "<p>Me</p>" });
});
afterEach(() => {
  vi.useRealTimers();
});

describe("composer session: typed text is never lost silently (W-002, W-003, D-001)", () => {
  it("keeps a copy in this browser while typing and saves once typing stops", async () => {
    const { s } = open();
    expect(s.view.status).toBe("ready");
    s.setBody("<p>Hello</p>");
    expect(s.view.save).toBe("dirty");
    await vi.advanceTimersByTimeAsync(LOCAL_WRITE_MS);
    expect(kept().map((c) => c.body)).toEqual(["<p>Hello</p>"]);
    expect(hub.calls.create).toHaveLength(0);
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.calls.create).toHaveLength(1);
    expect(s.view.save).toBe("saved");
    expect(serverHtml(s.id)).toContain("<p>Hello</p>");
    // Confirmed by the server: the local copy has done its job.
    expect(kept()).toHaveLength(0);
  });

  it("a failed save says so, keeps the text here and in the browser, and never says 'saved'", async () => {
    const { s } = open();
    hub.failWith("create", offline());
    s.setBody("<p>Long letter</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS + 10);
    expect(s.view.save).toBe("error");
    expect(s.view.saveError).toBe("Can't connect right now. Check your connection and try again.");
    expect(s.body).toBe("<p>Long letter</p>");
    expect(kept().map((c) => c.body)).toEqual(["<p>Long letter</p>"]);
    // Closing asks for a flush: it reports failure, so nothing may claim "Saved to Drafts".
    expect(await s.flush()).toBe(false);
    expect(s.view.save).toBe("error");
    expect(hub.server.size).toBe(0);
    // Typing on does not make the warning blink away.
    s.setBody("<p>Long letter, continued</p>");
    expect(s.view.save).toBe("error");
  });

  it("tries again by itself and clears the warning once the save gets through", async () => {
    const { s } = open();
    hub.failWith("create", offline());
    s.setBody("<p>Hello</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS + 10);
    expect(s.view.save).toBe("error");
    hub.heal();
    await vi.advanceTimersByTimeAsync(RETRY_MS[0]! + 10);
    expect(s.view.save).toBe("saved");
    expect(s.view.saveError).toBeNull();
    expect(kept()).toHaveLength(0);
    expect(serverHtml(s.id)).toContain("Hello");
  });

  it("taking the window off screen saves at once instead of waiting for the timer", async () => {
    const { s } = open();
    s.setBody("<p>Typed just now</p>");
    s.setSubject("Hi");
    // What the composer does when it unmounts, is minimized, or the page is hidden.
    const done = s.flush({ keepalive: true });
    await settle();
    expect(await done).toBe(true);
    expect(hub.calls.create).toHaveLength(1);
    expect(hub.calls.keepalive).toEqual([true]);
    expect(serverHtml(s.id)).toContain("Typed just now");
    expect(s.isDirty()).toBe(false);
  });

  it("puts the browser copy in place before the last save is even answered", async () => {
    const { s } = open();
    s.setBody("<p>Closing the tab now</p>");
    const release = hub.hold("create");
    // pagehide: the page may be gone before this request comes back.
    const flushing = s.flush({ keepalive: true });
    expect(kept().map((c) => c.body)).toEqual(["<p>Closing the tab now</p>"]);
    release();
    expect(await flushing).toBe(true);
    expect(kept()).toHaveLength(0);
  });

  it("writes the browser copy immediately when the page is closing", () => {
    const { s } = open();
    s.setBody("<p>Half a sentence</p>");
    expect(kept()).toHaveLength(0);
    s.persistLocalNow();
    expect(kept().map((c) => c.body)).toEqual(["<p>Half a sentence</p>"]);
  });

  it("does not say 'saved' while newer text is still on its way", async () => {
    const { s } = open();
    s.setBody("<p>one</p>");
    const release = hub.hold("create");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(s.view.save).toBe("saving");
    s.setBody("<p>one two</p>");
    release();
    await settle();
    expect(s.view.save).toBe("dirty");
    expect(kept().length + (s.isDirty() ? 1 : 0)).toBeGreaterThan(0);
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS + LOCAL_WRITE_MS);
    expect(s.view.save).toBe("saved");
    expect(serverHtml(s.id)).toContain("one two");
    expect(hub.calls.update).toHaveLength(1);
  });

  it("does not create a draft for text that was typed and deleted again, and sends nothing twice", async () => {
    const { s } = open();
    s.setBody("<p>x</p>");
    s.setBody("<p></p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS + LOCAL_WRITE_MS);
    expect(hub.calls.create).toHaveLength(0);
    expect(kept()).toHaveLength(0);
    expect(s.hasUserContent()).toBe(false);
    s.setBody("<p>real</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(await s.flush()).toBe(true);
    expect(await s.flush()).toBe(true);
    expect(hub.calls.create.length + hub.calls.update.length).toBe(1);
  });

  it("a save whose answer was lost is not duplicated and not mistaken for another device", async () => {
    const { s } = open();
    s.setBody("<p>v1</p>");
    hub.loseAnswer("create");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(s.view.save).toBe("error");
    expect(hub.server.size).toBe(1);
    s.setBody("<p>v2</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.server.size).toBe(1);
    expect(serverHtml(s.id)).toContain("v2");
    expect(s.view.save).toBe("saved");
    // Same for an update that reached the server unheard.
    s.setBody("<p>v3</p>");
    hub.loseAnswer("update");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(s.view.save).toBe("error");
    s.setBody("<p>v4</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(s.view.conflict).toBeNull();
    expect(s.view.save).toBe("saved");
    expect(serverHtml(s.id)).toContain("v4");
  });

  it("keeps the text as a new draft when the draft was deleted somewhere else", async () => {
    const { s, ids } = open();
    s.setBody("<p>first</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    const firstId = s.id;
    hub.server.delete(firstId);
    s.setBody("<p>first, and more</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(s.view.save).toBe("saved");
    expect(s.id).not.toBe(firstId);
    expect(serverHtml(s.id)).toContain("first, and more");
    expect(ids).toEqual([firstId, s.id]);
  });

  it("does not create two drafts when re-creating a deleted draft needs a second try", async () => {
    const { s, ids } = open();
    s.setBody("<p>first</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    const firstId = s.id;
    hub.server.delete(firstId);
    // The replacement reaches the server, but the answer is lost.
    hub.loseAnswer("create");
    s.setBody("<p>first, continued</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(s.view.save).toBe("error");
    expect(kept().map((c) => c.id)).toEqual([s.id]);
    s.setBody("<p>first, continued further</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(s.view.save).toBe("saved");
    expect(hub.server.size).toBe(1);
    expect(serverHtml(s.id)).toContain("continued further");
    expect(ids).toEqual([firstId, s.id]);
  });

  it("shows a real change from another device as a choice, and loses neither version", async () => {
    const { s } = open();
    s.setBody("<p>mine</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    s.setBody("<p>mine, edited</p>");
    hub.remoteEdit(s.id, { html: "<p>theirs</p>" });
    expect(s.view.conflict?.html).toBe("<p>theirs</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    // The save was refused; the text is still here and in the browser copy.
    expect(s.view.save).toBe("error");
    expect(s.body).toBe("<p>mine, edited</p>");
    expect(kept()).toHaveLength(1);
    expect(await s.resolveConflict("mine")).toBe(true);
    expect(serverHtml(s.id)).toContain("mine, edited");
    expect(s.view.conflict).toBeNull();
    expect(s.view.save).toBe("saved");
  });

  it("takes over a change from another device when nothing here is unsaved", async () => {
    const { s } = open();
    s.setBody("<p>mine</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    const epoch = s.view.bodyEpoch;
    hub.remoteEdit(s.id, { html: "<p>theirs</p>", subject: "New subject" });
    expect(s.view.conflict).toBeNull();
    expect(s.body).toBe("<p>theirs</p>");
    expect(s.view.fields.subject).toBe("New subject");
    expect(s.view.bodyEpoch).toBe(epoch + 1);
  });

  it("does not leave unsaved text unprotected when the browser store is full", async () => {
    const { s } = open();
    hub.failWith("create", offline());
    hub.storage.limit = 10;
    s.setBody("<p>cannot be stored</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(kept()).toHaveLength(0);
    // The page then asks before it closes (see store.ts, beforeunload).
    expect(s.unprotected).toBe(true);
    hub.storage.limit = Infinity;
    s.persistLocalNow();
    expect(s.unprotected).toBe(false);
  });
});

describe("composer session: one message, however often its window is redrawn (W-001, W-002)", () => {
  it("holds text, recipients, subject, attachments and reminder outside the window", async () => {
    const { s } = open();
    s.setRecipients("to", [{ email: "ada@example.com" }]);
    s.setSubject("Dinner");
    s.setBody("<p>Tonight?</p>");
    s.setFollowUp({ at: "2026-02-01T08:00:00.000Z", label: "Feb 1" });
    await s.upload([new File(["x"], "menu.pdf", { type: "application/pdf" })], false);
    s.selection = { from: 3, to: 3 };
    // "Unmount": the window goes away and a new one is drawn from the same session.
    void s.flush();
    await settle();
    expect(s.body).toBe("<p>Tonight?</p>");
    expect(s.view.fields).toMatchObject({ to: [{ email: "ada@example.com" }], subject: "Dinner" });
    expect(s.view.fields.attachments.map((a) => a.filename)).toEqual(["menu.pdf"]);
    expect(s.view.followUp?.label).toBe("Feb 1");
    expect(s.selection).toEqual({ from: 3, to: 3 });
    expect(serverHtml(s.id)).toContain("Tonight?");
  });

  it("an upload that finishes while the window is off screen still lands in the message", async () => {
    const { s } = open();
    const release = hub.hold("upload");
    const job = s.upload([new File(["x"], "a.txt"), new File(["y"], "b.txt")], false);
    // Both count as uploading from the start: a queued send waits for all of them.
    expect(s.view.uploads.map((u) => u.name)).toEqual(["a.txt", "b.txt"]);
    const settled = s.uploadsSettled();
    release();
    await job;
    expect(await settled).toBe(true);
    expect(s.view.uploads).toHaveLength(0);
    expect(s.view.fields.attachments.map((a) => a.filename)).toEqual(["a.txt", "b.txt"]);
  });

  it("reports a file that could not be attached and tells a waiting send", async () => {
    const { s, notices } = open();
    hub.failWith("upload", new ApiError(413, "too_large", "too large"), 1);
    const settled = s.uploadsSettled();
    await s.upload([new File(["x"], "huge.zip")], false);
    expect(notices).toEqual(["huge.zip"]);
    expect(await settled).toBe(true); // nothing was running when asked
    hub.failWith("upload", offline(), 1);
    const job = s.upload([new File(["x"], "again.zip")], false);
    const waiting = s.uploadsSettled();
    await job;
    expect(await waiting).toBe(false);
  });
});

describe("composer session: reply and forward open at once (W-013, D-031)", () => {
  beforeEach(() => {
    hub.addMessage({ id: "msg_1", from: { email: "ada@example.com", name: "Ada" }, to: [{ email: "me@example.com" }, { email: "bob@example.com" }], subject: "Plans" });
  });

  it("is ready before the Hub has answered, with recipients and subject from the message", async () => {
    const release = hub.hold("prefill");
    const { s } = open({ prefill: { mode: "replyAll", messageId: "msg_1" }, threadId: "thr_1" });
    expect(s.view.status).toBe("ready");
    expect(s.view.fields).toMatchObject({ subject: "Re: Plans", to: [{ email: "ada@example.com", name: "Ada" }, { email: "bob@example.com" }], inReplyToMessageId: "msg_1", identityId: "idn_1" });
    expect(s.view.signature).toBe("<p>Me</p>");
    expect(s.view.quoteState).toBe("loading");
    // Typing already works.
    s.setBody("<p>Sounds good</p>");
    s.setRecipients("to", [{ email: "ada@example.com", name: "Ada" }]);
    hub.prefillAnswer = { to: [{ email: "ada@example.com" }, { email: "bob@example.com" }], subject: "Re: Plans", html: '<p><br></p>\n<div class="mc-signature" data-mc-signature="idn_1"><p>Me</p></div>\n<div class="mc-quote"><blockquote type="cite">Hello</blockquote></div>', replyMode: "replyAll", inReplyToMessageId: "msg_1", identityId: "idn_1" };
    release();
    await settle();
    expect(s.view.quoteState).toBe("ready");
    expect(s.view.quote).toContain("mc-quote");
    // What the user changed stays; their text is untouched.
    expect(s.view.fields.to).toEqual([{ email: "ada@example.com", name: "Ada" }]);
    expect(s.body).toBe("<p>Sounds good</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    const html = serverHtml(s.id)!;
    expect(html.indexOf("Sounds good")).toBeLessThan(html.indexOf("data-mc-signature"));
    expect(html.indexOf("data-mc-signature")).toBeLessThan(html.indexOf("mc-quote"));
    expect(html.match(/data-mc-signature/g)).toHaveLength(1);
  });

  it("opening a reply and closing it untouched creates nothing", async () => {
    hub.prefillAnswer = { html: '<div class="mc-quote">q</div>', to: [{ email: "ada@example.com" }], subject: "Re: Plans" };
    const { s } = open({ prefill: { mode: "reply", messageId: "msg_1" } });
    await settle();
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS * 2);
    expect(s.hasUserContent()).toBe(false);
    expect(s.isDirty()).toBe(false);
    expect(hub.calls.create).toHaveLength(0);
    expect(kept()).toHaveLength(0);
  });

  it("can still reply when the original could not be loaded, and says so", async () => {
    hub.prefillAnswer = offline();
    const { s } = open({ prefill: { mode: "reply", messageId: "msg_1" } });
    await settle();
    expect(s.view.status).toBe("ready");
    expect(s.view.quoteState).toBe("failed");
    expect(s.view.quoteError).toMatch(/Can't connect/);
    hub.prefillAnswer = { html: '<div class="mc-quote">q</div>' };
    s.retryQuote();
    await settle();
    expect(s.view.quoteState).toBe("ready");
  });

  it("keeps the original attachments of a forward that come back as ids (desktop app)", async () => {
    hub.addMessage({
      id: "msg_2",
      subject: "Report",
      attachments: [
        { id: "att_logo", filename: "logo.png", contentType: "image/png", size: 5, inline: true },
        { id: "att_1", filename: "report.pdf", contentType: "application/pdf", size: 1200, inline: false },
      ],
    });
    hub.prefillAnswer = { html: '<div class="mc-forward">orig</div>', subject: "Fwd: Report", replyMode: "forward", forwardOfMessageId: "msg_2", attachmentIds: ["upl_copy1"], includeOriginalAttachments: false };
    const { s } = open({ prefill: { mode: "forward", messageId: "msg_2" } });
    expect(s.view.fields.includeOriginalAttachments).toBe(true);
    await settle();
    expect(s.view.fields.attachments).toEqual([{ id: "upl_copy1", filename: "report.pdf", contentType: "application/pdf", size: 1200 }]);
    expect(s.view.fields.includeOriginalAttachments).toBe(false);
    s.setRecipients("to", [{ email: "cy@example.com" }]);
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.calls.create[0]!.attachmentIds).toEqual(["upl_copy1"]);
  });

  it("waits for the Hub when the message is not on this device, and offers a retry if that fails", async () => {
    hub.prefillAnswer = offline();
    const { s } = open({ prefill: { mode: "reply", messageId: "msg_unknown" } });
    expect(s.view.status).toBe("loading");
    await settle();
    expect(s.view.status).toBe("failed");
    expect(s.view.loadError).toMatch(/Can't connect/);
    hub.prefillAnswer = { to: [{ email: "ada@example.com" }], subject: "Re: X", html: '<p><br></p><div class="mc-quote">q</div>', replyMode: "reply", inReplyToMessageId: "msg_unknown" };
    s.retryLoad();
    await settle();
    expect(s.view.status).toBe("ready");
    expect(s.view.fields.subject).toBe("Re: X");
    expect(s.view.quoteState).toBe("ready");
  });
});

describe("composer session: sending (W-014, ⌘↵ once)", () => {
  it("only the first of two send requests goes through", async () => {
    const { s } = open();
    s.setRecipients("to", [{ email: "ada@example.com" }]);
    s.setBody("<p>Hi</p>");
    expect(s.beginSend()).toBe(true);
    // ⌘↵ reaches the editor and the window around it; a double click does the same.
    expect(s.beginSend()).toBe(false);
    const item = await s.send({ undoSeconds: 10 });
    expect(hub.calls.send).toEqual([item.draftId]);
    expect(hub.calls.create).toHaveLength(1);
    expect(hub.calls.create[0]!.html).toContain("<p>Hi</p>");
    expect(kept()).toHaveLength(0);
  });

  it("sends the latest text even when it was typed a moment ago", async () => {
    const { s } = open();
    s.setRecipients("to", [{ email: "ada@example.com" }]);
    s.setBody("<p>first</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    s.setBody("<p>first and last</p>");
    s.beginSend();
    await s.send({});
    expect(hub.calls.update.at(-1)!.req.html).toContain("first and last");
  });

  it("a failed send puts everything back and explains why", async () => {
    const { s } = open();
    s.setRecipients("to", [{ email: "ada@example.com" }]);
    s.setBody("<p>Important</p>");
    hub.failWith("send", new ApiError(502, "provider_error", "Your mail provider refused the message"), 1);
    s.beginSend();
    await expect(s.send({})).rejects.toBeInstanceOf(ApiError);
    expect(s.view.phase).toBe("editing");
    expect(s.view.sendError).toBe("Something went wrong on your Hub. Try again in a moment.");
    expect(s.body).toBe("<p>Important</p>");
    // Second try works, and the draft is not created again.
    expect(s.beginSend()).toBe(true);
    await s.send({});
    expect(hub.calls.create).toHaveLength(1);
    expect(hub.outbox).toHaveLength(1);
  });

  it("does not report a failure when the message did go into the outbox", async () => {
    const { s } = open();
    s.setRecipients("to", [{ email: "ada@example.com" }]);
    s.setBody("<p>Hi</p>");
    hub.loseAnswer("send");
    s.beginSend();
    const item = await s.send({});
    expect(item.draftId).toBe(s.id);
    expect(hub.outbox).toHaveLength(1);
  });

  it("waits for the quoted original before sending a reply", async () => {
    hub.addMessage({ id: "msg_1" });
    const release = hub.hold("prefill");
    hub.prefillAnswer = { html: '<div class="mc-quote">quoted</div>', to: [{ email: "ada@example.com" }] };
    const { s } = open({ prefill: { mode: "reply", messageId: "msg_1" } });
    s.setBody("<p>ok</p>");
    s.beginSend();
    const sending = s.send({});
    await settle();
    expect(hub.calls.send).toHaveLength(0);
    release();
    await sending;
    expect(hub.calls.create[0]!.html).toContain("quoted");
  });

  it("refuses to send a forward whose original never loaded", async () => {
    hub.addMessage({ id: "msg_1" });
    hub.prefillAnswer = offline();
    const { s } = open({ prefill: { mode: "forward", messageId: "msg_1" } });
    await settle();
    s.setRecipients("to", [{ email: "cy@example.com" }]);
    s.beginSend();
    await expect(s.send({})).rejects.toThrow(/could not be loaded/);
    expect(hub.calls.send).toHaveLength(0);
    expect(s.view.phase).toBe("editing");
  });
});

describe("composer session: opening drafts and kept copies", () => {
  const draft = (over: Partial<Draft> = {}): Draft => ({
    id: "drf_1",
    identityId: "idn_1",
    to: [{ email: "ada@example.com" }],
    cc: [],
    bcc: [],
    subject: "Hello",
    html: '<p>Body <img src="cid:img1@mc" alt="pic"></p><div class="mc-signature" data-mc-signature="1" data-signature="1"><p>Me</p></div>',
    attachments: [{ id: "upl_img", filename: "pic.png", contentType: "image/png", size: 3, contentId: "img1@mc" }],
    createdAt: "2026-01-01T00:00:00.000Z",
    updatedAt: "2026-01-01T00:00:00.000Z",
    ...over,
  });

  it("opens a saved draft with its signature beside the text and its pictures visible", async () => {
    const d = draft();
    hub.server.set(d.id, d);
    hub.mc.store.upsert("draft", d);
    const { s } = open({ draftId: d.id });
    expect(s.view).toMatchObject({ status: "ready", save: "saved", signature: "<p>Me</p>", draftId: "drf_1" });
    await settle();
    // The picture is shown from the uploaded file …
    expect(s.body).toMatch(/src="blob:/);
    // … which is not an edit, and what is sent still refers to it by its id.
    expect(s.isDirty()).toBe(false);
    s.setSubject("Hello again");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.calls.update[0]!.req.html).toContain('src="cid:img1@mc"');
    expect(hub.calls.update[0]!.req.attachmentIds).toEqual(["upl_img"]);
  });

  it("fetches a draft that is not on this device yet, and says when it is gone", async () => {
    const d = draft({ html: "<p>From the server</p>", attachments: [] });
    hub.server.set(d.id, d);
    const { s } = open({ draftId: d.id });
    expect(s.view.status).toBe("loading");
    await settle();
    expect(s.view.status).toBe("ready");
    expect(s.body).toBe("<p>From the server</p>");
    const gone = open({ draftId: "drf_missing" }).s;
    await settle();
    expect(gone.view.status).toBe("failed");
    expect(gone.view.loadError).toMatch(/gone/);
  });

  it("comes back from the browser copy after a reload, and saves it straight away", async () => {
    const first = open().s;
    hub.failWith("create", offline());
    first.setRecipients("to", [{ email: "ada@example.com" }]);
    first.setBody("<p>Written before the crash</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    const copy = kept()[0]!;
    expect(hub.storage.getItem(LOCAL_DRAFT_PREFIX + copy.id)).toContain("Written before the crash");
    // Reload: the old page is gone, only the browser copy is left.
    first.dispose({ keepLocal: true });
    hub.heal();
    const { s } = open({}, copy);
    expect(s.view).toMatchObject({ status: "ready", restored: true, save: "dirty" });
    expect(s.body).toBe("<p>Written before the crash</p>");
    expect(s.view.fields.to).toEqual([{ email: "ada@example.com" }]);
    await vi.advanceTimersByTimeAsync(10);
    expect(s.view.save).toBe("saved");
    expect(serverHtml(copy.id)).toContain("Written before the crash");
    expect(kept()).toHaveLength(0);
  });

  it("prefers the browser copy over the server's older version of the same draft", async () => {
    const d = draft({ html: "<p>old</p>", attachments: [] });
    hub.server.set(d.id, d);
    hub.mc.store.upsert("draft", d);
    const first = open({ draftId: d.id }).s;
    hub.failWith("update", offline());
    first.setBody("<p>old, plus what I typed offline</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    first.dispose({ keepLocal: true });
    hub.heal();
    const { s } = open({ draftId: d.id });
    expect(s.body).toBe("<p>old, plus what I typed offline</p>");
    expect(s.view.restored).toBe(true);
    await vi.advanceTimersByTimeAsync(10);
    expect(serverHtml(d.id)).toContain("what I typed offline");
  });

  it("after a reload whose last save did reach the server, nothing is saved twice and nobody is blamed", async () => {
    const first = open().s;
    first.setBody("<p>v1</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    first.setBody("<p>v1 and the last words</p>");
    // The page closes: the save goes out and arrives, but the page is gone before the answer.
    hub.loseAnswer("update");
    await first.flush({ keepalive: true });
    const id = first.id;
    expect(serverHtml(id)).toContain("the last words");
    const copy = kept()[0]!;
    first.dispose({ keepLocal: true });
    const { s } = open({ draftId: id }, copy);
    await vi.advanceTimersByTimeAsync(10);
    expect(s.view.conflict).toBeNull();
    expect(s.view.save).toBe("saved");
    // Nothing was written again: the server already had these words.
    expect(hub.calls.update.filter((u) => u.req.html.includes("the last words"))).toHaveLength(2);
    expect(serverHtml(id)).toContain("the last words");
    expect(hub.server.size).toBe(1);
    expect(kept()).toHaveLength(0);
  });

  it("a copy that is ahead of this device's own last save simply saves", async () => {
    const first = open().s;
    first.setBody("<p>v1</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    first.setBody("<p>v2</p>");
    hub.loseAnswer("update");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    hub.failWith("update", offline());
    first.setBody("<p>v3, typed just before the crash</p>");
    first.persistLocalNow();
    const copy = kept()[0]!;
    first.dispose({ keepLocal: true });
    hub.heal();
    expect(serverHtml(copy.id)).toContain("v2");
    const { s } = open({ draftId: copy.id }, copy);
    await vi.advanceTimersByTimeAsync(10);
    expect(s.view.conflict).toBeNull();
    expect(s.view.save).toBe("saved");
    expect(serverHtml(copy.id)).toContain("v3, typed just before the crash");
  });

  it("a copy that collides with a change from another device asks, and keeps the text", async () => {
    const first = open().s;
    first.setBody("<p>v1</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    hub.failWith("update", offline());
    first.setBody("<p>v2 typed offline</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    const copy = kept()[0]!;
    first.dispose({ keepLocal: true });
    hub.heal();
    hub.remoteEdit(copy.id, { html: "<p>edited on the phone</p>" });
    const { s } = open({ draftId: copy.id }, copy);
    await vi.advanceTimersByTimeAsync(10);
    expect(s.view.conflict?.html).toBe("<p>edited on the phone</p>");
    expect(s.body).toBe("<p>v2 typed offline</p>");
    expect(kept()).toHaveLength(1);
    expect(serverHtml(copy.id)).toBe("<p>edited on the phone</p>");
  });

  it("never offers one person's unsaved text to another", async () => {
    const { s } = open();
    hub.failWith("create", offline());
    s.setBody("<p>private</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.local.list("usr_1")).toHaveLength(1);
    expect(hub.local.list("usr_2")).toHaveLength(0);
    expect(hub.local.get(s.id, "usr_2")).toBeNull();
    hub.local.clear("usr_2");
    expect(hub.local.list("usr_1")).toHaveLength(0);
  });

  it("a new message gets the sender's signature once; taking it off is remembered", async () => {
    const { s } = open();
    expect(s.view.signature).toBe("<p>Me</p>");
    s.setBody("<p>Hi</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(serverHtml(s.id)!.match(/data-mc-signature/g)).toHaveLength(1);
    expect(serverHtml(s.id)).toContain("<p>Me</p>");
    s.removeSignature();
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(serverHtml(s.id)).not.toContain("<p>Me</p>");
    // The marker stays, so the Hub does not put the signature back when sending.
    expect(serverHtml(s.id)).toContain("data-mc-signature");
    s.restoreSignature();
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(serverHtml(s.id)).toContain("<p>Me</p>");
  });
});

describe("composer session: save and send in one request (D-031)", () => {
  async function saved() {
    const { s } = open();
    s.setRecipients("to", [{ email: "ada@example.com" }]);
    s.setBody("<p>first</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.server.has(s.id)).toBe(true);
    return s;
  }

  it("sends exactly what is on screen in one request where the Hub can", async () => {
    hub.newSend();
    const s = await saved();
    const updates = hub.calls.update.length;
    s.setBody("<p>first and last</p>");
    s.beginSend();
    const item = await s.send({ undoSeconds: 10 });
    expect(hub.calls.update).toHaveLength(updates);
    expect(hub.calls.send).toEqual([item.draftId]);
    expect(hub.calls.sendReq[0]!.draft!.html).toContain("first and last");
    expect(hub.calls.sendReq[0]!.draft!.baseUpdatedAt).toBeTruthy();
    expect(hub.outbox).toHaveLength(1);
    expect(kept()).toHaveLength(0);
  });

  it("a Hub that does not say it can gets save, then send, with the version just saved", async () => {
    hub.newSend(false);
    const s = await saved();
    s.setBody("<p>later</p>");
    const release = hub.hold("send");
    s.beginSend();
    const sending = s.send({});
    await settle();
    expect(hub.calls.sendReq[0]!.draft).toBeUndefined();
    expect(hub.calls.sendReq[0]!.baseUpdatedAt).toBe(hub.server.get(s.id)!.updatedAt);
    expect(hub.calls.update.at(-1)!.req.html).toContain("later");
    release();
    await sending;
    expect(hub.outbox).toHaveLength(1);
  });

  it("a message never saved before is created first, then sent", async () => {
    hub.newSend();
    const { s } = open();
    s.setRecipients("to", [{ email: "ada@example.com" }]);
    s.setBody("<p>quick</p>");
    s.beginSend();
    await s.send({});
    expect(hub.calls.create).toHaveLength(1);
    expect(hub.calls.sendReq[0]!.draft).toBeUndefined();
    expect(hub.outbox).toHaveLength(1);
  });

  it("keeps the window open with the text when another device saved meanwhile, and sends nothing", async () => {
    hub.newSend();
    const s = await saved();
    // Saved on the phone; the change has not reached this browser yet.
    hub.server.set(s.id, { ...hub.server.get(s.id)!, html: "<p>from the phone</p>", updatedAt: "2026-01-01T01:00:00.000Z", lastDeviceId: "dev_other" });
    s.setBody("<p>mine</p>");
    s.beginSend();
    await expect(s.send({})).rejects.toBeInstanceOf(ApiError);
    expect(hub.outbox).toHaveLength(0);
    expect(s.view.phase).toBe("editing");
    expect(s.view.conflict?.html).toBe("<p>from the phone</p>");
    expect(s.view.sendError).toBeNull();
    expect(s.body).toBe("<p>mine</p>");
    expect(serverHtml(s.id)).toBe("<p>from the phone</p>");
    expect(kept()).toHaveLength(1);
    // "Keep mine", then Send: this text goes out.
    expect(await s.resolveConflict("mine")).toBe(true);
    s.beginSend();
    await s.send({});
    expect(hub.outbox).toHaveLength(1);
  });

  it("save, then send: a save from another device in between stops the send", async () => {
    hub.newSend(false);
    const s = await saved();
    s.setBody("<p>mine</p>");
    const release = hub.hold("send");
    s.beginSend();
    const sending = s.send({}).catch((e: unknown) => e);
    await settle();
    hub.remoteEdit(s.id, { html: "<p>from the phone</p>" });
    release();
    expect(ApiError.is(await sending, "conflict")).toBe(true);
    expect(hub.outbox).toHaveLength(0);
    expect(s.view.phase).toBe("editing");
    expect(s.view.conflict?.html).toBe("<p>from the phone</p>");
    expect(s.body).toBe("<p>mine</p>");
  });

  it("a single request whose answer was lost is not sent twice", async () => {
    hub.newSend();
    const s = await saved();
    s.setBody("<p>once</p>");
    hub.loseAnswer("send");
    s.beginSend();
    const item = await s.send({});
    expect(item.draftId).toBe(s.id);
    expect(hub.outbox).toHaveLength(1);
    expect(hub.calls.send).toHaveLength(1);
  });

  it("no answer at all: nothing claimed, text kept here, nothing sent twice later", async () => {
    hub.newSend();
    const s = await saved();
    s.setBody("<p>offline</p>");
    hub.failWith("send", offline(), 1);
    hub.failWith("outbox", offline(), 1);
    s.beginSend();
    await expect(s.send({})).rejects.toBeInstanceOf(ApiError);
    expect(s.view.phase).toBe("editing");
    expect(s.view.sendError).toBeTruthy();
    expect(kept()).toHaveLength(1);
    expect(hub.outbox).toHaveLength(0);
  });

  it("a refused single request falls back to save, then send", async () => {
    hub.newSend();
    const s = await saved();
    s.setBody("<p>again</p>");
    hub.failWith("send", new ApiError(400, "invalid_request", "Unknown field"), 1);
    s.beginSend();
    await s.send({});
    expect(hub.calls.send).toHaveLength(2);
    expect(hub.calls.update.at(-1)!.req.html).toContain("again");
    expect(hub.calls.sendReq[1]!.draft).toBeUndefined();
    expect(hub.outbox).toHaveLength(1);
  });
});

describe("composer session: signature pictures in the text", () => {
  const pic = '<img src="/api/v1/uploads/upl_sig" width="300" height="100" alt="Handwritten signature">';
  const draft = (): Draft => ({
    id: "drf_sig",
    identityId: "idn_1",
    to: [{ email: "ada@example.com" }],
    cc: [],
    bcc: [],
    subject: "Signed",
    html: `<p>Thanks</p><p>${pic}</p>`,
    attachments: [],
    createdAt: "2026-01-01T00:00:00.000Z",
    updatedAt: "2026-01-01T00:00:00.000Z",
  });

  it("shows them from the fetched file where the page can't load their address, and saves the address", async () => {
    const d = draft();
    hub.server.set(d.id, d);
    hub.mc.store.upsert("draft", d);
    const { s } = open({ draftId: d.id });
    await settle();
    expect(s.body).toMatch(/<img src="blob:[^"]+" width="300" height="100"/);
    expect(s.isDirty()).toBe(false);
    s.setSubject("Signed again");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(hub.calls.update[0]!.req.html).toContain(pic);
  });

  it("leaves their address alone where the page loads it itself", async () => {
    (hub.mc.api as unknown as { pathsLoadInPage: boolean }).pathsLoadInPage = true;
    const d = draft();
    hub.server.set(d.id, d);
    hub.mc.store.upsert("draft", d);
    const { s } = open({ draftId: d.id });
    await settle();
    expect(s.body).toContain(pic);
  });
});

describe("composer session: several signatures per address", () => {
  const sigs = (over: Partial<Identity> = {}): Partial<Identity> => ({
    signatures: [
      { id: "sig_full", name: "Full", html: "<p>Ada Full</p>" },
      { id: "sig_short", name: "Short", html: "<p>Ada</p>" },
    ],
    signatureNewId: "sig_full",
    signatureReplyId: "sig_short",
    signatureHtml: "<p>Ada Full</p>",
    signatureReplyHtml: "<p>Ada</p>",
    signaturePlacement: "above",
    ...over,
  });
  beforeEach(() => {
    hub.mc.store.upsert("identity", { ...hub.mc.store.get("identity", "idn_1")!, ...sigs() });
    hub.addIdentity({ id: "idn_2", email: "me2@example.com", ...sigs({ signatureHtml: "<p>Two new</p>", signatureReplyHtml: "<p>Two reply</p>" }) });
    hub.addMessage({ id: "msg_1", from: { email: "ada@example.com", name: "Ada" }, to: [{ email: "me@example.com" }], subject: "Plans" });
  });

  it("starts a new message with the new-mail signature and a reply with the reply one", async () => {
    const fresh = open().s;
    expect(fresh.view.signature).toBe("<p>Ada Full</p>");
    const release = hub.hold("prefill");
    const reply = open({ prefill: { mode: "reply", messageId: "msg_1" } }).s;
    expect(reply.view.signature).toBe("<p>Ada</p>");
    release();
    await settle();
  });

  it("switches to the other sender's reply signature while it wasn't changed, and keeps a chosen one", async () => {
    const release = hub.hold("prefill");
    const { s } = open({ prefill: { mode: "reply", messageId: "msg_1" } });
    s.switchIdentity("idn_2");
    expect(s.view.signature).toBe("<p>Two reply</p>");
    s.switchIdentity("idn_1");
    expect(s.view.signature).toBe("<p>Ada</p>");
    s.chooseSignature("<p>Ada Full</p>");
    s.switchIdentity("idn_2");
    expect(s.view.signature).toBe("<p>Ada Full</p>");
    release();
    await settle();
  });

  it("writes a 'none' marker for a reply without a reply signature", async () => {
    hub.mc.store.upsert("identity", { ...hub.mc.store.get("identity", "idn_1")!, signatureReplyId: "", signatureReplyHtml: "" });
    const release = hub.hold("prefill");
    const { s } = open({ prefill: { mode: "reply", messageId: "msg_1" } });
    expect(s.view).toMatchObject({ signatureRemoved: true });
    hub.prefillAnswer = { html: '<p><br></p>\n<span data-mc-signature="none"></span>\n<div class="mc-quote">q</div>', replyMode: "reply", identityId: "idn_1", to: [{ email: "ada@example.com" }] };
    release();
    await settle();
    s.setBody("<p>Hi</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    expect(serverHtml(s.id)).toContain('<span data-mc-signature="none"></span>');
  });

  it("keeps the signature below the quote when the Hub put it there, also on saving again", async () => {
    const release = hub.hold("prefill");
    const { s } = open({ prefill: { mode: "reply", messageId: "msg_1" } });
    hub.prefillAnswer = { html: '<p><br></p>\n<div class="mc-quote">q</div>\n<div class="mc-signature" data-mc-signature="idn_1"><p>Ada</p></div>', replyMode: "reply", identityId: "idn_1", to: [{ email: "ada@example.com" }] };
    release();
    await settle();
    expect(s.view).toMatchObject({ signature: "<p>Ada</p>", signatureBelow: true });
    s.setBody("<p>Hi</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS);
    const html = serverHtml(s.id)!;
    expect(html.indexOf("mc-quote")).toBeLessThan(html.indexOf("data-mc-signature"));
  });
});
