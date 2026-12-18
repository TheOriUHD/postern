/**
 * Zero-access: what the in-app engine says on its WebSocket about the Hub's lock
 * (`account.locked` / `account.unlocked`, hub/internal/clientmode/unlock.go). Core ignores these
 * messages; the socket factory (authSocket.ts) passes them here for the unlock screen.
 */
type Listener = (locked: boolean) => void;
const listeners = new Set<Listener>();

export function noteEngineLockMessage(locked: boolean): void {
  for (const l of [...listeners]) l(locked);
}

export function onEngineLockMessage(listener: Listener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}
