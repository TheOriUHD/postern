import { ApiError, type ApiClient } from "@postern/core";
import * as SecureStore from "expo-secure-store";

import * as DeviceKeys from "../../modules/device-keys";

/**
 * Zero-access on this device (docs/dev/ZERO-ACCESS.md, phase 2): the device key, the account key
 * K and the sealed boxes that carry K between devices. All of it is native (modules/device-keys);
 * on a build without that module (Expo Go) every function here does nothing and returns nothing,
 * and the app works as before: pushes stay readable to the relay, and a locked Hub is unlocked
 * on another device.
 */

export const deviceKeysAvailable = DeviceKeys.isAvailable;

/** Diagnostics for developers; release builds stay quiet. */
function debug(...args: unknown[]): void {
  if (__DEV__) console.info("[device-keys]", ...args);
}

/** Standard base64 → base64url without padding (the app-login URL's `device_key`). */
export function toBase64Url(b64: string): string {
  return b64.replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** Bytes in a standard base64 string (no decoding needed). */
export function base64Length(b64: string): number {
  const s = b64.trim();
  if (!/^[A-Za-z0-9+/]*={0,2}$/.test(s) || s.length % 4 !== 0) return -1;
  return (s.length / 4) * 3 - (s.endsWith("==") ? 2 : s.endsWith("=") ? 1 : 0);
}

/** This device's public key (base64), made on first use; undefined without the module. */
export async function devicePublicKey(): Promise<string | undefined> {
  if (!DeviceKeys.isAvailable()) return undefined;
  try {
    return await DeviceKeys.publicKey();
  } catch (err) {
    debug("no device key", err);
    return undefined;
  }
}

/** The account key K (base64), or null. Never throws. */
export async function storedAccountKey(): Promise<string | null> {
  try {
    return await DeviceKeys.accountKey();
  } catch {
    return null;
  }
}

/** Keeps K (from the password unlock); a running engine gets it too. */
export async function keepAccountKey(key: string): Promise<void> {
  if (!DeviceKeys.isAvailable() || base64Length(key) !== 32) return;
  await DeviceKeys.setAccountKey(key);
}

/**
 * Opens the account key a sign-in or pairing sealed to this device and keeps it. Resolves with
 * K, or null when there was none or it can't be opened (then the app asks for the password the
 * first time the Hub is locked).
 */
export async function acceptSealedAccountKey(sealed: string | undefined): Promise<string | null> {
  if (!sealed || !DeviceKeys.isAvailable()) return null;
  try {
    const key = await DeviceKeys.openSealed(sealed, DeviceKeys.PURPOSE_PAIRING);
    if (base64Length(key) !== 32) return null;
    await DeviceKeys.setAccountKey(key);
    return key;
  } catch (err) {
    debug("couldn't open the sealed account key", err);
    return null;
  }
}

/**
 * K sealed to a new device's public key, for approving its pairing request; undefined when this
 * device holds no K (the new device then asks for the password when it needs it).
 */
export async function sealAccountKeyFor(publicKey: string | undefined): Promise<string | undefined> {
  if (!publicKey || base64Length(publicKey) !== 65) return undefined;
  const key = await storedAccountKey();
  if (!key) return undefined;
  try {
    return await DeviceKeys.sealTo(publicKey, key, DeviceKeys.PURPOSE_PAIRING);
  } catch (err) {
    debug("couldn't seal the account key", err);
    return undefined;
  }
}

/** Unlocks a locked Hub with K from this device (mail through the Hub). */
export async function unlockHubWithKey(): Promise<DeviceKeys.UnlockResult> {
  if (!DeviceKeys.isAvailable()) return "noKey";
  try {
    return await DeviceKeys.unlockHub();
  } catch {
    return "failed";
  }
}

interface SessionForKeys {
  hubUrl: string;
  token: string;
  userId: string;
  deviceId: string;
  edgeHeaders?: Record<string, string>;
}

/** What the push handler needs to unlock the Hub while the app isn't running. */
export async function saveUnlockConfig(session: SessionForKeys): Promise<void> {
  if (!DeviceKeys.isAvailable()) return;
  await DeviceKeys.setUnlockConfig({
    hubUrl: session.hubUrl,
    token: session.token,
    userId: session.userId,
    ...(session.edgeHeaders && Object.keys(session.edgeHeaders).length ? { edgeHeaders: session.edgeHeaders } : {}),
  }).catch((err: unknown) => debug("couldn't save the unlock config", err));
}

const REGISTERED = "postern.deviceKey.registered.v1";
const STORE_OPTIONS: SecureStore.SecureStoreOptions = { keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY };
let registering: Promise<void> | null = null;

/**
 * Registers this device's public key with the Hub (PUT /devices/current/key) unless it already
 * is: after every sign-in and pairing, and at launch until it worked. Pushes are then sealed to
 * it. A Hub from before device keys answers 404; it is asked again at the next launch.
 */
export function registerDeviceKey(session: SessionForKeys, hubApi: ApiClient): Promise<void> {
  if (!DeviceKeys.isAvailable()) return Promise.resolve();
  registering ??= (async () => {
    const publicKey = await devicePublicKey();
    if (!publicKey) return;
    const marker = `${session.deviceId}:${publicKey}`;
    if ((await SecureStore.getItemAsync(REGISTERED, STORE_OPTIONS).catch(() => null)) === marker) return;
    try {
      await hubApi.devices.setKey(publicKey);
      await SecureStore.setItemAsync(REGISTERED, marker, STORE_OPTIONS);
    } catch (err) {
      if (!(err instanceof ApiError && (err.status === 404 || err.status === 405))) debug("couldn't register the device key", err);
    }
  })().finally(() => {
    registering = null;
  });
  return registering;
}

/** Sign-out: the device key, K, the unlock config and the registration mark go. */
export async function forgetDeviceKeys(): Promise<void> {
  await SecureStore.deleteItemAsync(REGISTERED, STORE_OPTIONS).catch(() => undefined);
  await DeviceKeys.reset().catch((err: unknown) => debug("couldn't delete the device keys", err));
}
