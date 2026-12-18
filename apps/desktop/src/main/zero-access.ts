/**
 * Zero-access encryption, the desktop's part (docs/dev/ZERO-ACCESS.md, phase 2),
 * without Electron imports (unit-tested with `node --test`).
 *
 * - The device key: a P-256 key pair made once per sign-in. Its public half
 *   (65-byte uncompressed point) goes to the Hub with the app sign-in
 *   (`device_key`, base64url) or `PUT /api/v1/devices/current/key`; the private
 *   scalar is kept with the device token, encrypted with safeStorage.
 * - Sealed boxes, byte for byte like hub/internal/zakeys SealTo and
 *   packages/core sealTo/openSealed:
 *     0x01 | ephemeral public key (65) | nonce (12) | AES-256-GCM ciphertext and tag
 *     key = HKDF-SHA256(ECDH x-coordinate, salt = ephemeral ‖ recipient, info = purpose),
 *     additional data = purpose.
 *   Written with node:crypto rather than @postern/core: the main process must
 *   persist the private key, and core's WebCrypto device keys aren't extractable.
 */
import crypto from "node:crypto";

export const PURPOSE_PUSH = "postern-push-v1";
export const PURPOSE_PAIRING = "postern-pairing-v1";

const CURVE = "prime256v1";
const PUBLIC_LEN = 65;
const NONCE_LEN = 12;
const TAG_LEN = 16;

/** A device key as stored: both halves in standard base64. */
export interface DeviceKeyPair {
  /** The 32-byte private scalar. */
  privateKey: string;
  /** The 65-byte uncompressed public point. */
  publicKey: string;
}

export class SealedBoxError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "SealedBoxError";
  }
}

export function newDeviceKey(): DeviceKeyPair {
  const ecdh = crypto.createECDH(CURVE);
  ecdh.generateKeys();
  return { privateKey: ecdh.getPrivateKey().toString("base64"), publicKey: ecdh.getPublicKey(null, "uncompressed").toString("base64") };
}

/** Parses a stored device key; null when it isn't one (the public half must belong to the private one). */
export function parseDeviceKey(v: unknown): DeviceKeyPair | null {
  if (!v || typeof v !== "object") return null;
  const { privateKey, publicKey } = v as Partial<DeviceKeyPair>;
  if (typeof privateKey !== "string" || typeof publicKey !== "string") return null;
  try {
    const d = Buffer.from(privateKey, "base64");
    if (d.length !== 32) return null;
    const ecdh = crypto.createECDH(CURVE);
    ecdh.setPrivateKey(d);
    if (!ecdh.getPublicKey(null, "uncompressed").equals(Buffer.from(publicKey, "base64"))) return null;
    return { privateKey, publicKey };
  } catch {
    return null;
  }
}

/** The public key for the app-login URL's `device_key` (base64url, no padding). */
export function publicKeyParam(key: DeviceKeyPair): string {
  return Buffer.from(key.publicKey, "base64").toString("base64url");
}

function boxKey(shared: Buffer, eph: Buffer, recipient: Buffer, purpose: string): Buffer {
  return Buffer.from(crypto.hkdfSync("sha256", shared, Buffer.concat([eph, recipient]), Buffer.from(purpose, "utf8"), 32));
}

function isPublicKey(b: Buffer): boolean {
  if (b.length !== PUBLIC_LEN || b[0] !== 4) return false;
  try {
    crypto.ECDH.convertKey(b, CURVE, undefined, undefined, "uncompressed");
    return true;
  } catch {
    return false;
  }
}

/** Encrypts `plaintext` so only the holder of the recipient's private key can open it. */
export function sealTo(recipientPublicKey: Buffer, plaintext: Buffer, purpose: string): Buffer {
  if (!isPublicKey(recipientPublicKey)) throw new SealedBoxError("not a P-256 public key");
  const eph = crypto.createECDH(CURVE);
  eph.generateKeys();
  const ephPub = eph.getPublicKey(null, "uncompressed");
  const key = boxKey(eph.computeSecret(recipientPublicKey), ephPub, recipientPublicKey, purpose);
  const nonce = crypto.randomBytes(NONCE_LEN);
  const c = crypto.createCipheriv("aes-256-gcm", key, nonce);
  c.setAAD(Buffer.from(purpose, "utf8"));
  const ct = Buffer.concat([c.update(plaintext), c.final(), c.getAuthTag()]);
  return Buffer.concat([Buffer.from([1]), ephPub, nonce, ct]);
}

/** Opens what sealTo (or the Hub's / another device's SealTo) sealed to this device. */
export function openSealed(device: DeviceKeyPair, box: Buffer, purpose: string): Buffer {
  if (box.length < 1 + PUBLIC_LEN + NONCE_LEN + TAG_LEN || box[0] !== 1) throw new SealedBoxError("not a sealed box");
  const ephPub = box.subarray(1, 1 + PUBLIC_LEN);
  const nonce = box.subarray(1 + PUBLIC_LEN, 1 + PUBLIC_LEN + NONCE_LEN);
  const ct = box.subarray(1 + PUBLIC_LEN + NONCE_LEN, box.length - TAG_LEN);
  const tag = box.subarray(box.length - TAG_LEN);
  const ecdh = crypto.createECDH(CURVE);
  let shared: Buffer;
  try {
    ecdh.setPrivateKey(Buffer.from(device.privateKey, "base64"));
    shared = ecdh.computeSecret(ephPub);
  } catch {
    throw new SealedBoxError("not a sealed box");
  }
  const key = boxKey(shared, Buffer.from(ephPub), Buffer.from(device.publicKey, "base64"), purpose);
  try {
    const d = crypto.createDecipheriv("aes-256-gcm", key, nonce);
    d.setAAD(Buffer.from(purpose, "utf8"));
    d.setAuthTag(tag);
    return Buffer.concat([d.update(ct), d.final()]);
  } catch {
    throw new SealedBoxError("wrong key");
  }
}

/** The account key K from a box sealed to this device (app sign-in, pairing): base64 of 32 bytes. */
export function openAccountKey(device: DeviceKeyPair, sealedB64: string): string {
  const k = openSealed(device, Buffer.from(sealedB64, "base64"), PURPOSE_PAIRING);
  if (k.length !== 32) throw new SealedBoxError("not an account key");
  return k.toString("base64");
}

/** Seals the account key K (base64) to another device's public key (base64), for approving it. */
export function sealAccountKey(accountKeyB64: string, recipientPublicKeyB64: string): string {
  const k = Buffer.from(accountKeyB64, "base64");
  if (k.length !== 32) throw new SealedBoxError("not an account key");
  return sealTo(Buffer.from(recipientPublicKeyB64, "base64"), k, PURPOSE_PAIRING).toString("base64");
}

/** A usable account key: base64 of exactly 32 bytes (else null). */
export function usableAccountKey(v: unknown): string | null {
  if (typeof v !== "string" || !v) return null;
  try {
    return Buffer.from(v, "base64").length === 32 && /^[A-Za-z0-9+/]+={0,2}$/.test(v) ? v : null;
  } catch {
    return null;
  }
}
