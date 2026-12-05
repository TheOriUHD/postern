import type { ID, MailNotification } from "@postern/protocol";
import { ApiError, type ApiClient } from "./api";
import { sleep } from "./util/id";

/** Message-ID header in the form marks and lookups use: trimmed, lowercase, without angle brackets. */
export function normalizeMessageIdHeader(header: string): string {
  return header.trim().replace(/^<+/, "").replace(/>+$/, "").trim().toLowerCase();
}

export interface ResolveThreadOptions {
  signal?: AbortSignal;
  /**
   * Keep retrying for up to this long (ms) while the lookup says `not_found` or cannot be
   * reached at all. In direct mode a notification can arrive from the Hub before this device's
   * engine has synced the message, and an app opened from a notification may ask before its
   * engine answers again. Default 0 (one try).
   */
  waitMs?: number;
  /** Delay between retries (default 500 ms). */
  intervalMs?: number;
}

/**
 * The thread a notification should open on this device.
 *
 * Thread IDs are local to each mail engine in direct mode, so a notification that carries the
 * Message-ID header is resolved with `GET /threads/lookup?messageIdHeader=` first. The
 * notification's own `threadId` is the fallback: Hub mode (the web app), a message this device
 * hasn't synced yet, or a server without the lookup route.
 */
export async function resolveNotificationThread(
  api: ApiClient,
  n: Pick<MailNotification, "threadId" | "messageIdHeader">,
  opts: ResolveThreadOptions = {},
): Promise<ID | undefined> {
  if (!n.messageIdHeader) return n.threadId;
  const deadline = Date.now() + Math.max(0, opts.waitMs ?? 0);
  for (;;) {
    try {
      const r = await api.threads.lookup(n.messageIdHeader, opts.signal);
      if (r?.threadId) return r.threadId;
      return n.threadId;
    } catch (err) {
      if (opts.signal?.aborted) return undefined;
      const waitable = err instanceof ApiError && (err.code === "not_found" || err.isNetwork || (err.status >= 500 && err.status !== 501));
      const retry = waitable && Date.now() < deadline;
      if (!retry) return n.threadId;
    }
    await sleep(opts.intervalMs ?? 500, opts.signal).catch(() => undefined);
    if (opts.signal?.aborted) return undefined;
  }
}
