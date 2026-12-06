import Storage from "expo-sqlite/kv-store";
import { useCallback, useSyncExternalStore } from "react";

/**
 * Per-device UI preferences that don't belong to synced settings (selected
 * Space, collapsed mailbox sections, whether the notification question was
 * asked). Values are tiny.
 *
 * Nothing is read when this module is imported: `hydratePrefs()` loads them
 * together with the session at launch, and a read that comes earlier falls back
 * to one synchronous lookup.
 */
type Prefs = {
  spaceId: string | null;
  collapsed: Record<string, boolean>;
  /** The "get notified about new mail?" question was shown on this device. */
  pushAsked: boolean;
  /** The system was asked for contacts access (for sender photos) on this sign-in. */
  contactsAsked: boolean;
  /**
   * Last known App Lock setting of this device. The setting itself is synced (deviceSettings);
   * this copy keeps the lock up while the mail store does not know it yet (an empty cache, the
   * switch to another copy of the mail), so the lock never depends on what was cached.
   */
  appLock: boolean;
  /** The Apple Watch this phone handed its own Hub sign-in to (lib/watch.ts); null when none. */
  watchDeviceId: string | null;
};

const DEFAULTS: Prefs = { spaceId: null, collapsed: {}, pushAsked: false, contactsAsked: false, appLock: false, watchDeviceId: null };
const KEY = "mailclient.prefs.v1";

let current: Prefs | null = null;
let writes: Promise<unknown> = Promise.resolve();
const listeners = new Set<() => void>();

function parse(raw: string | null | undefined): Prefs {
  if (!raw) return DEFAULTS;
  try {
    return { ...DEFAULTS, ...(JSON.parse(raw) as Partial<Prefs>) };
  } catch {
    return DEFAULTS;
  }
}

function read(): Prefs {
  if (!current) {
    try {
      current = parse(Storage.getItemSync(KEY));
    } catch {
      current = DEFAULTS;
    }
  }
  return current;
}

/** Loads the preferences without blocking the JS thread. Safe to call more than once. */
export async function hydratePrefs(): Promise<void> {
  if (current) return;
  let loaded = DEFAULTS;
  try {
    loaded = parse(await Storage.getItem(KEY));
  } catch {
    /* defaults */
  }
  // A synchronous read or a write may have won the race meanwhile.
  current ??= loaded;
}

export function getPrefs(): Prefs {
  return read();
}

export function setPrefs(patch: Partial<Prefs>): void {
  const next = { ...read(), ...patch };
  current = next;
  const json = JSON.stringify(next);
  // In order, off the JS thread; a failed write only costs the preference.
  writes = writes.then(() => Storage.setItem(KEY, json)).catch(() => undefined);
  for (const l of [...listeners]) l();
}

/** Back to the defaults: called on sign-out so the next account starts clean. */
export function resetPrefs(): void {
  setPrefs(DEFAULTS);
}

const subscribe = (cb: () => void) => {
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
};

/** Called after any preference changed (outside React: `usePref` is the hook). */
export const subscribePrefs = subscribe;

export function usePref<K extends keyof Prefs>(key: K): [Prefs[K], (v: Prefs[K]) => void] {
  const get = useCallback(() => read()[key], [key]);
  const value = useSyncExternalStore(subscribe, get, get);
  const set = useCallback((v: Prefs[K]) => setPrefs({ [key]: v } as Partial<Prefs>), [key]);
  return [value, set];
}
