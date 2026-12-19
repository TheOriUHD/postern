import type { CollectionName, Collections, ConnectionState, EngineStatus, EntityStore, HubLinkState, ListState, SingletonName, Singletons, StoreKey } from "@postern/core";
import { formatFullDate, formatListDate, formatTime, formatFutureDate, hubLinkState } from "@postern/core";
import type { AccountSettings, ID, Message, ThreadListQuery, ThreadSummary } from "@postern/protocol";
import { useCallback, useMemo, useSyncExternalStore } from "react";
import { getLocale } from "../lib/i18n";
import { resolveBindings } from "../lib/shortcuts";
import { useMC } from "./session";

export function useCollection<K extends CollectionName>(name: K): ReadonlyMap<ID, Collections[K]> {
  const mc = useMC();
  return useSyncExternalStore(
    useCallback((cb) => mc.store.subscribe(name, cb), [mc, name]),
    () => mc.store.all(name),
  );
}

export function useSorted<K extends CollectionName>(name: K, compare?: (a: Collections[K], b: Collections[K]) => number): Collections[K][] {
  const map = useCollection(name);
  return useMemo(() => {
    const list = [...map.values()];
    const cmp = compare ?? ((a: Collections[K], b: Collections[K]) => ((a as { sortOrder?: number }).sortOrder ?? 0) - ((b as { sortOrder?: number }).sortOrder ?? 0));
    return list.sort(cmp);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [map]);
}

const noSubscription = () => () => undefined;

/** One entity. Re-renders only when that entity changes (not when anything else in its collection does). */
export function useEntity<K extends CollectionName>(name: K, id: ID | undefined | null): Collections[K] | undefined {
  const mc = useMC();
  return useSyncExternalStore(
    useCallback((cb: () => void) => (id ? mc.store.subscribeEntity(name, id, cb) : noSubscription()), [mc, name, id]),
    () => (id ? mc.store.get(name, id) : undefined),
  );
}

/**
 * A value worked out from the store (a count, a flag, a short list). Re-renders only when the
 * result changes: `isEqual` decides, `keys` limits which parts of the store are watched.
 * `deps` are the values the selector closes over.
 */
export function useStoreSelect<T>(selector: (store: EntityStore) => T, deps: readonly unknown[], opts: { keys?: StoreKey[]; isEqual?: (a: T, b: T) => boolean } = {}): T {
  const mc = useMC();
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const sel = useMemo(() => mc.store.select(selector, opts), [mc, ...deps]);
  return useSyncExternalStore(sel.subscribe, sel.getSnapshot);
}

export function useSingleton<K extends SingletonName>(name: K): Singletons[K] {
  const mc = useMC();
  return useSyncExternalStore(
    useCallback((cb) => mc.store.subscribe(name, cb), [mc, name]),
    () => mc.store.getSingleton(name),
  );
}

export function useSettings(): AccountSettings {
  return useSingleton("settings");
}

export function useThread(id: ID | undefined | null): ThreadSummary | undefined {
  return useEntity("thread", id);
}

/**
 * Messages of a thread whose detail is known (fetched, restored or prefetched); undefined until
 * then. The same array until one of this thread's messages changes.
 */
export function useThreadMessages(threadId: ID | undefined | null): Message[] | undefined {
  const mc = useMC();
  return useSyncExternalStore(
    useCallback((cb: () => void) => (threadId ? mc.store.subscribeThreadMessages(threadId, cb) : noSubscription()), [mc, threadId]),
    () => (threadId ? mc.store.threadMessages(threadId) : undefined),
  );
}

/** The same query object for as long as its content is the same (a stable key for the hooks below). */
export function useStableQuery(query: ThreadListQuery): ThreadListQuery {
  const key = JSON.stringify(query);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  return useMemo(() => query, [key]);
}

export function useThreadList(query: ThreadListQuery): ListState {
  const mc = useMC();
  const q = useStableQuery(query);
  return useSyncExternalStore(
    useCallback((cb) => mc.cache.subscribe(q, cb), [mc, q]),
    () => mc.cache.getState(q),
  );
}

/**
 * One part of a list's state. Re-renders only when that part changes: the rows do not re-render
 * because "refreshing" flipped. `selector` must not close over changing values.
 */
export function useListSelect<T>(query: ThreadListQuery, selector: (state: ListState) => T, isEqual?: (a: T, b: T) => boolean): T {
  const mc = useMC();
  const q = useStableQuery(query);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const sel = useMemo(() => mc.cache.select(q, selector, isEqual), [mc, q]);
  return useSyncExternalStore(sel.subscribe, sel.getSnapshot);
}

const listIds = (s: ListState) => s.ids;

/** The thread ids of a list, in order. The same array until rows are added, removed or moved. */
export function useListIds(query: ThreadListQuery): readonly ID[] {
  return useListSelect(query, listIds);
}

/** Apps that fetch mail themselves (desktop): Hub reachability and changes waiting for it. null when served by the Hub. */
export function useEngineStatus(): EngineStatus | null {
  return useSingleton("engineStatus");
}

/** "online" | "syncing" | "offline" for apps that fetch mail themselves, null otherwise. */
export function useHubLink(): HubLinkState | null {
  return hubLinkState(useEngineStatus());
}

/** True only in apps that fetch mail themselves, while their Hub can't be reached. */
export function useHubOffline(): boolean {
  return useEngineStatus()?.hubOnline === false;
}

export function useConnection(): ConnectionState {
  const mc = useMC();
  return useSyncExternalStore(mc.sync.connection.subscribe, mc.sync.connection.get);
}

export function usePendingCommands(): number {
  const mc = useMC();
  return useSyncExternalStore(mc.outbox.pendingCount.subscribe, mc.outbox.pendingCount.get);
}

/**
 * The keys currently bound to a shortcut action ("thread.archive" → "e"), for tooltips and
 * hints: `<IconButton keys={useShortcutKeys("thread.archive")} />`. Follows the user's own
 * bindings; undefined when the action has no key, or when single-key shortcuts are turned off
 * and this one needs them.
 */
export function useShortcutKeys(id: string): string | undefined {
  const s = useSettings();
  return useMemo(() => {
    const keys = resolveBindings(s.customShortcuts, s.shortcuts).get(id);
    if (!keys) return undefined;
    if (s.shortcuts === "off" && !keys.startsWith("mod+")) return undefined;
    return keys;
  }, [s.customShortcuts, s.shortcuts, id]);
}

/** Date formatters bound to the user's timeFormat/language settings. */
export function useDateFormat() {
  const s = useSettings();
  return useMemo(() => {
    const opts = { timeFormat: s.timeFormat, locale: getLocale() };
    return {
      list: (d: string | Date) => formatListDate(d, opts),
      full: (d: string | Date) => formatFullDate(d, opts),
      time: (d: string | Date) => formatTime(d, opts),
      future: (d: string | Date) => formatFutureDate(d, opts),
    };
  }, [s.timeFormat]);
}

/** Current user's own addresses (for "me" labels). */
export function useMyEmails(): string[] {
  const identities = useCollection("identity");
  const mailboxes = useCollection("mailbox");
  return useMemo(() => {
    const s = new Set<string>();
    for (const i of identities.values()) s.add(i.email.toLowerCase());
    for (const m of mailboxes.values()) s.add(m.email.toLowerCase());
    return [...s];
  }, [identities, mailboxes]);
}

export function useHasCapability(cap: string): boolean {
  const hub = useSingleton("hub");
  return !!hub?.capabilities.includes(cap as never);
}
