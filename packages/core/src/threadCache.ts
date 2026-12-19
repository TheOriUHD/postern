import type { ID, ThreadListQuery, ThreadPage, ThreadSummary } from "@postern/protocol";
import type { ApiClient, ApiError } from "./api";
import type { EntityStore, Selection, StoreChange } from "./store";
import { stableKey } from "./util/id";
import { compareThreads, matchesQuery, queryMailboxIds, rowKey, sortSignature, type PredicateContext } from "./views";

export type ListStatus = "idle" | "loading" | "loadingMore" | "revalidating" | "error";

export interface ListState {
  /**
   * Thread ids in display order. The same array instance until the order or membership changes
   * (a refresh that finds nothing new keeps it), so it is safe as a memo / list `data` key.
   */
  ids: readonly ID[];
  /** Cursor for the page after the last loaded row; null when the list is complete. */
  nextCursor: string | null;
  /**
   * One word for simple UIs. "loading": no rows yet (also before the first subscriber started the
   * load). "loadingMore" / "revalidating": rows are shown while a request runs. "error": the
   * first load failed (no rows) or the last "load more" failed (rows stay). "idle" otherwise.
   * `refreshing`, `loadingMore`, `loadMoreError` and `refreshError` say the same more precisely.
   */
  status: ListStatus;
  /** Set while `status` is "error". */
  error?: ApiError;
  /** The list was loaded at least once (or restored from persistence). */
  loaded: boolean;
  /** Data may be outdated and a background refresh is due. */
  stale: boolean;
  fetchedAt: number;
  /** A background refresh of loaded rows is running (may overlap with `loadingMore`). */
  refreshing: boolean;
  /** A "load more" page is being fetched. */
  loadingMore: boolean;
  /** The last "load more" failed. Rows stay; `loadMore()` retries from the same cursor. */
  loadMoreError?: ApiError;
  /** The last background refresh failed. Rows stay as they were; the next refresh clears it. */
  refreshError?: ApiError;
}

interface Job {
  ctrl: AbortController;
  promise: Promise<void>;
  /** Something was invalidated while the request ran: run once more when it ends. */
  rerun: boolean;
  /** The work is finished and its result is being published (so the result and "not busy" arrive together). */
  done: boolean;
}

/** "The page that ended with this row continues at `cursor`" — valid while the row has not moved. */
interface Anchor {
  cursor: string;
  sig: string;
}

interface Entry {
  key: string;
  query: ThreadListQuery;
  /**
   * Where the rows live: "thread" (conversations) or "messageRow" (one row per message, when
   * conversations are off: `unit=message`). Message lists are refetched after changes instead
   * of being patched.
   */
  rows: "thread" | "messageRow";
  state: ListState;
  idSet: Set<ID>;
  subscribers: Set<() => void>;
  lastUsed: number;
  /** First load or background refresh in flight. */
  refresh?: Job;
  /** "Load more" in flight. */
  more?: Job;
  loadError?: ApiError;
  failedAt: number;
  anchors: Map<ID, Anchor>;
  /** Goes up with every invalidation; rows the server returned since carry the current value in `seen`. */
  epoch: number;
  seen: Map<ID, number>;
  viewport?: { first: number; last: number };
  /** The next refresh replaces the list instead of merging (after a re-bootstrap). */
  replace: boolean;
  visibleTimer?: ReturnType<typeof setTimeout>;
  /**
   * The server row `nextCursor` continues after, as the server had it when it made the cursor.
   * A thread that sorts before it is inside the loaded range even when it sorts after the last
   * row shown (that row may be hidden by a pending archive, say).
   */
  tail?: ThreadSummary;
}

export interface PersistedPage {
  key: string;
  query: ThreadListQuery;
  ids: ID[];
  nextCursor: string | null;
  fetchedAt: number;
  lastUsed: number;
}

const NO_IDS: readonly ID[] = Object.freeze([]) as readonly ID[];
const EMPTY: ListState = { ids: NO_IDS, nextCursor: null, status: "loading", loaded: false, stale: true, fetchedAt: 0, refreshing: false, loadingMore: false };

export function queryKey(q: ThreadListQuery): string {
  const { cursor: _c, limit: _l, ...rest } = q;
  return stableKey(rest);
}

export interface ThreadListCacheOptions {
  pageSize?: number;
  /** Max lists kept in memory (least recently used without subscribers are evicted). */
  maxEntries?: number;
  now?: () => number;
  /** Rows a background refresh re-reads from the top of a list (default 100). */
  headWindow?: number;
  /** `setViewport` loads the next page when the last visible row is this close to the end (default 15). */
  loadMoreThreshold?: number;
}

function sameIds(a: readonly ID[], b: readonly ID[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

function clamp(n: number, lo: number, hi: number): number {
  return Math.max(lo, Math.min(hi, n));
}

/** The longest strictly increasing subsequence of `xs` (the values, in order). */
function longestIncreasing(xs: number[]): number[] {
  const tails: number[] = [];
  const prev: number[] = new Array<number>(xs.length).fill(-1);
  for (let i = 0; i < xs.length; i++) {
    let lo = 0;
    let hi = tails.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (xs[tails[mid]!]! < xs[i]!) lo = mid + 1;
      else hi = mid;
    }
    if (lo > 0) prev[i] = tails[lo - 1]!;
    tails[lo] = i;
  }
  const out: number[] = [];
  for (let i = tails.length ? tails[tails.length - 1]! : -1; i >= 0; i = prev[i]!) out.push(xs[i]!);
  return out.reverse();
}

/** Server limit for one /threads request. */
const MAX_WINDOW = 200;
const OVERSCAN = 10;
/** A list that must start over (re-bootstrap, refused cursor) re-reads at most this many rows. */
const REBUILD_MAX = 1000;
/** Change-feed marks kept (see `feedAt`). */
const FEED_MARKS = 5000;

/** The server could not read a cursor we sent (an earlier server version made it, say). */
function cursorRefused(err: unknown): boolean {
  return (err as ApiError | undefined)?.status === 400;
}

/**
 * Thread list query results keyed by ThreadListQuery. Lists hold ids; thread summaries live in
 * the EntityStore, so optimistic and synced changes show up instantly.
 *
 * What a list screen can rely on:
 * - A refresh never shortens a list or reorders rows that did not move: it re-reads the top of
 *   the list (and the rows around the reported viewport) and merges the answer into what is
 *   loaded. Rows further down stay, with their "load more" cursor, and are re-read lazily when
 *   they scroll into view (`setViewport`).
 * - "Load more" and a refresh run independently; a failed page keeps its cursor and
 *   `loadMore()` retries exactly that page.
 * - Requests are never duplicated: asking for a refresh or the next page while one is running
 *   joins it; an invalidation that arrives meanwhile runs once more afterwards.
 * - List updates and the entities they refer to are published in one notification.
 */
export class ThreadListCache {
  private entries = new Map<string, Entry>();
  private pageSize: number;
  private maxEntries: number;
  private headWindow: number;
  private loadMoreThreshold: number;
  private now: () => number;
  private revalidateTimer: ReturnType<typeof setTimeout> | null = null;
  private revalidateAt = 0;
  private unsub: () => void;
  private pagesRev = 0;
  /**
   * When the change feed last touched a thread (a counter, not a time). A list answer that left
   * before that is older than the store for that thread: it must neither overwrite the thread
   * nor decide where it goes (it would bring back an archived thread or drop new mail).
   */
  private feedSeq = 0;
  private feedAt = new Map<ID, number>();

  constructor(
    private api: ApiClient,
    private store: EntityStore,
    opts: ThreadListCacheOptions = {},
  ) {
    this.pageSize = opts.pageSize ?? 50;
    this.maxEntries = opts.maxEntries ?? 30;
    this.headWindow = clamp(opts.headWindow ?? 100, this.pageSize, MAX_WINDOW);
    this.loadMoreThreshold = opts.loadMoreThreshold ?? 15;
    this.now = opts.now ?? Date.now;
    this.unsub = store.onChange((c) => this.onStoreChange(c));
  }

  dispose(): void {
    this.unsub();
    if (this.revalidateTimer) clearTimeout(this.revalidateTimer);
    this.revalidateTimer = null;
    for (const e of this.entries.values()) this.abort(e);
    this.entries.clear();
  }

  private abort(e: Entry): void {
    e.refresh?.ctrl.abort();
    e.more?.ctrl.abort();
    e.refresh = undefined;
    e.more = undefined;
    if (e.visibleTimer) clearTimeout(e.visibleTimer);
    e.visibleTimer = undefined;
  }

  private ctx(): PredicateContext {
    return { folders: this.store.all("folder"), spaces: this.store.all("space"), now: this.now() };
  }

  /** A row of a list: a conversation, or a message row in message lists. */
  private row(e: Entry, id: ID): ThreadSummary | undefined {
    return this.store.get(e.rows, id);
  }

  private sig(e: Entry, t: ThreadSummary): string {
    return sortSignature(t, e.query.sort);
  }

  private entry(query: ThreadListQuery): Entry {
    const key = queryKey(query);
    let e = this.entries.get(key);
    if (!e) {
      e = {
        key,
        query: { ...query, cursor: undefined, limit: undefined },
        rows: query.unit === "message" ? "messageRow" : "thread",
        state: EMPTY,
        idSet: new Set(),
        subscribers: new Set(),
        lastUsed: this.now(),
        failedAt: 0,
        anchors: new Map(),
        epoch: 0,
        seen: new Map(),
        replace: false,
      };
      this.entries.set(key, e);
      this.evict();
    }
    return e;
  }

  private evict(): void {
    if (this.entries.size <= this.maxEntries) return;
    const candidates = [...this.entries.values()].filter((e) => e.subscribers.size === 0).sort((a, b) => a.lastUsed - b.lastUsed);
    while (this.entries.size > this.maxEntries && candidates.length) {
      const e = candidates.shift()!;
      this.abort(e);
      this.entries.delete(e.key);
      this.pagesRev++;
    }
  }

  /** Recompute the derived fields and publish the state if anything changed. */
  private update(e: Entry, patch: Partial<Pick<ListState, "ids" | "nextCursor" | "loaded" | "stale" | "fetchedAt" | "loadMoreError" | "refreshError">> = {}): void {
    const prev = e.state;
    const loaded = patch.loaded ?? prev.loaded;
    const loadMoreError = "loadMoreError" in patch ? patch.loadMoreError : prev.loadMoreError;
    const refreshError = "refreshError" in patch ? patch.refreshError : prev.refreshError;
    const busy = !!e.refresh && !e.refresh.done;
    const refreshing = loaded && busy;
    const loadingMore = !!e.more && !e.more.done;
    let status: ListStatus;
    if (!loaded) status = e.loadError && !busy ? "error" : "loading";
    else if (loadingMore) status = "loadingMore";
    else if (refreshing) status = "revalidating";
    else if (loadMoreError) status = "error";
    else status = "idle";
    const error = status === "error" ? (loaded ? loadMoreError : e.loadError) : undefined;
    const ids = patch.ids ?? prev.ids;
    const nextCursor = "nextCursor" in patch ? (patch.nextCursor ?? null) : prev.nextCursor;
    const stale = patch.stale ?? prev.stale;
    const fetchedAt = patch.fetchedAt ?? prev.fetchedAt;
    if (
      ids === prev.ids &&
      nextCursor === prev.nextCursor &&
      status === prev.status &&
      error === prev.error &&
      loaded === prev.loaded &&
      stale === prev.stale &&
      fetchedAt === prev.fetchedAt &&
      refreshing === prev.refreshing &&
      loadingMore === prev.loadingMore &&
      loadMoreError === prev.loadMoreError &&
      refreshError === prev.refreshError
    ) {
      return;
    }
    const next: ListState = { ids, nextCursor, status, loaded, stale, fetchedAt, refreshing, loadingMore };
    if (error) next.error = error;
    if (loadMoreError) next.loadMoreError = loadMoreError;
    if (refreshError) next.refreshError = refreshError;
    e.state = next;
    if (ids !== prev.ids) {
      e.idSet = new Set(ids);
      if (e.seen.size > ids.length * 2 + 200) {
        for (const id of e.seen.keys()) if (!e.idSet.has(id)) e.seen.delete(id);
        for (const id of e.anchors.keys()) if (!e.idSet.has(id)) e.anchors.delete(id);
      }
    }
    if (ids !== prev.ids || nextCursor !== prev.nextCursor || loaded !== prev.loaded) this.pagesRev++;
    if (e.subscribers.size === 0) return;
    this.store.transaction(() => {
      for (const l of e.subscribers) this.store.notify(l);
    });
  }

  /** Current state of a query (stable reference until it changes). */
  getState(query: ThreadListQuery): ListState {
    return this.entries.get(queryKey(query))?.state ?? EMPTY;
  }

  /**
   * Subscribe to a list. The first subscriber starts the first load, a refresh of stale data, or
   * a retry of a failed first load. Unsubscribing from a search cancels its requests.
   */
  subscribe(query: ThreadListQuery, listener: () => void): () => void {
    const e = this.entry(query);
    e.subscribers.add(listener);
    e.lastUsed = this.now();
    this.pagesRev++;
    if (!e.state.loaded) {
      if (!e.refresh && this.now() - e.failedAt >= 2000) void this.load(query);
    } else if (e.state.stale && !e.refresh) void this.revalidate(query);
    return () => {
      e.subscribers.delete(listener);
      e.lastUsed = this.now();
      if (e.subscribers.size > 0) return;
      e.viewport = undefined;
      // Every search-as-you-type step is its own list that nobody returns to: stop its requests.
      if (e.query.view === "search" && (e.refresh || e.more)) {
        setTimeout(() => {
          if (e.subscribers.size > 0) return;
          const unloaded = !e.state.loaded;
          this.abort(e);
          if (unloaded && this.entries.get(e.key) === e) this.entries.delete(e.key);
          else this.update(e);
        }, 0);
      }
    };
  }

  /**
   * A part of a list's state for `useSyncExternalStore(sel.subscribe, sel.getSnapshot)`: the
   * component re-renders only when that part changes (`isEqual`, default Object.is) — e.g.
   * `(s) => s.ids` for the rows, untouched by "refreshing" flipping on and off. Subscribing
   * counts as a list subscriber (it starts the load). Create it once per query (useMemo).
   */
  select<T>(query: ThreadListQuery, selector: (state: ListState) => T, isEqual: (a: T, b: T) => boolean = Object.is): Selection<T> {
    let from: ListState | undefined;
    let value = undefined as T;
    const read = (): T => {
      const state = this.getState(query);
      if (state === from) return value;
      const next = selector(state);
      if (from === undefined || !isEqual(value, next)) value = next;
      from = state;
      return value;
    };
    return {
      getSnapshot: read,
      subscribe: (listener) => {
        let last = read();
        return this.subscribe(query, () => {
          const v = read();
          if (v === last) return;
          last = v;
          listener();
        });
      },
    };
  }

  // ─────────────────────────────── requests ──

  private start(e: Entry, slot: "refresh" | "more", run: (signal: AbortSignal, job: Job) => Promise<void>): Promise<void> {
    const ctrl = new AbortController();
    const job: Job = { ctrl, rerun: false, done: false, promise: Promise.resolve() };
    e[slot] = job;
    job.promise = (async () => {
      try {
        do {
          job.rerun = false;
          job.done = false;
          await run(ctrl.signal, job);
        } while (job.rerun && !ctrl.signal.aborted && e.subscribers.size > 0);
      } catch (err) {
        console.error("[postern] thread list request failed unexpectedly", err);
      } finally {
        if (e[slot] === job) {
          e[slot] = undefined;
          this.update(e);
        }
      }
    })();
    this.update(e);
    return job.promise;
  }

  private anchor(e: Entry, id: ID): Anchor | undefined {
    const a = e.anchors.get(id);
    if (!a) return undefined;
    const t = this.row(e, id);
    if (!t || this.sig(e, t) !== a.sig) {
      e.anchors.delete(id);
      return undefined;
    }
    return a;
  }

  private setAnchor(e: Entry, id: ID | undefined, cursor: string | null): void {
    if (!id || !cursor) return;
    const t = this.row(e, id);
    if (t) e.anchors.set(id, { cursor, sig: this.sig(e, t) });
  }

  /**
   * Remember where a page ended: its last server row (as the server sent it, the cursor was made
   * from that) continues at `cursor`. The row may be hidden here (a pending archive): the anchor
   * then waits until it shows again. A row the change feed changed meanwhile gets none.
   */
  private anchorPage(e: Entry, page: ThreadPage, since: number): void {
    const last = page.threads[page.threads.length - 1];
    const cursor = page.nextCursor || null;
    if (!last || !cursor || (e.rows === "thread" && this.isFresh(last.id, since))) return;
    e.anchors.set(rowKey(last), { cursor, sig: this.sig(e, last) });
  }

  private isFresh(id: ID, since: number): boolean {
    return (this.feedAt.get(id) ?? -1) > since;
  }

  /** Thread ids of a fetched page that the change feed has not touched since `since`. */
  private current(e: Entry, page: ThreadPage, since: number): ThreadSummary[] {
    // Message lists don't race the feed: they are read again after every change.
    if (this.feedSeq <= since || e.rows === "messageRow") return page.threads;
    return page.threads.filter((t) => !this.isFresh(t.id, since));
  }

  /**
   * Threads the change feed touched after the request for `page` left (`since`): the answer is
   * older than the store for them. Returns those that belong in the list by the store's state —
   * placed by sort order afterwards — and leaves the rest out.
   */
  private freshRows(e: Entry, page: ThreadPage, old: readonly ID[], since: number, ctx: PredicateContext): ID[] {
    if (this.feedSeq <= since || e.rows === "messageRow") return [];
    const out: ID[] = [];
    const seen = new Set<ID>();
    const consider = (id: ID, listed: boolean) => {
      if (seen.has(id) || !this.isFresh(id, since)) return;
      seen.add(id);
      const t = this.store.get("thread", id);
      if (!t) return;
      const m = matchesQuery(t, e.query, ctx);
      if (m === true || (m === undefined && listed)) out.push(id);
    };
    for (const id of old) consider(id, true);
    for (const t of page.threads) consider(t.id, true);
    return out;
  }

  /**
   * Server rows that are visible here, in server order. The server decides membership; only a
   * thread with a pending optimistic change that moved it out of this view is left out.
   */
  private visibleRows(e: Entry, threads: ThreadSummary[], pending: Set<ID>, ctx: PredicateContext | null): ID[] {
    const out: ID[] = [];
    const seen = new Set<ID>();
    for (const row of threads) {
      const id = rowKey(row);
      if (seen.has(id)) continue;
      const t = this.row(e, id);
      if (!t) continue; // optimistically deleted
      if (ctx && pending.has(id) && matchesQuery(t, e.query, ctx) === false) continue;
      seen.add(id);
      out.push(id);
    }
    return out;
  }

  /** Threads with pending optimistic changes that now belong here but the server doesn't know yet. */
  private addPending(e: Entry, ids: ID[], pending: Set<ID>, ctx: PredicateContext | null, complete: boolean): void {
    if (!ctx || e.rows === "messageRow") return;
    const have = new Set(ids);
    for (const id of pending) {
      if (have.has(id)) continue;
      const t = this.store.get("thread", id);
      if (!t || matchesQuery(t, e.query, ctx) !== true) continue;
      if (this.insertSorted(ids, t, e, complete)) {
        have.add(id);
        e.seen.set(id, e.epoch);
      }
    }
  }

  /**
   * Merge a freshly fetched window into the list. `start` is where the window begins in the
   * current list (0 for the head, the row after an anchor for deeper windows).
   *
   * - Rows the server returned take the server's order.
   * - A row inside the window that the server no longer returns is dropped, but only when it
   *   sits between rows whose position provably did not change ("stable" rows: same sort
   *   signature before and after this fetch, same relative order as before). That keeps a row
   *   that jumped from far down from taking everything in between with it.
   * - Everything after the window stays as it was, with the list's cursor.
   */
  private merge(e: Entry, start: number, page: ThreadPage, replace = false, since = this.feedSeq): ID[] {
    const pageCursor = page.nextCursor || null;
    let fetched: ID[] = [];
    this.store.transaction(() => {
      // Threads the change feed changed after this request left: the store is newer than the
      // answer, so the answer neither overwrites them nor decides where they go.
      const threads = this.current(e, page, since);
      const before = new Map<ID, string | undefined>();
      for (const t of threads) {
        const prev = this.row(e, rowKey(t));
        before.set(rowKey(t), prev ? this.sig(e, prev) : undefined);
      }
      for (const t of threads) this.store.upsert(e.rows, t);
      const pending = this.store.overlayThreadIds();
      const raced = this.feedSeq > since;
      const ctx = pending.size || raced ? this.ctx() : null;
      fetched = this.visibleRows(e, threads, pending, ctx);
      const inWindow = new Set(fetched);
      let old = replace ? NO_IDS : e.state.ids;
      const freshRows = raced && ctx ? this.freshRows(e, page, old, since, ctx) : [];
      if (freshRows.length || raced) {
        // Merge without them; they are put back by sort order below.
        const kept: ID[] = [];
        let ahead = 0;
        for (let i = 0; i < old.length; i++) {
          const id = old[i]!;
          if (this.isFresh(id, since)) {
            if (i < start) ahead++;
            continue;
          }
          kept.push(id);
        }
        if (kept.length !== old.length) {
          old = kept;
          start -= ahead;
        }
      }
      const complete = pageCursor === null;
      let next: ID[];
      let nextCursor = replace ? pageCursor : e.state.nextCursor;
      if (replace) {
        e.anchors.clear();
        e.seen.clear();
        next = fetched;
        e.tail = page.threads[page.threads.length - 1];
      } else if (complete) {
        // The server's list ends inside this window: nothing exists after it.
        next = start > 0 ? [...old.slice(0, start).filter((id) => !inWindow.has(id)), ...fetched] : fetched;
        nextCursor = null;
      } else {
        const pos = new Map<ID, number>();
        for (let i = start; i < old.length; i++) pos.set(old[i]!, i);
        const candidates: number[] = [];
        for (const id of fetched) {
          const p = pos.get(id);
          if (p === undefined) continue;
          const t = this.row(e, id);
          if (t && before.get(id) === this.sig(e, t)) candidates.push(p);
        }
        let boundary = start - 1;
        const cap = Math.max(this.pageSize, fetched.length);
        for (const p of longestIncreasing(candidates)) {
          let gap = 0;
          for (let i = boundary + 1; i < p; i++) if (!inWindow.has(old[i]!)) gap++;
          // More rows vanished between two unmoved rows than a window holds: don't trust it.
          if (gap > cap) break;
          boundary = p;
        }
        next = [];
        for (let i = 0; i < start && i < old.length; i++) if (!inWindow.has(old[i]!)) next.push(old[i]!);
        for (const id of fetched) next.push(id);
        let tail = 0;
        for (let i = boundary + 1; i < old.length; i++) {
          if (inWindow.has(old[i]!)) continue;
          next.push(old[i]!);
          tail++;
        }
        // The window reached the end of what is loaded: its cursor is the list's cursor now.
        if (tail === 0) {
          nextCursor = pageCursor;
          e.tail = page.threads[page.threads.length - 1];
        }
      }
      for (const id of freshRows) {
        if (next.includes(id)) continue;
        const t = this.row(e, id);
        // A row that was shown stays inside what is loaded unless we know it now sorts past it.
        if (t && this.insertSorted(next, t, e, nextCursor === null, !e.tail && e.idSet.has(id))) e.seen.set(id, e.epoch);
      }
      this.addPending(e, next, pending, ctx, nextCursor === null);
      for (const id of fetched) e.seen.set(id, e.epoch);
      this.anchorPage(e, page, since);
      this.update(e, { ids: sameIds(e.state.ids, next) ? e.state.ids : next, nextCursor });
    });
    return fetched;
  }

  /**
   * First load of a list, or (with `replace`) a reload that discards what is loaded. A loaded
   * list that starts over (re-bootstrap, a cursor the server refused) re-reads as many rows as it
   * showed (up to REBUILD_MAX), so it does not shrink to one page under the user's thumb.
   */
  private async runLoad(e: Entry, signal: AbortSignal, job: Job): Promise<void> {
    const epoch = e.epoch;
    const since = this.feedSeq;
    try {
      const want = e.state.loaded ? clamp(e.state.ids.length, this.pageSize, REBUILD_MAX) : this.pageSize;
      const threads: ThreadSummary[] = [];
      let cursor: string | undefined;
      let page: ThreadPage;
      do {
        page = await this.api.threads.list({ ...e.query, cursor, limit: Math.min(MAX_WINDOW, Math.max(this.pageSize, want - threads.length)) }, signal);
        if (signal.aborted) return;
        threads.push(...page.threads);
        cursor = page.nextCursor || undefined;
      } while (cursor && threads.length < want);
      e.loadError = undefined;
      e.replace = false;
      this.store.transaction(() => {
        this.merge(e, 0, { threads, nextCursor: cursor ?? null }, true, since);
        job.done = !job.rerun;
        this.update(e, { loaded: true, stale: e.epoch !== epoch, fetchedAt: this.now(), refreshError: undefined, loadMoreError: undefined });
      });
    } catch (err) {
      if (signal.aborted) return;
      e.failedAt = this.now();
      job.done = !job.rerun;
      if (e.state.loaded) this.update(e, { refreshError: err as ApiError });
      else {
        e.loadError = err as ApiError;
        this.update(e);
      }
    }
  }

  /** Background refresh: re-read the top of the list, then stale rows in view, and merge. */
  private async runRefresh(e: Entry, signal: AbortSignal, job: Job): Promise<void> {
    const epoch = e.epoch;
    const since = this.feedSeq;
    try {
      const limit = Math.min(this.headWindow, Math.max(this.pageSize, e.state.ids.length));
      const page = await this.api.threads.list({ ...e.query, cursor: undefined, limit }, signal);
      if (signal.aborted) return;
      this.merge(e, 0, page, false, since);
      if (!(await this.refreshVisible(e, signal, job))) return;
      if (signal.aborted) return;
      job.done = !job.rerun;
      this.update(e, { stale: e.epoch !== epoch, fetchedAt: this.now(), refreshError: undefined });
    } catch (err) {
      if (signal.aborted) return;
      e.failedAt = this.now();
      job.done = !job.rerun;
      this.update(e, { refreshError: err as ApiError });
    }
  }

  private runMain(e: Entry, signal: AbortSignal, job: Job): Promise<void> {
    return e.state.loaded && !e.replace ? this.runRefresh(e, signal, job) : this.runLoad(e, signal, job);
  }

  /**
   * The server refused one of our cursors (made by an earlier version, say): none of them can be
   * trusted. The list re-reads from the top, keeping its length, and pages on from fresh cursors.
   */
  private restartPaging(e: Entry): void {
    e.anchors.clear();
    e.tail = undefined;
    e.replace = true;
  }

  /**
   * The next stale stretch worth re-reading: rows in the viewport the server has not confirmed
   * since the last invalidation, or the end of a list that claimed to be complete before it.
   */
  private staleSegment(e: Entry): { anchorId?: ID; cursor: string | undefined; limit: number; from: number; to: number } | null {
    const ids = e.state.ids;
    if (!ids.length) return null;
    const stale = (i: number) => e.seen.get(ids[i]!) !== e.epoch;
    let from = -1;
    let to = -1;
    if (e.viewport) {
      const last = Math.min(e.viewport.last, ids.length - 1);
      for (let i = Math.min(e.viewport.first, ids.length - 1); i <= last; i++) {
        if (!stale(i)) continue;
        from = i;
        to = last;
        break;
      }
    }
    if (from < 0 && e.state.nextCursor === null && stale(ids.length - 1)) from = to = ids.length - 1;
    if (from < 0) return null;
    for (let j = from - 1; j >= Math.max(0, from - MAX_WINDOW); j--) {
      const a = this.anchor(e, ids[j]!);
      if (a) return { anchorId: ids[j]!, cursor: a.cursor, limit: clamp(to - j + OVERSCAN, this.pageSize, MAX_WINDOW), from, to };
    }
    if (to < MAX_WINDOW - OVERSCAN) return { cursor: undefined, limit: clamp(to + 1 + OVERSCAN, this.pageSize, MAX_WINDOW), from, to };
    // No page boundary within reach: these rows stay as they are until the list is reloaded.
    for (let i = from; i <= to; i++) e.seen.set(ids[i]!, e.epoch);
    return null;
  }

  /**
   * Re-read stale rows in view. Returns false when a cursor was refused: the job then runs once
   * more as a rebuild (`restartPaging`).
   */
  private async refreshVisible(e: Entry, signal: AbortSignal, job: Job): Promise<boolean> {
    for (let round = 0; round < 3; round++) {
      const seg = this.staleSegment(e);
      if (!seg) return true;
      const attempted = e.state.ids.slice(seg.from, seg.to + 1);
      const epoch = e.epoch;
      const since = this.feedSeq;
      let page: ThreadPage;
      try {
        page = await this.api.threads.list({ ...e.query, cursor: seg.cursor, limit: seg.limit }, signal);
      } catch (err) {
        if (signal.aborted || !seg.cursor || !cursorRefused(err)) throw err;
        this.restartPaging(e);
        job.rerun = true;
        return false;
      }
      if (signal.aborted) return true;
      // The anchor row may have moved while the request ran: look its position up again, and
      // drop the answer when the cursor no longer describes that row.
      let start = 0;
      if (seg.anchorId) {
        const at = this.anchor(e, seg.anchorId)?.cursor === seg.cursor ? e.state.ids.indexOf(seg.anchorId) : -1;
        start = at + 1;
      }
      if (seg.anchorId && start === 0) continue;
      const fetched = this.merge(e, start, page, false, since);
      if (e.epoch !== epoch) continue;
      // Rows the window covered are checked for this invalidation, whatever came of them. Rows
      // that new rows pushed past its end are not: they are read with the next stretch.
      const covered = !page.nextCursor || !fetched.length ? Infinity : e.state.ids.indexOf(fetched[fetched.length - 1]!);
      for (const id of attempted) {
        if (!e.idSet.has(id)) continue;
        if (covered === Infinity || e.state.ids.indexOf(id) <= covered) e.seen.set(id, epoch);
      }
    }
    return true;
  }

  private async runVisible(e: Entry, signal: AbortSignal, job: Job): Promise<void> {
    if (e.replace) return this.runLoad(e, signal, job);
    try {
      await this.refreshVisible(e, signal, job);
    } catch (err) {
      if (signal.aborted) return;
      e.failedAt = this.now();
      job.done = !job.rerun;
      this.update(e, { refreshError: err as ApiError });
    }
  }

  /**
   * Load a list. Not loaded yet: fetch the first page (joins a load that is already running;
   * `force` restarts it — the "Try again" button). Already loaded: the same as `revalidate`,
   * unless `replace` asks to discard the loaded rows and start from the first page again.
   */
  load(query: ThreadListQuery, opts: { force?: boolean; replace?: boolean } = {}): Promise<void> {
    const e = this.entry(query);
    if (opts.replace) e.replace = true;
    if (e.refresh) {
      if (!opts.force && !opts.replace) return e.refresh.promise;
      e.refresh.ctrl.abort();
      e.refresh = undefined;
    }
    return this.start(e, "refresh", (signal, job) => this.runMain(e, signal, job));
  }

  /**
   * Refresh a loaded list in the background without shortening or reordering it (see the class
   * comment). Joins a refresh that is already running. Resolves when it is done; never rejects
   * (a failure is reported as `refreshError`).
   */
  revalidate(query: ThreadListQuery): Promise<void> {
    const e = this.entries.get(queryKey(query));
    if (!e) return Promise.resolve();
    if (e.refresh) return e.refresh.promise;
    return this.start(e, "refresh", (signal, job) => this.runMain(e, signal, job));
  }

  /**
   * Fetch the page after the last loaded row. Works while a refresh is running, joins a page
   * request that is already in flight, and after a failure retries the page that failed.
   * Resolves when done; never rejects (a failure is reported as `loadMoreError`, status "error").
   */
  loadMore(query: ThreadListQuery): Promise<void> {
    const e = this.entries.get(queryKey(query));
    if (!e || !e.state.loaded) return Promise.resolve();
    if (e.more) return e.more.promise;
    // Starting over (a refused cursor): the rebuild brings fresh cursors.
    if (e.replace) return e.refresh?.promise ?? this.load(e.query);
    if (!e.state.nextCursor) return Promise.resolve();
    return this.store.transaction(() => this.startMore(e));
  }

  private startMore(e: Entry): Promise<void> {
    if (e.state.loadMoreError) this.update(e, { loadMoreError: undefined });
    return this.start(e, "more", async (signal, job) => {
      try {
        for (let attempt = 0; attempt < 2; attempt++) {
          const cursor = e.state.nextCursor;
          if (!cursor) return;
          const since = this.feedSeq;
          let page: ThreadPage;
          try {
            page = await this.api.threads.list({ ...e.query, cursor, limit: this.pageSize }, signal);
          } catch (err) {
            if (signal.aborted || !cursorRefused(err) || e.state.nextCursor !== cursor) throw err;
            // Not a failure to show: the list re-reads from the top and pages on from there.
            this.restartPaging(e);
            job.done = true;
            this.update(e);
            void this.load(e.query, { replace: true });
            return;
          }
          if (signal.aborted) return;
          let done = false;
          this.store.transaction(() => {
            const threads = this.current(e, page, since);
            for (const t of threads) this.store.upsert(e.rows, t);
            // A refresh moved the end of the list meanwhile: this page no longer follows it.
            if (e.state.nextCursor !== cursor) return;
            done = true;
            const pending = this.store.overlayThreadIds();
            const raced = threads.length !== page.threads.length;
            const ctx = pending.size || raced ? this.ctx() : null;
            const rows = this.visibleRows(e, threads, pending, ctx);
            const ids = [...e.state.ids];
            let appended = false;
            for (const id of rows) {
              e.seen.set(id, e.epoch);
              if (e.idSet.has(id)) continue;
              ids.push(id);
              appended = true;
            }
            const nextCursor = page.nextCursor || null;
            e.tail = page.threads[page.threads.length - 1] ?? e.tail;
            // Rows the change feed changed meanwhile go where the store says they sort.
            if (raced && ctx) {
              for (const id of this.freshRows(e, page, NO_IDS, since, ctx)) {
                if (ids.includes(id)) continue;
                const t = this.row(e, id);
                if (t && this.insertSorted(ids, t, e, nextCursor === null)) appended = true;
              }
            }
            this.anchorPage(e, page, since);
            job.done = true;
            this.update(e, { ids: appended ? ids : e.state.ids, nextCursor, loadMoreError: undefined });
          });
          if (done) return;
        }
      } catch (err) {
        if (signal.aborted) return;
        e.failedAt = this.now();
        job.done = true;
        this.update(e, { loadMoreError: err as ApiError });
      }
    });
  }

  /**
   * Tell the cache which rows are on screen (indices into `ids`; call it from the list's
   * visible-range callback, it is cheap). The cache then
   * - loads the next page when the last visible row is near the end (unless `autoLoadMore` is
   *   false or the last page failed — then `loadMore()` is the retry), and
   * - re-reads rows in view that have not been confirmed since the last invalidation.
   */
  setViewport(query: ThreadListQuery, first: number, last: number, opts: { autoLoadMore?: boolean } = {}): void {
    const e = this.entries.get(queryKey(query));
    if (!e) return;
    const a = Math.max(0, Math.floor(first));
    e.viewport = { first: a, last: Math.max(a, Math.floor(last)) };
    if (!e.state.loaded) return;
    if (opts.autoLoadMore !== false && e.state.nextCursor && !e.more && !e.replace && !e.state.loadMoreError && e.viewport.last >= e.state.ids.length - this.loadMoreThreshold) {
      void this.loadMore(e.query);
    }
    if (e.refresh || e.visibleTimer || e.subscribers.size === 0) return;
    if (!this.hasStaleRowsInView(e)) return;
    e.visibleTimer = setTimeout(() => {
      e.visibleTimer = undefined;
      if (e.refresh || e.subscribers.size === 0 || this.entries.get(e.key) !== e) return;
      void this.start(e, "refresh", (signal, job) => this.runVisible(e, signal, job));
    }, 150);
  }

  private hasStaleRowsInView(e: Entry): boolean {
    const ids = e.state.ids;
    if (!e.viewport || !ids.length) return false;
    const last = Math.min(e.viewport.last, ids.length - 1);
    for (let i = Math.min(e.viewport.first, ids.length - 1); i <= last; i++) if (e.seen.get(ids[i]!) !== e.epoch) return true;
    return false;
  }

  /**
   * Mark lists stale (all, or those that may include a mailbox) and refresh the subscribed ones
   * soon. Lists keep their rows; `replace` makes the next refresh start over from the first
   * page (after a re-bootstrap, when the local rows can no longer be trusted). `match` narrows it
   * to the lists it accepts.
   */
  invalidate(filter?: { mailboxId?: ID; replace?: boolean; match?: (q: ThreadListQuery) => boolean }): void {
    for (const e of this.entries.values()) {
      if (filter?.mailboxId && e.query.mailbox && !queryMailboxIds(e.query.mailbox).includes(filter.mailboxId)) continue;
      if (filter?.match && !filter.match(e.query)) continue;
      e.epoch++;
      if (filter?.replace && e.state.loaded) e.replace = true;
      if (e.refresh) e.refresh.rerun = true;
      this.update(e, { stale: true });
    }
    this.scheduleRevalidate();
  }

  /**
   * Refresh every list with subscribers (foreground / reconnect). Lists refreshed less than
   * `minAgeMs` ago that are not stale are skipped; failed first loads are retried.
   */
  revalidateActive(opts: { minAgeMs?: number } = {}): void {
    const now = this.now();
    for (const e of this.entries.values()) {
      if (e.subscribers.size === 0) continue;
      if (e.state.loaded && !e.state.stale && opts.minAgeMs && now - e.state.fetchedAt < opts.minAgeMs) continue;
      void this.revalidate(e.query);
    }
  }

  /** Retry what failed on lists that are on screen (called when the connection is back). */
  retryFailed(): void {
    for (const e of this.entries.values()) {
      if (e.subscribers.size === 0) continue;
      if (!e.state.loaded) {
        if (e.loadError && !e.refresh) void this.load(e.query);
        continue;
      }
      if (e.state.loadMoreError && !e.more) void this.loadMore(e.query);
      if (e.state.refreshError && !e.refresh) void this.revalidate(e.query);
    }
  }

  private scheduleRevalidate(delay = 250): void {
    const at = this.now() + delay;
    if (this.revalidateTimer) {
      if (at >= this.revalidateAt) return;
      clearTimeout(this.revalidateTimer);
    }
    this.revalidateAt = at;
    this.revalidateTimer = setTimeout(() => {
      this.revalidateTimer = null;
      const signedIn = !!this.store.getSingleton("user");
      for (const e of [...this.entries.values()]) {
        if (e.subscribers.size === 0 || e.refresh) continue;
        // After a wipe the lists are empty and stay so until someone signs in again.
        if (!e.state.loaded && !signedIn) continue;
        if (!e.state.loaded || e.state.stale || e.replace) void this.revalidate(e.query);
      }
    }, delay);
  }

  /**
   * Put `t` where it sorts. Past the last loaded row only when that is still inside what the
   * server has given us: the list is complete, `t` sorts before the row the cursor continues
   * after (`Entry.tail`), or `atEnd` says so.
   */
  private insertSorted(ids: ID[], t: ThreadSummary, e: Entry, complete: boolean, atEnd = false): boolean {
    const order = e.query;
    let lo = 0;
    let hi = ids.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      const other = this.row(e, ids[mid]!);
      if (!other || compareThreads(other, t, order) <= 0) lo = mid + 1;
      else hi = mid;
    }
    if (lo >= ids.length && !complete && ids.length > 0 && !atEnd && !(e.tail && compareThreads(t, e.tail, order) <= 0)) return false;
    ids.splice(lo, 0, rowKey(t));
    return true;
  }

  /** Copy what belongs to the whole conversation from changed conversations onto their message rows. */
  private syncMessageRows(e: Entry, threadIds: ReadonlySet<ID>): void {
    const patches: ThreadSummary[] = [];
    for (const key of e.state.ids) {
      const r = this.store.get("messageRow", key);
      if (!r || !threadIds.has(r.id)) continue;
      const t = this.store.get("thread", r.id);
      if (!t) continue;
      const same =
        r.pinned === t.pinned &&
        r.muted === t.muted &&
        r.snoozedUntil === t.snoozedUntil &&
        r.followUpAt === t.followUpAt &&
        r.tagIds.length === t.tagIds.length &&
        r.tagIds.every((x, i) => x === t.tagIds[i]);
      if (same) continue;
      const next: ThreadSummary = { ...r, pinned: t.pinned, muted: t.muted, tagIds: [...t.tagIds] };
      if (t.snoozedUntil) next.snoozedUntil = t.snoozedUntil;
      else delete next.snoozedUntil;
      if (t.followUpAt) next.followUpAt = t.followUpAt;
      else delete next.followUpAt;
      patches.push(next);
    }
    // After this change has been handled: the rows' own change comes next.
    if (patches.length) queueMicrotask(() => this.store.transaction(() => patches.forEach((p) => this.store.upsert("messageRow", p))));
  }

  private onStoreChange(c: StoreChange): void {
    if (c.feedThreadIds.size) {
      for (const id of c.feedThreadIds) {
        this.feedAt.delete(id);
        this.feedAt.set(id, ++this.feedSeq);
      }
      if (this.feedAt.size > FEED_MARKS) {
        // Oldest first (insertion order): a request older than thousands of changes is rare.
        for (const id of this.feedAt.keys()) {
          this.feedAt.delete(id);
          if (this.feedAt.size <= FEED_MARKS / 2) break;
        }
      }
    }
    if (c.reset) {
      // Bootstrap / restore / wipe. Rows the server listed stay valid (membership is the
      // server's call, not a folder lookup), so nothing is refetched here: a re-bootstrap
      // invalidates explicitly (SyncEngine), a wipe clears. Only lists that were emptied and
      // are still on screen (another user signed in) need their first page again.
      this.scheduleRevalidate(0);
      if (c.threadIds.size > 0 && this.store.size("thread") === 0) {
        // The store was emptied (sign-out): empty the lists in one step instead of row by row.
        this.clear();
        return;
      }
    }
    const rowsGone = c.entityIds.messageRow;
    if (c.threadIds.size === 0 && !rowsGone?.size) return;
    const ctx = this.ctx();
    let refetch = false;
    for (const e of this.entries.values()) {
      if (!e.state.loaded) continue;
      if (e.rows === "messageRow") {
        // A message row that was taken away (an optimistic archive, say) leaves at once.
        if (rowsGone?.size) {
          const ids = e.state.ids.filter((id) => !rowsGone.has(id) || this.store.get("messageRow", id));
          if (ids.length !== e.state.ids.length) this.update(e, { ids });
        }
        // Conversation-wide state (tags, pin, mute, snooze, follow-up) shows on every message row
        // at once, before the list is read again.
        if (c.threadIds.size && !c.reset) this.syncMessageRows(e, c.threadIds);
        // Anything the change feed brought: read the list again (rows in view too).
        if (c.feedThreadIds.size && !c.reset) {
          e.epoch++;
          if (e.refresh) e.refresh.rerun = true;
          this.update(e, { stale: true });
          refetch = true;
        }
        continue;
      }
      if (c.threadIds.size === 0) continue;
      let ids: ID[] | null = null;
      let unknown = false;
      const drop = (id: ID) => {
        ids ??= [...e.state.ids];
        const at = ids.indexOf(id);
        if (at >= 0) ids.splice(at, 1);
      };
      for (const id of c.threadIds) {
        const t = this.store.get("thread", id);
        const inList = e.idSet.has(id);
        if (!t) {
          if (inList) drop(id);
          continue;
        }
        const m = matchesQuery(t, e.query, ctx);
        if (m === undefined) {
          // Search / custom split: only the server can say. Ask again when the change came from
          // the change feed; our own fetches and optimistic changes are no news.
          if (c.feedThreadIds.has(id)) unknown = true;
          if (!inList) continue;
        }
        if (m === false) {
          if (inList) drop(id);
          continue;
        }
        if (inList) {
          // Still here: it only moves when what it is sorted by changed.
          const prev = c.previousThreads.get(id);
          if (prev && this.sig(e, prev) === this.sig(e, t)) continue;
          ids ??= [...e.state.ids];
          const idx = ids.indexOf(id);
          if (idx >= 0) ids.splice(idx, 1);
          const inserted = this.insertSorted(ids, t, e, e.state.nextCursor === null);
          if (!inserted && idx >= 0) ids.splice(idx, 0, id); // keep its old position if outside window
        } else {
          ids ??= [...e.state.ids];
          if (this.insertSorted(ids, t, e, e.state.nextCursor === null)) e.seen.set(id, e.epoch);
        }
      }
      if (ids && !sameIds(ids, e.state.ids)) this.update(e, { ids });
      if (unknown) {
        this.update(e, { stale: true });
        this.scheduleRevalidate(1000);
      }
    }
    if (refetch) this.scheduleRevalidate(300);
  }

  // ─────────────────────────────── persistence ──

  /** Goes up whenever `exportPages()` would return something different. */
  get pagesRevision(): number {
    return this.pagesRev;
  }

  exportPages(maxLists = 8, maxIds = 100): PersistedPage[] {
    return [...this.entries.values()]
      .filter((e) => e.state.loaded && e.query.view !== "search" && e.rows === "thread")
      .sort((a, b) => b.lastUsed - a.lastUsed)
      .slice(0, maxLists)
      .map((e) => {
        let ids = e.state.ids as ID[];
        let nextCursor = e.state.nextCursor;
        if (ids.length > maxIds) {
          // Cut at a page boundary we hold a cursor for, so the restored list can load more at once.
          nextCursor = "__truncated__";
          let cut = maxIds;
          for (let i = maxIds - 1; i >= 0; i--) {
            const a = this.anchor(e, ids[i]!);
            if (!a) continue;
            cut = i + 1;
            nextCursor = a.cursor;
            break;
          }
          ids = ids.slice(0, cut);
        } else ids = ids.slice();
        return { key: e.key, query: e.query, ids, nextCursor, fetchedAt: e.state.fetchedAt, lastUsed: e.lastUsed };
      });
  }

  /** Restore persisted lists (stale: the first subscriber refreshes them). Loaded lists are left alone. */
  importPages(pages: PersistedPage[]): void {
    for (const p of pages) {
      if (p.query.unit === "message") continue;
      const e = this.entry(p.query);
      if (e.state.loaded) continue;
      const ids = p.ids.filter((id) => this.store.get("thread", id));
      // A truncated cursor can't be resumed; the first refresh fetches a fresh one.
      const nextCursor = p.nextCursor === "__truncated__" ? null : p.nextCursor;
      if (nextCursor && ids.length && ids[ids.length - 1] === p.ids[p.ids.length - 1]) {
        this.setAnchor(e, ids[ids.length - 1], nextCursor);
        e.tail = this.store.get("thread", ids[ids.length - 1]!);
      }
      e.loadError = undefined;
      this.update(e, { ids, nextCursor, loaded: true, stale: true, fetchedAt: p.fetchedAt });
      e.lastUsed = p.lastUsed;
    }
  }

  /** All thread ids referenced by cached lists (for persistence). */
  referencedThreadIds(maxLists = 8, maxIds = 100): Set<ID> {
    const s = new Set<ID>();
    for (const p of this.exportPages(maxLists, maxIds)) for (const id of p.ids) s.add(id);
    return s;
  }

  clear(): void {
    for (const e of this.entries.values()) {
      this.abort(e);
      e.anchors.clear();
      e.seen.clear();
      e.loadError = undefined;
      e.failedAt = 0;
      e.replace = false;
      e.viewport = undefined;
      e.tail = undefined;
      this.update(e, { ids: NO_IDS, nextCursor: null, loaded: false, stale: true, fetchedAt: 0, loadMoreError: undefined, refreshError: undefined });
    }
  }
}
