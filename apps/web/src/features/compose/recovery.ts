import type { MailClient } from "@postern/core";
import type { ID } from "@postern/protocol";
import { boot } from "../../app/client";
import { bindComposeClient, liveDraftIds, localDrafts, resetCompose, restoreLocalDrafts } from "./store";

/**
 * Browser wiring for the composer's safety net:
 *  - after a reload or crash, unsaved messages this browser kept open again;
 *  - when the person using the app changes, no composer window carries over;
 *  - two tabs never open the same kept copy twice.
 */

/** How recent a "session ended" signal must be for a sign-out to count as not asked for. */
const EXPIRY_WINDOW_MS = 15_000;
const CLAIM_WAIT_MS = 300;

type TabMessage = { type: "who"; ask: string; ids: ID[] } | { type: "mine"; ask: string; ids: ID[] };

let started = false;
let channel: BroadcastChannel | null = null;
const asks = new Map<string, Set<ID>>();

function openChannel(): void {
  if (channel || typeof BroadcastChannel === "undefined") return;
  try {
    channel = new BroadcastChannel("mc-compose");
    channel.onmessage = (e: MessageEvent<TabMessage>) => {
      const msg = e.data;
      if (!msg || typeof msg !== "object") return;
      if (msg.type === "who") {
        const mine = new Set(liveDraftIds());
        const ids = msg.ids.filter((id) => mine.has(id));
        if (ids.length) channel?.postMessage({ type: "mine", ask: msg.ask, ids } satisfies TabMessage);
      } else if (msg.type === "mine") {
        const set = asks.get(msg.ask);
        if (set) for (const id of msg.ids) set.add(id);
      }
    };
  } catch {
    channel = null;
  }
}

/** Which of these drafts another open tab is working on right now. */
async function heldByOtherTabs(ids: ID[]): Promise<Set<ID>> {
  const held = new Set<ID>();
  if (!channel || !ids.length) return held;
  const ask = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
  asks.set(ask, held);
  try {
    channel.postMessage({ type: "who", ask, ids } satisfies TabMessage);
    await new Promise((r) => setTimeout(r, CLAIM_WAIT_MS));
  } catch {
    /* no answer: nobody holds them */
  }
  asks.delete(ask);
  return held;
}

function watch(mc: MailClient): void {
  let current: string | null = null;
  let expiredAt = 0;
  let revokedAt = 0;
  mc.api.events.on("unauthorized", () => {
    expiredAt = Date.now();
  });
  mc.sync.events.on("unauthorized", () => {
    expiredAt = Date.now();
  });
  mc.sync.events.on("revoked", () => {
    revokedAt = Date.now();
  });

  const offerBack = async (userId: string) => {
    const drafts = localDrafts();
    // Somebody else's leftovers are never shown, and do not stay behind either.
    drafts.clear(userId);
    const copies = drafts.list(userId);
    if (!copies.length) return;
    const held = await heldByOtherTabs(copies.map((c) => c.id));
    if (mc.store.getSingleton("user")?.id !== userId) return;
    restoreLocalDrafts(userId, held);
  };

  const onUser = () => {
    const id = mc.store.getSingleton("user")?.id ?? null;
    if (id === current) return;
    const previous = current;
    current = id;
    if (previous !== null) {
      // The person changed or left. Unsaved text survives only a session that ended by itself
      // (expired while typing): the same person gets it back after signing in. Signing out on
      // purpose, a revoked device or a deleted account clear it.
      const now = Date.now();
      const expired = id === null && now - expiredAt < EXPIRY_WINDOW_MS && now - revokedAt > EXPIRY_WINDOW_MS;
      resetCompose({ keepLocal: expired });
    }
    if (id !== null) void offerBack(id);
  };
  mc.store.subscribe("user", onUser);
  onUser();
}

/** Called once when the app's code loads; does nothing outside a browser. */
export function startComposeRecovery(): void {
  if (started || typeof window === "undefined") return;
  started = true;
  openChannel();
  void boot()
    .then(({ mc }) => {
      bindComposeClient(mc);
      watch(mc);
    })
    .catch(() => undefined);
}
