/**
 * List rows and the conversations behind them. With conversations on, a row is a conversation
 * and its key is the conversation id. With conversations off (message lists, `unit=message`) a
 * row is one message: its key is the message id and `id` is still the conversation. Selection,
 * the keyboard cursor and `ui.listIds` hold row keys; these helpers turn them back into
 * conversations and messages.
 */
import type { EntityStore } from "@postern/core";
import type { ID, ThreadSummary } from "@postern/protocol";
import { ui } from "../../app/ui";

/** The summary a row shows: a message row, or a conversation. */
export function rowSummary(store: EntityStore, key: ID): ThreadSummary | undefined {
  return store.get("messageRow", key) ?? store.get("thread", key);
}

/** Is this key a message row (conversations off)? */
export function isMessageRow(store: EntityStore, key: ID | null | undefined): boolean {
  return !!key && !!store.get("messageRow", key);
}

/**
 * Can these rows be deleted forever? Only in Trash and Spam, and only as conversations: the hub
 * deletes whole conversations, so message rows (conversations off) don't get it.
 */
export function canDeleteForever(store: EntityStore, view: string, keys: readonly ID[]): boolean {
  return (view === "trash" || view === "spam") && !keys.some((k) => isMessageRow(store, k));
}

/** The conversation a row belongs to. */
export function rowThreadId(store: EntityStore, key: ID): ID {
  return store.get("messageRow", key)?.id ?? key;
}

/** Row keys split into message ids (message rows) and conversation ids (all of them, once each). */
export function splitRows(store: EntityStore, keys: readonly ID[]): { messageIds: ID[]; threadIds: ID[] } {
  const messageIds: ID[] = [];
  const threads = new Set<ID>();
  for (const k of keys) {
    const r = store.get("messageRow", k);
    if (r) {
      messageIds.push(k);
      threads.add(r.id);
    } else threads.add(k);
  }
  return { messageIds, threadIds: [...threads] };
}

/** The row that stands for the open conversation: the cursor's message row when it belongs to it, else the conversation. */
export function openRowKey(store: EntityStore, threadId: ID | null | undefined, focusedId: ID | null = ui.get().focusedId): ID | null {
  if (!threadId) return null;
  if (focusedId && store.get("messageRow", focusedId)?.id === threadId) return focusedId;
  return threadId;
}

/** Open a row: its conversation, with the row's message unfolded in message lists. */
export function openRow(store: EntityStore, route: { openThread: (id: ID, replace?: boolean) => void }, key: ID, replace = false): void {
  const r = store.get("messageRow", key);
  ui.set({ focusedId: key, openMessageId: r?.messageId ?? null });
  route.openThread(r ? r.id : key, replace);
}
