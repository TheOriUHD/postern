/**
 * Zero-access, web: this browser remembers the account key K, so a restarted Hub is unlocked
 * without asking for the password again (the native apps keep K in the Keychain the same way).
 *
 * K is stored sealed with AES-GCM under a key the browser made non-extractable: page script can
 * use that key but never read its bytes, so the stored record alone (a copied profile folder,
 * an IndexedDB dump) doesn't give K away. Signing out deletes both. One record per user, in this
 * origin's IndexedDB (each Hub address has its own).
 */

const DB = "postern-keys";
const STORE = "account";
const VERSION = 1;

interface Rec {
  userId: string;
  wrap: CryptoKey;
  iv: Uint8Array<ArrayBuffer>;
  sealed: ArrayBuffer;
}

function available(): boolean {
  return typeof indexedDB !== "undefined" && typeof crypto !== "undefined" && !!crypto.subtle;
}

function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB, VERSION);
    req.onupgradeneeded = () => {
      if (!req.result.objectStoreNames.contains(STORE)) req.result.createObjectStore(STORE, { keyPath: "userId" });
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

async function run<T>(mode: IDBTransactionMode, f: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await open();
  try {
    return await new Promise<T>((resolve, reject) => {
      const tx = db.transaction(STORE, mode);
      const req = f(tx.objectStore(STORE));
      tx.oncomplete = () => resolve(req.result);
      tx.onerror = () => reject(tx.error);
      tx.onabort = () => reject(tx.error);
    });
  } finally {
    db.close();
  }
}

const aad = (userId: string) => new TextEncoder().encode("postern account key v1|" + userId);

/** Remembers K for this user (replacing what was there). Never throws. */
export async function rememberAccountKey(userId: string, k: Uint8Array): Promise<void> {
  if (!available() || !userId || k.length !== 32) return;
  try {
    const wrap = await crypto.subtle.generateKey({ name: "AES-GCM", length: 256 }, false, ["encrypt", "decrypt"]);
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const sealed = await crypto.subtle.encrypt({ name: "AES-GCM", iv, additionalData: aad(userId) }, wrap, new Uint8Array(k));
    await run("readwrite", (s) => s.put({ userId, wrap, iv, sealed } satisfies Rec));
  } catch {
    /* private mode or no IndexedDB: the password is asked after a restart, as before */
  }
}

/** K remembered for this user, or null. */
export async function recallAccountKey(userId: string): Promise<Uint8Array | null> {
  if (!available() || !userId) return null;
  try {
    const rec = (await run("readonly", (s) => s.get(userId))) as Rec | undefined;
    if (!rec) return null;
    const k = new Uint8Array(await crypto.subtle.decrypt({ name: "AES-GCM", iv: rec.iv, additionalData: aad(userId) }, rec.wrap, rec.sealed));
    return k.length === 32 ? k : null;
  } catch {
    return null;
  }
}

/** Forgets every remembered key in this browser (sign-out, lost session, a key that no longer works). */
export async function forgetAccountKeys(): Promise<void> {
  if (!available()) return;
  try {
    await run("readwrite", (s) => s.clear());
  } catch {
    /* nothing stored */
  }
}
