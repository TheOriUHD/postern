import { displayName } from "@postern/core";
import type { Message, MessageBody, OutboxItem } from "@postern/protocol";
import { MailCheck, SmilePlus } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { useMC } from "../../app/session";
import { cx, IconButton, Popover, Tip } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { formatCount, N_, t, plural } from "../../lib/i18n";
import { dropUndo, pushUndo } from "../../lib/undo";

/** Reactions (capability "reactions") and read-receipt answers (capability "readReceipts") on a message. */

export const REACTIONS = ["👍", "❤️", "😂", "😮", "😢", "🎉"] as const;

const HINT_KEY = "mc-reaction-hint";

function hintSeen(): boolean {
  try {
    return localStorage.getItem(HINT_KEY) === "1";
  } catch {
    return true;
  }
}

function markHintSeen(): void {
  try {
    localStorage.setItem(HINT_KEY, "1");
  } catch {
    /* private mode */
  }
}

/** The "React" button with its small palette. Sends through the outbox, with the usual undo. */
export function ReactButton({ m, gmail }: { m: Message; gmail: boolean }) {
  const mc = useMC();
  const [open, setOpen] = useState(false);
  // The first time outside Gmail: say what the others will see.
  const showHint = open && !gmail && !hintSeen();
  const react = async (emoji: string) => {
    setOpen(false);
    if (!gmail) markHintSeen();
    const toastId = `react:${m.id}:${emoji}`;
    let item: OutboxItem;
    try {
      item = await mc.api.messages.react(m.id, emoji);
      mc.store.upsert("outbox", item);
    } catch (e) {
      toast.error(t("Couldn't react. {reason}", { reason: errorText(e) }), { id: toastId });
      return;
    }
    if (item.status === "sent" || !item.isUndoWindow) {
      toast(t("Reacted with {emoji}", { emoji }), { id: toastId });
      return;
    }
    const undo = async () => {
      dropUndo(toastId);
      toast.dismiss(toastId);
      try {
        await mc.api.outbox.cancel(item.id);
        toast(t("Reaction taken back"), { id: `${toastId}:back` });
      } catch (e) {
        toast.error(t("Too late to undo: the reaction has already gone out."), { id: `${toastId}:back`, description: errorText(e) });
      }
    };
    const ms = Math.max(1000, Date.parse(item.sendAt) - Date.now());
    toast(t("Reacted with {emoji}", { emoji }), { id: toastId, duration: ms, action: { label: t("Undo"), onClick: () => void undo() } });
    pushUndo({ id: toastId, label: N_("Reaction"), undo });
    setTimeout(() => dropUndo(toastId), ms);
  };
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      align="end"
      trigger={
        <IconButton size="sm" label={t("React")}>
          <SmilePlus />
        </IconButton>
      }
    >
      <div className="reaction-palette" role="group" aria-label={t("React")}>
        {REACTIONS.map((e) => (
          <button key={e} type="button" aria-label={t("React with {emoji}", { emoji: e })} onClick={() => void react(e)}>
            {e}
          </button>
        ))}
      </div>
      {showHint && <p className="reaction-hint">{t("Gmail shows this as a reaction; other apps show a short email.")}</p>}
    </Popover>
  );
}

/** "👍 2" chips under a message, with who reacted. */
export function ReactionChips({ m, me }: { m: Message; me: string[] }) {
  if (!m.reactions?.length) return null;
  return (
    <div className="reaction-chips">
      {m.reactions.map((r) => {
        const names = r.from.map((a) => displayName(a, { me, meLabel: t("you") }));
        const others = r.count - r.from.length;
        const who = others > 0 ? (names.length ? t("{names} and {n} more", { names: names.join(", "), n: formatCount(others) }) : plural(r.count, N_("{n} person"), N_("{n} people"))) : names.join(", ");
        const label = t("{emoji} from {who}", { emoji: r.emoji, who });
        return (
          <Tip key={r.emoji} label={label}>
            <span className={cx("reaction-chip", r.mine && "is-mine")} tabIndex={0} role="img" aria-label={label}>
              <span aria-hidden>{r.emoji}</span>
              {r.count > 1 && <span className="tabular">{formatCount(r.count)}</span>}
            </span>
          </Tip>
        );
      })}
    </div>
  );
}

/** Answered in this session: the banner stays away even while an older copy of the body is shown. */
const answered = new Map<string, "sent" | "declined">();

/** "{sender} asked for a read receipt." — never sent by itself. */
export function ReadReceiptBanner({ m, body }: { m: Message; body: MessageBody | undefined }) {
  const mc = useMC();
  const [busy, setBusy] = useState(false);
  const [, setDone] = useState(0);
  if (body?.readReceipt?.state !== "pending" || answered.has(m.id)) return null;
  const sender = m.from.name || m.from.email;
  const answer = async (send: boolean) => {
    setBusy(true);
    try {
      const r = await mc.api.messages.readReceipt(m.id, send);
      answered.set(m.id, r.state);
      setDone((n) => n + 1);
      if (r.state === "sent") toast(t("Read receipt sent to {sender}.", { sender }));
    } catch (e) {
      toast.error(t("Couldn't answer the read receipt. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="banner read-receipt" role="status">
      <MailCheck aria-hidden />
      <div className="banner-body">
        <span>{t("{sender} asked for a read receipt.", { sender })}</span>
        <div className="banner-actions">
          <button type="button" className="btn btn-sm" disabled={busy} onClick={() => void answer(true)}>
            {t("Send receipt")}
          </button>
          <button type="button" className="btn btn-sm btn-ghost" disabled={busy} onClick={() => void answer(false)}>
            {t("Don't send")}
          </button>
        </div>
      </div>
    </div>
  );
}
