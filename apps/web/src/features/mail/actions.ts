import type { CommandHandle } from "@postern/core";
import type { ID } from "@postern/protocol";
import { useMemo, useRef } from "react";
import { toast } from "sonner";
import { useCollection, useHasCapability, useSettings } from "../../app/hooks";
import { useMC } from "../../app/session";
import { clearSelection, ui, useMailRoute } from "../../app/ui";
import { errorText } from "../../lib/errors";
import { N_, plural, t } from "../../lib/i18n";
import { dropUndo, pushUndo } from "../../lib/undo";
import { refocusMail } from "./focus";
import { unsubscribeOutcome } from "../settings/subscriptionModel";
import { rememberMoveTarget } from "./folderModel";
import { afterRemoval, markAllReadPlan } from "./listModel";

/**
 * One toast for the whole run of quick actions: archiving five conversations in a row shows the
 * last "Archived · Undo", not a pile of five. Z / ⌘Z still undoes them one after another.
 */
const ACTION_TOAST = "mail-action";
const UNDO_MS = 6000;

const count = (ids: ID[], one: string, many: string) => (ids.length === 1 ? t(one) : plural(ids.length, one, many));

/** Thread actions: applied at once, with an Undo offer, and moving on when the open conversation leaves the list. */
export function useThreadActions() {
  const mc = useMC();
  const routeNow = useMailRoute();
  const settingsNow = useSettings();
  // Refs keep the returned object stable across navigations (memoized rows don't re-render).
  const routeRef = useRef(routeNow);
  routeRef.current = routeNow;
  const afterRef = useRef(settingsNow.afterArchive);
  afterRef.current = settingsNow.afterArchive;

  return useMemo(() => {
    /**
     * When the open conversation leaves the view, move to the next / previous one (or back to
     * the list). Returns the conversation that was left, so Undo can come back to it.
     */
    const leave = (ids: ID[]): ID | null => {
      clearSelection();
      const route = routeRef.current;
      const open = route.threadId;
      if (!open || !ids.includes(open)) {
        refocusMail();
        return null;
      }
      const target = afterRemoval(ui.get().listIds, open, ids, afterRef.current);
      if (target) {
        ui.set({ focusedId: target });
        route.openThread(target, true);
      } else route.closeThread();
      refocusMail();
      return open;
    };

    /** Undo brings the conversation back and, if the action moved on from it, opens it again. */
    const reopen = (left: ID | null) => () => {
      if (!left) return;
      const route = routeRef.current;
      if (!route.inMail || route.threadId === left) return;
      ui.set({ focusedId: left });
      route.openThread(left, !!route.threadId);
    };

    /**
     * Say what happened and offer Undo. The toast button and Z / ⌘Z do the same thing: undo every
     * command of the action (last first), then `after`.
     */
    const done = (message: string, handles: CommandHandle[], after?: () => void) => {
      const undoable = handles.filter((h) => h.canUndo);
      let undone = false;
      const undo = async () => {
        // The toast button and Z must not both undo it.
        if (undone) return;
        undone = true;
        for (const h of undoable) dropUndo(h.id);
        toast.dismiss(ACTION_TOAST);
        for (const h of [...undoable].reverse()) await h.undo();
        after?.();
      };
      // The undo stack already knows each command (lib/undo, all in one step because they were
      // queued in the same tick). The first entry gets this wording and undoes the whole action;
      // the others must then do nothing, or Z would undo them twice.
      undoable.forEach((h, i) => pushUndo({ id: h.id, label: message, undo: i === 0 ? undo : () => undefined }));
      toast(message, {
        id: ACTION_TOAST,
        duration: UNDO_MS,
        action: undoable.length ? { label: t("Undo"), onClick: () => void undo() } : undefined,
      });
    };

    const note = (message: string) => toast(message, { id: ACTION_TOAST, duration: 3000 });

    return {
      archive: (ids: ID[]) => {
        if (!ids.length) return;
        const h = mc.commands.archive(ids);
        done(count(ids, N_("Archived"), N_("Archived {n} conversations")), [h], reopen(leave(ids)));
      },
      moveToInbox: (ids: ID[]) => {
        if (!ids.length) return;
        const h = mc.commands.moveToInbox(ids);
        done(count(ids, N_("Moved to Inbox"), N_("Moved {n} conversations to Inbox")), [h], reopen(leave(ids)));
      },
      trash: (ids: ID[]) => {
        if (!ids.length) return;
        const h = mc.commands.trash(ids);
        done(count(ids, N_("Moved to Trash"), N_("Moved {n} conversations to Trash")), [h], reopen(leave(ids)));
      },
      spam: (ids: ID[], spam = true) => {
        if (!ids.length) return;
        const h = mc.commands.spam(ids, spam);
        done(spam ? count(ids, N_("Reported as spam"), N_("Reported {n} conversations as spam")) : count(ids, N_("Moved to Inbox"), N_("Moved {n} conversations to Inbox")), [h], reopen(leave(ids)));
      },
      /** Callers ask first (useReportPhishing). Leaves the list like spam; Undo takes it out of Spam again. */
      reportPhishing: (ids: ID[]) => {
        if (!ids.length) return;
        const h = mc.commands.reportPhishing(ids);
        done(count(ids, N_("Reported as phishing"), N_("Reported {n} conversations as phishing")), [h], reopen(leave(ids)));
      },
      /** Cannot be undone: callers ask first (see `useConfirm`). */
      deleteForever: (ids: ID[]) => {
        if (!ids.length) return;
        mc.commands.deleteForever(ids);
        leave(ids);
        note(count(ids, N_("Deleted forever"), N_("Deleted {n} conversations forever")));
      },
      /** One message of a conversation. When it was the only one, the conversation leaves the list. */
      trashMessage: (messageId: ID, threadId: ID) => {
        const only = (mc.store.threadMessages(threadId)?.length ?? 2) <= 1;
        const h = mc.commands.trashMessages([messageId]);
        done(t("Message moved to Trash"), [h], only ? reopen(leave([threadId])) : undefined);
      },
      markRead: (ids: ID[], read: boolean) => {
        if (!ids.length) return;
        const h = mc.commands.markRead(ids, read);
        const route = routeRef.current;
        if (!read && route.threadId && ids.includes(route.threadId)) {
          // Marked unread while reading it: back to the list, where the change can be seen.
          const left = route.threadId;
          route.closeThread();
          refocusMail();
          done(count(ids, N_("Marked as unread"), N_("Marked {n} as unread")), [h], reopen(left));
        } else if (ids.length > 1) done(read ? plural(ids.length, "Marked {n} as read", "Marked {n} as read") : plural(ids.length, "Marked {n} as unread", "Marked {n} as unread"), [h]);
      },
      /** This message and every later one become unread; the conversation closes like "Mark as unread". */
      markUnreadFrom: (messageIds: ID[], threadId: ID) => {
        if (!messageIds.length) return;
        const h = mc.commands.markMessagesRead(messageIds, false);
        const route = routeRef.current;
        const left = route.threadId === threadId ? threadId : null;
        if (left) {
          route.closeThread();
          refocusMail();
        }
        done(t("Marked as unread"), [h], reopen(left));
      },
      star: (ids: ID[], flagged?: boolean) => {
        if (!ids.length) return;
        const next = flagged ?? !ids.every((id) => mc.store.get("thread", id)?.flagged);
        const h = mc.commands.flag(ids, next);
        done(
          next
            ? count(ids, N_("Added a star"), N_("Added a star to {n} conversations"))
            : count(ids, N_("Removed the star"), N_("Removed the star from {n} conversations")),
          [h],
        );
      },
      pin: (ids: ID[], pinned?: boolean) => {
        if (!ids.length) return;
        const next = pinned ?? !ids.every((id) => mc.store.get("thread", id)?.pinned);
        const h = mc.commands.pin(ids, next);
        done(next ? t("Pinned to the top of your Inbox") : t("Unpinned"), [h]);
      },
      mute: (ids: ID[], muted?: boolean) => {
        if (!ids.length) return;
        const next = muted ?? !ids.every((id) => mc.store.get("thread", id)?.muted);
        const h = mc.commands.mute(ids, next);
        if (!next) {
          done(t("Unmuted"), [h]);
          return;
        }
        // Muting also takes the conversation out of the Inbox; Undo puts it back there too.
        const archived = mc.commands.archive(ids);
        done(t("Muted. New replies skip your Inbox."), [h, archived], reopen(leave(ids)));
      },
      /** "Notify me about replies": new mail in the conversation notifies whatever the other notification settings say (not while muted). */
      notifyReplies: (ids: ID[], on?: boolean) => {
        if (!ids.length) return;
        const next = on ?? !ids.every((id) => mc.store.get("thread", id)?.notifyReplies);
        const h = mc.commands.notifyReplies(ids, next);
        done(next ? t("You'll be notified about replies") : t("No more notifications for replies"), [h]);
      },
      snooze: (ids: ID[], until: Date, label: string) => {
        if (!ids.length) return;
        const h = mc.commands.snooze(ids, until);
        done(t("Snoozed until {when}", { when: label }), [h], reopen(leave(ids)));
      },
      unsnooze: (ids: ID[]) => {
        const h = mc.commands.snooze(ids, null);
        done(t("Back in your Inbox"), [h]);
      },
      followUp: (ids: ID[], at: Date | null, label?: string) => {
        if (!ids.length) return;
        const h = mc.commands.followUp(ids, at);
        done(at ? t("Follow-up set for {when}. You'll be reminded if nobody replies.", { when: label ?? "" }) : t("Follow-up removed"), [h]);
      },
      move: (ids: ID[], folderId: ID) => {
        if (!ids.length) return;
        const folder = mc.store.get("folder", folderId);
        rememberMoveTarget(folderId);
        const across = !!folder && ids.some((id) => !(mc.store.get("thread", id)?.mailboxIds.includes(folder.mailboxId) ?? true));
        const h = mc.commands.move(ids, folderId);
        if (across && folder) {
          // Another mailbox: the Hub copies the mail there and puts the originals in the trash. No undo for that.
          dropUndo(h.id);
          leave(ids);
          const mailbox = mc.store.get("mailbox", folder.mailboxId);
          note(t("Moving to {folder} in {mailbox}. The originals go to the trash.", { folder: folder.name, mailbox: mailbox?.email ?? "" }));
          return;
        }
        done(folder ? t("Moved to {folder}", { folder: folder.name }) : t("Moved"), [h], reopen(leave(ids)));
      },
      tag: (ids: ID[], tagId: ID, add?: boolean) => {
        if (!ids.length) return;
        const tag = mc.store.get("tag", tagId);
        const next = add ?? !ids.every((id) => mc.store.get("thread", id)?.tagIds.includes(tagId));
        const h = mc.commands.tag(ids, tagId, next);
        done(next ? t("Tagged {tag}", { tag: tag?.name ?? "" }) : t("Removed the tag {tag}", { tag: tag?.name ?? "" }), [h]);
      },
      /** Resolves true once the engine did it (or handed over the sender's page to finish on). */
      unsubscribe: async (threadId: ID): Promise<boolean> => {
        const h = mc.commands.unsubscribe(threadId);
        const res = await h.done;
        if (!res.ok) {
          toast.error(t("Couldn't unsubscribe. {reason}", { reason: errorText(res.error?.message) }));
          return false;
        }
        const out = unsubscribeOutcome(res.data);
        if (out.openUrl) window.open(out.openUrl, "_blank", "noopener,noreferrer");
        toast(out.text);
        return true;
      },
      vip: (email: string, vip: boolean) => {
        const h = mc.commands.vip(email, vip);
        done(vip ? t("{email} is now a VIP", { email }) : t("{email} is no longer a VIP", { email }), [h]);
      },
      block: (email: string) => {
        const h = mc.commands.block(email, true);
        done(t("Blocked {email}. Their mail goes to Spam from now on.", { email }), [h]);
      },
      allowImages: (email: string) => {
        const h = mc.commands.allowImages(email, true);
        done(t("Images from {email} will always load", { email }), [h]);
      },
      /** Every address at a domain ("amazon.de" covers bestellbestaetigung@amazon.de, versand@…). */
      allowImagesFromDomain: (domain: string) => {
        const h = mc.commands.allowImages("@" + domain, true);
        done(t("Images from {domain} will always load", { domain }), [h]);
      },
      screen: (email: string, decision: "allow" | "block", ids: ID[]) => {
        mc.commands.screen(email, decision);
        const left = leave(ids);
        if (decision === "allow") {
          note(t("{email} can reach your Inbox", { email }));
          return;
        }
        // Screening out has no inverse command. It blocks the sender and moves their mail to
        // Spam, so undo lets them in, unblocks them and brings these conversations back (as on
        // Mac, iPhone and Windows).
        const undoId = `screen:${email}:${Date.now()}`;
        let undone = false;
        const undo = () => {
          if (undone) return;
          undone = true;
          dropUndo(undoId);
          toast.dismiss(ACTION_TOAST);
          mc.commands.screen(email, "allow");
          mc.commands.block(email, false);
          if (ids.length) mc.commands.spam(ids, false);
          reopen(left)();
        };
        pushUndo({ id: undoId, label: t("Screened out"), undo });
        toast(t("{email} is screened out", { email }), { id: ACTION_TOAST, duration: UNDO_MS, action: { label: t("Undo"), onClick: undo } });
      },
    };
  }, [mc]);
}

export type ThreadActions = ReturnType<typeof useThreadActions>;

/**
 * "Mark all as read" for the list on screen (header button, command palette): every unread
 * conversation of the list, not only the loaded rows. Null where the list doesn't offer it.
 */
export function useMarkAllRead(): (() => void) | null {
  const mc = useMC();
  const route = useMailRoute();
  const folders = useCollection("folder");
  const spaces = useCollection("space");
  const viewCommand = useHasCapability("viewMarkAllRead");
  if (!route.inMail) return null;
  const plan = markAllReadPlan({
    view: route.view,
    split: route.split,
    space: route.spaceId ?? undefined,
    mailbox: route.mailbox,
    viewCommand,
    inboxFolders: [...folders.values()].filter((f) => f.role === "inbox"),
    spaceMailboxIds: route.spaceId ? (spaces.get(route.spaceId)?.mailboxIds ?? null) : null,
  });
  if (!plan) return null;
  return () => {
    if (plan.kind === "folder") mc.commands.markFolderRead(plan.folderId);
    else if (plan.kind === "folders") for (const id of plan.folderIds) mc.commands.markFolderRead(id);
    else mc.commands.markViewRead(plan.query);
    toast(t("Marked all as read"), { id: ACTION_TOAST });
  };
}
