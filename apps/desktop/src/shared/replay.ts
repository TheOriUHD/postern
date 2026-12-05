/**
 * What the preload does with a message from the main process when the web app
 * has (or hasn't) subscribed. No imports, so `node --test` can load it.
 *
 * The web app subscribes once at app level. A message that arrives while
 * nobody listens is dropped, unless the channel has a replay policy: then the
 * newest few are kept for a short time and handed to the first subscriber.
 * Menu commands never replay (pressing New Message three times on a page that
 * isn't listening must not open three composers later); a mailto: link that
 * launched the app does.
 */

export interface ReplayPolicy {
  /** How many messages to keep while nobody listens (the newest win). */
  max: number;
  /** How long a kept message stays deliverable. */
  ttlMs: number;
}

/** Bridge channels and what they keep while the web app isn't listening. */
export const REPLAY = {
  /** Menu, tray and shortcut commands: never replayed. */
  command: null,
  /** mailto: links: the newest few, for as long as a page takes to start. */
  mailto: { max: 3, ttlMs: 60_000 },
  /** A clicked notification: the last one, briefly (the window may still be loading). */
  notificationClick: { max: 1, ttlMs: 15_000 },
  /** State changes: only the latest matters, and only while it is fresh. */
  state: { max: 1, ttlMs: 60_000 },
} as const satisfies Record<string, ReplayPolicy | null>;

interface Kept<T> {
  value: T;
  at: number;
}

export class Fanout<T> {
  private readonly callbacks = new Set<(v: T) => void>();
  private kept: Kept<T>[] = [];
  private readonly policy: ReplayPolicy | null;
  private readonly now: () => number;
  private readonly onError: (err: unknown) => void;

  // (No parameter properties: `node --test` strips types but doesn't transform TypeScript.)
  constructor(policy: ReplayPolicy | null, now: () => number = Date.now, onError: (err: unknown) => void = () => {}) {
    this.policy = policy;
    this.now = now;
    this.onError = onError;
  }

  /** Messages waiting for a subscriber (expired ones don't count). */
  get pending(): number {
    this.prune();
    return this.kept.length;
  }

  /** A message from the main process: to the listeners, else kept or dropped. Returns what happened. */
  receive(value: T): "delivered" | "kept" | "dropped" {
    if (this.callbacks.size > 0) {
      this.dispatch(value);
      return "delivered";
    }
    if (!this.policy || this.policy.max <= 0) return "dropped";
    this.prune();
    this.kept.push({ value, at: this.now() });
    while (this.kept.length > this.policy.max) this.kept.shift();
    return "kept";
  }

  /** Adds a listener; the first one gets whatever is still fresh. Returns the unsubscribe function. */
  subscribe(cb: (v: T) => void): () => void {
    if (typeof cb !== "function") throw new TypeError("a callback function is required");
    this.callbacks.add(cb);
    this.prune();
    const waiting = this.kept;
    this.kept = [];
    for (const k of waiting) this.dispatch(k.value);
    return () => {
      this.callbacks.delete(cb);
    };
  }

  private prune(): void {
    if (!this.policy) {
      this.kept = [];
      return;
    }
    const oldest = this.now() - this.policy.ttlMs;
    this.kept = this.kept.filter((k) => k.at >= oldest);
  }

  private dispatch(value: T): void {
    for (const cb of [...this.callbacks]) {
      try {
        cb(value);
      } catch (err) {
        this.onError(err);
      }
    }
  }
}
