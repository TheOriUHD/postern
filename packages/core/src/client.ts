import type { Command, ClientKind, EdgeHeaders, HubInfo, ID, MailNotification, Message, MessageBody, ThreadDetail, ThreadListQuery, ThreadSummary } from "@postern/protocol";
import { ApiClient, ApiError, type AuthMode } from "./api";
import { Commands, Outbox } from "./outbox";
import { resolveNotificationThread, type ResolveThreadOptions } from "./notifications";
import { MemoryPersistence, PERSIST_KEYS, type Persistence } from "./persistence";
import { COLLECTION_NAMES, EntityStore, type CollectionName, type StoreSnapshot } from "./store";
import { browserLifecycle, SyncEngine, type Lifecycle } from "./sync";
import { ThreadListCache, type PersistedPage, type ThreadListCacheOptions } from "./threadCache";
import type { SocketFactory, Transport } from "./transport";
import { deepEqual } from "./util/equal";
import type { Unsubscribe } from "./util/emitter";
import { sleep } from "./util/id";
import { queryMailboxIds } from "./views";
import { ZeroAccess } from "./zeroaccess";

/** Moves can alter search membership even when the thread summary is unchanged. */
export function changesSearchMembership(command: Command): boolean {
  return command.type === "thread.trash" || command.type === "message.trash" ||
    command.type === "thread.archive" || command.type === "message.archive" ||
    command.type === "thread.move" || command.type === "message.move" ||
    command.type === "thread.moveToInbox" || command.type === "message.moveToInbox" ||
    command.type === "command.restore";
}

export interface MailClientOptions {
  baseUrl?: string;
  client: ClientKind;
  auth?: AuthMode;
  transport?: Transport;
  /** Access-gateway headers (Cloudflare Access service token) for every Hub request. */
  edgeHeaders?: EdgeHeaders | null;
  socketFactory?: SocketFactory;
  persistence?: Persistence;
  lifecycle?: Lifecycle | null;
  /** Recently opened thread details kept for offline reading. */
  offlineThreads?: number;
  /** Message bodies kept offline. */
  offlineBodies?: number;
  /**
   * The server's address is not known yet (the phone's in-app engine is still starting).
   * `restore()` and rendering work from the cache; every request and `start()` wait until
   * `retarget()` supplies the address.
   */
  deferred?: boolean;
  /** Thread list tuning (page size, refresh window). */
  lists?: ThreadListCacheOptions;
}

/** Where the client talks to. Only the given fields change. */
export interface ClientTarget {
  baseUrl?: string;
  token?: string | null;
  edgeHeaders?: EdgeHeaders | null;
  socketFactory?: SocketFactory;
}

export interface BootResult {
  /** Cached data is in the store: paint it now. */
  restored: boolean;
  /**
   * `/info` from the server, or null when it did not answer in time. It never rejects and never
   * holds up the cached paint; engine status is applied from it.
   */
  info: Promise<HubInfo | null>;
}

/** The store manifest under PERSIST_KEYS.snapshot (v2: the parts live under their own keys). */
interface Manifest {
  version: 2;
  cursor: number;
  userId: ID | null;
  singletons: StoreSnapshot["singletons"];
  /** Collections saved under PERSIST_KEYS.collectionPrefix + name. */
  collections: CollectionName[];
  /** Number of thread buckets under PERSIST_KEYS.threadsPrefix + index. */
  buckets: number;
  /** Threads whose messages are saved under PERSIST_KEYS.detailPrefix + id, most recent first. */
  details: ID[];
  savedAt: number;
}

interface DetailRecord {
  ids: ID[];
  messages: Message[];
}

const THREAD_BUCKETS = 16;

function bucketOf(id: ID, buckets: number): number {
  let h = 5381;
  for (let i = 0; i < id.length; i++) h = ((h << 5) + h + id.charCodeAt(i)) | 0;
  return Math.abs(h) % buckets;
}

function sameRefs<T>(a: readonly T[], b: readonly T[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

function aborted(): ApiError {
  return new ApiError(0, "aborted", "Request canceled");
}

interface Flight<T> {
  promise: Promise<T>;
  ctrl: AbortController;
  /** Someone wants the result whatever happens to the other callers (prefetch, background refresh). */
  pinned: boolean;
  waiters: number;
}

/** One caller's view of a shared request: rejects when that caller aborts, cancels the request when nobody is left. */
function join<T>(f: Flight<T>, signal?: AbortSignal): Promise<T> {
  if (!signal) {
    f.pinned = true;
    return f.promise;
  }
  if (signal.aborted) return Promise.reject(aborted());
  f.waiters++;
  return new Promise<T>((resolve, reject) => {
    let done = false;
    const leave = () => {
      if (done) return false;
      done = true;
      f.waiters--;
      signal.removeEventListener("abort", onAbort);
      return true;
    };
    const onAbort = () => {
      if (!leave()) return;
      if (!f.pinned && f.waiters === 0) f.ctrl.abort();
      reject(aborted());
    };
    signal.addEventListener("abort", onAbort);
    f.promise.then(
      (v) => leave() && resolve(v),
      (e) => leave() && reject(e),
    );
  });
}

/**
 * Facade wiring ApiClient + EntityStore + ThreadListCache + Outbox + SyncEngine, with
 * persistence of the store, recent thread pages, thread details and bodies.
 *
 * Cold start is "restore, render, then connect": `restore()` (or `boot()`) reads the cache
 * without touching the network; `start()` connects afterwards.
 */
export class MailClient {
  readonly api: ApiClient;
  /** Zero-access encryption on this device (docs/dev/ZERO-ACCESS.md). */
  readonly zeroAccess: ZeroAccess;
  readonly store: EntityStore;
  readonly cache: ThreadListCache;
  readonly outbox: Outbox;
  readonly commands: Commands;
  readonly sync: SyncEngine;
  readonly persistence: Persistence;
  private recentThreads: ID[] = [];
  private bodyMem = new Map<string, MessageBody>();
  /** Bodies known to be persisted, most recently used first. */
  private bodyOrder: string[] = [];
  /** Fetched from the server in this session (a persisted copy from an earlier one is refreshed once). */
  private bodyFresh = new Set<string>();
  private bodyFlights = new Map<string, Flight<MessageBody>>();
  private bodyListeners = new Map<string, Set<(body: MessageBody) => void>>();
  /** Set once the persisted body keys are known: a key that is not listed needs no disk read. */
  private bodyIndex: Promise<void> | null = null;
  private bodyIndexed = false;
  private threadFlights = new Map<ID, Flight<ThreadDetail>>();
  private threadFetchedAt = new Map<ID, number>();
  private prefetchQueue: ID[] = [];
  private prefetching = 0;
  private persistTimer: ReturnType<typeof setTimeout> | null = null;
  private persisting: Promise<void> | null = null;
  private persistAgain = false;
  private saved = this.freshSaved();
  private hydration: Promise<void> | null = null;
  /** Thread details an earlier session left on disk that this one did not load (pruned at the next save). */
  private diskDetails = new Set<ID>();
  private restoring: Promise<boolean> | null = null;
  private offlineThreads: number;
  private offlineBodies: number;
  private started = false;
  private startOnRelease = false;
  /** Does the server have "check for new mail now"? null: not asked yet. */
  private checkSupported: boolean | null = null;
  /** The server puts the newest body into thread details (so it need not be asked for ahead). */
  private sendsNewestBody = false;
  private followUpPull: ReturnType<typeof setTimeout> | null = null;
  private unsubs: Array<() => void> = [];

  constructor(opts: MailClientOptions) {
    this.api = new ApiClient({ baseUrl: opts.baseUrl, client: opts.client, auth: opts.auth, transport: opts.transport, edgeHeaders: opts.edgeHeaders, held: opts.deferred });
    this.zeroAccess = new ZeroAccess(this.api);
    this.store = new EntityStore();
    this.persistence = opts.persistence ?? new MemoryPersistence();
    this.cache = new ThreadListCache(this.api, this.store, opts.lists);
    this.offlineThreads = opts.offlineThreads ?? 60;
    this.offlineBodies = opts.offlineBodies ?? 80;
    const lifecycle = opts.lifecycle === null ? undefined : (opts.lifecycle ?? browserLifecycle());
    this.sync = new SyncEngine({
      api: this.api,
      store: this.store,
      cache: this.cache,
      socketFactory: opts.socketFactory,
      lifecycle,
      onPersist: () => this.schedulePersist(),
      onOnlineChange: (online) => this.outbox.setOnline(online),
    });
    this.outbox = new Outbox(this.api, this.store, { persistence: this.persistence, awaitSync: () => this.sync.pullOk() });
    this.commands = new Commands(this.outbox);
    this.sync.events.on("revoked", () => void this.wipe());
    // Quiet hours and rule times are in the user's time zone: tell the Hub where this device is.
    this.sync.events.on("bootstrapped", () => this.reportTimeZone());
    // "Always load images from this sender" changes what the server renders for their mail.
    this.outbox.events.on("confirmed", ({ command }) => {
      if (command.type === "sender.allowImages") this.refreshBodiesFrom(command.email);
      if (changesSearchMembership(command)) this.cache.invalidate({ match: (q) => q.view === "search", replace: true });
    });
    // A canceled or rejected optimistic move must also restore search membership.
    this.outbox.events.on("enqueued", ({ command, handle }) => {
      if (changesSearchMembership(command)) void handle.done.then((result) => {
        if (!result.ok) this.cache.invalidate({ match: (q) => q.view === "search", replace: true });
      });
    });
    // So does the account's "Pictures in messages", whichever device changes it.
    this.unsubs.push(this.store.subscribe("settings", () => this.onImagesSetting()));
    // Changed here, the store shows the new value before the server has it: bodies asked for
    // in between still came with the old rendering. Once it is saved, ask again.
    this.unsubs.push(
      this.api.events.on("settingsSaved", ({ request, settings }) => {
        if (request.account?.remoteImages === undefined || !this.store.getSingleton("user")) return;
        this.bodyImages = settings.account.remoteImages;
        this.rerenderDefaultBodies();
      }),
    );
    // Leaving the foreground is the last safe moment to save what changed.
    const off = lifecycle?.onBackground?.(() => void this.persistNow());
    if (off) this.unsubs.push(off);
    // Another account signed in on this client without a wipe (the sync engine resets the store
    // when the bootstrap names another user): nothing of the previous account may stay — its
    // queued commands would be sent with the new session, its bodies and details served.
    this.unsubs.push(
      this.store.subscribe("user", () => {
        const id = this.store.getSingleton("user")?.id;
        if (!id) return;
        if (this.accountId && this.accountId !== id) void this.forgetAccount();
        this.accountId = id;
      }),
    );
  }

  /** Sets the account's time zone to this device's when they differ (after each bootstrap). */
  private reportTimeZone(): void {
    let zone = "";
    try {
      zone = Intl.DateTimeFormat().resolvedOptions().timeZone ?? "";
    } catch {
      return;
    }
    if (!zone || this.store.getSingleton("settings").timeZone === zone) return;
    this.api.settings.update({ account: { timeZone: zone } }).catch(() => {
      // Retried at the next bootstrap; an older Hub ignores the key.
    });
  }

  /** The last signed-in user this client held data for (null after a wipe). */
  private accountId: ID | null = null;
  /** "Pictures in messages" as the cached bodies were rendered (null: not known yet), see onImagesSetting. */
  private bodyImages: string | null = null;

  /** Drop what belongs to the previous account (store and lists were already reset by the sync). */
  private async forgetAccount(): Promise<void> {
    await this.outbox.clear();
    this.dropLocalCaches();
    await this.persistence.clear().catch(() => undefined);
    this.schedulePersist();
  }

  private dropLocalCaches(): void {
    for (const f of this.bodyFlights.values()) f.ctrl.abort();
    this.bodyFlights.clear();
    this.bodyMem.clear();
    this.bodyOrder = [];
    this.bodyFresh.clear();
    this.bodyIndexed = false;
    this.bodyIndex = null;
    this.recentThreads = [];
    this.threadFetchedAt.clear();
    this.prefetchQueue = [];
    this.saved = this.freshSaved();
    this.diskDetails.clear();
  }

  private freshSaved() {
    return {
      collections: new Map<CollectionName, number>(),
      buckets: [] as Array<ThreadSummary[] | undefined>,
      details: new Map<ID, DetailRecord>(),
      pagesRev: -1,
      manifest: null as { cursor: number; singletons: unknown[]; details: string } | null,
    };
  }

  // ─────────────────────────────── start-up ──

  /**
   * Restore the persisted cache (instant start / offline). Touches no network. Returns true
   * when cached data was found; the store, thread lists and pending optimistic changes are
   * then ready to render. Thread details follow in the background before `start()` syncs.
   */
  restore(): Promise<boolean> {
    if (this.restoring) return this.restoring;
    this.restoring = this.restoreOnce().finally(() => {
      this.restoring = null;
    });
    return this.restoring;
  }

  private async restoreOnce(): Promise<boolean> {
    try {
      const head = await this.persistence.get<Manifest | StoreSnapshot>(PERSIST_KEYS.snapshot);
      if (!head || !head.userId) return false;
      let pages: PersistedPage[] | undefined;
      if (head.version === 1) {
        // Saved by an earlier version as one value; the next save rewrites it in parts.
        this.store.restore(head);
        this.recentThreads = head.threadMessages.map(([id]) => id);
        pages = await this.persistence.get<PersistedPage[]>(PERSIST_KEYS.pages);
      } else if (head.version === 2) {
        const names = head.collections.filter((n) => COLLECTION_NAMES.includes(n) && n !== "thread" && n !== "message" && n !== "messageRow");
        const [lists, buckets, savedPages] = await Promise.all([
          Promise.all(names.map((n) => this.persistence.get<unknown[]>(PERSIST_KEYS.collectionPrefix + n))),
          Promise.all(Array.from({ length: head.buckets }, (_, i) => this.persistence.get<ThreadSummary[]>(PERSIST_KEYS.threadsPrefix + i))),
          this.persistence.get<PersistedPage[]>(PERSIST_KEYS.pages),
        ]);
        pages = savedPages;
        const collections: StoreSnapshot["collections"] = {};
        names.forEach((n, i) => {
          if (lists[i]) collections[n] = lists[i];
        });
        collections.thread = buckets.flatMap((b) => b ?? []);
        this.store.restore({ version: 1, cursor: head.cursor, userId: head.userId, singletons: head.singletons, collections, threadMessages: [] });
        // What was just read is what is on disk: the next save writes only what changes from here.
        for (const n of names) this.saved.collections.set(n, this.store.version(n));
        if (head.buckets === THREAD_BUCKETS) {
          this.saved.buckets = buckets.map((b) => (b ? b.map((t) => this.store.baseThread(t.id)).filter((t): t is ThreadSummary => !!t) : undefined));
        }
        this.recentThreads = head.details.slice(0, this.offlineThreads);
        for (const id of head.details) this.diskDetails.add(id);
        this.hydration = this.hydrateDetails(this.recentThreads);
      } else return false;
      if (pages) this.cache.importPages(pages);
      // Pending actions from the last session show at once; they are sent by start().
      await this.outbox.restore({ send: false }).catch(() => undefined);
      void this.indexBodies();
      return true;
    } catch {
      return false;
    }
  }

  private async hydrateDetails(ids: ID[]): Promise<void> {
    try {
      const records = await Promise.all(ids.map((id) => this.persistence.get<DetailRecord>(PERSIST_KEYS.detailPrefix + id).catch(() => undefined)));
      const details: Array<{ threadId: ID; ids: ID[]; messages: Message[] }> = [];
      ids.forEach((threadId, i) => {
        const r = records[i];
        if (r?.ids && r.messages) details.push({ threadId, ids: r.ids, messages: r.messages });
      });
      this.store.restoreThreadDetails(details);
      for (const d of details) {
        const idsNow = this.store.threadMessagesMap().get(d.threadId);
        if (!idsNow) continue;
        const messages = idsNow.map((m) => this.store.baseMessage(m)).filter((m): m is Message => !!m);
        this.saved.details.set(d.threadId, { ids: idsNow, messages });
      }
    } catch {
      /* details are a convenience; the thread loads from the server when opened */
    }
  }

  /**
   * Cold start in one call, cached data first:
   * 1. restores the cache (no network) and resolves — render now if `restored`;
   * 2. asks `/info` in the background (`info`), with a short timeout and no retries;
   * 3. when cached data exists, starts syncing (unless `start: false`).
   * Without cached data the app decides what to do once `info` resolves (set-up, sign-in),
   * then calls `start()`.
   */
  async boot(opts: { start?: boolean; infoTimeoutMs?: number } = {}): Promise<BootResult> {
    const restored = await this.restore();
    const info = this.api.info(undefined, { timeoutMs: opts.infoTimeoutMs ?? 10_000, retries: 0 }).catch(() => null);
    this.sync.adoptInfo(info);
    if (restored && opts.start !== false) void this.start();
    return { restored, info };
  }

  /**
   * Connect: send pending commands and start syncing. While the client is `deferred` and
   * `retarget()` has not been called yet, this only remembers the request; `retarget()` starts.
   */
  async start(): Promise<void> {
    if (this.started) return;
    if (this.api.held) {
      this.startOnRelease = true;
      return;
    }
    this.started = true;
    // Restored thread details go in before the first changes are applied on top of them.
    if (this.hydration) await this.hydration;
    if (!this.started) return;
    void this.indexBodies();
    await this.outbox.restore();
    // stop() while the outbox was read: stay stopped.
    if (!this.started) return;
    await this.sync.start();
  }

  stop(): void {
    this.started = false;
    this.startOnRelease = false;
    this.sync.stop();
    if (this.persistTimer) clearTimeout(this.persistTimer);
    this.persistTimer = null;
    if (this.followUpPull) clearTimeout(this.followUpPull);
    this.followUpPull = null;
  }

  /**
   * Talk to another address (same account, same data): the in-app engine came up, restarted on
   * another port, or the app fell back to the Hub. The store, the lists and what is on screen
   * stay; only the connection is replaced. Releases requests parked by `deferred` and runs a
   * `start()` that was waiting for it. Do not use it for a different account or a fresh engine
   * database (new thread ids): wipe and create a new client for those.
   */
  retarget(target: ClientTarget): void {
    if (target.baseUrl !== undefined) this.api.setBaseUrl(target.baseUrl);
    if (target.token !== undefined) this.api.setToken(target.token);
    if (target.edgeHeaders !== undefined) this.api.setEdgeHeaders(target.edgeHeaders);
    if (target.socketFactory) this.sync.setSocketFactory(target.socketFactory);
    // Another server may be newer or older than the last one.
    this.checkSupported = null;
    this.sendsNewestBody = false;
    this.api.release();
    if (this.sync.isRunning) {
      this.sync.reconnectNow();
      void this.sync.refreshEngineStatus();
      void this.sync.pull();
      this.cache.retryFailed();
      this.outbox.setOnline(true);
    } else if (this.startOnRelease) {
      this.startOnRelease = false;
      void this.start();
    }
  }

  /** Sign out locally: stop syncing and wipe cached data. */
  async wipe(): Promise<void> {
    this.stop();
    await this.outbox.clear();
    this.store.reset();
    this.cache.clear();
    this.accountId = null;
    this.dropLocalCaches();
    this.hydration = null;
    this.checkSupported = null;
    this.sendsNewestBody = false;
    await this.persistence.clear().catch(() => undefined);
  }

  async logout(): Promise<void> {
    try {
      await this.api.auth.logout();
    } catch {
      /* already signed out */
    }
    await this.wipe();
  }

  /**
   * "Check for new mail now": the engine asks the mail provider at once instead of at its next
   * poll — one mailbox, or all of them without an id. Resolves with the ids of the mailboxes
   * being checked as soon as the engine has taken the request; what the check finds arrives
   * through the change feed afterwards. Resolves null, and never rejects, when the server has no
   * such call (a Hub from before it: asked once, then remembered), the mailbox is not known
   * there, or the server could not be reached.
   */
  async checkMail(mailboxId?: ID): Promise<ID[] | null> {
    if (this.checkSupported === false || this.api.held) return null;
    try {
      const r = await this.api.mailboxes.check(mailboxId);
      this.checkSupported = true;
      return r?.mailboxIds ?? [];
    } catch (err) {
      // 404 means "no such route" on an older Hub — or "no such mailbox", unless it is one the
      // server itself told us about.
      const missingRoute = err instanceof ApiError && (err.status === 404 || err.status === 405) && (!mailboxId || this.store.get("mailbox", mailboxId) !== undefined);
      if (missingRoute && this.checkSupported === null) this.checkSupported = false;
      return null;
    }
  }

  /**
   * Pull to refresh. First asks the provider for new mail (`checkMail`, for the list's mailbox
   * or all) and waits at most a moment for that request to be taken; then fetches changes and
   * refreshes the list. Never keeps a spinner longer than `capMs` (default 8 s; the work
   * continues in the background — `timedOut` says the cap hit).
   *
   * `checking`: the mailboxes the engine is checking, or null (older Hub, not answered within
   * the moment, `check: false`). Mail the check finds is not part of this promise: it shows up
   * through the change feed a little later.
   */
  async refresh(query?: ThreadListQuery, opts: { capMs?: number; check?: boolean } = {}): Promise<{ ok: boolean; timedOut: boolean; checking: ID[] | null }> {
    let checking: ID[] | null = null;
    const work = (async () => {
      if (opts.check !== false && this.checkSupported !== false && !this.api.held) {
        const check = this.checkMail(queryMailboxIds(query?.mailbox).length === 1 ? query?.mailbox : undefined).then((ids) => {
          checking = ids;
          // Without a live socket nothing announces what the check finds: look again shortly.
          if (ids && this.started && !this.sync.connection.get().live && !this.followUpPull) {
            this.followUpPull = setTimeout(() => {
              this.followUpPull = null;
              void this.sync.pull();
            }, 2500);
          }
        });
        await Promise.race([check, sleep(300)]);
      }
      const [ok] = await Promise.all([this.sync.pullOk(), query ? this.cache.revalidate(query) : Promise.resolve()]);
      return ok;
    })();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const cap = new Promise<"cap">((resolve) => (timer = setTimeout(() => resolve("cap"), opts.capMs ?? 8000)));
    const result = await Promise.race([work, cap]);
    if (timer) clearTimeout(timer);
    return result === "cap" ? { ok: false, timedOut: true, checking } : { ok: result, timedOut: false, checking };
  }

  // ─────────────────────────────── threads ──

  /** The thread a notification should open here (Message-ID lookup first, then its threadId). */
  resolveNotificationThread(n: Pick<MailNotification, "threadId" | "messageIdHeader">, opts?: ResolveThreadOptions): Promise<ID | undefined> {
    return resolveNotificationThread(this.api, n, opts);
  }

  /**
   * Load (or refresh) a thread's messages into the store. Calls for the same thread share one
   * request. When the messages are already cached (`store.threadMessages(id)`), render them
   * right away: this refreshes them, and the newest message's body is requested alongside
   * instead of after the answer.
   */
  async loadThread(id: ID, signal?: AbortSignal): Promise<ThreadDetail> {
    if (signal?.aborted) throw aborted();
    // A server that sends the newest body inside the detail needs no separate request for it.
    if (!this.sendsNewestBody) this.warmBody(id);
    return join(this.threadFlight(id), signal);
  }

  private threadFlight(id: ID): Flight<ThreadDetail> {
    let f = this.threadFlights.get(id);
    // A flight whose last waiter left is cancelled but stays in the map until it settles:
    // joining it would hand the new caller that cancellation ("That was canceled").
    if (f && !f.ctrl.signal.aborted) return f;
    const ctrl = new AbortController();
    // What the change feed brings while the request is out is newer than its answer.
    const since = this.store.feedMark();
    const promise = this.api.threads
      .get(id, ctrl.signal)
      .then((detail) => {
        this.store.putThreadDetail(detail, since);
        // ThreadDetail.newestBody: exactly what GET /messages/{id}/body would return — it goes
        // straight into the body cache, so the newest message renders without a second request.
        if (detail.newestBody?.messageId) {
          this.sendsNewestBody = true;
          this.acceptBody(this.bodyKey(detail.newestBody.messageId), detail.newestBody);
        }
        this.recentThreads = [id, ...this.recentThreads.filter((x) => x !== id)].slice(0, this.offlineThreads);
        this.threadFetchedAt.set(id, Date.now());
        this.schedulePersist();
        this.warmBody(id);
        return detail;
      })
      .finally(() => {
        if (this.threadFlights.get(id) === flight) this.threadFlights.delete(id);
      });
    promise.catch(() => undefined);
    const flight: Flight<ThreadDetail> = { promise, ctrl, pinned: false, waiters: 0 };
    f = flight;
    this.threadFlights.set(id, f);
    return f;
  }

  /** Request the newest message's body of a thread whose messages are known (no-op when cached). */
  private warmBody(threadId: ID): void {
    const msgs = this.store.threadMessages(threadId);
    const last = msgs?.[msgs.length - 1];
    if (!last) return;
    const key = this.bodyKey(last.id);
    if (this.bodyMem.has(key) || this.bodyFlights.has(key)) return;
    void this.getBody(last.id).catch(() => undefined);
  }

  /**
   * Fetch a thread (and its newest body) ahead of the user opening it: the next / previous row,
   * a hovered row. Cheap to call often: nothing happens when the thread was fetched less than
   * `maxAgeMs` ago (default 60 s) or is being fetched; at most two prefetches run at a time and
   * only the latest few requests are kept. Errors are swallowed.
   */
  prefetchThread(id: ID | undefined | null, opts: { body?: boolean; maxAgeMs?: number } = {}): void {
    if (!id || this.api.held) return;
    const age = Date.now() - (this.threadFetchedAt.get(id) ?? 0);
    if (this.store.hasThreadDetail(id) && age < (opts.maxAgeMs ?? 60_000)) {
      if (opts.body !== false) this.warmBody(id);
      return;
    }
    if (this.threadFlights.has(id)) return;
    this.prefetchQueue = [id, ...this.prefetchQueue.filter((x) => x !== id)].slice(0, 4);
    this.pumpPrefetch();
  }

  private pumpPrefetch(): void {
    while (this.prefetching < 2 && this.prefetchQueue.length) {
      const id = this.prefetchQueue.shift()!;
      this.prefetching++;
      const f = this.threadFlight(id);
      f.pinned = true;
      void f.promise
        .catch(() => undefined)
        .then(() => {
          this.prefetching--;
          this.pumpPrefetch();
        });
    }
  }

  // ─────────────────────────────── bodies ──

  private bodyKey(messageId: ID, remote?: "load" | "block"): string {
    return `${messageId}:${remote ?? "default"}`;
  }

  /** Cached body, if any (memory). */
  peekBody(messageId: ID, remote?: "load" | "block"): MessageBody | undefined {
    return this.bodyMem.get(this.bodyKey(messageId, remote));
  }

  /**
   * A message body, from the fastest place that has it: memory, then the copy saved on this
   * device (also offline), then the server. A saved copy from an earlier session is returned at
   * once and refreshed in the background; `subscribeBody` reports when the fresh one differs
   * (signed image links expire). Calls for the same body share one request.
   */
  async getBody(messageId: ID, remote?: "load" | "block", signal?: AbortSignal): Promise<MessageBody> {
    const key = this.bodyKey(messageId, remote);
    const mem = this.bodyMem.get(key);
    if (mem) {
      this.refreshStaleBody(messageId, remote, key);
      return mem;
    }
    if (signal?.aborted) throw aborted();
    // Ask the server right away; the saved copy usually answers first.
    const net = join(this.bodyFlight(messageId, remote, key), signal);
    if (this.bodyIndexed && !this.bodyOrder.includes(key)) return net;
    net.catch(() => undefined);
    const saved = await this.persistence.get<MessageBody>(PERSIST_KEYS.bodyPrefix + key).catch(() => undefined);
    const now = this.bodyMem.get(key);
    if (now) return now;
    if (!saved) return net;
    this.bodyMem.set(key, saved);
    this.touchBody(key);
    // The request above keeps running without this caller and reports through subscribeBody.
    const f = this.bodyFlights.get(key);
    if (f) f.pinned = true;
    return saved;
  }

  /**
   * Be told whenever the server delivered a body that differs from the cached one: the first
   * copy (also when it came inside a thread detail, before anyone asked for it), a saved copy
   * that was refreshed, a re-rendering after the sender's images were allowed. Not called for a
   * copy read from this device's storage — `getBody` returns that one.
   */
  subscribeBody(messageId: ID, remote: "load" | "block" | undefined, listener: (body: MessageBody) => void): Unsubscribe {
    const key = this.bodyKey(messageId, remote);
    let set = this.bodyListeners.get(key);
    if (!set) {
      set = new Set();
      this.bodyListeners.set(key, set);
    }
    set.add(listener);
    const own = set;
    return () => {
      own.delete(listener);
      if (own.size === 0 && this.bodyListeners.get(key) === own) this.bodyListeners.delete(key);
    };
  }

  /** Fetch a body ahead of time (errors are swallowed). */
  prefetchBody(messageId: ID, remote?: "load" | "block"): void {
    if (this.api.held) return;
    void this.getBody(messageId, remote).catch(() => undefined);
  }

  private bodyFlight(messageId: ID, remote: "load" | "block" | undefined, key: string): Flight<MessageBody> {
    let f = this.bodyFlights.get(key);
    if (f && !f.ctrl.signal.aborted) return f; // see threadFlight
    const ctrl = new AbortController();
    const promise = this.api.messages
      .body(messageId, remote, ctrl.signal)
      .then((body) => this.acceptBody(key, body))
      .finally(() => {
        if (this.bodyFlights.get(key) === flight) this.bodyFlights.delete(key);
      });
    promise.catch(() => undefined);
    const flight: Flight<MessageBody> = { promise, ctrl, pinned: false, waiters: 0 };
    f = flight;
    this.bodyFlights.set(key, f);
    return f;
  }

  /** A copy that came from disk is checked against the server once per session. */
  private refreshStaleBody(messageId: ID, remote: "load" | "block" | undefined, key: string): void {
    if (this.bodyFresh.has(key) || this.bodyFlights.has(key) || this.api.held) return;
    this.bodyFlight(messageId, remote, key).pinned = true;
  }

  /** A body arrived from the server: keep it, save it, and tell whoever is showing this message. */
  private acceptBody(key: string, body: MessageBody): MessageBody {
    this.bodyFresh.add(key);
    const prev = this.bodyMem.get(key);
    if (prev && deepEqual(prev, body)) {
      this.touchBody(key);
      return prev;
    }
    this.bodyMem.set(key, body);
    this.touchBody(key);
    void this.persistence.set(PERSIST_KEYS.bodyPrefix + key, body).catch(() => undefined);
    const set = this.bodyListeners.get(key);
    if (set) for (const l of [...set]) l(body);
    return body;
  }

  /** Move a body to the front of the least-recently-used order and drop what no longer fits. */
  private touchBody(key: string): void {
    if (this.bodyOrder[0] !== key) this.bodyOrder = [key, ...this.bodyOrder.filter((k) => k !== key)];
    this.evictBodies();
  }

  private evictBodies(): void {
    if (this.bodyOrder.length <= this.offlineBodies) return;
    const evicted = this.bodyOrder.splice(this.offlineBodies);
    for (const k of evicted) {
      this.bodyMem.delete(k);
      this.bodyFresh.delete(k);
      void this.persistence.delete(PERSIST_KEYS.bodyPrefix + k).catch(() => undefined);
    }
  }

  /** Learn which bodies earlier sessions left on disk, so they count against the limit too. */
  private indexBodies(): Promise<void> {
    if (this.bodyIndex) return this.bodyIndex;
    this.bodyIndex = (async () => {
      try {
        const keys = await this.persistence.keys(PERSIST_KEYS.bodyPrefix);
        const known = new Set(this.bodyOrder);
        for (const full of keys) {
          const k = full.slice(PERSIST_KEYS.bodyPrefix.length);
          if (!known.has(k)) this.bodyOrder.push(k);
        }
        this.bodyIndexed = true;
        this.evictBodies();
      } catch {
        /* unknown: every lookup tries the disk */
      }
    })();
    return this.bodyIndex;
  }

  /** Drop cached bodies of a sender's messages and reload the ones on screen (their images are allowed now). */
  private refreshBodiesFrom(email: string): void {
    const e = email.toLowerCase();
    // "@example.com" allows a whole domain, subdomains included.
    const domain = e.startsWith("@") ? e.slice(1) : null;
    for (const m of this.store.values("message")) {
      const from = m.from.email.toLowerCase();
      if (domain ? !(from.endsWith("@" + domain) || from.endsWith("." + domain)) : from !== e) continue;
      for (const remote of [undefined, "block", "load"] as const) this.rerenderBody(m.id, remote);
    }
  }

  /**
   * "Pictures in messages" changed (here or on another device): every body that was rendered
   * under the account setting, i.e. not with an explicit "load" or "block", is out of date.
   * Called on every settings change; `bodyImages` is the value the cached bodies were made under.
   */
  private onImagesSetting(): void {
    const next = this.store.getSingleton("settings").remoteImages;
    // Signed out or reset: nothing is cached for this account yet. Restoring the saved store sets
    // the user together with the settings the saved bodies were made under.
    if (!this.store.getSingleton("user")) {
      this.bodyImages = null;
      return;
    }
    const prev = this.bodyImages;
    this.bodyImages = next;
    if (prev !== null && prev !== next) this.rerenderDefaultBodies();
  }

  /** Every cached body rendered under the account setting (no explicit "load" or "block") is out of date. */
  private rerenderDefaultBodies(): void {
    const suffix = this.bodyKey("", undefined); // ":default", see bodyKey
    const keys = new Set([...this.bodyMem.keys(), ...this.bodyOrder, ...this.bodyListeners.keys()]);
    for (const key of keys) if (key.endsWith(suffix)) this.rerenderBody(key.slice(0, -suffix.length), undefined);
  }

  /** A cached body is out of date: drop it, or, while it is on screen, keep it until the new rendering replaces it. */
  private rerenderBody(messageId: ID, remote: "load" | "block" | undefined, waited = false): void {
    const key = this.bodyKey(messageId, remote);
    const out = this.bodyFlights.get(key);
    if (out) {
      // A request already out may bring the old rendering: deal with it once it is back. A request
      // that is out by then was asked after the change.
      if (!waited) void out.promise.catch(() => undefined).then(() => this.rerenderBody(messageId, remote, true));
      return;
    }
    if (!this.bodyListeners.has(key)) {
      if (!this.bodyMem.has(key) && !this.bodyOrder.includes(key)) return;
      this.bodyMem.delete(key);
      this.bodyFresh.delete(key);
      this.bodyOrder = this.bodyOrder.filter((k) => k !== key);
      void this.persistence.delete(PERSIST_KEYS.bodyPrefix + key).catch(() => undefined);
    } else if (!this.api.held) {
      this.bodyFresh.delete(key);
      this.bodyFlight(messageId, remote, key).pinned = true;
    }
  }

  // ─────────────────────────────── persistence ──

  schedulePersist(delay = 1500): void {
    if (this.persistTimer) return;
    this.persistTimer = setTimeout(() => {
      this.persistTimer = null;
      void this.persistNow();
    }, delay);
  }

  /**
   * Save what changed since the last save. The store is written in parts (see PERSIST_KEYS), so
   * a new mail or an opened thread rewrites a few small values instead of the whole cache.
   * Calls while a save runs are folded into one follow-up save. Never rejects.
   */
  persistNow(): Promise<void> {
    if (this.persisting) {
      this.persistAgain = true;
      return this.persisting;
    }
    this.persisting = (async () => {
      do {
        this.persistAgain = false;
        try {
          await this.persistOnce();
        } catch {
          /* quota or private mode — the app still works online */
        }
      } while (this.persistAgain);
    })().finally(() => {
      this.persisting = null;
    });
    return this.persisting;
  }

  private async persistOnce(): Promise<void> {
    const user = this.store.getSingleton("user");
    if (!user) return;
    const P = this.persistence;
    const saved = this.saved;
    const writes: Array<Promise<void>> = [];
    // The manifest describes the parts as they are now, while the writes below run: changes
    // applied meanwhile are newer than the parts, so its cursor must not include them (else a
    // restart would resume after changes the saved parts do not contain). The next save
    // catches up. Read everything it records before the first await.
    const cursor = this.store.cursor;
    const singletons: StoreSnapshot["singletons"] = {
      hub: this.store.getSingleton("hub"),
      user,
      device: this.store.getSingleton("device"),
      settings: this.store.getSingleton("settings"),
      deviceSettings: this.store.getSingleton("deviceSettings"),
      counts: this.store.getSingleton("counts"),
    };
    // Counts are saved without the optimistic part: pending commands re-apply theirs after a restart.
    const counts = this.sync.counts.serverCounts() ?? singletons.counts;

    const collections: CollectionName[] = [];
    for (const name of COLLECTION_NAMES) {
      if (name === "thread" || name === "message" || name === "messageRow") continue;
      collections.push(name);
      const v = this.store.version(name);
      if (saved.collections.get(name) === v) continue;
      writes.push(
        P.set(PERSIST_KEYS.collectionPrefix + name, this.store.list(name)).then(() => {
          saved.collections.set(name, v);
        }),
      );
    }

    const rev = this.cache.pagesRevision;
    const pages = this.cache.exportPages();
    if (rev !== saved.pagesRev) {
      writes.push(
        P.set(PERSIST_KEYS.pages, pages).then(() => {
          saved.pagesRev = rev;
        }),
      );
    }

    const wanted = new Set<ID>();
    for (const p of pages) for (const id of p.ids) wanted.add(id);
    for (const id of this.recentThreads) wanted.add(id);
    const buckets: ThreadSummary[][] = Array.from({ length: THREAD_BUCKETS }, () => []);
    for (const id of wanted) {
      const t = this.store.baseThread(id);
      if (t) buckets[bucketOf(id, THREAD_BUCKETS)]!.push(t);
    }
    buckets.forEach((list, i) => {
      list.sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
      const prev = saved.buckets[i];
      if (prev && sameRefs(prev, list)) return;
      writes.push(
        P.set(PERSIST_KEYS.threadsPrefix + i, list).then(() => {
          saved.buckets[i] = list;
        }),
      );
    });

    const details: ID[] = [];
    const loaded = this.store.threadMessagesMap();
    for (const id of this.recentThreads) {
      const ids = loaded.get(id);
      if (!ids) continue;
      details.push(id);
      const messages = ids.map((m) => this.store.baseMessage(m)).filter((m): m is Message => !!m);
      const prev = saved.details.get(id);
      if (prev && prev.ids === ids && sameRefs(prev.messages, messages)) continue;
      const record: DetailRecord = { ids, messages };
      writes.push(
        P.set(PERSIST_KEYS.detailPrefix + id, record).then(() => {
          saved.details.set(id, record);
        }),
      );
    }

    const results = await Promise.allSettled(writes);
    if (this.saved !== saved) return; // wiped meanwhile
    const failed = results.some((r) => r.status === "rejected");

    // The manifest goes last: it must never point at parts that are not there yet.
    const refs: unknown[] = [singletons.hub, singletons.user, singletons.device, singletons.settings, singletons.deviceSettings, counts];
    const detailsKey = details.join(",");
    const m = saved.manifest;
    if (!failed && (!m || m.cursor !== cursor || m.details !== detailsKey || !sameRefs(m.singletons, refs))) {
      const manifest: Manifest = {
        version: 2,
        cursor,
        userId: user.id,
        singletons: { ...singletons, counts },
        collections,
        buckets: THREAD_BUCKETS,
        details,
        savedAt: Date.now(),
      };
      await P.set(PERSIST_KEYS.snapshot, manifest);
      if (this.saved !== saved) return;
      saved.manifest = { cursor, singletons: refs, details: detailsKey };
    }
    if (failed) return;
    const keep = new Set(details);
    for (const id of [...saved.details.keys()]) {
      if (keep.has(id)) continue;
      saved.details.delete(id);
      void P.delete(PERSIST_KEYS.detailPrefix + id).catch(() => undefined);
    }
    // Left by an earlier session and not wanted any more (beyond the limit, thread gone).
    for (const id of this.diskDetails) if (!keep.has(id)) void P.delete(PERSIST_KEYS.detailPrefix + id).catch(() => undefined);
    this.diskDetails.clear();
  }
}
