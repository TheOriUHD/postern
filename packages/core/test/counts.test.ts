import { afterEach, describe, expect, it } from "vitest";
import type { Counts, ThreadSummary } from "@postern/protocol";
import { matchesQuery } from "../src/views";
import { setup, sleep, until } from "./helpers";

describe("counts: one request at a time, own actions applied at once (D-005, D-026, M-056)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });
  function started(opts: Parameters<typeof setup>[0] = {}) {
    const ctx = setup(opts);
    cleanups.push(() => {
      ctx.client.stop();
      ctx.hub.dispose();
    });
    return ctx;
  }
  const countRequests = (hub: { requests: Array<{ path: string }> }) => hub.requests.filter((r) => r.path === "/counts").length;
  const counts = (client: { store: { getSingleton(n: "counts"): Counts | null } }) => client.store.getSingleton("counts")!;

  async function ready(opts: Parameters<typeof setup>[0] = {}) {
    const ctx = started(opts);
    await ctx.client.start();
    await until(() => ctx.client.sync.connection.get().live && ctx.client.store.getSingleton("counts") !== null);
    return ctx;
  }

  function unreadInboxThread(ctx: Awaited<ReturnType<typeof ready>>): ThreadSummary {
    const pctx = { folders: ctx.store.all("folder"), spaces: ctx.store.all("space"), now: Date.now() };
    const t = ctx.hub.allSummaries().find((x) => x.unreadCount > 0 && !x.pinned && matchesQuery(x, { view: "inbox" }, pctx) === true)!;
    ctx.store.upsert("thread", t); // as if a list had loaded it
    return ctx.store.get("thread", t.id)!;
  }

  it("moves the badges in the same tick as the row, then settles on the server's numbers", async () => {
    const ctx = await ready();
    const { hub, client } = ctx;
    const t = unreadInboxThread(ctx);
    const before = counts(client);
    const requests = countRequests(hub);
    let notifications = 0;
    cleanups.push(client.store.subscribe("counts", () => notifications++));

    const h = client.commands.archive([t.id]);
    const now = counts(client);
    expect(now.views.inbox).toEqual({ total: before.views.inbox!.total - 1, unread: before.views.inbox!.unread - 1 });
    expect(now.splits[t.category]).toEqual({ total: before.splits[t.category]!.total - 1, unread: before.splits[t.category]!.unread - 1 });
    expect(now.mailboxes[t.mailboxIds[0]!]!.inboxUnread).toBe(before.mailboxes[t.mailboxIds[0]!]!.inboxUnread - 1);
    expect(now.views.starred).toBe(before.views.starred); // untouched buckets keep their objects
    expect(countRequests(hub)).toBe(requests); // no round trip was needed
    expect(notifications).toBe(1);

    await h.done;
    await until(() => countRequests(hub) > requests && client.outbox.pendingCount.get() === 0);
    await sleep(450);
    expect(counts(client)).toEqual(hub.counts({}));
    expect(counts(client).views.inbox!.total).toBe(before.views.inbox!.total - 1); // applied once, not twice
    expect(client.sync.counts.adjusted).toBe(false);
  });

  it("never shows the old number again between the command's echo and the fresh counts", async () => {
    const ctx = await ready({ latency: [10, 20] });
    const { client } = ctx;
    const t = unreadInboxThread(ctx);
    const before = counts(client).views.inbox!.unread;
    const seen: number[] = [];
    cleanups.push(client.store.subscribe("counts", () => seen.push(counts(client).views.inbox!.unread)));
    const h = client.commands.markRead([t.id]);
    await h.done;
    await until(() => !client.sync.counts.adjusted && client.outbox.pendingCount.get() === 0);
    await sleep(500);
    expect(seen.length).toBeGreaterThan(0);
    expect(seen.every((n) => n === before - 1)).toBe(true);
  });

  it("takes the change back at once when the Hub rejects the command or the user undoes it", async () => {
    const ctx = await ready();
    const { hub, client } = ctx;
    const t = unreadInboxThread(ctx);
    const before = counts(client);

    hub.failCommands = { code: "provider_error", status: 200, count: 1, perCommand: true };
    const h = client.commands.archive([t.id]);
    expect(counts(client).views.inbox!.total).toBe(before.views.inbox!.total - 1);
    const r = await h.done;
    expect(r.ok).toBe(false);
    expect(counts(client)).toEqual(before);

    const h2 = client.commands.markRead([t.id]);
    expect(counts(client).views.inbox!.unread).toBe(before.views.inbox!.unread - 1);
    await h2.undo(); // still queued: canceled locally
    expect(counts(client)).toEqual(before);
  });

  it("adds up several pending actions and counts tags and stars", async () => {
    const ctx = await ready();
    const { hub, client } = ctx;
    const t = unreadInboxThread(ctx);
    const tag = [...hub.tags.keys()].find((id) => !t.tagIds.includes(id))!;
    const before = counts(client);
    client.commands.tag([t.id], tag, true);
    client.commands.flag([t.id], true);
    client.commands.markRead([t.id]);
    const now = counts(client);
    expect(now.tags[tag]).toEqual({ total: before.tags[tag]!.total + 1, unread: before.tags[tag]!.unread });
    if (!t.flagged) expect(now.views.starred!.total).toBe(before.views.starred!.total + 1);
    // Starred while unread (+1), then read (−1); an already starred thread only loses its unread mark.
    expect(now.views.starred!.unread).toBe(before.views.starred!.unread - (t.flagged ? 1 : 0));
    expect(now.views.inbox).toEqual({ total: before.views.inbox!.total, unread: before.views.inbox!.unread - 1 });
    await until(() => client.outbox.pendingCount.get() === 0 && !client.sync.counts.adjusted);
    await sleep(450);
    expect(counts(client)).toEqual(hub.counts({}));
  });

  it("runs one /counts request at a time and at most one more for everything asked meanwhile", async () => {
    const { hub, client } = await ready({ latency: [20, 20] });
    await sleep(450);
    const n = countRequests(hub);
    const a = client.sync.refreshCounts();
    for (let i = 0; i < 10; i++) void client.sync.refreshCounts();
    client.sync.scheduleCounts(0);
    await a;
    await sleep(100);
    expect(countRequests(hub)).toBe(n + 2);
  });

  it("does not ask again for the scope it already shows, and drops an answer for a scope that was left", async () => {
    const { hub, client } = await ready({ latency: [20, 20] });
    await sleep(450);
    const n = countRequests(hub);
    client.sync.setCountsScope({});
    client.sync.setCountsScope({ space: undefined });
    await sleep(60);
    expect(countRequests(hub)).toBe(n);

    const space = [...hub.spaces.keys()][0]!;
    client.sync.setCountsScope({ space });
    client.sync.setCountsScope({}); // changed their mind while the request for `space` runs
    await until(() => countRequests(hub) === n + 2);
    await sleep(80);
    expect(counts(client)).toEqual(hub.counts({}));
    expect(countRequests(hub)).toBe(n + 2);
  });

  it("an unchanged answer keeps the counts object (no re-render)", async () => {
    const { client } = await ready();
    await sleep(450);
    const before = counts(client);
    let calls = 0;
    cleanups.push(client.store.subscribe("counts", () => calls++));
    await client.sync.refreshCounts();
    expect(counts(client)).toBe(before);
    expect(calls).toBe(0);
  });
});
