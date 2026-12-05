import type { MailClient } from "@postern/core";
import { useCallback, useSyncExternalStore } from "react";

import { useClient } from "./ClientProvider";

/**
 * The last few searches, for the search start screen. Kept in memory for the
 * signed-in account only (per client): nothing about what was searched is
 * written to the device or survives signing out.
 */
const MAX = 6;
const EMPTY: readonly string[] = [];
const byClient = new WeakMap<MailClient, readonly string[]>();
const listeners = new Set<() => void>();

function emit(): void {
  for (const l of [...listeners]) l();
}

export function rememberSearch(client: MailClient, text: string): void {
  const q = text.trim();
  if (!q) return;
  const list = byClient.get(client) ?? EMPTY;
  if (list[0] === q) return;
  byClient.set(client, [q, ...list.filter((x) => x !== q)].slice(0, MAX));
  emit();
}

export function forgetSearches(client: MailClient): void {
  if (!byClient.has(client)) return;
  byClient.delete(client);
  emit();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function useRecentSearches(): readonly string[] {
  const client = useClient();
  const get = useCallback(() => byClient.get(client) ?? EMPTY, [client]);
  return useSyncExternalStore(subscribe, get, get);
}
