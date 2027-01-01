import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { closeAndKeep } from "../src/features/compose/actions";
import { ComposeSession, RETRY_MS, type SessionNotice } from "../src/features/compose/session";
import { fakeHub, offline, settle, type FakeHub } from "./compose-helpers";

vi.mock("sonner", () => ({ toast: Object.assign(vi.fn(), { error: vi.fn(), dismiss: vi.fn() }) }));

let hub: FakeHub;
let notices: SessionNotice[];
beforeEach(() => {
  vi.useFakeTimers();
  hub = fakeHub();
  hub.addIdentity({ id: "idn_1", email: "me@example.com", isDefault: true });
  notices = [];
});
afterEach(() => vi.useRealTimers());

async function written(): Promise<ComposeSession> {
  const s = new ComposeSession({ mc: hub.mc, local: hub.local, onDraftId: () => {}, notify: (n) => notices.push(n) }, { key: "c1" });
  s.setRecipients("to", [{ email: "ada@example.com" }]);
  s.setBody("<p>once</p>");
  await s.save();
  s.setBody("<p>once, final</p>");
  return s;
}

/** The Hub queues the message, the answer is lost and the outbox can't be asked either. */
async function sendWithLostAnswer(s: ComposeSession) {
  hub.loseAnswer("send");
  hub.failWith("outbox", offline(), 1);
  s.beginSend();
  await s.send({ undoSeconds: 10 }).catch(() => {});
  expect(hub.outbox).toHaveLength(1);
  expect(s.view.phase).toBe("editing");
  hub.heal();
}

for (const [name, newHub] of [["a Hub that says already_sending", true], ["an older Hub that says 404", false]] as const) {
  describe(`composer: the answer to Send was lost, ${name}`, () => {
    beforeEach(() => {
      hub.newSend();
      if (newHub) hub.knowsOutbox();
    });

    it("closes as sent once it can ask, and makes no second draft", async () => {
      const s = await written();
      await sendWithLostAnswer(s);
      await vi.advanceTimersByTimeAsync(RETRY_MS[0]! + 100);
      expect(notices.map((n) => n.kind)).toEqual(["alreadySent"]);
      expect(hub.server.size).toBe(0);
      expect(hub.calls.create).toHaveLength(1);
      expect(hub.local.list("usr_1")).toHaveLength(0);
    });

    it("keeps text changed since as a new message and says so", async () => {
      const s = await written();
      await sendWithLostAnswer(s);
      s.setBody("<p>once, final, and a P.S.</p>");
      await vi.advanceTimersByTimeAsync(RETRY_MS[0]! + 100);
      expect(s.view.sendError).toContain("Your latest changes are not in it.");
      expect([...hub.server.values()].map((d) => d.html)).toEqual([expect.stringContaining("P.S.")]);
      expect(hub.outbox).toHaveLength(1);
    });

    it("pressing Send again with changed text does not send a second message by itself", async () => {
      const s = await written();
      await sendWithLostAnswer(s);
      s.setBody("<p>changed</p>");
      s.beginSend();
      await expect(s.send({})).rejects.toThrow(/latest changes are not in it/);
      expect(hub.outbox).toHaveLength(1);
      expect(s.view.phase).toBe("editing");
    });
  });
}

describe("composer: the earlier send may have been delivered", () => {
  it("asks instead of sending a second time by itself", async () => {
    hub.newSend();
    hub.knowsOutbox();
    const s = await written();
    await s.save();
    hub.server.delete(s.id);
    hub.outbox.push({ id: "out_x", draftId: s.id, identityId: "idn_1", subject: "", to: [], status: "failed", maybeSent: true, sendAt: "2026-01-01T00:00:00Z", isUndoWindow: false, createdAt: "2026-01-01T00:00:00Z" });
    s.setBody("<p>again</p>");
    s.beginSend();
    await expect(s.send({})).rejects.toThrow(/may already have been delivered/);
    expect(hub.outbox).toHaveLength(0);
    // The person's own second Send is the answer.
    s.beginSend();
    await s.send({});
    expect(hub.outbox).toHaveLength(1);
  });
});

describe("composer: closing while a file is still uploading", () => {
  const pdf = () => new File(["x"], "contract.pdf", { type: "application/pdf" });

  it("saves the draft once the file is in it", async () => {
    const s = await written();
    const release = hub.hold("upload");
    const up = s.upload([pdf()], false);
    const closing = closeAndKeep(s, hub.mc);
    await settle();
    release();
    await up;
    expect(await closing).toBe(true);
    expect([...hub.server.values()][0]!.attachments.map((a) => a.id)).toEqual(["upl_contract.pdf"]);
  });

  it("does not take a message holding only an uploading file for empty", async () => {
    const s = new ComposeSession({ mc: hub.mc, local: hub.local, onDraftId: () => {}, notify: () => {} }, { key: "c2" });
    const release = hub.hold("upload");
    const up = s.upload([pdf()], false);
    expect(s.hasUserContent()).toBe(true);
    release();
    await up;
  });

  it("does not claim it was saved when the file fails", async () => {
    const s = await written();
    hub.failWith("upload", offline(), 1);
    const up = s.upload([pdf()], false);
    expect(await closeAndKeep(s, hub.mc)).toBe(false);
    await up;
  });
});
