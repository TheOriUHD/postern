import { userMessage, type MailClient } from "@postern/core";
import type { AccountSettings, DeviceSettings } from "@postern/protocol";
import { useCallback } from "react";

import { useSnackbar } from "@/components/Snackbar";
import { t } from "@/lib/i18n";

import { useClient } from "./ClientProvider";

type Section = "account" | "device";
type Values = Record<string, unknown>;

interface Pending {
  /** The value the server last confirmed for a key that has changes on the way. */
  base: Map<string, unknown>;
  /** The newest change per key: an answer to an older one must not overwrite it. */
  latest: Map<string, number>;
  /** What the user chose for a key whose change is on the way. */
  optimistic: Map<string, unknown>;
  /** PATCHes are sent one after the other, in the order the user made the changes. */
  queue: Promise<unknown>;
  counter: number;
}

const pendingByClient = new WeakMap<MailClient, Record<Section, Pending>>();

function pendingFor(client: MailClient, section: Section): Pending {
  let all = pendingByClient.get(client);
  if (!all) {
    const fresh = (): Pending => ({ base: new Map(), latest: new Map(), optimistic: new Map(), queue: Promise.resolve(), counter: 0 });
    const created = { account: fresh(), device: fresh() };
    all = created;
    pendingByClient.set(client, created);
    // Sync may deliver the server's settings while a change is still on its way there (the
    // echo of an earlier change, a change from another device). The user's newer choice wins
    // until its own answer arrives, so a switch never flips back in between.
    for (const s of ["account", "device"] as const) {
      client.store.subscribe(s === "account" ? "settings" : "deviceSettings", () => {
        const p = created[s];
        if (p.optimistic.size === 0) return;
        const now = read(client, s);
        if (!now) return;
        let next: Values | null = null;
        for (const [key, value] of p.optimistic) {
          if (now[key] !== value) (next ??= { ...now })[key] = value;
        }
        if (next) write(client, s, next);
      });
    }
  }
  return all[section];
}

function read(client: MailClient, section: Section): Values {
  return (section === "account" ? client.store.getSingleton("settings") : client.store.getSingleton("deviceSettings")) as unknown as Values;
}

function write(client: MailClient, section: Section, values: Values): void {
  if (section === "account") client.store.setSingleton("settings", values as unknown as AccountSettings);
  else client.store.setSingleton("deviceSettings", values as unknown as DeviceSettings);
}

/**
 * One optimistic settings change. The store shows the new value at once; the
 * PATCH is queued behind earlier ones. Only the keys of this change are taken
 * from its answer, and only if the user has not changed them again meanwhile —
 * so toggling two switches quickly can never flip one of them back. On failure
 * the keys return to the last value the server confirmed.
 */
async function save(client: MailClient, section: Section, patch: Values): Promise<void> {
  const pending = pendingFor(client, section);
  const keys = Object.keys(patch);
  const ticket = ++pending.counter;
  const before = read(client, section);
  for (const key of keys) {
    if (!pending.base.has(key)) pending.base.set(key, before[key]);
    pending.latest.set(key, ticket);
    pending.optimistic.set(key, patch[key]);
  }
  write(client, section, { ...before, ...patch });

  const settle = (confirmed: Values | null) => {
    const now = read(client, section);
    const next = { ...now };
    let changed = false;
    for (const key of keys) {
      if (confirmed && key in confirmed) pending.base.set(key, confirmed[key]);
      if (pending.latest.get(key) !== ticket) continue; // a newer change to this key is on the way
      const value = pending.base.get(key);
      pending.base.delete(key);
      pending.latest.delete(key);
      pending.optimistic.delete(key);
      if (next[key] !== value) {
        next[key] = value;
        changed = true;
      }
    }
    if (changed) write(client, section, next);
  };

  const run = pending.queue.then(async () => {
    const res = await client.api.settings.update(section === "account" ? { account: patch as Partial<AccountSettings> } : { device: patch as Partial<DeviceSettings> });
    settle((section === "account" ? res.account : res.device) as unknown as Values);
  });
  pending.queue = run.catch(() => undefined);
  try {
    await run;
  } catch (err) {
    settle(null);
    throw err;
  }
}

/**
 * Optimistic settings writes: the store updates immediately (every screen
 * re-renders with the new value), PATCH /settings persists and syncs it to the
 * user's other devices; on failure the previous value is restored and a
 * snackbar says so in plain words.
 */
export function useUpdateSettings() {
  const client = useClient();
  const snack = useSnackbar();

  const account = useCallback(
    async (patch: Partial<AccountSettings>) => {
      try {
        await save(client, "account", patch as Values);
      } catch (err) {
        snack.show({ id: "settings-error", message: userMessage(err, t("That setting couldn't be saved. Try again.")), tone: "error" });
      }
    },
    [client, snack],
  );

  const device = useCallback(
    async (patch: Partial<DeviceSettings>) => {
      try {
        await save(client, "device", patch as Values);
      } catch (err) {
        snack.show({ id: "settings-error", message: userMessage(err, t("That setting couldn't be saved. Try again.")), tone: "error" });
      }
    },
    [client, snack],
  );

  return { account, device };
}
