import type { Counts, ID, InboxCategory, ThreadListQuery, ThreadSummary } from "@postern/protocol";
import type { EntityStore, OverlayEvent } from "./store";
import { stableKey } from "./util/id";
import { matchesQuery, type PredicateContext } from "./views";

export interface CountsScope {
  space?: ID;
  mailbox?: ID;
}

type Pair = { total: number; unread: number };

interface Delta {
  views: Record<string, Pair>;
  splits: Record<string, Pair>;
  mailboxes: Record<ID, number>;
  tags: Record<ID, Pair>;
}

interface Pending {
  threads: OverlayEvent["threads"];
  delta: Delta;
  /** Set once the server applied the command: the next /counts answer requested after this replaces the delta. */
  settledAt?: number;
}

const VIEWS = ["inbox", "starred", "snoozed", "followups", "screener", "spam"] as const;
const CATEGORIES: InboxCategory[] = ["people", "notifications", "newsletters"];

function add(rec: Record<string, Pair>, key: string, total: number, unread: number): void {
  if (!total && !unread) return;
  const p = rec[key] ?? { total: 0, unread: 0 };
  rec[key] = { total: p.total + total, unread: p.unread + unread };
}

function isEmpty(d: Delta): boolean {
  return !Object.keys(d.views).length && !Object.keys(d.splits).length && !Object.keys(d.mailboxes).length && !Object.keys(d.tags).length;
}

/**
 * Sidebar counts with the user's own pending actions applied at once.
 *
 * The server's `/counts` answer is the base. Every optimistic overlay (archive, mark read, star,
 * snooze, …) contributes a delta computed from the thread summaries before and after it with the
 * same view predicates the lists use, so badges move with the row. A delta lives until the
 * command was rejected / undone (dropped immediately) or until the first `/counts` answer that
 * was requested after the server applied it (the answer then already contains the change).
 *
 * Covered: `views`, the three category `splits`, `mailboxes[].inboxUnread` and `tags`. Custom
 * splits (their membership is a server-side search) and per-folder message counters only move
 * when the server reports them.
 */
export class CountsTracker {
  private server: Counts | null = null;
  private scope: CountsScope = {};
  private scopeKey = stableKey({});
  private pending = new Map<string, Pending>();
  private clock = 0;
  private unsubs: Array<() => void>;

  constructor(
    private store: EntityStore,
    private opts: { now?: () => number; /** Called when a fresh `/counts` answer is needed to retire a delta. */ requestRefresh?: () => void } = {},
  ) {
    this.unsubs = [
      store.onOverlay((e) => this.onOverlay(e)),
      store.onChange((c) => {
        if (!c.reset) return;
        if (!store.getSingleton("user")) {
          // Signed out / wiped.
          this.pending.clear();
          this.server = null;
        } else if (this.pending.size === 0) {
          // Restore / bootstrap: whatever the store holds now is the base again.
          this.server = null;
        }
      }),
    ];
  }

  dispose(): void {
    for (const u of this.unsubs) u();
    this.unsubs = [];
  }

  /** The last server answer without optimistic changes (what should be persisted). */
  serverCounts(): Counts | null {
    return this.server ?? (this.pending.size === 0 ? this.store.getSingleton("counts") : null);
  }

  /** True while at least one optimistic delta is applied. */
  get adjusted(): boolean {
    for (const p of this.pending.values()) if (!isEmpty(p.delta)) return true;
    return false;
  }

  /** Counts for `space` / `mailbox` are shown from now on. Pending deltas are recomputed for it. */
  setScope(scope: CountsScope): void {
    const key = stableKey(scope);
    if (key === this.scopeKey) return;
    this.scope = scope;
    this.scopeKey = key;
    // The base belongs to the old scope until the next answer arrives; keep showing it unadjusted.
    this.server = null;
    for (const p of this.pending.values()) p.delta = this.deltaFor(p.threads);
  }

  /** Call right before requesting `/counts`; pass the result to `setServer` with the answer. */
  begin(): number {
    return ++this.clock;
  }

  /** A `/counts` answer whose request started at `startedAt` (from `begin()`). */
  setServer(counts: Counts, startedAt: number = ++this.clock): void {
    this.server = counts;
    for (const [id, p] of this.pending) {
      if (p.settledAt !== undefined && p.settledAt < startedAt) this.pending.delete(id);
    }
    this.publish();
  }

  private onOverlay(e: OverlayEvent): void {
    if (e.phase === "add") {
      if (!this.server && this.pending.size === 0) this.server = this.store.getSingleton("counts");
      const delta = this.deltaFor(e.threads);
      this.pending.set(e.id, { threads: e.threads, delta });
      if (!isEmpty(delta)) this.publish();
      return;
    }
    const p = this.pending.get(e.id);
    if (!p) return;
    if (e.reason === "confirmed" && !isEmpty(p.delta)) {
      // The server has it; our base does not yet. Keep the delta until a newer answer arrives.
      p.settledAt = ++this.clock;
      this.opts.requestRefresh?.();
      return;
    }
    this.pending.delete(e.id);
    if (!isEmpty(p.delta)) this.publish();
  }

  private ctx(): PredicateContext {
    return { folders: this.store.all("folder"), spaces: this.store.all("space"), now: (this.opts.now ?? Date.now)() };
  }

  private deltaFor(threads: OverlayEvent["threads"]): Delta {
    const d: Delta = { views: {}, splits: {}, mailboxes: {}, tags: {} };
    const ctx = this.ctx();
    const scope = this.scope;
    const member = (t: ThreadSummary | undefined, q: ThreadListQuery): boolean => !!t && matchesQuery(t, q, ctx) === true;
    const count = (rec: Record<string, Pair>, key: string, q: ThreadListQuery, before?: ThreadSummary, after?: ThreadSummary) => {
      const b = member(before, q);
      const a = member(after, q);
      add(rec, key, (a ? 1 : 0) - (b ? 1 : 0), (a && after!.unreadCount > 0 ? 1 : 0) - (b && before!.unreadCount > 0 ? 1 : 0));
    };
    for (const { before, after } of threads) {
      if (before === after) continue;
      for (const v of VIEWS) count(d.views, v, { view: v, space: scope.space, mailbox: scope.mailbox }, before, after);
      for (const c of CATEGORIES) count(d.splits, c, { view: "inbox", split: c, space: scope.space, mailbox: scope.mailbox }, before, after);
      const tags = new Set<ID>([...(before?.tagIds ?? []), ...(after?.tagIds ?? [])]);
      for (const tag of tags) count(d.tags, tag, { view: `tag:${tag}`, space: scope.space, mailbox: scope.mailbox }, before, after);
      // Unread inbox threads per mailbox are not scoped by space / mailbox.
      const mailboxes = new Set<ID>([...(before?.mailboxIds ?? []), ...(after?.mailboxIds ?? [])]);
      for (const mb of mailboxes) {
        const q: ThreadListQuery = { view: "inbox", mailbox: mb };
        const b = member(before, q) && before!.unreadCount > 0;
        const a = member(after, q) && after!.unreadCount > 0;
        const n = (a ? 1 : 0) - (b ? 1 : 0);
        if (n) d.mailboxes[mb] = (d.mailboxes[mb] ?? 0) + n;
      }
    }
    for (const rec of [d.views, d.splits, d.tags]) {
      for (const k of Object.keys(rec)) if (!rec[k]!.total && !rec[k]!.unread) delete rec[k];
    }
    for (const k of Object.keys(d.mailboxes)) if (!d.mailboxes[k]) delete d.mailboxes[k];
    return d;
  }

  private publish(): void {
    const base = this.server;
    if (!base) return;
    let out = base;
    let copied = false;
    const copy = (): Counts => {
      if (!copied) {
        out = { views: { ...base.views }, splits: { ...base.splits }, mailboxes: { ...base.mailboxes }, tags: { ...base.tags } };
        copied = true;
      }
      return out;
    };
    const bump = (rec: Record<string, Pair | undefined>, key: string, by: Pair) => {
      const cur = rec[key];
      if (!cur) return; // the server does not report this bucket (yet)
      rec[key] = { total: Math.max(0, cur.total + by.total), unread: Math.max(0, cur.unread + by.unread) };
    };
    for (const p of this.pending.values()) {
      const d = p.delta;
      if (isEmpty(d)) continue;
      const o = copy();
      for (const k of Object.keys(d.views)) bump(o.views as Record<string, Pair | undefined>, k, d.views[k]!);
      for (const k of Object.keys(d.splits)) bump(o.splits, k, d.splits[k]!);
      for (const k of Object.keys(d.tags)) bump(o.tags, k, d.tags[k]!);
      for (const k of Object.keys(d.mailboxes)) {
        const cur = o.mailboxes[k];
        if (cur) o.mailboxes[k] = { ...cur, inboxUnread: Math.max(0, cur.inboxUnread + d.mailboxes[k]!) };
      }
    }
    this.store.setSingleton("counts", out);
  }
}
