/**
 * Keyboard shortcut registry: default bindings, user overrides
 * (AccountSettings.customShortcuts), parsing/formatting of combos and
 * two-key sequences ("g i").
 */
import { N_, t } from "./i18n";

export type ShortcutGroup = "Navigation" | "Conversation" | "Compose" | "Go to" | "App";

export interface ShortcutDef {
  id: string;
  label: string;
  group: ShortcutGroup;
  keys: string; // default combo, e.g. "e", "shift+i", "mod+k", "g i"
  /** Works while typing in a text field. */
  global?: boolean;
  /** Extra default keys that do the same thing (dropped once the user sets their own). */
  alt?: string[];
  /** False for shortcuts set elsewhere (Send follows "Send with" in Reading & sending). */
  rebindable?: boolean;
  /**
   * Keys in the Outlook set (first = the one shown), and on a Mac where they differ. No entry:
   * the action has no key in that set (only E is a single letter there).
   */
  outlook?: string[];
  outlookMac?: string[];
  /** Only in the Outlook set (Shift+Delete deletes forever). */
  outlookOnly?: boolean;
}

/** The key sets: "default" is Gmail's, "outlook" Outlook's. "off" = the default set without single keys. */
export type ShortcutSet = "default" | "outlook" | "off";

export const SHORTCUTS: ShortcutDef[] = [
  { id: "nav.next", label: N_("Next conversation"), group: "Navigation", keys: "j", outlook: ["arrowdown"] },
  { id: "nav.prev", label: N_("Previous conversation"), group: "Navigation", keys: "k", outlook: ["arrowup"] },
  { id: "nav.open", label: N_("Open conversation"), group: "Navigation", keys: "o" },
  { id: "nav.back", label: N_("Back to list"), group: "Navigation", keys: "u" },
  { id: "nav.search", label: N_("Search"), group: "Navigation", keys: "/", outlook: ["mod+e", "f3"] },
  { id: "select.toggle", label: N_("Select conversation"), group: "Navigation", keys: "x" },
  { id: "select.all", label: N_("Select all"), group: "Navigation", keys: "mod+a", outlook: ["mod+a"] },
  // A Mac's ⌫ is "Backspace": there it deletes, as in Outlook for Mac, and only E archives.
  { id: "thread.archive", label: N_("Archive"), group: "Conversation", keys: "e", outlook: ["e", "backspace"], outlookMac: ["e"] },
  { id: "thread.trash", label: N_("Move to Trash"), group: "Conversation", keys: "#", outlook: ["delete"], outlookMac: ["backspace", "delete"] },
  { id: "thread.deleteForever", label: N_("Delete forever (Trash and Spam)"), group: "Conversation", keys: "", outlook: ["shift+delete"], outlookMac: ["shift+backspace", "shift+delete"], outlookOnly: true },
  { id: "thread.spam", label: N_("Report spam"), group: "Conversation", keys: "!" },
  { id: "thread.star", label: N_("Star or unstar"), group: "Conversation", keys: "s", outlook: ["insert"], outlookMac: ["mod+shift+l"] },
  { id: "thread.snooze", label: N_("Snooze"), group: "Conversation", keys: "h" },
  { id: "thread.followUp", label: N_("Set a follow-up"), group: "Conversation", keys: "shift+h" },
  { id: "thread.pin", label: N_("Pin or unpin"), group: "Conversation", keys: "p" },
  { id: "thread.mute", label: N_("Mute"), group: "Conversation", keys: "m" },
  { id: "thread.move", label: N_("Move to folder"), group: "Conversation", keys: "v", outlook: ["mod+shift+v"] },
  { id: "thread.tag", label: N_("Tag"), group: "Conversation", keys: "l" },
  { id: "thread.read", label: N_("Mark as read"), group: "Conversation", keys: "shift+i", outlook: ["mod+q"] },
  { id: "thread.unread", label: N_("Mark as unread"), group: "Conversation", keys: "shift+u", outlook: ["mod+u"] },
  { id: "app.undo", label: N_("Undo the last action"), group: "Conversation", keys: "z", alt: ["mod+z"], outlook: ["mod+z"] },
  { id: "thread.reply", label: N_("Reply"), group: "Compose", keys: "r", outlook: ["mod+r"] },
  { id: "thread.replyAll", label: N_("Reply all"), group: "Compose", keys: "a", outlook: ["mod+shift+r"] },
  // ⌘F stays the browser's Find on a Mac.
  { id: "thread.forward", label: N_("Forward"), group: "Compose", keys: "f", outlook: ["mod+f"], outlookMac: ["mod+shift+f"] },
  { id: "compose.new", label: N_("New message"), group: "Compose", keys: "c", outlook: ["mod+n"] },
  { id: "compose.send", label: N_("Send"), group: "Compose", keys: "mod+enter", global: true, rebindable: false, outlook: ["mod+enter"] },
  { id: "go.inbox", label: N_("Go to Inbox"), group: "Go to", keys: "g i", outlook: ["mod+shift+i"] },
  { id: "go.starred", label: N_("Go to Starred"), group: "Go to", keys: "g s" },
  { id: "go.snoozed", label: N_("Go to Snoozed"), group: "Go to", keys: "g z" },
  { id: "go.sent", label: N_("Go to Sent"), group: "Go to", keys: "g t" },
  { id: "go.drafts", label: N_("Go to Drafts"), group: "Go to", keys: "g d" },
  { id: "go.archive", label: N_("Go to Archive"), group: "Go to", keys: "g e" },
  { id: "go.all", label: N_("Go to All mail"), group: "Go to", keys: "g a" },
  { id: "go.settings", label: N_("Open settings"), group: "Go to", keys: "g ," },
  { id: "app.palette", label: N_("Command palette"), group: "App", keys: "mod+k", global: true, outlook: ["mod+k"] },
  { id: "app.help", label: N_("Keyboard shortcuts"), group: "App", keys: "?", outlook: ["f1"] },
  // "." sits on the same key on every keyboard layout; "\" needs Option or AltGr on many.
  { id: "app.sidebar", label: N_("Show or hide the sidebar"), group: "App", keys: "mod+.", alt: ["mod+\\"], outlook: ["mod+."] },
  // Text size of messages; the browser's own zoom (⌘+ / Ctrl+) stays the browser's.
  { id: "view.textBigger", label: N_("Bigger text"), group: "App", keys: "+", alt: ["="] },
  { id: "view.textSmaller", label: N_("Smaller text"), group: "App", keys: "-" },
  { id: "view.textReset", label: N_("Reset text size"), group: "App", keys: "0" },
];

/** The keys an action has in a set before the user's own: all of them, the shown one first. */
export function defaultKeys(s: ShortcutDef, set: ShortcutSet = "default", mac: boolean = isMac): string[] {
  if (set === "outlook") return (mac && s.outlookMac) || s.outlook || [];
  if (s.outlookOnly) return [];
  return [s.keys, ...(s.alt ?? [])].filter(Boolean);
}

/** The shortcut sets offered in Settings. */
export const SHORTCUT_SETS: ReadonlyArray<{ value: ShortcutSet; label: string }> = [
  { value: "default", label: N_("Gmail") },
  { value: "outlook", label: N_("Outlook") },
  { value: "off", label: N_("Off") },
];

/** Keys that always do the same thing and can't be changed; listed in the help so they can be found. */
export const FIXED_KEYS: Array<{ id: string; label: string; group: ShortcutGroup; keys: string }> = [
  { id: "fixed.enter", label: N_("Open the highlighted conversation"), group: "Navigation", keys: "enter" },
  { id: "fixed.esc", label: N_("Clear the selection, then close the conversation"), group: "Navigation", keys: "esc" },
  // 1 to 9: shown as one row; any digit is taken (see findConflict).
  { id: "fixed.tags", label: N_("Add or remove the 1st to 9th tag"), group: "Conversation", keys: "1" },
];

export const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

type KeyLike = Pick<KeyboardEvent, "key" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey"> & { getModifierState?: (key: string) => boolean };

/**
 * Normalize a KeyboardEvent to a combo string like "shift+i", "mod+k", "#".
 * A character that a layout only reaches through Shift, Option or AltGr ("#", "\", "?") is its
 * own key: the modifier used to type it is not part of the combo, so "mod+\" works the same on
 * a US keyboard (⌘\) and a German one (⌘⌥⇧7).
 */
export function eventCombo(e: KeyLike, mac: boolean = isMac): string {
  let key = e.key;
  if (key === " ") key = "space";
  key = key.toLowerCase();
  if (key === "escape") key = "esc";
  const isLetter = /^[a-z]$/.test(key);
  const isChar = key.length === 1;
  const typedChar = isChar && !/^[a-z0-9]$/.test(key);
  const altGr = !mac && !!e.getModifierState?.("AltGraph");
  const parts: string[] = [];
  const mod = mac ? e.metaKey : e.ctrlKey;
  if (mod && !(altGr && typedChar)) parts.push("mod");
  if (e.altKey && !typedChar && !altGr) parts.push("alt");
  // Shifted punctuation (#, !, ?) is its own key; only record shift for letters/named keys.
  if (e.shiftKey && (isLetter || !isChar)) parts.push("shift");
  parts.push(key);
  return parts.join("+");
}

/** Split "g i" into steps; each step is a combo. */
export function steps(keys: string): string[] {
  return keys.trim().split(/\s+/).filter(Boolean);
}

/**
 * The key shown for each action (the user's own, else the set's first): id → keys, "" when the
 * action has none. The user's own bindings apply on top of either set.
 */
export function resolveBindings(custom: Record<string, string> = {}, set: ShortcutSet = "default", mac: boolean = isMac): Map<string, string> {
  const m = new Map<string, string>();
  for (const s of SHORTCUTS) {
    if (s.outlookOnly && set !== "outlook") continue;
    m.set(s.id, custom[s.id] ?? defaultKeys(s, set, mac)[0] ?? "");
  }
  return m;
}

/** Every active key binding, extra default keys included: [action id, keys] pairs for the matcher. */
export function resolveAllBindings(custom: Record<string, string> = {}, set: ShortcutSet = "default", mac: boolean = isMac): Array<[string, string]> {
  const out: Array<[string, string]> = [];
  for (const s of SHORTCUTS) {
    if (s.outlookOnly && set !== "outlook") continue;
    const own = custom[s.id];
    if (own !== undefined) {
      if (own) out.push([s.id, own]);
      continue;
    }
    for (const k of defaultKeys(s, set, mac)) out.push([s.id, k]);
  }
  return out;
}

/** Two bindings can't both work when they are equal or one is the first step of the other. */
export function keysCollide(a: string, b: string): boolean {
  if (!a || !b) return false;
  if (a === b) return true;
  const sa = steps(a);
  const sb = steps(b);
  return sa[0] === sb[0] && (sa.length === 1 || sb.length === 1);
}

/**
 * The action that already uses `keys` (or blocks it), other than `id`. Returns its id, the id of
 * a fixed key ("fixed.enter"), or null when the keys are free.
 */
export function findConflict(id: string, keys: string, custom: Record<string, string> = {}, set: ShortcutSet = "default"): string | null {
  if (!keys) return null;
  for (const f of FIXED_KEYS) if (keysCollide(f.keys, keys)) return f.id;
  if (set !== "off" && /^[1-9]$/.test(steps(keys)[0] ?? "")) return "fixed.tags";
  for (const [other, bound] of resolveAllBindings(custom, set)) {
    if (other !== id && keysCollide(bound, keys)) return other;
  }
  return null;
}

/** Label of an action id (including fixed keys), for conflict messages. */
export function shortcutLabel(id: string): string {
  return SHORTCUTS.find((s) => s.id === id)?.label ?? FIXED_KEYS.find((s) => s.id === id)?.label ?? id;
}

/** Keycap text. Only words are translated: symbols and letters are the same everywhere. */
function keyLabel(k: string): string | undefined {
  switch (k) {
    case "mod":
      return isMac ? "⌘" : t("Ctrl");
    case "ctrl":
      return isMac ? "⌃" : t("Ctrl");
    case "shift":
      return isMac ? "⇧" : t("Shift");
    case "alt":
      return isMac ? "⌥" : t("Alt");
    case "enter":
      return "↵";
    case "esc":
      return t("Esc");
    case "arrowup":
      return "↑";
    case "arrowdown":
      return "↓";
    case "arrowleft":
      return "←";
    case "arrowright":
      return "→";
    case "backspace":
      return "⌫";
    case "delete":
      return isMac ? "⌦" : t("Del");
    case "insert":
      return t("Ins");
    case "space":
      return t("Space");
    default:
      return undefined;
  }
}

/** Display tokens for a combo: "mod+k" → ["⌘", "K"]; "g i" → ["G", "then", "I"]. */
export function formatKeys(keys: string): string[][] {
  return steps(keys).map((step) =>
    // "mod++" is ⌘ and "+": split on the separators only, keeping a trailing "+" as the key.
    (step === "+" ? ["+"] : step.endsWith("++") ? [...step.slice(0, -2).split("+"), "+"] : step.split("+")).map((k) => keyLabel(k) ?? (k.length === 1 ? k.toUpperCase() : k.charAt(0).toUpperCase() + k.slice(1))),
  );
}

export function isTypingTarget(el: EventTarget | null): boolean {
  if (typeof HTMLElement === "undefined" || !(el instanceof HTMLElement)) return false;
  if (el.isContentEditable) return true;
  const tag = el.tagName;
  if (tag === "TEXTAREA" || tag === "SELECT") return true;
  if (tag === "INPUT") {
    const type = (el as HTMLInputElement).type;
    return !["checkbox", "radio", "button", "submit", "range", "color"].includes(type);
  }
  return false;
}

/** Stateful matcher for single combos and two-step sequences. */
export class SequenceMatcher {
  private pending: string | null = null;
  private timer: ReturnType<typeof setTimeout> | null = null;

  constructor(private timeoutMs = 900) {}

  /**
   * Returns the matched action id, "pending" when the first step of a sequence matched, or null.
   * `bindings` is a Map of id → keys or a list of [id, keys] pairs (an action may have several).
   */
  match(combo: string, bindings: Iterable<[string, string]>, allow: (id: string, keys: string) => boolean): string | "pending" | null {
    const candidates = [...bindings].filter(([id, keys]) => !!keys && allow(id, keys));
    if (this.pending) {
      const seq = `${this.pending} ${combo}`;
      this.reset();
      const hit = candidates.find(([, keys]) => keys === seq);
      if (hit) return hit[0];
    }
    const single = candidates.find(([, keys]) => keys === combo);
    const startsSeq = candidates.some(([, keys]) => steps(keys).length > 1 && steps(keys)[0] === combo);
    if (startsSeq) {
      this.pending = combo;
      this.timer = setTimeout(() => this.reset(), this.timeoutMs);
      return "pending";
    }
    return single ? single[0] : null;
  }

  reset(): void {
    this.pending = null;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
  }
}

/** Keys that only modify others; pressing one alone records nothing. */
export const MODIFIER_KEYS = ["Shift", "Meta", "Control", "Alt", "AltGraph", "CapsLock", "OS", "Hyper", "Super", "Fn"];

export type RecorderResult = { kind: "cancel" } | { kind: "wait"; first: string } | { kind: "done"; keys: string };

/**
 * Shortcut recorder, one key at a time. Any plain key may start a two-key sequence ("g i",
 * "t r"): after the first key the recorder waits for a second one (the caller finishes with the
 * first key alone when none follows). Combos with ⌘/Ctrl/Alt are complete at once. Esc cancels.
 */
export function recordStep(first: string | null, combo: string): RecorderResult {
  if (combo === "esc") return { kind: "cancel" };
  if (first) return { kind: "done", keys: `${first} ${combo}` };
  if (/(^|\+)(mod|alt)\+/.test(combo) || combo === "enter") return { kind: "done", keys: combo };
  return { kind: "wait", first: combo };
}
