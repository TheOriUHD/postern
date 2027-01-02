import { AlarmClock, AlarmClockOff, Archive, Bell, BellOff, BellRing, ExternalLink, FolderInput, Forward, Inbox, Mail, MailOpen, Pin, PinOff, Reply, ReplyAll, ShieldAlert, Star, Tag as TagIcon, Trash2, WandSparkles } from "lucide-react";
import { DropdownMenu } from "radix-ui";
import { useCallback, useEffect, useState, type MouseEvent, type ReactNode, type RefObject } from "react";
import type { ID } from "@postern/protocol";
import { useCollection, useHasCapability, useShortcutKeys } from "../../app/hooks";
import { useMC } from "../../app/session";
import { ui, useMailRoute, viewPath } from "../../app/ui";
import { useConfirm } from "../../components/confirm";
import { Keys, MenuItem, MenuSep } from "../../components/ui";
import { plural, t } from "../../lib/i18n";
import { openCompose } from "../compose/store";
import { useThreadActions } from "./actions";
import { useCleanUp } from "./cleanUp";
import { ColorSubmenu } from "./colorMenu";
import { FlagSubmenu } from "./flagMenu";
import { canDeleteForever, rowSummary, rowThreadId } from "./rows";
import { useReportPhishing } from "./safety";

/** Where the menu opened, and for which row. */
export interface RowMenuAt {
  x: number;
  y: number;
  id: ID;
}

/** Links, pictures and selected words keep the browser's own menu. */
export function keepsBrowserMenu(target: Element, selection: Selection | null): boolean {
  if (target.closest("a, img, input, textarea, [contenteditable='true']")) return true;
  return !!selection && !selection.isCollapsed && !!selection.toString().trim() && !!selection.anchorNode && !!target.closest(".row-wrap")?.contains(selection.anchorNode);
}

/** The row of the cursor, else of the open or first selected conversation, and where its menu goes. */
function cursorRow(list: HTMLElement | null): RowMenuAt | null {
  const cursor = ui.get().focusedId;
  const row = (cursor ? list?.querySelector<HTMLElement>(`#${CSS.escape(`row-${cursor}`)}`) : null) ?? list?.querySelector<HTMLElement>("[aria-current=true][id^='row-'], [aria-selected=true][id^='row-']");
  if (!row) return null;
  const rect = row.getBoundingClientRect();
  return { x: rect.left + 24, y: rect.bottom, id: row.id.slice(4) };
}

/**
 * The app's own menu on a right click (or the menu key) in the message list. `onContextMenu`
 * belongs on the list's scroller; rows are found by their ids, so they don't re-render for it.
 */
export function useRowMenu(listRef: RefObject<HTMLElement | null>): { onContextMenu: (e: MouseEvent) => void; menu: ReactNode } {
  const [at, setAt] = useState<RowMenuAt | null>(null);
  const close = useCallback(() => setAt(null), []);
  // Safari and Chrome on a Mac send no contextmenu event for these keys, and J / K move the
  // cursor without moving the focus: so the keys are read from the list, or from the page.
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.defaultPrevented || (e.key !== "ContextMenu" && !(e.shiftKey && e.key === "F10"))) return;
      if (e.target !== document.body && e.target !== listRef.current) return;
      const menuAt = cursorRow(listRef.current);
      if (!menuAt) return;
      e.preventDefault();
      setAt(menuAt);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [listRef]);
  const onContextMenu = (e: MouseEvent) => {
    const target = e.target as Element;
    // A finger held on a row selects it; that is not a right click.
    if ((e.nativeEvent as unknown as { pointerType?: string }).pointerType === "touch") {
      e.preventDefault();
      return;
    }
    if (keepsBrowserMenu(target, window.getSelection())) return;
    const row = target.closest(".row-wrap")?.querySelector<HTMLElement>("[id^='row-']");
    // The menu key on Windows and Linux: the event is the list's own.
    const menuAt = row ? { x: e.clientX, y: e.clientY, id: row.id.slice(4) } : target === e.currentTarget ? cursorRow(listRef.current) : null;
    if (!menuAt) return;
    e.preventDefault();
    setAt(menuAt);
  };
  return { onContextMenu, menu: <RowMenu at={at} onClose={close} listRef={listRef} /> };
}

/**
 * The actions of a conversation as a menu, in the order the Mac app has them. On a row that is
 * part of the selection they act on the selection.
 */
function RowMenu({ at, onClose, listRef }: { at: RowMenuAt | null; onClose: () => void; listRef: RefObject<HTMLElement | null> }) {
  const [confirm, confirmDialog] = useConfirm();
  const [reportPhishing, reportDialog] = useReportPhishing();
  const [cleanUp, cleanUpDialog] = useCleanUp();
  return (
    <>
      <DropdownMenu.Root open={!!at} onOpenChange={(o) => !o && onClose()}>
        <DropdownMenu.Trigger asChild>
          <span aria-hidden tabIndex={-1} style={{ position: "fixed", left: at?.x ?? 0, top: at?.y ?? 0, width: 0, height: 0 }} />
        </DropdownMenu.Trigger>
        <DropdownMenu.Portal>
          <DropdownMenu.Content
            className="menu"
            align="start"
            sideOffset={2}
            collisionPadding={8}
            loop
            onCloseAutoFocus={(e) => {
              e.preventDefault();
              listRef.current?.focus({ preventScroll: true });
            }}
          >
            {at && <RowMenuItems id={at.id} confirm={confirm} reportPhishing={reportPhishing} cleanUp={cleanUp} />}
          </DropdownMenu.Content>
        </DropdownMenu.Portal>
      </DropdownMenu.Root>
      {confirmDialog}
      {reportDialog}
      {cleanUpDialog}
    </>
  );
}

interface ItemsProps {
  id: ID;
  confirm: ReturnType<typeof useConfirm>[0];
  reportPhishing: ReturnType<typeof useReportPhishing>[0];
  cleanUp: (threadId: ID) => Promise<void>;
}

function RowMenuItems({ id, confirm, reportPhishing, cleanUp }: ItemsProps) {
  const mc = useMC();
  const route = useMailRoute();
  const actions = useThreadActions();
  const folders = useCollection("folder");
  const canCleanUp = useHasCapability("threadCleanup");
  const power = useHasCapability("listPower");
  const selection = ui.useStore((s) => s.selection);
  const ids = selection.has(id) ? [...selection] : [id];
  const rows = ids.map((x) => rowSummary(mc.store, x)).filter((x) => !!x);
  const one = ids.length === 1 ? rows[0] : undefined;
  const threadId = rowThreadId(mc.store, id);
  const view = route.view;
  const roles = rows.flatMap((r) => r.folderIds.map((f) => folders.get(f)?.role ?? ""));
  const trashed = view === "trash" || roles.includes("trash");
  const inSpam = view === "spam" || roles.includes("spam");
  const unread = rows.some((r) => r.unreadCount > 0);
  const starred = rows.length > 0 && rows.every((r) => r.flagged);
  const pinned = rows.length > 0 && rows.every((r) => r.pinned);
  const muted = rows.length > 0 && rows.every((r) => r.muted);
  const notifying = rows.length > 0 && rows.every((r) => r.notifyReplies);
  const snoozed = rows.some((r) => r.snoozedUntil && Date.parse(r.snoozedUntil) > Date.now());
  const followUp = rows.some((r) => r.followUpAt);
  // Reply needs the message, so it is offered for the conversation that is open.
  const last = ids.length === 1 && route.threadId === threadId ? mc.store.threadMessages(threadId)?.at(-1) : undefined;
  const reply = (mode: "reply" | "replyAll" | "forward") => last && openCompose({ prefill: { mode, messageId: last.id }, threadId });
  const keys = {
    archive: useShortcutKeys("thread.archive"),
    trash: useShortcutKeys("thread.trash"),
    spam: useShortcutKeys("thread.spam"),
    unread: useShortcutKeys("thread.unread"),
    snooze: useShortcutKeys("thread.snooze"),
    followUp: useShortcutKeys("thread.followUp"),
    move: useShortcutKeys("thread.move"),
    tag: useShortcutKeys("thread.tag"),
    star: useShortcutKeys("thread.star"),
    pin: useShortcutKeys("thread.pin"),
    mute: useShortcutKeys("thread.mute"),
  };
  const right = (k: string | undefined) => (k ? <Keys keys={k} /> : undefined);
  const mailboxIds = [...new Set(rows.flatMap((r) => r.mailboxIds))];
  return (
    <>
      {ids.length === 1 && (
        <>
          <MenuItem icon={<ExternalLink />} onSelect={() => window.open(new URL(viewPath(view, { threadId, q: route.q, mailbox: route.mailbox, split: route.split }), location.href).href, "_blank")}>
            {t("Open in new window")}
          </MenuItem>
          <MenuSep />
        </>
      )}
      {last && (
        <>
          <MenuItem icon={<Reply />} onSelect={() => reply("reply")}>
            {t("Reply")}
          </MenuItem>
          <MenuItem icon={<ReplyAll />} onSelect={() => reply("replyAll")}>
            {t("Reply all")}
          </MenuItem>
          <MenuItem icon={<Forward />} onSelect={() => reply("forward")}>
            {t("Forward")}
          </MenuItem>
          <MenuSep />
        </>
      )}
      {(trashed || inSpam || rows.some((r) => !r.inInbox)) && (
        <MenuItem icon={<Inbox />} onSelect={() => (view === "spam" ? actions.spam(ids, false) : actions.moveToInbox(ids))}>
          {view === "spam" ? t("Not spam") : t("Move to Inbox")}
        </MenuItem>
      )}
      {!["archive", "trash", "spam", "sent"].includes(view) && (view !== "search" || rows.some((r) => r.inInbox)) && (
        <MenuItem icon={<Archive />} right={right(keys.archive)} onSelect={() => actions.archive(ids)}>
          {t("Archive")}
        </MenuItem>
      )}
      {canDeleteForever(mc.store, view, ids) ? (
        <MenuItem
          icon={<Trash2 />}
          danger
          onSelect={() =>
            confirm({
              title: plural(ids.length, "Delete {n} conversation forever?", "Delete {n} conversations forever?"),
              description: t("They are removed from your mail provider too. This can't be undone."),
              confirmLabel: t("Delete forever"),
              run: () => actions.deleteForever(ids),
            })
          }
        >
          {t("Delete forever…")}
        </MenuItem>
      ) : (
        view !== "trash" && (
          <MenuItem icon={<Trash2 />} right={right(keys.trash)} onSelect={() => actions.trash(ids)}>
            {t("Move to Trash")}
          </MenuItem>
        )
      )}
      {view !== "spam" && (
        <>
          <MenuItem icon={<ShieldAlert />} right={right(keys.spam)} onSelect={() => actions.spam(ids, true)}>
            {t("Report spam")}
          </MenuItem>
          <MenuItem icon={<ShieldAlert />} onSelect={() => reportPhishing(ids, mailboxIds)}>
            {t("Report phishing…")}
          </MenuItem>
        </>
      )}
      <MenuSep />
      <MenuItem icon={unread ? <MailOpen /> : <Mail />} right={unread ? undefined : right(keys.unread)} onSelect={() => actions.markRead(ids, unread)}>
        {unread ? t("Mark as read") : t("Mark as unread")}
      </MenuItem>
      {power ? (
        <FlagSubmenu ids={ids} actions={actions} />
      ) : (
        <MenuItem icon={<Star />} right={right(keys.star)} onSelect={() => actions.star(ids)}>
          {starred ? t("Unstar") : t("Star")}
        </MenuItem>
      )}
      {power && starred && (
        <MenuItem icon={<Star />} right={right(keys.star)} onSelect={() => actions.star(ids)}>
          {t("Unstar")}
        </MenuItem>
      )}
      <ColorSubmenu ids={ids} actions={actions} />
      <MenuSep />
      <MenuItem icon={<AlarmClock />} right={right(keys.snooze)} onSelect={() => ui.set({ picker: { kind: "snooze", threadIds: ids } })}>
        {t("Snooze…")}
      </MenuItem>
      {snoozed && (
        <MenuItem icon={<AlarmClockOff />} onSelect={() => actions.unsnooze(ids)}>
          {t("Unsnooze")}
        </MenuItem>
      )}
      <MenuItem icon={<BellRing />} right={right(keys.followUp)} onSelect={() => ui.set({ picker: { kind: "followUp", threadIds: ids } })}>
        {followUp ? t("Change follow-up…") : t("Set a follow-up…")}
      </MenuItem>
      <MenuItem icon={<FolderInput />} right={right(keys.move)} onSelect={() => ui.set({ picker: { kind: "move", threadIds: ids } })}>
        {t("Move to folder…")}
      </MenuItem>
      <MenuItem icon={<TagIcon />} right={right(keys.tag)} onSelect={() => ui.set({ picker: { kind: "tag", threadIds: ids } })}>
        {t("Tag…")}
      </MenuItem>
      <MenuSep />
      <MenuItem icon={pinned ? <PinOff /> : <Pin />} right={right(keys.pin)} onSelect={() => actions.pin(ids)}>
        {pinned ? t("Unpin") : t("Pin to the top of the Inbox")}
      </MenuItem>
      <MenuItem icon={muted ? <Bell /> : <BellOff />} right={right(keys.mute)} onSelect={() => actions.mute(ids)}>
        {muted ? t("Unmute") : t("Mute conversation")}
      </MenuItem>
      {!muted && !rows.some((r) => r.muted) && (
        <MenuItem icon={notifying ? <BellOff /> : <Bell />} onSelect={() => actions.notifyReplies(ids, !notifying)}>
          {notifying ? t("Stop notifying") : t("Notify me about replies")}
        </MenuItem>
      )}
      {canCleanUp && one && one.messageCount >= 3 && !trashed && (
        <>
          <MenuSep />
          <MenuItem icon={<WandSparkles />} onSelect={() => void cleanUp(threadId)}>
            {t("Clean up conversation")}
          </MenuItem>
        </>
      )}
    </>
  );
}
