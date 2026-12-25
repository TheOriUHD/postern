/**
 * Zero-access in direct mode (docs/dev/ZERO-ACCESS.md, "Devices" and "The
 * engine unlocks"): the main process keeps the account key K with this
 * computer's sign-in (token-store, safeStorage) and gives it to the mail engine
 * (POSTERN_ACCOUNT_KEY at every start), which unlocks the Hub by itself
 * whenever the Hub is locked. K never reaches a page:
 *
 * - no K yet (passkey or SSO sign-in, the password changed elsewhere): the
 *   engine reports `account.locked`; the web app asks for the password and
 *   hands it to unlockAccount (bridge), which posts it to the engine's
 *   /api/v1/engine/unlock and keeps the K it returns;
 * - approving a new device (pairing): sealAccountKeyFor seals K to its key.
 */
import type { UnlockAccountResult } from "../shared/ipc";
import type { EngineSupervisor } from "./engine";
import { loadAccountKey, loadDeviceKey, saveAccountKey, saveDeviceKey } from "./token-store";
import { newDeviceKey, sealAccountKey, usableAccountKey } from "./zero-access";
import { tr } from "./i18n";

function errorOf(body: unknown): { code?: string; message?: string } {
  const e = (body as { error?: { code?: unknown; message?: unknown } } | null)?.error;
  return { code: typeof e?.code === "string" ? e.code : undefined, message: typeof e?.message === "string" ? e.message : undefined };
}

/** Unlocks with the encryption password through the engine and keeps the account key it returns. */
export async function unlockAccount(engine: EngineSupervisor | null, password: unknown): Promise<UnlockAccountResult> {
  if (!engine?.current) return { ok: false, code: "unavailable", message: tr("Postern isn't running on this computer right now. Try again in a moment.") };
  if (typeof password !== "string" || !password) return { ok: false, code: "wrong_password", message: tr("Enter your password.") };
  let r;
  try {
    // Argon2 on this computer: give it time.
    r = await engine.localRequest("POST", "/api/v1/engine/unlock", { password }, 120_000);
  } catch (err) {
    console.warn("[direct] unlock through the engine:", err instanceof Error ? err.message : err);
    return { ok: false, code: "unavailable", message: tr("Postern on this computer didn't answer. Try again.") };
  }
  if (r.status < 200 || r.status > 299) {
    const e = errorOf(r.body);
    if (r.status === 403) return { ok: false, code: "wrong_password", message: e.message || tr("That password doesn't unlock your data."), status: r.status };
    return { ok: false, code: e.code || "unlock_failed", message: e.message || tr("Your data couldn't be unlocked. Try again."), status: r.status };
  }
  const k = usableAccountKey((r.body as { accountKey?: unknown } | null)?.accountKey);
  if (k) {
    // The engine holds it already; restarts get it from the environment.
    await engine.setAccountKey(k, false);
    if (!saveAccountKey(engine.hubUrl, k)) console.warn("[direct] unlocked, but this computer isn't signed in to that Hub any more; the account key isn't kept");
  }
  return { ok: true };
}

/** The account key sealed to another device's public key (base64), or null without one. */
export function sealAccountKeyFor(engine: EngineSupervisor | null, publicKey: unknown): string | null {
  if (!engine || typeof publicKey !== "string" || !publicKey) return null;
  const k = loadAccountKey(engine.hubUrl);
  if (!k) return null;
  try {
    return sealAccountKey(k, publicKey);
  } catch (err) {
    console.warn("[direct] can't seal the account key to that device:", err instanceof Error ? err.message : err);
    return null;
  }
}

/**
 * Registers this sign-in's device key with the Hub (PUT /api/v1/devices/current/key through the
 * engine), making one first for a sign-in from before device keys. Idempotent, best effort: an
 * older Hub without device keys answers 404, and the next start tries again.
 */
export async function registerDeviceKey(engine: EngineSupervisor): Promise<void> {
  let key = loadDeviceKey(engine.hubUrl);
  const made = !key;
  key ??= newDeviceKey();
  try {
    const r = await engine.localRequest("PUT", "/api/v1/devices/current/key", { publicKey: key.publicKey }, 20_000);
    if (r.status < 200 || r.status > 299) {
      if (r.status !== 404) console.warn(`[direct] the Hub didn't take this computer's device key (HTTP ${r.status})`);
      return;
    }
  } catch {
    return; // offline: next start
  }
  if (made) saveDeviceKey(engine.hubUrl, key);
}
