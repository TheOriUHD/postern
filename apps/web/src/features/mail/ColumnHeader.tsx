import { DEFAULT_ACCOUNT_SETTINGS, type AccountSettings, type ListColumn } from "@postern/protocol";
import { ArrowLeft, ArrowRight, Check, ChevronDown, ChevronUp, Flag, Paperclip, RotateCcw, SlidersHorizontal } from "lucide-react";
import { DropdownMenu } from "radix-ui";
import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type RefObject } from "react";
import { cx } from "../../components/ui";
import { t } from "../../lib/i18n";
import { ALL_COLUMNS, clampWidth, clickSort, COLUMN_NAMES, columnSort, DEFAULT_WIDTHS, dragOffsets, dropIndex, gridTemplate, ICON_COLUMNS, maxWidthFor, moveColumn, normalizeColumns, toggleColumn } from "./columns";

/** A pointer that moved this far holds the column instead of clicking it. */
const HOLD_AFTER = 5;
/** How long the dropped column takes to settle into its place (also in the CSS). */
const SETTLE_MS = 160;

interface Held {
  col: ListColumn;
  /** Widths of the columns on screen, and where the first one starts, measured when it was picked up. */
  widths: number[];
  start: number;
  /** The held column's place before, and the one it would take. */
  from: number;
  to: number;
  /** The chip's left edge, from the header's. */
  x: number;
  dropping: boolean;
}

export interface ColumnHeaderProps {
  /** The columns in view (narrow lists leave some out). */
  columns: readonly ListColumn[];
  /** The account's setting: what the menu changes. */
  setting: readonly ListColumn[];
  widths: Partial<Record<ListColumn, number>>;
  listWidth: number;
  /** The element whose `--cols` the header and rows read: resizing writes it directly, so nothing re-renders meanwhile. */
  gridRef: RefObject<HTMLDivElement | null>;
  sortBy: AccountSettings["sortBy"];
  sortOrder: AccountSettings["sortOrder"];
  /** False in search and on Hubs that can't sort: the header only names the columns. */
  sortable: boolean;
  /** Sent view: the sender column is about who you wrote to. */
  fromLabel: string;
  onSettings: (patch: Partial<AccountSettings>) => void;
  onResize: (col: ListColumn, width: number) => void;
  /** "Reset columns": the widths on this device go back too. */
  onResetWidths: () => void;
}

/** The table's header row: sort on click, hold and drag to reorder, drag an edge to resize, right-click for the columns. */
export function ColumnHeader({ columns, setting, widths, listWidth, gridRef, sortBy, sortOrder, sortable, fromLabel, onSettings, onResize, onResetWidths }: ColumnHeaderProps) {
  /** The open menu: at which point of the header, and for which column (none: from the button). */
  const [menu, setMenu] = useState<{ x: number; col: ListColumn | null } | null>(null);
  const [held, setHeld] = useState<Held | null>(null);
  /** The click that ends a drag must not sort. */
  const dragged = useRef(false);
  /** Takes the listeners of a running drag off again. */
  const release = useRef<(() => void) | null>(null);
  useEffect(() => () => release.current?.(), []);
  const rowRef = useRef<HTMLDivElement>(null);
  const backTo = useRef<HTMLElement | null>(null);
  const setColumns = (next: ListColumn[]) => onSettings({ listColumns: next });
  const name = (c: ListColumn) => (c === "from" ? fromLabel : t(COLUMN_NAMES[c]));

  /** Open the menu under `el`, or at the pointer's `x`. */
  const openMenu = (el: HTMLElement, col: ListColumn | null, x?: number) => {
    const row = rowRef.current?.getBoundingClientRect();
    backTo.current = el.querySelector<HTMLElement>(".col-h-btn") ?? el;
    setMenu({ x: (x || el.getBoundingClientRect().left) - (row?.left ?? 0), col });
  };
  // Without a mouse: Alt+Left / Right moves the column, Down (or Shift+F10, the menu key) opens its menu.
  const headerKeys = (e: KeyboardEvent<HTMLElement>, col: ListColumn) => {
    if (e.altKey && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
      setColumns(moveColumn(setting, col, e.key === "ArrowLeft" ? -1 : 1, columns));
    } else if (e.key === "ArrowDown" || e.key === "ContextMenu" || (e.shiftKey && e.key === "F10")) {
      openMenu(e.currentTarget, col);
    } else {
      keep(e);
      return;
    }
    e.preventDefault();
    e.stopPropagation();
  };

  // Holding a column: only its header lifts, the others make room, the place it would take is
  // tinted, and it settles there when let go. No browser drag image.
  const startDrag = (e: PointerEvent<HTMLElement>, col: ListColumn) => {
    dragged.current = false;
    if (e.button !== 0 || release.current) return;
    const row = rowRef.current;
    if (!row) return;
    const cells = [...row.querySelectorAll<HTMLElement>(".col-h[data-col]")];
    const rects = cells.map((c) => c.getBoundingClientRect());
    const from = columns.indexOf(col);
    const own = rects[from];
    const first = rects[0];
    if (!own || !first) return;
    const rowLeft = row.getBoundingClientRect().left;
    const widths = rects.map((r) => r.width);
    const start = first.left - rowLeft;
    const end = start + widths.reduce((a, b) => a + b, 0);
    const downX = e.clientX;
    const grab = downX - own.left;
    const id = e.pointerId;
    let now: Held | null = null;
    const move = (ev: globalThis.PointerEvent) => {
      if (ev.pointerId !== id) return;
      if (!now && Math.abs(ev.clientX - downX) < HOLD_AFTER) return;
      ev.preventDefault();
      dragged.current = true;
      const x = Math.max(start, Math.min(end - own.width, ev.clientX - grab - rowLeft));
      now = { col, widths, start, from, to: dropIndex(widths, from, x + own.width / 2, start), x, dropping: false };
      document.documentElement.classList.add("is-moving-column");
      setHeld(now);
    };
    const finish = (commit: boolean) => {
      release.current?.();
      if (!now) return;
      const to = commit ? now.to : from;
      // The chip settles onto the place first, then the columns are put in that order.
      const left = start + widths.slice(0, from).reduce((a, b) => a + b, 0) + dragOffsets(widths, from, to)[from]!;
      setHeld({ ...now, to, x: left, dropping: true });
      const target = columns[to];
      release.current = (() => {
        const timer = setTimeout(() => {
          release.current = null;
          setHeld(null);
          if (to !== from && target) setColumns(moveColumn(setting, col, target));
        }, SETTLE_MS);
        return () => clearTimeout(timer);
      })();
    };
    const up = (ev: globalThis.PointerEvent) => ev.pointerId === id && finish(true);
    const cancel = (ev: globalThis.PointerEvent) => ev.pointerId === id && finish(false);
    const key = (ev: globalThis.KeyboardEvent) => {
      if (ev.key !== "Escape" || !now) return;
      ev.preventDefault();
      ev.stopPropagation();
      finish(false);
    };
    window.addEventListener("pointermove", move, { passive: false });
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", cancel);
    window.addEventListener("keydown", key, true);
    release.current = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", cancel);
      window.removeEventListener("keydown", key, true);
      document.documentElement.classList.remove("is-moving-column");
      release.current = null;
    };
  };
  const shift = held ? dragOffsets(held.widths, held.from, held.to) : null;

  const startResize = (e: PointerEvent<HTMLSpanElement>, col: ListColumn, sign: 1 | -1) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const el = e.currentTarget;
    const from = e.clientX;
    const base = widths[col] ?? DEFAULT_WIDTHS[col];
    const max = maxWidthFor(col, widths, listWidth);
    let next = base;
    el.setPointerCapture(e.pointerId);
    document.documentElement.classList.add("is-resizing-column");
    const move = (ev: globalThis.PointerEvent) => {
      next = Math.min(max, clampWidth(col, base + sign * (ev.clientX - from)));
      gridRef.current?.style.setProperty("--cols", gridTemplate(columns, { ...widths, [col]: next }));
    };
    const end = () => {
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerup", end);
      el.removeEventListener("pointercancel", end);
      document.documentElement.classList.remove("is-resizing-column");
      if (next !== base) onResize(col, next);
    };
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", end);
    el.addEventListener("pointercancel", end);
  };

  // Keys on a header button are the button's, not the list's cursor.
  const keep = (e: KeyboardEvent) => {
    if (e.key === "Enter" || e.key === " " || e.key.startsWith("Arrow")) e.stopPropagation();
  };

  const subjectAt = columns.indexOf("subject");

  return (
    <div role="rowgroup" className="col-head-group">
      <div ref={rowRef} role="row" className={cx("col-head", held && "is-moving")} onContextMenu={(e) => {
          e.preventDefault();
          openMenu(e.currentTarget, null, e.clientX);
        }}>
        {/* The unread mark is a column of its own: a hollow circle for a heading. */}
        <span role="columnheader" className="col-h col-h-dot" title={t("Unread")}>
          <span className="col-h-ring" aria-hidden />
          <span className="sr-only">{t("Unread")}</span>
        </span>
        {columns.map((c, i) => {
          const sort = sortable ? columnSort(c) : null;
          const sorted = !!sort && sort === sortBy;
          const label = name(c);
          const inner = (
            <>
              {c === "flag" ? <Flag aria-hidden /> : c === "attachment" ? <Paperclip aria-hidden /> : <span className="col-h-label">{label}</span>}
              {ICON_COLUMNS.has(c) && <span className="sr-only">{label}</span>}
              {sorted && (sortOrder === "asc" ? <ChevronUp aria-hidden className="col-h-dir" /> : <ChevronDown aria-hidden className="col-h-dir" />)}
            </>
          );
          return (
            <span
              key={c}
              role="columnheader"
              data-col={c}
              aria-sort={sorted ? (sortOrder === "asc" ? "ascending" : "descending") : undefined}
              className={cx("col-h", `col-${c}`, sorted && "is-sorted", held?.col === c && "is-held")}
              style={shift && shift[i] ? { transform: `translateX(${shift[i]}px)` } : undefined}
              onPointerDown={(e) => startDrag(e, c)}
              onClickCapture={(e) => {
                if (!dragged.current) return;
                dragged.current = false;
                e.preventDefault();
                e.stopPropagation();
              }}
              onContextMenu={(e) => {
                e.preventDefault();
                e.stopPropagation();
                openMenu(e.currentTarget, c, e.clientX);
              }}
              onKeyDown={(e) => headerKeys(e, c)}
            >
              {sort ? (
                <button type="button" className="col-h-btn" onClick={() => onSettings(clickSort(sort, sortBy, sortOrder))}>
                  {inner}
                </button>
              ) : (
                <span className="col-h-btn" tabIndex={0}>
                  {inner}
                </span>
              )}
              {/* The handle sits on the edge towards the subject, which gives and takes the room. */}
              {c !== "subject" && !ICON_COLUMNS.has(c) && (
                <span
                  className={cx("col-resize", i < subjectAt ? "at-end" : "at-start")}
                  aria-hidden
                  onPointerDown={(e) => startResize(e, c, i < subjectAt ? 1 : -1)}
                  onClick={(e) => e.stopPropagation()}
                />
              )}
            </span>
          );
        })}
        {held && (
          <span className={cx("col-chip", held.dropping && "is-dropping")} aria-hidden style={{ width: held.widths[held.from], transform: `translateX(${held.x}px)` }}>
            {held.col === "flag" ? <Flag /> : held.col === "attachment" ? <Paperclip /> : <span className="col-h-label">{name(held.col)}</span>}
          </span>
        )}
        <span role="columnheader" className="col-h col-h-menu">
          <button type="button" className="col-menu-btn" aria-label={t("Columns")} title={t("Columns")} aria-haspopup="menu" aria-expanded={!!menu} onKeyDown={keep} onClick={(e) => openMenu(e.currentTarget, null)}>
            <SlidersHorizontal aria-hidden />
          </button>
        </span>
        <DropdownMenu.Root open={!!menu} onOpenChange={(o) => !o && setMenu(null)}>
          <DropdownMenu.Trigger asChild>
            <span className="col-menu-anchor" aria-hidden tabIndex={-1} style={{ left: menu?.x ?? 0 }} />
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
                backTo.current?.focus();
              }}
            >
              {menu?.col && (
                <>
                  <DropdownMenu.Label className="menu-label">{name(menu.col)}</DropdownMenu.Label>
                  <DropdownMenu.Item className="menu-item" disabled={columns.indexOf(menu.col) <= 0} onSelect={() => setColumns(moveColumn(setting, menu.col!, -1, columns))}>
                    <ArrowLeft aria-hidden />
                    <span style={{ flex: 1 }}>{t("Move left")}</span>
                  </DropdownMenu.Item>
                  <DropdownMenu.Item className="menu-item" disabled={columns.indexOf(menu.col) >= columns.length - 1} onSelect={() => setColumns(moveColumn(setting, menu.col!, 1, columns))}>
                    <ArrowRight aria-hidden />
                    <span style={{ flex: 1 }}>{t("Move right")}</span>
                  </DropdownMenu.Item>
                  <DropdownMenu.Separator className="menu-sep" />
                </>
              )}
              <DropdownMenu.Label className="menu-label">{t("Columns")}</DropdownMenu.Label>
              {ALL_COLUMNS.map((c) => (
                <DropdownMenu.CheckboxItem
                  key={c}
                  className="menu-item"
                  checked={setting.includes(c)}
                  disabled={c === "subject"}
                  onCheckedChange={() => setColumns(toggleColumn(setting, c))}
                  // Ticking several in a row: the menu stays.
                  onSelect={(e) => e.preventDefault()}
                >
                  {setting.includes(c) ? <Check aria-hidden /> : <span className="menu-icon-space" />}
                  <span style={{ flex: 1 }}>{name(c)}</span>
                </DropdownMenu.CheckboxItem>
              ))}
              <DropdownMenu.Separator className="menu-sep" />
              <DropdownMenu.Item
                className="menu-item"
                onSelect={() => {
                  onSettings({ listColumns: normalizeColumns(DEFAULT_ACCOUNT_SETTINGS.listColumns) });
                  onResetWidths();
                }}
              >
                <RotateCcw aria-hidden />
                <span style={{ flex: 1 }}>{t("Reset columns")}</span>
              </DropdownMenu.Item>
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu.Root>
      </div>
    </div>
  );
}
