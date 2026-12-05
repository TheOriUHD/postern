import { displayName, formatFutureDate, matchesQuery, overlayFor, userMessage, type CommandHandle, type CommandInput, type EntityStore, type MailClient } from "@postern/core";
import type { Address, Command, ID, SwipeAction, ThreadListQuery, ThreadSummary } from "@postern/protocol";
import { useRouter } from "expo-router";
import { useMemo } from "react";

import type { IconName } from "@/components/Icon";
import { useSnackbar } from "@/components/Snackbar";
import type { SwipeSpec } from "@/components/SwipeableRow";
import { FOLLOW_UP, MOVE_TO_TRASH, STAR, TRASH, UNSTAR } from "@/lib/copy";
import { dateLocale } from "@/lib/dates";
import { haptic } from "@/lib/haptics";
import { confirmDestructive } from "@/lib/sheet";
import type { Palette } from "@/theme/colors";

import { useClient } from "./ClientProvider";

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const conversations = (n: number) => plural(n, "conversation");

/** How an action was started; decides which feedback is redundant. */
export interface ActionOptions {
  /** A swipe already ticked when it passed its threshold: no second haptic. */
  fromSwipe?: boolean;
  /** The row leaves the list it is shown in, so an Undo is worth offering even for a toggle. */
  leaves?: boolean;
}

type Feel = "toggle" | "organize" | "destructive" | "none";

/**
 * Thread commands with optimistic updates (core's Outbox), one haptic per action
 * class and an Undo snackbar where something moved out of sight.
 *
 * Feedback rules, the same on every screen:
 * - Toggles whose result is visible where the user is looking (read, star, pin,
 *   mute, a tag) tick and show no snackbar — unless the row leaves the list or
 *   several conversations were changed at once.
 * - Organizing (archive, move, snooze, follow-up) gives a light tap and an Undo.
 * - Destructive actions (Trash, spam, delete, block) give a firmer tap.
 */
export function useThreadActions() {
  const client = useClient();
  const snack = useSnackbar();
  const router = useRouter();

  return useMemo(() => {
    const feel = (kind: Feel, opts?: ActionOptions) => {
      if (opts?.fromSwipe || kind === "none") return;
      if (kind === "toggle") haptic.selection();
      else if (kind === "organize") haptic.light();
      else haptic.medium();
    };
    const report = (message: string, handle: CommandHandle, undoable = true) => {
      snack.show({
        message,
        actionLabel: undoable && handle.canUndo ? "Undo" : undefined,
        onAction: undoable && handle.canUndo ? () => void handle.undo() : undefined,
      });
    };
    /** A toggle: quiet unless it took the row away or touched several conversations. */
    const toggled = (message: string, handle: CommandHandle, count: number, opts?: ActionOptions) => {
      if (opts?.leaves || count > 1) report(message, handle);
    };
    const c = client.commands;
    const threads = (ids: readonly ID[]) => ids.map((id) => client.store.get("thread", id)).filter((t): t is ThreadSummary => !!t);
    const when = (date: Date | string) => formatFutureDate(date, { timeFormat: client.store.getSingleton("settings").timeFormat, locale: dateLocale() });

    const api = {
      archive(ids: ID[], opts?: ActionOptions) {
        if (!ids.length) return;
        feel("organize", opts);
        report(ids.length === 1 ? "Archived" : `Archived ${conversations(ids.length)}`, c.archive(ids));
      },
      trash(ids: ID[], opts?: ActionOptions) {
        if (!ids.length) return;
        feel("destructive", opts);
        report(ids.length === 1 ? `Moved to ${TRASH}` : `Moved ${conversations(ids.length)} to ${TRASH}`, c.trash(ids));
      },
      moveToInbox(ids: ID[], opts?: ActionOptions) {
        if (!ids.length) return;
        feel("organize", opts);
        report(ids.length === 1 ? "Moved to Inbox" : `Moved ${conversations(ids.length)} to Inbox`, c.moveToInbox(ids));
      },
      spam(ids: ID[], spam = true) {
        if (!ids.length) return;
        feel(spam ? "destructive" : "organize");
        const many = ids.length > 1;
        report(spam ? (many ? `Moved ${conversations(ids.length)} to Spam` : "Moved to Spam") : many ? `Moved ${conversations(ids.length)} out of Spam` : "Moved out of Spam", c.spam(ids, spam));
      },
      /** Asks first (it cannot be undone). `onDeleted` runs once the user confirmed. */
      deleteForever(ids: ID[], onDeleted?: () => void) {
        if (!ids.length) return;
        confirmDestructive({
          title: ids.length === 1 ? "Delete this conversation forever?" : `Delete ${conversations(ids.length)} forever?`,
          message: "This can't be undone. The messages are deleted from your mail provider too.",
          confirmLabel: "Delete forever",
          onConfirm: () => {
            feel("destructive");
            report(ids.length === 1 ? "Deleted forever" : `Deleted ${conversations(ids.length)} forever`, c.deleteForever(ids), false);
            onDeleted?.();
          },
        });
      },
      markRead(ids: ID[], read: boolean, opts?: ActionOptions) {
        if (!ids.length) return;
        feel("toggle", opts);
        const h = c.markRead(ids, read);
        toggled(read ? `Marked ${conversations(ids.length)} as read` : `Marked ${conversations(ids.length)} as unread`, h, ids.length, opts);
      },
      toggleRead(ids: ID[]) {
        api.markRead(ids, anyUnread(threads(ids)));
      },
      flag(ids: ID[], flagged: boolean, opts?: ActionOptions) {
        if (!ids.length) return;
        feel("toggle", opts);
        const h = c.flag(ids, flagged);
        const what = ids.length === 1 ? "" : ` ${conversations(ids.length)}`;
        toggled(flagged ? `Starred${what}` : `Unstarred${what}`, h, ids.length, opts);
      },
      toggleFlag(ids: ID[]) {
        api.flag(ids, anyUnstarred(threads(ids)));
      },
      pin(ids: ID[], pinned: boolean) {
        if (!ids.length) return;
        feel("toggle");
        toggled(pinned ? "Pinned" : "Unpinned", c.pin(ids, pinned), ids.length);
      },
      mute(ids: ID[], muted: boolean) {
        if (!ids.length) return;
        feel("toggle");
        // Muting changes what happens to future mail, which nothing on screen shows: say it once.
        const h = c.mute(ids, muted);
        if (muted) report("Muted. New replies will skip your inbox.", h);
      },
      snooze(ids: ID[], until: Date) {
        if (!ids.length) return;
        feel("organize");
        report(ids.length === 1 ? `Snoozed until ${when(until)}` : `Snoozed ${conversations(ids.length)} until ${when(until)}`, c.snooze(ids, until));
      },
      unsnooze(ids: ID[]) {
        if (!ids.length) return;
        feel("organize");
        report("Back in your inbox", c.snooze(ids, null));
      },
      followUp(ids: ID[], at: Date | null) {
        if (!ids.length) return;
        feel("organize");
        report(at ? `${FOLLOW_UP} set for ${when(at)}` : `${FOLLOW_UP} removed`, c.followUp(ids, at));
      },
      move(ids: ID[], folderId: ID, folderName: string) {
        if (!ids.length) return;
        feel("organize");
        report(ids.length === 1 ? `Moved to ${folderName}` : `Moved ${conversations(ids.length)} to ${folderName}`, c.move(ids, folderId));
      },
      tag(ids: ID[], tagId: ID, add: boolean, tagName: string) {
        if (!ids.length) return;
        feel("toggle");
        // The Tags sheet shows the check mark; a bar is only worth it for several conversations.
        toggled(add ? `Tagged ${conversations(ids.length)} “${tagName}”` : `Removed “${tagName}” from ${conversations(ids.length)}`, c.tag(ids, tagId, add), ids.length);
      },
      /** Folders: mark everything in them as read (no Undo: it can touch thousands of messages). */
      markFoldersRead(folderIds: ID[], title: string) {
        if (!folderIds.length) return;
        feel("organize");
        for (const id of folderIds) c.markFolderRead(id);
        snack.show({ message: `Marked everything in ${title} as read` });
      },
      /** Says what is happening, then what came of it (the request to the sender can fail). */
      unsubscribe(threadId: ID, sender: Address) {
        feel("organize");
        const name = displayName(sender);
        snack.show({ id: `unsub:${threadId}`, message: "Unsubscribing…", duration: 20_000, persistent: false });
        void c.unsubscribe(threadId).done.then((r) => {
          if (r.ok) snack.show({ id: `unsub:${threadId}`, message: `Unsubscribed from ${name}` });
          else {
            haptic.error();
            snack.show({ id: `unsub:${threadId}`, message: userMessage(r.error?.message, `Couldn't unsubscribe from ${name}. Try again later.`), tone: "error" });
          }
        });
      },
      screen(email: string, decision: "allow" | "block") {
        feel(decision === "block" ? "destructive" : "organize");
        report(decision === "allow" ? `Mail from ${email} now reaches your inbox` : `Mail from ${email} now goes to Spam`, c.screen(email, decision));
      },
      vip(sender: Address, vip: boolean) {
        feel("toggle");
        report(vip ? `${displayName(sender)} is a VIP now` : `${displayName(sender)} is no longer a VIP`, c.vip(sender.email, vip));
      },
      /** Blocking asks first; unblocking does not. */
      block(sender: Address, blocked: boolean, onDone?: () => void) {
        const run = () => {
          feel(blocked ? "destructive" : "organize");
          report(blocked ? `Blocked ${sender.email}` : `Unblocked ${sender.email}`, c.block(sender.email, blocked));
          onDone?.();
        };
        if (!blocked) return run();
        confirmDestructive({
          title: `Block ${sender.email}?`,
          message: "New mail from this address will go straight to Spam. You can unblock it from any of its conversations.",
          confirmLabel: "Block sender",
          onConfirm: run,
        });
      },
      /** Always show remote images from this sender (their open messages reload by themselves). */
      allowImages(sender: Address) {
        feel("organize");
        report(`Images from ${displayName(sender)} will load from now on`, c.allowImages(sender.email, true));
      },
      /** `leave`: the conversation behind the sheet closes too (it is the open one). */
      openSnooze(ids: ID[], mode: "snooze" | "followup" = "snooze", leave?: boolean) {
        if (!ids.length) return;
        router.push({ pathname: "/snooze", params: { ids: ids.join(","), mode, ...(leave ? { leave: "1" } : {}) } });
      },
      openMove(ids: ID[], from?: "thread") {
        if (!ids.length) return;
        router.push({ pathname: "/move", params: from ? { ids: ids.join(","), from } : { ids: ids.join(",") } });
      },
      openTags(ids: ID[]) {
        if (!ids.length) return;
        router.push({ pathname: "/tags", params: { ids: ids.join(",") } });
      },
      /** Runs a swipe action for one thread. */
      swipe(spec: SwipeSpec, thread: ThreadSummary) {
        const opts: ActionOptions = { fromSwipe: true, leaves: spec.removes };
        switch (spec.action) {
          case "archive":
            return api.archive([thread.id], opts);
          case "inbox":
            return api.moveToInbox([thread.id], opts);
          case "trash":
            return api.trash([thread.id], opts);
          case "read":
            return api.markRead([thread.id], thread.unreadCount > 0, opts);
          case "flag":
            return api.flag([thread.id], !thread.flagged, opts);
          case "snooze":
            return api.openSnooze([thread.id]);
        }
      },
    };
    return api;
  }, [client, snack, router]);
}

export type ThreadActions = ReturnType<typeof useThreadActions>;

export function anyUnread(threads: readonly ThreadSummary[]): boolean {
  return threads.some((t) => t.unreadCount > 0);
}

export function anyUnstarred(threads: readonly ThreadSummary[]): boolean {
  return threads.some((t) => !t.flagged);
}

/** Whether mail from this address is blocked (the sender / contact entity carries the decision). */
export function isBlocked(store: EntityStore, email: string): boolean {
  const e = email.toLowerCase();
  for (const s of store.values("sender")) if (s.email.toLowerCase() === e) return s.blocked;
  for (const c of store.values("contact")) if (c.emails.some((x) => x.toLowerCase() === e)) return c.blocked;
  return false;
}

/**
 * Would this command take the thread out of the list `query` shows? Uses the
 * same optimistic change and the same membership rule the list itself applies,
 * so a swipe animates the way the list will behave: a row that stays (Archive in
 * All mail, Sent, Starred, a tag, a folder, search results) springs back instead
 * of sliding away and leaving a blank coloured row.
 */
export function leavesView(client: MailClient, thread: ThreadSummary, command: CommandInput, query: ThreadListQuery): boolean {
  const overlay = overlayFor({ ...command, id: "preview" } as Command, client.store);
  const after = overlay?.thread ? overlay.thread(thread) : thread;
  if (!after) return true;
  const ctx = { folders: client.store.all("folder"), spaces: client.store.all("space"), now: Date.now() };
  // Only "it was in and now it is out" counts; "can't tell" (search) means the row stays.
  return matchesQuery(after, query, ctx) === false && matchesQuery(thread, query, ctx) !== false;
}

type SwipeKind = SwipeSpec["action"];

const SWIPE_META: Record<SwipeKind, { icon: IconName; color: keyof Palette }> = {
  archive: { icon: "archive", color: "swipeArchive" },
  inbox: { icon: "inbox", color: "swipeArchive" },
  trash: { icon: "trash", color: "swipeTrash" },
  read: { icon: "markRead", color: "swipeRead" },
  flag: { icon: "starFill", color: "swipeFlag" },
  snooze: { icon: "snoozed", color: "swipeSnooze" },
};

/**
 * The swipe for a setting, adjusted to the thread's state and to the list it is
 * shown in. `undefined` when the action makes no sense there (Trash in Trash).
 */
export function swipeSpec(action: SwipeAction, thread: ThreadSummary, palette: Palette, query: ThreadListQuery, client: MailClient): SwipeSpec | undefined {
  if (action === "none") return undefined;
  const view = query.view;
  let kind: SwipeKind = action;
  let label: string;
  let icon: IconName | undefined;
  let removes = false;
  const id = [thread.id];
  switch (action) {
    case "archive":
      // Outside the inbox there is nothing to archive: the same swipe brings it back.
      if (thread.inInbox && view !== "trash" && view !== "spam") {
        label = "Archive";
        removes = leavesView(client, thread, { type: "thread.archive", threadIds: id }, query);
      } else {
        kind = "inbox";
        label = "Inbox";
        removes = leavesView(client, thread, { type: "thread.moveToInbox", threadIds: id }, query);
      }
      break;
    case "trash":
      if (view === "trash") return undefined;
      label = TRASH;
      removes = leavesView(client, thread, { type: "thread.trash", threadIds: id }, query);
      break;
    case "read":
      label = thread.unreadCount > 0 ? "Read" : "Unread";
      icon = thread.unreadCount > 0 ? "markRead" : "markUnread";
      break;
    case "flag":
      label = thread.flagged ? UNSTAR : STAR;
      icon = thread.flagged ? "starred" : "starFill";
      removes = leavesView(client, thread, { type: "thread.flag", threadIds: id, flagged: !thread.flagged }, query);
      break;
    case "snooze":
      label = "Snooze";
      break;
  }
  const meta = SWIPE_META[kind];
  return { action: kind, label, icon: icon ?? meta.icon, removes, color: palette[meta.color] as string };
}

/** The long name of a swipe, for VoiceOver's actions menu. */
export function swipeActionName(spec: SwipeSpec): string {
  switch (spec.action) {
    case "archive":
      return "Archive";
    case "inbox":
      return "Move to Inbox";
    case "trash":
      return MOVE_TO_TRASH;
    case "read":
      return spec.label === "Read" ? "Mark as read" : "Mark as unread";
    case "flag":
      return spec.label;
    case "snooze":
      return "Snooze";
  }
}
