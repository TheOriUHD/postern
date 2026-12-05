import type { ID } from "@postern/protocol";
import { useCallback, useSyncExternalStore } from "react";

/**
 * Which rows of a list are selected. Kept outside React state so that selecting
 * one row re-renders that row (and the bars that show the count), not every
 * visible row: each row subscribes to its own id.
 */
export class SelectionStore {
  private ids = new Set<ID>();
  /** Selection mode stays on until it is ended (Done, or after an action), also with nothing selected. */
  private mode = false;
  private snapshot: readonly ID[] = [];
  private byId = new Map<ID, Set<() => void>>();
  private modeListeners = new Set<() => void>();
  private allListeners = new Set<() => void>();

  has = (id: ID): boolean => this.ids.has(id);

  get size(): number {
    return this.ids.size;
  }

  /** True while the list is in selection mode (started by a long press or by "Select"). */
  get active(): boolean {
    return this.mode;
  }

  /** Enter selection mode with nothing selected yet. */
  begin(): void {
    if (this.mode) return;
    this.mode = true;
    this.publish([], false);
  }

  /** The selected ids, the same array until the selection changes. */
  list = (): readonly ID[] => this.snapshot;

  toggle(id: ID): void {
    const wasActive = this.active;
    if (this.ids.has(id)) this.ids.delete(id);
    else this.ids.add(id);
    this.mode = true;
    this.publish([id], wasActive);
  }

  add(id: ID): void {
    if (this.ids.has(id)) return;
    const wasActive = this.active;
    this.ids.add(id);
    this.mode = true;
    this.publish([id], wasActive);
  }

  /** Select exactly these rows. */
  set(ids: readonly ID[]): void {
    const wasActive = this.active;
    const next = new Set(ids);
    const changed: ID[] = [];
    for (const id of this.ids) if (!next.has(id)) changed.push(id);
    for (const id of next) if (!this.ids.has(id)) changed.push(id);
    if (!changed.length) return;
    this.ids = next;
    this.mode = true;
    this.publish(changed, wasActive);
  }

  /** Leave selection mode. */
  clear(): void {
    if (!this.mode && !this.ids.size) return;
    const wasActive = this.active;
    const changed = [...this.ids];
    this.ids = new Set();
    this.mode = false;
    this.publish(changed, wasActive);
  }

  /** Drop ids that are no longer rows of the list (archived elsewhere, synced away). */
  retain(present: (id: ID) => boolean): void {
    const gone = [...this.ids].filter((id) => !present(id));
    if (!gone.length) return;
    const wasActive = this.active;
    for (const id of gone) this.ids.delete(id);
    this.publish(gone, wasActive);
  }

  private publish(changed: readonly ID[], wasActive: boolean): void {
    this.snapshot = [...this.ids];
    for (const id of changed) {
      const set = this.byId.get(id);
      if (set) for (const l of [...set]) l();
    }
    if (wasActive !== this.active) for (const l of [...this.modeListeners]) l();
    for (const l of [...this.allListeners]) l();
  }

  subscribeId = (id: ID, listener: () => void): (() => void) => {
    let set = this.byId.get(id);
    if (!set) {
      set = new Set();
      this.byId.set(id, set);
    }
    set.add(listener);
    const own = set;
    return () => {
      own.delete(listener);
      if (own.size === 0 && this.byId.get(id) === own) this.byId.delete(id);
    };
  };

  subscribeMode = (listener: () => void): (() => void) => {
    this.modeListeners.add(listener);
    return () => {
      this.modeListeners.delete(listener);
    };
  };

  subscribeAll = (listener: () => void): (() => void) => {
    this.allListeners.add(listener);
    return () => {
      this.allListeners.delete(listener);
    };
  };
}

/** Whether this row is selected. Re-renders only when that changes. */
export function useIsSelected(selection: SelectionStore | undefined, id: ID): boolean {
  const subscribe = useCallback((cb: () => void) => (selection ? selection.subscribeId(id, cb) : unsubscribed), [selection, id]);
  const get = useCallback(() => (selection ? selection.has(id) : false), [selection, id]);
  return useSyncExternalStore(subscribe, get, get);
}

/** Whether the list is in selection mode. Re-renders only when the mode flips. */
export function useSelecting(selection: SelectionStore | undefined): boolean {
  const subscribe = useCallback((cb: () => void) => (selection ? selection.subscribeMode(cb) : unsubscribed), [selection]);
  const get = useCallback(() => (selection ? selection.active : false), [selection]);
  return useSyncExternalStore(subscribe, get, get);
}

/** The selected ids. Re-renders on every selection change (for the bars, not for rows). */
export function useSelectedIds(selection: SelectionStore): readonly ID[] {
  return useSyncExternalStore(selection.subscribeAll, selection.list, selection.list);
}

function unsubscribed(): void {
  /* nothing to unsubscribe from */
}
