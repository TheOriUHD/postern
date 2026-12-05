import type { CollectionName, Collections } from "@postern/core";
import type { ID } from "@postern/protocol";
import { useCallback, useSyncExternalStore } from "react";

import { useClient } from "./ClientProvider";

/**
 * One entity from the store. Re-renders only when that entity changes — not when
 * anything else in its collection does (unlike `useCollection(name).get(id)`).
 */
export function useEntity<K extends CollectionName>(name: K, id: ID | undefined): Collections[K] | undefined {
  const client = useClient();
  const subscribe = useCallback((cb: () => void) => (id ? client.store.subscribeEntity(name, id, cb) : () => undefined), [client, name, id]);
  const get = useCallback(() => (id ? client.store.get(name, id) : undefined), [client, name, id]);
  return useSyncExternalStore(subscribe, get, get);
}
