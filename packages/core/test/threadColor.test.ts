import type { ThreadSummary } from "@postern/protocol";
import { describe, expect, it } from "vitest";
import { inverseOf, overlayFor } from "../src/outbox";
import { newStore, setup, until } from "./helpers";

const thread = (id: string, color?: ThreadSummary["color"]) => ({ id, flagged: false, mailboxIds: [], folderIds: [], ...(color !== undefined ? { color } : {}) }) as unknown as ThreadSummary;

describe("thread.color", () => {
  it("sets and removes the color optimistically", () => {
    const store = newStore();
    const set = overlayFor({ id: "c1", type: "thread.color", threadIds: ["a"], color: 3 }, store)!;
    expect(set.thread!(thread("a"))).toMatchObject({ color: 3 });
    const off = overlayFor({ id: "c2", type: "thread.color", threadIds: ["a"], color: null }, store)!;
    expect("color" in off.thread!(thread("a", 3))!).toBe(false);
  });

  it("undo gives every conversation back the color it had", () => {
    const store = newStore();
    for (const th of [thread("a", 1), thread("b"), thread("c", 1), thread("d", 4)]) store.upsert("thread", th);
    expect(inverseOf({ id: "c", type: "thread.color", threadIds: ["a", "b", "c", "d"], color: 4 }, store)).toEqual([
      { type: "thread.color", threadIds: ["a", "c"], color: 1 },
      { type: "thread.color", threadIds: ["b"], color: null },
    ]);
    expect(inverseOf({ id: "c", type: "thread.color", threadIds: ["b"], color: null }, store)).toEqual([]);
  });

  it("is kept by the Hub, shows at once and can be undone", async () => {
    const { hub, client, store } = setup();
    const q = { view: "inbox" as const };
    await client.start();
    const stop = client.cache.subscribe(q, () => undefined);
    await until(() => client.cache.getState(q).loaded);
    const id = client.cache.getState(q).ids[0]!;
    const h = client.commands.color([id], 5);
    expect(store.get("thread", id)?.color).toBe(5);
    await h.done;
    expect(hub.summary(id)?.color).toBe(5);
    await h.undo();
    await until(() => hub.summary(id)?.color === undefined && store.get("thread", id)?.color === undefined);
    stop();
    client.stop();
    hub.dispose();
  });
});
