import { afterEach, describe, expect, it } from "vitest";
import type { ThreadListQuery } from "@postern/protocol";
import { MailClient } from "../src/client";
import type { FakeHub } from "../src/fake";
import { MemoryPersistence, PERSIST_KEYS, type Persistence } from "../src/persistence";
import { EntityStore } from "../src/store";
import { apiFor, loadRows, noRetries, setup, sleep, until } from "./helpers";

const INBOX: ThreadListQuery = { view: "inbox" };

/** Persistence that records which keys were written and deleted. */
class Recording implements Persistence {
  readonly inner = new MemoryPersistence();
  writes: string[] = [];
  deletes: string[] = [];
  reads: string[] = [];
  get<T>(key: string) {
    this.reads.push(key);
    return this.inner.get<T>(key);
  }
  set(key: string, value: unknown) {
    this.writes.push(key);
    return this.inner.set(key, value);
  }
  delete(key: string) {
    this.deletes.push(key);
    return this.inner.delete(key);
  }
  keys(prefix?: string) {
    return this.inner.keys(prefix);
  }
  clear() {
    return this.inner.clear();
  }
}

function second(hub: FakeHub, persistence: Persistence, opts: Partial<ConstructorParameters<typeof MailClient>[0]> = {}) {
  return new MailClient({ client: "web", transport: hub.transport, socketFactory: hub.socketFactory, persistence, lifecycle: null, ...opts });
}

describe("cold start: restore, render, then connect (D-017)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  async function primed(persistence: Persistence = new MemoryPersistence()) {
    const ctx = setup({}, { persistence });
    cleanups.push(() => {
      ctx.client.stop();
      ctx.hub.dispose();
    });
    await ctx.client.start();
    const off = await loadRows(ctx.client, INBOX, 1);
    await until(() => ctx.client.store.getSingleton("counts") !== null);
    await ctx.client.persistNow();
    off();
    ctx.client.stop();
    return ctx;
  }

  it("boot() hands over cached data before any request has been answered", async () => {
    const { hub, client } = await primed();
    const ids = client.cache.getState(INBOX).ids;
    (hub as unknown as { latency: [number, number] }).latency = [60, 60];
    hub.requests.length = 0;
    const b = second(hub, client.persistence);
    cleanups.push(() => b.stop());

    const boot = await b.boot();
    expect(boot.restored).toBe(true);
    expect(hub.requests.length).toBe(0); // nothing answered yet — and we can already paint:
    expect(b.cache.getState(INBOX).ids).toEqual(ids);
    expect(b.cache.getState(INBOX).loaded).toBe(true);
    expect(b.store.get("thread", ids[0]!)?.subject).toBe(client.store.get("thread", ids[0]!)?.subject);
    expect(b.store.getSingleton("user")?.email).toBe("jordan@ellis.family");
    expect(b.store.list("mailbox")).toHaveLength(3);
    expect(b.store.getSingleton("counts")).toEqual(client.store.getSingleton("counts"));

    const info = await boot.info;
    expect(info?.name).toBe("Ellis Family Mail");
    await until(() => b.sync.connection.get().live);
    // start() does not ask for /info again.
    expect(hub.requests.filter((r) => r.path === "/info").length).toBe(1);
  });

  it("a resumed session reads the settings again: a changed default is not a change", async () => {
    const { hub, client } = await primed();
    client.store.setSingleton("settings", { ...client.store.getSingleton("settings"), warnExternalRecipients: true });
    await client.persistNow();
    hub.requests.length = 0;
    const b = second(hub, client.persistence);
    cleanups.push(() => b.stop());
    await b.boot();
    await until(() => b.store.getSingleton("settings").warnExternalRecipients !== true);
    expect(hub.requests.filter((r) => r.path === "/settings").length).toBe(1);
  });

  it("boot() works with the server down: cached data now, `info` null, status offline", async () => {
    const { hub, client } = await primed();
    hub.offline = true;
    const b = second(hub, client.persistence);
    cleanups.push(() => b.stop());
    noRetries(b);
    const t0 = Date.now();
    const boot = await b.boot();
    expect(Date.now() - t0).toBeLessThan(200);
    expect(boot.restored).toBe(true);
    cleanups.push(b.cache.subscribe(INBOX, () => undefined)); // the list screen shows the cached rows
    expect(b.cache.getState(INBOX).ids.length).toBeGreaterThan(10);
    expect(await boot.info).toBeNull();
    await until(() => b.sync.connection.get().status === "offline");
    expect(b.sync.connection.get().offlineReason).toBe("unreachable");
    // Back online: it connects by itself and refreshes the list.
    (b.sync as unknown as { reconnectMinMs: number }).reconnectMinMs = 10;
    hub.offline = false;
    b.sync.reconnectNow();
    await until(() => b.sync.connection.get().live && b.cache.getState(INBOX).stale === false, 4000);
  });

  it("boot() without a cache restores nothing and leaves starting to the app", async () => {
    const { hub, client } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    const boot = await client.boot();
    expect(boot.restored).toBe(false);
    expect((await boot.info)?.setupRequired).toBe(false);
    expect(client.sync.isRunning).toBe(false);
  });

  it("a deferred client paints from cache and waits with every request until retarget()", async () => {
    const { hub, client } = await primed();
    hub.requests.length = 0;
    const b = second(hub, client.persistence, { deferred: true, baseUrl: "" });
    cleanups.push(() => b.stop());
    expect(await b.restore()).toBe(true);
    cleanups.push(b.cache.subscribe(INBOX, () => undefined)); // the list screen mounts and asks for a refresh
    void b.start(); // the app may call it right away
    b.prefetchThread(b.cache.getState(INBOX).ids[0]);
    await sleep(40);
    expect(b.cache.getState(INBOX).ids.length).toBeGreaterThan(10);
    expect(hub.requests.length).toBe(0);
    expect(b.sync.isRunning).toBe(false);

    // The in-app engine is up.
    b.retarget({ baseUrl: "http://127.0.0.1:43210", token: "local-token" });
    expect(b.api.baseURL).toBe("http://127.0.0.1:43210");
    await until(() => b.sync.connection.get().live && b.cache.getState(INBOX).stale === false);
    expect(hub.requests.some((r) => r.path === "/threads")).toBe(true);
  });

  it("retarget() swaps the connection and keeps the store, the lists and their identities (D-033)", async () => {
    const { hub, client } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    await until(() => client.sync.connection.get().live);
    const state = client.cache.getState(INBOX);
    const first = client.store.get("thread", state.ids[0]!);
    client.retarget({ baseUrl: "http://127.0.0.1:50001", token: "next-token" });
    expect(client.api.token).toBe("next-token");
    await until(() => client.sync.connection.get().live && hub.connectedSockets() === 1);
    expect(client.cache.getState(INBOX).ids).toBe(state.ids);
    expect(client.store.get("thread", state.ids[0]!)).toBe(first);
  });

  it("shows pending actions from the last session before it connects", async () => {
    const persistence = new MemoryPersistence();
    const { hub, client } = await primed(persistence);
    const tid = client.cache.getState(INBOX).ids[3]!;
    hub.offline = true;
    client.commands.archive([tid]); // queued while offline, then the app is closed
    await sleep(20);
    const b = second(hub, persistence, { deferred: true });
    cleanups.push(() => b.stop());
    await b.restore();
    expect(b.cache.getState(INBOX).ids).not.toContain(tid);
    expect(b.outbox.pendingCount.get()).toBe(1);
    expect(hub.requests.filter((r) => r.path === "/commands").length).toBe(0);
  });
});

describe("pull to refresh and sign-out", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  it("refresh() pulls and refreshes a list, but never keeps a spinner past its cap (M-018)", async () => {
    const { hub, client } = setup({ latency: [40, 40] });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    const heads = hub.requests.filter((r) => r.path === "/threads").length;
    expect(await client.refresh(INBOX)).toMatchObject({ ok: true, timedOut: false });
    expect(hub.requests.filter((r) => r.path === "/threads").length).toBe(heads + 1);
    const t0 = Date.now();
    expect(await client.refresh(INBOX, { capMs: 10 })).toMatchObject({ ok: false, timedOut: true });
    expect(Date.now() - t0).toBeLessThan(35);
    await until(() => client.cache.getState(INBOX).status === "idle"); // the work still finishes
  });

  it("wipe() empties the store, the lists, the bodies and everything saved", async () => {
    const persistence = new MemoryPersistence();
    const { hub, client } = setup({}, { persistence });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    const tid = client.cache.getState(INBOX).ids[0]!;
    const detail = await client.loadThread(tid);
    await client.getBody(detail.messages[0]!.id);
    await client.persistNow();
    expect((await persistence.keys()).length).toBeGreaterThan(10);
    await client.wipe();
    expect(await persistence.keys()).toEqual([]);
    expect(client.store.getSingleton("user")).toBeNull();
    expect(client.store.size("thread")).toBe(0);
    expect(client.cache.getState(INBOX).ids).toEqual([]);
    expect(client.cache.getState(INBOX).loaded).toBe(false);
    expect(client.peekBody(detail.messages[0]!.id)).toBeUndefined();
    await sleep(30);
    expect(await persistence.keys()).toEqual([]); // nothing is written back after the wipe
    expect(await second(hub, persistence).restore()).toBe(false);
  });
});

describe("persistence in parts (D-022, D-030, D-039, M-055)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  it("rewrites only the parts a change touched, and nothing when nothing changed", async () => {
    const rec = new Recording();
    const { hub, client } = setup({}, { persistence: rec });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    await until(() => client.sync.connection.get().live && client.store.getSingleton("counts") !== null);
    await client.loadThread(client.cache.getState(INBOX).ids[0]!);
    await sleep(450);
    await client.persistNow();
    expect(rec.writes).toContain("store:c:draft");
    expect(rec.writes).toContain("store:c:contact");
    expect(rec.writes).toContain("store:c:mark");
    expect(rec.writes).toContain(PERSIST_KEYS.snapshot);
    const manifest = await rec.inner.get<{ version: number; userId: string }>(PERSIST_KEYS.snapshot);
    expect(manifest?.version).toBe(2);
    expect(manifest?.userId).toBe(client.store.getSingleton("user")!.id); // apps peek at this

    rec.writes = [];
    await client.persistNow();
    expect(rec.writes).toEqual([]);

    // One new mail: a thread bucket or two, the list, a few counters — not drafts, contacts, marks, senders…
    const tid = hub.deliver({ mailboxId: "mbx_work", from: { name: "Priya", email: "priya@northwind.studio" }, subject: "One more", text: "hello" });
    await until(() => client.cache.getState(INBOX).ids.includes(tid));
    await sleep(450);
    rec.writes = [];
    await client.persistNow();
    const buckets = rec.writes.filter((k) => k.startsWith(PERSIST_KEYS.threadsPrefix));
    expect(buckets.length).toBeGreaterThanOrEqual(1);
    expect(buckets.length).toBeLessThanOrEqual(2);
    for (const k of rec.writes) {
      expect(k === PERSIST_KEYS.snapshot || k === PERSIST_KEYS.pages || k === "store:c:folder" || k === "store:c:mailbox" || k.startsWith(PERSIST_KEYS.threadsPrefix)).toBe(true);
    }
    expect(rec.writes.filter((k) => k.startsWith(PERSIST_KEYS.detailPrefix))).toEqual([]);
  });

  it("restores lists, threads and opened conversations from the parts, and saves nothing right after", async () => {
    const rec = new Recording();
    const { hub, client } = setup({}, { persistence: rec });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    const opened = client.cache.getState(INBOX).ids[2]!;
    await client.loadThread(opened);
    await client.persistNow();
    client.stop();

    hub.offline = true;
    const b = second(hub, rec);
    cleanups.push(() => b.stop());
    expect(await b.restore()).toBe(true);
    void b.start();
    await until(() => b.store.hasThreadDetail(opened));
    expect(b.store.threadMessages(opened)!.map((m) => m.id)).toEqual(client.store.threadMessages(opened)!.map((m) => m.id));
    expect(b.store.get("thread", opened)).toEqual(client.store.get("thread", opened));
    rec.writes = [];
    await b.persistNow();
    expect(rec.writes.filter((k) => k.startsWith("store:c:") || k.startsWith("store:t:") || k.startsWith("store:d:"))).toEqual([]);
  });

  it("still reads a cache saved as one value by an earlier version, then rewrites it in parts", async () => {
    const { hub, client } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    const persistence = new MemoryPersistence();
    await persistence.set(PERSIST_KEYS.snapshot, client.store.snapshot({ threadIds: client.cache.referencedThreadIds() }));
    await persistence.set(PERSIST_KEYS.pages, client.cache.exportPages());

    const b = second(hub, persistence);
    cleanups.push(() => b.stop());
    expect(await b.restore()).toBe(true);
    expect(b.cache.getState(INBOX).ids).toEqual(client.cache.getState(INBOX).ids.slice(0, 100));
    await b.persistNow();
    expect((await persistence.get<{ version: number }>(PERSIST_KEYS.snapshot))?.version).toBe(2);
    expect((await persistence.keys(PERSIST_KEYS.threadsPrefix)).length).toBeGreaterThan(0);
    const c = second(hub, persistence);
    expect(await c.restore()).toBe(true);
    expect(c.cache.getState(INBOX).ids).toEqual(b.cache.getState(INBOX).ids);
  });

  it("the old single-value snapshot API still round-trips", () => {
    const a = new EntityStore();
    a.setSingleton("user", { id: "u1", email: "a@b.c", name: "A", role: "admin", totpEnabled: false, passkeyCount: 0, createdAt: "" });
    a.upsert("tag", { id: "g", name: "G", color: "#000", sortOrder: 0 });
    const b = new EntityStore();
    b.restore(JSON.parse(JSON.stringify(a.snapshot())));
    expect(b.get("tag", "g")?.name).toBe("G");
    expect(b.getSingleton("user")?.id).toBe("u1");
  });
});

describe("threads and bodies: cache first, one request, prefetch (D-023, D-024, W-011, M-023, W-057)", () => {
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
  const bodyRequests = (hub: FakeHub) => hub.requests.filter((r) => /^\/messages\/.+\/body$/.test(r.path)).length;
  const detailRequests = (hub: FakeHub, id: string) => hub.requests.filter((r) => r.path === `/threads/${id}`).length;

  it("serves a body saved on the device first — offline too — and reports a newer copy", async () => {
    const persistence = new MemoryPersistence();
    const { hub, client } = started({}, { persistence });
    await client.start();
    const tid = hub.allSummaries()[0]!.id;
    const detail = await client.loadThread(tid);
    const mid = detail.messages[detail.messages.length - 1]!.id;
    const body = await client.getBody(mid);
    await sleep(10);
    client.stop();

    // Next session, server unreachable: the saved copy answers.
    hub.offline = true;
    const b = second(hub, persistence);
    cleanups.push(() => b.stop());
    noRetries(b);
    await b.restore();
    expect(await b.getBody(mid)).toEqual(body);
    expect(b.peekBody(mid)).toEqual(body);

    // Next session, online, and the server's rendering changed meanwhile (new signed links).
    hub.offline = false;
    (hub as unknown as { latency: [number, number] }).latency = [30, 30];
    hub.bodies.set(mid, { ...hub.bodies.get(mid)!, html: "<p>fresh rendering</p>" });
    const c = second(hub, persistence);
    cleanups.push(() => c.stop());
    await c.restore();
    const updates: string[] = [];
    cleanups.push(c.subscribeBody(mid, undefined, (next) => updates.push(next.html ?? "")));
    const n = bodyRequests(hub);
    const shown = await c.getBody(mid);
    expect(shown).toEqual(body); // instantly, from disk
    expect(bodyRequests(hub)).toBe(n); // the refresh is still on its way
    await until(() => updates.length === 1);
    expect(updates[0]).toBe("<p>fresh rendering</p>");
    expect(c.peekBody(mid)?.html).toBe("<p>fresh rendering</p>");
    await c.getBody(mid);
    expect(bodyRequests(hub)).toBe(n + 1); // refreshed once per session, not on every open
  });

  it("without a saved copy a network failure is still an error", async () => {
    const { hub, client } = started();
    await client.start();
    noRetries(client);
    const mid = [...hub.messages.keys()][0]!;
    hub.offline = true;
    await expect(client.getBody(mid)).rejects.toMatchObject({ code: "network" });
  });

  it("counts bodies left by earlier sessions against the limit and prunes them", async () => {
    const persistence = new MemoryPersistence();
    const { hub, client } = started({}, { persistence, offlineBodies: 3 });
    await client.start();
    const mids = [...hub.messages.keys()].slice(0, 6);
    for (const id of mids.slice(0, 4)) await client.getBody(id);
    await client.persistNow();
    await sleep(10);
    expect((await persistence.keys(PERSIST_KEYS.bodyPrefix)).length).toBe(3);
    client.stop();

    const b = second(hub, persistence, { offlineBodies: 3 });
    cleanups.push(() => b.stop());
    await b.restore();
    await b.getBody(mids[4]!);
    await b.getBody(mids[5]!);
    await sleep(20);
    const keys = await persistence.keys(PERSIST_KEYS.bodyPrefix);
    expect(keys.length).toBe(3);
    // What this session used stays; older leftovers made room.
    expect(keys).toContain(`${PERSIST_KEYS.bodyPrefix}${mids[5]}:default`);
    expect(keys).toContain(`${PERSIST_KEYS.bodyPrefix}${mids[4]}:default`);
  });

  it("shares one request between callers and survives one of them giving up", async () => {
    const { hub, client } = started({ latency: [20, 20] });
    await client.start();
    const tid = hub.allSummaries()[0]!.id;
    const gone = new AbortController();
    const a = client.loadThread(tid, gone.signal);
    const b = client.loadThread(tid);
    gone.abort();
    await expect(a).rejects.toMatchObject({ code: "aborted" });
    const detail = await b;
    expect(detailRequests(hub, tid)).toBe(1);
    const mid = detail.messages[detail.messages.length - 1]!.id;

    // The newest body was requested with the answer, before any view asked for it.
    await until(() => client.peekBody(mid) !== undefined);
    const n = bodyRequests(hub);
    const [x, y] = await Promise.all([client.getBody(mid), client.getBody(mid)]);
    expect(x).toBe(y);
    expect(bodyRequests(hub)).toBe(n);

    // Two views asking for an uncached body: one request; it is canceled only when both left.
    const other = [...hub.messages.keys()].find((id) => id !== mid && !client.peekBody(id))!;
    const c1 = new AbortController();
    const c2 = new AbortController();
    const p1 = client.getBody(other, undefined, c1.signal);
    const p2 = client.getBody(other, undefined, c2.signal);
    c1.abort();
    await expect(p1).rejects.toMatchObject({ code: "aborted" });
    expect((await p2).messageId).toBe(other);
    expect(bodyRequests(hub)).toBe(n + 1);
  });

  it("with the messages cached, reopening a thread asks for detail and newest body side by side (older Hub)", async () => {
    const { hub, client } = started({ latency: [20, 20] });
    hub.older = true; // a Hub that does not put the newest body into the thread detail
    await client.start();
    const tid = hub.allSummaries()[0]!.id;
    const detail = await client.loadThread(tid);
    const mid = detail.messages[detail.messages.length - 1]!.id;
    await until(() => client.peekBody(mid) !== undefined);
    // Forget the body only (as after a restart without a saved copy).
    (client as unknown as { bodyMem: Map<string, unknown> }).bodyMem.clear();
    (client as unknown as { bodyOrder: string[] }).bodyOrder = [];
    hub.requests.length = 0;
    const p = client.loadThread(tid);
    await sleep(5);
    await p;
    const order = hub.requests.map((r) => r.path);
    expect(order).toContain(`/messages/${mid}/body`);
    // Both went out before either came back (20 ms latency): the body did not wait for the detail.
    expect(order.indexOf(`/messages/${mid}/body`)).toBeLessThanOrEqual(1);
  });

  it("prefetches a thread and its newest body once, quietly", async () => {
    const { hub, client } = started();
    await client.start();
    const [a, b] = hub.allSummaries().map((t) => t.id);
    client.prefetchThread(a);
    client.prefetchThread(a);
    client.prefetchThread(undefined);
    await until(() => client.store.hasThreadDetail(a!));
    const last = client.store.threadMessages(a!)!.at(-1)!;
    await until(() => client.peekBody(last.id) !== undefined);
    client.prefetchThread(a);
    await sleep(20);
    expect(detailRequests(hub, a!)).toBe(1);
    // Opening it now needs no wait for the messages.
    expect(client.store.threadMessages(a!)!.length).toBeGreaterThan(0);

    hub.offline = true;
    noRetries(client);
    client.prefetchThread(b); // fails silently
    await sleep(30);
    expect(client.store.hasThreadDetail(b!)).toBe(false);
  });

  it("re-renders bodies of a sender once their images are allowed", async () => {
    const { hub, client } = started();
    (hub as unknown as { settings: { remoteImages: string } }).settings.remoteImages = "known";
    await client.start();
    await until(() => client.sync.connection.get().live);
    const mid = [...hub.messages.keys()].find((id) => (hub.bodies.get(id)?.remoteImages ?? 0) > 0)!;
    const m = hub.messages.get(mid)!;
    await client.loadThread(m.threadId);
    const blocked = await client.getBody(mid);
    expect(blocked.remoteContent).toBe("blocked");
    const updates: string[] = [];
    cleanups.push(client.subscribeBody(mid, undefined, (next) => updates.push(next.remoteContent)));
    const h = client.commands.allowImages(m.from.email);
    await h.done;
    await until(() => updates.length === 1);
    expect(updates).toEqual(["loaded"]);
    expect(client.peekBody(mid)?.remoteContent).toBe("loaded");
  });

  it("follows a change of 'Pictures in messages' made on another device, for bodies already cached", async () => {
    const persistence = new MemoryPersistence();
    const { hub, client } = started({}, { persistence });
    (hub as unknown as { settings: { remoteImages: string } }).settings.remoteImages = "known";
    await client.start();
    await until(() => client.sync.connection.get().live);
    const [shown, cached] = [...hub.messages.keys()].filter((id) => (hub.bodies.get(id)?.remoteImages ?? 0) > 0);
    expect(cached).toBeDefined();
    expect((await client.getBody(shown!)).remoteContent).toBe("blocked");
    expect((await client.getBody(cached!)).remoteContent).toBe("blocked");
    await client.persistNow();
    const updates: string[] = [];
    cleanups.push(client.subscribeBody(shown!, undefined, (next) => updates.push(next.remoteContent)));
    const before = bodyRequests(hub);

    // The web app sets "Always load"; the change reaches this client through the feed.
    await apiFor(hub).settings.update({ account: { remoteImages: "allow" } });
    await until(() => client.store.getSingleton("settings").remoteImages === "allow");

    // The message on screen is rendered again; the one that is not is asked for anew when opened.
    await until(() => updates.length === 1);
    expect(updates).toEqual(["loaded"]);
    expect(client.peekBody(cached!)).toBeUndefined();
    expect((await client.getBody(cached!)).remoteContent).toBe("loaded");
    expect(bodyRequests(hub)).toBe(before + 2);
    // The copy saved on the device went too: a restart does not show the old rendering.
    expect(await persistence.get(PERSIST_KEYS.bodyPrefix + `${cached!}:default`)).toMatchObject({ remoteContent: "loaded" });
  });

  it("follows 'Pictures in messages' changed on this device, once the server has it", async () => {
    const { hub, client } = started();
    (hub as unknown as { settings: { remoteImages: string } }).settings.remoteImages = "known";
    await client.start();
    await until(() => client.sync.connection.get().live);
    const mid = [...hub.messages.keys()].find((id) => (hub.bodies.get(id)?.remoteImages ?? 0) > 0)!;
    expect((await client.getBody(mid)).remoteContent).toBe("blocked");
    const updates: string[] = [];
    cleanups.push(client.subscribeBody(mid, undefined, (next) => updates.push(next.remoteContent)));

    // What the settings screens do: show the new value at once, then save it.
    client.store.setSingleton("settings", { ...client.store.getSingleton("settings"), remoteImages: "allow" });
    await sleep(20); // the body asked for right away still got the old rendering
    await client.api.settings.update({ account: { remoteImages: "allow" } });
    await until(() => updates.includes("loaded"));
    expect(client.peekBody(mid)?.remoteContent).toBe("loaded");
  });

  it("keeps the bodies saved on the device when a restart only restores the setting", async () => {
    const persistence = new MemoryPersistence();
    const { hub, client } = started({}, { persistence });
    (hub as unknown as { settings: { remoteImages: string } }).settings.remoteImages = "allow";
    await client.start();
    const mid = [...hub.messages.keys()].find((id) => (hub.bodies.get(id)?.remoteImages ?? 0) > 0)!;
    expect((await client.getBody(mid)).remoteContent).toBe("loaded");
    await client.persistNow();
    client.stop();

    hub.offline = true;
    const b = second(hub, persistence);
    cleanups.push(() => b.stop());
    noRetries(b);
    await b.restore();
    expect(b.store.getSingleton("settings").remoteImages).toBe("allow");
    expect((await b.getBody(mid)).remoteContent).toBe("loaded");
  });
});
