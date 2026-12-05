import { afterEach, describe, expect, it } from "vitest";
import type { Bootstrap, Change } from "@postern/protocol";
import { ApiClient, ApiError } from "../src/api";
import { FakeHub } from "../src/fake";
import { normalizeMessageIdHeader, resolveNotificationThread } from "../src/notifications";
import { apiFor, newStore, setup, until } from "./helpers";

describe("direct mode: core support", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });

  it("normalizes Message-ID headers", () => {
    expect(normalizeMessageIdHeader("  <ABC.123@Example.COM> ")).toBe("abc.123@example.com");
    expect(normalizeMessageIdHeader("abc@example.com")).toBe("abc@example.com");
  });

  it("stores marks, senders and folder prefs from bootstrap and changes", () => {
    const store = newStore();
    const mark = { id: "mrk_1", messageIdHeader: "a@b", pinned: true, muted: false, screened: false, updatedAt: "2026-01-01T00:00:00.000Z" };
    const sender = { id: "snd_1", email: "x@y.z", vip: true, blocked: false, allowImages: false, screening: "none" as const, updatedAt: "2026-01-01T00:00:00.000Z" };
    const pref = { id: "fld_1", mailboxId: "mbx_1", favorite: true, hidden: false, sortOrder: 2 };
    store.applyBootstrap({
      cursor: 5,
      serverTime: "2026-01-01T00:00:00.000Z",
      hub: { name: "H", version: "1", apiVersion: 1, capabilities: [], setupRequired: false, publicUrl: null, auth: { password: true, passkeys: false, oidc: null, registration: "invite" }, webPushPublicKey: null },
      user: { id: "usr_1", email: "a@b.c", name: "A", role: "admin", totpEnabled: false, passkeyCount: 0, createdAt: "2026-01-01T00:00:00.000Z" },
      device: { id: "dev_1", name: "D", client: "desktop", platform: "macOS", createdAt: "2026-01-01T00:00:00.000Z", lastSeenAt: "2026-01-01T00:00:00.000Z", current: true, pushEnabled: false },
      settings: { account: {} as never, device: {} as never },
      mailboxes: [],
      folders: [],
      identities: [],
      spaces: [],
      tags: [],
      rules: [],
      splits: [],
      templates: [],
      drafts: [],
      outbox: [],
      marks: [mark],
      senders: [sender],
      folderPrefs: [pref],
    } as Bootstrap);
    expect(store.get("mark", "mrk_1")?.pinned).toBe(true);
    expect(store.get("sender", "snd_1")?.vip).toBe(true);
    expect(store.get("folderPref", "fld_1")?.favorite).toBe(true);

    const changes: Change[] = [
      { seq: 6, entity: "mark", op: "upsert", id: "mrk_2", data: { ...mark, id: "mrk_2", muted: true } },
      { seq: 7, entity: "mark", op: "delete", id: "mrk_1" },
      { seq: 8, entity: "sender", op: "upsert", id: "snd_1", data: { ...sender, blocked: true } },
      { seq: 9, entity: "folderPref", op: "upsert", id: "fld_1", data: { ...pref, hidden: true } },
    ];
    store.applyChanges(changes, 9);
    expect(store.get("mark", "mrk_1")).toBeUndefined();
    expect(store.get("mark", "mrk_2")?.muted).toBe(true);
    expect(store.get("sender", "snd_1")?.blocked).toBe(true);
    expect(store.get("folderPref", "fld_1")?.hidden).toBe(true);

    // Persisted with the snapshot.
    const snap = store.snapshot();
    const restored = newStore();
    restored.restore(snap);
    expect(restored.get("sender", "snd_1")?.blocked).toBe(true);
    expect(restored.list("mark")).toHaveLength(1);
  });

  it("writes marks and senders through the typed client and syncs them back", async () => {
    const { hub, client, store, api } = setup();
    cleanups.push(() => {
      client.stop();
      hub.dispose();
    });
    await client.start();
    await until(() => client.sync.connection.get().live);
    const msg = [...hub.messages.values()][0]!;
    const { marks } = await api.marks.update([{ messageIdHeaders: [msg.messageIdHeader], pinned: true, snoozedUntil: "2030-01-01T09:00:00.000Z" }]);
    expect(marks).toHaveLength(1);
    expect(marks[0]!.messageIdHeader).toBe(normalizeMessageIdHeader(msg.messageIdHeader));
    expect(marks[0]!.id).toMatch(/^mrk_[0-9a-v]{26}$/);
    await until(() => store.get("mark", marks[0]!.id)?.pinned === true);
    // The FakeHub keeps its computed thread state in step.
    await until(() => store.get("thread", msg.threadId)?.pinned === true);
    expect((await api.marks.list()).marks).toHaveLength(1);

    // Clearing every field deletes the mark.
    await api.marks.update([{ messageIdHeaders: [msg.messageIdHeader], pinned: false, snoozedUntil: null }]);
    await until(() => store.get("mark", marks[0]!.id) === undefined);

    const sender = await api.senders.update({ email: "Priya@Northwind.Studio", vip: true });
    expect(sender.email).toBe("priya@northwind.studio");
    await until(() => store.get("sender", sender.id)?.vip === true);
    expect((await api.senders.list()).senders.map((s) => s.email)).toEqual(["priya@northwind.studio"]);

    const folder = store.list("folder")[0]!;
    await api.folders.update(folder.id, { favorite: !folder.favorite });
    await until(() => store.get("folderPref", folder.id)?.favorite === !folder.favorite);
    expect((await api.folderPrefs.list()).folderPrefs.find((p) => p.id === folder.id)?.favorite).toBe(!folder.favorite);
  });

  it("serves the vault to native and desktop clients only", async () => {
    const hub = new FakeHub();
    cleanups.push(() => hub.dispose());
    await expect(apiFor(hub).vault.mailboxes()).rejects.toMatchObject({ status: 403, code: "forbidden" });
    const desktop = new ApiClient({ client: "desktop", transport: hub.transport });
    const { mailboxes } = await desktop.vault.mailboxes();
    expect(mailboxes.map((m) => m.mailboxId).sort()).toEqual([...hub.mailboxes.keys()].sort());
  });

  it("resolves notification threads by Message-ID header, falling back to threadId", async () => {
    const hub = new FakeHub();
    cleanups.push(() => hub.dispose());
    const api = apiFor(hub);
    const msg = [...hub.messages.values()][3]!;
    expect(await api.threads.lookup(msg.messageIdHeader)).toEqual({ threadId: msg.threadId, messageId: msg.id });
    expect(await resolveNotificationThread(api, { messageIdHeader: normalizeMessageIdHeader(msg.messageIdHeader), threadId: "thr_hub_side" })).toBe(msg.threadId);
    expect(await resolveNotificationThread(api, { messageIdHeader: "missing@nowhere", threadId: "thr_hub_side" })).toBe("thr_hub_side");
    expect(await resolveNotificationThread(api, { threadId: "thr_plain" })).toBe("thr_plain");
    expect(await resolveNotificationThread(api, { messageIdHeader: "missing@nowhere" })).toBeUndefined();
  });

  it("waits for a message the engine hasn't synced yet", async () => {
    const hub = new FakeHub();
    cleanups.push(() => hub.dispose());
    const api = apiFor(hub);
    const header = "late.arrival@example.org";
    const pending = resolveNotificationThread(api, { messageIdHeader: header, threadId: "thr_fallback" }, { waitMs: 2000, intervalMs: 20 });
    await new Promise((r) => setTimeout(r, 60));
    const tid = hub.deliver({ from: { email: "late@example.org" }, subject: "Late", text: "Hi" });
    const m = [...hub.messages.values()].find((x) => x.threadId === tid)!;
    hub.messages.set(m.id, { ...m, messageIdHeader: `<${header}>` });
    expect(await pending).toBe(tid);
  });

  it("keeps looking while the engine does not answer yet", async () => {
    const hub = new FakeHub();
    cleanups.push(() => hub.dispose());
    const real = apiFor(hub);
    const msg = [...hub.messages.values()][3]!;
    let calls = 0;
    const waking = {
      threads: {
        lookup: (h: string, signal?: AbortSignal) => {
          calls++;
          if (calls <= 2) return Promise.reject(new ApiError(0, "network", "The engine is not answering"));
          return real.threads.lookup(h, signal);
        },
      },
    } as unknown as ApiClient;
    expect(await resolveNotificationThread(waking, { messageIdHeader: msg.messageIdHeader }, { waitMs: 2000, intervalMs: 10 })).toBe(msg.threadId);
    expect(calls).toBe(3);
    // Without a wait there is one try, as before.
    calls = 0;
    expect(await resolveNotificationThread(waking, { messageIdHeader: msg.messageIdHeader })).toBeUndefined();
  });

  it("reports engine mode in /info when asked to", async () => {
    const hub = new FakeHub({ engine: { hubUrl: "https://mail.example.com" } });
    cleanups.push(() => hub.dispose());
    const info = await apiFor(hub).info();
    expect(info.mode).toBe("engine");
    expect(info.hubUrl).toBe("https://mail.example.com");
    const plain = new FakeHub();
    cleanups.push(() => plain.dispose());
    expect((await apiFor(plain).info()).mode).toBe("hub");
  });
});
