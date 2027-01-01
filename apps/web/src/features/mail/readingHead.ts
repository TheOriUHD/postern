import { useSyncExternalStore } from "react";
import { N_ } from "../../lib/i18n";

/** What stays in view while a message scrolls. A choice of this device, not of the account. */
export type ReadingHead = "scroll" | "subject" | "sender";

export const READING_HEADS: ReadonlyArray<{ value: ReadingHead; label: string }> = [
  { value: "scroll", label: N_("Scrolls with the message") },
  { value: "subject", label: N_("Subject stays") },
  { value: "sender", label: N_("Subject and sender stay") },
];

const KEY = "mc-reading-head";
const listeners = new Set<() => void>();
let current: ReadingHead | null = null;

export function readingHead(): ReadingHead {
  if (current) return current;
  try {
    const stored = localStorage.getItem(KEY);
    current = READING_HEADS.find((h) => h.value === stored)?.value ?? "scroll";
  } catch {
    current = "scroll";
  }
  return current;
}

export function setReadingHead(value: ReadingHead): void {
  current = value;
  try {
    localStorage.setItem(KEY, value);
  } catch {
    /* private mode: the choice lasts for this page */
  }
  for (const fn of listeners) fn();
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export const useReadingHead = (): ReadingHead => useSyncExternalStore(subscribe, readingHead, () => "scroll");
