import type { HubInfo, ISODate } from "@postern/protocol";
import { ApiError } from "./api";

/**
 * Offline-first device engines (docs/dev/DIRECT-MODE.md §11): whether the engine can reach
 * its Hub right now and how many local control-plane changes wait to be replayed to it.
 * Kept in the store as the `engineStatus` singleton — null unless the app is served by a
 * device engine (`/info` mode "engine").
 */
export interface EngineStatus {
  hubOnline: boolean;
  pendingChanges: number;
  /** Last successful exchange with the Hub (engine.status `lastSyncAt`). */
  lastSyncAt?: ISODate;
}

/** What the UI shows about the Hub link: nothing ("online"), "syncing" (replaying queued changes) or "offline". */
export type HubLinkState = "online" | "syncing" | "offline";

/** Engine status from an engine's `/info` (null for a Hub's own info or when the fields are missing). */
export function engineStatusFromInfo(info: HubInfo | null | undefined): EngineStatus | null {
  if (!info || info.mode !== "engine") return null;
  return {
    // Older engines don't report it: treat them as connected (no indicator).
    hubOnline: info.hubOnline !== false,
    pendingChanges: Math.max(0, info.pendingChanges ?? 0),
  };
}

export function sameEngineStatus(a: EngineStatus | null, b: EngineStatus | null): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return a.hubOnline === b.hubOnline && a.pendingChanges === b.pendingChanges && a.lastSyncAt === b.lastSyncAt;
}

/** null outside engine mode. */
export function hubLinkState(s: EngineStatus | null | undefined): HubLinkState | null {
  if (!s) return null;
  if (!s.hubOnline) return "offline";
  return s.pendingChanges > 0 ? "syncing" : "online";
}

/**
 * A request a device engine couldn't forward because its Hub is unreachable (503
 * `provider_error`): account, devices, admin, pairing, Google sign-in, … Show "Your Hub is
 * offline" rather than an error.
 */
export function isHubUnreachableError(err: unknown): boolean {
  return err instanceof ApiError && err.status === 503 && err.code === "provider_error";
}
