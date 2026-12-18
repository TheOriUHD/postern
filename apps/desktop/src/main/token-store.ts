/**
 * Device bearer tokens for direct mode, one per Hub, encrypted at rest with
 * Electron safeStorage (macOS Keychain, Windows DPAPI, Linux Secret Service /
 * kwallet). Stored in <userData>/hub-tokens.json (owner-only). When the OS
 * offers no real encryption the token is kept in memory only, and the user
 * signs in again after a restart.
 *
 * Next to each token: the Hub's access-gateway headers (a Cloudflare Access
 * service token, AuthResult.edgeHeaders), encrypted the same way. They come and
 * go with the token: signed out means both are gone.
 *
 * Zero-access (docs/dev/ZERO-ACCESS.md): this sign-in's device key and the
 * account key K live there too, and go with the token as well.
 */
import { app, safeStorage } from "electron";
import path from "node:path";
import { usableEdgeHeaders, type EdgeHeaders } from "./direct-policy";
import { originOf } from "./policy";
import { TokenVault, type Cipher } from "./token-vault";
import { parseDeviceKey, usableAccountKey, type DeviceKeyPair } from "./zero-access";

const electronCipher: Cipher = {
  available() {
    if (!safeStorage.isEncryptionAvailable()) return false;
    // Linux without a keyring falls back to a hard-coded key: that's not encryption.
    const backend = process.platform === "linux" ? safeStorage.getSelectedStorageBackend?.() : undefined;
    return backend !== "basic_text";
  },
  encrypt: (plain) => safeStorage.encryptString(plain),
  decrypt: (data) => safeStorage.decryptString(data),
};

let cipher: Cipher = electronCipher;

/** Smoke tests: never touch the user's keychain. */
export function useTestCipher(): void {
  const key = Buffer.from("postern-smoke");
  const xor = (b: Buffer) => Buffer.from(b.map((v, i) => v ^ key[i % key.length]!));
  cipher = {
    available: () => true,
    encrypt: (plain) => Buffer.concat([Buffer.from("SMOKE:"), xor(Buffer.from(plain, "utf8"))]),
    decrypt: (data) => {
      if (!data.subarray(0, 6).equals(Buffer.from("SMOKE:"))) throw new Error("not a smoke token");
      return xor(data.subarray(6)).toString("utf8");
    },
  };
}

export function tokenFile(): string {
  return path.join(app.getPath("userData"), "hub-tokens.json");
}

const vault = new TokenVault(tokenFile, () => cipher);

function key(hubUrl: string): string {
  return originOf(hubUrl) ?? hubUrl;
}

/** Whether tokens survive a restart on this system. */
export function tokensPersist(): boolean {
  return vault.persists();
}

/** Saves this computer's token for a Hub, with the Hub's gateway headers (or none) and the zero-access keys from the sign-in. */
export function saveToken(
  hubUrl: string,
  token: string,
  edgeHeaders?: EdgeHeaders | null,
  keys: { deviceKey?: DeviceKeyPair | null; accountKey?: string | null } = {},
): void {
  const edge = usableEdgeHeaders(edgeHeaders);
  vault.save(key(hubUrl), token, edge ? JSON.stringify(edge) : null, {
    deviceKey: keys.deviceKey ? JSON.stringify(keys.deviceKey) : null,
    accountKey: usableAccountKey(keys.accountKey),
  });
}

/** This sign-in's device key (null: none made yet, or not signed in). */
export function loadDeviceKey(hubUrl: string): DeviceKeyPair | null {
  const raw = vault.load(key(hubUrl))?.deviceKey;
  if (!raw) return null;
  try {
    return parseDeviceKey(JSON.parse(raw));
  } catch {
    return null;
  }
}

/** Keeps a device key made after the sign-in. False when this computer isn't signed in to the Hub. */
export function saveDeviceKey(hubUrl: string, deviceKey: DeviceKeyPair): boolean {
  return vault.update(key(hubUrl), { deviceKey: JSON.stringify(deviceKey) });
}

/** The account key K (base64) this computer holds for the Hub's user, or null. */
export function loadAccountKey(hubUrl: string): string | null {
  return usableAccountKey(vault.load(key(hubUrl))?.accountKey);
}

/** Keeps (or with null forgets) the account key. False when this computer isn't signed in to the Hub. */
export function saveAccountKey(hubUrl: string, accountKey: string | null): boolean {
  const k = accountKey === null ? null : usableAccountKey(accountKey);
  if (accountKey !== null && !k) return false;
  return vault.update(key(hubUrl), { accountKey: k });
}

export function loadToken(hubUrl: string): string | null {
  return vault.load(key(hubUrl))?.token ?? null;
}

/** The gateway headers saved with the Hub's token (null: none, or not signed in). */
export function loadEdgeHeaders(hubUrl: string): EdgeHeaders | null {
  const edge = vault.load(key(hubUrl))?.edge;
  if (!edge) return null;
  try {
    return usableEdgeHeaders(JSON.parse(edge));
  } catch {
    return null;
  }
}

export function hasToken(hubUrl: string): boolean {
  return vault.has(key(hubUrl));
}

/** Forgets the token and the gateway headers for a Hub. */
export function clearToken(hubUrl: string): void {
  vault.clear(key(hubUrl));
}
