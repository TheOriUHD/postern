import type { ID } from "@postern/protocol";

export const NO_MAILBOXES: readonly ID[] = [];

/**
 * The chips' selection after a tap on `id`. A second tap takes a mailbox out again;
 * picking every mailbox is the same as picking none. Without mailbox sets on the
 * server one mailbox replaces the other.
 */
export function toggleMailbox(now: readonly ID[], id: ID, total: number, sets: boolean): readonly ID[] {
  if (now.includes(id)) {
    const rest = now.filter((m) => m !== id);
    return rest.length ? rest : NO_MAILBOXES;
  }
  if (!sets) return [id];
  const next = [...now, id];
  return next.length >= total ? NO_MAILBOXES : next;
}
