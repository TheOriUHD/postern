import { useSyncExternalStore } from "react";

/**
 * Whether the App Lock screen (or its privacy cover) is hiding the app right now.
 * Other overlays — snackbars, the notification question — stay out of the way
 * while it is up, so nothing about the user's mail shows on top of the lock.
 */
let covered = false;
const listeners = new Set<() => void>();

export function setAppCovered(next: boolean): void {
  if (covered === next) return;
  covered = next;
  for (const l of [...listeners]) l();
}

export function isAppCovered(): boolean {
  return covered;
}

const subscribe = (cb: () => void) => {
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
};
const get = () => covered;

export function useAppCovered(): boolean {
  return useSyncExternalStore(subscribe, get, get);
}

// A system prompt the app itself opens (Face ID, the notification permission question) makes
// the app "inactive" for a moment. That is not the user leaving, so the privacy cover stays away.
let prompting = 0;

/** Runs `fn` (which shows a system prompt) without the App Lock privacy cover flashing behind it. */
export async function withSystemPrompt<T>(fn: () => Promise<T>): Promise<T> {
  prompting += 1;
  try {
    return await fn();
  } finally {
    // The app becomes "active" again a moment after the prompt closes.
    setTimeout(() => {
      prompting -= 1;
    }, 600);
  }
}

export function isSystemPromptOpen(): boolean {
  return prompting > 0;
}

// App Lock that turns on while the app is open locks at once (it was turned on elsewhere, or the
// setting only just arrived) — except when the user turned it on here a moment ago with Face ID.
let enabledHereAt = 0;

/** Settings turned App Lock on after the user proved who they are: don't lock for that change. */
export function noteAppLockEnabledHere(): void {
  enabledHereAt = Date.now();
}

/** True (once) when App Lock was just turned on in this app's Settings. */
export function consumeAppLockEnabledHere(): boolean {
  const recent = Date.now() - enabledHereAt < 10_000;
  enabledHereAt = 0;
  return recent;
}
