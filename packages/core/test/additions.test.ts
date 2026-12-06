import { afterEach, describe, expect, it } from "vitest";
import type { MessageBody, ThreadListQuery } from "@postern/protocol";
import { MailClient } from "../src/client";
import { FakeHub } from "../src/fake";
import { Outbox } from "../src/outbox";
import { EntityStore } from "../src/store";
import type { Transport } from "../src/transport";
import { matchesQuery } from "../src/views";
import { apiFor, loadRows, setup, sleep, until } from "./helpers";

const INBOX: ThreadListQuery = { view: "inbox" };
const checkRequests = (hub: FakeHub) => hub.requests.filter((r) => r.path === "/mailboxes/check").length;
const bodyRequests = (hub: FakeHub) => hub.requests.filter((r) => /^\/messages\/.+\/body$/.test(r.path)).length;

describe("check for new mail now (M-018)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });
  function started(opts: Parameters<typeof setup>[0] = {}, clientOpts: Parameters<typeof setup>[1] = {}) {
    const ctx = setup(opts, clientOpts);
    cleanups.push(() => {
      ctx.client.stop();
      ctx.hub.dispose();
    });
    return ctx;
  }

  it("api.mailboxes.check and mc.checkMail ask for one mailbox or all of them", async () => {
    const { hub, client } = started();
    await client.start();
    expect(await client.api.mailboxes.check()).toEqual({ mailboxIds: [...hub.mailboxes.keys()] });
    expect(await client.checkMail()).toEqual([...hub.mailboxes.keys()]);
    expect(await client.checkMail("mbx_work")).toEqual(["mbx_work"]);
    expect(hub.checks).toEqual([[...hub.mailboxes.keys()], [...hub.mailboxes.keys()], ["mbx_work"]]);
    // A mailbox the server does not know is not a reason to stop asking.
    expect(await client.checkMail("mbx_nope")).toBeNull();
    expect(await client.checkMail()).not.toBeNull();
  });

  it("pull to refresh asks the provider first, and mail that was waiting there shows up", async () => {
    const { hub, client } = started();
    await client.start();
    await until(() => client.sync.connection.get().live);
    cleanups.push(await loadRows(client, INBOX, 1));
    hub.atProvider.push({ mailboxId: "mbx_work", from: { name: "Priya", email: "priya@northwind.studio" }, subject: "Not polled yet", text: "Sitting at the provider" });
    hub.requests.length = 0;

    const r = await client.refresh(INBOX);
    expect(r).toEqual({ ok: true, timedOut: false, checking: [...hub.mailboxes.keys()] });
    const order = hub.requests.map((x) => x.path);
    expect(order[0]).toBe("/mailboxes/check");
    expect(order.indexOf("/mailboxes/check")).toBeLessThan(order.indexOf("/sync/changes"));
    expect(order.indexOf("/mailboxes/check")).toBeLessThan(order.indexOf("/threads"));
    // What the check found arrives through the change feed and lands in the list.
    await until(() => client.cache.getState(INBOX).ids.some((id) => client.store.get("thread", id)?.subject === "Not polled yet"));
  });

  it("a list of one mailbox checks only that mailbox; `check: false` skips it", async () => {
    const { hub, client } = started();
    await client.start();
    const q: ThreadListQuery = { view: "inbox", mailbox: "mbx_personal" };
    cleanups.push(await loadRows(client, q, 1));
    expect((await client.refresh(q)).checking).toEqual(["mbx_personal"]);
    expect(hub.checks).toEqual([["mbx_personal"]]);
    expect((await client.refresh(q, { check: false })).checking).toBeNull();
    expect(checkRequests(hub)).toBe(1);
  });

  it("an older Hub without the call: asked once, then refresh works as before", async () => {
    const { hub, client } = started();
    hub.older = true;
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    const unauthorized: unknown[] = [];
    client.api.events.on("unauthorized", (e) => unauthorized.push(e));
    expect(await client.refresh(INBOX)).toEqual({ ok: true, timedOut: false, checking: null });
    expect(await client.refresh(INBOX)).toEqual({ ok: true, timedOut: false, checking: null });
    expect(await client.checkMail()).toBeNull();
    expect(checkRequests(hub)).toBe(1);
    expect(unauthorized).toEqual([]);
    // Talking to another (newer) server asks again.
    hub.older = false;
    client.retarget({});
    expect(await client.checkMail()).toEqual([...hub.mailboxes.keys()]);
  });

  it("an older Hub is recognised from a 404 for a mailbox it gave us itself", async () => {
    const { hub, client } = started();
    hub.older = true;
    await client.start();
    const q: ThreadListQuery = { view: "inbox", mailbox: "mbx_work" };
    cleanups.push(await loadRows(client, q, 1));
    await client.refresh(q);
    await client.refresh(q);
    expect(checkRequests(hub)).toBe(1);
  });

  it("does not wait for a slow check: the refresh finishes, the check keeps running", async () => {
    const hub = new FakeHub();
    let release!: () => void;
    const parked = new Promise<void>((resolve) => (release = resolve));
    const transport: Transport = async (req) => {
      if (req.url.includes("/mailboxes/check")) await parked;
      return hub.transport(req);
    };
    const client = new MailClient({ client: "web", transport, socketFactory: hub.socketFactory, lifecycle: null });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    const t0 = Date.now();
    const r = await client.refresh(INBOX);
    const took = Date.now() - t0;
    expect(r).toEqual({ ok: true, timedOut: false, checking: null });
    expect(took).toBeGreaterThanOrEqual(250); // it did give the check a moment…
    expect(took).toBeLessThan(900); // …and no more
    expect(hub.checks).toEqual([]);
    release();
    await until(() => hub.checks.length === 1);
  });

  it("without a live socket it looks again shortly after a check, so the new mail is not left for the next poll", async () => {
    const { hub, client } = started();
    hub.blockSockets = true;
    (client.sync as unknown as { pollIntervalMs: number }).pollIntervalMs = 60_000;
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    hub.atProvider.push({ from: { name: "Sam", email: "sam.ellis@gmail.com" }, subject: "Found by the check", text: "hello" });
    await client.refresh(INBOX);
    await until(() => client.cache.getState(INBOX).ids.some((id) => client.store.get("thread", id)?.subject === "Found by the check"), 4000);
  });
});

describe("the newest body rides along with the thread (D-024)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });
  function started(opts: Parameters<typeof setup>[0] = {}, clientOpts: Parameters<typeof setup>[1] = {}) {
    const ctx = setup(opts, clientOpts);
    cleanups.push(() => {
      ctx.client.stop();
      ctx.hub.dispose();
    });
    return ctx;
  }

  it("seeds the body cache from ThreadDetail.newestBody: no body request, getBody and subscribeBody answer at once", async () => {
    const { hub, client } = started({ latency: [15, 15] });
    await client.start();
    const tid = hub.allSummaries()[0]!.id;
    const newest = hub.threadMessages(tid).at(-1)!;
    const pushed: MessageBody[] = [];
    cleanups.push(client.subscribeBody(newest.id, undefined, (b) => pushed.push(b))); // the message card is already mounted
    const before = bodyRequests(hub);

    const detail = await client.loadThread(tid);
    expect(detail.newestBody?.messageId).toBe(newest.id);
    expect(pushed).toHaveLength(1); // told the moment the detail arrived
    expect(client.peekBody(newest.id)).toBe(pushed[0]);
    const t0 = Date.now();
    expect(await client.getBody(newest.id)).toBe(pushed[0]);
    expect(Date.now() - t0).toBeLessThan(10); // from memory: the hub would have taken 15 ms
    await sleep(40);
    expect(bodyRequests(hub)).toBe(before);
    // It equals what the body endpoint returns, and was saved for the next start.
    expect(pushed[0]).toEqual(await client.api.messages.body(newest.id));
    expect(await client.persistence.get(`body:${newest.id}:default`)).toEqual(pushed[0]);

    // Reopening: one request (the detail), nothing asked ahead for the body.
    hub.requests.length = 0;
    await client.loadThread(tid);
    await sleep(40);
    expect(hub.requests.map((r) => r.path)).toEqual([`/threads/${tid}`]);
    expect(pushed).toHaveLength(1); // same content: nobody is told again
  });

  it("replaces a copy saved earlier when the detail brings a different rendering", async () => {
    const { hub, client } = started();
    await client.start();
    const tid = hub.allSummaries()[0]!.id;
    const newest = hub.threadMessages(tid).at(-1)!;
    const first = (await client.loadThread(tid)).newestBody!;
    const pushed: string[] = [];
    cleanups.push(client.subscribeBody(newest.id, undefined, (b) => pushed.push(b.html ?? "")));
    hub.bodies.set(newest.id, { ...hub.bodies.get(newest.id)!, html: "<p>new signed links</p>" });
    await client.loadThread(tid);
    expect(pushed).toEqual(["<p>new signed links</p>"]);
    expect(client.peekBody(newest.id)?.html).not.toBe(first.html);
  });

  it("prefetching a thread needs one request when the body rides along", async () => {
    const { hub, client } = started();
    await client.start();
    const tid = hub.allSummaries()[1]!.id;
    hub.requests.length = 0;
    client.prefetchThread(tid);
    await until(() => client.store.hasThreadDetail(tid));
    await sleep(20);
    expect(client.peekBody(hub.threadMessages(tid).at(-1)!.id)).toBeDefined();
    expect(hub.requests.map((r) => r.path)).toEqual([`/threads/${tid}`]);
  });

  it("an older Hub sends no newestBody: the body is requested as before", async () => {
    const { hub, client } = started();
    hub.older = true;
    await client.start();
    const tid = hub.allSummaries()[0]!.id;
    const newest = hub.threadMessages(tid).at(-1)!;
    const detail = await client.loadThread(tid);
    expect(detail.newestBody).toBeUndefined();
    await until(() => client.peekBody(newest.id) !== undefined);
    expect(bodyRequests(hub)).toBe(1);
  });
});

describe("sortKey and the commands cursor, as the engine sends them (D-012, D-020)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  it("a woken snooze goes where the server puts it and stays there when read and refreshed", async () => {
    let ahead = 0;
    const { hub, client } = setup({ now: () => Date.now() + ahead });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    await until(() => client.sync.connection.get().live);
    cleanups.push(await loadRows(client, INBOX, 1));
    const ids = client.cache.getState(INBOX).ids;
    const pinned = ids.filter((id) => client.store.get("thread", id)?.pinned).length;
    const tid = ids[ids.length - 3]!; // an old conversation, far down
    const lastMessageAt = client.store.get("thread", tid)!.lastMessageAt;

    await client.commands.snooze([tid], new Date(Date.now() + 60_000)).done;
    await until(() => !client.cache.getState(INBOX).ids.includes(tid) && client.outbox.pendingCount.get() === 0);
    ahead = 120_000; // two minutes later the snooze is over
    hub.tick();
    await until(() => client.cache.getState(INBOX).ids.includes(tid));

    const woken = client.store.get("thread", tid)!;
    expect(woken.lastMessageAt).toBe(lastMessageAt);
    expect(woken.sortKey! > lastMessageAt).toBe(true); // ISO strings, compared like the Hub compares them
    expect(client.cache.getState(INBOX).ids.indexOf(tid)).toBe(pinned); // on top, below pinned

    // Reading it does not send it back to its old date position…
    await client.commands.markRead([tid]).done;
    await until(() => client.outbox.pendingCount.get() === 0);
    expect(client.cache.getState(INBOX).ids.indexOf(tid)).toBe(pinned);
    // …and the server agrees after a refresh.
    await client.cache.revalidate(INBOX);
    expect(client.cache.getState(INBOX).ids.indexOf(tid)).toBe(pinned);
    expect(hub.allSummaries().every((t) => typeof t.sortKey === "string" && t.sortKey >= t.lastMessageAt)).toBe(true);
  });

  async function outboxOn(hub: FakeHub) {
    const api = apiFor(hub);
    const store = new EntityStore();
    store.applyBootstrap(await api.sync.bootstrap());
    const pctx = { folders: store.all("folder"), spaces: store.all("space"), now: Date.now() };
    const t = hub.allSummaries().find((x) => matchesQuery(x, INBOX, pctx) === true)!;
    store.upsert("thread", t);
    // A sync that claims success without having fetched anything (an unrelated pull that started earlier).
    const outbox = new Outbox(api, store, { awaitSync: async () => true, settleRetryMs: 15 });
    return { api, store, outbox, t };
  }

  it("keeps the optimistic change until the store has reached CommandBatchResult.cursor", async () => {
    const hub = new FakeHub();
    cleanups.push(() => hub.dispose());
    const { api, store, outbox, t } = await outboxOn(hub);
    const h = outbox.enqueue({ type: "thread.flag", threadIds: [t.id], flagged: !t.flagged });
    expect((await h.done).ok).toBe(true);
    await sleep(60);
    expect(store.cursor).toBeLessThan(hub.seq);
    expect(store.hasOverlay(h.id)).toBe(true); // "synced", says awaitSync — the cursor says otherwise
    expect(outbox.unsyncedCount).toBe(1);

    const page = await api.sync.changes(store.cursor);
    store.applyChanges(page.changes, page.cursor);
    await until(() => !store.hasOverlay(h.id));
    expect(store.baseThread(t.id)?.flagged).toBe(!t.flagged);
    expect(outbox.unsyncedCount).toBe(0);
  });

  it("drops it at once when a change hint already brought the store there", async () => {
    const hub = new FakeHub();
    cleanups.push(() => hub.dispose());
    const { api, store, t } = await outboxOn(hub);
    let syncs = 0;
    // The change feed is faster than the POST's answer: by the time /commands returns, the store has the change.
    const transport: Transport = async (req) => {
      const res = await hub.transport(req);
      if (req.url.endsWith("/commands")) {
        const page = await api.sync.changes(store.cursor);
        store.applyChanges(page.changes, page.cursor);
      }
      return res;
    };
    const { ApiClient } = await import("../src/api");
    const outbox = new Outbox(new ApiClient({ client: "web", transport }), store, {
      awaitSync: async () => {
        syncs++;
        return true;
      },
    });
    const h = outbox.enqueue({ type: "thread.flag", threadIds: [t.id], flagged: !t.flagged });
    await h.done;
    await sleep(10);
    expect(store.hasOverlay(h.id)).toBe(false);
    expect(syncs).toBe(0); // no extra /sync/changes round trip was needed
  });

  it("without a cursor (older engine) the next successful sync decides, as before", async () => {
    const hub = new FakeHub();
    hub.older = true;
    cleanups.push(() => hub.dispose());
    const { store, outbox, t } = await outboxOn(hub);
    const h = outbox.enqueue({ type: "thread.flag", threadIds: [t.id], flagged: !t.flagged });
    await h.done;
    await until(() => !store.hasOverlay(h.id));
  });
});

describe("a cancelled thread load is not reused", () => {
  it("a view that mounts again right after its first mount was cleaned up still gets the thread", async () => {
    const { hub, client } = setup({ latency: [20, 20] });
    try {
      await client.start();
      const tid = hub.allSummaries()[0]!.id;
      // First mount: starts the request, then is cleaned up (React StrictMode, a quick switch back).
      const first = new AbortController();
      const p1 = client.loadThread(tid, first.signal);
      first.abort();
      await expect(p1).rejects.toBeTruthy();
      // Second mount at once, before the cancelled request has settled.
      const second = new AbortController();
      const detail = await client.loadThread(tid, second.signal);
      expect(detail.thread.id).toBe(tid);
    } finally {
      client.stop();
    }
  });
});

describe("a thread answer that is older than the change feed", () => {
  it("does not undo a mark-as-read the feed already brought in (opened from a notification)", async () => {
    const hub = new FakeHub({ start: "signedIn" });
    // GET /threads/{id} reads the thread at once, but its answer is held back until `release()`:
    // a request that left before the command and is answered after the command's change.
    let release: () => void = () => undefined;
    const gate = new Promise<void>((r) => (release = r));
    const transport: Transport = async (req) => {
      const res = await hub.transport(req);
      if (req.method === "GET" && /\/threads\/(?!lookup)[^/?]+(\?|$)/.test(req.url)) await gate;
      return res;
    };
    const client = new MailClient({ client: "web", transport, socketFactory: hub.socketFactory, lifecycle: null });
    try {
      await client.start();
      await until(() => client.sync.connection.get().live);
      const unsub = await loadRows(client, INBOX, 1);
      const tid = client.cache.getState(INBOX).ids.find((id) => (client.store.get("thread", id)?.unreadCount ?? 0) > 0)!;
      expect(tid).toBeTruthy();
      // The conversation opens: its messages are requested, and it is marked read at once.
      let answered = false;
      const load = client.loadThread(tid).then(() => (answered = true));
      await sleep(10);
      const h = client.commands.markRead([tid]);
      await h.done;
      // The command's change came in through the feed; the optimistic overlay is gone.
      await until(() => !client.store.hasOverlay(h.id) && client.store.baseThread(tid)?.unreadCount === 0);
      expect(answered).toBe(false);
      // Only now does the answer from before the command arrive.
      release();
      await load;
      expect(client.store.get("thread", tid)?.unreadCount).toBe(0);
      expect(client.store.threadMessages(tid)?.every((m) => m.seen)).toBe(true);
      unsub();
    } finally {
      client.stop();
      hub.dispose();
    }
  });
});
