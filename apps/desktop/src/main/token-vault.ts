/**
 * The storage behind token-store.ts, without Electron imports (unit-tested with
 * `node --test`): per Hub, the device token and the optional gateway headers
 * (as JSON), each encrypted with the given cipher, in one owner-only JSON file.
 *
 *   { "version": 1, "tokens": { "<hub origin>": { "data": b64(enc(token)), "edge"?: b64(enc(json)), "savedAt": "…" } } }
 *
 * Files written before gateway headers existed have no "edge" and still load.
 * When the cipher is unavailable, secrets live in memory only.
 */
import fs from "node:fs";
import path from "node:path";

export interface Cipher {
  available(): boolean;
  encrypt(plain: string): Buffer;
  decrypt(data: Buffer): string;
}

export interface VaultEntry {
  token: string;
  /** JSON text of the gateway headers, null when the Hub has none. */
  edge: string | null;
}

interface StoredEntry {
  data: string;
  edge?: string;
  savedAt: string;
}

interface VaultFile {
  version: 1;
  tokens: Record<string, StoredEntry>;
}

export class TokenVault {
  private readonly memory = new Map<string, VaultEntry>();
  private readonly file: () => string;
  private readonly cipher: () => Cipher;
  private readonly log: Pick<Console, "warn" | "error">;

  // (No parameter properties: `node --test` strips types but doesn't transform TypeScript.)
  constructor(file: () => string, cipher: () => Cipher, log: Pick<Console, "warn" | "error"> = console) {
    this.file = file;
    this.cipher = cipher;
    this.log = log;
  }

  /** Whether secrets survive a restart. */
  persists(): boolean {
    try {
      return this.cipher().available();
    } catch {
      return false;
    }
  }

  save(key: string, token: string, edge: string | null): void {
    this.memory.set(key, { token, edge });
    const f = this.read();
    if (this.persists()) {
      const c = this.cipher();
      const entry: StoredEntry = { data: c.encrypt(token).toString("base64"), savedAt: new Date().toISOString() };
      if (edge) entry.edge = c.encrypt(edge).toString("base64");
      f.tokens[key] = entry;
    } else {
      this.log.warn("[direct] no OS encryption available; the Hub token is kept in memory only");
      delete f.tokens[key];
    }
    this.write(f);
  }

  load(key: string): VaultEntry | null {
    const mem = this.memory.get(key);
    if (mem) return mem;
    const stored = this.read().tokens[key];
    if (!stored || typeof stored.data !== "string" || !this.persists()) return null;
    try {
      const c = this.cipher();
      const token = c.decrypt(Buffer.from(stored.data, "base64"));
      const edge = typeof stored.edge === "string" && stored.edge ? c.decrypt(Buffer.from(stored.edge, "base64")) : null;
      const entry = { token, edge };
      this.memory.set(key, entry);
      return entry;
    } catch (err) {
      this.log.error("[direct] stored Hub token can't be decrypted:", err instanceof Error ? err.message : err);
      return null;
    }
  }

  has(key: string): boolean {
    return this.memory.has(key) || !!this.read().tokens[key];
  }

  clear(key: string): void {
    this.memory.delete(key);
    const f = this.read();
    if (f.tokens[key]) {
      delete f.tokens[key];
      this.write(f);
    }
  }

  private read(): VaultFile {
    try {
      const parsed = JSON.parse(fs.readFileSync(this.file(), "utf8")) as Partial<VaultFile>;
      if (parsed && parsed.version === 1 && parsed.tokens && typeof parsed.tokens === "object") return parsed as VaultFile;
    } catch {
      // none yet
    }
    return { version: 1, tokens: {} };
  }

  private write(f: VaultFile): void {
    const target = this.file();
    const tmp = `${target}.${process.pid}.tmp`;
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(tmp, JSON.stringify(f, null, 2), { mode: 0o600 });
    fs.renameSync(tmp, target);
  }
}
