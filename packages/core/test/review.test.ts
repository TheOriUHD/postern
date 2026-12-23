// Defects found by the review of the rebuilt data layer, each with the test that failed before
// its fix.
import { afterEach, describe, expect, it } from "vitest";
import type { ThreadListQuery } from "@postern/protocol";
import { ApiClient, ApiError, userMessage } from "../src/api";
import { MailClient } from "../src/client";
import { FakeHub } from "../src/fake";
import { queryKey } from "../src/threadCache";
import { MemoryPersistence, PERSIST_KEYS } from "../src/persistence";
import { EntityStore } from "../src/store";
import type { SocketLike, Transport, TransportRequest } from "../src/transport";
import { listRequests, loadRows, setup, sleep, until } from "./helpers";

const ALL: ThreadListQuery = { view: "all" };
const INBOX: ThreadListQuery = { view: "inbox" };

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

/** A transport that holds /threads answers (computed when asked) until `release()`. */
function holdingLists(hub: FakeHub) {
  let gate: Promise<void> | null = null;
  let open: () => void = () => undefined;
  const transport: Transport = async (req) => {
    const res = await hub.transport(req);
    if (gate && /\/threads\?/.test(req.url)) await gate;
    return res;
  };
  return {
    transport,
    hold() {
      gate = new Promise((r) => (open = r));
    },
    release() {
      gate = null;
      open();
    },
  };
}

/** The server's own first `n` rows of a list. */
async function serverIds(client: MailClient, q: ThreadListQuery, n: number): Promise<string[]> {
  const out: string[] = [];
  let cursor: string | undefined;
  while (out.length < n) {
    const page = await client.api.threads.list({ ...q, cursor, limit: 200 });
    out.push(...page.threads.map((t) => t.id));
    if (!page.nextCursor) break;
    cursor = page.nextCursor;
  }
  return out.slice(0, n);
}

describe("review: thread list merging", () => {
  it("rows pushed past a re-read window by mail backfilled in between stay due, so scrolling fills the gap", async () => {
    // Real Hub, first sync: a page fetched early holds a sparse sample of older mail; the
    // backfill later inserts rows between them. Before the fix the re-read marked the rows that
    // slid past its window as checked, and the gap never filled while the user scrolled.
    const { hub, client } = started();
    hub.addThreads(300);
    await client.start();
    cleanups.push(await loadRows(client, ALL, 250));
    const ids = client.cache.getState(ALL).ids;
    expect(ids.length).toBe(250);
    const a = Date.parse(client.store.get("thread", ids[240]!)!.lastMessageAt);
    const b = Date.parse(client.store.get("thread", ids[241]!)!.lastMessageAt);
    // 100 conversations between rows 240 and 241, announced only by an invalidation.
    const fresh = hub.addThreads(100);
    fresh.forEach((tid, i) => {
      for (const m of hub.threadMessages(tid)) hub.messages.set(m.id, { ...m, date: new Date(a - ((a - b) * (i + 1)) / 102).toISOString() });
    });
    hub.emit("invalidate", "upsert", "threads", {});
    await until(() => client.cache.getState(ALL).stale === false && !client.cache.getState(ALL).refreshing);
    // The user looks at the last loaded rows, then scrolls on to the end of what is loaded.
    for (let first = 225; first < client.cache.getState(ALL).ids.length; first += 20) {
      client.cache.setViewport(ALL, first, first + 24, { autoLoadMore: false });
      await sleep(170);
      await until(() => !client.cache.getState(ALL).refreshing);
    }
    const local = client.cache.getState(ALL).ids;
    expect(local.length).toBeGreaterThanOrEqual(350);
    expect(local).toEqual(await serverIds(client, ALL, local.length));
  });

  it("new mail that arrived through the change feed while a refresh was on its way survives the older answer", async () => {
    const hub = new FakeHub({ start: "signedIn" });
    const lists = holdingLists(hub);
    const { client } = started({}, { transport: lists.transport, socketFactory: hub.socketFactory });
    cleanups.push(() => hub.dispose());
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    lists.hold();
    const refresh = client.cache.revalidate(INBOX); // answer computed now, delivered later
    await sleep(5);
    const tid = hub.deliver({ from: { name: "New", email: "new@example.net" }, subject: "Fresh", text: "Hi" });
    await until(() => client.cache.getState(INBOX).ids.includes(tid));
    const at = client.cache.getState(INBOX).ids.indexOf(tid);
    lists.release();
    await refresh;
    expect(client.cache.getState(INBOX).ids.indexOf(tid)).toBe(at);
  });

  it("an answer older than the change feed does not bring back a thread archived on another device", async () => {
    const hub = new FakeHub({ start: "signedIn" });
    const lists = holdingLists(hub);
    const { client } = started({}, { transport: lists.transport, socketFactory: hub.socketFactory });
    cleanups.push(() => hub.dispose());
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    const victim = client.cache.getState(INBOX).ids[2]!;
    lists.hold();
    const refresh = client.cache.revalidate(INBOX);
    await sleep(5);
    const other = new ApiClient({ client: "web", transport: hub.transport });
    await other.commands([{ id: "cmd_other", type: "thread.archive", threadIds: [victim] }]);
    await until(() => !client.cache.getState(INBOX).ids.includes(victim));
    lists.release();
    await refresh;
    expect(client.cache.getState(INBOX).ids).not.toContain(victim);
    expect(client.store.get("thread", victim)?.inInbox).toBe(false);
  });

  it("undoing the archive of the last loaded row puts it back (it is inside the loaded range)", async () => {
    const { hub, client } = started();
    hub.addThreads(120);
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 50));
    const s = client.cache.getState(INBOX);
    expect(s.nextCursor).not.toBeNull();
    const last = s.ids[s.ids.length - 1]!;
    client.outbox.setOnline(false); // not sent yet: undo cancels it locally
    const h = client.commands.archive([last]);
    expect(client.cache.getState(INBOX).ids).not.toContain(last);
    await h.undo();
    expect(client.cache.getState(INBOX).ids[client.cache.getState(INBOX).ids.length - 1]).toBe(last);
  });

  it("a cursor the server refuses re-reads the list from the top, keeps its rows, and pages on", async () => {
    // A list restored from an earlier version whose cursor this server can't read.
    const { hub, client } = started();
    hub.addThreads(300);
    await client.start();
    const rows = (await client.api.threads.list({ ...ALL, limit: 200 })).threads;
    client.store.transaction(() => {
      for (const t of rows) client.store.upsert("thread", t);
    });
    client.cache.importPages([{ key: queryKey(ALL), query: ALL, ids: rows.map((t) => t.id), nextCursor: "1:old-format", fetchedAt: Date.now() - 60_000, lastUsed: Date.now() }]);
    hub.fail((r) => r.path === "/threads" && r.query.get("cursor") === "1:old-format", { status: 400, code: "invalid_request", times: 1000 });
    const off = client.cache.subscribe(ALL, () => undefined);
    cleanups.push(off);
    await until(() => !client.cache.getState(ALL).refreshing);
    for (let i = 0; i < 20 && client.cache.getState(ALL).ids.length <= 200; i++) {
      const n = client.cache.getState(ALL).ids.length;
      client.cache.setViewport(ALL, n - 10, n - 1);
      await sleep(50);
      await until(() => !client.cache.getState(ALL).loadingMore && !client.cache.getState(ALL).refreshing);
    }
    const s = client.cache.getState(ALL);
    expect(s.ids.length).toBeGreaterThan(200);
    expect(s.loadMoreError).toBeUndefined();
    expect(s.status).toBe("idle");
    expect(s.ids).toEqual(await serverIds(client, ALL, s.ids.length));
  });
});

describe("review: requests and retargeting", () => {
  function recording(answer: (req: TransportRequest) => { status: number; body: unknown }, delayMs = 0) {
    const seen: TransportRequest[] = [];
    const transport: Transport = async (req) => {
      seen.push(req);
      if (delayMs) await sleep(delayMs);
      const { status, body } = answer(req);
      return { status, headers: { get: (n: string) => (n.toLowerCase() === "content-type" ? "application/json" : null) }, json: async () => body, text: async () => JSON.stringify(body), blob: async () => new Blob([]) };
    };
    return { seen, transport };
  }

  it("a request parked before the address is known goes out with the token set by retarget", async () => {
    const t = recording((req) => (req.headers.Authorization === "Bearer tok" ? { status: 200, body: { ok: 1 } } : { status: 401, body: { error: { code: "unauthorized", message: "Sign in required" } } }));
    const api = new ApiClient({ client: "ios", auth: { kind: "bearer", token: null }, transport: t.transport, held: true });
    let signedOut = 0;
    api.events.on("unauthorized", () => signedOut++);
    const p = api.request("GET", "/counts");
    await sleep(5);
    api.setBaseUrl("http://engine.local:9000");
    api.setToken("tok");
    api.release();
    await expect(p).resolves.toEqual({ ok: 1 });
    expect(t.seen[0]!.headers.Authorization).toBe("Bearer tok");
    expect(t.seen[0]!.url.startsWith("http://engine.local:9000/")).toBe(true);
    expect(signedOut).toBe(0);
  });

  it("a 401 from the old target after a retarget signs nobody out and the request asks the new one", async () => {
    const t = recording((req) => (req.headers.Authorization === "Bearer new" ? { status: 200, body: { ok: 2 } } : { status: 401, body: { error: { code: "unauthorized", message: "Sign in required" } } }), 250);
    const api = new ApiClient({ client: "ios", baseUrl: "http://old", auth: { kind: "bearer", token: "old" }, transport: t.transport });
    let signedOut = 0;
    api.events.on("unauthorized", () => signedOut++);
    const p = api.request("GET", "/counts");
    await sleep(5);
    api.setBaseUrl("http://new");
    api.setToken("new");
    await expect(p).resolves.toEqual({ ok: 2 });
    expect(signedOut).toBe(0);
    expect(t.seen.map((r) => r.url.split("/api")[0])).toEqual(["http://old", "http://new"]);
    // A 401 from the current target still signs out.
    api.setToken("bad");
    await expect(api.request("GET", "/counts")).rejects.toBeInstanceOf(ApiError);
    expect(signedOut).toBe(1);
  });

  it("a socket replaced before it opened does not get the new token", async () => {
    const made: Array<SocketLike & { sent: string[] }> = [];
    const factory = () => {
      const s = { readyState: 0, sent: [] as string[], onopen: null, onmessage: null, onclose: null, onerror: null, send(d: string) { s.sent.push(d); }, close() {} } as SocketLike & { sent: string[] };
      made.push(s);
      return s;
    };
    const { client } = started({}, { socketFactory: factory, auth: { kind: "bearer", token: "one" } });
    void client.start();
    await until(() => made.length === 1);
    const first = made[0]!;
    const onopen = first.onopen;
    client.retarget({ baseUrl: "http://elsewhere", token: "two" });
    await until(() => made.length === 2);
    onopen?.({}); // the old socket's open event arrives late
    first.onopen?.({});
    expect(first.sent).toEqual([]);
  });

  it("stop() while start() reads the outbox leaves the client stopped", async () => {
    const persistence = new MemoryPersistence();
    let readOutbox!: () => void;
    const slow = Object.assign(Object.create(persistence) as MemoryPersistence, {
      get: async <T>(key: string) => {
        if (key === PERSIST_KEYS.outbox) await new Promise<void>((r) => (readOutbox = r));
        return persistence.get<T>(key);
      },
    });
    const { client, hub } = started({}, { persistence: slow });
    const p = client.start();
    await until(() => !!readOutbox);
    client.stop();
    readOutbox();
    await p;
    await sleep(20);
    expect(client.sync.isRunning).toBe(false);
    expect(hub.requests.filter((r) => r.path.startsWith("/sync")).length).toBe(0);
  });

  it("an error status without a body reads as a sentence, not 'Request failed (403)'", async () => {
    const html: Transport = async () => ({ status: 403, headers: { get: (n: string) => (n.toLowerCase() === "content-type" ? "text/html" : null) }, json: async () => { throw new SyntaxError("Unexpected token <"); }, text: async () => "<html>Forbidden</html>", blob: async () => new Blob([]) });
    const api = new ApiClient({ client: "web", transport: html });
    const err = (await api.request("POST", "/commands", { body: {} }).catch((e: unknown) => e)) as ApiError;
    expect(err.status).toBe(403);
    expect(err.message).toBe("That isn't allowed from here. Sign in again if it keeps happening.");
    expect(err.details).toEqual({ cause: "HTTP 403" });
    expect(userMessage(err)).toBe(err.message);
  });

  it("says what to do when the mail provider failed (not 'the server')", () => {
    expect(userMessage(new ApiError(502, "provider_error", "Upstream returned 500"))).toBe("Your mail provider didn't respond. Try again in a moment.");
    expect(userMessage(new ApiError(503, "provider_error", "Hub offline"))).toBe("Your Hub can't be reached right now. Try again once it's back.");
  });
});

describe("review: persistence", () => {
  it("the manifest's cursor is the one the saved parts match, not one reached while they were written", async () => {
    const persistence = new MemoryPersistence();
    let open!: () => void;
    const gate = new Promise<void>((r) => (open = r));
    let holding = false;
    const slow = Object.assign(Object.create(persistence) as MemoryPersistence, {
      set: async (key: string, value: unknown) => {
        if (holding && key.startsWith(PERSIST_KEYS.threadsPrefix)) await gate;
        return persistence.set(key, value);
      },
    });
    const { client } = started({}, { persistence: slow });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    await client.persistNow();
    const cursor = client.store.cursor;
    // A change that the parts being written do not contain, applied mid-save.
    client.store.upsert("thread", { ...client.store.get("thread", client.cache.getState(INBOX).ids[0]!)!, subject: "changed" });
    holding = true;
    const id = client.cache.getState(INBOX).ids[1]!;
    client.store.upsert("thread", { ...client.store.get("thread", id)!, subject: "also changed" });
    const save = client.persistNow();
    await sleep(5);
    client.store.applyChanges([], cursor + 7); // the sync moved on meanwhile
    open();
    await save;
    const manifest = await persistence.get<{ cursor: number }>(PERSIST_KEYS.snapshot);
    expect(manifest?.cursor).toBe(cursor);
  });

  it("prunes thread details an earlier session left beyond the limit", async () => {
    const persistence = new MemoryPersistence();
    const first = started({}, { persistence });
    await first.client.start();
    cleanups.push(await loadRows(first.client, INBOX, 1));
    const ids = first.client.cache.getState(INBOX).ids.slice(0, 3);
    for (const id of ids) await first.client.loadThread(id);
    await first.client.persistNow();
    first.client.stop();
    expect((await persistence.keys(PERSIST_KEYS.detailPrefix)).length).toBe(3);

    const second = new MailClient({ client: "web", transport: first.hub.transport, socketFactory: first.hub.socketFactory, lifecycle: null, persistence, offlineThreads: 1 });
    cleanups.push(() => second.stop());
    expect(await second.restore()).toBe(true);
    await second.start();
    await second.persistNow();
    expect((await persistence.keys(PERSIST_KEYS.detailPrefix)).length).toBe(1);
  });
});

describe("review: another account", () => {
  it("a bootstrap for another user drops the previous account's queued commands, bodies and saved data", async () => {
    const persistence = new MemoryPersistence();
    const { client } = started({}, { persistence });
    await client.start();
    cleanups.push(await loadRows(client, INBOX, 1));
    const tid = client.cache.getState(INBOX).ids[0]!;
    const d = await client.loadThread(tid);
    const mid = d.messages[d.messages.length - 1]!.id;
    await client.getBody(mid);
    client.outbox.setOnline(false);
    client.commands.archive([client.cache.getState(INBOX).ids[1]!]);
    await client.persistNow();
    expect(client.outbox.pending.length).toBe(1);
    // What SyncEngine.bootstrap does when the session belongs to someone else.
    const other = { ...client.store.getSingleton("user")!, id: "usr_other", email: "other@example.net" };
    client.store.reset();
    client.cache.clear();
    client.store.setSingleton("user", other);
    await until(() => client.outbox.pending.length === 0);
    await sleep(10);
    expect(client.peekBody(mid)).toBeUndefined();
    expect(await persistence.get(PERSIST_KEYS.outbox)).toBeUndefined();
    expect(await persistence.keys(PERSIST_KEYS.bodyPrefix)).toEqual([]);
  });
});

describe("review: store", () => {
  it("a re-threaded message leaves the conversation it was shown in", () => {
    const store = new EntityStore();
    const base = { id: "m1", threadId: "t1", mailboxId: "mb", folderIds: [], from: { email: "a@x" }, to: [], cc: [], bcc: [], replyTo: [], subject: "s", date: "2026-01-01T00:00:00Z", snippet: "", seen: true, flagged: false, answered: false, isDraft: false, tagIds: [], attachments: [], size: 1, messageIdHeader: "<m1@x>", references: [], warnings: [], bodyState: "available" } as never;
    const thread = (id: string) => ({ id, subject: "s", snippet: "", participants: [], lastFrom: { email: "a@x" }, messageCount: 1, unreadCount: 0, draftCount: 0, lastMessageAt: "2026-01-01T00:00:00Z", mailboxIds: ["mb"], folderIds: [], tagIds: [], flagged: false, hasAttachments: false, inInbox: true, pinned: false, muted: false, category: "people", screened: false }) as never;
    store.putThreadDetail({ thread: thread("t1"), messages: [base] });
    store.putThreadDetail({ thread: thread("t2"), messages: [] });
    store.upsert("message", { ...(base as object), threadId: "t2" } as never);
    expect(store.threadMessages("t1")).toEqual([]);
    expect(store.threadMessages("t2")!.map((m) => m.id)).toEqual(["m1"]);
  });

  it("select() inside a transaction sees that transaction's writes", () => {
    const store = new EntityStore();
    const sel = store.select((s) => s.cursor);
    expect(sel.getSnapshot()).toBe(0);
    let inside = -1;
    store.transaction(() => {
      store.setSingleton("cursor", 5);
      inside = sel.getSnapshot();
    });
    expect(inside).toBe(5);
  });
});

void listRequests;
