import type { ID } from "@postern/protocol";
import type { ReactNode } from "react";
import { toast } from "sonner";
import { useMC } from "../../app/session";
import { useConfirm } from "../../components/confirm";
import { errorText } from "../../lib/errors";
import { plural, t } from "../../lib/i18n";

/** Conversation clean up: messages whose text is quoted later go to Trash, after a look and a yes. */
export function useCleanUp(): [(threadId: ID) => Promise<void>, ReactNode] {
  const mc = useMC();
  const [confirm, dialog] = useConfirm();
  const cleanUp = async (threadId: ID) => {
    let found: ID[];
    try {
      found = (await mc.api.threads.cleanup(threadId, true)).messageIds;
    } catch (e) {
      toast.error(t("Couldn't clean up the conversation. {reason}", { reason: errorText(e) }));
      return;
    }
    if (!found.length) {
      toast(t("Nothing to clean up — every message has text that isn't quoted later."));
      return;
    }
    confirm({
      title: plural(found.length, "Move {n} message to Trash?", "Move {n} messages to Trash?"),
      description: t("Their text is quoted in later messages."),
      confirmLabel: t("Move to Trash"),
      done: plural(found.length, "{n} message moved to Trash.", "{n} messages moved to Trash."),
      run: async () => {
        await mc.api.threads.cleanup(threadId);
        for (const id of found) mc.store.remove("message", id);
        await mc.loadThread(threadId).catch(() => undefined);
      },
    });
  };
  return [cleanUp, dialog];
}
