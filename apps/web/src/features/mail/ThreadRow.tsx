import { firstName } from "@postern/core";
import type { ID, Tag, ThreadSummary } from "@postern/protocol";
import { AlarmClock, Archive, Bell, BellOff, BellRing, Crown, Mail, MailOpen, Paperclip, Pin, Star, Trash2 } from "lucide-react";
import { memo, useRef, useState, type CSSProperties, type MouseEvent, type PointerEvent } from "react";
import { useShortcutKeys, useThread } from "../../app/hooks";
import { ui } from "../../app/ui";
import { cx, IconButton } from "../../components/ui";
import { t } from "../../lib/i18n";
import type { ThreadActions } from "./actions";
import { canDrag, endDrag, startDrag } from "./dnd";
import { highlightParts } from "./searchModel";

/**
 * What every row of a list shares. One object, the same for as long as its content is the same:
 * a row re-renders for its own conversation, its own selection and its own cursor, nothing else.
 */
export interface RowContext {
  mailboxColors: ReadonlyMap<ID, string>;
  tags: ReadonlyMap<ID, Tag>;
  me: readonly string[];
  view: string;
  compact: boolean;
  /** Words of the search to mark in sender, subject and snippet. */
  terms: readonly string[];
  swipeLeft: string;
  swipeRight: string;
  listDate: (d: string) => string;
  futureDate: (d: string) => string;
  /** The pointer rests on a row: fetch that conversation ahead. */
  prefetch: (id: ID) => void;
}

function Spine({ ids, colors }: { ids: readonly ID[]; colors: ReadonlyMap<ID, string> }) {
  const list = ids.map((id) => colors.get(id)).filter(Boolean) as string[];
  return (
    <span className="spine" aria-hidden>
      {list.map((c, i) => (
        <span key={i} style={{ background: c }} />
      ))}
    </span>
  );
}

function participantsLabel(t0: ThreadSummary, me: readonly string[]): string {
  const opts = { me: me as string[], meLabel: t("me") };
  const ps = t0.participants;
  if (ps.length <= 1) return firstName(ps[0] ?? t0.lastFrom, opts) || (ps[0] ?? t0.lastFrom).email;
  if (ps.length === 2) return ps.map((p) => firstName(p, opts)).join(", ");
  return `${firstName(ps[0], opts)} … ${ps
    .slice(-2)
    .map((p) => firstName(p, opts))
    .join(", ")}`;
}

export function senderLabel(th: ThreadSummary, me: readonly string[]): string {
  if (th.participants.length <= 1) {
    const p = th.participants[0] ?? th.lastFrom;
    if (!p) return "";
    if (me.includes(p.email.toLowerCase())) return t("me");
    return p.name?.trim() || p.email;
  }
  return participantsLabel(th, me);
}

/** Text with the search words marked. */
function Marked({ text, terms }: { text: string; terms: readonly string[] }) {
  if (!terms.length) return <>{text}</>;
  const parts = highlightParts(text, terms);
  if (parts.length === 1 && !parts[0]!.hit) return <>{text}</>;
  return (
    <>
      {parts.map((p, i) =>
        p.hit ? (
          <mark key={i} className="hl">
            {p.text}
          </mark>
        ) : (
          p.text
        ),
      )}
    </>
  );
}

type SwipeKind = "archive" | "trash" | "read" | "flag" | "snooze" | "none";

const LONG_PRESS_MS = 450;

/** Touch only: swipe sideways for the configured action, press and hold to select. */
function useTouchGestures(onSwipe: (side: "left" | "right") => void, onLongPress: () => void) {
  const start = useRef<{ x: number; y: number; t: number; id: number } | null>(null);
  const [dx, setDx] = useState(0);
  const locked = useRef<"x" | "y" | null>(null);
  const hold = useRef<ReturnType<typeof setTimeout> | null>(null);
  /** The press already did something (selected the row): the click that follows must not open it. */
  const handled = useRef(false);
  const pointer = useRef("mouse");
  const cancelHold = () => {
    if (hold.current) clearTimeout(hold.current);
    hold.current = null;
  };
  const onPointerDown = (e: PointerEvent) => {
    pointer.current = e.pointerType;
    handled.current = false;
    if (e.pointerType !== "touch") return;
    start.current = { x: e.clientX, y: e.clientY, t: performance.now(), id: e.pointerId };
    locked.current = null;
    cancelHold();
    hold.current = setTimeout(() => {
      hold.current = null;
      if (locked.current) return;
      handled.current = true;
      start.current = null;
      navigator.vibrate?.(8);
      onLongPress();
    }, LONG_PRESS_MS);
  };
  const onPointerMove = (e: PointerEvent) => {
    const s = start.current;
    if (!s || s.id !== e.pointerId) return;
    const mx = e.clientX - s.x;
    const my = e.clientY - s.y;
    if (!locked.current) {
      if (Math.abs(mx) > 8 && Math.abs(mx) > Math.abs(my)) {
        locked.current = "x";
        cancelHold();
        (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
      } else if (Math.abs(my) > 8) {
        locked.current = "y";
        cancelHold();
      }
    }
    if (locked.current === "x") {
      // Friction past the trigger distance.
      const limit = 120;
      setDx(Math.abs(mx) > limit ? Math.sign(mx) * (limit + (Math.abs(mx) - limit) * 0.3) : mx);
    }
  };
  const onPointerUp = (e: PointerEvent) => {
    cancelHold();
    const s = start.current;
    start.current = null;
    if (!s || locked.current !== "x") {
      setDx(0);
      return;
    }
    const mx = e.clientX - s.x;
    const velocity = Math.abs(mx) / Math.max(1, performance.now() - s.t);
    setDx(0);
    if (Math.abs(mx) > 90 || velocity > 0.6) {
      handled.current = true;
      onSwipe(mx < 0 ? "left" : "right");
    }
  };
  const onPointerCancel = () => {
    cancelHold();
    start.current = null;
    setDx(0);
  };
  return { dx, handled, pointer, handlers: { onPointerDown, onPointerMove, onPointerUp, onPointerCancel } };
}

const SWIPE_ICON: Record<SwipeKind, React.ReactNode> = {
  archive: <Archive />,
  trash: <Trash2 />,
  read: <MailOpen />,
  flag: <Star />,
  snooze: <AlarmClock />,
  none: null,
};

/** The quick actions over a row. Mounted only while the pointer is on that row. */
function RowActions({ id, unread, flagged, actions, onSnooze }: { id: ID; unread: boolean; flagged: boolean; actions: ThreadActions; onSnooze: (id: ID) => void }) {
  const kArchive = useShortcutKeys("thread.archive");
  const kTrash = useShortcutKeys("thread.trash");
  const kRead = useShortcutKeys(unread ? "thread.read" : "thread.unread");
  const kSnooze = useShortcutKeys("thread.snooze");
  const kStar = useShortcutKeys("thread.star");
  return (
    // Pointer shortcuts only: the same actions are in the toolbar, the context menu and on keys, so
    // they stay out of the option a screen reader reads (interactive content in an option is not exposed reliably).
    <div className="row-hover" aria-hidden onClick={(e) => e.stopPropagation()}>
      <IconButton size="sm" tabIndex={-1} label={t("Archive")} keys={kArchive} onClick={() => actions.archive([id])}>
        <Archive />
      </IconButton>
      <IconButton size="sm" tabIndex={-1} label={t("Move to Trash")} keys={kTrash} onClick={() => actions.trash([id])}>
        <Trash2 />
      </IconButton>
      <IconButton size="sm" tabIndex={-1} label={unread ? t("Mark as read") : t("Mark as unread")} keys={kRead} onClick={() => actions.markRead([id], unread)}>
        {unread ? <MailOpen /> : <Mail />}
      </IconButton>
      <IconButton size="sm" tabIndex={-1} label={t("Snooze")} keys={kSnooze} onClick={() => onSnooze(id)}>
        <AlarmClock />
      </IconButton>
      <IconButton size="sm" tabIndex={-1} label={flagged ? t("Remove star") : t("Star")} keys={kStar} active={flagged} onClick={() => actions.star([id])}>
        <Star />
      </IconButton>
    </div>
  );
}

export interface ThreadRowProps {
  id: ID;
  /** The conversation open in the reading pane. */
  active: boolean;
  ctx: RowContext;
  onOpen: (id: ID, e: MouseEvent, touch: boolean) => void;
  onToggleSelect: (id: ID, range: boolean) => void;
  actions: ThreadActions;
  onSnooze: (id: ID) => void;
}

/**
 * One conversation in the list. It subscribes to its own conversation, its own place in the
 * selection and whether the keyboard cursor is on it, and takes no position: the list's wrapper
 * places it. Scrolling, J / K, selecting another row or a sync of other mail do not re-render it.
 */
export const ThreadRow = memo(function ThreadRow({ id, active, ctx, onOpen, onToggleSelect, actions, onSnooze }: ThreadRowProps) {
  const th = useThread(id);
  const selected = ui.useStore((s) => s.selection.has(id));
  const cursor = ui.useStore((s) => s.focusedId === id);
  const [hot, setHot] = useState(false);
  const hover = useRef<ReturnType<typeof setTimeout> | null>(null);

  const swipe = (side: "left" | "right") => {
    const kind = (side === "left" ? ctx.swipeLeft : ctx.swipeRight) as SwipeKind;
    if (!th) return;
    if (kind === "archive") actions.archive([id]);
    else if (kind === "trash") actions.trash([id]);
    else if (kind === "read") actions.markRead([id], th.unreadCount > 0);
    else if (kind === "flag") actions.star([id]);
    else if (kind === "snooze") onSnooze(id);
  };
  const { dx, handled, pointer, handlers } = useTouchGestures(swipe, () => onToggleSelect(id, false));

  if (!th) return <div className="row-wrap" aria-hidden />;

  const unread = th.unreadCount > 0;
  const { compact, terms } = ctx;
  const snoozed = !!th.snoozedUntil && Date.parse(th.snoozedUntil) > Date.now();
  const tags = compact ? [] : th.tagIds.map((tid) => ctx.tags.get(tid)).filter((x): x is Tag => !!x);
  const sender = senderLabel(th, ctx.me);
  const subject = th.subject || t("(no subject)");
  const swipeSide = dx < 0 ? "left" : "right";
  const swipeKind = (swipeSide === "left" ? ctx.swipeLeft : ctx.swipeRight) as SwipeKind;
  // What a screen reader says for the row: short and in reading order, instead of every piece of text in it.
  const when = snoozed ? t("snoozed until {when}", { when: ctx.futureDate(th.snoozedUntil!) }) : ctx.listDate(th.lastMessageAt);
  const label = [
    unread ? t("Unread") : null,
    th.isVip ? t("VIP") : null,
    th.messageCount > 1 ? t("{name}, {n} messages", { name: sender, n: th.messageCount }) : sender,
    subject,
    th.draftCount > 0 ? t("Draft") : null,
    th.hasAttachments ? t("Has attachments") : null,
    th.flagged ? t("Starred") : null,
    th.pinned ? t("Pinned") : null,
    when,
  ]
    .filter(Boolean)
    .join(", ");

  const enter = (e: PointerEvent) => {
    if (e.pointerType !== "mouse") return;
    setHot(true);
    if (hover.current) clearTimeout(hover.current);
    // Resting on a row for a moment: have the conversation ready before the click.
    hover.current = setTimeout(() => ctx.prefetch(id), 120);
  };
  const leave = () => {
    setHot(false);
    if (hover.current) clearTimeout(hover.current);
    hover.current = null;
  };

  return (
    <div className="row-wrap" role="presentation">
      {dx !== 0 && (
        <div className={cx("row-swipe", `swipe-${swipeKind}`, Math.abs(dx) > 90 && "is-armed")} data-side={swipeSide} aria-hidden>
          {SWIPE_ICON[swipeKind]}
        </div>
      )}
      <div
        role="option"
        id={`row-${id}`}
        aria-label={label}
        aria-describedby={compact ? undefined : `row-snippet-${id}`}
        aria-selected={selected}
        aria-current={active ? "true" : undefined}
        className={cx("row", unread && "is-unread", active && "is-active", selected && "is-selected", cursor && "is-cursor", compact && "is-compact")}
        onClick={(e) => {
          if (handled.current) {
            handled.current = false;
            return;
          }
          onOpen(id, e, pointer.current === "touch");
        }}
        onPointerEnter={enter}
        onPointerLeave={leave}
        // Drag onto a folder, view or tag in the sidebar: the selection when this row is part of it.
        draggable={canDrag || undefined}
        onDragStart={
          canDrag
            ? (e) => {
                const sel = ui.get().selection;
                startDrag(e, { kind: "threads", ids: sel.has(id) ? [...sel] : [id] });
              }
            : undefined
        }
        onDragEnd={canDrag ? endDrag : undefined}
        style={dx ? ({ transform: `translateX(${dx}px)`, transition: "none" } as CSSProperties) : undefined}
        {...handlers}
      >
        <Spine ids={th.mailboxIds} colors={ctx.mailboxColors} />
        {/* A fixed slot: the unread dot lives here, the checkbox takes its place on hover. Nothing moves. */}
        <span className="row-gutter">
          {unread && <span className="unread-dot" role="img" aria-label={t("Unread")} />}
          <label
            className="row-check"
            aria-hidden
            onPointerDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              // Handled here, where the click still carries Shift (a range).
              e.preventDefault();
              e.stopPropagation();
              onToggleSelect(id, e.shiftKey);
            }}
          >
            <input type="checkbox" className="checkbox" tabIndex={-1} checked={selected} onChange={() => undefined} aria-label={t("Select conversation")} />
          </label>
        </span>
        <div className="row-main">
          <div className="row-line1">
            <span className="row-sender">
              <span className="row-sender-name">
                <Marked text={sender} terms={terms} />
              </span>
              {th.messageCount > 1 && <span className="row-count tabular">{th.messageCount}</span>}
            </span>
            {th.isVip && <Crown className="row-vip" role="img" aria-label={t("VIP")} />}
            {th.draftCount > 0 && <span className="row-draft">{t("Draft")}</span>}
            {compact && (
              <span className="row-compact-subject">
                <span className="row-subject-text" dir="auto">
                  <Marked text={subject} terms={terms} />
                </span>
                <span className="row-snippet" dir="auto">
                  {" "}
                  — <Marked text={th.snippet} terms={terms} />
                </span>
              </span>
            )}
            <span className="row-meta">
              {th.pinned && <Pin className="row-icon" role="img" aria-label={t("Pinned")} />}
              {th.muted && <BellOff className="row-icon" role="img" aria-label={t("Muted")} />}
              {th.notifyReplies && !th.muted && <Bell className="row-icon" role="img" aria-label={t("Notifies about replies")} />}
              {th.followUpAt && <BellRing className="row-icon" role="img" aria-label={t("Follow-up set")} />}
              {th.hasAttachments && <Paperclip className="row-icon" role="img" aria-label={t("Has attachments")} />}
              {th.flagged && <Star className="row-icon row-star" role="img" aria-label={t("Starred")} />}
              {snoozed ? (
                <span className="row-time is-snoozed tabular">
                  <AlarmClock aria-hidden /> {ctx.futureDate(th.snoozedUntil!)}
                </span>
              ) : (
                <time className="row-time tabular" dateTime={th.lastMessageAt}>
                  {ctx.listDate(th.lastMessageAt)}
                </time>
              )}
            </span>
          </div>
          {!compact && (
            <>
              <div className="row-subject" dir="auto">
                <Marked text={subject} terms={terms} />
              </div>
              <div className="row-line3">
                <span className="row-snippet" id={`row-snippet-${id}`} dir="auto">
                  <Marked text={th.snippet} terms={terms} />
                </span>
                {tags.length > 0 && (
                  <span className="row-chips">
                    {tags.slice(0, 2).map((tag) => (
                      <span key={tag.id} className="chip" style={{ "--chip-bg": `color-mix(in oklab, ${tag.color} 14%, transparent)`, "--chip-fg": `color-mix(in oklab, ${tag.color} 75%, var(--ink))` } as CSSProperties}>
                        {tag.name}
                      </span>
                    ))}
                  </span>
                )}
              </div>
            </>
          )}
        </div>
        {hot && <RowActions id={id} unread={unread} flagged={th.flagged} actions={actions} onSnooze={onSnooze} />}
      </div>
    </div>
  );
});
