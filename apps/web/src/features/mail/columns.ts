import { DEFAULT_ACCOUNT_SETTINGS, type ListColumn, type ListOrder, type ListSort } from "@postern/protocol";
import { N_ } from "../../lib/i18n";

/**
 * The mail list as a table (AccountSettings.listLayout "columns"): which columns, in what order,
 * how wide, and when the list is too narrow for them. Order and visibility sync with the account
 * (`listColumns`); widths stay on this device.
 */

export const ALL_COLUMNS: readonly ListColumn[] = ["flag", "attachment", "from", "subject", "tags", "date", "mailbox", "size"];

export const COLUMN_NAMES: Record<ListColumn, string> = {
  flag: N_("Flagged"),
  attachment: N_("Attachment"),
  from: N_("From"),
  subject: N_("Subject"),
  tags: N_("Tags"),
  date: N_("Date"),
  mailbox: N_("Mailbox"),
  size: N_("Size"),
};

/** Columns that are only an icon: fixed width, no text in the header. */
export const ICON_COLUMNS: ReadonlySet<ListColumn> = new Set<ListColumn>(["flag", "attachment"]);

export const DEFAULT_WIDTHS: Record<ListColumn, number> = { flag: 24, attachment: 24, from: 164, subject: 0, tags: 92, date: 84, mailbox: 120, size: 72 };
export const MIN_WIDTHS: Record<ListColumn, number> = { flag: 24, attachment: 24, from: 84, subject: 140, tags: 56, date: 62, mailbox: 62, size: 56 };
const MAX_WIDTH = 520;

/** While nothing was resized here, the other columns give way until the subject has this much. */
const SUBJECT_COMFORT = 190;
/**
 * Narrower than this, a column leaves the view (not the setting): the subject needs the room more.
 * The flag and the paperclip then stand behind the subject. The list stays a table at every width;
 * only phones have rows.
 */
export const LEAVES_BELOW: Partial<Record<ListColumn, number>> = { mailbox: 760, size: 700, tags: 640, attachment: 480, flag: 440 };
/** The unread dot before the first column, and the column menu's button after the last. */
export const GUTTER_WIDTH = 24;
export const TRAIL_WIDTH = 24;

/** A phone, upright or turned: rows, however many pixels wide it says it is. */
export const isPhone = () => typeof matchMedia === "function" && matchMedia("(pointer: coarse) and (max-width: 600px), (pointer: coarse) and (max-height: 500px)").matches;

/** What is stored, made sound: known names once each, and the subject always there. */
export function normalizeColumns(stored: readonly ListColumn[] | undefined): ListColumn[] {
  const list = (stored?.length ? stored : DEFAULT_ACCOUNT_SETTINGS.listColumns).filter((c, i, a) => ALL_COLUMNS.includes(c) && a.indexOf(c) === i);
  if (!list.includes("subject")) {
    const from = list.indexOf("from");
    list.splice(from + 1, 0, "subject");
  }
  return list;
}

export function shownColumns(columns: readonly ListColumn[], width: number): ListColumn[] {
  return columns.filter((c) => width >= (LEAVES_BELOW[c] ?? 0));
}

/** Flag and paperclip that are switched on but have no room of their own: they follow the subject. */
export function behindSubject(columns: readonly ListColumn[], width: number): ListColumn[] {
  return columns.filter((c) => ICON_COLUMNS.has(c) && width < (LEAVES_BELOW[c] ?? 0));
}

/** Switch a column on or off. A column switched on goes back near its usual place; the subject stays. */
export function toggleColumn(columns: readonly ListColumn[], col: ListColumn): ListColumn[] {
  if (col === "subject") return [...columns];
  if (columns.includes(col)) return columns.filter((c) => c !== col);
  const before = ALL_COLUMNS.slice(0, ALL_COLUMNS.indexOf(col)).reverse();
  const prev = before.find((c) => columns.includes(c));
  const next = [...columns];
  next.splice(prev ? columns.indexOf(prev) + 1 : 0, 0, col);
  return next;
}

/** Move a column to where `target` is (dropped on it), or one step left (-1) / right (+1) among those shown. */
export function moveColumn(columns: readonly ListColumn[], col: ListColumn, to: ListColumn | -1 | 1, shown: readonly ListColumn[] = columns): ListColumn[] {
  const target = typeof to === "number" ? shown[shown.indexOf(col) + to] : to;
  const a = columns.indexOf(col);
  const b = target ? columns.indexOf(target) : -1;
  if (a < 0 || b < 0 || a === b) return [...columns];
  const next = columns.filter((c) => c !== col);
  next.splice(b, 0, col);
  return next;
}

/** The sort a column stands for, if any. */
export const columnSort = (col: ListColumn): ListSort | null => (col === "date" || col === "from" || col === "subject" || col === "size" ? col : null);

/** A click on a header: the same column turns around, another starts A to Z (text) or newest / largest first. */
export function clickSort(col: ListSort, sortBy: ListSort, sortOrder: ListOrder): { sortBy: ListSort; sortOrder: ListOrder } {
  if (col === sortBy) return { sortBy, sortOrder: sortOrder === "asc" ? "desc" : "asc" };
  return { sortBy: col, sortOrder: col === "from" || col === "subject" ? "asc" : "desc" };
}

/**
 * The pixel width of every column but the subject, which takes what is left. When they don't
 * leave the subject its minimum, they give way in proportion to how far each is above its own.
 */
export function fitWidths(columns: readonly ListColumn[], saved: Partial<Record<ListColumn, number>>, width: number): Partial<Record<ListColumn, number>> {
  const out: Partial<Record<ListColumn, number>> = {};
  for (const c of columns) {
    if (c === "subject") continue;
    out[c] = ICON_COLUMNS.has(c) ? DEFAULT_WIDTHS[c] : clampWidth(c, saved[c] ?? DEFAULT_WIDTHS[c]);
  }
  const fixed = columns.filter((c) => c !== "subject");
  const used = fixed.reduce((n, c) => n + out[c]!, 0);
  // Widths set by hand are kept down to the subject's minimum, so a drag doesn't spring back.
  const subject = Object.keys(saved).length ? MIN_WIDTHS.subject : Math.max(MIN_WIDTHS.subject, Math.min(SUBJECT_COMFORT, Math.round(width * 0.42)));
  const over = used + subject - (width - GUTTER_WIDTH - TRAIL_WIDTH);
  if (width > 0 && over > 0) {
    const give = fixed.reduce((n, c) => n + out[c]! - MIN_WIDTHS[c], 0);
    if (give > 0) {
      const share = Math.min(1, over / give);
      for (const c of fixed) out[c] = Math.floor(out[c]! - (out[c]! - MIN_WIDTHS[c]) * share);
    }
  }
  return out;
}

export const clampWidth = (col: ListColumn, w: number) => Math.round(Math.max(MIN_WIDTHS[col], Math.min(MAX_WIDTH, w)));

/** How wide `col` may be dragged while the subject keeps its minimum. */
export function maxWidthFor(col: ListColumn, fitted: Partial<Record<ListColumn, number>>, width: number): number {
  const others = Object.entries(fitted).reduce((n, [c, w]) => (c === col ? n : n + (w ?? 0)), 0);
  return Math.max(MIN_WIDTHS[col], width - GUTTER_WIDTH - TRAIL_WIDTH - MIN_WIDTHS.subject - others);
}

/** `grid-template-columns` for the header and every row. */
export function gridTemplate(columns: readonly ListColumn[], fitted: Partial<Record<ListColumn, number>>): string {
  return [`${GUTTER_WIDTH}px`, ...columns.map((c) => (c === "subject" ? "minmax(0, 1fr)" : `${fitted[c]}px`)), `${TRAIL_WIDTH}px`].join(" ");
}

const KEY = "mc-column-widths";

export function loadWidths(): Partial<Record<ListColumn, number>> {
  try {
    const raw = JSON.parse(localStorage.getItem(KEY) ?? "{}") as Record<string, unknown>;
    const out: Partial<Record<ListColumn, number>> = {};
    for (const c of ALL_COLUMNS) if (typeof raw[c] === "number") out[c] = clampWidth(c, raw[c] as number);
    return out;
  } catch {
    return {};
  }
}

export function saveWidths(widths: Partial<Record<ListColumn, number>>): void {
  try {
    localStorage.setItem(KEY, JSON.stringify(widths));
  } catch {
    /* private mode: the widths last for this page */
  }
}

/**
 * Dragging a column: the place the held one would take, from where its middle is. `widths` are the
 * measured widths in the order on screen; `center` and `start` are in the same coordinates.
 */
export function dropIndex(widths: readonly number[], from: number, center: number, start: number): number {
  let left = start;
  let index = 0;
  for (let i = 0; i < widths.length; i++) {
    if (i === from) continue;
    if (left + widths[i]! / 2 < center) index++;
    left += widths[i]!;
  }
  return index;
}

/** How far each column moves so the others make room: by its place in the order on screen. */
export function dragOffsets(widths: readonly number[], from: number, to: number): number[] {
  const order = widths.map((_, i) => i).filter((i) => i !== from);
  order.splice(to, 0, from);
  const at = (list: readonly number[]) => {
    const out: number[] = [];
    let left = 0;
    for (const i of list) {
      out[i] = left;
      left += widths[i]!;
    }
    return out;
  };
  const before = at(widths.map((_, i) => i));
  const after = at(order);
  return widths.map((_, i) => after[i]! - before[i]!);
}
