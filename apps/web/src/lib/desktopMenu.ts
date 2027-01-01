/**
 * What the web app adds to the desktop app's native menus (bridge `setMenuCommands`), kept free
 * of React and the DOM so it can be tested. The ids are command-registry keys: a chosen item
 * comes back through `onCommand(id)` and runs the same command as its keyboard shortcut.
 */
import type { DesktopMenuCommand } from "@postern/protocol";
import { N_, t } from "./i18n";
import { steps } from "./shortcuts";

interface MenuSpec {
  id: string;
  label: string;
  menu: DesktopMenuCommand["menu"];
  separatorBefore?: boolean;
  /** Acts on the conversation(s) on screen: disabled when there is none. */
  needsTarget?: boolean;
}

/**
 * Reply, Reply All, Forward, Inbox, Next / Previous Conversation, Command Palette and the
 * sidebar are the desktop app's own fixed items; everything here comes on top of them.
 */
const SPECS: MenuSpec[] = [
  { id: "thread.archive", label: N_("Archive"), menu: "message", needsTarget: true, separatorBefore: true },
  { id: "thread.trash", label: N_("Move to Trash"), menu: "message", needsTarget: true },
  { id: "thread.spam", label: N_("Report spam"), menu: "message", needsTarget: true },
  { id: "thread.move", label: N_("Move to folder…"), menu: "message", needsTarget: true },
  { id: "thread.star", label: N_("Star or unstar"), menu: "message", needsTarget: true, separatorBefore: true },
  { id: "thread.pin", label: N_("Pin or unpin"), menu: "message", needsTarget: true },
  { id: "thread.tag", label: N_("Tag…"), menu: "message", needsTarget: true },
  { id: "thread.read", label: N_("Mark as read"), menu: "message", needsTarget: true },
  { id: "thread.unread", label: N_("Mark as unread"), menu: "message", needsTarget: true },
  { id: "thread.snooze", label: N_("Snooze…"), menu: "message", needsTarget: true, separatorBefore: true },
  { id: "thread.followUp", label: N_("Set a follow-up…"), menu: "message", needsTarget: true },
  { id: "thread.mute", label: N_("Mute"), menu: "message", needsTarget: true },
  { id: "go.starred", label: N_("Starred"), menu: "go", separatorBefore: true },
  { id: "go.snoozed", label: N_("Snoozed"), menu: "go" },
  { id: "go.followups", label: N_("Follow-ups"), menu: "go" },
  { id: "go.screener", label: N_("Screener"), menu: "go" },
  { id: "go.drafts", label: N_("Drafts"), menu: "go" },
  { id: "go.scheduled", label: N_("Scheduled"), menu: "go" },
  { id: "go.sent", label: N_("Sent"), menu: "go" },
  { id: "go.archive", label: N_("Archive|folder"), menu: "go" },
  { id: "go.all", label: N_("All mail"), menu: "go" },
  { id: "go.spam", label: N_("Spam"), menu: "go" },
  { id: "go.trash", label: N_("Trash"), menu: "go" },
  { id: "app.pane.right", label: N_("Reading pane: right"), menu: "view", separatorBefore: true },
  { id: "app.pane.bottom", label: N_("Reading pane: bottom"), menu: "view" },
  { id: "app.pane.off", label: N_("Reading pane: off"), menu: "view" },
  { id: "app.density", label: N_("Density"), menu: "view" },
  { id: "app.columns", label: N_("Use column layout"), menu: "view" },
  { id: "app.help", label: N_("Keyboard shortcuts"), menu: "view", separatorBefore: true },
];

const NAMED: Record<string, string> = {
  enter: "Enter",
  esc: "Esc",
  space: "Space",
  backspace: "Backspace",
  delete: "Delete",
  arrowup: "Up",
  arrowdown: "Down",
  arrowleft: "Left",
  arrowright: "Right",
  tab: "Tab",
  "+": "Plus",
};

/**
 * A key binding as an Electron accelerator ("mod+shift+a" → "CmdOrCtrl+Shift+A"), or undefined
 * when the menu can't carry it: single keys ("e") would be taken from text fields, and
 * two-key sequences ("g i") have no menu form. Those keys keep working in the page itself.
 */
export function toAccelerator(keys: string | undefined): string | undefined {
  if (!keys) return undefined;
  const s = steps(keys);
  if (s.length !== 1) return undefined;
  const combo = s[0]!;
  const parts = combo === "+" ? ["+"] : combo.endsWith("++") ? [...combo.slice(0, -2).split("+"), "+"] : combo.split("+");
  const key = parts.pop();
  if (!key) return undefined;
  if (!parts.includes("mod") && !parts.includes("alt")) return undefined;
  const mods = parts.map((p) => (p === "mod" ? "CmdOrCtrl" : p === "alt" ? "Alt" : p === "shift" ? "Shift" : null));
  if (mods.some((m) => m === null)) return undefined;
  const name = NAMED[key] ?? (key.length === 1 ? key.toUpperCase() : /^f\d{1,2}$/.test(key) ? key.toUpperCase() : null);
  if (!name) return undefined;
  return [...(mods as string[]), name].join("+");
}

/**
 * macOS menus are in title case, like the desktop app's own items next to them ("Reply All"):
 * "Mark as read" → "Mark as Read", short words stay small. Elsewhere labels stay as written.
 */
export function menuTitle(label: string, platform: string | undefined): string {
  if (platform !== "darwin") return label;
  const small = new Set(["a", "an", "and", "as", "at", "but", "by", "for", "in", "of", "on", "or", "the", "to", "with"]);
  return label
    .split(" ")
    .map((w, i) => (i > 0 && small.has(w.toLowerCase()) ? w : w.charAt(0).toUpperCase() + w.slice(1)))
    .join(" ");
}

export interface MenuInput {
  /** Current key of each shortcut action (`resolveBindings`). */
  bindings: ReadonlyMap<string, string>;
  /** A conversation (selected, open or highlighted) is on screen to act on. */
  hasTarget: boolean;
  /** Commands that exist in the registry right now (only those are offered). */
  available: (id: string) => boolean;
  /** The density the "Density" item switches to. */
  compact: boolean;
  /** The list is a table now: the item switches back to rows. */
  columns?: boolean;
  platform?: string;
  /** Quick Steps, in the Message menu with ⌃⌘1–9 (Mac) or Ctrl+Shift+1–9. */
  quickSteps?: ReadonlyArray<{ id: string; name: string; shortcut?: number }>;
}

export function menuCommands(o: MenuInput): DesktopMenuCommand[] {
  const out: DesktopMenuCommand[] = [];
  for (const s of SPECS) {
    if (!o.available(s.id)) continue;
    const raw = s.id === "app.density" ? (o.compact ? "Density: comfortable" : "Density: compact") : s.id === "app.columns" && o.columns ? "Use row layout" : s.label;
    const item: DesktopMenuCommand = { id: s.id, label: menuTitle(t(raw), o.platform), menu: s.menu };
    const acc = toAccelerator(o.bindings.get(s.id));
    if (acc) item.accelerator = acc;
    if (s.needsTarget && !o.hasTarget) item.enabled = false;
    if (s.separatorBefore) item.separatorBefore = true;
    out.push(item);
  }
  (o.quickSteps ?? []).forEach((q, i) => {
    const id = `quickstep.${q.id}`;
    if (!o.available(id)) return;
    const item: DesktopMenuCommand = { id, label: t("Quick Step: {name}", { name: q.name }), menu: "message" };
    if (q.shortcut) item.accelerator = `${o.platform === "darwin" ? "Control+Command" : "Control+Shift"}+${q.shortcut}`;
    if (!o.hasTarget) item.enabled = false;
    if (i === 0) item.separatorBefore = true;
    out.push(item);
  });
  return out;
}
