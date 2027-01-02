import { matchesQuery, type CommandHandle, canRestore } from "@postern/core";
import type { FlagColor, FolderRole, ID, ISODate, ThreadSummary } from "@postern/protocol";
import { useMemo, useRef } from "react";
import { toast } from "sonner";
import { useCollection, useHasCapability, useSettings } from "../../app/hooks";
import { useMC } from "../../app/session";
import { clearSelection, ui, useMailRoute } from "../../app/ui";
import { FLAG_COLOR_NAMES } from "../../lib/colorNames";
import { errorText } from "../../lib/errors";
import { N_, plural, t } from "../../lib/i18n";
import { dropUndo, pushUndo } from "../../lib/undo";
import { refocusMail } from "./focus";
import { unsubscribeOutcome } from "../settings/subscriptionModel";
import { rememberMoveTarget } from "./folderModel";
import { afterRemoval, markAllReadPlan } from "./listModel";
import { openRow, openRowKey, rowSummary, splitRows } from "./rows";

/**
 * One toast for the whole run of quick actions: archiving five conversations in a row shows the
 * last "Archived · Undo", not a pile of five. Z / ⌘Z still undoes them one after another.
 */
const ACTION_TOAST = "mail-action";
/** "Mark all as read" can touch thousands of messages: the Undo stays longer, and goes out in pieces. */
const MARK_ALL_UNDO_MS = 15_000;
const UNDO_CHUNK = 500;
const UNDO_MS = 6000;

const count = (ids: ID[], one: string, many: string) => (ids.length === 1 ? t(one) : plural(ids.length, one, many));
const msgCount = count;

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
      // In message lists the rows are messages: the open one is the cursor's row of the open conversation.
      const open = openRowKey(mc.store, route.threadId);
      if (!open || !ids.includes(open)) {
        refocusMail();
        return null;
      }
      const target = afterRemoval(ui.get().listIds, open, ids, afterRef.current);
      if (target) openRow(mc.store, route, target, true);
      else route.closeThread();
      refocusMail();
      return open;
    };

    /** Undo brings the conversation back and, if the action moved on from it, opens it again. */
    const reopen = (left: ID | null) => () => {
      if (!left) return;
      const route = routeRef.current;
      if (!route.inMail || openRowKey(mc.store, route.threadId) === left) return;
      openRow(mc.store, route, left, !!route.threadId);
    };

    /**
     * Message rows changed by an action, at once (message lists are read again from the Hub
     * after every change; until then the row shows the change, or leaves when it no longer
     * belongs in the list).
     */
    const patchRows = (messageIds: ID[], fn: (t: ThreadSummary) => ThreadSummary) => {
      const query = routeRef.current.query;
      const ctx = { folders: mc.store.all("folder"), spaces: mc.store.all("space"), now: Date.now() };
      mc.store.transaction(() => {
        for (const id of messageIds) {
          const row = mc.store.get("messageRow", id);
          if (!row) continue;
          const next = fn(row);
          if (matchesQuery(next, query, ctx) === false) mc.store.remove("messageRow", id);
          else mc.store.upsert("messageRow", next);
        }
      });
    };
    const folderOf = (t: ThreadSummary, role: FolderRole): ID[] => {
      const out: ID[] = [];
      for (const f of mc.store.values("folder")) if (f.role === role && t.mailboxIds.includes(f.mailboxId)) out.push(f.id);
      return out;
    };
    const roleOf = (id: ID) => mc.store.get("folder", id)?.role;
    const moveRow = (role: FolderRole) => (t: ThreadSummary): ThreadSummary => {
      if (role === "archive") return { ...t, inInbox: false, folderIds: [...t.folderIds.filter((f) => roleOf(f) !== "inbox"), ...folderOf(t, "archive")] };
      if (role === "inbox") return { ...t, inInbox: true, folderIds: [...t.folderIds.filter((f) => !["trash", "spam", "archive"].includes(roleOf(f) ?? "")), ...folderOf(t, "inbox")] };
      return { ...t, inInbox: false, folderIds: folderOf(t, role) };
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

    /** The rows `leave` looks for: the given row keys, plus the conversations they stand for. */
    const rowsOf = (raw: ID[], threadIds: ID[]): ID[] => {
      const out = new Set<ID>(raw);
      for (const id of threadIds) out.add(id);
      // Message rows of those conversations that are in the list (snoozing one message's row moves its whole conversation).
      for (const k of ui.get().listIds) {
        const r = mc.store.get("messageRow", k);
        if (r && threadIds.includes(r.id)) out.add(k);
      }
      return [...out];
    };

    /** "trash" or "spam" when the list on screen is one of them: the command then moves what is there. */
    const fromView = (): string | undefined => {
      const view = routeRef.current.view;
      const role = view.startsWith("folder:") ? roleOf(view.slice(7)) : view;
      return role === "trash" || role === "spam" ? role : undefined;
    };

    return {
      archive: (ids: ID[]) => {
        // Search includes archived and sent mail; the Hub only archives Inbox messages.
        if (routeRef.current.view === "search") ids = ids.filter((id) => rowSummary(mc.store, id)?.inInbox);
        if (!ids.length) return;
        const { messageIds } = splitRows(mc.store, ids);
        if (messageIds.length) {
          const h = mc.commands.archiveMessages(messageIds);
          const left = leave(ids);
          patchRows(messageIds, moveRow("archive"));
          done(msgCount(messageIds, N_("Archived"), N_("Archived {n} messages")), [h], reopen(left));
          return;
        }
        const h = mc.commands.archive(ids);
        done(count(ids, N_("Archived"), N_("Archived {n} conversations")), [h], reopen(leave(ids)));
      },
      moveToInbox: (ids: ID[]) => {
        if (!ids.length) return;
        const { messageIds } = splitRows(mc.store, ids);
        if (messageIds.length) {
          const h = mc.commands.moveMessagesToInbox(messageIds);
          const left = leave(ids);
          patchRows(messageIds, moveRow("inbox"));
          done(msgCount(messageIds, N_("Moved to Inbox"), N_("Moved {n} messages to Inbox")), [h], reopen(left));
          return;
        }
        const h = mc.commands.moveToInbox(ids, fromView());
        done(count(ids, N_("Moved to Inbox"), N_("Moved {n} conversations to Inbox")), [h], reopen(leave(ids)));
      },
      trash: (ids: ID[]) => {
        if (!ids.length) return;
        const { messageIds } = splitRows(mc.store, ids);
        if (messageIds.length) {
          const h = mc.commands.trashMessages(messageIds);
          const left = leave(ids);
          patchRows(messageIds, moveRow("trash"));
          done(msgCount(messageIds, N_("Moved to Trash"), N_("Moved {n} messages to Trash")), [h], reopen(left));
          return;
        }
        const h = mc.commands.trash(ids);
        done(count(ids, N_("Moved to Trash"), N_("Moved {n} conversations to Trash")), [h], reopen(leave(ids)));
      },
      spam: (ids: ID[], spam = true) => {
        if (!ids.length) return;
        const { messageIds } = splitRows(mc.store, ids);
        if (messageIds.length) {
          const h = mc.commands.spamMessages(messageIds, spam);
          const left = leave(ids);
          patchRows(messageIds, moveRow(spam ? "spam" : "inbox"));
          done(spam ? msgCount(messageIds, N_("Reported as spam"), N_("Reported {n} messages as spam")) : msgCount(messageIds, N_("Moved to Inbox"), N_("Moved {n} messages to Inbox")), [h], reopen(left));
          return;
        }
        const h = mc.commands.spam(ids, spam);
        done(spam ? count(ids, N_("Reported as spam"), N_("Reported {n} conversations as spam")) : count(ids, N_("Moved to Inbox"), N_("Moved {n} conversations to Inbox")), [h], reopen(leave(ids)));
      },
      /** Callers ask first (useReportPhishing). Leaves the list like spam; Undo takes it out of Spam again. */
      /** "This is safe": the warning goes, with Undo. */
      markSafe: (ids: ID[]) => {
        const threadIds = splitRows(mc.store, ids).threadIds;
        if (!threadIds.length) return;
        const h = mc.commands.markSafe(threadIds);
        done(t("Marked as safe"), [h]);
      },
      reportPhishing: (ids: ID[]) => {
        if (!ids.length) return;
        const h = mc.commands.reportPhishing(ids);
        done(count(ids, N_("Reported as phishing"), N_("Reported {n} conversations as phishing")), [h], reopen(leave(ids)));
      },
      /** Cannot be undone: callers ask first (see `useConfirm`). */
      deleteForever: (ids: ID[]) => {
        if (!ids.length) return;
        mc.commands.deleteForever(splitRows(mc.store, ids).threadIds);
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
        const { messageIds } = splitRows(mc.store, ids);
        const h = messageIds.length ? mc.commands.markMessagesRead(messageIds, read) : mc.commands.markRead(ids, read);
        if (messageIds.length) patchRows(messageIds, (t) => ({ ...t, unreadCount: read ? 0 : 1 }));
        const route = routeRef.current;
        const openKey = openRowKey(mc.store, route.threadId);
        if (!read && openKey && ids.includes(openKey)) {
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
        const next = flagged ?? !ids.every((id) => rowSummary(mc.store, id)?.flagged);
        const { messageIds } = splitRows(mc.store, ids);
        if (messageIds.length) {
          const h = mc.commands.flagMessages(messageIds, next);
          patchRows(messageIds, (t) => ({ ...t, flagged: next }));
          done(next ? msgCount(messageIds, N_("Flagged"), N_("Flagged {n} messages")) : msgCount(messageIds, N_("Unflagged"), N_("Unflagged {n} messages")), [h]);
          return;
        }
        const h = mc.commands.flag(ids, next);
        done(
          next
            ? count(ids, N_("Added a star"), N_("Added a star to {n} conversations"))
            : count(ids, N_("Removed the star"), N_("Removed the star from {n} conversations")),
          [h],
        );
      },
      /** A flag colour and/or a due date (`dueAt: null` takes it away); flags what isn't flagged yet. */
      flagWith: (ids: ID[], opts: { color?: FlagColor; dueAt?: ISODate | null }, label: string) => {
        const threadIds = splitRows(mc.store, ids).threadIds;
        if (!threadIds.length) return;
        const h = mc.commands.flagWith(threadIds, opts);
        done(label, [h]);
      },
      /** Tint conversations in the list ("threadColor"); null takes the color off. */
      colorWith: (ids: ID[], color: FlagColor | null) => {
        const threadIds = splitRows(mc.store, ids).threadIds;
        if (!threadIds.length) return;
        const h = mc.commands.color(threadIds, color);
        // Message lists (conversations off): their rows are read again from the Hub, show it at once.
        const rows = ui.get().listIds.filter((k) => {
          const r = mc.store.get("messageRow", k);
          return r && threadIds.includes(r.id);
        });
        if (rows.length)
          patchRows(rows, (row) => {
            const { color: _old, ...rest } = row;
            return color === null ? rest : { ...rest, color };
          });
        done(color === null ? t("Color removed") : t("Colored {color}", { color: t(FLAG_COLOR_NAMES[color]!) }), [h]);
      },
      pin: (raw: ID[], pinned?: boolean) => {
        const ids = splitRows(mc.store, raw).threadIds;
        if (!ids.length) return;
        const next = pinned ?? !ids.every((id) => mc.store.get("thread", id)?.pinned);
        const h = mc.commands.pin(ids, next);
        done(next ? t("Pinned to the top of your Inbox") : t("Unpinned"), [h]);
      },
      mute: (raw: ID[], muted?: boolean) => {
        const ids = splitRows(mc.store, raw).threadIds;
        if (!ids.length) return;
        const next = muted ?? !ids.every((id) => mc.store.get("thread", id)?.muted);
        const h = mc.commands.mute(ids, next);
        if (!next) {
          done(t("Unmuted"), [h]);
          return;
        }
        // Muting also takes the conversation out of the Inbox; Undo puts it back there too.
        const archived = mc.commands.archive(ids);
        done(t("Muted. New replies skip your Inbox."), [h, archived], reopen(leave(rowsOf(raw, ids))));
      },
      /** "Notify me about replies": new mail in the conversation notifies whatever the other notification settings say (not while muted). */
      notifyReplies: (ids: ID[], on?: boolean) => {
        if (!ids.length) return;
        const next = on ?? !ids.every((id) => mc.store.get("thread", id)?.notifyReplies);
        const h = mc.commands.notifyReplies(ids, next);
        done(next ? t("You'll be notified about replies") : t("No more notifications for replies"), [h]);
      },
      snooze: (raw: ID[], until: Date, label: string) => {
        const ids = splitRows(mc.store, raw).threadIds;
        if (!ids.length) return;
        const h = mc.commands.snooze(ids, until);
        done(t("Snoozed until {when}", { when: label }), [h], reopen(leave(rowsOf(raw, ids))));
      },
      unsnooze: (raw: ID[]) => {
        const h = mc.commands.snooze(splitRows(mc.store, raw).threadIds, null);
        done(t("Back in your Inbox"), [h]);
      },
      followUp: (raw: ID[], at: Date | null, label?: string) => {
        const ids = splitRows(mc.store, raw).threadIds;
        if (!ids.length) return;
        const h = mc.commands.followUp(ids, at);
        done(at ? t("Follow-up set for {when}. You'll be reminded if nobody replies.", { when: label ?? "" }) : t("Follow-up removed"), [h]);
      },
      move: (ids: ID[], folderId: ID) => {
        if (!ids.length) return;
        const folder = mc.store.get("folder", folderId);
        rememberMoveTarget(folderId);
        const { messageIds } = splitRows(mc.store, ids);
        if (messageIds.length) {
          const h = mc.commands.moveMessages(messageIds, folderId);
          const left = leave(ids);
          patchRows(messageIds, (t) => (folder && t.mailboxIds.includes(folder.mailboxId) ? { ...t, inInbox: folder.role === "inbox", folderIds: [folder.id] } : t));
          done(folder ? t("Moved to {folder}", { folder: folder.name }) : t("Moved"), [h], reopen(left));
          return;
        }
        const across = !!folder && ids.some((id) => !(mc.store.get("thread", id)?.mailboxIds.includes(folder.mailboxId) ?? true));
        const h = mc.commands.move(ids, folderId, fromView());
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
      tag: (raw: ID[], tagId: ID, add?: boolean) => {
        const ids = splitRows(mc.store, raw).threadIds;
        if (!ids.length) return;
        const tag = mc.store.get("tag", tagId);
        const next = add ?? !ids.every((id) => mc.store.get("thread", id)?.tagIds.includes(tagId));
        const h = mc.commands.tag(ids, tagId, next);
        done(next ? t("Tagged {tag}", { tag: tag?.name ?? "" }) : t("Removed the tag {tag}", { tag: tag?.name ?? "" }), [h]);
      },
      /** Empty Trash or Spam (of the mailboxes in the filter, or all). Callers ask first: it can't be undone. */
      emptyView: (view: "trash" | "spam", mailbox?: string) => {
        clearSelection();
        const route = routeRef.current;
        if (route.threadId) route.closeThread();
        const h = mc.commands.emptyView(view, mailbox);
        void h.done.then((res) => {
          if (!res.ok) {
            toast.error(view === "trash" ? t("Couldn't empty the Trash. {reason}", { reason: errorText(res.error?.message) }) : t("Couldn't empty Spam. {reason}", { reason: errorText(res.error?.message) }));
            return;
          }
          const n = (res.data as { count?: number } | undefined)?.count;
          note(typeof n === "number" ? plural(n, "Deleted {n} conversation forever", "Deleted {n} conversations forever") : view === "trash" ? t("Trash emptied") : t("Spam emptied"));
        });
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
        const screened = mc.commands.screen(email, decision);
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
          // Their mail comes back from where it was, not all of it into the Inbox.
          if (canRestore(mc.store)) mc.commands.restore(screened.id);
          else if (ids.length) mc.commands.spam(ids, false);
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
    const handles =
      plan.kind === "folder" ? [mc.commands.markFolderRead(plan.folderId)] : plan.kind === "folders" ? plan.folderIds.map((id) => mc.commands.markFolderRead(id)) : [mc.commands.markViewRead(plan.query)];
    // Undo sets unread exactly what the Hub read: it answers with those messages' ids.
    const undo = async () => {
      await Promise.all(handles.map((h) => h.undo())); // drops a command that wasn't sent yet
      const ids = (await Promise.all(handles.map((h) => h.done))).flatMap((r) => (r.ok ? ((r.data as { messageIds?: string[] } | undefined)?.messageIds ?? []) : []));
      for (let i = 0; i < ids.length; i += UNDO_CHUNK) mc.commands.markMessagesRead(ids.slice(i, i + UNDO_CHUNK), false);
    };
    toast(t("Marked all as read"), { id: ACTION_TOAST, duration: MARK_ALL_UNDO_MS, action: { label: t("Undo"), onClick: () => void undo() } });
  };
}
