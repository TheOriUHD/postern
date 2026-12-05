/**
 * IndexedDB persistence adapter for the web app (`@postern/core/idb`).
 * One object store, structured-clone values. Falls back silently to failing
 * operations (resolving undefined) when IndexedDB is unavailable (private mode).
 */
import type { Persistence } from "./persistence";

const STORE = "kv";

export class IndexedDbPersistence implements Persistence {
  private dbp: Promise<IDBDatabase | null>;

  constructor(name = "mailclient", factory: IDBFactory | undefined = (globalThis as { indexedDB?: IDBFactory }).indexedDB) {
    this.dbp = new Promise((resolve) => {
      if (!factory) return resolve(null);
      try {
        const req = factory.open(name, 1);
        req.onupgradeneeded = () => {
          if (!req.result.objectStoreNames.contains(STORE)) req.result.createObjectStore(STORE);
        };
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => resolve(null);
        req.onblocked = () => resolve(null);
      } catch {
        resolve(null);
      }
    });
  }

  private async tx<T>(mode: IDBTransactionMode, fn: (s: IDBObjectStore) => IDBRequest<T>): Promise<T | undefined> {
    const db = await this.dbp;
    if (!db) return undefined;
    return new Promise((resolve, reject) => {
      const t = db.transaction(STORE, mode);
      const req = fn(t.objectStore(STORE));
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
  }

  async get<T>(key: string): Promise<T | undefined> {
    return (await this.tx("readonly", (s) => s.get(key))) as T | undefined;
  }

  async set(key: string, value: unknown): Promise<void> {
    await this.tx("readwrite", (s) => s.put(value, key));
  }

  async delete(key: string): Promise<void> {
    await this.tx("readwrite", (s) => s.delete(key));
  }

  async keys(prefix = ""): Promise<string[]> {
    const range = prefix ? IDBKeyRange.bound(prefix, prefix + "￿") : undefined;
    const keys = (await this.tx("readonly", (s) => s.getAllKeys(range))) ?? [];
    return keys.map(String);
  }

  async clear(): Promise<void> {
    await this.tx("readwrite", (s) => s.clear());
  }
}
