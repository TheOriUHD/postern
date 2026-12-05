import type { ApiError, CollectionName, Collections, EngineStatus, EntityStore, ListState, SingletonName, Singletons, StoreKey } from "@postern/core";
import type { ID, Message, ThreadListQuery, ThreadSummary } from "@postern/protocol";
import { useCallback, useMemo, useSyncExternalStore } from "react";

import { useClient } from "./ClientProvider";

/**
 * Every entity of a collection as an immutable Map (new reference on change).
 * Re-renders on any change of the collection: fine for small, rarely changing
 * ones (tags, splits, spaces). Rows and screens that show one thing use
 * `useEntity` / `useStoreSelect` instead.
 */
export function useCollection<K extends CollectionName>(name: K): ReadonlyMap<ID, Collections[K]> {
  const client = useClient();
  const subscribe = useCallback((cb: () => void) => client.store.subscribe(name, cb), [client, name]);
  const get = useCallback(() => client.store.all(name), [client, name]);
  return useSyncExternalStore(subscribe, get, get);
}

/** Collection as a sorted array (memoized on the map reference). `sort` must be a module-level function. */
export function useList<K extends CollectionName>(
  name: K,
  sort?: (a: Collections[K], b: Collections[K]) => number,
): Collections[K][] {
  const map = useCollection(name);
  return useMemo(() => {
    const arr = [...map.values()];
    if (sort) arr.sort(sort);
    return arr;
  }, [map, sort]);
}

export function useSingleton<K extends SingletonName>(name: K): Singletons[K] {
  const client = useClient();
  const subscribe = useCallback((cb: () => void) => client.store.subscribe(name, cb), [client, name]);
  const get = useCallback(() => client.store.getSingleton(name), [client, name]);
  return useSyncExternalStore(subscribe, get, get);
}

export function useSettings() {
  return useSingleton("settings");
}

/** One entity. Re-renders only when that entity changes (added, content changed, removed). */
export function useEntity<K extends CollectionName>(name: K, id: ID | undefined): Collections[K] | undefined {
  const client = useClient();
  const subscribe = useCallback((cb: () => void) => (id ? client.store.subscribeEntity(name, id, cb) : nothing), [client, name, id]);
  const get = useCallback(() => (id ? client.store.get(name, id) : undefined), [client, name, id]);
  return useSyncExternalStore(subscribe, get, get);
}

/** One thread summary. Re-renders only when this thread changes. */
export function useThread(id: ID | undefined): ThreadSummary | undefined {
  return useEntity("thread", id);
}

/**
 * Messages of a thread whose detail is on this device (undefined until then).
 * The array keeps its identity until the thread's message list or one of its
 * messages changes.
 */
export function useThreadMessages(threadId: ID | undefined): Message[] | undefined {
  const client = useClient();
  const subscribe = useCallback((cb: () => void) => (threadId ? client.store.subscribeThreadMessages(threadId, cb) : nothing), [client, threadId]);
  const get = useCallback(() => (threadId ? client.store.threadMessages(threadId) : undefined), [client, threadId]);
  return useSyncExternalStore(subscribe, get, get);
}

/**
 * A value derived from the store, with equality: the component re-renders only
 * when the selected value changes. `selector` and `isEqual` must be module-level
 * (or otherwise stable) functions; `keys` limits re-checks to those parts of the store.
 */
export function useStoreSelect<T>(selector: (store: EntityStore) => T, keys: readonly StoreKey[], isEqual?: (a: T, b: T) => boolean): T {
  const client = useClient();
  const selection = useMemo(() => client.store.select(selector, { keys: [...keys], isEqual }), [client, selector, keys, isEqual]);
  return useSyncExternalStore(selection.subscribe, selection.getSnapshot, selection.getSnapshot);
}

/** The same query object for as long as its content is the same (safe as a dependency). */
export function useStableQuery(query: ThreadListQuery): ThreadListQuery {
  const key = JSON.stringify(query);
  return useMemo(() => JSON.parse(key) as ThreadListQuery, [key]);
}

/** A thread list query from core's ThreadListCache (subscribing triggers the first load). Re-renders on every state change. */
export function useThreadList(query: ThreadListQuery): ListState {
  const client = useClient();
  const q = useStableQuery(query);
  const subscribe = useCallback((cb: () => void) => client.cache.subscribe(q, cb), [client, q]);
  const get = useCallback(() => client.cache.getState(q), [client, q]);
  return useSyncExternalStore(subscribe, get, get);
}

const selectIds = (s: ListState) => s.ids;

/**
 * The rows of a list: thread ids in display order. The array keeps its identity
 * until the order or membership changes, so "refreshing" flipping on and off
 * re-renders nothing. `query` must be stable (see `useStableQuery`).
 */
export function useListIds(query: ThreadListQuery): readonly ID[] {
  const client = useClient();
  const selection = useMemo(() => client.cache.select(query, selectIds), [client, query]);
  return useSyncExternalStore(selection.subscribe, selection.getSnapshot, selection.getSnapshot);
}

/** Everything about a list except its rows. */
export interface ListMeta {
  loaded: boolean;
  /** The first load failed and there is nothing to show. */
  loadError?: ApiError;
  loadingMore: boolean;
  loadMoreError?: ApiError;
  refreshing: boolean;
  refreshError?: ApiError;
  /** More rows exist on the server. */
  hasMore: boolean;
  empty: boolean;
  count: number;
}

const selectMeta = (s: ListState): ListMeta => ({
  loaded: s.loaded,
  loadError: !s.loaded && s.status === "error" ? s.error : undefined,
  loadingMore: s.loadingMore,
  loadMoreError: s.loadMoreError,
  refreshing: s.refreshing,
  refreshError: s.refreshError,
  hasMore: s.nextCursor !== null,
  empty: s.ids.length === 0,
  count: s.ids.length,
});

function sameMeta(a: ListMeta, b: ListMeta): boolean {
  return (
    a.loaded === b.loaded &&
    a.loadError === b.loadError &&
    a.loadingMore === b.loadingMore &&
    a.loadMoreError === b.loadMoreError &&
    a.refreshing === b.refreshing &&
    a.refreshError === b.refreshError &&
    a.hasMore === b.hasMore &&
    a.empty === b.empty &&
    a.count === b.count
  );
}

/** Loading / error / paging state of a list (not its rows). `query` must be stable. */
export function useListMeta(query: ThreadListQuery): ListMeta {
  const client = useClient();
  const selection = useMemo(() => client.cache.select(query, selectMeta, sameMeta), [client, query]);
  return useSyncExternalStore(selection.subscribe, selection.getSnapshot, selection.getSnapshot);
}

// ─────────────────────────────── derived, for rows ──

const EMAIL_KEYS: readonly StoreKey[] = ["identity", "mailbox"];
const MAILBOX_KEYS: readonly StoreKey[] = ["mailbox"];

function selectMyEmails(store: EntityStore): ReadonlySet<string> {
  const out = new Set<string>();
  for (const i of store.values("identity")) out.add(i.email.toLowerCase());
  for (const m of store.values("mailbox")) out.add(m.email.toLowerCase());
  return out;
}

function sameSet(a: ReadonlySet<string>, b: ReadonlySet<string>): boolean {
  if (a.size !== b.size) return false;
  for (const v of a) if (!b.has(v)) return false;
  return true;
}

/**
 * The user's own addresses (mailboxes and identities), lowercase. The same Set
 * until an address is added or removed: a mailbox's sync status changing every
 * few seconds does not touch it.
 */
export function useMyEmails(): ReadonlySet<string> {
  return useStoreSelect(selectMyEmails, EMAIL_KEYS, sameSet);
}

function selectMailboxColors(store: EntityStore): ReadonlyMap<ID, string> {
  const out = new Map<ID, string>();
  for (const m of store.values("mailbox")) out.set(m.id, m.color);
  return out;
}

function sameMap(a: ReadonlyMap<ID, string>, b: ReadonlyMap<ID, string>): boolean {
  if (a.size !== b.size) return false;
  for (const [k, v] of a) if (b.get(k) !== v) return false;
  return true;
}

/** Mailbox id → colour. The same Map until a colour changes or a mailbox comes or goes. */
export function useMailboxColors(): ReadonlyMap<ID, string> {
  return useStoreSelect(selectMailboxColors, MAILBOX_KEYS, sameMap);
}

// ─────────────────────────────── connection ──

/** Direct mode (offline-first): whether the in-app engine reaches the Hub, and changes waiting for it. null otherwise. */
export function useEngineStatus(): EngineStatus | null {
  return useSingleton("engineStatus");
}

/** True only in direct mode while the in-app engine can't reach the Hub. */
export function useHubOffline(): boolean {
  return useEngineStatus()?.hubOnline === false;
}

export function useConnection() {
  const client = useClient();
  return useSyncExternalStore(client.sync.connection.subscribe, client.sync.connection.get, client.sync.connection.get);
}

export function usePendingCommands(): number {
  const client = useClient();
  const o = client.outbox.pendingCount;
  return useSyncExternalStore(o.subscribe, o.get, o.get);
}

/** Unsubscribe function for "there is nothing to subscribe to". */
function nothing(): void {
  /* nothing */
}
