import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiClient, ApiError, userMessage } from "../src/api";
import { EntityStore } from "../src/store";
import { SyncEngine, type Lifecycle } from "../src/sync";
import type { SocketLike, Transport, TransportRequest, TransportResponse } from "../src/transport";
import { fetchTransport } from "../src/transport";
import { noRetries, setup, sleep, until } from "./helpers";

function jsonResponse(status: number, body: unknown): TransportResponse {
  return {
    status,
    headers: { get: (n) => (n.toLowerCase() === "content-type" ? "application/json" : null) },
    json: async () => body,
    text: async () => JSON.stringify(body),
    blob: async () => new Blob([JSON.stringify(body)]),
  };
}

describe("connection state (M-038, D-028)", () => {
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

  it("'offline' ends with the first answer from the server, whoever asked", async () => {
    const { hub, client } = started();
    noRetries(client);
    (client.sync as unknown as { reconnectMinMs: number }).reconnectMinMs = 5000; // the socket stays away for now
    await client.start();
    await until(() => client.sync.connection.get().live);
    expect(client.sync.connection.get().status).toBe("online");

    hub.offline = true;
    hub.dropSockets();
    await until(() => !client.sync.connection.get().live);
    await client.sync.pull();
    expect(client.sync.connection.get().status).toBe("offline");
    expect(client.sync.connection.get().offlineReason).toBe("unreachable");

    // The server is back; the UI opens a thread. No WebSocket hello has arrived yet.
    hub.offline = false;
    await client.api.threads.get(hub.allSummaries()[0]!.id);
    expect(client.sync.connection.get().status).not.toBe("offline");
    expect(client.sync.connection.get().offlineReason).toBeUndefined();
    await until(() => client.sync.connection.get().live, 3000); // it also reconnected right away
    expect(client.sync.connection.get().status).toBe("online");
  });

  it("says why it is offline: the device has no network", async () => {
    let online = true;
    const cbs: Record<string, Array<() => void>> = { online: [], offline: [], foreground: [] };
    const lifecycle: Lifecycle = {
      onOnline: (cb) => (cbs.online!.push(cb), () => undefined),
      onOffline: (cb) => (cbs.offline!.push(cb), () => undefined),
      onForeground: (cb) => (cbs.foreground!.push(cb), () => undefined),
      isOnline: () => online,
    };
    const { hub, client } = setup({}, { lifecycle });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    await until(() => client.sync.connection.get().live);
    online = false;
    cbs.offline!.forEach((cb) => cb());
    expect(client.sync.connection.get()).toMatchObject({ status: "offline", offlineReason: "device", live: false });
    online = true;
    cbs.online!.forEach((cb) => cb());
    expect(client.sync.connection.get().status).not.toBe("offline");
    await until(() => client.sync.connection.get().status === "online");
  });

  it("without a WebSocket it polls for changes and still counts as online", async () => {
    const { hub, client, store } = started();
    hub.blockSockets = true;
    (client.sync as unknown as { pollIntervalMs: number }).pollIntervalMs = 40;
    (client.sync as unknown as { reconnectMinMs: number }).reconnectMinMs = 10_000;
    await client.start();
    expect(client.sync.connection.get().live).toBe(false);
    expect(client.sync.connection.get().status).toBe("online");
    const tid = hub.deliver({ from: { name: "Priya", email: "priya@northwind.studio" }, subject: "Polled", text: "No push here" });
    await until(() => store.get("thread", tid) !== undefined, 1500);
    expect(client.sync.connection.get().live).toBe(false);
  });
});

/** A scriptable fake WebSocket. */
class ScriptSocket implements SocketLike {
  static all: ScriptSocket[] = [];
  readyState = 0;
  sent: string[] = [];
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: unknown }) => void) | null = null;
  onclose: ((ev: { code?: number }) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  constructor(public url: string) {
    ScriptSocket.all.push(this);
  }
  open() {
    this.readyState = 1;
    this.onopen?.({});
  }
  receive(msg: unknown) {
    this.onmessage?.({ data: JSON.stringify(msg) });
  }
  send(d: string) {
    this.sent.push(d);
  }
  close(code = 1006) {
    this.readyState = 3;
    this.onclose?.({ code });
  }
}

describe("dead sockets are noticed quickly (D-028)", () => {
  afterEach(() => {
    vi.useRealTimers();
    ScriptSocket.all = [];
  });

  function scripted() {
    const foreground: Array<() => void> = [];
    const lifecycle: Lifecycle = { onOnline: () => () => undefined, onOffline: () => () => undefined, onForeground: (cb) => (foreground.push(cb), () => undefined), isOnline: () => true };
    const paths: string[] = [];
    const transport: Transport = async (req) => {
      const url = new URL(req.url, "http://h");
      paths.push(url.pathname);
      if (url.pathname.endsWith("/sync/changes")) return jsonResponse(200, { cursor: Number(url.searchParams.get("cursor")), changes: [], hasMore: false });
      if (url.pathname.endsWith("/counts")) return jsonResponse(200, { views: {}, splits: {}, mailboxes: {}, tags: {} });
      return jsonResponse(404, { error: { code: "not_found", message: "nope" } });
    };
    const api = new ApiClient({ baseUrl: "https://hub.test", client: "ios", auth: { kind: "bearer", token: "t" }, transport });
    const store = new EntityStore();
    store.setSingleton("user", { id: "u1", email: "a@b.c", name: "A", role: "admin", totpEnabled: false, passkeyCount: 0, createdAt: "" });
    store.setSingleton("cursor", 10);
    const engine = new SyncEngine({ api, store, lifecycle, socketFactory: (u) => new ScriptSocket(u) });
    return { engine, foreground, paths };
  }

  it("pings at once when the app returns to the foreground and reconnects when no pong comes", async () => {
    vi.useFakeTimers();
    const { engine, foreground } = scripted();
    await engine.start();
    const ws = ScriptSocket.all[0]!;
    ws.open();
    ws.receive({ type: "hello", cursor: 10, serverTime: "", deviceId: "d1" });
    expect(engine.connection.get().live).toBe(true);
    const pings = () => ws.sent.filter((s) => JSON.parse(s).type === "ping").length;
    expect(pings()).toBe(0);

    foreground.forEach((cb) => cb()); // woke up after sleep: the socket looks open but is dead
    expect(pings()).toBe(1);
    await vi.advanceTimersByTimeAsync(9_999);
    expect(ScriptSocket.all).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(2);
    expect(ScriptSocket.all).toHaveLength(2);
    expect(engine.connection.get().live).toBe(false);
    engine.stop();
  });

  it("keeps the socket when the pong arrives, and notices a silent death within one ping", async () => {
    vi.useFakeTimers();
    const { engine, foreground } = scripted();
    await engine.start();
    const ws = ScriptSocket.all[0]!;
    ws.open();
    ws.receive({ type: "hello", cursor: 10, serverTime: "", deviceId: "d1" });
    foreground.forEach((cb) => cb());
    ws.receive({ type: "pong" });
    await vi.advanceTimersByTimeAsync(15_000);
    expect(ScriptSocket.all).toHaveLength(1);
    // The regular ping at 30 s gets no answer: dead 10 s later, not after two more intervals.
    await vi.advanceTimersByTimeAsync(15_000 + 10_001);
    expect(ScriptSocket.all).toHaveLength(2);
    engine.stop();
  });

  it("doesn't reload anything by itself while the data is locked, and loads again once unlocked", async () => {
    vi.useFakeTimers();
    const { engine, foreground, paths } = scripted();
    let locked = 0;
    engine.events.on("locked", () => locked++);
    await engine.start();
    const ws = ScriptSocket.all[0]!;
    ws.open();
    ws.receive({ type: "hello", cursor: 10, serverTime: "", deviceId: "d1", locked: true });
    expect(engine.locked).toBe(true);
    expect(locked).toBe(1);
    const before = paths.length;
    // Focus changes (clicking in and out of the unlock dialog) and the poll stay quiet.
    for (let i = 0; i < 5; i++) foreground.forEach((cb) => cb());
    ws.receive({ type: "pong" });
    await vi.advanceTimersByTimeAsync(5_000);
    expect(paths.slice(before).filter((p) => !p.endsWith("/info"))).toEqual([]);
    ws.receive({ type: "account.unlocked" });
    expect(engine.locked).toBe(false);
    await vi.advanceTimersByTimeAsync(10);
    expect(paths.slice(before).some((p) => p.endsWith("/sync/changes"))).toBe(true);
    engine.stop();
  });

  it("stops polling when stopped", async () => {
    vi.useFakeTimers();
    const { engine, paths } = scripted();
    await engine.start();
    await vi.advanceTimersByTimeAsync(46_000);
    const pulls = paths.filter((p) => p.endsWith("/sync/changes")).length;
    expect(pulls).toBeGreaterThanOrEqual(2); // the first sync, then a poll (no socket ever said hello)
    engine.stop();
    await vi.advanceTimersByTimeAsync(200_000);
    expect(paths.filter((p) => p.endsWith("/sync/changes")).length).toBe(pulls);
  });
});

describe("optimistic changes survive a failed confirming sync (D-020)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  it("an archived thread stays archived until the change log entry has been fetched", async () => {
    const { hub, client } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    noRetries(client);
    (client.outbox as unknown as { settleRetryMs: number }).settleRetryMs = 60;
    await client.start();
    const q = { view: "inbox" as const };
    cleanups.push(client.cache.subscribe(q, () => undefined));
    await until(() => client.cache.getState(q).loaded && client.sync.connection.get().live);
    const tid = client.cache.getState(q).ids[2]!;

    // The Hub accepts the command, then the connection drops before the changes can be pulled.
    hub.dropSockets();
    (client.sync as unknown as { reconnectMinMs: number }).reconnectMinMs = 10_000;
    hub.fail((r) => r.path === "/sync/changes", { times: 2, status: 503, code: "internal" });
    const h = client.commands.archive([tid]);
    expect((await h.done).ok).toBe(true);
    await sleep(30);
    expect(client.store.baseThread(tid)?.inInbox).toBe(true); // the server's change has not arrived
    expect(client.store.get("thread", tid)?.inInbox).toBe(false); // …but the user still sees it archived
    expect(client.cache.getState(q).ids).not.toContain(tid);
    expect(client.outbox.unsyncedCount).toBe(1);

    await until(() => client.outbox.unsyncedCount === 0, 3000);
    expect(client.store.baseThread(tid)?.inInbox).toBe(false);
    expect(client.store.hasOverlay(h.id)).toBe(false);
    expect(client.cache.getState(q).ids).not.toContain(tid);
  });

  it("applies sender decisions to the contact at once and takes them back when rejected (M-028)", async () => {
    const { hub, client } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    const contact = [...hub.contacts.values()].find((c) => !c.blocked)!;
    client.store.upsert("contact", contact);
    hub.failCommands = { code: "provider_error", status: 200, count: 1, perCommand: true };
    const h = client.commands.block(contact.emails[0]!);
    expect(client.store.get("contact", contact.id)?.blocked).toBe(true);
    expect(h.canUndo).toBe(true);
    expect((await h.done).ok).toBe(false);
    expect(client.store.get("contact", contact.id)?.blocked).toBe(false);

    const ok = client.commands.block(contact.emails[0]!);
    expect((await ok.done).ok).toBe(true);
    await until(() => client.outbox.pendingCount.get() === 0);
    expect(client.store.get("contact", contact.id)?.blocked).toBe(true);
  });
});

describe("ApiClient additions", () => {
  it("passes keepalive through to fetch for a last draft save (pagehide)", async () => {
    const calls: Array<{ url: string; init: RequestInit }> = [];
    const fakeFetch = (async (url: string, init: RequestInit) => {
      calls.push({ url, init });
      return new Response(JSON.stringify({ id: "drf_1" }), { status: 200, headers: { "content-type": "application/json" } });
    }) as unknown as typeof fetch;
    const api = new ApiClient({ baseUrl: "https://hub.test", client: "web", transport: fetchTransport(fakeFetch) });
    await api.drafts.update("drf_1", { draft: { subject: "x" } } as never, { keepalive: true });
    await api.drafts.create({ subject: "y" } as never, { keepalive: true });
    await api.drafts.update("drf_1", { draft: { subject: "z" } } as never);
    expect(calls.map((c) => [c.init.method, c.init.keepalive])).toEqual([
      ["PUT", true],
      ["POST", true],
      ["PUT", undefined],
    ]);
    // Transports that don't know the flag just see one more optional field.
    const seen: TransportRequest[] = [];
    const plain = new ApiClient({ client: "web", transport: async (req) => (seen.push(req), jsonResponse(200, {})) });
    await plain.drafts.update("d", {} as never, { keepalive: true });
    expect(seen[0]!.keepalive).toBe(true);
  });

  it("parks requests while held and sends them to the address set before release", async () => {
    const urls: string[] = [];
    const api = new ApiClient({ client: "ios", held: true, holdTimeoutMs: 80, transport: async (req) => (urls.push(req.url), jsonResponse(200, { ok: true })) });
    const p = api.info();
    const canceled = new AbortController();
    const q = api.counts().catch((e: unknown) => e);
    const c = api.threads.get("t1", canceled.signal).catch((e: unknown) => e);
    canceled.abort();
    await sleep(10);
    expect(urls).toEqual([]);
    expect(api.held).toBe(true);
    expect(await c).toMatchObject({ code: "aborted" });
    api.setBaseUrl("http://127.0.0.1:9000/");
    api.release();
    await p;
    await q;
    expect(urls.sort()).toEqual(["http://127.0.0.1:9000/api/v1/counts", "http://127.0.0.1:9000/api/v1/info"]);

    api.hold();
    const late = await api.info().catch((e: unknown) => e);
    expect(late).toMatchObject({ code: "network" });
  });

  it("turns failures into words for people (W-041, M-120)", async () => {
    const offline = new ApiClient({ client: "web", getRetries: 0, transport: async () => Promise.reject(new TypeError("Failed to fetch")) });
    const err = await offline.info().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("network");
    expect((err as ApiError).message).not.toMatch(/fetch|hub/i);
    expect((err as ApiError).details).toEqual({ cause: "Failed to fetch" });
    expect(userMessage(err)).toBe("Can't connect right now. Check your connection and try again.");

    const slow = new ApiClient({ client: "web", getRetries: 0, timeoutMs: 10, transport: (req) => new Promise((_, reject) => req.signal?.addEventListener("abort", () => reject(new Error("aborted")))) });
    const timeout = (await slow.info().catch((e: unknown) => e)) as ApiError;
    expect(timeout.code).toBe("timeout");
    expect(timeout.message).not.toMatch(/hub/i);

    const broken = new ApiClient({ client: "web", getRetries: 0, transport: async () => jsonResponse(500, "oops") });
    const five = (await broken.info().catch((e: unknown) => e)) as ApiError;
    expect(five.message).not.toMatch(/500|request failed/i);
    expect(userMessage(five)).toMatch(/went wrong on the server/);

    expect(userMessage(new ApiError(409, "conflict", "This draft was changed on another device"))).toBe("This draft was changed on another device.");
    expect(userMessage(new ApiError(400, "invalid_request", "not saved"))).toBe("Not saved.");
    expect(userMessage(new Error("TypeError: undefined is not a function"), "Couldn't send.")).toBe("Couldn't send.");
    expect(userMessage(new ApiError(429, "rate_limited", "slow down"))).toMatch(/Too many tries/);
    expect(userMessage("imap: connect: dial tcp 1.2.3.4:993: i/o timeout")).toBe("Something went wrong. Try again.");
  });

  it("gives body and forward-prefill requests room; a timed-out body is asked for once more, a marked request never (D-010, D-018)", async () => {
    let attempts = 0;
    const api = new ApiClient({
      client: "web",
      transport: (req) => {
        attempts++;
        return new Promise((_, reject) => req.signal?.addEventListener("abort", () => reject(new Error("aborted"))));
      },
    });
    vi.useFakeTimers();
    try {
      const body = api.messages.body("m1").catch((e: unknown) => e);
      await vi.advanceTimersByTimeAsync(31_000);
      expect(attempts).toBe(1); // a normal request would have given up and started over by now
      await vi.advanceTimersByTimeAsync(90_000);
      expect(attempts).toBe(2); // 120 s: once more — the engine's download is still running and is joined
      await vi.advanceTimersByTimeAsync(121_000);
      expect(await body).toMatchObject({ code: "timeout" });
      await vi.advanceTimersByTimeAsync(5_000);
      expect(attempts).toBe(2);

      // retryOnTimeout: false — for requests that must not be repeated after a timeout.
      attempts = 0;
      const once = api.request("GET", "/info", { timeoutMs: 1000, retryOnTimeout: false }).catch((e: unknown) => e);
      await vi.advanceTimersByTimeAsync(5_000);
      expect(await once).toMatchObject({ code: "timeout" });
      expect(attempts).toBe(1);
      attempts = 0;

      const prefill = api.compose.prefill({ mode: "forward", messageId: "m1" } as never).catch((e: unknown) => e);
      await vi.advanceTimersByTimeAsync(31_000);
      let settled = false;
      void prefill.then(() => (settled = true));
      await vi.advanceTimersByTimeAsync(1);
      expect(settled).toBe(false);
      await vi.advanceTimersByTimeAsync(90_000);
      expect(await prefill).toMatchObject({ code: "timeout" });
    } finally {
      vi.useRealTimers();
    }
  });
});
