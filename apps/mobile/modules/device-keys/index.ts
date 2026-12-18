import { requireOptionalNativeModule } from "expo";

/**
 * Zero-access on this device (docs/dev/ZERO-ACCESS.md, "Device keys, sealed pushes and pairing"):
 * the P-256 device key in the Android Keystore, sealed boxes (purposes below), the account key K
 * and unlocking the Hub with it. The crypto runs natively (Hermes has no WebCrypto), and the push
 * handler (PosternMessagingService) uses the same keys when the app isn't running.
 *
 * Optional at runtime: Expo Go and iOS builds have no module; `isAvailable()` is then false and
 * zero-access features stay off on this device.
 */
export const PURPOSE_PUSH = "postern-push-v1";
export const PURPOSE_PAIRING = "postern-pairing-v1";
export type Purpose = typeof PURPOSE_PUSH | typeof PURPOSE_PAIRING;

/** What unlocking the Hub with the account key came to. */
export type UnlockResult = "unlocked" | "notLocked" | "noKey" | "noConfig" | "wrongKey" | "failed";

/** What the native side needs to unlock the Hub without the app (wake pushes). */
export interface UnlockConfig {
  hubUrl: string;
  token: string;
  userId: string;
  edgeHeaders?: Record<string, string>;
}

interface NativeDeviceKeys {
  readonly available: boolean;
  publicKey(): Promise<string>;
  openSealed(box: string, purpose: string): Promise<string>;
  sealTo(publicKey: string, plaintext: string, purpose: string): Promise<string>;
  accountKey(): Promise<string | null>;
  setAccountKey(key: string | null): Promise<void>;
  setUnlockConfig(json: string | null): Promise<void>;
  unlockHub(): Promise<string>;
  reset(): Promise<void>;
}

const native = requireOptionalNativeModule<NativeDeviceKeys>("PosternDeviceKeys");

function need(): NativeDeviceKeys {
  if (!native?.available) throw new Error("device keys are not available on this build");
  return native;
}

export function isAvailable(): boolean {
  return native?.available === true;
}

/** This device's public key: 65-byte uncompressed P-256 point, base64. Made on first use. */
export function publicKey(): Promise<string> {
  return need().publicKey();
}

/** Opens a box sealed to this device; resolves with the plaintext (base64). */
export function openSealed(box: string, purpose: Purpose): Promise<string> {
  return need().openSealed(box, purpose);
}

/** Seals plaintext (base64) to another device's public key (base64); resolves with the box (base64). */
export function sealTo(publicKey: string, plaintext: string, purpose: Purpose): Promise<string> {
  return need().sealTo(publicKey, plaintext, purpose);
}

/** The account key K (base64, 32 bytes), or null when this device has none. */
export async function accountKey(): Promise<string | null> {
  if (!isAvailable()) return null;
  return (await need().accountKey()) ?? null;
}

/** Keeps K (null forgets it). A running in-app engine is given it too. */
export function setAccountKey(key: string | null): Promise<void> {
  return need().setAccountKey(key);
}

export function setUnlockConfig(config: UnlockConfig | null): Promise<void> {
  return need().setUnlockConfig(config ? JSON.stringify(config) : null);
}

/** Unlocks a locked Hub with K straight from this device (used when mail comes through the Hub). */
export async function unlockHub(): Promise<UnlockResult> {
  return (await need().unlockHub()) as UnlockResult;
}

/** Sign-out: deletes the device key, K and the unlock config. */
export async function reset(): Promise<void> {
  if (!isAvailable()) return;
  await need().reset();
}
