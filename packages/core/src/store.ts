import type {
  AccountSettings,
  Bootstrap,
  Change,
  Contact,
  Counts,
  Device,
  DeviceSettings,
  Draft,
  Folder,
  FolderPref,
  HubInfo,
  ID,
  Identity,
  LibrarySignature,
  Mailbox,
  Mark,
  Message,
  OutboxItem,
  Rule,
  Sender,
  Space,
  Split,
  Tag,
  Template,
  ThreadDetail,
  ThreadSummary,
  User,
} from "@postern/protocol";
import { DEFAULT_ACCOUNT_SETTINGS, DEFAULT_DEVICE_SETTINGS } from "@postern/protocol";
import type { EngineStatus } from "./engine";
import type { Unsubscribe } from "./util/emitter";
import { shareStructure } from "./util/equal";

/** Collections kept as id → entity maps. */
export interface Collections {
  mailbox: Mailbox;
  folder: Folder;
  identity: Identity;
  signature: LibrarySignature;
  space: Space;
  tag: Tag;
  rule: Rule;
  split: Split;
  template: Template;
  draft: Draft;
  outbox: OutboxItem;
  contact: Contact;
  thread: ThreadSummary;
  message: Message;
  /**
   * Rows of message lists (conversations off: `unit=message`), keyed by message id. Their `id`
   * is still the conversation. Kept for the lists on screen only, never saved.
   */
  messageRow: ThreadSummary;
  /** Direct mode control plane (stored as-is; thread state keeps being computed server-side). */
  mark: Mark;
  sender: Sender;
  folderPref: FolderPref;
}
export type CollectionName = keyof Collections;

export interface Singletons {
  hub: HubInfo | null;
  user: User | null;
  device: Device | null;
  settings: AccountSettings;
  deviceSettings: DeviceSettings;
  counts: Counts | null;
  cursor: number;
  /**
   * Engine mode only (offline-first, DIRECT-MODE.md §11): Hub reachability and queued
   * changes, from the engine's `/info` and `engine.status` messages. null otherwise.
   * Not persisted — it describes the live link.
   */
  engineStatus: EngineStatus | null;
}
export type SingletonName = keyof Singletons;

export type StoreKey = CollectionName | SingletonName | "threadMessages";

const COLLECTIONS: CollectionName[] = [
  "mailbox",
  "folder",
  "identity",
  "signature",
  "space",
  "tag",
  "rule",
  "split",
  "template",
  "draft",
  "outbox",
  "contact",
  "thread",
  "message",
  "messageRow",
  "mark",
  "sender",
  "folderPref",
];

/** Every collection name, in a fixed order (persistence iterates over it). */
export const COLLECTION_NAMES: readonly CollectionName[] = COLLECTIONS;

/** Optimistic overlay: a pending local mutation re-applied on top of server state until confirmed. */
export interface Overlay {
  id: string;
  threadIds: ID[];
  messageIds?: ID[];
  thread?: (t: ThreadSummary) => ThreadSummary | null;
  /** Applied to messages listed in messageIds and to every message of threadIds. */
  message?: (m: Message) => Message | null;
}

export interface StoreChange {
  keys: Set<StoreKey>;
  /** Thread ids whose visible summary changed (upserted, patched or removed). */
  threadIds: Set<ID>;
  /** Changes came from a full bootstrap / reset. */
  reset: boolean;
  /** Ids whose visible entity changed (added, replaced or removed), per collection. */
  entityIds: Partial<Record<CollectionName, Set<ID>>>;
  /**
   * Subset of `threadIds` that changed through change-feed entries (`applyChanges`), as opposed
   * to list / detail fetches and optimistic overlays.
   */
  feedThreadIds: Set<ID>;
  /** Threads whose loaded message list, or one of its messages, changed. */
  threadMessageIds: Set<ID>;
  /** The visible summary before this change for every id in `threadIds` (undefined: it did not exist). */
  previousThreads: Map<ID, ThreadSummary | undefined>;
}

/** Why an optimistic overlay went away. */
export type OverlayRemoval = "confirmed" | "rollback";

/** Fired inside the store transaction that adds or removes an optimistic overlay. */
export interface OverlayEvent {
  id: string;
  phase: "add" | "remove";
  /** Only for "remove": the server applied it ("confirmed") or it was undone / rejected ("rollback"). */
  reason?: OverlayRemoval;
  /** Visible thread summaries before and after (threads the overlay touches). */
  threads: Array<{ id: ID; before?: ThreadSummary; after?: ThreadSummary }>;
}

export interface StoreSnapshot {
  version: 1;
  cursor: number;
  userId: ID | null;
  singletons: Omit<Singletons, "cursor" | "engineStatus">;
  collections: Partial<Record<CollectionName, unknown[]>>;
  threadMessages: Array<[ID, ID[]]>;
}

/** A value derived from the store for `useSyncExternalStore(sel.subscribe, sel.getSnapshot)`. */
export interface Selection<T> {
  /** Calls `listener` only when the selected value changed (per `isEqual`). */
  subscribe: (listener: () => void) => Unsubscribe;
  /** The current value; the same reference until it changes. */
  getSnapshot: () => T;
}

export interface SelectOptions<T> {
  /** Store keys the selector reads. Omit to re-check after every store change. */
  keys?: StoreKey[];
  /** Equality of two selected values (default Object.is). Use `shallowEqual` for derived arrays/objects. */
  isEqual?: (a: T, b: T) => boolean;
}

type Maps = { [K in CollectionName]: Map<ID, Collections[K]> };

const EMPTY_MESSAGES: Message[] = [];
/** Change-feed marks kept for threads and messages (see `feedMark`). */
const FEED_MARKS = 5000;

function newChange(): StoreChange {
  return { keys: new Set(), threadIds: new Set(), reset: false, entityIds: {}, feedThreadIds: new Set(), threadMessageIds: new Set(), previousThreads: new Map() };
}

function safely(fn: () => void): void {
  try {
    fn();
  } catch (err) {
    console.error("[postern] store listener failed", err);
  }
}

/**
 * Normalized client-side store.
 *
 * Identity rules (what makes fine-grained React subscriptions cheap):
 * - An entity keeps its object identity until its content changes: writing a deep-equal value
 *   is a no-op and notifies nobody; a changed value reuses every unchanged nested array/object.
 * - `all(name)` returns an immutable Map that is replaced only when that collection changed.
 * - Listeners run once per transaction, after every write of it, each at most once.
 */
export class EntityStore {
  private maps: Maps;
  /** Immutable copies handed out by all(); dropped when the collection changes, rebuilt on demand. */
  private views: Partial<Record<CollectionName, ReadonlyMap<ID, unknown>>> = {};
  private versions = {} as Record<CollectionName, number>;
  private base = { thread: new Map<ID, ThreadSummary>(), message: new Map<ID, Message>() };
  private overlays: Overlay[] = [];
  private overlayThreads = new Map<string, Set<ID>>();
  private single: Singletons = {
    hub: null,
    user: null,
    device: null,
    settings: { ...DEFAULT_ACCOUNT_SETTINGS },
    deviceSettings: { ...DEFAULT_DEVICE_SETTINGS },
    counts: null,
    cursor: 0,
    engineStatus: null,
  };
  private threadMsgs: ReadonlyMap<ID, ID[]> = new Map();
  private threadMsgCache = new Map<ID, Message[]>();
  private listeners = new Map<StoreKey, Set<() => void>>();
  private entityListeners = new Map<CollectionName, Map<ID, Set<() => void>>>();
  private threadMsgListeners = new Map<ID, Set<() => void>>();
  private anyListeners = new Set<() => void>();
  private changeListeners = new Set<(c: StoreChange) => void>();
  private overlayListeners = new Set<(e: OverlayEvent) => void>();
  private pending: StoreChange | null = null;
  /** Goes up with every write (also inside a transaction, before listeners run). */
  private writes = 0;
  private queued = new Set<() => void>();
  private depth = 0;
  private flushing = false;
  private feed = false;
  private rev = 0;
  /**
   * When the change feed last brought a thread or message ("thread:<id>", "message:<id>"; a
   * counter, not a time), whether or not it changed what is shown: a thread fetch that left
   * before that is older than the store for it (`putThreadDetail`).
   */
  private feedSeq = 0;
  private feedAt = new Map<string, number>();

  constructor() {
    const maps = {} as Record<CollectionName, Map<ID, unknown>>;
    for (const c of COLLECTIONS) {
      maps[c] = new Map();
      this.versions[c] = 0;
    }
    this.maps = maps as Maps;
  }

  // ─────────────────────────────── reads ──

  /** Immutable Map of a collection; a new reference only after that collection changed. */
  all<K extends CollectionName>(name: K): ReadonlyMap<ID, Collections[K]> {
    let v = this.views[name] as ReadonlyMap<ID, Collections[K]> | undefined;
    if (!v) {
      v = new Map(this.maps[name]);
      this.views[name] = v;
    }
    return v;
  }

  get<K extends CollectionName>(name: K, id: ID): Collections[K] | undefined {
    return this.maps[name].get(id);
  }

  list<K extends CollectionName>(name: K): Collections[K][] {
    return [...this.maps[name].values()];
  }

  /** Iterate a collection without copying it (do not write to the store while iterating). */
  values<K extends CollectionName>(name: K): IterableIterator<Collections[K]> {
    return this.maps[name].values();
  }

  size(name: CollectionName): number {
    return this.maps[name].size;
  }

  /** Counter that goes up every time the collection changes (cheap "did it change?" check). */
  version(name: CollectionName): number {
    return this.versions[name];
  }

  /** Counter that goes up with every notified change of anything in the store. */
  get revision(): number {
    return this.rev;
  }

  getSingleton<K extends SingletonName>(name: K): Singletons[K] {
    return this.single[name];
  }

  get cursor(): number {
    return this.single.cursor;
  }

  /** Server-side thread state without optimistic overlays. */
  baseThread(id: ID): ThreadSummary | undefined {
    return this.base.thread.get(id);
  }

  /** Server-side message state without optimistic overlays. */
  baseMessage(id: ID): Message | undefined {
    return this.base.message.get(id);
  }

  /**
   * Messages of a loaded thread (visible state, oldest first) or undefined when the detail isn't
   * loaded. The array is the same reference until the thread's message list or one of its
   * messages changes.
   */
  threadMessages(threadId: ID): Message[] | undefined {
    const ids = this.threadMsgs.get(threadId);
    if (!ids) return undefined;
    const cached = this.threadMsgCache.get(threadId);
    let out: Message[] | undefined;
    let n = 0;
    for (const id of ids) {
      const m = this.maps.message.get(id);
      if (!m) continue;
      if (!out && cached && cached[n] === m) {
        n++;
        continue;
      }
      out ??= cached ? cached.slice(0, n) : [];
      out.push(m);
      n++;
    }
    if (!out && cached && cached.length === n) return cached;
    const next = out ?? (cached ? cached.slice(0, n) : n === 0 ? EMPTY_MESSAGES : []);
    this.threadMsgCache.set(threadId, next);
    return next;
  }

  threadMessagesMap(): ReadonlyMap<ID, ID[]> {
    return this.threadMsgs;
  }

  /** Whether a thread's messages are loaded (detail fetched or restored). */
  hasThreadDetail(threadId: ID): boolean {
    return this.threadMsgs.has(threadId);
  }

  // ─────────────────────────────── subscriptions ──

  /** Whole collection / singleton / "threadMessages" (any thread). Prefer the finer ones below for rows. */
  subscribe(key: StoreKey, listener: () => void): Unsubscribe {
    let set = this.listeners.get(key);
    if (!set) {
      set = new Set();
      this.listeners.set(key, set);
    }
    set.add(listener);
    return () => {
      set.delete(listener);
    };
  }

  /**
   * One entity: `listener` runs only when `get(name, id)` returns a different object (added,
   * content changed, removed). Pair with `() => store.get(name, id)` as the snapshot.
   */
  subscribeEntity(name: CollectionName, id: ID, listener: () => void): Unsubscribe {
    let byId = this.entityListeners.get(name);
    if (!byId) {
      byId = new Map();
      this.entityListeners.set(name, byId);
    }
    let set = byId.get(id);
    if (!set) {
      set = new Set();
      byId.set(id, set);
    }
    set.add(listener);
    const ids = byId;
    const own = set;
    return () => {
      own.delete(listener);
      if (own.size === 0 && ids.get(id) === own) ids.delete(id);
    };
  }

  /**
   * One thread's messages: `listener` runs only when `threadMessages(threadId)` would return a
   * different array (detail loaded, a message of the thread added / changed / removed).
   */
  subscribeThreadMessages(threadId: ID, listener: () => void): Unsubscribe {
    let set = this.threadMsgListeners.get(threadId);
    if (!set) {
      set = new Set();
      this.threadMsgListeners.set(threadId, set);
    }
    set.add(listener);
    const own = set;
    return () => {
      own.delete(listener);
      if (own.size === 0 && this.threadMsgListeners.get(threadId) === own) this.threadMsgListeners.delete(threadId);
    };
  }

  /**
   * Derived value with equality: `getSnapshot()` keeps returning the same reference while
   * `isEqual(previous, next)` holds, and subscribers are only called when it does not.
   */
  select<T>(selector: (store: EntityStore) => T, opts: SelectOptions<T> = {}): Selection<T> {
    const isEqual = opts.isEqual ?? Object.is;
    let seen = -1;
    let has = false;
    let value = undefined as T;
    const read = (): T => {
      // `writes`, not `rev`: a read inside a transaction sees that transaction's writes.
      if (has && seen === this.writes) return value;
      const next = selector(this);
      if (!has || !isEqual(value, next)) value = next;
      has = true;
      seen = this.writes;
      return value;
    };
    return {
      getSnapshot: read,
      subscribe: (listener) => {
        let last = read();
        const check = () => {
          const v = read();
          if (v === last) return;
          last = v;
          listener();
        };
        if (!opts.keys) {
          this.anyListeners.add(check);
          return () => {
            this.anyListeners.delete(check);
          };
        }
        const unsubs = opts.keys.map((k) => this.subscribe(k, check));
        return () => {
          for (const u of unsubs) u();
        };
      },
    };
  }

  onChange(listener: (c: StoreChange) => void): Unsubscribe {
    this.changeListeners.add(listener);
    return () => {
      this.changeListeners.delete(listener);
    };
  }

  /** Optimistic overlays being added / removed (used for optimistic counts). */
  onOverlay(listener: (e: OverlayEvent) => void): Unsubscribe {
    this.overlayListeners.add(listener);
    return () => {
      this.overlayListeners.delete(listener);
    };
  }

  /** Group writes; listeners fire once at the end, each at most once. */
  transaction<T>(fn: () => T): T {
    this.depth++;
    try {
      return fn();
    } finally {
      this.depth--;
      if (this.depth === 0) this.flush();
    }
  }

  /** Alias of `transaction` — reads better at call sites that only batch notifications. */
  batch<T>(fn: () => T): T {
    return this.transaction(fn);
  }

  /**
   * Call `listener` together with the store's own notifications: at the end of the current
   * transaction (now, when none is open), once even if it is queued several times. Lets state
   * derived from the store (thread lists) notify in the same batch as the entities it refers to.
   */
  notify(listener: () => void): void {
    this.queued.add(listener);
    if (this.depth === 0) this.flush();
  }

  // ─────────────────────────────── writes ──

  private change(): StoreChange {
    this.writes++;
    if (!this.pending) this.pending = newChange();
    return this.pending;
  }

  private mark(key: StoreKey): void {
    this.change().keys.add(key);
  }

  private touch(name: CollectionName, id: ID): void {
    const p = this.change();
    p.keys.add(name);
    let ids = p.entityIds[name];
    if (!ids) {
      ids = new Set();
      p.entityIds[name] = ids;
    }
    ids.add(id);
    this.views[name] = undefined;
    this.versions[name]++;
  }

  private touchThread(id: ID, prev: ThreadSummary | undefined): void {
    this.touch("thread", id);
    const p = this.change();
    p.threadIds.add(id);
    if (!p.previousThreads.has(id)) p.previousThreads.set(id, prev);
    if (this.feed) p.feedThreadIds.add(id);
  }

  private touchThreadMessages(threadId: ID): void {
    const p = this.change();
    p.keys.add("threadMessages");
    p.threadMessageIds.add(threadId);
  }

  private flush(): void {
    if (this.flushing) return;
    this.flushing = true;
    const run = new Set<() => void>();
    try {
      for (let guard = 0; (this.pending || this.queued.size) && guard < 100; guard++) {
        const change = this.pending;
        this.pending = null;
        if (change) {
          this.rev++;
          // Derived state first (thread lists, optimistic counts): what it writes joins this batch.
          for (const l of [...this.changeListeners]) safely(() => l(change));
          this.collect(change, run);
        }
        if (this.queued.size) {
          for (const l of this.queued) run.add(l);
          this.queued.clear();
        }
      }
    } finally {
      this.flushing = false;
    }
    for (const l of run) safely(l);
  }

  private collect(change: StoreChange, run: Set<() => void>): void {
    for (const key of change.keys) {
      const set = this.listeners.get(key);
      if (set) for (const l of set) run.add(l);
    }
    for (const name of Object.keys(change.entityIds) as CollectionName[]) {
      const byId = this.entityListeners.get(name);
      if (!byId || byId.size === 0) continue;
      for (const id of change.entityIds[name]!) {
        const set = byId.get(id);
        if (set) for (const l of set) run.add(l);
      }
    }
    if (this.threadMsgListeners.size) {
      for (const tid of change.threadMessageIds) {
        const set = this.threadMsgListeners.get(tid);
        if (set) for (const l of set) run.add(l);
      }
    }
    for (const l of this.anyListeners) run.add(l);
  }

  /** Insert or replace an entity. A deep-equal value changes nothing and notifies nobody. */
  upsert<K extends CollectionName>(name: K, entity: Collections[K]): void {
    this.transaction(() => {
      // Message-list rows are keyed by their message; their `id` is the conversation.
      const id = name === "messageRow" ? ((entity as ThreadSummary).messageId ?? (entity as ThreadSummary).id) : (entity as { id: ID }).id;
      if (name === "thread") {
        const prev = this.base.thread.get(id);
        const next = shareStructure(prev, entity as ThreadSummary);
        if (next === prev) return;
        this.base.thread.set(id, next);
        this.recomputeThread(id);
      } else if (name === "message") {
        const prev = this.base.message.get(id);
        const next = shareStructure(prev, entity as Message);
        if (next !== prev) {
          this.base.message.set(id, next);
          this.recomputeMessage(id);
        }
        // Re-threaded (a late parent arrived): it leaves the conversation it was shown in.
        if (prev && prev.threadId !== next.threadId) this.detachMessage(prev.threadId, id);
        this.attachMessage(next);
      } else {
        const map = this.maps[name];
        const prev = map.get(id);
        const next = shareStructure(prev, entity);
        if (next === prev) return;
        map.set(id, next);
        this.touch(name, id);
      }
    });
  }

  remove(name: CollectionName, id: ID): void {
    this.transaction(() => {
      if (name === "thread") {
        if (!this.base.thread.delete(id)) return;
        this.recomputeThread(id);
      } else if (name === "message") {
        const prev = this.base.message.get(id);
        this.base.message.delete(id);
        this.recomputeMessage(id);
        if (prev) this.detachMessage(prev.threadId, id);
      } else if (this.maps[name].delete(id)) {
        this.touch(name, id);
      }
    });
  }

  /** Replace a whole collection. Entities whose content is unchanged keep their identity. */
  replaceAll<K extends CollectionName>(name: K, entities: Collections[K][]): void {
    this.transaction(() => {
      if (name === "thread" || name === "message") {
        for (const e of entities) this.upsert(name, e);
        return;
      }
      const prev = this.maps[name];
      const next = new Map<ID, Collections[K]>();
      let sameOrder = prev.size === entities.length;
      const prevIds = sameOrder ? prev.keys() : undefined;
      for (const e of entities) {
        const id = (e as { id: ID }).id;
        const before = prev.get(id);
        const shared = shareStructure(before, e);
        if (shared !== before) this.touch(name, id);
        next.set(id, shared);
        if (prevIds && prevIds.next().value !== id) sameOrder = false;
      }
      for (const id of prev.keys()) {
        if (!next.has(id)) this.touch(name, id);
      }
      const changed = this.pending?.entityIds[name] !== undefined && this.pending.entityIds[name]!.size > 0;
      if (!changed && sameOrder && next.size === prev.size) return;
      (this.maps as Record<CollectionName, Map<ID, unknown>>)[name] = next as Map<ID, unknown>;
      if (!changed) {
        // Same entities in a different order.
        this.mark(name);
        this.views[name] = undefined;
        this.versions[name]++;
      }
    });
  }

  /** Set a singleton. A deep-equal value keeps the previous object and notifies nobody. */
  setSingleton<K extends SingletonName>(name: K, value: Singletons[K]): void {
    this.transaction(() => {
      const next = shareStructure(this.single[name], value);
      if (Object.is(this.single[name], next)) return;
      this.single = { ...this.single, [name]: next };
      this.mark(name);
    });
  }

  /** Position of the change feed, to pass to `putThreadDetail` with a fetch that starts now. */
  feedMark(): number {
    return this.feedSeq;
  }

  private fedSince(key: string, since: number | undefined): boolean {
    return since !== undefined && (this.feedAt.get(key) ?? -1) > since;
  }

  /**
   * Store a fetched thread detail (summary + messages). `since` (`feedMark()` when the request
   * left): what the change feed brought after that is newer than the answer and stays. A mail
   * opened from a notification is marked read while its messages are still being fetched; an
   * answer that arrives after the read state came in through the feed must not make it unread
   * again (nothing would correct it: the mark-read already happened).
   */
  putThreadDetail(detail: ThreadDetail, since?: number): void {
    this.transaction(() => {
      const tid = detail.thread.id;
      const threadFed = this.fedSince(`thread:${tid}`, since);
      if (!threadFed) this.upsert("thread", detail.thread);
      const ids: ID[] = [];
      for (const m of detail.messages) {
        if (this.fedSince(`message:${m.id}`, since)) {
          // Changed, moved or deleted by the feed meanwhile: keep that.
          if (this.base.message.get(m.id)?.threadId === tid) ids.push(m.id);
          continue;
        }
        const prev = this.base.message.get(m.id);
        const next = shareStructure(prev, m);
        if (next !== prev) {
          this.base.message.set(m.id, next);
          this.recomputeMessage(m.id);
        }
        if (prev && prev.threadId !== next.threadId) this.detachMessage(prev.threadId, m.id);
        ids.push(m.id);
      }
      if (threadFed) {
        // Messages the feed added to the conversation meanwhile are not in the answer.
        const have = new Set(ids);
        for (const id of this.threadMsgs.get(tid) ?? []) {
          if (!have.has(id) && this.base.message.get(id)?.threadId === tid) ids.push(id);
        }
        ids.sort((a, b) => this.base.message.get(a)!.date.localeCompare(this.base.message.get(b)!.date));
      }
      this.setThreadMessageIds(tid, ids);
    });
  }

  /**
   * Fill in thread details read from persistence without overriding anything newer: threads that
   * already have a loaded detail are skipped and messages already in the store are kept.
   */
  restoreThreadDetails(details: Array<{ threadId: ID; ids: ID[]; messages: Message[] }>): void {
    this.transaction(() => {
      for (const d of details) {
        if (this.threadMsgs.has(d.threadId) || !this.base.thread.has(d.threadId)) continue;
        for (const m of d.messages) {
          if (this.base.message.has(m.id)) continue;
          this.base.message.set(m.id, m);
          this.recomputeMessage(m.id);
        }
        this.setThreadMessageIds(
          d.threadId,
          d.ids.filter((id) => this.base.message.has(id)),
        );
      }
    });
  }

  private setThreadMessageIds(threadId: ID, ids: ID[]): void {
    const prev = this.threadMsgs.get(threadId);
    const shared = shareStructure(prev, ids);
    if (shared === prev) return;
    const next = new Map(this.threadMsgs);
    next.set(threadId, shared);
    this.threadMsgs = next;
    this.touchThreadMessages(threadId);
  }

  private attachMessage(m: Message): void {
    const ids = this.threadMsgs.get(m.threadId);
    if (!ids || ids.includes(m.id)) return;
    const msgs = [...ids, m.id]
      .map((id) => this.base.message.get(id))
      .filter((x): x is Message => !!x)
      .sort((a, b) => a.date.localeCompare(b.date));
    this.setThreadMessageIds(
      m.threadId,
      msgs.map((x) => x.id),
    );
  }

  private detachMessage(threadId: ID, id: ID): void {
    const ids = this.threadMsgs.get(threadId);
    if (!ids || !ids.includes(id)) return;
    this.setThreadMessageIds(
      threadId,
      ids.filter((x) => x !== id),
    );
  }

  // ─────────────────────────────── optimistic overlays ──

  addOverlay(o: Overlay): void {
    this.transaction(() => {
      const before = this.overlayListeners.size ? o.threadIds.map((id) => this.maps.thread.get(id)) : null;
      this.overlays.push(o);
      this.overlayThreads.set(o.id, new Set(o.threadIds));
      this.recomputeFor(o);
      if (before) this.emitOverlay({ id: o.id, phase: "add", threads: o.threadIds.map((id, i) => ({ id, before: before[i], after: this.maps.thread.get(id) })) });
    });
  }

  /**
   * Drop an overlay. `reason` says whether the server applied the change ("confirmed") or it was
   * undone / rejected ("rollback", the default); optimistic counts depend on it.
   */
  removeOverlay(id: string, reason: OverlayRemoval = "rollback"): void {
    this.transaction(() => {
      const idx = this.overlays.findIndex((o) => o.id === id);
      if (idx < 0) return;
      const [o] = this.overlays.splice(idx, 1);
      const before = this.overlayListeners.size ? o!.threadIds.map((t) => this.maps.thread.get(t)) : null;
      this.overlayThreads.delete(id);
      this.recomputeFor(o!);
      if (before) this.emitOverlay({ id, phase: "remove", reason, threads: o!.threadIds.map((t, i) => ({ id: t, before: before[i], after: this.maps.thread.get(t) })) });
    });
  }

  private emitOverlay(e: OverlayEvent): void {
    for (const l of [...this.overlayListeners]) safely(() => l(e));
  }

  hasOverlay(id: string): boolean {
    return this.overlayThreads.has(id);
  }

  /** Threads that currently have pending optimistic changes. */
  overlayThreadIds(): Set<ID> {
    const s = new Set<ID>();
    for (const o of this.overlays) for (const t of o.threadIds) s.add(t);
    return s;
  }

  private recomputeFor(o: Overlay): void {
    for (const t of o.threadIds) {
      this.recomputeThread(t);
      const ids = this.threadMsgs.get(t);
      if (ids) for (const m of ids) this.recomputeMessage(m);
    }
    if (o.messageIds) for (const m of o.messageIds) this.recomputeMessage(m);
  }

  private recomputeThread(id: ID): void {
    let t: ThreadSummary | null | undefined = this.base.thread.get(id);
    for (const o of this.overlays) {
      if (!t) break;
      if (o.thread && this.overlayThreads.get(o.id)?.has(id)) t = o.thread(t);
    }
    const map = this.maps.thread;
    const prev = map.get(id);
    if (t) {
      const next = shareStructure(prev, t);
      if (next !== prev) {
        map.set(id, next);
        this.touchThread(id, prev);
      }
    } else if (prev) {
      map.delete(id);
      this.touchThread(id, prev);
    }
  }

  private recomputeMessage(id: ID): void {
    let m: Message | null | undefined = this.base.message.get(id);
    for (const o of this.overlays) {
      if (!m) break;
      if (o.message && (o.messageIds?.includes(id) || this.overlayThreads.get(o.id)?.has(m.threadId))) m = o.message(m);
    }
    const map = this.maps.message;
    const prev = map.get(id);
    if (m) {
      const next = shareStructure(prev, m);
      if (next !== prev) {
        map.set(id, next);
        this.touch("message", id);
        this.touchThreadMessages(next.threadId);
        if (prev && prev.threadId !== next.threadId) this.touchThreadMessages(prev.threadId);
      }
    } else if (prev) {
      map.delete(id);
      this.touch("message", id);
      this.touchThreadMessages(prev.threadId);
    }
  }

  // ─────────────────────────────── sync ──

  applySettings(s: Bootstrap["settings"]): void {
    this.transaction(() => {
      this.setSingleton("settings", { ...DEFAULT_ACCOUNT_SETTINGS, ...s.account });
      this.setSingleton("deviceSettings", { ...DEFAULT_DEVICE_SETTINGS, ...s.device });
    });
  }

  applyBootstrap(b: Bootstrap): void {
    this.transaction(() => {
      this.setSingleton("hub", b.hub);
      this.setSingleton("user", b.user);
      this.setSingleton("device", { ...b.device, current: true });
      this.applySettings(b.settings);
      this.setSingleton("cursor", b.cursor);
      this.replaceAll("mailbox", b.mailboxes ?? []);
      this.replaceAll("folder", b.folders ?? []);
      this.replaceAll("identity", b.identities ?? []);
      this.replaceAll("signature", b.signatures ?? []);
      this.replaceAll("space", b.spaces ?? []);
      this.replaceAll("tag", b.tags ?? []);
      this.replaceAll("rule", b.rules ?? []);
      this.replaceAll("split", b.splits ?? []);
      this.replaceAll("template", b.templates ?? []);
      this.replaceAll("draft", b.drafts ?? []);
      this.replaceAll("outbox", b.outbox ?? []);
      this.replaceAll("mark", b.marks ?? []);
      this.replaceAll("sender", b.senders ?? []);
      this.replaceAll("folderPref", b.folderPrefs ?? []);
      this.change().reset = true;
    });
  }

  /** Apply a page of change-log entries (one transaction: one notification per listener). */
  applyChanges(changes: Change[], cursor: number): void {
    this.transaction(() => {
      this.feed = true;
      try {
        for (const c of changes) this.applyChange(c);
      } finally {
        this.feed = false;
      }
      this.setSingleton("cursor", cursor);
    });
  }

  private applyChange(c: Change): void {
    switch (c.entity) {
      case "user":
        if (c.op === "upsert") this.setSingleton("user", c.data as User);
        return;
      case "device":
        if (c.op === "upsert" && (c.data as Device).id === this.single.device?.id) {
          this.setSingleton("device", { ...(c.data as Device), current: true });
        }
        return;
      case "settings":
        if (c.op === "upsert") this.setSingleton("settings", { ...DEFAULT_ACCOUNT_SETTINGS, ...(c.data as AccountSettings) });
        return;
      case "deviceSettings":
        if (c.op === "upsert" && c.id === this.single.device?.id) {
          this.setSingleton("deviceSettings", { ...DEFAULT_DEVICE_SETTINGS, ...(c.data as DeviceSettings) });
        }
        return;
      case "invalidate":
        return; // handled by SyncEngine
      default: {
        const name = c.entity as CollectionName;
        if (!COLLECTIONS.includes(name)) return;
        if (name === "thread" || name === "message") this.markFed(`${name}:${c.id}`);
        if (c.op === "delete") this.remove(name, c.id);
        else if (c.data) this.upsert(name, c.data as Collections[typeof name]);
      }
    }
  }

  private markFed(key: string): void {
    this.feedAt.delete(key);
    this.feedAt.set(key, ++this.feedSeq);
    if (this.feedAt.size > FEED_MARKS) {
      // Oldest first (insertion order): a fetch older than thousands of changes is rare.
      for (const k of this.feedAt.keys()) {
        this.feedAt.delete(k);
        if (this.feedAt.size <= FEED_MARKS / 2) break;
      }
    }
  }

  /** Drop everything (logout, device revoked, different user). */
  reset(): void {
    this.feedAt.clear();
    this.transaction(() => {
      for (const c of COLLECTIONS) {
        for (const id of this.maps[c].keys()) this.touch(c, id);
        this.maps[c].clear();
        this.mark(c);
        this.views[c] = undefined;
        this.versions[c]++;
      }
      this.base.thread.clear();
      this.base.message.clear();
      this.overlays = [];
      this.overlayThreads.clear();
      for (const id of this.threadMsgs.keys()) this.touchThreadMessages(id);
      this.threadMsgs = new Map();
      this.threadMsgCache.clear();
      this.single = {
        hub: this.single.hub,
        user: null,
        device: null,
        settings: { ...DEFAULT_ACCOUNT_SETTINGS },
        deviceSettings: { ...DEFAULT_DEVICE_SETTINGS },
        counts: null,
        cursor: 0,
        engineStatus: this.single.engineStatus,
      };
      for (const k of ["user", "device", "settings", "deviceSettings", "counts", "cursor", "threadMessages"] as const) this.mark(k);
      this.change().reset = true;
    });
  }

  // ─────────────────────────────── persistence ──

  /** Serializable snapshot. Threads/messages are limited to the given ids (recent pages / details). */
  snapshot(opts: { threadIds?: Iterable<ID>; detailThreadIds?: Iterable<ID> } = {}): StoreSnapshot {
    const collections: StoreSnapshot["collections"] = {};
    for (const c of COLLECTIONS) {
      if (c === "thread" || c === "message" || c === "messageRow") continue;
      collections[c] = [...this.maps[c].values()];
    }
    const threadIds = new Set(opts.threadIds ?? []);
    const detailIds = new Set(opts.detailThreadIds ?? []);
    for (const id of detailIds) threadIds.add(id);
    collections.thread = [...threadIds].map((id) => this.base.thread.get(id)).filter(Boolean);
    const threadMessages: Array<[ID, ID[]]> = [];
    const messages: Message[] = [];
    for (const id of detailIds) {
      const ids = this.threadMsgs.get(id);
      if (!ids) continue;
      threadMessages.push([id, ids]);
      for (const m of ids) {
        const msg = this.base.message.get(m);
        if (msg) messages.push(msg);
      }
    }
    collections.message = messages;
    const { cursor, engineStatus: _live, ...singletons } = this.single;
    return { version: 1, cursor, userId: this.single.user?.id ?? null, singletons, collections, threadMessages };
  }

  restore(s: StoreSnapshot): void {
    if (s.version !== 1) return;
    this.transaction(() => {
      this.single = { ...this.single, ...s.singletons, cursor: s.cursor, engineStatus: this.single.engineStatus };
      for (const k of ["hub", "user", "device", "settings", "deviceSettings", "counts", "cursor"] as const) this.mark(k);
      for (const c of COLLECTIONS) {
        const list = s.collections[c] as Collections[typeof c][] | undefined;
        if (list) this.replaceAll(c, list);
      }
      for (const [threadId, ids] of s.threadMessages) this.setThreadMessageIds(threadId, ids);
      this.mark("threadMessages");
      this.change().reset = true;
    });
  }
}
