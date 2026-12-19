import { ApiError, userMessage, type MailClient } from "@postern/core";
import type { Draft, ID } from "@postern/protocol";
import { useSyncExternalStore } from "react";

import { t } from "./i18n";

/**
 * Deleting a draft with Undo: the draft leaves the list at once, the server is
 * told only when the time to undo is over. Kept outside the screen so it also
 * finishes when the user has moved on.
 *
 * If the app is closed during those seconds the draft is simply still there next
 * time: a delete that did not happen, never a draft that is half gone.
 */
const waiting = new Map<ID, { draft: Draft; client: MailClient; timer: ReturnType<typeof setTimeout> }>();
let snapshot: ReadonlySet<ID> = new Set();
const listeners = new Set<() => void>();

function changed(): void {
  snapshot = new Set(waiting.keys());
  for (const l of [...listeners]) l();
}

export const UNDO_DELETE_MS = 5000;

export function trashDraft(client: MailClient, draft: Draft, onFailed: (message: string) => void): void {
  const prev = waiting.get(draft.id);
  if (prev) clearTimeout(prev.timer);
  const timer = setTimeout(() => {
    waiting.delete(draft.id);
    client.api.drafts
      .remove(draft.id)
      .catch((err: unknown) => {
        if (ApiError.is(err, "not_found")) return;
        // Not deleted after all: show it again and say so.
        client.store.upsert("draft", draft);
        onFailed(userMessage(err, t("The draft couldn't be deleted.")));
      })
      .finally(changed);
  }, UNDO_DELETE_MS);
  waiting.set(draft.id, { draft, client, timer });
  client.store.remove("draft", draft.id);
  changed();
}

/** Undo: the draft is back and the server is never told. */
export function restoreDraft(id: ID): boolean {
  const entry = waiting.get(id);
  if (!entry) return false;
  clearTimeout(entry.timer);
  waiting.delete(id);
  entry.client.store.upsert("draft", entry.draft);
  changed();
  return true;
}

function subscribe(cb: () => void): () => void {
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}
const get = () => snapshot;

/** Drafts that are on their way out: hidden even if a sync brings them back meanwhile. */
export function usePendingDraftDeletes(): ReadonlySet<ID> {
  return useSyncExternalStore(subscribe, get, get);
}
