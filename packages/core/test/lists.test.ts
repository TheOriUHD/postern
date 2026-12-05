import { afterEach, describe, expect, it } from "vitest";
import type { ThreadListQuery } from "@postern/protocol";
import { listRequests, loadRows, noRetries, setup, sleep, until } from "./helpers";

const ALL: ThreadListQuery = { view: "all" };
const INBOX: ThreadListQuery = { view: "inbox" };

describe("thread lists: a refresh never resets what is loaded (D-007, D-009, W-008, M-008, M-009)", () => {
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

  it("keeps 600 loaded rows, their order, their identities and the cursor across a revalidate", async () => {
    const { hub, client } = started();
    hub.addThreads(700);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 600));
    const before = client.cache.getState(ALL);
    expect(before.ids.length).toBeGreaterThanOrEqual(600);
    const threads = before.ids.map((id) => client.store.get("thread", id));
    let notified = 0;
    cleanups.push(client.store.subscribe("thread", () => notified++));

    const heads = listRequests(hub, "head");
    await client.cache.revalidate(ALL);
    expect(listRequests(hub, "head")).toBe(heads + 1);

    const after = client.cache.getState(ALL);
    expect(after.ids).toBe(before.ids); // nothing changed: the very same array
    expect(after.nextCursor).toBe(before.nextCursor);
    expect(after.status).toBe("idle");
    expect(after.stale).toBe(false);
    expect(after.ids.map((id) => client.store.get("thread", id))).toEqual(threads);
    after.ids.forEach((id, i) => expect(client.store.get("thread", id)).toBe(threads[i]));
    expect(notified).toBe(0); // 100 refetched summaries, none different: no thread notification

    // "Load more" continues exactly where the list ended.
    await client.cache.loadMore(ALL);
    const more = client.cache.getState(ALL);
    expect(more.ids.slice(0, before.ids.length)).toEqual(before.ids);
    expect(more.ids.length).toBe(before.ids.length + 50);
    expect(new Set(more.ids).size).toBe(more.ids.length);
  });

  it("merges mail that arrived without a change-feed entry at the top and keeps the tail", async () => {
    const { hub, client } = started();
    hub.addThreads(400);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 300));
    const before = client.cache.getState(ALL).ids;
    // A backfill tick: new rows on the server, only an "invalidate" in the change log.
    const fresh = hub.addThreads(3, { newer: true, invalidate: true });
    await until(() => client.cache.getState(ALL).ids.includes(fresh[0]!));
    await until(() => client.cache.getState(ALL).status === "idle");
    const after = client.cache.getState(ALL).ids;
    expect(after.slice(0, 3)).toEqual(fresh);
    expect(after.slice(3)).toEqual(before);
  });

  it("moves a deep row that got new mail to the top without dropping the rows in between", async () => {
    const { hub, client } = started();
    hub.addThreads(400);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 300));
    const before = [...client.cache.getState(ALL).ids];
    const deep = before[250]!;
    client.stop(); // no change feed: the client learns about it from the refresh only
    hub.deliver({ threadId: deep, from: { name: "Late", email: "late@example.net" }, subject: "Re: old", text: "New reply" });
    await client.cache.revalidate(ALL);
    const after = client.cache.getState(ALL).ids;
    expect(after[0]).toBe(deep);
    expect(after.length).toBe(before.length);
    expect(after.slice(1)).toEqual(before.filter((id) => id !== deep));
  });

  it("drops a row the server no longer lists between two unmoved rows", async () => {
    const { hub, client } = started();
    hub.addThreads(200);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 150));
    const before = [...client.cache.getState(ALL).ids];
    const gone = before[5]!;
    client.stop();
    // Deleted on another device while this one was not listening.
    for (const m of hub.threadMessages(gone)) hub.messages.delete(m.id);
    hub.meta.delete(gone);
    await client.cache.revalidate(ALL);
    const after = client.cache.getState(ALL).ids;
    expect(after).not.toContain(gone);
    expect(after).toEqual(before.filter((id) => id !== gone));
  });

  it("a refresh does not bring back a row the user just archived, nor lose it from Archive", async () => {
    const { hub, client } = started();
    await client.start();
    const archive: ThreadListQuery = { view: "archive" };
    cleanups.push(await loadRows(client, INBOX, 1), await loadRows(client, archive, 1));
    const tid = client.cache.getState(INBOX).ids[4]!;
    client.outbox.setOnline(false); // the command stays queued: the server still lists it in the inbox
    client.commands.archive([tid]);
    await Promise.all([client.cache.revalidate(INBOX), client.cache.revalidate(archive)]);
    expect(client.cache.getState(INBOX).ids).not.toContain(tid);
    expect(client.cache.getState(archive).ids).toContain(tid);
    void hub;
  });

  it("replaces the list when the server says it ends inside the refreshed window", async () => {
    const { hub, client } = started();
    await client.start();
    const q: ThreadListQuery = { view: "starred" };
    cleanups.push(await loadRows(client, q, 1));
    const before = [...client.cache.getState(q).ids];
    expect(before.length).toBeGreaterThan(1);
    client.stop();
    const victim = before[before.length - 1]!;
    for (const m of hub.threadMessages(victim)) hub.messages.set(m.id, { ...m, flagged: false });
    await client.cache.revalidate(q);
    expect(client.cache.getState(q).ids).toEqual(before.slice(0, -1));
    expect(client.cache.getState(q).nextCursor).toBeNull();
  });

  it("re-reads stale rows around the viewport lazily and leaves the rest alone", async () => {
    const { hub, client } = started();
    hub.addThreads(500);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 400));
    const before = [...client.cache.getState(ALL).ids];
    client.stop();
    // A row deep in the list disappears on the server; the user is looking right at that area.
    const gone = before[310]!;
    for (const m of hub.threadMessages(gone)) hub.messages.delete(m.id);
    hub.meta.delete(gone);
    client.cache.setViewport(ALL, 300, 320, { autoLoadMore: false });
    client.cache.invalidate();
    await until(() => !client.cache.getState(ALL).ids.includes(gone));
    await until(() => client.cache.getState(ALL).status === "idle");
    const after = client.cache.getState(ALL).ids;
    expect(after).toEqual(before.filter((id) => id !== gone));
    // One head request and one for the visible stretch — not the whole list.
    const pages = hub.requests.filter((r) => r.path === "/threads").slice(-2);
    expect(pages[0]!.query).not.toMatch(/cursor=/);
    expect(pages[1]!.query).toMatch(/cursor=/);
  });

  it("finds out that a list which was complete has grown at its end (backfill)", async () => {
    const { hub, client } = started();
    hub.addThreads(120);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 10_000));
    const before = client.cache.getState(ALL);
    expect(before.nextCursor).toBeNull();
    expect(before.ids.length).toBeGreaterThan(150);
    // The backfill adds older mail below everything that is loaded.
    hub.addThreads(80, { invalidate: true });
    await until(() => client.cache.getState(ALL).nextCursor !== null);
    const mid = client.cache.getState(ALL);
    expect(mid.ids.slice(0, before.ids.length)).toEqual(before.ids);
    while (client.cache.getState(ALL).nextCursor) await client.cache.loadMore(ALL);
    expect(client.cache.getState(ALL).ids.length).toBe(before.ids.length + 80);
  });

  it("starts over after a re-bootstrap, because local rows can't be trusted then — but keeps its length", async () => {
    const { hub, client } = started();
    hub.addThreads(200);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 150));
    const loaded = client.cache.getState(ALL).ids.length;
    hub.expireCursorsBefore(hub.seq + 1);
    hub.emit("tag", "upsert", "tag_new", { id: "tag_new", name: "New", color: "#000", sortOrder: 9 });
    await until(() => hub.requests.filter((r) => r.path === "/sync/bootstrap").length === 2);
    hub.expireCursorsBefore(0);
    // Re-read from the top as far as it was loaded (it does not shrink to one page under the thumb).
    await until(() => client.cache.getState(ALL).status === "idle" && !client.cache.getState(ALL).stale && listRequests(hub, "page") > 0);
    const server = (await client.api.threads.list({ ...ALL, limit: 200 })).threads.map((t) => t.id);
    expect(client.cache.getState(ALL).ids.length).toBe(loaded);
    expect(client.cache.getState(ALL).ids).toEqual(server.slice(0, loaded));
    expect(client.cache.getState(ALL).nextCursor).not.toBeNull();
  });
});

describe("thread lists: requests (D-026, D-027, W-026, M-010, M-064, W-054)", () => {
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

  it("reports 'loading' from the first read, before any subscriber started the load", () => {
    const { client } = started();
    const s = client.cache.getState({ view: "inbox", split: "people" });
    expect(s.status).toBe("loading");
    expect(s.loaded).toBe(false);
    expect(s.ids).toEqual([]);
  });

  it("publishes a result and 'no longer busy' together: one notification per step", async () => {
    const { hub, client } = started();
    hub.addThreads(100);
    await client.start();
    const seen: string[] = [];
    cleanups.push(client.cache.subscribe(ALL, () => seen.push(`${client.cache.getState(ALL).status}:${client.cache.getState(ALL).ids.length}`)));
    await until(() => client.cache.getState(ALL).loaded);
    await client.cache.revalidate(ALL);
    await client.cache.loadMore(ALL);
    expect(seen).toEqual(["idle:50", "revalidating:50", "idle:50", "loadingMore:50", "idle:100"]);
  });

  it("select() re-renders a rows component only when the ids change, not on every status flip", async () => {
    const { hub, client } = started();
    hub.addThreads(100);
    await client.start();
    const rows = client.cache.select(ALL, (s) => s.ids);
    const busy = client.cache.select(ALL, (s) => ({ refreshing: s.refreshing, more: s.loadingMore }), (a, b) => a.refreshing === b.refreshing && a.more === b.more);
    let rowRenders = 0;
    let busyRenders = 0;
    cleanups.push(rows.subscribe(() => rowRenders++), busy.subscribe(() => busyRenders++));
    await until(() => client.cache.getState(ALL).loaded); // subscribing started the load
    expect(rowRenders).toBe(1);
    const ids = rows.getSnapshot();
    expect(rows.getSnapshot()).toBe(ids);
    await client.cache.revalidate(ALL); // refreshing on, off — same rows
    expect(rowRenders).toBe(1);
    expect(busyRenders).toBe(2);
    await client.cache.loadMore(ALL);
    expect(rowRenders).toBe(2);
    expect(rows.getSnapshot().length).toBe(ids.length + 50);
  });

  it("loads more while a refresh is in flight, and joins instead of duplicating requests", async () => {
    const { hub, client } = started({ latency: [15, 15] });
    hub.addThreads(300);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 100));
    const before = client.cache.getState(ALL).ids.length;
    const heads = listRequests(hub, "head");
    const pages = listRequests(hub, "page");

    const r1 = client.cache.revalidate(ALL);
    const r2 = client.cache.revalidate(ALL);
    expect(client.cache.getState(ALL).refreshing).toBe(true);
    const m1 = client.cache.loadMore(ALL);
    const m2 = client.cache.loadMore(ALL);
    expect(client.cache.getState(ALL).status).toBe("loadingMore");
    expect(client.cache.getState(ALL).loadingMore).toBe(true);
    await Promise.all([r1, r2, m1, m2]);

    expect(listRequests(hub, "head")).toBe(heads + 1);
    expect(listRequests(hub, "page")).toBe(pages + 1);
    const s = client.cache.getState(ALL);
    expect(s.ids.length).toBe(before + 50);
    expect(s.status).toBe("idle");
    expect(s.refreshing).toBe(false);
  });

  it("runs once more when an invalidation arrives during a refresh", async () => {
    const { hub, client } = started({ latency: [20, 20] });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    await until(() => client.cache.getState(INBOX).status === "idle");
    const heads = listRequests(hub, "head");
    const run = client.cache.revalidate(INBOX);
    client.cache.invalidate();
    client.cache.invalidate();
    await run;
    await sleep(300); // the invalidation timer must not start a third one
    expect(listRequests(hub, "head")).toBe(heads + 2);
    expect(client.cache.getState(INBOX).stale).toBe(false);
  });

  it("keeps the rows when a page fails and retries exactly that page", async () => {
    const { hub, client } = started();
    noRetries(client);
    hub.addThreads(300);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 100));
    const before = client.cache.getState(ALL);
    hub.fail((r) => r.path === "/threads" && r.query.has("cursor"));
    await client.cache.loadMore(ALL);
    const failed = client.cache.getState(ALL);
    expect(failed.status).toBe("error");
    expect(failed.loadMoreError?.status).toBe(500);
    expect(failed.error).toBe(failed.loadMoreError);
    expect(failed.ids).toBe(before.ids);
    expect(failed.nextCursor).toBe(before.nextCursor);

    await client.cache.loadMore(ALL); // the Retry button
    const ok = client.cache.getState(ALL);
    expect(ok.status).toBe("idle");
    expect(ok.loadMoreError).toBeUndefined();
    expect(ok.ids.slice(0, before.ids.length)).toEqual(before.ids);
    expect(ok.ids.length).toBe(before.ids.length + 50);
    // The retried request used the cursor of the failed one.
    const pages = hub.requests.filter((r) => r.path === "/threads" && /cursor=/.test(r.query ?? ""));
    expect(pages[pages.length - 1]!.query).toBe(pages[pages.length - 2]!.query);
  });

  it("a failed background refresh neither blocks paging nor hides the rows", async () => {
    const { hub, client } = started();
    noRetries(client);
    hub.addThreads(200);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 50));
    const before = client.cache.getState(ALL);
    hub.fail((r) => r.path === "/threads" && !r.query.has("cursor"));
    await client.cache.revalidate(ALL);
    const s = client.cache.getState(ALL);
    expect(s.status).toBe("idle");
    expect(s.refreshError?.status).toBe(500);
    expect(s.ids).toBe(before.ids);
    await client.cache.loadMore(ALL);
    expect(client.cache.getState(ALL).ids.length).toBe(before.ids.length + 50);
    await client.cache.revalidate(ALL);
    expect(client.cache.getState(ALL).refreshError).toBeUndefined();
  });

  it("retries a failed first load and a failed page by itself when the connection is back", async () => {
    const { hub, client } = started();
    noRetries(client);
    hub.addThreads(200);
    (client.sync as unknown as { reconnectMinMs: number }).reconnectMinMs = 10;
    await client.start();
    await until(() => client.sync.connection.get().live);
    cleanups.push(await loadRows(client, ALL, 50));

    hub.offline = true;
    hub.dropSockets();
    const q: ThreadListQuery = { view: "archive" };
    cleanups.push(client.cache.subscribe(q, () => undefined));
    await until(() => client.cache.getState(q).status === "error");
    expect(client.cache.getState(q).error?.isNetwork).toBe(true);
    await client.cache.loadMore(ALL);
    expect(client.cache.getState(ALL).loadMoreError?.isNetwork).toBe(true);

    hub.offline = false; // the socket reconnects and says hello
    await until(() => client.cache.getState(q).loaded, 4000);
    await until(() => client.cache.getState(ALL).ids.length === 100 && client.cache.getState(ALL).status === "idle", 4000);
    expect(client.cache.getState(q).status).toBe("idle");
  });

  it("does not fetch a list twice at start-up (subscribe, bootstrap, hello)", async () => {
    const { hub, client } = started({ latency: [5, 10] });
    cleanups.push(client.cache.subscribe(INBOX, () => undefined));
    await client.start();
    await until(() => client.sync.connection.get().live && client.cache.getState(INBOX).status === "idle");
    await sleep(350);
    expect(listRequests(hub)).toBe(1);
    expect(hub.requests.filter((r) => r.path === "/counts").length).toBe(1);
  });

  it("cancels a search nobody is waiting for any more", async () => {
    const { hub, client } = started({ latency: [40, 40] });
    await client.start();
    const typed = ["i", "in", "inv", "invoice"].map((q) => ({ view: "search" as const, q }));
    for (const q of typed.slice(0, 3)) client.cache.subscribe(q, () => undefined)(); // typed past it at once
    cleanups.push(client.cache.subscribe(typed[3]!, () => undefined));
    await until(() => client.cache.getState(typed[3]!).loaded);
    await sleep(60);
    for (const q of typed.slice(0, 3)) expect(client.cache.getState(q).loaded).toBe(false);
    expect(client.cache.getState(typed[3]!).status).toBe("idle");
    void hub;
  });

  it("loads the next page from the viewport report, and stops after a failure until asked", async () => {
    const { hub, client } = started();
    noRetries(client);
    hub.addThreads(200);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 50));
    client.cache.setViewport(ALL, 0, 10);
    await sleep(20);
    expect(client.cache.getState(ALL).ids.length).toBe(50);
    client.cache.setViewport(ALL, 30, 44);
    await until(() => client.cache.getState(ALL).ids.length === 100);

    hub.fail((r) => r.path === "/threads" && r.query.has("cursor"));
    client.cache.setViewport(ALL, 80, 95);
    await until(() => client.cache.getState(ALL).status === "error");
    const pages = listRequests(hub, "page");
    client.cache.setViewport(ALL, 82, 97);
    client.cache.setViewport(ALL, 84, 99);
    await sleep(30);
    expect(listRequests(hub, "page")).toBe(pages);
    await client.cache.loadMore(ALL);
    expect(client.cache.getState(ALL).ids.length).toBe(150);
  });

  it("restores a long list with a cursor that can load more right away", async () => {
    const { hub, client } = started();
    hub.addThreads(300);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 250));
    const pages = client.cache.exportPages();
    const page = pages.find((p) => p.query.view === "all")!;
    expect(page.ids.length).toBe(100);
    expect(page.nextCursor).not.toBe("__truncated__");
    await client.persistNow();

    const { MailClient } = await import("../src/client");
    const second = new MailClient({ client: "web", transport: hub.transport, socketFactory: hub.socketFactory, persistence: client.persistence, lifecycle: null });
    cleanups.push(() => second.stop());
    expect(await second.restore()).toBe(true);
    const restored = second.cache.getState(ALL);
    expect(restored.ids).toEqual(client.cache.getState(ALL).ids.slice(0, 100));
    await second.cache.loadMore(ALL);
    expect(second.cache.getState(ALL).ids).toEqual(client.cache.getState(ALL).ids.slice(0, 150));
  });
});

describe("thread lists: search and custom splits (D-013), ordering (D-012)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });
  function started() {
    const ctx = setup();
    cleanups.push(() => {
      ctx.client.stop();
      ctx.hub.dispose();
    });
    return ctx;
  }

  it("opening a search result does not run the search again", async () => {
    const { hub, client } = started();
    await client.start();
    await until(() => client.sync.connection.get().live);
    const q: ThreadListQuery = { view: "search", q: "is:unread" };
    cleanups.push(client.cache.subscribe(q, () => undefined));
    await until(() => client.cache.getState(q).loaded);
    const ids = client.cache.getState(q).ids;
    expect(ids.length).toBeGreaterThan(0);
    const searches = () => hub.requests.filter((r) => r.path === "/threads" && /view=search/.test(r.query ?? "")).length;
    const n = searches();

    const tid = ids[0]!;
    await client.loadThread(tid); // detail fetch upserts the thread again
    const h = client.commands.markRead([tid]); // optimistic change, then the command's echo
    await h.done;
    await until(() => client.outbox.pendingCount.get() === 0 && client.store.baseThread(tid)?.unreadCount === 0);
    await sleep(1200); // longer than the "ask the server again" delay
    expect(searches()).toBe(n);
    expect(client.cache.getState(q).ids).toBe(ids);
  });

  it("asks the server again when the change feed reports something a search can't judge", async () => {
    const { hub, client } = started();
    await client.start();
    await until(() => client.sync.connection.get().live);
    const q: ThreadListQuery = { view: "search", q: "canoe" };
    cleanups.push(client.cache.subscribe(q, () => undefined));
    await until(() => client.cache.getState(q).loaded);
    const tid = hub.deliver({ from: { name: "Sam", email: "sam.ellis@gmail.com" }, subject: "canoe trip", text: "Bring the canoe paddles" });
    await until(() => client.cache.getState(q).ids.includes(tid), 3000);
  });

  it("a row keeps its place when only its read / star state changes", async () => {
    const { hub, client } = started();
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    // Make the client's order differ from what its own comparison would produce, as happens
    // when the server sorts by a key the client does not see (a woken snooze).
    const ids = client.cache.getState(INBOX).ids;
    const odd = ids[ids.length - 1]!;
    const entry = (client.cache as unknown as { entries: Map<string, { state: { ids: readonly string[] }; idSet: Set<string> }> }).entries.values().next().value!;
    const reordered = [ids[0]!, odd, ...ids.slice(1, -1)];
    entry.state = { ...entry.state, ids: reordered };
    client.commands.flag([odd], true);
    client.commands.markRead([odd], false);
    expect(client.cache.getState(INBOX).ids).toEqual(reordered);
    void hub;
  });

  it("orders by the server's sort key when summaries carry one", async () => {
    const { compareThreads, sortSignature } = await import("../src/views");
    const base = { subject: "", snippet: "", participants: [], lastFrom: { email: "a@b.c" }, messageCount: 1, unreadCount: 0, mailboxIds: [], folderIds: [], tagIds: [], flagged: false, hasAttachments: false, draftCount: 0, inInbox: true, pinned: false, muted: false, category: "people" as const, isVip: false, screened: false };
    const old = { ...base, id: "a", lastMessageAt: "2026-01-01T00:00:00.000Z", sortKey: "2026-11-08T09:00:00.000Z" };
    const recent = { ...base, id: "b", lastMessageAt: "2026-11-07T00:00:00.000Z" };
    expect([recent, old].sort((x, y) => compareThreads(x, y, "inbox")).map((t) => t.id)).toEqual(["a", "b"]);
    expect([recent, old].sort((x, y) => compareThreads(x, y, "snoozed")).map((t) => t.id)).toEqual(["a", "b"]);
    expect(sortSignature(old)).not.toBe(sortSignature({ ...old, sortKey: "2026-11-09T09:00:00.000Z" }));
    expect(sortSignature(old)).toBe(sortSignature({ ...old, unreadCount: 3, flagged: true }));
  });
});
