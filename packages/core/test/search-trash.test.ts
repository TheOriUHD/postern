import { afterEach, describe, expect, it } from "vitest";
import type { ThreadListQuery } from "@postern/protocol";
import { listRequests, loadRows, setup, until } from "./helpers";

const query = { view: "search", q: "invoice" } as const;
const cleanups: (() => void)[] = [];
afterEach(() => { while (cleanups.length) cleanups.pop()!(); });

async function ready(q: ThreadListQuery = query) {
  const s = setup();
  cleanups.push(() => { s.client.stop(); s.hub.dispose(); });
  await s.client.start();
  cleanups.push(await loadRows(s.client, q, 1));
  const ids = s.client.cache.getState(q).ids;
  expect(ids.length).toBeGreaterThan(1);
  return { ...s, ids, q };
}

describe("search after moving mail to Trash", () => {
  it("removes a whole conversation immediately, keeping the other hits and respecting explicit Trash search", async () => {
    const { client, ids, q, hub } = await ready();
    const [target, other] = ids;
    const before = listRequests(hub);
    const handle = client.commands.trash([target!]);
    expect(client.cache.getState(q).ids).not.toContain(target);
    expect(client.cache.getState(q).ids).toContain(other);
    expect((await handle.done).ok).toBe(true);
    await until(() => listRequests(hub) > before && !client.cache.getState(q).stale);
    expect(client.cache.getState(q).ids).not.toContain(target);
    const trash = await client.api.threads.list({ view: "search", q: "invoice in:trash" });
    expect(trash.threads.map((row) => row.id)).toContain(target);
  });

  it("archives Inbox hits and refreshes explicit Inbox search without changing all-mail search semantics", async () => {
    const inboxSearch = { view: "search", q: "invoice in:inbox" } as const;
    const { client, ids, hub, store } = await ready(inboxSearch);
    const target = ids.find((id) => store.baseThread(id)?.inInbox)!;
    expect(target).toBeDefined();
    const before = listRequests(hub);
    const handle = client.commands.archive([target]);
    expect(store.get("thread", target)?.inInbox).toBe(false);
    expect((await handle.done).ok).toBe(true);
    await until(() => listRequests(hub) > before && !client.cache.getState(inboxSearch).ids.includes(target));
    const archive = await client.api.threads.list({ view: "archive" });
    expect(archive.threads.map((row) => row.id)).toContain(target);
    const allSearch = await client.api.threads.list(query);
    expect(allSearch.threads.map((row) => row.id)).toContain(target);
    await handle.undo();
    await until(() => client.cache.getState(inboxSearch).ids.includes(target));
  });

  it("restores a rejected optimistic move without a manual refresh", async () => {
    const { client, ids, q, hub } = await ready();
    const target = ids[0]!;
    hub.failCommands = { code: "provider_error", status: 200, count: 1, perCommand: true };
    const handle = client.commands.trash([target]);
    expect(client.cache.getState(q).ids).not.toContain(target);
    expect((await handle.done).ok).toBe(false);
    await until(() => client.cache.getState(q).ids.includes(target));
  });

  it("restores a canceled optimistic move and does not send the command", async () => {
    const { client, ids, q, hub } = await ready();
    const target = ids[0]!;
    const before = hub.requests.filter((r) => r.path === "/commands").length;
    const handle = client.commands.trash([target]);
    await handle.undo();
    await until(() => client.cache.getState(q).ids.includes(target));
    expect(hub.requests.filter((r) => r.path === "/commands").length).toBe(before);
  });

  it("revalidates message rows, even when the changed thread's membership is unknown", async () => {
    const { client, ids, q, hub, store } = await ready({ ...query, unit: "message" });
    const target = ids[0]!;
    const unchanged = ids.find((id) => store.get("messageRow", id)?.id !== store.get("messageRow", target)?.id)!;
    expect(unchanged).toBeDefined();
    expect(store.get("messageRow", target)).toBeDefined();
    const before = listRequests(hub);
    expect((await client.commands.trashMessages([target]).done).ok).toBe(true);
    await until(() => listRequests(hub) > before && !client.cache.getState(q).ids.includes(target));
    expect(client.cache.getState(q).ids).toContain(unchanged);
  });

  it("removes both selected message rows and preserves unselected matches", async () => {
    const { client, ids, q } = await ready({ ...query, unit: "message" });
    expect(ids.length).toBeGreaterThan(2);
    const removed = ids.slice(0, 2);
    expect((await client.commands.trashMessages(removed).done).ok).toBe(true);
    await until(() => removed.every((id) => !client.cache.getState(q).ids.includes(id)));
    expect(client.cache.getState(q).ids).toContain(ids[2]);
  });
});
