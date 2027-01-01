/**
 * Where the open message goes, given the room there is. The setting says beside the list, below it
 * or in its place; in a window too small for both, the message takes the list's place (with its
 * way back) instead of leaving a sliver of either.
 */

export type Pane = "right" | "bottom" | "off";

/** The table beside a message is never narrower than this, and neither is the message. */
export const SPLIT_LIST_MIN = 380;
export const SPLIT_MESSAGE_MIN = 380;
export const DIVIDER_WIDTH = 1;
/** Below the list: the list shows at least this many conversations, the message keeps this height. */
export const BOTTOM_MIN_ROWS = 5;
export const BOTTOM_MESSAGE_MIN = 240;

export interface Room {
  /** The area of list and message together; 0 while it has not been measured. */
  width: number;
  height: number;
  /** The list is a table (column layout). */
  table: boolean;
  /** The list below a message: its head and five rows. */
  listMinHeight: number;
}

/**
 * Below the list, rows give up preview lines before the message is given the list's place: the
 * most lines (at most `wanted`) with which the list still fits. `listMin(lines)` is its minimum.
 */
export function previewLinesThatFit(wanted: number, height: number, listMin: (lines: number) => number): number {
  let lines = wanted;
  while (lines > 0 && height && height < listMin(lines) + BOTTOM_MESSAGE_MIN) lines--;
  return lines;
}

export function effectivePane(setting: Pane, room: Room): Pane {
  if (!room.width || setting === "off") return setting;
  if (setting === "right") return room.table && room.width < SPLIT_LIST_MIN + DIVIDER_WIDTH + SPLIT_MESSAGE_MIN ? "off" : "right";
  return room.height && room.height < room.listMinHeight + BOTTOM_MESSAGE_MIN ? "off" : "bottom";
}

/** The usual division: the table gets the larger part, the message keeps its minimum. */
export function usualListWidth(width: number): number {
  return clampListWidth(Math.min(820, Math.max(420, Math.round(width * 0.56))), width);
}

export function clampListWidth(list: number, width: number): number {
  return Math.round(Math.max(SPLIT_LIST_MIN, Math.min(list, width - SPLIT_MESSAGE_MIN - DIVIDER_WIDTH)));
}

const KEY = "mc-list-split";

export function loadListWidth(): number | null {
  try {
    const n = Number(localStorage.getItem(KEY));
    return Number.isFinite(n) && n > 0 ? n : null;
  } catch {
    return null;
  }
}

export function saveListWidth(width: number | null): void {
  try {
    if (width === null) localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, String(width));
  } catch {
    /* private mode: the division lasts for this page */
  }
}
