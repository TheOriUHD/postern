import type { Change, ClientKind, HubInfo, ID, MailNotification, ServerWsMessage } from "@postern/protocol";
import { ApiError, type ApiClient } from "./api";
import { CountsTracker, type CountsScope } from "./counts";
import { engineStatusFromInfo, sameEngineStatus, type EngineStatus } from "./engine";
import type { EntityStore } from "./store";
import type { ThreadListCache } from "./threadCache";
import { browserSocketFactory, SOCKET_OPEN, type SocketFactory, type SocketLike } from "./transport";
import { Emitter, Observable } from "./util/emitter";
import { stableKey } from "./util/id";

/** WebSocket close codes the Hub uses for ended sessions. */
export const WS_CLOSE_REVOKED = 4001;
export const WS_CLOSE_UNAUTHORIZED = 4401;

export type ConnectionStatus = "idle" | "connecting" | "online" | "offline";

export interface ConnectionState {
  /**
   * "online": the server answers (the last sync worked, or the WebSocket is live).
   * "offline": the device has no network, or the last sync got no answer — see `offlineReason`.
   * "connecting": not known yet. Any later answer from the server clears "offline" at once.
   */
  status: ConnectionStatus;
  /** A bootstrap or changes pull is running. */
  syncing: boolean;
  /** WebSocket is authenticated ("hello" received). Without it changes arrive by polling. */
  live: boolean;
  lastSyncAt: number | null;
  error?: string;
  /** Next reconnect attempt (epoch ms) while disconnected. */
  retryAt?: number;
  /**
   * Why `status` is "offline": "device" (no network on this device), "unreachable" (the server
   * did not answer), "timeout" (it answered too slowly) or "gateway" (an access gateway in
   * front of it turned the request away). Unset otherwise.
   */
  offlineReason?: "device" | "unreachable" | "timeout" | "gateway";
}

export interface PairingRequest {
  claimId: ID;
  deviceName: string;
  client: ClientKind;
  expiresAt: string;
  /** The code the new device used, to compare with what it shows (Hubs from 0.6.3). */
  code?: string;
  /** The new device's key (zero-access): the approving device seals the account key to it. */
  publicKey?: string;
}

export interface SyncEvents {
  notification: MailNotification;
  pairingRequest: PairingRequest;
  /** Claims still waiting for an answer: any other question can close. */
  pairingOpen: ID[];
  /** This device's session was revoked; local data has been wiped. */
  revoked: undefined;
  unauthorized: undefined;
  bootstrapped: undefined;
  changes: Change[];
  /** A changes pull (or bootstrap) finished successfully: the store is up to date with the server. */
  synced: undefined;
  /** The Hub is about to restart into a new version (updating), or won't after all. Apps say
   *  "Your Hub is updating" instead of "offline" while it restarts. */
  hubUpdating: { version: string; updating: boolean };
  /** Zero-access: the Hub says this user's data is locked (it restarted); a device must unlock it. */
  locked: undefined;
  /** Zero-access, device engine: it unlocked the Hub. */
  unlocked: undefined;
  [k: string]: unknown;
}

/** Platform hooks for foreground/online triggers (browser: window events; RN: AppState/NetInfo). */
export interface Lifecycle {
  onOnline(cb: () => void): () => void;
  onOffline(cb: () => void): () => void;
  onForeground(cb: () => void): () => void;
  isOnline(): boolean;
  /** Optional: the app is leaving the foreground (tab hidden, app backgrounded) — a good moment to save. */
  onBackground?(cb: () => void): () => void;
}

/** Lifecycle from browser globals (no-op where they don't exist). */
export function browserLifecycle(): Lifecycle {
  const g = globalThis as unknown as {
    addEventListener?: (t: string, cb: () => void) => void;
    removeEventListener?: (t: string, cb: () => void) => void;
    document?: { visibilityState?: string; addEventListener?: (t: string, cb: () => void) => void; removeEventListener?: (t: string, cb: () => void) => void };
    navigator?: { onLine?: boolean };
  };
  const on = (target: typeof g | typeof g.document | undefined, type: string, cb: () => void) => {
    target?.addEventListener?.(type, cb);
    return () => target?.removeEventListener?.(type, cb);
  };
  return {
    onOnline: (cb) => on(g, "online", cb),
    onOffline: (cb) => on(g, "offline", cb),
    onForeground: (cb) => {
      const vis = () => {
        if (g.document?.visibilityState === "visible") cb();
      };
      const a = on(g.document, "visibilitychange", vis);
      const b = on(g, "focus", cb);
      return () => {
        a();
        b();
      };
    },
    isOnline: () => g.navigator?.onLine !== false,
    onBackground: (cb) => {
      const vis = () => {
        if (g.document?.visibilityState === "hidden") cb();
      };
      const a = on(g.document, "visibilitychange", vis);
      const b = on(g, "pagehide", cb);
      return () => {
        a();
        b();
      };
    },
  };
}

export interface SyncEngineOptions {
  api: ApiClient;
  store: EntityStore;
  cache?: ThreadListCache;
  socketFactory?: SocketFactory;
  lifecycle?: Lifecycle;
  pingIntervalMs?: number;
  reconnectMinMs?: number;
  reconnectMaxMs?: number;
  /** Page size for /sync/changes. */
  changesLimit?: number;
  /** While the WebSocket is not live, pull changes this often (default 45 s; 0 turns polling off). */
  pollIntervalMs?: number;
  /** A ping without a pong for this long means the socket is dead (default 10 s). */
  pongTimeoutMs?: number;
  /** Called after state changed and should be persisted (debounced by the caller). */
  onPersist?: () => void;
  /** Called when the Hub reports the outbox is reachable again etc. */
  onOnlineChange?: (online: boolean) => void;
}

/**
 * Keeps the EntityStore in sync with the Hub:
 * bootstrap → /sync/changes loop driven by WebSocket hints, 410 → re-bootstrap,
 * reconnect with backoff, ping every 30 s, foreground/online triggers.
 */
export class SyncEngine {
  readonly events = new Emitter<SyncEvents>();
  readonly connection = new Observable<ConnectionState>({ status: "idle", syncing: false, live: false, lastSyncAt: null });
  private api: ApiClient;
  private store: EntityStore;
  private cache?: ThreadListCache;
  private socketFactory: SocketFactory;
  private lifecycle?: Lifecycle;
  private pingIntervalMs: number;
  private reconnectMinMs: number;
  private reconnectMaxMs: number;
  private changesLimit: number;
  private onPersist?: () => void;
  private onOnlineChange?: (online: boolean) => void;

  private pollIntervalMs: number;
  private pongTimeoutMs: number;

  private socket: SocketLike | null = null;
  private pingTimer: ReturnType<typeof setInterval> | null = null;
  private pongTimer: ReturnType<typeof setTimeout> | null = null;
  private pollTimer: ReturnType<typeof setInterval> | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private countsTimer: ReturnType<typeof setTimeout> | null = null;
  private attempts = 0;
  private running = false;
  private pulling: Promise<boolean> | null = null;
  private again = false;
  private catchUp: number | null = null;
  private countsScope: CountsScope = {};
  private countsScopeKey = stableKey({});
  private countsInflight: Promise<void> | null = null;
  private countsAgain = false;
  private countsLoaded = false;
  private optimisticCounts: CountsTracker;
  /** Did the server answer the last time we asked? null: not known (yet / any more). */
  private reachable: boolean | null = null;
  /**
   * Zero-access: the Hub said this user's data is locked (it restarted). Until it is unlocked,
   * nothing reloads by itself (focus, reconnect, polling): every request would only answer 423,
   * and the lists would flash between loading and "locked".
   */
  private lockedNow = false;
  private deviceOnline = true;
  private offlineReason: ConnectionState["offlineReason"];
  private unsubs: Array<() => void> = [];
  private apiUnsub: (() => void) | null = null;
  /** /info was applied (by the app or by start()) — start() doesn't fetch it again. */
  private infoApplied = false;
  private helloSeen = false;
  private infoInflight: Promise<void> | null = null;

  constructor(opts: SyncEngineOptions) {
    this.api = opts.api;
    this.store = opts.store;
    this.cache = opts.cache;
    this.socketFactory = opts.socketFactory ?? browserSocketFactory;
    this.lifecycle = opts.lifecycle;
    this.pingIntervalMs = opts.pingIntervalMs ?? 30_000;
    this.reconnectMinMs = opts.reconnectMinMs ?? 1000;
    this.reconnectMaxMs = opts.reconnectMaxMs ?? 30_000;
    this.changesLimit = opts.changesLimit ?? 1000;
    this.pollIntervalMs = opts.pollIntervalMs ?? 45_000;
    this.pongTimeoutMs = opts.pongTimeoutMs ?? 10_000;
    this.onPersist = opts.onPersist;
    this.onOnlineChange = opts.onOnlineChange;
    this.optimisticCounts = new CountsTracker(this.store, { requestRefresh: () => this.scheduleCounts() });
  }

  /** Sidebar counts: the server's answer plus the user's own pending actions (see CountsTracker). */
  get counts(): CountsTracker {
    return this.optimisticCounts;
  }

  /** Use another WebSocket factory from the next connect on (the server address changed). */
  setSocketFactory(factory: SocketFactory): void {
    this.socketFactory = factory;
  }

  private patch(p: Partial<ConnectionState>): void {
    const prev = this.connection.get();
    const next: ConnectionState = { ...prev, ...p };
    if (!("status" in p)) next.status = this.status(next.live);
    if (next.status === "offline") next.offlineReason = this.deviceOnline ? (this.offlineReason ?? "unreachable") : "device";
    else delete next.offlineReason;
    for (const k of Object.keys(next) as Array<keyof ConnectionState>) if (next[k] === undefined) delete (next as Partial<ConnectionState>)[k];
    const keys = new Set([...Object.keys(prev), ...Object.keys(next)]) as Set<keyof ConnectionState>;
    let same = true;
    for (const k of keys) if (prev[k] !== next[k]) same = false;
    if (!same) this.connection.set(next);
  }

  /** One word for where the connection stands (see ConnectionState.status). */
  private status(live: boolean): ConnectionStatus {
    if (!this.running) return "idle";
    if (!this.deviceOnline) return "offline";
    if (live || this.reachable === true) return "online";
    if (this.reachable === false) return "offline";
    return "connecting";
  }

  /** The server answered something: whatever said "offline" is over. */
  private noteReachable(): void {
    if (this.reachable === true) return;
    const wasOffline = this.reachable === false;
    this.reachable = true;
    this.offlineReason = undefined;
    if (!this.running) return;
    this.patch({});
    if (!wasOffline) return;
    this.onOnlineChange?.(true);
    if (!this.socket) this.reconnectNow();
    if (this.lockedNow) return;
    void this.pull();
    this.cache?.retryFailed();
  }

  /** The Hub said this user's data is locked; see `markUnlocked`. */
  get locked(): boolean {
    return this.lockedNow;
  }

  /** The data was unlocked (by this device or another): load what failed while it was locked. */
  markUnlocked(): void {
    const was = this.lockedNow;
    this.lockedNow = false;
    if (!this.running) return;
    void this.pull();
    if (!was) return;
    this.cache?.retryFailed();
    this.cache?.revalidateActive();
    void this.refreshCounts();
  }

  get isRunning(): boolean {
    return this.running;
  }

  /** Start syncing. Uses the store's cursor (restored from persistence) when present. */
  async start(): Promise<void> {
    if (this.running) return;
    this.running = true;
    this.reachable = null;
    this.deviceOnline = true;
    if (this.lifecycle) {
      this.unsubs.push(
        this.lifecycle.onOnline(() => this.handleOnline()),
        this.lifecycle.onOffline(() => this.handleOffline()),
        this.lifecycle.onForeground(() => this.handleForeground()),
      );
      this.deviceOnline = this.lifecycle.isOnline();
    }
    // Any answered request (also the UI's own) proves the server is there again.
    const reach = this.api.events.on("reachable", () => this.noteReachable());
    const lock = this.api.events.on("locked", () => {
      this.lockedNow = true;
    });
    this.apiUnsub = () => {
      reach();
      lock();
    };
    this.patch({});
    this.connect();
    this.startPoll();
    if (!this.infoApplied) void this.refreshEngineStatus();
    // One path for the first sync (bootstrap without a cached user, changes otherwise): the
    // socket's "hello" arriving meanwhile joins it instead of starting a second bootstrap.
    const resumed = this.store.cursor > 0;
    await this.pullOk();
    if (resumed) void this.refreshSettings();
    if (!this.countsLoaded && !this.countsInflight) void this.refreshCounts();
  }

  /**
   * A resumed session only hears about settings that were changed. A default that changed with a
   * Hub update is no change, so the cached copy would keep the old value: read them once.
   */
  private async refreshSettings(): Promise<void> {
    try {
      const s = await this.api.settings.get();
      this.store.applySettings(s);
    } catch {
      // Offline or locked: the cached settings stay until the next start.
    }
  }

  stop(): void {
    this.running = false;
    this.lockedNow = false;
    this.infoApplied = false;
    this.helloSeen = false;
    this.countsLoaded = false;
    for (const u of this.unsubs) u();
    this.unsubs = [];
    this.halt();
    if (this.countsTimer) clearTimeout(this.countsTimer);
    this.countsTimer = null;
    this.patch({ status: "idle", live: false, retryAt: undefined });
  }

  /** Close the socket and stop every timer that would talk to the server. */
  private halt(): void {
    this.disconnect();
    if (this.pollTimer) clearInterval(this.pollTimer);
    this.pollTimer = null;
    this.apiUnsub?.();
    this.apiUnsub = null;
  }

  /** No WebSocket (blocked by a proxy, still reconnecting): fetch changes on a timer instead. */
  private startPoll(): void {
    if (this.pollTimer || this.pollIntervalMs <= 0) return;
    this.pollTimer = setInterval(() => {
      if (!this.running || !this.deviceOnline || this.lockedNow || this.connection.get().live) return;
      void this.pull();
    }, this.pollIntervalMs);
  }

  /** Full snapshot download; replaces app state (thread lists are revalidated). */
  async bootstrap(): Promise<void> {
    this.patch({ syncing: true });
    try {
      const b = await this.api.sync.bootstrap();
      const prevUser = this.store.getSingleton("user");
      const sameUser = !!prevUser && prevUser.id === b.user.id;
      if (prevUser && !sameUser) {
        this.store.reset();
        this.cache?.clear();
      }
      this.store.applyBootstrap(b);
      // An engine may serve its own info in the bootstrap; a Hub's (mode "hub") says nothing about the link.
      if (b.hub?.mode === "engine") this.applyInfo(b.hub);
      // A re-bootstrap (expired cursor) means changes were missed: loaded lists start over.
      // Lists loading alongside a first bootstrap already hold fresh server data.
      if (sameUser) this.cache?.invalidate({ replace: true });
      this.events.emit("bootstrapped", undefined);
      this.reachable = true;
      this.patch({ lastSyncAt: Date.now(), error: undefined });
      await this.pullOnce(false);
      this.onPersist?.();
    } finally {
      this.patch({ syncing: false });
    }
  }

  /** Fetch and apply all changes since the store's cursor. Concurrent calls coalesce. Never rejects. */
  pull(): Promise<void> {
    return this.pullOk().then(() => undefined);
  }

  /**
   * Like `pull()`, and says whether it worked: true when a pull that started after this call
   * finished successfully (the store has everything the server had at that moment), false when
   * it failed (offline, server error). Never rejects.
   */
  pullOk(): Promise<boolean> {
    if (this.pulling) {
      this.again = true;
      return this.pulling;
    }
    this.pulling = (async () => {
      this.patch({ syncing: true });
      let ok = true;
      try {
        do {
          this.again = false;
          await this.pullOnce();
        } while (this.again);
      } catch (err) {
        ok = false;
        this.handleSyncError(err);
      } finally {
        this.patch({ syncing: false });
      }
      return ok;
    })().finally(() => {
      this.pulling = null;
    });
    return this.pulling;
  }

  /**
   * Bring the store up to `cursor`. A pull that is already running usually gets there by itself;
   * only when it ends short of it is another one started (no request per WebSocket hint).
   */
  private pullTo(cursor: number): void {
    if (!this.pulling) {
      void this.pull();
      return;
    }
    if (this.catchUp !== null) {
      this.catchUp = Math.max(this.catchUp, cursor);
      return;
    }
    this.catchUp = cursor;
    void this.pulling.then(() => {
      const want = this.catchUp ?? 0;
      this.catchUp = null;
      if (this.running && this.store.cursor < want) void this.pull();
    });
  }

  private async pullOnce(allowBootstrap = true): Promise<void> {
    let cursor = this.store.cursor;
    if (allowBootstrap && !this.store.getSingleton("user")) {
      await this.bootstrap();
      return;
    }
    for (;;) {
      let page;
      try {
        page = await this.api.sync.changes(cursor, this.changesLimit);
      } catch (err) {
        if (allowBootstrap && (ApiError.is(err, "gone") || (err instanceof ApiError && err.status === 410))) {
          await this.bootstrap();
          return;
        }
        throw err;
      }
      this.applyChanges(page.changes, page.cursor);
      cursor = page.cursor;
      if (!page.hasMore) break;
    }
    this.reachable = true;
    this.offlineReason = undefined;
    this.patch({ lastSyncAt: Date.now(), error: undefined });
    this.events.emit("synced", undefined);
  }

  private applyChanges(changes: Change[], cursor: number): void {
    const counted = ["thread", "message", "folder", "mailbox"] as const;
    const before = counted.map((n) => this.store.version(n));
    this.store.applyChanges(changes, cursor);
    // Counts can only have moved if something they are made of did. An echo of what the store
    // already shows (our own command, a body that was fetched) is not a reason to ask again.
    let countsDirty = counted.some((n, i) => this.store.version(n) !== before[i]);
    for (const c of changes) {
      if (c.entity === "invalidate") {
        const data = (c.data ?? {}) as { mailboxId?: ID };
        if (c.id === "threads") {
          this.cache?.invalidate({ mailboxId: data.mailboxId });
          countsDirty = true;
        } else if (c.id === "counts") countsDirty = true;
      } else if (c.entity === "split") {
        // A split's query or placement changed (here or on another device): its list (inbox tab
        // or saved search "saved:<id>") holds other conversations now, and its count moved.
        const id = c.id;
        this.cache?.invalidate({ replace: true, match: (q) => q.view === `saved:${id}` || q.split === id });
        countsDirty = true;
      } else if (c.entity === "device" && c.op === "delete" && c.id === this.store.getSingleton("device")?.id) {
        void this.handleRevoked();
        return;
      }
    }
    if (changes.length) {
      this.events.emit("changes", changes);
      this.onPersist?.();
    }
    if (countsDirty) this.scheduleCounts();
  }

  private handleSyncError(err: unknown): void {
    if (err instanceof ApiError && err.code === "unauthorized") {
      this.events.emit("unauthorized", undefined);
      this.patch({ error: "Signed out" });
      return;
    }
    const message = err instanceof Error ? err.message : String(err);
    if (err instanceof ApiError && err.isNetwork) {
      this.reachable = false;
      this.offlineReason = err.code === "timeout" ? "timeout" : err.code === "gateway" ? "gateway" : "unreachable";
      this.patch({ error: message });
      // A socket that still looks open may be just as dead: find out now, not at the next ping.
      this.checkSocket();
      return;
    }
    this.patch({ error: message });
  }

  // ─────────────────────────────── engine status ──

  /**
   * Record `/info` from the server the client talks to. In engine mode this sets the
   * store's `engineStatus` (Hub reachability + queued changes); otherwise clears it.
   * Apps that fetch /info themselves at launch pass it here so start() doesn't refetch.
   */
  applyInfo(info: HubInfo): void {
    this.infoApplied = true;
    // The same document the bootstrap carries as "hub": a resumed session (cursor, no bootstrap) learns
    // what an updated Hub offers now (capabilities, version) without signing in again.
    const cur = this.store.getSingleton("hub");
    if (cur && JSON.stringify(cur) !== JSON.stringify(info)) this.store.setSingleton("hub", info);
    const next = engineStatusFromInfo(info);
    const prev = this.store.getSingleton("engineStatus");
    if (next && prev?.lastSyncAt && !next.lastSyncAt) next.lastSyncAt = prev.lastSyncAt;
    this.setEngineStatus(next);
  }

  /**
   * The app is fetching `/info` itself (MailClient.boot): use its answer instead of asking again.
   * When it resolves null (no answer) the next connect asks.
   */
  adoptInfo(info: Promise<HubInfo | null>): void {
    this.infoApplied = true;
    void info.then(
      (i) => {
        if (i) this.applyInfo(i);
        else this.infoApplied = false;
      },
      () => {
        this.infoApplied = false;
      },
    );
  }

  /** Re-read /info (engine status). Errors are ignored — the status stays as it was. */
  refreshEngineStatus(): Promise<void> {
    if (this.infoInflight) return this.infoInflight;
    this.infoInflight = (async () => {
      try {
        this.applyInfo(await this.api.info());
      } catch {
        /* the next engine.status message or reconnect tells us */
      }
    })().finally(() => {
      this.infoInflight = null;
    });
    return this.infoInflight;
  }

  private setEngineStatus(next: EngineStatus | null): void {
    if (sameEngineStatus(this.store.getSingleton("engineStatus"), next)) return;
    this.store.setSingleton("engineStatus", next);
  }

  // ─────────────────────────────── counts ──

  /**
   * Which counts the UI shows (space / mailbox filter). Fetches them unless counts for this very
   * scope are already loaded or on their way.
   */
  setCountsScope(scope: CountsScope): void {
    const key = stableKey(scope);
    if (key === this.countsScopeKey) {
      if (!this.countsLoaded && !this.countsInflight) void this.refreshCounts();
      return;
    }
    this.countsScope = scope;
    this.countsScopeKey = key;
    this.countsLoaded = false;
    this.optimisticCounts.setScope(scope);
    void this.refreshCounts();
  }

  scheduleCounts(delay = 350): void {
    if (this.countsTimer) return;
    this.countsTimer = setTimeout(() => {
      this.countsTimer = null;
      void this.refreshCounts();
    }, delay);
  }

  /**
   * Fetch `/counts` for the current scope. One request at a time: a call while one is running
   * makes it run once more when it ends, so answers can't arrive out of order and a burst of
   * changes costs at most two requests. Never rejects.
   */
  refreshCounts(): Promise<void> {
    if (this.countsInflight) {
      this.countsAgain = true;
      return this.countsInflight;
    }
    this.countsInflight = (async () => {
      do {
        this.countsAgain = false;
        const scope = this.countsScope;
        const key = this.countsScopeKey;
        const startedAt = this.optimisticCounts.begin();
        try {
          const counts = await this.api.counts(scope);
          if (key !== this.countsScopeKey) {
            // The scope changed while this ran: the answer is for a view nobody looks at.
            this.countsAgain = true;
            continue;
          }
          this.countsLoaded = true;
          this.optimisticCounts.setServer(counts, startedAt);
        } catch {
          /* counts are cosmetic; the next change or reconnect asks again */
          this.countsAgain = false;
        }
      } while (this.countsAgain);
    })().finally(() => {
      this.countsInflight = null;
    });
    return this.countsInflight;
  }

  // ─────────────────────────────── WebSocket ──

  private connect(): void {
    if (!this.running || this.socket) return;
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.patch({ retryAt: undefined });
    let ws: SocketLike;
    try {
      ws = this.socketFactory(this.api.wsUrl());
    } catch (err) {
      this.scheduleReconnect();
      this.patch({ error: err instanceof Error ? err.message : String(err) });
      return;
    }
    this.socket = ws;
    ws.onopen = () => {
      // A socket replaced before it opened (retarget, reconnect) must not get the token.
      if (this.socket !== ws) return;
      const token = this.api.token;
      if (token) ws.send(JSON.stringify({ type: "auth", token }));
      this.startPing();
    };
    ws.onmessage = (ev) => {
      let msg: ServerWsMessage;
      try {
        msg = JSON.parse(String(ev.data)) as ServerWsMessage;
      } catch {
        return;
      }
      this.handleMessage(msg);
    };
    ws.onclose = (ev) => {
      if (this.socket !== ws) return;
      this.socket = null;
      this.stopPing();
      // A working connection went away: whether the server still answers is open again.
      if (this.connection.get().live && this.reachable === true) this.reachable = null;
      this.patch({ live: false });
      // 4001 = session revoked, 4401 = unauthorized: signed out — never reconnect-loop on these.
      if (ev?.code === WS_CLOSE_REVOKED) {
        void this.handleRevoked();
        return;
      }
      if (ev?.code === WS_CLOSE_UNAUTHORIZED) {
        this.running = false;
        this.halt();
        this.events.emit("unauthorized", undefined);
        return;
      }
      if (this.running) this.scheduleReconnect();
    };
    ws.onerror = () => {
      /* onclose follows */
    };
  }

  private handleMessage(msg: ServerWsMessage): void {
    switch (msg.type) {
      case "hello":
        this.attempts = 0;
        this.reachable = true;
        this.offlineReason = undefined;
        this.onOnlineChange?.(true);
        this.patch({ live: true, error: undefined, retryAt: undefined });
        if (msg.locked) {
          // Nothing loads while the data is locked; "account.unlocked" (or markUnlocked) resumes.
          this.lockedNow = true;
          this.helloSeen = true;
          if (!this.infoApplied) void this.refreshEngineStatus();
          this.events.emit("locked", undefined);
          break;
        }
        if (this.lockedNow) {
          // Unlocked while the socket was away (another device): load everything again.
          this.helloSeen = true;
          this.markUnlocked();
          if (!this.infoApplied) void this.refreshEngineStatus();
          break;
        }
        // Whatever failed while we were away is tried again now.
        this.cache?.retryFailed();
        if (!this.store.getSingleton("user")) {
          // The first bootstrap may already be running (start()); it brings everything.
          if (!this.pulling) void this.pull();
        } else if (msg.cursor > this.store.cursor) this.pullTo(msg.cursor);
        // Nothing changed on the server: only lists that have not been refreshed for a while.
        else this.cache?.revalidateActive({ minAgeMs: 10_000 });
        if (!this.countsLoaded) void this.refreshCounts();
        if (!this.infoApplied) void this.refreshEngineStatus();
        // Reconnected: the Hub may have restarted into a new version (new capabilities), and a device
        // engine's engine.status messages may have been missed meanwhile.
        if (this.helloSeen) void this.refreshEngineStatus();
        this.helloSeen = true;
        break;
      case "engine.status": {
        const lastSyncAt = msg.lastSyncAt ?? this.store.getSingleton("engineStatus")?.lastSyncAt;
        this.setEngineStatus({
          hubOnline: msg.hubOnline !== false,
          pendingChanges: Math.max(0, Number(msg.pendingChanges) || 0),
          ...(lastSyncAt ? { lastSyncAt } : {}),
        });
        break;
      }
      case "changes":
        if (msg.cursor > this.store.cursor) this.pullTo(msg.cursor);
        break;
      case "notification":
        this.events.emit("notification", msg.notification);
        break;
      case "pairing.request":
        this.events.emit("pairingRequest", { claimId: msg.claimId, deviceName: msg.deviceName, client: msg.client, expiresAt: msg.expiresAt, code: msg.code, publicKey: msg.publicKey });
        break;
      case "pairing.open":
        this.events.emit("pairingOpen", msg.claimIds);
        break;
      case "session.revoked":
        void this.handleRevoked();
        break;
      case "account.locked":
        this.lockedNow = true;
        this.events.emit("locked", undefined);
        break;
      case "account.unlocked":
        this.events.emit("unlocked", undefined);
        this.markUnlocked();
        break;
      case "hub.updating": {
        const hub = this.store.getSingleton("hub");
        if (hub) this.store.setSingleton("hub", { ...hub, updating: msg.updating });
        this.events.emit("hubUpdating", { version: msg.version, updating: msg.updating });
        break;
      }
      case "pong":
        if (this.pongTimer) clearTimeout(this.pongTimer);
        this.pongTimer = null;
        break;
      case "error":
        if (msg.code === "unauthorized") {
          this.events.emit("unauthorized", undefined);
          this.running = false;
          this.halt();
        }
        break;
    }
  }

  private startPing(): void {
    this.stopPing();
    this.pingTimer = setInterval(() => this.checkSocket(), this.pingIntervalMs);
  }

  private stopPing(): void {
    if (this.pingTimer) clearInterval(this.pingTimer);
    this.pingTimer = null;
    if (this.pongTimer) clearTimeout(this.pongTimer);
    this.pongTimer = null;
  }

  /**
   * Ping now and expect the pong within `pongTimeoutMs`; otherwise the connection is dead even
   * if the OS hasn't noticed (sleep / wake, a proxy that dropped it) and we reconnect.
   */
  private checkSocket(): void {
    const ws = this.socket;
    if (!ws || ws.readyState !== SOCKET_OPEN) return;
    try {
      ws.send(JSON.stringify({ type: "ping" }));
    } catch {
      this.reconnectNow();
      return;
    }
    if (this.pongTimer) return;
    // A pong clears this timer; if it fires, none came.
    this.pongTimer = setTimeout(() => {
      this.pongTimer = null;
      if (this.socket === ws) this.reconnectNow();
    }, this.pongTimeoutMs);
  }

  /** Backoff: min · 2^n, capped, with ±20 % jitter. */
  backoffDelay(attempt: number): number {
    const base = Math.min(this.reconnectMaxMs, this.reconnectMinMs * 2 ** attempt);
    return Math.round(base * (0.8 + Math.random() * 0.4));
  }

  private scheduleReconnect(): void {
    if (this.reconnectTimer || !this.running) return;
    const delay = this.backoffDelay(this.attempts++);
    this.patch({ retryAt: Date.now() + delay });
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      this.connect();
    }, delay);
  }

  private disconnect(): void {
    this.stopPing();
    if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
    this.reconnectTimer = null;
    const ws = this.socket;
    this.socket = null;
    if (ws) {
      ws.onopen = null;
      ws.onclose = null;
      ws.onmessage = null;
      try {
        ws.close(1000, "bye");
      } catch {
        /* ignore */
      }
    }
  }

  /** Drop the socket and reconnect immediately (foreground, network change). */
  reconnectNow(): void {
    if (!this.running) return;
    this.attempts = 0;
    this.disconnect();
    if (this.connection.get().live) {
      if (this.reachable === true) this.reachable = null;
      this.patch({ live: false });
    }
    this.connect();
  }

  private handleOnline(): void {
    this.deviceOnline = true;
    this.reachable = null;
    this.offlineReason = undefined;
    this.onOnlineChange?.(true);
    this.patch({});
    if (!this.connection.get().live) this.reconnectNow();
    if (this.lockedNow) return;
    void this.pull();
    // Lists and pages that failed while offline load again by themselves.
    this.cache?.retryFailed();
  }

  private handleOffline(): void {
    this.deviceOnline = false;
    this.onOnlineChange?.(false);
    this.patch({ live: false });
  }

  private handleForeground(): void {
    if (!this.running) return;
    if (!this.socket || !this.connection.get().live) this.reconnectNow();
    // The socket may have died while the app slept: ask now instead of at the next ping.
    else this.checkSocket();
    if (this.lockedNow) return;
    const last = this.connection.get().lastSyncAt ?? 0;
    void this.pull();
    this.cache?.retryFailed();
    if (Date.now() - last > 60_000) this.cache?.revalidateActive();
  }

  private async handleRevoked(): Promise<void> {
    this.running = false;
    this.halt();
    this.store.reset();
    this.cache?.clear();
    this.patch({ status: "idle", live: false });
    this.events.emit("revoked", undefined);
  }
}
