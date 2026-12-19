/**
 * Zero-access encryption, device side (docs/dev/ZERO-ACCESS.md). Must stay
 * byte-for-byte equal to hub/internal/zakeys (Go): the same Argon2id, HKDF
 * labels, AES-GCM format and additional data.
 *
 * The password never leaves the device. It becomes `authKey` (sent where the
 * password was sent) and `pwKey` (unwraps the account key K, which unwraps the
 * user's data key, which the device sends to the Hub to unlock it).
 */
import { argon2id } from "hash-wasm";
import type { AccountEncryption, EncryptionKDF, User } from "@postern/protocol";
import type { ApiClient } from "./api";

export const DEFAULT_KDF = { t: 3, m: 64 * 1024, p: 1 } as const;

export interface DerivedKeys {
  authKey: string;
  pwKey: Uint8Array;
}

const te = new TextEncoder();

export function b64(b: Uint8Array): string {
  let s = "";
  for (const x of b) s += String.fromCharCode(x);
  return btoa(s);
}

export function unb64(s: string): Uint8Array {
  const bin = atob(s);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

export function randomBytes(n: number): Uint8Array {
  return crypto.getRandomValues(new Uint8Array(n));
}

async function hkdf(secret: Uint8Array, info: string): Promise<Uint8Array> {
  const key = await crypto.subtle.importKey("raw", secret as BufferSource, "HKDF", false, ["deriveBits"]);
  const bits = await crypto.subtle.deriveBits({ name: "HKDF", hash: "SHA-256", salt: new Uint8Array(0), info: te.encode(info) }, key, 256);
  return new Uint8Array(bits);
}

/** Turns the password into what this device sends and what it keeps. */
export async function deriveKeys(password: string, kdf: EncryptionKDF): Promise<DerivedKeys> {
  if (kdf.kdf !== "argon2id" || !kdf.salt || !kdf.t || !kdf.m || !kdf.p) throw new Error("unsupported key derivation");
  const m = await argon2id({
    password: te.encode(password),
    salt: unb64(kdf.salt),
    iterations: kdf.t,
    memorySize: kdf.m,
    parallelism: kdf.p,
    hashLength: 32,
    outputType: "binary",
  });
  return { authKey: b64(await hkdf(m, "postern-auth-v1")), pwKey: await hkdf(m, "postern-enc-v1") };
}

export async function recoveryAuth(recoveryKey: Uint8Array): Promise<string> {
  return b64(await hkdf(recoveryKey, "postern-recovery-auth-v1"));
}

export async function kcv(key: Uint8Array): Promise<Uint8Array> {
  const k = await crypto.subtle.importKey("raw", key as BufferSource, { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
  return new Uint8Array(await crypto.subtle.sign("HMAC", k, te.encode("postern-kcv-v1")));
}

async function aes(key: Uint8Array): Promise<CryptoKey> {
  return crypto.subtle.importKey("raw", key as BufferSource, "AES-GCM", false, ["encrypt", "decrypt"]);
}

/** AES-256-GCM: version byte 1, 12-byte nonce, ciphertext and tag (the Hub's vault format). */
export async function seal(key: Uint8Array, plaintext: Uint8Array, aad: string): Promise<Uint8Array> {
  const nonce = randomBytes(12);
  const ct = new Uint8Array(await crypto.subtle.encrypt({ name: "AES-GCM", iv: nonce as BufferSource, additionalData: te.encode(aad) }, await aes(key), plaintext as BufferSource));
  const out = new Uint8Array(1 + 12 + ct.length);
  out[0] = 1;
  out.set(nonce, 1);
  out.set(ct, 13);
  return out;
}

export class WrongKeyError extends Error {}

export async function open(key: Uint8Array, data: Uint8Array, aad: string): Promise<Uint8Array> {
  if (data.length < 1 + 12 + 16 || data[0] !== 1) throw new WrongKeyError("wrong key");
  try {
    return new Uint8Array(
      await crypto.subtle.decrypt({ name: "AES-GCM", iv: data.slice(1, 13) as BufferSource, additionalData: te.encode(aad) }, await aes(key), data.slice(13) as BufferSource),
    );
  } catch {
    throw new WrongKeyError("wrong key");
  }
}

export const aadAccountKey = (userId: string) => `account-key:${userId}`;
export const aadAccountKeyRecovery = (userId: string) => `account-key-recovery:${userId}`;
export const aadDataKey = (userId: string) => `dek:${userId}`;

const B32 = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";

/** A recovery key as 13 groups of 4 characters (RFC 4648 base32, no padding). */
export function formatRecoveryKey(k: Uint8Array): string {
  let bits = 0;
  let value = 0;
  let s = "";
  for (const x of k) {
    value = (value << 8) | x;
    bits += 8;
    while (bits >= 5) {
      s += B32[(value >>> (bits - 5)) & 31];
      bits -= 5;
    }
  }
  if (bits > 0) s += B32[(value << (5 - bits)) & 31];
  return s.match(/.{1,4}/g)!.join("-");
}

export function parseRecoveryKey(input: string): Uint8Array {
  const s = input.toUpperCase().replace(/[\s-]/g, "").replace(/0/g, "O").replace(/1/g, "I").replace(/8/g, "B");
  const out: number[] = [];
  let bits = 0;
  let value = 0;
  for (const c of s) {
    const i = B32.indexOf(c);
    if (i < 0) throw new Error("That isn't a recovery key.");
    value = (value << 5) | i;
    bits += 5;
    if (bits >= 8) {
      out.push((value >>> (bits - 8)) & 255);
      bits -= 8;
    }
  }
  if (out.length !== 32) throw new Error("That isn't a recovery key.");
  return new Uint8Array(out);
}

/** Unwraps the user's data key from what GET /account/encryption returned. */
export async function dataKeyFrom(enc: AccountEncryption, userId: string, k: Uint8Array): Promise<Uint8Array> {
  if (!enc.wrappedDek) throw new Error("no wrapped data key");
  return open(k, unb64(enc.wrappedDek), aadDataKey(userId));
}

/** Unwraps the account key K with the password's key. */
export async function accountKeyFrom(enc: AccountEncryption, userId: string, pwKey: Uint8Array): Promise<Uint8Array> {
  if (!enc.wrappedK) throw new Error("no wrapped account key");
  return open(pwKey, unb64(enc.wrappedK), aadAccountKey(userId));
}

/** A fresh KDF with the default parameters. */
export function newKdf(): EncryptionKDF {
  return { kdf: "argon2id", salt: b64(randomBytes(16)), ...DEFAULT_KDF };
}

// ───────────────────────────── the device's state ──


/**
 * One account's zero-access state on this device: turns typed passwords into auth keys,
 * holds the account key K in memory and unlocks the Hub when it is locked.
 * (The web app keeps K for the tab only; native apps also keep it in secure storage.)
 */
// ── Sealing to a device (push previews, pairing, app sign-in) ──
//
// Same format as hub/internal/zakeys SealTo: 0x01 | ephemeral P-256 public key (65) | nonce (12)
// | AES-256-GCM, key = HKDF-SHA256(ECDH, salt = ephemeral ‖ recipient, info = purpose).

export const PURPOSE_PUSH = "postern-push-v1";
export const PURPOSE_PAIRING = "postern-pairing-v1";

const ECDH_P256 = { name: "ECDH", namedCurve: "P-256" } as const;

/** A device key pair; the public half is the 65-byte uncompressed point. */
export interface DeviceKey {
  privateKey: CryptoKey;
  publicKey: Uint8Array;
}

export async function newDeviceKey(): Promise<DeviceKey> {
  const pair = await crypto.subtle.generateKey(ECDH_P256, false, ["deriveBits"]);
  return { privateKey: pair.privateKey, publicKey: new Uint8Array(await crypto.subtle.exportKey("raw", pair.publicKey)) };
}

async function boxKey(shared: ArrayBuffer, eph: Uint8Array, recipient: Uint8Array, purpose: string): Promise<Uint8Array> {
  const salt = new Uint8Array(eph.length + recipient.length);
  salt.set(eph);
  salt.set(recipient, eph.length);
  const key = await crypto.subtle.importKey("raw", shared, "HKDF", false, ["deriveBits"]);
  return new Uint8Array(await crypto.subtle.deriveBits({ name: "HKDF", hash: "SHA-256", salt, info: te.encode(purpose) }, key, 256));
}

/** Encrypts plaintext so only the holder of the device's private key can open it. */
export async function sealTo(recipientPublicKey: Uint8Array, plaintext: Uint8Array, purpose: string): Promise<Uint8Array> {
  if (recipientPublicKey.length !== 65 || recipientPublicKey[0] !== 4) throw new Error("not a P-256 public key");
  const recipient = await crypto.subtle.importKey("raw", recipientPublicKey as BufferSource, ECDH_P256, false, []);
  const eph = await crypto.subtle.generateKey(ECDH_P256, true, ["deriveBits"]);
  const ephPub = new Uint8Array(await crypto.subtle.exportKey("raw", eph.publicKey));
  const shared = await crypto.subtle.deriveBits({ name: "ECDH", public: recipient }, eph.privateKey, 256);
  const inner = await seal(await boxKey(shared, ephPub, recipientPublicKey, purpose), plaintext, purpose);
  const out = new Uint8Array(1 + 65 + inner.length - 1);
  out[0] = 1;
  out.set(ephPub, 1);
  out.set(inner.subarray(1), 66);
  return out;
}

/** Opens what sealTo (or the Hub's zakeys.SealTo) sealed to this device. */
export async function openSealed(device: DeviceKey, box: Uint8Array, purpose: string): Promise<Uint8Array> {
  if (box.length < 1 + 65 + 12 + 16 || box[0] !== 1) throw new WrongKeyError("not a sealed box");
  const ephPub = box.slice(1, 66);
  let eph: CryptoKey;
  try {
    eph = await crypto.subtle.importKey("raw", ephPub as BufferSource, ECDH_P256, false, []);
  } catch {
    throw new WrongKeyError("not a sealed box");
  }
  const shared = await crypto.subtle.deriveBits({ name: "ECDH", public: eph }, device.privateKey, 256);
  const inner = new Uint8Array(box.length - 65);
  inner[0] = 1;
  inner.set(box.subarray(66), 1);
  return open(await boxKey(shared, ephPub, device.publicKey, purpose), inner, purpose);
}

export class ZeroAccess {
  private kdfs = new Map<string, EncryptionKDF>();
  private derived = new Map<string, DerivedKeys>();
  private user: Pick<User, "id" | "email" | "zeroAccess"> | null = null;
  private k: Uint8Array | null = null;

  constructor(private api: ApiClient) {
    api.passwordProof = (password, email) => this.proof(password, email);
  }

  /** The signed-in user (after sign-in, a session check or a change). */
  setUser(user: Pick<User, "id" | "email" | "zeroAccess"> | null): void {
    if (user?.id !== this.user?.id) this.k = null;
    this.user = user;
  }

  /** The signed-in user this key state belongs to. */
  get userId(): string | null {
    return this.user?.id ?? null;
  }

  get hasAccountKey(): boolean {
    return this.k !== null;
  }

  /** Native apps: restore K from secure storage; web: not used. */
  setAccountKey(k: Uint8Array | null): void {
    this.k = k;
  }

  get accountKey(): Uint8Array | null {
    return this.k;
  }

  /** Whether this address signs in with an encryption password (for showing recovery on the sign-in page). */
  async usesEncryptionPassword(email: string): Promise<boolean> {
    return (await this.kdfFor(email).catch(() => ({ kdf: "none" }) as EncryptionKDF)).kdf === "argon2id";
  }

  private async kdfFor(email: string): Promise<EncryptionKDF> {
    const key = email.trim().toLowerCase();
    let kdf = this.kdfs.get(key);
    if (!kdf) {
      kdf = await this.api.auth.prelogin(key);
      this.kdfs.set(key, kdf);
    }
    return kdf;
  }

  private async derive(password: string, kdf: EncryptionKDF): Promise<DerivedKeys> {
    const id = `${kdf.salt}|${kdf.t}|${kdf.m}|${kdf.p}|${password}`;
    let d = this.derived.get(id);
    if (!d) {
      d = await deriveKeys(password, kdf);
      this.derived.clear(); // keep only the latest
      this.derived.set(id, d);
    }
    return d;
  }

  /** What to send for a typed password. */
  async proof(password: string, email?: string): Promise<string> {
    const addr = email ?? this.user?.email;
    if (!addr) return password;
    const kdf = await this.kdfFor(addr);
    if (kdf.kdf !== "argon2id") return password;
    return (await this.derive(password, kdf)).authKey;
  }

  /**
   * After a password sign-in: unwraps K with the password the user just typed and unlocks the
   * Hub if it is locked. Returns false when the account has no encryption password.
   */
  async afterPasswordSignIn(user: User, password: string): Promise<boolean> {
    this.setUser(user);
    if (!user.zeroAccess) return false;
    return this.unlockWithPassword(password);
  }

  /** Unlocks with the password (the Hub was locked and this device has no K). */
  async unlockWithPassword(password: string): Promise<boolean> {
    const u = this.user;
    if (!u) throw new Error("not signed in");
    const enc = await this.api.account.encryption();
    if (!enc.enabled || !enc.kdf) return false;
    const keys = await this.derive(password, enc.kdf);
    this.k = await accountKeyFrom(enc, u.id, keys.pwKey);
    if (enc.locked) await this.api.account.unlock(b64(await dataKeyFrom(enc, u.id, this.k)));
    return true;
  }

  /** The account key sealed to another device's public key (base64), or undefined without K. */
  async sealAccountKeyFor(publicKeyB64: string): Promise<string | undefined> {
    if (!this.k) return undefined;
    return b64(await sealTo(unb64(publicKeyB64), this.k, PURPOSE_PAIRING));
  }

  /**
   * For approving another device (pairing, app sign-in): the account key sealed to its key, when
   * this account has an encryption password. Without K in memory, a password just typed for the
   * approval gets it. Undefined when there is nothing to pass (the other device then asks for
   * the password itself).
   */
  async accountKeyForDevice(publicKeyB64: string | undefined, password?: string): Promise<string | undefined> {
    if (!publicKeyB64 || !this.user?.zeroAccess) return undefined;
    if (!this.k && password) await this.unlockWithPassword(password).catch(() => false);
    return this.sealAccountKeyFor(publicKeyB64).catch(() => undefined);
  }

  /** Takes the account key another device sealed to this one (pairing, app sign-in) and unlocks if needed. */
  async acceptSealedAccountKey(device: DeviceKey, sealedB64: string): Promise<boolean> {
    const k = await openSealed(device, unb64(sealedB64), PURPOSE_PAIRING);
    if (k.length !== 32) throw new WrongKeyError("not an account key");
    this.k = k;
    return this.unlockWithAccountKey().catch(() => false);
  }

  /** Unlocks the Hub with the K this device holds. False if it holds none. */
  async unlockWithAccountKey(): Promise<boolean> {
    const u = this.user;
    if (!u || !this.k) return false;
    const enc = await this.api.account.encryption();
    if (!enc.enabled) return false;
    if (enc.locked) await this.api.account.unlock(b64(await dataKeyFrom(enc, u.id, this.k)));
    return true;
  }

  /** Turns the encryption password on; returns the recovery key to show once. */
  async enable(password: string): Promise<{ recoveryKey: string; state: AccountEncryption }> {
    const u = this.user;
    if (!u) throw new Error("not signed in");
    const dek = unb64((await this.api.account.encryptionKey(password)).key);
    const kdf = newKdf();
    const keys = await deriveKeys(password, kdf);
    const k = randomBytes(32);
    const rec = randomBytes(32);
    const wrappedK = await seal(keys.pwKey, k, aadAccountKey(u.id));
    const wrappedKRecovery = await seal(rec, k, aadAccountKeyRecovery(u.id));
    const wrappedDek = await seal(k, dek, aadDataKey(u.id));
    // Check our own work before the Hub forgets how to open the data key.
    const k2 = await open(keys.pwKey, wrappedK, aadAccountKey(u.id));
    const d2 = await open(k2, wrappedDek, aadDataKey(u.id));
    if (b64(d2) !== b64(dek) || b64(await open(rec, wrappedKRecovery, aadAccountKeyRecovery(u.id))) !== b64(k)) {
      throw new Error("The keys didn't check out. Nothing was changed.");
    }
    const state = await this.api.account.enableEncryption({
      password,
      authKey: keys.authKey,
      kdf,
      wrappedK: b64(wrappedK),
      wrappedKRecovery: b64(wrappedKRecovery),
      recoveryAuth: await recoveryAuth(rec),
      wrappedDek: b64(wrappedDek),
      kcv: b64(await kcv(dek)),
    });
    this.k = k;
    this.kdfs.set(u.email.toLowerCase(), kdf);
    this.user = { ...u, zeroAccess: true };
    return { recoveryKey: formatRecoveryKey(rec), state };
  }

  /** Changes the encryption password: only K is wrapped again. */
  async changePassword(current: string, next: string): Promise<AccountEncryption> {
    const u = this.user;
    if (!u) throw new Error("not signed in");
    const enc = await this.api.account.encryption();
    if (!enc.enabled || !enc.kdf) throw new Error("This account has no encryption password.");
    const old = await this.derive(current, enc.kdf);
    const k = await accountKeyFrom(enc, u.id, old.pwKey);
    const kdf = newKdf();
    const keys = await deriveKeys(next, kdf);
    const state = await this.api.account.changeEncryptionPassword({
      password: current,
      authKey: keys.authKey,
      kdf,
      wrappedK: b64(await seal(keys.pwKey, k, aadAccountKey(u.id))),
    });
    this.k = k;
    this.kdfs.set(u.email.toLowerCase(), kdf);
    return state;
  }

  /** Turns it off; `newPassword` becomes a normal password. */
  async disable(current: string, newPassword: string): Promise<AccountEncryption> {
    const u = this.user;
    if (!u) throw new Error("not signed in");
    const state = await this.api.account.disableEncryption(current, newPassword);
    this.k = null;
    this.kdfs.set(u.email.toLowerCase(), { kdf: "none" });
    this.user = { ...u, zeroAccess: false };
    return state;
  }

  /** Forgot the password: the recovery key sets a new one (then sign in with it). */
  async recover(email: string, recoveryKeyText: string, newPassword: string): Promise<void> {
    const rec = parseRecoveryKey(recoveryKeyText);
    const begin = await this.api.auth.recoverBegin(email, await recoveryAuth(rec));
    const k = await open(rec, unb64(begin.wrappedKRecovery), aadAccountKeyRecovery(begin.userId));
    const kdf = newKdf();
    const keys = await deriveKeys(newPassword, kdf);
    await this.api.auth.recoverFinish({ token: begin.token, authKey: keys.authKey, kdf, wrappedK: b64(await seal(keys.pwKey, k, aadAccountKey(begin.userId))) });
    this.kdfs.set(email.trim().toLowerCase(), kdf);
  }
}
