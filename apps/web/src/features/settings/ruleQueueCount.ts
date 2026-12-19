import type { MailClient } from "@postern/core";
import { useCallback, useSyncExternalStore } from "react";
import { useMC } from "../../app/session";
import { isNotImplemented } from "./ruleModel";

// ───────────────────────────── queue count (sidebar and settings nav) ──

const attention = { n: 0, unsupported: false, subs: new Set<() => void>(), timer: null as ReturnType<typeof setInterval> | null, mc: null as MailClient | null };
const notify = () => attention.subs.forEach((f) => f());

/** Set the count after the Queue page changed or loaded something. */
export function setQueueAttention(n: number): void {
  if (attention.n === n) return;
  attention.n = n;
  notify();
}

export async function pollQueueAttention(): Promise<void> {
  const mc = attention.mc;
  // Locked data (zero-access, Hub restarted): the answer would be 423 and reopen the unlock dialog.
  if (!mc || attention.unsupported || mc.sync.locked) return;
  try {
    const r = await mc.api.rules.queue.list({ status: "needs_attention", limit: 1 });
    setQueueAttention(r.attention);
  } catch (e) {
    if (isNotImplemented(e)) {
      attention.unsupported = true;
      setQueueAttention(0);
      if (attention.timer) clearInterval(attention.timer);
      attention.timer = null;
    }
  }
}

/** Messages from rules that wait for the user (out of retries, or the mailbox needs sign-in). */
export function useQueueAttention(): number {
  const mc = useMC();
  const subscribe = useCallback(
    (cb: () => void) => {
      attention.subs.add(cb);
      if (attention.mc !== mc) {
        attention.mc = mc;
        attention.unsupported = false;
      }
      if (!attention.timer && !attention.unsupported) {
        void pollQueueAttention();
        attention.timer = setInterval(() => void pollQueueAttention(), 60_000);
      }
      return () => {
        attention.subs.delete(cb);
        if (!attention.subs.size && attention.timer) {
          clearInterval(attention.timer);
          attention.timer = null;
        }
      };
    },
    [mc],
  );
  return useSyncExternalStore(subscribe, () => attention.n);
}


export const queueAttentionNow = (): number => attention.n;
