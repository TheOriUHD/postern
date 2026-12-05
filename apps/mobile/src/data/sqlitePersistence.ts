import type { Persistence } from "@postern/core";
import * as SQLite from "expo-sqlite";

/**
 * core's Persistence on top of expo-sqlite: one key/value table holding JSON.
 * Writes are serialized through a promise chain so a burst of saves can't
 * interleave; reads go straight to the database (WAL mode). core saves the
 * store in parts (one key per collection, thread bucket and opened thread) and
 * only the parts that changed, so a single write stays small.
 */
export class SQLitePersistence implements Persistence {
  private db: Promise<SQLite.SQLiteDatabase>;
  private queue: Promise<unknown> = Promise.resolve();

  constructor(name = "mailclient.db") {
    this.db = (async () => {
      const db = await SQLite.openDatabaseAsync(name);
      // WAL + synchronous NORMAL: a save does not wait for the disk on every write (the data is
      // a cache that the next sync rebuilds), so saving while mail arrives costs less I/O.
      await db.execAsync(
        "PRAGMA journal_mode = WAL; PRAGMA synchronous = NORMAL; CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY NOT NULL, value TEXT NOT NULL, updated_at INTEGER NOT NULL);",
      );
      return db;
    })();
  }

  private write<T>(fn: (db: SQLite.SQLiteDatabase) => Promise<T>): Promise<T> {
    const next = this.queue.then(async () => fn(await this.db));
    this.queue = next.catch(() => undefined);
    return next;
  }

  async get<T = unknown>(key: string): Promise<T | undefined> {
    const db = await this.db;
    const row = await db.getFirstAsync<{ value: string }>("SELECT value FROM kv WHERE key = ?", key);
    if (!row) return undefined;
    try {
      return JSON.parse(row.value) as T;
    } catch {
      return undefined;
    }
  }

  set(key: string, value: unknown): Promise<void> {
    const json = JSON.stringify(value);
    return this.write(async (db) => {
      await db.runAsync("INSERT OR REPLACE INTO kv (key, value, updated_at) VALUES (?, ?, ?)", key, json, Date.now());
    });
  }

  delete(key: string): Promise<void> {
    return this.write(async (db) => {
      await db.runAsync("DELETE FROM kv WHERE key = ?", key);
    });
  }

  async keys(prefix = ""): Promise<string[]> {
    const db = await this.db;
    const rows = await db.getAllAsync<{ key: string }>(
      "SELECT key FROM kv WHERE substr(key, 1, ?) = ? ORDER BY key",
      prefix.length,
      prefix,
    );
    return rows.map((r) => r.key);
  }

  clear(): Promise<void> {
    return this.write(async (db) => {
      await db.runAsync("DELETE FROM kv");
    });
  }
}
