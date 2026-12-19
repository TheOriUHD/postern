/**
 * Zero-access encryption in the portal (docs/dev/ZERO-ACCESS.md, API.md "Encryption").
 * The encryption password and every key stay in this tab; the service only relays wrapped values.
 * Built on @postern/core's zeroaccess so the bytes match the Hub (Go) exactly.
 */
import {
  aadAccountKey,
  aadAccountKeyRecovery,
  aadDataKey,
  b64,
  deriveKeys,
  formatRecoveryKey,
  kcv,
  newKdf,
  open,
  randomBytes,
  recoveryAuth,
  seal,
  sealTo,
  unb64,
} from "@postern/core";
import type { EncryptionKDF } from "@postern/protocol";
import type { Encryption } from "./types";

export const PURPOSE_HOSTED_UNLOCK = "postern-hosted-unlock-v1";
export const EXPORT_INFO = "postern-export-v1";

const te = new TextEncoder();

/** HKDF-SHA256 with an empty salt, 32 bytes (the same construction zeroaccess.ts uses inside). */
export async function hkdf(secret: Uint8Array, info: string): Promise<Uint8Array> {
  const key = await crypto.subtle.importKey("raw", secret as BufferSource, "HKDF", false, ["deriveBits"]);
  const bits = await crypto.subtle.deriveBits({ name: "HKDF", hash: "SHA-256", salt: new Uint8Array(0), info: te.encode(info) }, key, 256);
  return new Uint8Array(bits);
}

export const aadExport = (hubUserId: string) => `export:${hubUserId}`;

export interface SetupResult {
  /** The body of POST /api/encryption/setup. */
  body: {
    authKey: string;
    kdf: EncryptionKDF;
    wrappedK: string;
    wrappedKRecovery: string;
    recoveryAuth: string;
    wrappedDek: string;
    kcv: string;
  };
  /** Shown once; the person keeps it. */
  recoveryKey: string;
  /** Sent sealed to the running Hub to unlock it. Never stored. */
  dek: Uint8Array;
}

/**
 * Makes everything for a new encryption password: K, the recovery key, the data key, each
 * wrapped, then opened again to make sure what goes to the Hub works.
 */
export async function setupEncryption(password: string, hubUserId: string, kdf: EncryptionKDF = newKdf()): Promise<SetupResult> {
  const keys = await deriveKeys(password, kdf);
  const k = randomBytes(32);
  const rec = randomBytes(32);
  const dek = randomBytes(32);
  const wrappedK = await seal(keys.pwKey, k, aadAccountKey(hubUserId));
  const wrappedKRecovery = await seal(rec, k, aadAccountKeyRecovery(hubUserId));
  const wrappedDek = await seal(k, dek, aadDataKey(hubUserId));
  // Check the round trip before anything leaves the tab.
  const k1 = await open(keys.pwKey, wrappedK, aadAccountKey(hubUserId));
  const k2 = await open(rec, wrappedKRecovery, aadAccountKeyRecovery(hubUserId));
  const d1 = await open(k1, wrappedDek, aadDataKey(hubUserId));
  if (!equal(k1, k) || !equal(k2, k) || !equal(d1, dek)) throw new Error("The keys didn't check out. Try again.");
  return {
    body: {
      authKey: keys.authKey,
      kdf,
      wrappedK: b64(wrappedK),
      wrappedKRecovery: b64(wrappedKRecovery),
      recoveryAuth: await recoveryAuth(rec),
      wrappedDek: b64(wrappedDek),
      kcv: b64(await kcv(dek)),
    },
    recoveryKey: formatRecoveryKey(rec),
    dek,
  };
}

function equal(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  let d = 0;
  for (let i = 0; i < a.length; i++) d |= a[i]! ^ b[i]!;
  return d === 0;
}

function need(enc: Encryption, field: "kdf" | "wrappedK" | "wrappedDek" | "wrappedKRecovery"): void {
  if (!enc.set || !enc[field]) throw new Error("Encryption isn't set up for this account yet.");
}

/** Opens the account key K with the encryption password. Wrong password: WrongKeyError. */
export async function accountKey(enc: Encryption, password: string): Promise<{ k: Uint8Array; authKey: string }> {
  need(enc, "kdf");
  need(enc, "wrappedK");
  const keys = await deriveKeys(password, enc.kdf!);
  const k = await open(keys.pwKey, unb64(enc.wrappedK!), aadAccountKey(enc.hubUserId));
  return { k, authKey: keys.authKey };
}

export async function dataKey(enc: Encryption, k: Uint8Array): Promise<Uint8Array> {
  need(enc, "wrappedDek");
  return open(k, unb64(enc.wrappedDek!), aadDataKey(enc.hubUserId));
}

/** Wraps K for a new encryption password: the body of POST /api/encryption/password (minus currentAuthKey). */
export async function rewrap(k: Uint8Array, hubUserId: string, newPassword: string, kdf: EncryptionKDF = newKdf()) {
  const keys = await deriveKeys(newPassword, kdf);
  return { authKey: keys.authKey, kdf, wrappedK: b64(await seal(keys.pwKey, k, aadAccountKey(hubUserId))) };
}

/** Opens K with the recovery key (from POST /api/encryption/recover/begin). */
export async function accountKeyFromRecovery(rec: Uint8Array, userId: string, wrappedKRecovery: string): Promise<Uint8Array> {
  return open(rec, unb64(wrappedKRecovery), aadAccountKeyRecovery(userId));
}

/** The box POST /api/encryption/unlock carries: the data key, sealed to the running Hub's key. */
export async function unlockBox(hubPublicKey: string, dek: Uint8Array): Promise<string> {
  return b64(await sealTo(unb64(hubPublicKey), dek, PURPOSE_HOSTED_UNLOCK));
}

export async function exportKey(dek: Uint8Array): Promise<Uint8Array> {
  return hkdf(dek, EXPORT_INFO);
}

/** Decrypts an export the Hub sealed with HKDF(dek, "postern-export-v1"); returns the JSON text. */
export async function decryptExport(dek: Uint8Array, hubUserId: string, bytes: Uint8Array): Promise<string> {
  const plain = await open(await exportKey(dek), bytes, aadExport(hubUserId));
  return new TextDecoder().decode(plain);
}

/** postern-export-2026-12-19.json (the local date). */
export function exportFileName(now: Date = new Date()): string {
  const p = (n: number) => String(n).padStart(2, "0");
  return `postern-export-${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}.json`;
}
