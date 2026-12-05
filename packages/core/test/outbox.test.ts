import { afterEach, describe, expect, it } from "vitest";
import { MemoryPersistence } from "../src/persistence";
import { MailClient } from "../src/client";
import { setup, until } from "./helpers";

describe("Outbox / optimistic commands", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  async function ready() {
    const s = setup();
    cleanups.push(() => {
      s.client.stop();
      s.hub.dispose();
    });
    await s.client.start();
    const q = { view: "inbox" as const };
    cleanups.push(s.client.cache.subscribe(q, () => undefined));
    await until(() => s.client.cache.getState(q).loaded);
    const unreadId = s.client.cache.getState(q).ids.find((id) => (s.store.get("thread", id)?.unreadCount ?? 0) > 0 && !s.store.get("thread", id)?.pinned)!;
    return { ...s, q, unreadId };
  }

  it("applies optimistically before the Hub answers, then confirms", async () => {
    const { client, store, hub, unreadId } = await ready();
    const h = client.commands.markRead([unreadId]);
    expect(store.get("thread", unreadId)?.unreadCount).toBe(0); // instant
    expect(store.baseThread(unreadId)?.unreadCount).toBeGreaterThan(0); // server state untouched yet
    const res = await h.done;
    expect(res.ok).toBe(true);
    await until(() => store.baseThread(unreadId)?.unreadCount === 0);
    await until(() => !store.hasOverlay(h.id));
    expect(hub.summary(unreadId)?.unreadCount).toBe(0);
  });

  it("rolls back when the Hub rejects a command", async () => {
    const { client, store, hub, q, unreadId } = await ready();
    hub.failCommands = { code: "provider_error", status: 200, count: 1, perCommand: true };
    const failures: string[] = [];
    client.outbox.events.on("failed", (f) => failures.push(f.command.type));
    const h = client.commands.archive([unreadId]);
    expect(client.cache.getState(q).ids).not.toContain(unreadId);
    const res = await h.done;
    expect(res.ok).toBe(false);
    expect(failures).toEqual(["thread.archive"]);
    expect(store.get("thread", unreadId)?.inInbox).toBe(true);
    expect(client.cache.getState(q).ids).toContain(unreadId);
  });

  it("rolls back a whole batch on a permanent HTTP error", async () => {
    const { client, store, hub, q } = await ready();
    const id = client.cache.getState(q).ids.find((x) => !store.get("thread", x)?.flagged)!;
    hub.failCommands = { code: "invalid_request", status: 400, count: 1 };
    const h = client.commands.flag([id], true);
    expect(store.get("thread", id)?.flagged).toBe(true);
    expect((await h.done).ok).toBe(false);
    expect(store.get("thread", id)?.flagged).toBe(false);
  });

  it("undo cancels a queued command locally, or sends the inverse once sent", async () => {
    const { client, store, hub, q, unreadId } = await ready();
    // Cancel before it's sent (batch delay not elapsed).
    const sent = () => hub.requests.filter((r) => r.path === "/commands").length;
    const n = sent();
    const h1 = client.commands.archive([unreadId]);
    await h1.undo();
    expect(store.get("thread", unreadId)?.inInbox).toBe(true);
    await new Promise((r) => setTimeout(r, 60));
    expect(sent()).toBe(n);

    // Undo after the Hub accepted it: inverse is sent.
    const h2 = client.commands.archive([unreadId]);
    expect(h2.canUndo).toBe(true);
    await h2.done;
    await until(() => hub.summary(unreadId)?.inInbox === false);
    await h2.undo();
    expect(client.cache.getState(q).ids).toContain(unreadId);
    await until(() => hub.summary(unreadId)?.inInbox === true);
  });

  it("undo restores per-thread previous values (snooze, trash from a folder)", async () => {
    const { client, store, hub, unreadId } = await ready();
    const h = client.commands.snooze([unreadId], new Date(Date.now() + 3600_000));
    expect(store.get("thread", unreadId)?.snoozedUntil).toBeTruthy();
    await h.done;
    await h.undo();
    await until(() => !hub.summary(unreadId)?.snoozedUntil);
    expect(store.get("thread", unreadId)?.snoozedUntil).toBeUndefined();

    const t = await client.commands.trash([unreadId]).done;
    expect(t.ok).toBe(true);
    await until(() => hub.summary(unreadId)?.inInbox === false);
  });

  it("queues while offline, retries, and survives a restart via persistence", async () => {
    const { hub } = setup();
    const persistence = new MemoryPersistence();
    const client = new MailClient({ client: "web", transport: hub.transport, socketFactory: hub.socketFactory, persistence, lifecycle: null });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    const q = { view: "inbox" as const };
    cleanups.push(client.cache.subscribe(q, () => undefined));
    await until(() => client.cache.getState(q).loaded);
    const id = client.cache.getState(q).ids[2]!;

    hub.offline = true;
    const h = client.commands.flag([id], true);
    expect(client.store.get("thread", id)?.flagged).toBe(true);
    await until(() => hub.requests.length > 0 && client.outbox.pendingCount.get() === 1);
    await new Promise((r) => setTimeout(r, 80));
    expect(client.outbox.pending).toHaveLength(1);
    const saved = await persistence.get<unknown[]>("outbox:pending");
    expect(saved).toHaveLength(1);

    // Restart while still offline: overlay is re-applied from persistence.
    client.stop();
    const again = new MailClient({ client: "web", transport: hub.transport, socketFactory: hub.socketFactory, persistence, lifecycle: null });
    cleanups.push(() => again.stop());
    await again.restore();
    await again.outbox.restore();
    expect(again.outbox.pending).toHaveLength(1);

    hub.offline = false;
    again.outbox.setOnline(true);
    await until(() => again.outbox.pendingCount.get() === 0, 3000);
    expect(hub.summary(id)?.flagged).toBe(true);
    void h;
  });
});

describe("Outbox events", () => {
  it("announces queued and confirmed commands (undo stacks, toasts)", async () => {
    const { hub, client } = setup();
    try {
      await client.start();
      const tid = hub.allSummaries()[0]!.id;
      client.store.upsert("thread", hub.summary(tid)!);
      const seen: string[] = [];
      client.outbox.events.on("enqueued", (e) => seen.push(`queued ${e.command.type} undoable=${e.undoable} canUndo=${e.handle.canUndo}`));
      client.outbox.events.on("confirmed", (e) => seen.push(`confirmed ${e.command.type}`));
      const flagged = hub.summary(tid)!.flagged;
      const h = client.commands.flag([tid], !flagged);
      expect(seen).toEqual(["queued thread.flag undoable=true canUndo=true"]);
      await h.done;
      await h.undo(); // already sent: the inverse is queued, and it is not itself undoable
      await until(() => client.outbox.pendingCount.get() === 0);
      expect(seen).toEqual(["queued thread.flag undoable=true canUndo=true", "confirmed thread.flag", "queued thread.flag undoable=false canUndo=false", "confirmed thread.flag"]);
    } finally {
      client.stop();
      hub.dispose();
    }
  });
});

describe("FakeHub on React Native-like runtimes", () => {
  it("accepts uploads from a FormData without .get (RN getParts)", async () => {
    const { FakeHub } = await import("../src/fake");
    const hub = new FakeHub({ start: "signedIn" });
    const rnForm = { getParts: () => [{ fieldName: "file", name: "photo.jpg", type: "image/jpeg", uri: "file:///x.jpg" }, { fieldName: "inline", string: "1" }] };
    const res = await hub.transport({ method: "POST", url: "/api/v1/uploads", headers: { "X-MC-Client": "ios" }, body: rnForm as unknown as FormData });
    expect(res.status).toBe(200);
    const up = (await res.json()) as { filename: string; contentId?: string };
    expect(up.filename).toBe("photo.jpg");
    expect(up.contentId).toBeTruthy();
    hub.dispose();
  });
});
