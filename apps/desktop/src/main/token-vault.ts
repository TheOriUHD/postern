/**
 * The storage behind token-store.ts, without Electron imports (unit-tested with
 * `node --test`): per Hub, the device token and the optional gateway headers
 * (as JSON), and the zero-access secrets that belong to that sign-in (the
 * device key as JSON, the account key K), each encrypted with the given cipher,
 * in one owner-only JSON file.
 *
 *   { "version": 1, "tokens": { "<hub origin>": { "data": b64(enc(token)), "edge"?: b64(enc(json)),
 *       "deviceKey"?: b64(enc(json)), "accountKey"?: b64(enc(b64 K)), "savedAt": "…" } } }
 *
 * Files written before gateway headers or zero-access existed lack those fields and still load.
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
  /** JSON text of this sign-in's device key pair, null when none was made. */
  deviceKey: string | null;
  /** The account key K (base64), null when this computer doesn't hold it. */
  accountKey: string | null;
}

/** The secrets that can change after the sign-in (null removes one). */
export type VaultSecrets = Partial<Pick<VaultEntry, "deviceKey" | "accountKey">>;

const SECRET_FIELDS = ["deviceKey", "accountKey"] as const;

interface StoredEntry {
  data: string;
  edge?: string;
  deviceKey?: string;
  accountKey?: string;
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

  save(key: string, token: string, edge: string | null, secrets: VaultSecrets = {}): void {
    const mem: VaultEntry = { token, edge, deviceKey: secrets.deviceKey ?? null, accountKey: secrets.accountKey ?? null };
    this.memory.set(key, mem);
    const f = this.read();
    if (this.persists()) {
      const c = this.cipher();
      const entry: StoredEntry = { data: c.encrypt(token).toString("base64"), savedAt: new Date().toISOString() };
      if (edge) entry.edge = c.encrypt(edge).toString("base64");
      for (const field of SECRET_FIELDS) {
        const v = mem[field];
        if (v) entry[field] = c.encrypt(v).toString("base64");
      }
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
      const opt = (v: unknown) => (typeof v === "string" && v ? c.decrypt(Buffer.from(v, "base64")) : null);
      const edge = opt(stored.edge);
      // A secret that no longer decrypts is dropped, not the sign-in: the app makes or fetches it again.
      const soft = (v: unknown) => {
        try {
          return opt(v);
        } catch {
          return null;
        }
      };
      const entry: VaultEntry = { token, edge, deviceKey: soft(stored.deviceKey), accountKey: soft(stored.accountKey) };
      this.memory.set(key, entry);
      return entry;
    } catch (err) {
      this.log.error("[direct] stored Hub token can't be decrypted:", err instanceof Error ? err.message : err);
      return null;
    }
  }

  /**
   * Changes the zero-access secrets of a saved sign-in (a key fetched or made
   * later). Nothing happens without a sign-in for `key`: they belong to it.
   * Returns whether the sign-in exists.
   */
  update(key: string, secrets: VaultSecrets): boolean {
    const current = this.load(key);
    if (!current) return false;
    const next: VaultEntry = { ...current };
    for (const field of SECRET_FIELDS) if (field in secrets) next[field] = secrets[field] ?? null;
    this.memory.set(key, next);
    if (!this.persists()) return true;
    const f = this.read();
    const stored = f.tokens[key];
    if (!stored) return true; // in memory only (saved while the OS had no encryption)
    const c = this.cipher();
    for (const field of SECRET_FIELDS) {
      if (!(field in secrets)) continue;
      const v = next[field];
      if (v) stored[field] = c.encrypt(v).toString("base64");
      else delete stored[field];
    }
    this.write(f);
    return true;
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
