/**
 * The "quick compose from anywhere" shortcut: off unless the user turns it on,
 * theirs to choose, and never one the operating system (or typing) needs.
 * Used by the main process, the options page and `node --test`.
 *
 * Accelerators are Electron's ("Control+Alt+Command+M"); modifiers are
 * normalised to Control, Alt, Shift, Command (macOS) and Super (elsewhere).
 */

import { tr } from "./i18n.ts";

export type ShortcutPlatform = "darwin" | "win32" | "linux";

export interface ParsedShortcut {
  ctrl: boolean;
  alt: boolean;
  shift: boolean;
  /** Command on macOS, the Windows/Super key elsewhere. */
  meta: boolean;
  /** The non-modifier key, as Electron names it ("M", "F5", "Space", "Up", …). */
  key: string;
}

const MODIFIER_NAMES: Record<string, keyof Omit<ParsedShortcut, "key"> | "cmdorctrl"> = {
  control: "ctrl",
  ctrl: "ctrl",
  alt: "alt",
  option: "alt",
  altgr: "alt",
  shift: "shift",
  command: "meta",
  cmd: "meta",
  super: "meta",
  meta: "meta",
  commandorcontrol: "cmdorctrl",
  cmdorctrl: "cmdorctrl",
};

const NAMED_KEYS = new Set([
  "Space", "Tab", "Backspace", "Delete", "Insert", "Return", "Enter", "Up", "Down", "Left", "Right", "Home", "End", "PageUp", "PageDown", "Escape", "Esc", "Plus",
  ...Array.from({ length: 24 }, (_, i) => `F${i + 1}`),
]);

function normalKey(raw: string): string | null {
  const k = raw.trim();
  if (!k) return null;
  if (k.length === 1) return /[\x21-\x7e]/.test(k) ? k.toUpperCase() : null;
  const named = [...NAMED_KEYS].find((n) => n.toLowerCase() === k.toLowerCase());
  if (!named) return null;
  if (named === "Enter") return "Return";
  if (named === "Esc") return "Escape";
  return named;
}

/** Parses an Electron accelerator; null when it isn't one (or has no real key). */
export function parseShortcut(accelerator: string, platform: ShortcutPlatform): ParsedShortcut | null {
  if (typeof accelerator !== "string" || accelerator.length > 64) return null;
  // "Control++" would split badly; Electron spells that key "Plus".
  const parts = accelerator.split("+").map((p) => p.trim());
  if (parts.length < 1 || parts.some((p) => !p)) return null;
  const out: ParsedShortcut = { ctrl: false, alt: false, shift: false, meta: false, key: "" };
  for (const [i, part] of parts.entries()) {
    const mod = MODIFIER_NAMES[part.toLowerCase()];
    if (mod && i < parts.length - 1) {
      if (mod === "cmdorctrl") {
        if (platform === "darwin") out.meta = true;
        else out.ctrl = true;
      } else out[mod] = true;
      continue;
    }
    if (i !== parts.length - 1) return null;
    const key = normalKey(part);
    if (!key) return null;
    out.key = key;
  }
  return out.key ? out : null;
}

/** The canonical spelling Electron registers and the app stores. */
export function formatShortcut(s: ParsedShortcut, platform: ShortcutPlatform): string {
  const parts: string[] = [];
  if (s.ctrl) parts.push("Control");
  if (s.alt) parts.push("Alt");
  if (s.shift) parts.push("Shift");
  if (s.meta) parts.push(platform === "darwin" ? "Command" : "Super");
  parts.push(s.key);
  return parts.join("+");
}

/** How a person reads it: "⌃⌥⌘M" on a Mac, "Alt+Shift+M" elsewhere. */
export function displayShortcut(accelerator: string, platform: ShortcutPlatform): string {
  const s = parseShortcut(accelerator, platform);
  if (!s) return accelerator;
  const keyNames: Record<string, string> = { Up: "↑", Down: "↓", Left: "←", Right: "→", Return: "↩", Plus: "+" };
  const key = keyNames[s.key] ?? s.key;
  if (platform === "darwin") return `${s.ctrl ? "⌃" : ""}${s.alt ? "⌥" : ""}${s.shift ? "⇧" : ""}${s.meta ? "⌘" : ""}${key}`;
  const parts: string[] = [];
  if (s.ctrl) parts.push(tr("Ctrl"));
  if (s.alt) parts.push("Alt");
  if (s.shift) parts.push(tr("Shift"));
  if (s.meta) parts.push(platform === "win32" ? "Win" : "Super");
  parts.push(key);
  return parts.join("+");
}

function sig(s: ParsedShortcut): string {
  return `${s.ctrl ? "C" : ""}${s.alt ? "A" : ""}${s.shift ? "S" : ""}${s.meta ? "M" : ""}+${s.key}`;
}

/** Shortcuts the system itself uses everywhere (signature form, see sig()). */
const SYSTEM: Record<ShortcutPlatform, ReadonlySet<string>> = {
  darwin: new Set([
    "AM+M", // Minimize All
    "AM+H", // Hide Others
    "AM+D", // show/hide the Dock
    "AM+W", // Close All
    "AM+Escape", // Force Quit
    "AM+Space", // Finder search window
    "AM+F5", // accessibility options
    "AM+8", // zoom
    "AM+T", // toolbar
    "CM+Space", // character viewer
    "CM+Q", // lock screen
    "CM+F", // full screen
    "CM+D", // look up
    "CM+N", // Finder: new folder with selection
    "SM+3", "SM+4", "SM+5", "SM+6", // screenshots
    "CSM+3", "CSM+4", // screenshots to the clipboard
    "SM+Q", // log out
    "ASM+Q",
    "SM+/", // Help menu
    "CA+Space", // input sources
    "C+Up", "C+Down", "C+Left", "C+Right", // Mission Control, Spaces
    "C+Space", // input sources
  ]),
  win32: new Set([
    "CA+Delete", // security screen
    "CS+Escape", // Task Manager
    "A+Tab", "AS+Tab", "A+Escape", "A+F4", "A+Space",
    "C+Escape", // Start
  ]),
  linux: new Set([
    "CA+Delete", "CA+Backspace", "CA+T", "CA+L", "CA+D",
    "CA+Up", "CA+Down", "CA+Left", "CA+Right", // workspaces
    "A+Tab", "AS+Tab", "A+F4", "A+F2", "A+Space", "A+Escape",
  ]),
};

export type ShortcutVerdict = { ok: true; accelerator: string } | { ok: false; reason: string };

/**
 * Whether `accelerator` may be registered for the whole computer. Rules:
 * - two modifiers besides Shift, or one with a function key (a single
 *   modifier + letter is some app's Copy, Save or Bold everywhere);
 * - nothing the system uses (Minimize All, screenshots, switching apps, …);
 * - on Windows no Ctrl+Alt+character: that is how AltGr types µ, @, € and so on;
 * - on Linux no Ctrl+Alt function keys (virtual consoles);
 * - none of the app's own menu shortcuts (`appShortcuts`), which a global one would take over.
 */
export function checkGlobalShortcut(accelerator: string, platform: ShortcutPlatform, appShortcuts: readonly string[] = []): ShortcutVerdict {
  const s = parseShortcut(accelerator, platform);
  if (!s) return { ok: false, reason: tr("Press a key together with at least two of Ctrl, Alt, Shift and the Command or Windows key.") };
  const strong = Number(s.ctrl) + Number(s.alt) + Number(s.meta);
  const isFunctionKey = /^F\d{1,2}$/.test(s.key);
  if (strong === 0) return { ok: false, reason: tr("Add Ctrl, Alt or the Command or Windows key: this shortcut works in every app, so it can't be a key you type.") };
  if (platform !== "darwin" && s.meta) return { ok: false, reason: tr("Shortcuts with the Windows key belong to the system. Choose another one.") };
  if (strong + Number(s.shift) < 2 && !isFunctionKey) {
    return { ok: false, reason: tr("Use at least two of Ctrl, Alt, Shift and Command: with one, this would take over a shortcut other apps use.") };
  }
  if (SYSTEM[platform].has(sig(s))) return { ok: false, reason: tr("Your computer already uses this shortcut. Choose another one.") };
  // A shortcut for the whole computer wins over Postern's own menu: it would take Reply All, Forward, … away.
  if (appShortcuts.some((a) => {
    const t = parseShortcut(a, platform);
    return !!t && sig(t) === sig(s);
  })) {
    return { ok: false, reason: tr("Postern's own menus already use this shortcut. Choose another one.") };
  }
  if (platform === "win32" && s.ctrl && s.alt && !isFunctionKey && s.key.length === 1) {
    return { ok: false, reason: tr("Ctrl+Alt with a letter or number is how Windows types characters like µ, @ or € (AltGr). Choose another one.") };
  }
  if (platform === "linux" && s.ctrl && s.alt && isFunctionKey) return { ok: false, reason: tr("Your computer already uses this shortcut. Choose another one.") };
  if (["Tab", "Escape", "Backspace", "Delete", "Return"].includes(s.key) && strong + Number(s.shift) < 3) {
    return { ok: false, reason: tr("Your computer or other apps already use this shortcut. Choose another one.") };
  }
  return { ok: true, accelerator: formatShortcut(s, platform) };
}

/** What the options page suggests when quick compose is switched on for the first time. */
export function suggestedGlobalShortcut(platform: ShortcutPlatform): string {
  return platform === "darwin" ? "Control+Alt+Command+M" : "Alt+Shift+M";
}

export interface KeyLike {
  key: string;
  code: string;
  ctrlKey: boolean;
  altKey: boolean;
  shiftKey: boolean;
  metaKey: boolean;
}

const CODE_KEYS: Record<string, string> = {
  Space: "Space",
  ArrowUp: "Up",
  ArrowDown: "Down",
  ArrowLeft: "Left",
  ArrowRight: "Right",
  Enter: "Return",
  NumpadEnter: "Return",
  Escape: "Escape",
  Tab: "Tab",
  Backspace: "Backspace",
  Delete: "Delete",
  Insert: "Insert",
  Home: "Home",
  End: "End",
  PageUp: "PageUp",
  PageDown: "PageDown",
};

/**
 * The accelerator for a pressed key combination, or null while only modifiers
 * are down. Letters and digits come from the physical key (`code`), so Alt
 * combinations that would type "µ" still read as the key that was pressed.
 */
export function shortcutFromKeyEvent(e: KeyLike, platform: ShortcutPlatform): string | null {
  let key: string | null = null;
  const letter = /^Key([A-Z])$/.exec(e.code);
  const digit = /^Digit(\d)$/.exec(e.code);
  if (letter) key = letter[1]!;
  else if (digit) key = digit[1]!;
  else if (/^F\d{1,2}$/.test(e.code)) key = e.code;
  else if (CODE_KEYS[e.code]) key = CODE_KEYS[e.code]!;
  else if (e.key.length === 1 && /[\x21-\x7e]/.test(e.key) && e.key !== "+") key = e.key.toUpperCase();
  if (!key) return null;
  return formatShortcut({ ctrl: e.ctrlKey, alt: e.altKey, shift: e.shiftKey, meta: e.metaKey, key }, platform);
}
