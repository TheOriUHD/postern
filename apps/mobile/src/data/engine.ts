import { ApiClient, ApiError } from "@postern/core";
import * as Crypto from "expo-crypto";
import { Directory } from "expo-file-system";

import { CLIENT_KIND, deviceName } from "@/lib/device";
import { storedAccountKey } from "@/lib/deviceKeys";
import type { StoredSession } from "@/lib/session";
import type { EdgeHeaders } from "@postern/protocol";

import * as MailEngine from "../../modules/mail-engine";

type HubSession = Extract<StoredSession, { mode: "hub" }>;

/**
 * Where this session's Postern talks to (docs/dev/DIRECT-MODE.md §2):
 * - "direct": the Go mail engine running inside the app (mail straight from the
 *   providers; control-plane routes proxied to the Hub). Local URL + local token.
 * - "hub": "through your Hub", today's mode. Used when the engine isn't part of
 *   this build (Expo Go, Android without the AAR) or failed to start.
 */
export type ClientRoute =
  | { mode: "direct"; baseUrl: string; token: string; dataDir: string }
  | { mode: "hub"; baseUrl: string; token: string; edgeHeaders?: EdgeHeaders; fallback?: { code: string; message: string } };

const SIGNED_OUT = "ERR_ENGINE_SIGNED_OUT";

/** The engine refused to start because the Hub rejected the device token (it wiped its data). */
export function isSignedOutRoute(route: ClientRoute): boolean {
  return route.mode === "hub" && route.fallback?.code === SIGNED_OUT;
}

/** First start after sign-in may fetch the mail sign-ins and bootstrap from the Hub. */
export const FIRST_START_TIMEOUT_MS = 30_000;
/**
 * Every later launch and every restart. Saved mail is on screen meanwhile (the launch no longer
 * waits for this), so there is room for a slow start: with the Hub unreachable the engine alone
 * waits 3 s for it before it starts from its own copy.
 */
export const LAUNCH_START_TIMEOUT_MS = 20_000;

/** Diagnostics for developers; release builds stay quiet. */
function debug(...args: unknown[]): void {
  if (__DEV__) console.info("[engine]", ...args);
}

export const engineAvailable = MailEngine.isAvailable;

/** The engine is not part of this build (Expo Go, Android without the library): nothing to retry. */
export const ENGINE_UNAVAILABLE = "ERR_ENGINE_UNAVAILABLE";

/** Short stable id for a Hub, used as its engine data dir name. */
export async function hubKey(hubUrl: string): Promise<string> {
  const hex = await Crypto.digestStringAsync(Crypto.CryptoDigestAlgorithm.SHA256, hubUrl.toLowerCase());
  return hex.slice(0, 20);
}

/** <app Documents>/engine/<hubKey> on iOS (excluded from backups), noBackupFiles/engine/<hubKey> on Android. */
export async function engineDataDir(hubUrl: string): Promise<string | null> {
  const root = MailEngine.dataRoot();
  if (!root) return null;
  return `${root.replace(/\/+$/, "")}/${await hubKey(hubUrl)}`;
}

function dirExists(path: string): boolean {
  try {
    return new Directory(`file://${encodeURI(path)}`).exists;
  } catch {
    return false;
  }
}

/**
 * Where this Hub's engine keeps its data, and whether that directory still has to be created
 * (a new engine database: thread ids start over, so a saved direct-mode cache is stale).
 * null when this build has no engine.
 */
export async function engineData(hubUrl: string): Promise<{ dataDir: string; fresh: boolean } | null> {
  if (!MailEngine.isAvailable()) return null;
  const dataDir = await engineDataDir(hubUrl);
  if (!dataDir) return null;
  return { dataDir, fresh: !dirExists(dataDir) };
}

/** The "through your Hub" route, with the reason the in-app engine is not used. */
export function hubFallback(session: HubSession, code: string, message: string): ClientRoute {
  return { mode: "hub", baseUrl: session.hubUrl, token: session.token, edgeHeaders: session.edgeHeaders, fallback: { code, message } };
}

// One engine per process. Starts are serialized so a foreground restart can't
// race the launch start (the Go engine is a process-wide singleton).
let chain: Promise<unknown> = Promise.resolve();
function serialized<T>(fn: () => Promise<T>): Promise<T> {
  const next = chain.then(fn, fn);
  chain = next.catch(() => undefined);
  return next;
}

/**
 * Starts the in-app engine for this session and returns the route to use.
 * Never throws: any problem yields the "through your Hub" route with a reason.
 * `freshData` reports whether the engine data dir had to be created (so the
 * caller can drop a direct-mode cache that refers to an older engine database).
 */
export function connectRoute(session: HubSession, opts: { timeoutMs: number }): Promise<{ route: ClientRoute; freshData: boolean }> {
  // "Never throws" holds even for a failure outside the start itself (hashing the data dir name,
  // a native status call): a caller that awaits this must always get a route.
  return serialized(() => startRoute(session, opts)).catch((err: unknown) => {
    debug("engine start failed outside the start call", err);
    return { route: hubFallback(session, "ERR_ENGINE_START", "The mail engine couldn't be started."), freshData: false };
  });
}

function startRoute(session: HubSession, opts: { timeoutMs: number }): Promise<{ route: ClientRoute; freshData: boolean }> {
  return (async () => {
    if (!MailEngine.isAvailable()) {
      return { route: hubFallback(session, ENGINE_UNAVAILABLE, "This build doesn't include the mail engine."), freshData: false };
    }
    const dataDir = await engineDataDir(session.hubUrl);
    if (!dataDir) return { route: hubFallback(session, ENGINE_UNAVAILABLE, "No engine data directory."), freshData: false };
    const freshData = !dirExists(dataDir);

    // A JS reload (dev) or an earlier abandoned start can leave the process-wide
    // engine running with a token this JS context doesn't know: restart it.
    if (MailEngine.status().running) await MailEngine.stop().catch(() => undefined);

    // Zero-access: the engine unlocks a locked Hub with the account key kept on this device.
    const accountKey = await storedAccountKey();

    let timedOut = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const started = MailEngine.start({
      hubUrl: session.hubUrl,
      hubToken: session.token,
      dataDir,
      deviceName: deviceName(),
      ...(session.edgeHeaders ? { edgeHeaders: session.edgeHeaders } : {}),
      ...(accountKey ? { accountKey } : {}),
    });
    // If we give up waiting, stop the engine once its start settles.
    started.then(
      () => {
        if (timedOut) void MailEngine.stop().catch(() => undefined);
      },
      () => undefined,
    );
    try {
      const endpoint = await Promise.race([
        started,
        new Promise<never>((_, reject) => {
          timer = setTimeout(() => {
            timedOut = true;
            reject(new MailEngine.EngineError("ERR_ENGINE_TIMEOUT", "The mail engine took too long to start."));
          }, opts.timeoutMs);
        }),
      ]);
      return { route: { mode: "direct", baseUrl: endpoint.url, token: endpoint.token, dataDir }, freshData };
    } catch (err) {
      const e = err instanceof MailEngine.EngineError ? err : new MailEngine.EngineError("ERR_ENGINE_START", String(err));
      if (!timedOut) void MailEngine.stop().catch(() => undefined);
      // The engine checked the device token with the Hub, got a 401 and wiped its data.
      if (e.message === "signedOut" || engineHealth() === "signedOut") {
        return { route: hubFallback(session, SIGNED_OUT, "The Hub signed this device out."), freshData };
      }
      debug(`falling back to Hub mode: ${e.code}: ${e.message}`);
      return { route: hubFallback(session, e.code, e.message), freshData };
    } finally {
      if (timer) clearTimeout(timer);
    }
  })();
}

/** Stops the engine (no-op when absent or not running). */
export function stopEngine(): Promise<void> {
  return serialized(() => MailEngine.stop().catch(() => undefined));
}

/** Stops the engine and deletes every engine data dir (sign-out, revoke, fresh sign-in). */
export function wipeEngine(): Promise<void> {
  return serialized(async () => {
    if (!MailEngine.isAvailable()) return;
    await MailEngine.stop().catch(() => undefined);
    const root = MailEngine.dataRoot();
    if (root) await MailEngine.removeData(root).catch((err: unknown) => debug("couldn't delete engine data", err));
  });
}

export type EngineHealth = "running" | "stopped" | "signedOut";

/** Zero-access: the engine says the Hub keeps this user's mail locked and it has no key that unlocks it. */
export function engineLocked(): boolean {
  return MailEngine.status().locked === true;
}

/** Zero-access: hands the running engine the account key (it unlocks the Hub with it). */
export function giveEngineAccountKey(key: string): Promise<boolean> {
  return MailEngine.setAccountKey(key);
}

export function engineHealth(): EngineHealth {
  const s = MailEngine.status();
  if (s.signedOut === true || s.state === "signedOut" || s.event === "signedOut") return "signedOut";
  return s.running ? "running" : "stopped";
}

/**
 * Whether the engine actually answers on its local address. "Running" is not enough: while the
 * app is suspended iOS can take the engine's listening socket away, and the engine itself keeps
 * reporting that it runs. A dead socket fails at once; a healthy engine answers in milliseconds.
 */
export async function engineAnswers(baseUrl: string, timeoutMs = 1500): Promise<boolean> {
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), timeoutMs);
  try {
    const res = await fetch(`${baseUrl.replace(/\/+$/, "")}/api/v1/info`, { signal: ctrl.signal, headers: { "X-MC-Client": CLIENT_KIND } });
    return res.status < 500;
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}

/** The Hub's API with this device's token and Cloudflare Access key (bypassing the engine). */
export function hubApi(session: HubSession): ApiClient {
  return new ApiClient({
    baseUrl: session.hubUrl,
    client: CLIENT_KIND,
    auth: { kind: "bearer", token: session.token },
    getRetries: 0,
    edgeHeaders: session.edgeHeaders,
  });
}

/**
 * Asks the Hub itself whether this device's token is still valid, bypassing the
 * engine. true = valid, false = revoked/expired (401), null = Hub unreachable.
 * Used before wiping anything on a 401 seen through the engine: a 401 can also
 * mean the engine restarted with a new local token.
 */
export async function hubTokenValid(session: HubSession): Promise<boolean | null> {
  const api = hubApi(session);
  try {
    await api.auth.session();
    return true;
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) return false;
    return null;
  }
}

/** Revokes this device's session on the Hub directly (sign-out while in direct mode). */
export async function revokeAtHub(session: HubSession): Promise<void> {
  const api = hubApi(session);
  await api.auth.logout().catch(() => undefined);
}
