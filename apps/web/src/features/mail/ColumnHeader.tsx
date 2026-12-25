import { DEFAULT_ACCOUNT_SETTINGS, type AccountSettings, type ListColumn } from "@postern/protocol";
import { ArrowLeft, ArrowRight, Check, ChevronDown, ChevronUp, Flag, Paperclip, RotateCcw, SlidersHorizontal } from "lucide-react";
import { DropdownMenu } from "radix-ui";
import { useRef, useState, type DragEvent, type KeyboardEvent, type PointerEvent, type RefObject } from "react";
import { cx } from "../../components/ui";
import { t } from "../../lib/i18n";
import { ALL_COLUMNS, clampWidth, clickSort, COLUMN_NAMES, columnSort, DEFAULT_WIDTHS, gridTemplate, ICON_COLUMNS, maxWidthFor, moveColumn, normalizeColumns, toggleColumn } from "./columns";

export const COLUMN_DRAG = "application/x-postern-column";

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

/** The table's header row: sort on click, drag to reorder, drag an edge to resize, right-click for the columns. */
export function ColumnHeader({ columns, setting, widths, listWidth, gridRef, sortBy, sortOrder, sortable, fromLabel, onSettings, onResize, onResetWidths }: ColumnHeaderProps) {
  /** The open menu: at which point of the header, and for which column (none: from the button). */
  const [menu, setMenu] = useState<{ x: number; col: ListColumn | null } | null>(null);
  const [drop, setDrop] = useState<ListColumn | null>(null);
  const [dragging, setDragging] = useState<ListColumn | null>(null);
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
      <div ref={rowRef} role="row" className="col-head" onContextMenu={(e) => {
          e.preventDefault();
          openMenu(e.currentTarget, null, e.clientX);
        }}>
        <span role="columnheader" className="col-h col-h-dot">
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
              className={cx("col-h", `col-${c}`, sorted && "is-sorted", drop === c && dragging !== c && (columns.indexOf(dragging!) < i ? "drop-after" : "drop-before"))}
              draggable
              onDragStart={(e: DragEvent) => {
                e.dataTransfer.setData(COLUMN_DRAG, c);
                e.dataTransfer.effectAllowed = "move";
                setDragging(c);
              }}
              onDragEnd={() => {
                setDragging(null);
                setDrop(null);
              }}
              onDragOver={(e) => {
                if (!e.dataTransfer.types.includes(COLUMN_DRAG)) return;
                e.preventDefault();
                e.stopPropagation();
                setDrop(c);
              }}
              onDrop={(e) => {
                const from = e.dataTransfer.getData(COLUMN_DRAG) as ListColumn;
                if (!from) return;
                e.preventDefault();
                setDrop(null);
                setDragging(null);
                setColumns(moveColumn(setting, from, c));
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
                  draggable={false}
                  onDragStart={(e) => e.preventDefault()}
                  onPointerDown={(e) => startResize(e, c, i < subjectAt ? 1 : -1)}
                  onClick={(e) => e.stopPropagation()}
                />
              )}
            </span>
          );
        })}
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
