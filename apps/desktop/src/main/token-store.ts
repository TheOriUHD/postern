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
 */
import { app, safeStorage } from "electron";
import path from "node:path";
import { usableEdgeHeaders, type EdgeHeaders } from "./direct-policy";
import { originOf } from "./policy";
import { TokenVault, type Cipher } from "./token-vault";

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

/** Saves this computer's token for a Hub, with the Hub's gateway headers (or none). */
export function saveToken(hubUrl: string, token: string, edgeHeaders?: EdgeHeaders | null): void {
  const edge = usableEdgeHeaders(edgeHeaders);
  vault.save(key(hubUrl), token, edge ? JSON.stringify(edge) : null);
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
