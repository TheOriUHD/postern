import { firstName, formatBytes, readableTextColor, listedIn } from "@postern/core";
import { FLAG_COLORS, type ID, type ListColumn, type LongSwipeAction, type SwipeAction, type Tag, type ThreadSummary } from "@postern/protocol";
import { AlarmClock, Archive, Bell, BellOff, BellRing, Crown, Flag, Inbox, Mail, MailOpen, Paperclip, Pin, Star, Trash2 } from "lucide-react";
import { memo, useRef, useState, type CSSProperties, type MouseEvent, type PointerEvent } from "react";
import { useEntity, useShortcutKeys } from "../../app/hooks";
import { ui } from "../../app/ui";
import { Avatar, cx, IconButton } from "../../components/ui";
import { t } from "../../lib/i18n";
import type { ThreadActions } from "./actions";
import { canDrag, endDrag, startDrag } from "./dnd";
import { RiskMark, riskName } from "./risk";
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
  swipeLeft: SwipeAction;
  swipeRight: SwipeAction;
  /** Full swipes; "same" = the short swipe's action. */
  swipeLeftLong: LongSwipeAction;
  swipeRightLong: LongSwipeAction;
  /** Where rows live: conversations, or one row per message (conversations off). */
  rows: "thread" | "messageRow";
  /** Lines of preview text (0–3; compact rows show at most one). */
  previewLines: number;
  showAvatars: boolean;
  /** The list is a table: these columns, in order. Null: rows. */
  columns: readonly ListColumn[] | null;
  /** Flag and paperclip without a column of their own in a narrow table: they follow the subject. */
  behind: readonly ListColumn[];
  /** Names for the mailbox column. */
  mailboxNames: ReadonlyMap<ID, string>;
  /** The list is sorted by size: rows show the size where the date would be. */
  bySize: boolean;
  /** Trash and Spam: the archive action moves back to the Inbox instead. */
  inTrashOrSpam: boolean;
  /** "Due Tue", "Due today"; overdue when the date has passed. */
  dueLabel: (d: string) => { text: string; overdue: boolean };
  /** Names of the flag colours, by FlagColor. */
  flagNames: readonly string[];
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
  if (ps.length <= 1) return firstName(ps[0] ?? t0.lastFrom, opts) || (ps[0] ?? t0.lastFrom).email || t("Unknown sender");
  if (ps.length === 2) return ps.map((p) => firstName(p, opts)).join(", ");
  return `${firstName(ps[0], opts)} … ${ps
    .slice(-2)
    .map((p) => firstName(p, opts))
    .join(", ")}`;
}

export function senderLabel(th: ThreadSummary, me: readonly string[]): string {
  if (th.participants.length <= 1) {
    const p = th.participants[0] ?? th.lastFrom;
    if (!p) return t("Unknown sender");
    if (me.includes(p.email.toLowerCase())) return t("me");
    return p.name?.trim() || p.email || t("Unknown sender");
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

type SwipeKind = SwipeAction;

const LONG_PRESS_MS = 450;
/** How far a swipe goes before it does the short action, and (at least) the long one. */
const SHORT_SWIPE = 90;
const LONG_SWIPE_MIN = 180;
const LONG_SWIPE_SHARE = 0.55;

/** The action of a swipe: the long one when it went far enough (and the long one isn't "same"). */
export function swipeAction(side: "left" | "right", long: boolean, ctx: Pick<RowContext, "swipeLeft" | "swipeRight" | "swipeLeftLong" | "swipeRightLong">): SwipeKind {
  const short = side === "left" ? ctx.swipeLeft : ctx.swipeRight;
  if (!long) return short;
  const full = side === "left" ? ctx.swipeLeftLong : ctx.swipeRightLong;
  return !full || full === "same" ? short : full;
}

/** The distance a long swipe needs on a row this wide. */
export function longSwipeDistance(width: number): number {
  return Math.max(LONG_SWIPE_MIN, width * LONG_SWIPE_SHARE);
}

/** Touch only: swipe sideways for the configured action (short or long), press and hold to select. */
function useTouchGestures(onSwipe: (side: "left" | "right", long: boolean) => void, onLongPress: () => void) {
  const start = useRef<{ x: number; y: number; t: number; id: number; width: number } | null>(null);
  const [dx, setDx] = useState(0);
  const [longAt, setLongAt] = useState(LONG_SWIPE_MIN);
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
    const width = (e.currentTarget as HTMLElement).getBoundingClientRect().width;
    start.current = { x: e.clientX, y: e.clientY, t: performance.now(), id: e.pointerId, width };
    setLongAt(longSwipeDistance(width));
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
      // Friction past the long-swipe distance.
      const limit = longSwipeDistance(s.width) + 24;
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
    const long = Math.abs(mx) >= longSwipeDistance(s.width);
    if (long || Math.abs(mx) > SHORT_SWIPE || velocity > 0.6) {
      handled.current = true;
      if (navigator.vibrate && long) navigator.vibrate(12);
      onSwipe(mx < 0 ? "left" : "right", long);
    }
  };
  const onPointerCancel = () => {
    cancelHold();
    start.current = null;
    setDx(0);
  };
  return { dx, longAt, handled, pointer, handlers: { onPointerDown, onPointerMove, onPointerUp, onPointerCancel } };
}

const SWIPE_ICON: Record<SwipeKind, React.ReactNode> = {
  archive: <Archive />,
  trash: <Trash2 />,
  read: <MailOpen />,
  flag: <Star />,
  snooze: <AlarmClock />,
  none: null,
};

/**
 * The quick actions over a row. Mounted only while the pointer is on that row, outside the row's
 * option: pointer shortcuts only (the same actions are in the toolbar, the menus and on keys), so
 * a screen reader reads the option without them.
 */
function RowActions({ id, unread, flagged, inTrashOrSpam, canArchive, actions, onSnooze }: { id: ID; unread: boolean; flagged: boolean; inTrashOrSpam: boolean; canArchive: boolean; actions: ThreadActions; onSnooze: (id: ID) => void }) {
  const kArchive = useShortcutKeys("thread.archive");
  const kTrash = useShortcutKeys("thread.trash");
  const kRead = useShortcutKeys(unread ? "thread.read" : "thread.unread");
  const kSnooze = useShortcutKeys("thread.snooze");
  const kStar = useShortcutKeys("thread.star");
  return (
    <div className="row-hover" aria-hidden onClick={(e) => e.stopPropagation()} onPointerDown={(e) => e.stopPropagation()}>
      {inTrashOrSpam || !canArchive ? (
        <IconButton size="sm" tabIndex={-1} label={t("Move to Inbox")} onClick={() => actions.moveToInbox([id])}>
          <Inbox />
        </IconButton>
      ) : (
        <IconButton size="sm" tabIndex={-1} label={t("Archive")} keys={kArchive} onClick={() => actions.archive([id])}>
          <Archive />
        </IconButton>
      )}
      {!inTrashOrSpam && (
        <IconButton size="sm" tabIndex={-1} label={t("Move to Trash")} keys={kTrash} onClick={() => actions.trash([id])}>
          <Trash2 />
        </IconButton>
      )}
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

/** A tag chip: the tag's colour with text that reads on it (WCAG AA, 4.5:1). */
export function tagChipStyle(color: string): CSSProperties {
  const fg = readableTextColor(color);
  if (!fg) return { "--chip-bg": `color-mix(in oklab, ${color} 14%, transparent)`, "--chip-fg": `color-mix(in oklab, ${color} 75%, var(--ink))` } as CSSProperties;
  return { "--chip-bg": color, "--chip-fg": fg } as CSSProperties;
}

export interface ThreadRowProps {
  /** The row's key: the conversation, or the message in message lists. */
  id: ID;
  /** The conversation (or message) open in the reading pane. */
  active: boolean;
  /** A table's row: its number (the header is 1) and whether it gets the alternate shade. */
  rowindex?: number;
  /** Place among the rows (1-based) and how many there are (-1: not known yet), for screen readers. */
  posinset: number;
  setsize: number;
  ctx: RowContext;
  onOpen: (id: ID, e: MouseEvent, touch: boolean) => void;
  onToggleSelect: (id: ID, range: boolean) => void;
  actions: ThreadActions;
  onSnooze: (id: ID) => void;
}

/**
 * One conversation (or message) in the list. It subscribes to its own row, its own place in the
 * selection and whether the keyboard cursor is on it, and takes no position: the list's wrapper
 * places it. Scrolling, J / K, selecting another row or a sync of other mail do not re-render it.
 *
 * Structure: the row box holds the gutter (unread dot, the select checkbox), the option (what a
 * screen reader reads, nothing interactive inside) and the hover actions. The checkbox and the
 * hover actions are pointer shortcuts outside the option's accessibility subtree.
 */
export const ThreadRow = memo(function ThreadRow({ id, active, rowindex, posinset, setsize, ctx, onOpen, onToggleSelect, actions, onSnooze }: ThreadRowProps) {
  const stored = useEntity(ctx.rows, id);
  const th = stored && listedIn(stored, ctx.view);
  const selected = ui.useStore((s) => s.selection.has(id));
  const cursor = ui.useStore((s) => s.focusedId === id);
  const [hot, setHot] = useState(false);
  const hover = useRef<ReturnType<typeof setTimeout> | null>(null);

  const swipe = (side: "left" | "right", long: boolean) => {
    const kind = swipeAction(side, long, ctx);
    if (!th) return;
    if (kind === "archive") (ctx.inTrashOrSpam || (ctx.view === "search" && !th.inInbox) ? actions.moveToInbox : actions.archive)([id]);
    else if (kind === "trash") actions.trash([id]);
    else if (kind === "read") actions.markRead([id], th.unreadCount > 0);
    else if (kind === "flag") actions.star([id]);
    else if (kind === "snooze") onSnooze(id);
  };
  const { dx, longAt, handled, pointer, handlers } = useTouchGestures(swipe, () => onToggleSelect(id, false));

  if (!th) return <div className="row-wrap" aria-hidden />;

  const unread = th.unreadCount > 0;
  const { compact, terms } = ctx;
  const messageRow = ctx.rows === "messageRow";
  const lines = compact ? Math.min(1, ctx.previewLines) : ctx.previewLines;
  const snoozed = !!th.snoozedUntil && Date.parse(th.snoozedUntil) > Date.now();
  const tags = compact && !ctx.columns ? [] : th.tagIds.map((tid) => ctx.tags.get(tid)).filter((x): x is Tag => !!x);
  const sender = senderLabel(th, ctx.me);
  const subject = th.subject || t("(no subject)");
  const swipeSide = dx < 0 ? "left" : "right";
  const swipeLong = Math.abs(dx) >= longAt;
  const swipeKind = swipeAction(swipeSide, swipeLong, ctx);
  const flagColor = th.flagged && th.flagColor !== undefined ? th.flagColor : undefined;
  const due = th.flagged && th.flagDueAt ? ctx.dueLabel(th.flagDueAt) : null;
  const size = ctx.bySize && typeof th.size === "number" ? formatBytes(th.size) : null;
  // What a screen reader says for the row: short and in reading order, instead of every piece of text in it.
  const when = snoozed ? t("snoozed until {when}", { when: ctx.futureDate(th.snoozedUntil!) }) : ctx.listDate(th.lastMessageAt);
  const label = [
    unread ? t("Unread") : null,
    th.risk ? riskName(th.risk) : null,
    th.isVip ? t("VIP") : null,
    th.messageCount > 1 && !messageRow ? t("{name}, {n} messages", { name: sender, n: th.messageCount }) : sender,
    subject,
    th.draftCount > 0 ? t("Draft") : null,
    th.hasAttachments ? t("Has attachments") : null,
    th.flagged ? (flagColor !== undefined ? t("Flagged {color}", { color: ctx.flagNames[flagColor] ?? "" }) : t("Starred")) : null,
    due ? due.text : null,
    th.color !== undefined ? t("Color {color}", { color: ctx.flagNames[th.color] ?? "" }) : null,
    th.pinned ? t("Pinned") : null,
    th.muted ? t("Muted") : null,
    th.followUpAt ? t("Follow-up set") : null,
    tags.length ? tags.map((x) => x.name).join(", ") : null,
    size,
    when,
  ]
    .filter(Boolean)
    .join(", ");
  const who = th.participants.find((p) => !ctx.me.includes(p.email.toLowerCase())) ?? th.lastFrom;

  const enter = (e: PointerEvent) => {
    if (e.pointerType !== "mouse") return;
    setHot(true);
    if (hover.current) clearTimeout(hover.current);
    // Resting on a row for a moment: have the conversation ready before the click.
    hover.current = setTimeout(() => ctx.prefetch(th.id), 120);
  };
  const leave = () => {
    setHot(false);
    if (hover.current) clearTimeout(hover.current);
    hover.current = null;
  };

  const chips =
    tags.length > 0 ? (
      <span className="row-chips" aria-hidden>
        {tags.slice(0, 2).map((tag) => (
          <span key={tag.id} className="chip row-tag" style={tagChipStyle(tag.color)}>
            {tag.name}
          </span>
        ))}
      </span>
    ) : null;

  const dueLabel = due && <span className={cx("row-due", due.overdue && "is-overdue")}>{due.text}</span>;

  const snoozedTime = snoozed ? (
    <span className="row-time is-snoozed tabular">
      <AlarmClock aria-hidden /> {ctx.futureDate(th.snoozedUntil!)}
    </span>
  ) : null;
  const flagIcon = th.flagged ? (
    flagColor !== undefined ? (
      <Flag className="row-icon row-flag" style={{ color: FLAG_COLORS[flagColor], fill: FLAG_COLORS[flagColor] }} aria-hidden />
    ) : (
      <Star className="row-icon row-star" aria-hidden />
    )
  ) : null;
  const check = (
    <span className="row-gutter" aria-hidden>
      {unread && <span className="unread-dot" />}
      <label
        className="row-check"
        onPointerDown={(e) => e.stopPropagation()}
        onClick={(e) => {
          // Handled here, where the click still carries Shift (a range).
          e.preventDefault();
          e.stopPropagation();
          onToggleSelect(id, e.shiftKey);
        }}
      >
        <input type="checkbox" className="checkbox" tabIndex={-1} checked={selected} onChange={() => undefined} aria-label={messageRow ? t("Select message") : t("Select conversation")} />
      </label>
    </span>
  );

  // What the row box does, the same for a row and a line of the table.
  const box = {
    "data-color": th.color,
    onClick: (e: MouseEvent) => {
      if (handled.current) {
        handled.current = false;
        return;
      }
      onOpen(id, e, pointer.current === "touch");
    },
    onPointerEnter: enter,
    onPointerLeave: leave,
    // Drag onto a folder, view or tag in the sidebar: the selection when this row is part of it.
    draggable: canDrag || undefined,
    onDragStart: canDrag
      ? (e: React.DragEvent) => {
          const sel = ui.get().selection;
          startDrag(e, { kind: "threads", ids: sel.has(id) ? [...sel] : [id] });
        }
      : undefined,
    onDragEnd: canDrag ? endDrag : undefined,
    style: {
      ...(th.color !== undefined ? { "--row-color": FLAG_COLORS[th.color] } : null),
      ...(dx ? { transform: `translateX(${dx}px)`, transition: "none" } : null),
    } as CSSProperties,
    ...handlers,
  };
  const swipeHint =
    dx !== 0 ? (
      <div className={cx("row-swipe", `swipe-${swipeKind}`, Math.abs(dx) > SHORT_SWIPE && "is-armed", swipeLong && "is-long")} data-side={swipeSide} aria-hidden>
        {SWIPE_ICON[swipeKind]}
      </div>
    ) : null;
  const hoverActions = hot && <RowActions id={id} unread={unread} flagged={th.flagged} inTrashOrSpam={ctx.inTrashOrSpam} canArchive={ctx.view !== "search" || th.inInbox} actions={actions} onSnooze={onSnooze} />;

  if (ctx.columns) {
    const cell = (c: ListColumn) => {
      switch (c) {
        case "flag":
          return flagIcon;
        case "attachment":
          return th.hasAttachments ? <Paperclip className="row-icon" aria-hidden /> : null;
        case "from":
          return (
            <>
              {th.risk && <RiskMark risk={th.risk} />}
              <span className="cell-text">
                <Marked text={sender} terms={terms} />
              </span>
              {th.messageCount > 1 && !messageRow && <span className="row-count tabular">{th.messageCount}</span>}
              {th.isVip && <Crown className="row-vip" aria-hidden />}
            </>
          );
        case "subject":
          return (
            <>
              {th.draftCount > 0 && <span className="row-draft">{t("Draft")}</span>}
              <span className="cell-text" dir="auto">
                <Marked text={subject} terms={terms} />
              </span>
              {dueLabel}
              {th.pinned && <Pin className="row-icon" aria-hidden />}
              {th.muted && <BellOff className="row-icon" aria-hidden />}
              {th.notifyReplies && !th.muted && <Bell className="row-icon" role="img" aria-label={t("Notifies about replies")} />}
              {th.followUpAt && <BellRing className="row-icon" aria-hidden />}
              {ctx.behind.includes("attachment") && th.hasAttachments && <Paperclip className="row-icon" aria-hidden />}
              {ctx.behind.includes("flag") && flagIcon}
            </>
          );
        case "tags":
          return chips;
        case "date":
          return (
            snoozedTime ?? (
              <time className="row-time tabular" dateTime={th.lastMessageAt}>
                {ctx.listDate(th.lastMessageAt)}
              </time>
            )
          );
        case "mailbox": {
          const boxes = th.mailboxIds.filter((m) => ctx.mailboxNames.has(m));
          const first = boxes[0];
          return first ? (
            <>
              <span className="dot" style={{ "--dot": ctx.mailboxColors.get(first) } as CSSProperties} />
              <span className="cell-text">{boxes.map((m) => ctx.mailboxNames.get(m)).join(", ")}</span>
            </>
          ) : null;
        }
        case "size":
          return typeof th.size === "number" ? <span className="row-time tabular">{formatBytes(th.size)}</span> : null;
      }
    };
    return (
      <div className="row-wrap" role="presentation">
        {swipeHint}
        <div
          role="row"
          id={`row-${id}`}
          aria-label={label}
          aria-selected={selected}
          aria-current={active ? "true" : undefined}
          aria-rowindex={rowindex}
          className={cx("row", "col-row", rowindex !== undefined && rowindex % 2 === 1 && "is-alt", unread && "is-unread", active && "is-active", selected && "is-selected", cursor && "is-cursor")}
          {...box}
        >
          <Spine ids={th.mailboxIds} colors={ctx.mailboxColors} />
          <span role="gridcell" className="cell cell-dot">
            {check}
          </span>
          {ctx.columns.map((c) => (
            <span key={c} role="gridcell" className={cx("cell", `col-${c}`)}>
              {cell(c)}
            </span>
          ))}
          <span role="presentation" />
          {hoverActions}
        </div>
      </div>
    );
  }

  return (
    <div className="row-wrap" role="presentation">
      {dx !== 0 && (
        <div className={cx("row-swipe", `swipe-${swipeKind}`, Math.abs(dx) > SHORT_SWIPE && "is-armed", swipeLong && "is-long")} data-side={swipeSide} aria-hidden>
          {SWIPE_ICON[swipeKind]}
        </div>
      )}
      <div
        role="presentation"
        className={cx("row", unread && "is-unread", active && "is-active", selected && "is-selected", cursor && "is-cursor", compact && "is-compact", ctx.showAvatars && !compact && "has-avatar", `lines-${lines}`)}
        // The row itself is tinted in the conversation's color (set by a rule or by hand).
        data-color={th.color}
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
        style={
          {
            ...(th.color !== undefined ? { "--row-color": FLAG_COLORS[th.color] } : null),
            ...(dx ? { transform: `translateX(${dx}px)`, transition: "none" } : null),
          } as CSSProperties
        }
        {...handlers}
      >
        <Spine ids={th.mailboxIds} colors={ctx.mailboxColors} />
        {/* A fixed slot: the unread dot lives here, the checkbox takes its place on hover. Nothing moves. */}
        <span className="row-gutter" aria-hidden>
          {unread && <span className="unread-dot" />}
          <label
            className="row-check"
            onPointerDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              // Handled here, where the click still carries Shift (a range).
              e.preventDefault();
              e.stopPropagation();
              onToggleSelect(id, e.shiftKey);
            }}
          >
            <input type="checkbox" className="checkbox" tabIndex={-1} checked={selected} onChange={() => undefined} aria-label={messageRow ? t("Select message") : t("Select conversation")} />
          </label>
        </span>
        <div role="option" id={`row-${id}`} className="row-option" aria-label={label} aria-describedby={lines > 0 ? `row-snippet-${id}` : undefined} aria-selected={selected} aria-current={active ? "true" : undefined} aria-posinset={posinset} aria-setsize={setsize}>
          {ctx.showAvatars && !compact && <Avatar address={who} size={32} vip={th.isVip} />}
          <div className="row-main">
            <div className="row-line1">
              <span className="row-sender">
                {th.risk && <RiskMark risk={th.risk} word />}
                <span className="row-sender-name">
                  <Marked text={sender} terms={terms} />
                </span>
                {th.messageCount > 1 && !messageRow && <span className="row-count tabular">{th.messageCount}</span>}
              </span>
              {th.isVip && <Crown className="row-vip" aria-hidden />}
              {th.draftCount > 0 && <span className="row-draft">{t("Draft")}</span>}
              {compact && (
                <span className="row-compact-subject">
                  <span className="row-subject-text" dir="auto">
                    <Marked text={subject} terms={terms} />
                  </span>
                  {lines > 0 && (
                    <span className="row-snippet" id={`row-snippet-${id}`} dir="auto">
                      {" "}
                      — <Marked text={th.snippet} terms={terms} />
                    </span>
                  )}
                </span>
              )}
              <span className="row-meta">
                {th.pinned && <Pin className="row-icon" aria-hidden />}
                {th.muted && <BellOff className="row-icon" aria-hidden />}
                {th.notifyReplies && !th.muted && <Bell className="row-icon" role="img" aria-label={t("Notifies about replies")} />}
                {th.followUpAt && <BellRing className="row-icon" aria-hidden />}
                {th.hasAttachments && <Paperclip className="row-icon" aria-hidden />}
                {/* A third line has room for it; up here it squeezed the sender's name away. */}
                {(compact || lines === 0) && dueLabel}
                {th.flagged &&
                  (flagColor !== undefined ? (
                    <Flag className="row-icon row-flag" style={{ color: FLAG_COLORS[flagColor], fill: FLAG_COLORS[flagColor] }} aria-hidden />
                  ) : (
                    <Star className="row-icon row-star" aria-hidden />
                  ))}
                {snoozed ? (
                  <span className="row-time is-snoozed tabular">
                    <AlarmClock aria-hidden /> {ctx.futureDate(th.snoozedUntil!)}
                  </span>
                ) : size ? (
                  <span className="row-time tabular">{size}</span>
                ) : (
                  <time className="row-time tabular" dateTime={th.lastMessageAt}>
                    {ctx.listDate(th.lastMessageAt)}
                  </time>
                )}
              </span>
            </div>
            {!compact && (
              <>
                <div className="row-subject-line">
                  <span className="row-subject" dir="auto">
                    <Marked text={subject} terms={terms} />
                  </span>
                  {chips}
                </div>
                {lines > 0 && (
                  <div className="row-line3">
                    <span className={cx("row-snippet", lines > 1 && "is-multi")} id={`row-snippet-${id}`} dir="auto" style={lines > 1 ? ({ "--lines": lines } as CSSProperties) : undefined}>
                      <Marked text={th.snippet} terms={terms} />
                    </span>
                    {dueLabel}
                  </div>
                )}
              </>
            )}
          </div>
        </div>
        {hot && <RowActions id={id} unread={unread} flagged={th.flagged} inTrashOrSpam={ctx.inTrashOrSpam} canArchive={ctx.view !== "search" || th.inInbox} actions={actions} onSnooze={onSnooze} />}
      </div>
    </div>
  );
});
