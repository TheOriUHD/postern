import { afterEach, describe, expect, it } from "vitest";
import { MemoryPersistence } from "../src/persistence";
import { Outbox } from "../src/outbox";
import { apiFor, setup, until } from "./helpers";

describe("undo of commands that move mail", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  async function ready(restore: boolean) {
    const s = setup();
    cleanups.push(() => {
      s.client.stop();
      s.hub.dispose();
    });
    await s.client.start();
    const q = { view: "inbox" as const };
    cleanups.push(s.client.cache.subscribe(q, () => undefined));
    await until(() => s.client.cache.getState(q).loaded);
    const info = s.store.getSingleton("hub")!;
    s.client.sync.applyInfo({
      ...info,
      capabilities: restore ? [...info.capabilities, "commandRestore"] : info.capabilities.filter((c) => c !== "commandRestore"),
    });
    const id = s.client.cache.getState(q).ids.find((x) => !s.store.get("thread", x)?.pinned)!;
    return { ...s, q, id };
  }

  it("asks a Hub with commandRestore to take the command back, and shows the old place at once", async () => {
    const { client, store, hub, q, id } = await ready(true);
    const before = store.get("thread", id)!;
    const h = client.commands.trash([id]);
    await h.done;
    await until(() => store.baseThread(id)?.inInbox === false);
    hub.offline = true;
    client.outbox.setOnline(false);
    await h.undo();
    expect(client.outbox.pending.map((p) => p.command)).toEqual([expect.objectContaining({ type: "command.restore", commandId: h.id })]);
    expect(store.get("thread", id)?.inInbox).toBe(true);
    expect(store.get("thread", id)?.folderIds).toEqual(before.folderIds);
    expect(client.cache.getState(q).ids).toContain(id);
  });

  it("keeps what it shows after a restart with the restore still queued", async () => {
    const { client, store, hub, id } = await ready(true);
    const persistence = new MemoryPersistence();
    const outbox = new Outbox(apiFor(hub), store, { persistence });
    const h = outbox.enqueue({ type: "thread.trash", threadIds: [id] });
    await h.done;
    await client.sync.pullOk();
    await until(() => store.baseThread(id)?.inInbox === false && !store.hasOverlay(h.id));
    outbox.setOnline(false);
    await h.undo();
    expect(store.get("thread", id)?.inInbox).toBe(true);
    const pending = outbox.pending[0]!;
    store.removeOverlay(pending.command.id);
    expect(store.get("thread", id)?.inInbox).toBe(false);
    const after = new Outbox(apiFor(hub), store, { persistence });
    await after.restore({ send: false });
    expect(store.get("thread", id)?.inInbox).toBe(true);
  });

  it("sends the inverse command to an older Hub", async () => {
    const { client, store, id } = await ready(false);
    const h = client.commands.archive([id]);
    await h.done;
    await until(() => store.baseThread(id)?.inInbox === false);
    client.outbox.setOnline(false);
    await h.undo();
    expect(client.outbox.pending.map((p) => p.command.type)).toEqual(["thread.moveToInbox"]);
  });

  it("can take back deleted single messages only where the Hub restores", async () => {
    for (const restore of [true, false]) {
      const { client, store, id } = await ready(restore);
      const message = [...store.values("message")].find((m) => m.threadId === id)?.id ?? "msg_none";
      expect(client.commands.trashMessages([message]).canUndo).toBe(restore);
    }
  });

  it("unmutes and restores after muting", async () => {
    const { client, id } = await ready(true);
    const h = client.commands.mute([id]);
    await h.done;
    client.outbox.setOnline(false);
    await h.undo();
    expect(client.outbox.pending.map((p) => p.command.type)).toEqual(["thread.mute", "command.restore"]);
  });
});
