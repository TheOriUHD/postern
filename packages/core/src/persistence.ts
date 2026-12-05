/**
 * Pluggable key/value persistence for the entity store snapshot, recent thread
 * pages, message bodies and the pending command outbox.
 * Web: IndexedDB (`@postern/core/idb`); mobile: SQLite/MMKV adapters; tests: memory.
 */
export interface Persistence {
  get<T = unknown>(key: string): Promise<T | undefined>;
  set(key: string, value: unknown): Promise<void>;
  delete(key: string): Promise<void>;
  /** Keys starting with prefix (used to prune cached bodies). */
  keys(prefix?: string): Promise<string[]>;
  clear(): Promise<void>;
}

export class MemoryPersistence implements Persistence {
  private data = new Map<string, string>();

  async get<T>(key: string): Promise<T | undefined> {
    const v = this.data.get(key);
    return v === undefined ? undefined : (JSON.parse(v) as T);
  }
  async set(key: string, value: unknown): Promise<void> {
    this.data.set(key, JSON.stringify(value));
  }
  async delete(key: string): Promise<void> {
    this.data.delete(key);
  }
  async keys(prefix = ""): Promise<string[]> {
    return [...this.data.keys()].filter((k) => k.startsWith(prefix));
  }
  async clear(): Promise<void> {
    this.data.clear();
  }
}

/** Persistence that drops everything — for privacy modes. */
export class NullPersistence implements Persistence {
  async get<T>(): Promise<T | undefined> {
    return undefined;
  }
  async set(): Promise<void> {}
  async delete(): Promise<void> {}
  async keys(): Promise<string[]> {
    return [];
  }
  async clear(): Promise<void> {}
}

/**
 * Keys in use. The store is saved in parts so that a change rewrites only the part it touched:
 * `snapshot` is a small manifest (user, cursor, singletons, what else exists), every small
 * collection has its own key, thread summaries are spread over a fixed number of buckets and
 * every recently opened thread's messages have their own key.
 */
export const PERSIST_KEYS = {
  snapshot: "store:snapshot",
  pages: "cache:pages",
  outbox: "outbox:pending",
  bodyPrefix: "body:",
  collectionPrefix: "store:c:",
  threadsPrefix: "store:t:",
  detailPrefix: "store:d:",
} as const;
