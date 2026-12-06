import type { Device } from "@postern/protocol";

/**
 * Each companion device (a watch, `parentId`) right below the device it was connected through;
 * the order of everything else is kept. A watch whose phone isn't in the list stays where it is.
 */
export function withCompanionsBelow<T extends Device>(list: T[]): T[] {
  const ids = new Set(list.map((d) => d.id));
  const out: T[] = [];
  for (const d of list) {
    if (d.parentId && ids.has(d.parentId)) continue;
    out.push(d, ...list.filter((c) => c.parentId === d.id));
  }
  return out;
}
