import type { Draft, DraftInput, HubInfo } from "@postern/protocol";
import { afterEach, describe, expect, it } from "vitest";
import { ApiError } from "../src/api";
import { attachmentSize, attachmentsTotal, canSendWithDraft, conflictDraft, thumbScales, thumbSize, THUMB_SIZES } from "../src/attachments";
import { FakeHub } from "../src/fake";
import { setup } from "./helpers";

const input = (over: Partial<DraftInput> = {}): DraftInput => ({
  identityId: null,
  to: [{ email: "ada@example.com" }],
  cc: [],
  bcc: [],
  subject: "First",
  html: "<p>first</p>",
  attachmentIds: [],
  ...over,
});

const info = (over: Partial<HubInfo> = {}): HubInfo => ({
  name: "H",
  version: "1",
  apiVersion: 1,
  capabilities: ["sendWithDraft"],
  setupRequired: false,
  publicUrl: null,
  auth: { password: true, passkeys: false, oidc: null, registration: "invite" },
  webPushPublicKey: null,
  ...over,
});

describe("save and send in one request (D-031)", () => {
  const cleanups: Array<() => void> = [];
  afterEach(() => {
    while (cleanups.length) cleanups.pop()!();
  });
  // A clock that moves on every read: every save gets its own updatedAt.
  function started(opts: ConstructorParameters<typeof FakeHub>[0] = {}) {
    let t = Date.UTC(2026, 10, 1);
    const ctx = setup({ now: () => (t += 1000), ...opts });
    cleanups.push(() => {
      ctx.client.stop();
      ctx.hub.dispose();
    });
    return ctx;
  }
  const sends = (hub: FakeHub) => hub.requests.filter((r) => r.method === "POST" && /^\/drafts\/[^/]+\/send$/.test(r.path)).length;
  const puts = (hub: FakeHub) => hub.requests.filter((r) => r.method === "PUT" && r.path.startsWith("/drafts/")).length;
  /** Another device saves the draft. */
  const editElsewhere = (hub: FakeHub, d: Draft, patch: Partial<Draft>) => {
    const theirs: Draft = { ...d, ...patch, updatedAt: new Date(Date.parse(d.updatedAt) + 500).toISOString(), lastDeviceId: "dev_phone" };
    hub.drafts.set(d.id, theirs);
    return theirs;
  };

  it("canSendWithDraft only where the server lists it, and never on a device engine", async () => {
    expect(canSendWithDraft(info())).toBe(true);
    expect(canSendWithDraft(info({ capabilities: [] }))).toBe(false);
    expect(canSendWithDraft(info({ mode: "engine" }))).toBe(false);
    expect(canSendWithDraft(null)).toBe(false);
    const { client, hub } = started();
    expect(canSendWithDraft(await client.api.info())).toBe(true);
    hub.older = true;
    expect(canSendWithDraft(await client.api.info())).toBe(false);
    const engine = started({ engine: true });
    expect(canSendWithDraft(await engine.client.api.info())).toBe(false);
  });

  it("saves what is on screen and queues exactly that, in one request", async () => {
    const { client, hub } = started();
    await client.start();
    const d = await client.api.drafts.create(input());
    const before = puts(hub);
    const item = await client.api.drafts.send(d.id, { undoSeconds: 30, draft: { ...input({ subject: "Final", html: "<p>final</p>" }), baseUpdatedAt: d.updatedAt } });
    expect(item.draftId).toBe(d.id);
    expect(item.subject).toBe("Final");
    expect(hub.drafts.get(d.id)?.html).toBe("<p>final</p>");
    expect(hub.drafts.get(d.id)).not.toHaveProperty("baseUpdatedAt");
    expect(puts(hub)).toBe(before);
    expect(sends(hub)).toBe(1);
  });

  it("refuses to send over a newer save from another device, with that version, and sends nothing", async () => {
    const { client, hub } = started();
    await client.start();
    const d = await client.api.drafts.create(input());
    const theirs = editElsewhere(hub, d, { html: "<p>from the phone</p>" });
    const queued = hub.outbox.size;
    const err = await client.api.drafts.send(d.id, { draft: { ...input({ html: "<p>mine</p>" }), baseUpdatedAt: d.updatedAt } }).catch((e: unknown) => e);
    expect(ApiError.is(err, "conflict")).toBe(true);
    expect(conflictDraft(err)?.html).toBe(theirs.html);
    expect(hub.outbox.size).toBe(queued);
    expect(hub.drafts.get(d.id)?.html).toBe("<p>from the phone</p>");
  });

  it("baseUpdatedAt alone: sends the version just saved, refuses a newer one", async () => {
    const { client, hub } = started();
    await client.start();
    const d = await client.api.drafts.create(input());
    const saved = await client.api.drafts.update(d.id, { ...input({ subject: "Saved" }), baseUpdatedAt: d.updatedAt });
    editElsewhere(hub, saved, { subject: "Changed on the phone" });
    const queued = hub.outbox.size;
    const err = await client.api.drafts.send(d.id, { baseUpdatedAt: saved.updatedAt }).catch((e: unknown) => e);
    expect(conflictDraft(err)?.subject).toBe("Changed on the phone");
    expect(hub.outbox.size).toBe(queued);
    const current = hub.drafts.get(d.id)!;
    const item = await client.api.drafts.send(d.id, { baseUpdatedAt: current.updatedAt });
    expect(item.subject).toBe("Changed on the phone");
  });

  it("an older Hub ignores `draft` and sends what it stored: why clients ask first", async () => {
    const { client, hub } = started();
    hub.older = true;
    await client.start();
    const d = await client.api.drafts.create(input());
    const item = await client.api.drafts.send(d.id, { draft: { ...input({ subject: "Never stored" }), baseUpdatedAt: d.updatedAt } });
    expect(item.subject).toBe("First");
  });

  it("a 409 without a draft (already in the outbox) is not a conflict with a newer version", () => {
    expect(conflictDraft(new ApiError(409, "conflict", "This draft is already in the outbox"))).toBeNull();
    expect(conflictDraft(new ApiError(0, "network", "offline"))).toBeNull();
  });
});

describe("attachment thumbnails and sizes (W-028, D-010)", () => {
  it("asks for the smallest allowed size that fills the tile at the pixel ratio", () => {
    expect(THUMB_SIZES).toEqual([64, 128, 256, 512, 1024]);
    expect(thumbSize(32, 3)).toBe(128);
    expect(thumbSize(132, 1)).toBe(256);
    expect(thumbSize(132, 2)).toBe(512);
    expect(thumbSize(64, 1)).toBe(64);
    expect(thumbSize(900, 3)).toBe(1024);
    expect(thumbSize(0, Number.NaN)).toBe(64);
  });

  it("knows which files the server scales down", () => {
    expect(thumbScales({ contentType: "image/jpeg", size: 4e6 })).toBe(true);
    expect(thumbScales({ contentType: "image/PNG", size: 1 })).toBe(true);
    expect(thumbScales({ contentType: "image/gif", size: 1 })).toBe(true);
    expect(thumbScales({ contentType: "image/heic", size: 1 })).toBe(false);
    expect(thumbScales({ contentType: "application/pdf", size: 1 })).toBe(false);
    expect(thumbScales({ contentType: "image/jpeg", size: 26 << 20 })).toBe(false);
  });

  it("thumbnail address and download: ?thumb for the preview, the original for everything else", async () => {
    const { client, hub } = setup();
    try {
      expect(client.api.attachments.thumbUrl("att 1", 255.6)).toBe("/api/v1/attachments/att%201?thumb=256");
      expect(client.api.attachments.url("att_1")).toBe("/api/v1/attachments/att_1");
      const id = [...hub.messages.values()].flatMap((m) => m.attachments).find((a) => a.contentType.startsWith("image/"))?.id;
      expect(id).toBeTruthy();
      await client.api.attachments.blob(id!, { thumb: 128 });
      await client.api.attachments.blob(id!);
      const asked = hub.requests.filter((r) => r.path === `/attachments/${id}`).map((r) => r.query ?? "");
      expect(asked).toEqual(["thumb=128", ""]);
    } finally {
      client.stop();
      hub.dispose();
    }
  });

  it("says 'about' for a size the server only estimated", () => {
    expect(attachmentSize({ size: 2_516_582 })).toBe("2.4 MB");
    expect(attachmentSize({ size: 2_516_582, sizeEstimated: true })).toBe("about 2.4 MB");
    expect(attachmentSize({ size: 2048, sizeEstimated: true }, (s) => `ca. ${s}`)).toBe("ca. 2.0 KB");
    expect(attachmentsTotal([{ size: 1024 }, { size: 1024, sizeEstimated: true }])).toBe("about 2.0 KB");
    expect(attachmentsTotal([{ size: 1024 }, { size: 1024 }])).toBe("2.0 KB");
  });
});
