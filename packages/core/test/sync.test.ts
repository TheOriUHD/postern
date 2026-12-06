import { afterEach, describe, expect, it, vi } from "vitest";
import type { Change } from "@postern/protocol";
import { ApiClient } from "../src/api";
import { EntityStore } from "../src/store";
import { SyncEngine } from "../src/sync";
import type { SocketLike, Transport, TransportResponse } from "../src/transport";
import { setup, until } from "./helpers";

describe("SyncEngine with FakeHub", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  it("bootstraps, then applies changes announced over the WebSocket", async () => {
    const { hub, client, store } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    expect(store.getSingleton("user")?.email).toBe("jordan@ellis.family");
    expect(store.list("mailbox")).toHaveLength(3);
    expect(store.list("folder").length).toBeGreaterThan(10);
    await until(() => client.sync.connection.get().live);

    const tid = hub.deliver({ mailboxId: "mbx_work", from: { name: "Priya", email: "priya@northwind.studio" }, subject: "Ping", text: "Hello there" });
    await until(() => store.get("thread", tid) !== undefined);
    expect(store.get("thread", tid)?.subject).toBe("Ping");
    expect(store.cursor).toBe(hub.seq);
  });

  it("re-bootstraps when the cursor has expired (410 gone)", async () => {
    const { hub, client, store } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    const bootstraps = () => hub.requests.filter((r) => r.path === "/sync/bootstrap").length;
    expect(bootstraps()).toBe(1);
    // Server compacts its change log past our cursor, then something changes.
    hub.expireCursorsBefore(hub.seq + 1);
    hub.emit("tag", "upsert", "tag_new", { id: "tag_new", name: "New", color: "#000", sortOrder: 9 });
    await until(() => bootstraps() === 2);
    hub.expireCursorsBefore(0);
    await until(() => store.cursor === hub.seq);
    expect(client.sync.connection.get().error).toBeUndefined();
  });

  it("emits notifications and pairing requests from the socket", async () => {
    const { hub, client } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    const notes: string[] = [];
    client.sync.events.on("notification", (n) => notes.push(n.title));
    await client.start();
    await until(() => client.sync.connection.get().live);
    hub.deliver({ mailboxId: "mbx_personal", from: { name: "Sam Ellis", email: "sam.ellis@gmail.com" }, subject: "Hi", text: "Yo" });
    await until(() => notes.length === 1);
    expect(notes[0]).toBe("Sam Ellis");
  });

  it("reconnects after the socket drops and catches up on missed changes", async () => {
    const { hub, client, store } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    (client.sync as unknown as { reconnectMinMs: number }).reconnectMinMs = 10;
    await client.start();
    await until(() => client.sync.connection.get().live);
    hub.dropSockets();
    await until(() => !client.sync.connection.get().live);
    // Missed while disconnected:
    hub.emit("tag", "upsert", "tag_x", { id: "tag_x", name: "Missed", color: "#111", sortOrder: 5 });
    await until(() => client.sync.connection.get().live, 3000);
    await until(() => store.get("tag", "tag_x") !== undefined);
    expect(hub.connectedSockets()).toBe(1);
  });
});

/** A scriptable fake WebSocket for low-level protocol tests. */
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

function jsonResponse(status: number, body: unknown): TransportResponse {
  return {
    status,
    headers: { get: (n) => (n.toLowerCase() === "content-type" ? "application/json" : null) },
    json: async () => body,
    text: async () => JSON.stringify(body),
    blob: async () => new Blob([JSON.stringify(body)]),
  };
}

describe("SyncEngine protocol details (scripted socket, fake timers)", () => {
  afterEach(() => {
    vi.useRealTimers();
    ScriptSocket.all = [];
  });

  function scripted(changes: Change[][]) {
    let call = 0;
    const transport: Transport = async (req) => {
      const url = new URL(req.url, "http://h");
      if (url.pathname.endsWith("/sync/changes")) {
        const page = changes[call++] ?? [];
        const cursor = Number(url.searchParams.get("cursor")) + page.length;
        return jsonResponse(200, { cursor, changes: page, hasMore: false });
      }
      if (url.pathname.endsWith("/counts")) return jsonResponse(200, { views: {}, splits: {}, mailboxes: {}, tags: {} });
      return jsonResponse(404, { error: { code: "not_found", message: "nope" } });
    };
    const api = new ApiClient({ baseUrl: "https://hub.test", client: "ios", auth: { kind: "bearer", token: "secret-token" }, transport });
    const store = new EntityStore();
    store.setSingleton("user", { id: "u1", email: "a@b.c", name: "A", role: "admin", totpEnabled: false, passkeyCount: 0, createdAt: "" });
    store.setSingleton("cursor", 10);
    const engine = new SyncEngine({ api, store, socketFactory: (u) => new ScriptSocket(u), pingIntervalMs: 30_000, reconnectMinMs: 1000, reconnectMaxMs: 8000 });
    return { api, store, engine };
  }

  it("authenticates native clients with a token message and pings every 30 s", async () => {
    vi.useFakeTimers();
    const { engine } = scripted([]);
    await engine.start();
    const ws = ScriptSocket.all[0]!;
    expect(ws.url).toBe("wss://hub.test/api/v1/ws");
    ws.open();
    expect(JSON.parse(ws.sent[0]!)).toEqual({ type: "auth", token: "secret-token" });
    ws.receive({ type: "hello", cursor: 10, serverTime: "", deviceId: "d1" });
    expect(engine.connection.get().live).toBe(true);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(ws.sent.map((s) => JSON.parse(s).type)).toContain("ping");
    engine.stop();
  });

  it("pulls changes when a 'changes' hint is ahead of the cursor", async () => {
    vi.useFakeTimers();
    const { engine, store } = scripted([[], [{ seq: 11, entity: "tag", op: "upsert", id: "t1", data: { id: "t1", name: "T", color: "#000", sortOrder: 0 } }]]);
    await engine.start();
    const ws = ScriptSocket.all[0]!;
    ws.open();
    ws.receive({ type: "hello", cursor: 10, serverTime: "", deviceId: "d1" });
    ws.receive({ type: "changes", cursor: 11 });
    await vi.advanceTimersByTimeAsync(10);
    expect(store.get("tag", "t1")?.name).toBe("T");
    expect(store.cursor).toBe(11);
    engine.stop();
  });

  it("reconnects with exponential backoff", async () => {
    vi.useFakeTimers();
    vi.spyOn(Math, "random").mockReturnValue(0.5); // no jitter
    const { engine } = scripted([]);
    await engine.start();
    expect(ScriptSocket.all).toHaveLength(1);
    ScriptSocket.all[0]!.close();
    await vi.advanceTimersByTimeAsync(999);
    expect(ScriptSocket.all).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(ScriptSocket.all).toHaveLength(2);
    ScriptSocket.all[1]!.close();
    await vi.advanceTimersByTimeAsync(1999);
    expect(ScriptSocket.all).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(1);
    expect(ScriptSocket.all).toHaveLength(3);
    // A successful hello resets the backoff.
    ScriptSocket.all[2]!.open();
    ScriptSocket.all[2]!.receive({ type: "hello", cursor: 10, serverTime: "", deviceId: "d1" });
    ScriptSocket.all[2]!.close();
    await vi.advanceTimersByTimeAsync(1000);
    expect(ScriptSocket.all).toHaveLength(4);
    expect(engine.backoffDelay(10)).toBe(8000);
    engine.stop();
    vi.restoreAllMocks();
  });

  it("treats close codes 4001/4401 as signed out and doesn't reconnect", async () => {
    vi.useFakeTimers();
    const a = scripted([]);
    let revoked = false;
    a.engine.events.on("revoked", () => (revoked = true));
    await a.engine.start();
    ScriptSocket.all[0]!.open();
    ScriptSocket.all[0]!.close(4001);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(revoked).toBe(true);
    expect(ScriptSocket.all).toHaveLength(1);

    ScriptSocket.all = [];
    const b = scripted([]);
    let unauthorized = false;
    b.engine.events.on("unauthorized", () => (unauthorized = true));
    await b.engine.start();
    ScriptSocket.all[0]!.close(4401);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(unauthorized).toBe(true);
    expect(ScriptSocket.all).toHaveLength(1);
  });

  it("wipes local state when the session is revoked", async () => {
    vi.useFakeTimers();
    const { engine, store } = scripted([]);
    let revoked = false;
    engine.events.on("revoked", () => (revoked = true));
    await engine.start();
    const ws = ScriptSocket.all[0]!;
    ws.open();
    ws.receive({ type: "session.revoked" });
    expect(revoked).toBe(true);
    expect(store.getSingleton("user")).toBeNull();
  });

  it("passes on that the Hub is updating", async () => {
    vi.useFakeTimers();
    const { engine, store } = scripted([]);
    const heard: Array<{ version: string; updating: boolean }> = [];
    engine.events.on("hubUpdating", (e) => heard.push(e));
    await engine.start();
    store.setSingleton("hub", { name: "Hub", version: "0.9.0", apiVersion: 1, capabilities: [], setupRequired: false, publicUrl: null, auth: { password: true, passkeys: false, oidc: null, registration: "invite" }, webPushPublicKey: null });
    const ws = ScriptSocket.all[0]!;
    ws.open();
    ws.receive({ type: "hub.updating", version: "0.9.1", updating: true });
    expect(heard).toEqual([{ version: "0.9.1", updating: true }]);
    expect(store.getSingleton("hub")?.updating).toBe(true);
    ws.receive({ type: "hub.updating", version: "0.9.1", updating: false });
    expect(store.getSingleton("hub")?.updating).toBe(false);
  });
});
