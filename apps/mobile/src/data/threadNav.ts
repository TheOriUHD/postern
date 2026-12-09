import type { MailClient } from "@postern/core";
import type { Command, ID, ThreadListQuery } from "@postern/protocol";

/**
 * Navigation around a conversation: which list it was opened from (to prefetch
 * its neighbours), a guard against opening it twice, and the one rule for what
 * "done with this conversation" means.
 */

interface RouterLike {
  push(href: { pathname: "/thread/[id]"; params: { id: string } }): void;
}

interface ReplacingRouter {
  replace(href: { pathname: "/thread/[id]"; params: { id: string } }): void;
}

/** For a conversation shown beside its list, which is not opened through `openThread`. */
export function rememberOrigin(id: ID, origin: ThreadListQuery): void {
  origins.delete(id);
  origins.set(id, origin);
  if (origins.size > MAX_ORIGINS) origins.delete(origins.keys().next().value!);
}

const origins = new Map<ID, ThreadListQuery>();
const MAX_ORIGINS = 40;
const DEFAULT_ORIGIN: ThreadListQuery = { view: "inbox" };

let lastOpen = { id: "", at: 0 };

/**
 * Open a conversation from a list row. A second tap that arrives while the first
 * push is still on its way (a fast double tap) is ignored, so Back never has to
 * be pressed twice.
 */
export function openThread(router: RouterLike, id: ID, origin?: ThreadListQuery): void {
  const now = Date.now();
  if (now - lastOpen.at < 600) return;
  lastOpen = { id, at: now };
  if (origin) rememberOrigin(id, origin);
  router.push({ pathname: "/thread/[id]", params: { id } });
}

/** Go on from one conversation to another of the same list (Settings → after archive: next / previous). */
export function continueToThread(router: ReplacingRouter, fromId: ID, toId: ID): void {
  rememberOrigin(toId, originOf(fromId));
  router.replace({ pathname: "/thread/[id]", params: { id: toId } });
}

/** The list a conversation was opened from (the unified Inbox when it came from a notification). */
export function originOf(id: ID): ThreadListQuery {
  return origins.get(id) ?? DEFAULT_ORIGIN;
}

/** The rows around a conversation in the list it was opened from, as far as they are loaded. */
export function neighboursOf(client: MailClient, id: ID): { previous?: ID; next?: ID } {
  const ids = client.cache.getState(originOf(id)).ids;
  const at = ids.indexOf(id);
  if (at < 0) return {};
  return { previous: at > 0 ? ids[at - 1] : undefined, next: ids[at + 1] };
}

/**
 * True for the actions that mean "I'm done with this conversation": archive,
 * trash, spam, delete, move, snooze. After any of them the conversation screen
 * goes back to the list — the same for every action and wherever it was started
 * (toolbar, actions sheet, Move sheet, Snooze sheet). Marking, starring, tagging
 * and the like keep the conversation open.
 */
export function finishesThread(command: Command, threadId: ID): boolean {
  switch (command.type) {
    case "thread.archive":
    case "thread.trash":
    case "thread.delete":
    case "thread.move":
      return command.threadIds.includes(threadId);
    case "thread.spam":
      return command.spam && command.threadIds.includes(threadId);
    case "thread.snooze":
      return command.until !== null && command.threadIds.includes(threadId);
    default:
      return false;
  }
}
