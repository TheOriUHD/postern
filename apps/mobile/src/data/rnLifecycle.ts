import type { Lifecycle } from "@postern/core";
import * as Network from "expo-network";
import { useSyncExternalStore } from "react";
import { AppState, type AppStateStatus } from "react-native";

/**
 * core's Lifecycle for React Native: AppState drives foreground revalidation and
 * the save on leaving the foreground, expo-network drives online/offline
 * (reconnect + outbox retry).
 *
 * The network is watched once for the whole app. Every Postern gets its own
 * Lifecycle object, but they all share this one listener, and a client that is
 * stopped removes its callbacks again.
 */
let online = true;
let watching = false;
const onlineCbs = new Set<() => void>();
const offlineCbs = new Set<() => void>();
const anyCbs = new Set<() => void>();
const beforeForegroundCbs = new Set<() => void>();

function apply(state: Network.NetworkState): void {
  const next = state.isConnected !== false && state.isInternetReachable !== false;
  if (next === online) return;
  online = next;
  for (const cb of [...(next ? onlineCbs : offlineCbs)]) cb();
  for (const cb of [...anyCbs]) cb();
}

function watch(): void {
  if (watching) return;
  watching = true;
  Network.getNetworkStateAsync().then(apply, () => undefined);
  Network.addNetworkStateListener(apply);
}

function add(set: Set<() => void>, cb: () => void): () => void {
  set.add(cb);
  return () => {
    set.delete(cb);
  };
}

/** Whether this device has a network connection at all (not: whether a server answers). */
export function isDeviceOnline(): boolean {
  watch();
  return online;
}

const subscribeOnline = (cb: () => void) => {
  watch();
  return add(anyCbs, cb);
};
const getOnline = () => online;

export function useDeviceOnline(): boolean {
  return useSyncExternalStore(subscribeOnline, getOnline, getOnline);
}

/**
 * Runs when the app returns to the foreground, before any client starts to sync
 * again: the place to notice that the address a client talks to is gone and to
 * park its requests, so the first pull does not fail against a dead address.
 */
export function onBeforeForeground(cb: () => void): () => void {
  return add(beforeForegroundCbs, cb);
}

export function rnLifecycle(): Lifecycle {
  watch();
  return {
    onOnline: (cb) => add(onlineCbs, cb),
    onOffline: (cb) => add(offlineCbs, cb),
    onForeground: (cb) => {
      let last = AppState.currentState as AppStateStatus;
      const sub = AppState.addEventListener("change", (next) => {
        const resumed = next === "active" && last !== "active";
        last = next;
        if (!resumed) return;
        for (const pre of [...beforeForegroundCbs]) pre();
        cb();
      });
      return () => sub.remove();
    },
    onBackground: (cb) => {
      // The first step away from "active" (iOS: "inactive") leaves the most time to save.
      let last = AppState.currentState as AppStateStatus;
      const sub = AppState.addEventListener("change", (next) => {
        const left = next !== "active" && last === "active";
        last = next;
        if (left) cb();
      });
      return () => sub.remove();
    },
    isOnline: () => online,
  };
}
