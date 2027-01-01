import { ApiError, type MailClient } from "@postern/core";
import type { Draft, DraftInput, Identity, Message, OutboxItem, SendRequest, Upload, UpdateDraftRequest } from "@postern/protocol";
import { LocalDrafts, MemoryStorage } from "../src/features/compose/localDrafts";

/**
 * A stand-in for the app's client with a tiny draft server behind it: enough of `api` and
 * `store` for the composer's session, store and actions. No DOM, no network.
 */
export interface FakeHub {
  mc: MailClient;
  /** Drafts as the server holds them. */
  server: Map<string, Draft>;
  outbox: OutboxItem[];
  calls: { create: DraftInput[]; update: Array<{ id: string; req: UpdateDraftRequest }>; remove: string[]; send: string[]; sendReq: SendRequest[]; prefill: number; cancel: string[]; keepalive: boolean[] };
  /**
   * Behave like a Hub that saves and sends in one request and honours `baseUpdatedAt` on send
   * (D-031). `advertise: false`: it can, but does not say so in its info (so clients must not use `draft`).
   */
  newSend(advertise?: boolean): void;
  /** A Hub that answers a save of a message in its outbox with "already_sending" (an older one says 404). */
  knowsOutbox(): void;
  /** Make the next `n` calls of an operation fail with this error (default: forever). */
  failWith(op: Op, error: Error, times?: number): void;
  /** The operation reaches the server, but the answer is lost on the way back. */
  loseAnswer(op: "create" | "update" | "send", times?: number): void;
  heal(): void;
  /** Hold answers back until released (to test what happens while a request is running). */
  hold(op: Op): () => void;
  setUser(id: string | null): void;
  addIdentity(i: Partial<Identity> & { id: string; email: string }): Identity;
  addMessage(m: Partial<Message> & { id: string }): Message;
  /** Another device changes a draft. */
  remoteEdit(id: string, patch: Partial<Draft>): Draft;
  prefillAnswer: Partial<DraftInput> | Error;
  storage: MemoryStorage;
  local: LocalDrafts;
}

type Op = "create" | "update" | "remove" | "send" | "prefill" | "list" | "upload" | "cancel" | "outbox";

export const offline = () => new ApiError(0, "network", "Failed to fetch");

export function fakeHub(): FakeHub {
  const server = new Map<string, Draft>();
  const outbox: OutboxItem[] = [];
  const collections: Record<string, Map<string, unknown>> = { draft: new Map(), message: new Map(), identity: new Map(), mailbox: new Map(), outbox: new Map() };
  const singles: Record<string, unknown> = { user: { id: "usr_1" }, device: { id: "dev_here" } };
  const listeners = new Map<string, Set<() => void>>();
  const emit = (key: string) => {
    for (const l of [...(listeners.get(key) ?? [])]) l();
  };
  const failures = new Map<Op, { error: Error; left: number }>();
  const lost = new Map<string, number>();
  const gates = new Map<Op, Promise<void>>();
  let tick = 0;
  let newSend = false;
  let knowsOutbox = false;
  const stamp = () => new Date(Date.UTC(2026, 0, 1, 0, 0, ++tick)).toISOString();

  const before = async (op: Op) => {
    const gate = gates.get(op);
    if (gate) await gate;
    const f = failures.get(op);
    if (f && f.left > 0) {
      f.left--;
      throw f.error;
    }
  };
  const after = (op: string) => {
    const n = lost.get(op) ?? 0;
    if (n > 0) {
      lost.set(op, n - 1);
      throw offline();
    }
  };
  const toDraft = (input: DraftInput, old?: Draft, deviceId = "dev_here"): Draft => {
    const now = stamp();
    const { attachmentIds, ...rest } = input;
    return {
      ...rest,
      id: old?.id ?? input.id ?? `drf_${tick}`,
      attachments: attachmentIds.map((id) => old?.attachments.find((a) => a.id === id) ?? { id, filename: id, contentType: "application/octet-stream", size: 1 }),
      createdAt: old?.createdAt ?? now,
      updatedAt: now,
      lastDeviceId: deviceId,
    };
  };

  const hub: FakeHub = {
    mc: undefined as unknown as MailClient,
    server,
    outbox,
    calls: { create: [], update: [], remove: [], send: [], sendReq: [], prefill: 0, cancel: [], keepalive: [] },
    newSend: (advertise = true) => {
      newSend = true;
      singles.hub = { capabilities: advertise ? ["sendWithDraft"] : [], mode: "hub" };
    },
    knowsOutbox: () => void (knowsOutbox = true),
    failWith: (op, error, times = Infinity) => void failures.set(op, { error, left: times }),
    loseAnswer: (op, times = 1) => void lost.set(op, times),
    heal: () => {
      failures.clear();
      lost.clear();
    },
    hold: (op) => {
      let release: () => void = () => undefined;
      gates.set(op, new Promise<void>((r) => (release = r)));
      return () => {
        gates.delete(op);
        release();
      };
    },
    setUser: (id) => {
      singles.user = id ? { id } : null;
      emit("user");
    },
    addIdentity: (i) => {
      const identity: Identity = { mailboxId: "mbx_1", name: "", signatureHtml: "", isDefault: false, sortOrder: collections.identity!.size, ...i };
      collections.identity!.set(identity.id, identity);
      return identity;
    },
    addMessage: (m) => {
      const message = {
        threadId: "thr_1",
        mailboxId: "mbx_1",
        folderIds: [],
        from: { email: "ada@example.com", name: "Ada" },
        to: [{ email: "me@example.com" }],
        cc: [],
        bcc: [],
        replyTo: [],
        subject: "Plans",
        date: "2026-01-01T00:00:00Z",
        snippet: "",
        seen: true,
        flagged: false,
        answered: false,
        isDraft: false,
        tagIds: [],
        attachments: [],
        size: 1,
        messageIdHeader: "<m1@example.com>",
        references: [],
        warnings: [],
        bodyState: "available",
        ...m,
      } as Message;
      collections.message!.set(message.id, message);
      return message;
    },
    remoteEdit: (id, patch) => {
      const cur = server.get(id);
      if (!cur) throw new Error("no such draft");
      const next: Draft = { ...cur, ...patch, updatedAt: stamp(), lastDeviceId: "dev_other" };
      server.set(id, next);
      collections.draft!.set(id, next);
      emit("draft");
      return next;
    },
    prefillAnswer: {},
    storage: new MemoryStorage(),
    local: undefined as unknown as LocalDrafts,
  };
  hub.local = new LocalDrafts(hub.storage);

  const api = {
    drafts: {
      list: async () => {
        await before("list");
        return { drafts: [...server.values()] };
      },
      create: async (input: DraftInput, opts?: { keepalive?: boolean }) => {
        hub.calls.create.push(input);
        hub.calls.keepalive.push(!!opts?.keepalive);
        await before("create");
        const existing = input.id ? server.get(input.id) : undefined;
        // A repeated create with the same id returns the draft that is already there.
        const d = existing ?? toDraft(input);
        server.set(d.id, d);
        after("create");
        return d;
      },
      update: async (id: string, req: UpdateDraftRequest, opts?: { keepalive?: boolean }) => {
        hub.calls.update.push({ id, req });
        hub.calls.keepalive.push(!!opts?.keepalive);
        await before("update");
        const cur = server.get(id);
        const queued = knowsOutbox ? outbox.find((o) => o.draftId === id) : undefined;
        if (queued) throw new ApiError(409, "already_sending", "This message is already being sent", { item: queued });
        if (!cur) throw new ApiError(404, "not_found", "Draft not found");
        if (req.baseUpdatedAt && req.baseUpdatedAt !== cur.updatedAt) throw new ApiError(409, "conflict", "The draft was changed on another device", { draft: cur });
        const d = toDraft(req, cur);
        server.set(id, d);
        after("update");
        return d;
      },
      remove: async (id: string) => {
        hub.calls.remove.push(id);
        await before("remove");
        server.delete(id);
      },
      send: async (id: string, req: SendRequest = {}) => {
        hub.calls.send.push(id);
        hub.calls.sendReq.push(req);
        await before("send");
        let d = server.get(id);
        if (!d) throw new ApiError(404, "not_found", "Draft not found");
        if (newSend) {
          const base = req.draft ? req.draft.baseUpdatedAt : req.baseUpdatedAt;
          if (base && base !== d.updatedAt) throw new ApiError(409, "conflict", "The draft was changed on another device", { draft: d });
          if (req.draft) {
            const { baseUpdatedAt: _b, ...input } = req.draft;
            d = toDraft(input, d);
            server.set(id, d);
          }
        }
        server.delete(id);
        const item: OutboxItem = { id: `out_${id}`, draftId: id, identityId: d.identityId ?? "idn_1", subject: d.subject, to: d.to, status: "scheduled", sendAt: req.sendAt ?? stamp(), isUndoWindow: !req.sendAt, createdAt: stamp() };
        outbox.push(item);
        after("send");
        return item;
      },
    },
    compose: {
      prefill: async () => {
        hub.calls.prefill++;
        await before("prefill");
        if (hub.prefillAnswer instanceof Error) throw hub.prefillAnswer;
        return { to: [], cc: [], bcc: [], subject: "", html: "", attachmentIds: [], identityId: null, ...hub.prefillAnswer };
      },
      identity: async () => ({ identityId: "" }),
    },
    uploads: {
      create: async (file: File): Promise<Upload> => {
        await before("upload");
        return { id: `upl_${file.name}`, filename: file.name, contentType: file.type || "application/octet-stream", size: file.size };
      },
      url: (id: string) => `/uploads/${id}`,
      blob: async () => new Blob(["x"]),
    },
    outbox: {
      list: async () => {
        await before("outbox");
        return { items: outbox };
      },
      cancel: async (id: string) => {
        hub.calls.cancel.push(id);
        await before("cancel");
        const i = outbox.findIndex((o) => o.id === id);
        if (i < 0) throw new ApiError(409, "conflict", "Already sent");
        const [item] = outbox.splice(i, 1);
        const d = toDraft({ identityId: item!.identityId, to: item!.to, cc: [], bcc: [], subject: item!.subject, html: "<p>back</p>", attachmentIds: [], id: item!.draftId });
        server.set(d.id, d);
        return d;
      },
    },
  };
  const store = {
    get: (name: string, id: string) => collections[name]?.get(id),
    list: (name: string) => [...(collections[name]?.values() ?? [])],
    upsert: (name: string, entity: { id: string }) => {
      collections[name]!.set(entity.id, entity);
      emit(name);
    },
    remove: (name: string, id: string) => {
      collections[name]!.delete(id);
      emit(name);
    },
    subscribe: (key: string, l: () => void) => {
      let set = listeners.get(key);
      if (!set) listeners.set(key, (set = new Set()));
      set.add(l);
      return () => void set.delete(l);
    },
    getSingleton: (name: string) => singles[name] ?? null,
  };
  hub.mc = { api, store } as unknown as MailClient;
  return hub;
}

/** Let promise chains run (several hops) without moving the clock. */
export async function settle(times = 12): Promise<void> {
  for (let i = 0; i < times; i++) await Promise.resolve();
}
