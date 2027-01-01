import { afterEach, describe, expect, it } from "vitest";
import type { HubInfo } from "@postern/protocol";
import { ApiClient } from "../src/api";
import { engineStatusFromInfo, hubLinkState, isHubUnreachableError, type EngineStatus } from "../src/engine";
import { FakeHub } from "../src/fake";
import type { Transport } from "../src/transport";
import { ID_PREFIX, newId, ulid } from "../src/util/id";
import { newStore, setup, until } from "./helpers";

const ULID = /^[0-9a-hjkmnp-tv-z]{26}$/;

/** Records JSON request bodies on their way to the FakeHub. */
function recording(hub: FakeHub): { transport: Transport; bodies: Array<{ method: string; path: string; body: Record<string, unknown> | undefined }> } {
  const bodies: Array<{ method: string; path: string; body: Record<string, unknown> | undefined }> = [];
  const transport: Transport = (req) => {
    const path = req.url.replace(/^[a-z]+:\/\/[^/]+/i, "").replace(/^\/api\/v1/, "").split("?")[0]!;
    bodies.push({ method: req.method, path, body: typeof req.body === "string" ? (JSON.parse(req.body) as Record<string, unknown>) : undefined });
    return hub.transport(req);
  };
  return { transport, bodies };
}

describe("client-generated ids", () => {
  it("makes lowercase, time-sortable ULIDs like the Hub", () => {
    const a = ulid(1_700_000_000_000);
    const b = ulid(1_700_000_000_000);
    const c = ulid(1_700_000_000_001);
    for (const x of [a, b, c]) expect(x).toMatch(ULID);
    // Same millisecond: monotonic; later millisecond: sorts after.
    expect(a < b).toBe(true);
    expect(b < c).toBe(true);
    expect(a.slice(0, 10)).toBe(b.slice(0, 10));
    const many = Array.from({ length: 200 }, () => ulid());
    expect([...many].sort()).toEqual(many);
    expect(new Set(many).size).toBe(many.length);
  });

  it("uses the Hub's type prefixes", () => {
    expect(newId("tag")).toMatch(/^tag_[0-9a-hjkmnp-tv-z]{26}$/);
    expect(newId("draft")).toMatch(/^drf_/);
    expect(newId("template")).toMatch(/^tpl_/);
    expect(newId("obx")).toMatch(/^obx_/); // a raw prefix works too
    expect(ID_PREFIX).toEqual({ identity: "idn", signature: "sig", space: "spc", tag: "tag", rule: "rul", split: "spl", template: "tpl", draft: "drf" });
  });

  it("sends an id with every create and keeps one the caller chose", async () => {
    const hub = new FakeHub();
    const { transport, bodies } = recording(hub);
    const api = new ApiClient({ client: "web", transport });
    try {
      const mailboxId = [...hub.mailboxes.keys()][0]!;
      const created = [
        await api.tags.create({ name: "Receipts", color: "#123456" }),
        await api.spaces.create({ name: "Side", color: "#654321", mailboxIds: [mailboxId] }),
        await api.identities.create({ mailboxId, email: "alias@example.com", name: "Alias", signatureHtml: "", isDefault: false }),
        await api.splits.create({ name: "Receipts", query: "from:shop" }),
        await api.templates.create({ name: "Thanks", subject: "Thanks", html: "<p>Thanks</p>" }),
        await api.rules.create({ name: "Archive shop", enabled: true, mailboxIds: [], query: "from:shop", actions: { archive: true }, stopProcessing: false } as never),
        await api.drafts.create({ identityId: null, to: [], cc: [], bcc: [], subject: "Hi", html: "<p>Hi</p>", attachmentIds: [] }),
      ];
      const prefixes = ["tag", "spc", "idn", "spl", "tpl", "rul", "drf"];
      created.forEach((e, i) => expect(e.id).toMatch(new RegExp(`^${prefixes[i]}_[0-9a-hjkmnp-tv-z]{26}$`)));
      const posts = bodies.filter((b) => b.method === "POST");
      expect(posts.map((b) => b.body?.id)).toEqual(created.map((e) => e.id));

      const mine = newId("draft");
      const d = await api.drafts.create({ id: mine, identityId: null, to: [], cc: [], bcc: [], subject: "Mine", html: "", attachmentIds: [] });
      expect(d.id).toBe(mine);
    } finally {
      hub.dispose();
    }
  });

  it("treats a repeated create with the same id as idempotent (FakeHub)", async () => {
    const hub = new FakeHub();
    const api = new ApiClient({ client: "web", transport: hub.transport });
    try {
      const id = newId("tag");
      const first = await api.tags.create({ id, name: "Once", color: "#111111" });
      const again = await api.tags.create({ id, name: "Once (retry)", color: "#111111" });
      expect(again).toEqual(first);
      expect([...hub.tags.values()].filter((t) => t.id === id)).toHaveLength(1);
      const draftId = newId("draft");
      await api.drafts.create({ id: draftId, identityId: null, to: [], cc: [], bcc: [], subject: "A", html: "", attachmentIds: [] });
      await api.drafts.create({ id: draftId, identityId: null, to: [], cc: [], bcc: [], subject: "A", html: "", attachmentIds: [] });
      expect([...hub.drafts.keys()].filter((k) => k === draftId)).toHaveLength(1);
    } finally {
      hub.dispose();
    }
  });
});

describe("engine status (offline-first)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  const info = (extra: Partial<HubInfo>): HubInfo =>
    ({ name: "H", version: "1", apiVersion: 1, capabilities: [], setupRequired: false, publicUrl: null, auth: { password: true, passkeys: false, oidc: null, registration: "invite" }, webPushPublicKey: null, ...extra }) as HubInfo;

  it("derives status and link state from /info", () => {
    expect(engineStatusFromInfo(info({ mode: "hub" }))).toBeNull();
    expect(engineStatusFromInfo(info({}))).toBeNull();
    expect(engineStatusFromInfo(info({ mode: "engine" }))).toEqual({ hubOnline: true, pendingChanges: 0 });
    expect(engineStatusFromInfo(info({ mode: "engine", hubOnline: false, pendingChanges: 3 }))).toEqual({ hubOnline: false, pendingChanges: 3 });
    expect(hubLinkState(null)).toBeNull();
    expect(hubLinkState({ hubOnline: true, pendingChanges: 0 })).toBe("online");
    expect(hubLinkState({ hubOnline: true, pendingChanges: 2 })).toBe("syncing");
    expect(hubLinkState({ hubOnline: false, pendingChanges: 0 })).toBe("offline");
  });

  it("stays null against a Hub", async () => {
    const { hub, client, store } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    await until(() => client.sync.connection.get().live);
    await until(() => hub.requests.some((r) => r.path === "/info"));
    expect(store.getSingleton("engineStatus")).toBeNull();
  });

  it("tracks /info at start and engine.status messages, with a subscribable singleton", async () => {
    const { hub, client, store, api } = setup({ engine: true });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    const seen: Array<EngineStatus | null> = [];
    store.subscribe("engineStatus", () => seen.push(store.getSingleton("engineStatus")));
    await client.start();
    await until(() => store.getSingleton("engineStatus") !== null);
    expect(store.getSingleton("engineStatus")).toMatchObject({ hubOnline: true, pendingChanges: 0 });
    await until(() => client.sync.connection.get().live);

    hub.setHubOnline(false);
    await until(() => store.getSingleton("engineStatus")?.hubOnline === false);
    expect(hubLinkState(store.getSingleton("engineStatus"))).toBe("offline");

    // Control-plane writes still work (applied by the engine) and are queued for the Hub.
    const tag = await api.tags.create({ name: "Offline", color: "#222222" });
    expect(tag.id).toMatch(/^tag_/);
    await client.commands.pin([[...hub.meta.keys()][0]!]).done;
    await until(() => store.getSingleton("engineStatus")?.pendingChanges === 2);

    // Hub-only routes fail with 503 provider_error.
    const err = await api.devices.list().catch((e: unknown) => e);
    expect(isHubUnreachableError(err)).toBe(true);
    expect(isHubUnreachableError(new Error("x"))).toBe(false);

    hub.setHubOnline(true);
    await until(() => store.getSingleton("engineStatus")?.hubOnline === true && store.getSingleton("engineStatus")?.pendingChanges === 0);
    expect(store.getSingleton("engineStatus")?.lastSyncAt).toBeTruthy();
    expect(hubLinkState(store.getSingleton("engineStatus"))).toBe("online");
    expect((await api.devices.list()).devices.length).toBeGreaterThan(0);
    expect(seen.length).toBeGreaterThanOrEqual(3);
  });

  it("reports syncing while queued changes replay", async () => {
    const { hub, client, store, api } = setup({ engine: { replayMs: 150 } });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    await until(() => client.sync.connection.get().live && store.getSingleton("engineStatus") !== null);
    hub.setHubOnline(false);
    await api.settings.update({ account: { undoSendSeconds: 5 } });
    await until(() => store.getSingleton("engineStatus")?.pendingChanges === 1);
    hub.setHubOnline(true);
    await until(() => hubLinkState(store.getSingleton("engineStatus")) === "syncing");
    await until(() => hubLinkState(store.getSingleton("engineStatus")) === "online");
  });

  it("re-reads /info after reconnecting (missed engine.status)", async () => {
    const { hub, client, store } = setup({ engine: true });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    await until(() => client.sync.connection.get().live && store.getSingleton("engineStatus") !== null);
    hub.dropSockets();
    hub.setHubOnline(false); // nobody connected to hear it
    await until(() => store.getSingleton("engineStatus")?.hubOnline === false, 4000);
  });

  it("uses /info the app already fetched instead of fetching it again", async () => {
    const { hub, client, store, api } = setup({ engine: true });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    hub.setHubOnline(false);
    client.sync.applyInfo(await api.info());
    expect(store.getSingleton("engineStatus")).toMatchObject({ hubOnline: false });
    await client.start();
    await until(() => client.sync.connection.get().live);
    expect(hub.requests.filter((r) => r.path === "/info")).toHaveLength(1);
  });

  it("hands device-owned send-later items to the Hub when it's back", async () => {
    const { hub, client, store, api } = setup({ engine: true });
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    await until(() => client.sync.connection.get().live);
    const to = [{ email: "friend@example.com" }];
    const now = await api.drafts.create({ identityId: null, to, cc: [], bcc: [], subject: "Now", html: "<p>x</p>", attachmentIds: [] });
    const immediate = await api.drafts.send(now.id, { undoSeconds: 30 });
    expect(immediate.owner).toBe("device");

    hub.setHubOnline(false);
    const later = await api.drafts.create({ identityId: null, to, cc: [], bcc: [], subject: "Later", html: "<p>y</p>", attachmentIds: [] });
    const scheduled = await api.drafts.send(later.id, { sendAt: new Date(Date.now() + 3600_000).toISOString() });
    expect(scheduled.owner).toBe("device");
    hub.setHubOnline(true);
    await until(() => store.get("outbox", scheduled.id)?.owner === "hub");

    const online = await api.drafts.create({ identityId: null, to, cc: [], bcc: [], subject: "Online", html: "<p>z</p>", attachmentIds: [] });
    expect((await api.drafts.send(online.id, { sendAt: new Date(Date.now() + 3600_000).toISOString() })).owner).toBe("hub");
  });

  it("keeps the live status out of snapshots and across a reset", () => {
    const store = newStore();
    store.setSingleton("engineStatus", { hubOnline: false, pendingChanges: 4 });
    const snap = store.snapshot();
    expect("engineStatus" in snap.singletons).toBe(false);
    const other = newStore();
    other.restore(snap);
    expect(other.getSingleton("engineStatus")).toBeNull();
    store.reset();
    expect(store.getSingleton("engineStatus")).toEqual({ hubOnline: false, pendingChanges: 4 });
  });
});

describe("what the Hub offers", () => {
  it("learns new capabilities from /info after an update, without a new bootstrap", async () => {
    const { hub, client, store, api } = setup({});
    try {
      await client.start();
      await until(() => !!store.getSingleton("hub"));
      const info = await api.info();
      expect(store.getSingleton("hub")?.capabilities).not.toContain("brandNew");
      client.sync.applyInfo({ ...info, capabilities: [...info.capabilities, "brandNew" as never] });
      expect(store.getSingleton("hub")?.capabilities).toContain("brandNew");
    } finally {
      client.stop();
      hub.dispose();
    }
  });
});
