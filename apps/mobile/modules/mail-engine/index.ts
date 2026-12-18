import { requireOptionalNativeModule } from "expo";

/**
 * The in-app Go mail engine (direct mode, docs/dev/DIRECT-MODE.md §9).
 *
 * The native module is optional at runtime: Expo Go and builds without the
 * gomobile framework/AAR simply report `isAvailable() === false`, and
 * `start()` rejects with code ERR_ENGINE_UNAVAILABLE.
 */
export interface EngineConfig {
  hubUrl: string;
  /** The device's Hub bearer token. */
  hubToken: string;
  /** Absolute path (or file:// URL) of this Hub's engine data directory. */
  dataDir: string;
  deviceName: string;
  /** Cloudflare Access service-token headers the engine sends on every Hub request. */
  edgeHeaders?: Record<string, string>;
  /** Zero-access: the account key K (base64) from secure storage; the engine unlocks the Hub with it. */
  accountKey?: string;
}

/** Where the local engine listens and the random local bearer token it accepts. */
export interface EngineEndpoint {
  url: string;
  token: string;
}

export interface EngineStatus {
  running: boolean;
  error?: string;
  /** Set by the engine when the Hub revoked this device (it wiped its data). */
  signedOut?: boolean;
  /** Zero-access: the Hub keeps this user's mail locked and the engine has no key that unlocks it. */
  locked?: boolean;
  [key: string]: unknown;
}

interface NativeMailEngine {
  readonly available: boolean;
  readonly dataRoot: string;
  start(configJSON: string): Promise<string>;
  stop(): Promise<void>;
  status(): string;
  removeData(path: string): Promise<void>;
  /** Absent before zero-access (older native module). */
  setAccountKey?(key: string): Promise<boolean>;
}

const native = requireOptionalNativeModule<NativeMailEngine>("MailEngine");

export class EngineError extends Error {
  constructor(
    readonly code: "ERR_ENGINE_UNAVAILABLE" | "ERR_ENGINE_START" | "ERR_ENGINE_CONFIG" | "ERR_ENGINE_RESPONSE" | string,
    message: string,
  ) {
    super(message);
    this.name = "EngineError";
  }
}

const UNAVAILABLE = "engine not available on this build";

/** True when this build links the engine (dev/release build with the framework, not Expo Go). */
export function isAvailable(): boolean {
  return native?.available === true;
}

/** Absolute directory holding one data dir per Hub (iOS: Documents/engine, Android: noBackupFiles/engine). */
export function dataRoot(): string | null {
  return native?.dataRoot ?? null;
}

export async function start(config: EngineConfig): Promise<EngineEndpoint> {
  if (!native || !native.available) throw new EngineError("ERR_ENGINE_UNAVAILABLE", UNAVAILABLE);
  let raw: string;
  try {
    raw = await native.start(JSON.stringify(config));
  } catch (err) {
    const e = err as { code?: string; message?: string };
    throw new EngineError(e.code ?? "ERR_ENGINE_START", e.message ?? String(err));
  }
  let parsed: Partial<EngineEndpoint>;
  try {
    parsed = JSON.parse(raw) as Partial<EngineEndpoint>;
  } catch {
    // Not the text itself: a half-written answer can contain the local access token.
    throw new EngineError("ERR_ENGINE_RESPONSE", `engine returned invalid JSON (${raw.length} bytes)`);
  }
  if (typeof parsed.url !== "string" || !/^https?:\/\//.test(parsed.url) || typeof parsed.token !== "string" || !parsed.token) {
    throw new EngineError("ERR_ENGINE_RESPONSE", "engine returned no url/token");
  }
  return { url: parsed.url.replace(/\/+$/, ""), token: parsed.token };
}

export async function stop(): Promise<void> {
  if (!native) return;
  await native.stop();
}

export function status(): EngineStatus {
  if (!native) return { running: false, error: UNAVAILABLE };
  try {
    const s = JSON.parse(native.status()) as Partial<EngineStatus>;
    return { ...s, running: s.running === true };
  } catch (err) {
    return { running: false, error: err instanceof Error ? err.message : String(err) };
  }
}

/** Deletes an engine data directory (must be inside dataRoot()). Stop the engine first. */
export async function removeData(path: string): Promise<void> {
  if (!native) return;
  await native.removeData(path);
}

/**
 * Zero-access: gives the running engine the account key (base64, "" forgets it); it unlocks the
 * Hub with it when the Hub is locked. False when there is no engine, it can't take a key, or the
 * key is invalid.
 */
export async function setAccountKey(key: string): Promise<boolean> {
  if (!native?.available || !native.setAccountKey) return false;
  try {
    return (await native.setAccountKey(key)) === true;
  } catch {
    return false;
  }
}
