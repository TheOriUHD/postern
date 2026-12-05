/**
 * Decisions of the shell that don't need Electron (unit-tested with
 * `node --test` straight from the source): what waits for a page and for how
 * long, what happens to windows when Postern restarts behind them, where a
 * new window goes, what a download is called, and so on.
 */

// ── messages waiting for a page (main side) ─────────────────────────────

export interface Queued<T> {
  value: T;
  at: number;
}

/** How long a mailto: link waits for a window to finish loading. */
export const MAILTO_WAIT_MS = 2 * 60_000;
/** How long a mailto: link waits for the user to connect or sign in. */
export const MAILTO_CONNECT_WAIT_MS = 15 * 60_000;
/** How long a clicked notification waits for its window to finish loading. */
export const NOTIFICATION_CLICK_WAIT_MS = 30_000;

/** Adds to a waiting list, keeping only the newest `max`. */
export function enqueue<T>(queue: Queued<T>[], value: T, now: number, max: number): void {
  queue.push({ value, at: now });
  while (queue.length > max) queue.shift();
}

/** Empties a waiting list and returns what is still fresh, oldest first. */
export function takeFresh<T>(queue: Queued<T>[], now: number, ttlMs: number): T[] {
  const fresh = queue.filter((q) => now - q.at <= ttlMs).map((q) => q.value);
  queue.length = 0;
  return fresh;
}

// ── quitting ────────────────────────────────────────────────────────────

/**
 * "window-all-closed": quit on Windows and Linux, but not while the app is
 * swapping its windows (signing out, switching Hubs), when for a moment none
 * is open.
 */
export function quitWhenAllWindowsClosed(o: { platform: string; transitioning: boolean }): boolean {
  return o.platform !== "darwin" && !o.transitioning;
}

/**
 * Closing the main window: hide it (the app keeps running for notifications)
 * or really close it. macOS always hides; elsewhere only when the user wants
 * that and something can bring the window back.
 */
export function hideOnClose(o: { platform: string; quitting: boolean; trayAvailable: boolean; keepRunning: boolean }): boolean {
  if (o.quitting) return false;
  if (o.platform === "darwin") return true;
  return o.keepRunning && o.trayAvailable;
}

// ── restart behind open windows ─────────────────────────────────────────

export type ReattachAction = "leave" | "reload" | "move";

/**
 * What to do with one window after Postern's background process came back:
 * - same address, session still valid, window on an app page → leave it alone
 *   (the web app reconnects by itself; nothing the user sees is lost);
 * - same address but the session is gone, or the window shows the
 *   "restarting" page → reload it where it was;
 * - another address → move it to the same place there.
 */
export function reattachAction(o: { sameOrigin: boolean; sessionOk: boolean; onAppPage: boolean }): ReattachAction {
  if (!o.sameOrigin) return "move";
  return o.sessionOk && o.onAppPage ? "leave" : "reload";
}

function parse(url: string): URL | null {
  try {
    return new URL(url);
  } catch {
    return null;
  }
}

/**
 * Where a window should load after a restart: the page it was on, on the new
 * origin. `currentUrl` is an app page on the old origin, or one of the app's
 * own pages carrying the page to return to in `?url=`. Anything else: the root.
 */
export function retarget(currentUrl: string, oldOrigin: string | null, newOrigin: string, localOrigin: string): string {
  const root = `${newOrigin}/`;
  let u = parse(currentUrl);
  if (u && u.protocol + "//" + u.host === localOrigin) {
    const back = u.searchParams.get("url");
    u = back ? parse(back) : null;
  }
  if (!u || u.origin === "null") return root;
  if (u.origin !== oldOrigin && u.origin !== newOrigin) return root;
  // Never carry a one-time sign-in address along.
  if (u.pathname.startsWith("/api/")) return root;
  return `${newOrigin}${u.pathname}${u.search}${u.hash}`;
}

/** The part of an app URL worth reopening at the next launch ("/mail/…", "/settings/…"), or null. */
export function restorableRoute(url: string, origin: string | null): string | null {
  const u = parse(url);
  if (!u || !origin || u.origin !== origin) return null;
  if (!/^\/(mail|settings)(\/|$)/.test(u.pathname)) return null;
  const route = u.pathname + u.search;
  return route.length <= 512 ? route : null;
}

// ── window placement ────────────────────────────────────────────────────

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** True when at least `minW`×`minH` of `r` lies inside one of the work areas. */
export function overlapsDisplay(r: Rect, workAreas: readonly Rect[], minW = 120, minH = 80): boolean {
  return workAreas.some((a) => {
    const x = Math.max(a.x, r.x);
    const y = Math.max(a.y, r.y);
    const w = Math.min(a.x + a.width, r.x + r.width) - x;
    const h = Math.min(a.y + a.height, r.y + r.height) - y;
    return w >= minW && h >= minH;
  });
}

/**
 * Bounds for another window: offset from `from` so title bars stay visible,
 * wrapping back to the top-left of the work area when it would leave it.
 */
export function cascadeBounds(from: Rect | null, size: { width: number; height: number }, workArea: Rect, step = 28): Rect {
  const width = Math.min(size.width, workArea.width);
  const height = Math.min(size.height, workArea.height);
  if (!from) {
    return {
      x: Math.round(workArea.x + (workArea.width - width) / 2),
      y: Math.round(workArea.y + (workArea.height - height) / 2),
      width,
      height,
    };
  }
  let x = from.x + step;
  let y = from.y + step;
  if (x + width > workArea.x + workArea.width) x = workArea.x + step;
  if (y + height > workArea.y + workArea.height) y = workArea.y + step;
  x = Math.max(workArea.x, Math.min(x, workArea.x + workArea.width - width));
  y = Math.max(workArea.y, Math.min(y, workArea.y + workArea.height - height));
  return { x, y, width, height };
}

// ── zoom ────────────────────────────────────────────────────────────────

export const ZOOM_MIN = -3;
export const ZOOM_MAX = 5;

/** Chromium zoom levels (0 = 100 %, each step ×1.2), kept in a sensible range and on half steps. */
export function clampZoom(level: unknown): number {
  if (typeof level !== "number" || !Number.isFinite(level)) return 0;
  return Math.max(ZOOM_MIN, Math.min(ZOOM_MAX, Math.round(level * 2) / 2));
}

export function stepZoom(level: number, direction: 1 | -1): number {
  return clampZoom(clampZoom(level) + direction * 0.5);
}

// ── downloads ───────────────────────────────────────────────────────────

/** A file name that is safe on every platform (no path parts, no reserved characters). */
export function safeFileName(name: string, fallback = "download"): string {
  let n = String(name ?? "")
    .replace(/[\\/]/g, "_")
    // eslint-disable-next-line no-control-regex
    .replace(/[\x00-\x1f<>:"|?*\x7f]/g, "_")
    // Direction overrides make "photo\u202Egpj.exe" read as "photoexe.jpg": never part of a name.
    .replace(/[\u200e\u200f\u202a-\u202e\u2066-\u2069]/g, "")
    .replace(/^\.+/, "")
    .replace(/[. ]+$/, "")
    .trim();
  if (/^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\.|$)/i.test(n)) n = `_${n}`;
  if (n.length > 180) {
    const dot = n.lastIndexOf(".");
    const ext = dot > 0 && n.length - dot <= 16 ? n.slice(dot) : "";
    n = n.slice(0, 180 - ext.length) + ext;
  }
  return n || fallback;
}

/** "report.pdf" → "report (2).pdf" … until `taken` says the name is free. */
export function uniqueName(name: string, taken: (candidate: string) => boolean): string {
  if (!taken(name)) return name;
  const dot = name.lastIndexOf(".");
  const base = dot > 0 ? name.slice(0, dot) : name;
  const ext = dot > 0 ? name.slice(dot) : "";
  for (let i = 2; i < 10_000; i++) {
    const candidate = `${base} (${i})${ext}`;
    if (!taken(candidate)) return candidate;
  }
  return `${base} (${Date.now()})${ext}`;
}

/**
 * The only kinds of file Postern opens straight away from a mail: documents, pictures, sound and
 * video. Everything else (programs, scripts, installers, shortcuts, web pages, macro documents, and
 * any type not listed here) is only shown in its folder. An allowlist: a new dangerous type the
 * system learns about later is "unknown", so it is shown, not opened.
 */
const OPEN_DIRECTLY = new Set([
  "pdf", "txt", "text", "md", "csv", "tsv", "log", "rtf",
  "png", "jpg", "jpeg", "gif", "webp", "heic", "heif", "bmp", "tif", "tiff", "avif",
  "doc", "docx", "xls", "xlsx", "ppt", "pptx", "odt", "ods", "odp", "pages", "numbers", "key",
  "mp3", "m4a", "wav", "aac", "flac", "ogg", "opus", "mp4", "m4v", "mov", "webm",
  "ics", "vcf", "zip",
]);

/** Files Postern shows in their folder instead of opening straight away (anything that isn't a plain document or media file). */
export function riskyToOpen(filename: string): boolean {
  const name = String(filename ?? "").trim().toLowerCase();
  const dot = name.lastIndexOf(".");
  if (dot <= 0 || dot === name.length - 1) return true; // no extension: the system would guess
  return !OPEN_DIRECTLY.has(name.slice(dot + 1));
}

// ── mail kept on this computer ──────────────────────────────────────────

/** The shape of a Hub's folder name under <userData>/engine (direct-policy hubIdFor: "<host>[-port]-<hash8>"). */
const HUB_DIR_NAME = /^[A-Za-z0-9._-]{1,80}-[0-9a-f]{8}$/;

/**
 * The folder that may be deleted for a Hub's local mail: `name` directly inside `root`, nothing
 * else. Null for an empty root, a name that isn't a Hub folder name, or anything that would resolve
 * outside `root` (the caller still refuses to follow a symbolic link at that path).
 */
export function hubDataDirIn(root: string, name: string, pathApi: { resolve: (...p: string[]) => string; dirname: (p: string) => string; isAbsolute: (p: string) => boolean }): string | null {
  if (typeof root !== "string" || !root || !pathApi.isAbsolute(root)) return null;
  if (typeof name !== "string" || !HUB_DIR_NAME.test(name) || /^\.+$/.test(name.split("-")[0] ?? "")) return null;
  const base = pathApi.resolve(root);
  const dir = pathApi.resolve(base, name);
  return pathApi.dirname(dir) === base && dir !== base ? dir : null;
}

// ── a busy port at start ────────────────────────────────────────────────

/**
 * The remembered port is busy at start. Never kill anything to get it back:
 * - it isn't Postern's mail process for this Hub → use another port this time;
 * - it is, and it went away while waiting (an earlier run that died) → use the remembered port;
 * - it is, and it is still there → don't start: a second process would work on the same data folder.
 */
export function busyPortPlan(o: { answersAsOurs: boolean; freed: boolean }): "reuse" | "other-port" | "refuse" {
  if (!o.answersAsOurs) return "other-port";
  return o.freed ? "reuse" : "refuse";
}

// ── notifications ───────────────────────────────────────────────────────

/** A second request for the same notification within this time is the same mail announced by another window. */
export const NOTIFICATION_REPEAT_MS = 30_000;

/**
 * One banner per mail: not while one of the app's windows has focus (it shows
 * the message itself), and not twice when several windows announce it.
 */
export function notificationDecision(o: { id: string; now: number; shownAt: ReadonlyMap<string, number>; appFocused: boolean }): "show" | "duplicate" | "focused" {
  if (o.appFocused) return "focused";
  const last = o.shownAt.get(o.id);
  if (last !== undefined && o.now - last < NOTIFICATION_REPEAT_MS) return "duplicate";
  return "show";
}

// ── colours ─────────────────────────────────────────────────────────────

/** The web app's own canvas colours (apps/web/src/styles/tokens.css): windows open in exactly these. */
export const CANVAS = { light: "#eaebee", dark: "#0e0f12" } as const;

export function isHexColor(s: unknown): s is string {
  return typeof s === "string" && /^#[0-9a-f]{6}$/i.test(s);
}

export function isDarkColor(hex: string): boolean {
  const n = parseInt(hex.slice(1), 16);
  const r = (n >> 16) & 255;
  const g = (n >> 8) & 255;
  const b = n & 255;
  return 0.2126 * r + 0.7152 * g + 0.0722 * b < 128;
}

/**
 * The colour a window is created with: the one the web app last painted for
 * this appearance (its theme-color), else the canvas colour.
 */
export function backingColor(dark: boolean, remembered?: { light?: string; dark?: string } | null): string {
  const r = dark ? remembered?.dark : remembered?.light;
  return isHexColor(r) && isDarkColor(r) === dark ? r : dark ? CANVAS.dark : CANVAS.light;
}

export type ThemeChoice = "system" | "light" | "dark";

export function themeChoice(v: unknown): ThemeChoice {
  return v === "light" || v === "dark" ? v : "system";
}

// ── the app's port on this computer ─────────────────────────────────────

/**
 * Which port to remember for the next launch. The web app's storage belongs
 * to its address, so the remembered port must only change when there was none:
 * a busy port means "use another one this time", not "move for good".
 */
export function portToRemember(o: { remembered: number; used: number; rememberedWasBusy: boolean }): number {
  if (!o.remembered) return o.used;
  if (o.rememberedWasBusy) return o.remembered;
  return o.used || o.remembered;
}

// ── versions ────────────────────────────────────────────────────────────

/** True when release `latest` ("v1.4.0", "1.4.0-beta.2") is newer than `current`. A pre-release is older than its release. */
export function isNewerVersion(latest: string, current: string): boolean {
  const parse = (v: string): { nums: number[]; pre: string } | null => {
    const m = /^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+.*)?$/.exec(v.trim());
    return m ? { nums: [Number(m[1]), Number(m[2]), Number(m[3])], pre: m[4] ?? "" } : null;
  };
  const a = parse(latest);
  const b = parse(current);
  if (!a || !b) return false;
  for (let i = 0; i < 3; i++) {
    if (a.nums[i]! !== b.nums[i]!) return a.nums[i]! > b.nums[i]!;
  }
  if (a.pre === b.pre) return false;
  if (!a.pre) return true; // 1.2.0 is newer than 1.2.0-beta
  if (!b.pre) return false;
  return a.pre.localeCompare(b.pre, "en", { numeric: true }) > 0;
}

/** "https://github.com/owner/repo" → "owner/repo" (null for anything else). */
export function githubRepo(homepage: string): string | null {
  const m = /^https:\/\/github\.com\/([\w.-]+)\/([\w.-]+?)(?:\.git)?\/?$/.exec(homepage.trim());
  return m ? `${m[1]}/${m[2]}` : null;
}

// ── menu items contributed by the web app ───────────────────────────────

export interface MenuCommandInput {
  id: string;
  label: string;
  menu: "message" | "go" | "view";
  accelerator?: string;
  enabled?: boolean;
  separatorBefore?: boolean;
}

/** "cmdorctrl+shift+a" style key for comparing accelerators, or null when it isn't one. */
export function acceleratorKey(accelerator: string): string | null {
  if (typeof accelerator !== "string" || !accelerator || accelerator.length > 40) return null;
  const parts = accelerator.split("+").map((p) => p.trim().toLowerCase());
  if (parts.some((p) => !p)) return null;
  const key = parts.pop()!;
  if (!/^([a-z0-9]|f\d{1,2}|[,.\/;'\[\]\\=`-]|plus|space|tab|backspace|delete|return|enter|up|down|left|right|home|end|pageup|pagedown|escape|esc)$/.test(key)) return null;
  const mods = new Set<string>();
  for (const p of parts) {
    if (p === "commandorcontrol" || p === "cmdorctrl" || p === "command" || p === "cmd" || p === "control" || p === "ctrl") mods.add("mod");
    else if (p === "alt" || p === "option") mods.add("alt");
    else if (p === "shift") mods.add("shift");
    else return null;
  }
  return `${[...mods].sort().join("+")}+${key === "enter" ? "return" : key === "esc" ? "escape" : key}`;
}

/**
 * What the web app may put in the native menu: a bounded list of plain items.
 * An accelerator that isn't valid, has no modifier, or is already used by a
 * fixed menu item (or an earlier entry) is dropped; the item stays.
 */
export function sanitizeMenuCommands(input: unknown, taken: readonly string[]): MenuCommandInput[] {
  if (!Array.isArray(input)) return [];
  const used = new Set(taken.map((a) => acceleratorKey(a)).filter((k): k is string => !!k));
  const ids = new Set<string>();
  const out: MenuCommandInput[] = [];
  for (const raw of input.slice(0, 60)) {
    if (!raw || typeof raw !== "object") continue;
    const o = raw as Record<string, unknown>;
    if (typeof o.id !== "string" || !/^[\w.:-]{1,64}$/.test(o.id) || ids.has(o.id)) continue;
    if (typeof o.label !== "string" || !o.label.trim() || o.label.length > 60) continue;
    if (o.menu !== "message" && o.menu !== "go" && o.menu !== "view") continue;
    const item: MenuCommandInput = { id: o.id, label: o.label.trim(), menu: o.menu };
    if (typeof o.accelerator === "string") {
      const key = acceleratorKey(o.accelerator);
      // A bare key would be taken away from typing; only chords with Cmd/Ctrl or Alt count.
      if (key && /^(alt\+)?mod(\+shift)?\+|^alt\+(shift\+)?/.test(key) && !used.has(key)) {
        used.add(key);
        item.accelerator = o.accelerator;
      }
    }
    if (o.enabled === false) item.enabled = false;
    if (o.separatorBefore === true) item.separatorBefore = true;
    ids.add(o.id);
    out.push(item);
    if (out.length >= 40) break;
  }
  return out;
}

// ── macOS inset title bar ───────────────────────────────────────────────

/**
 * macOS app windows draw their window buttons (traffic lights) over the page. The pages leave
 * the top `height` px for dragging and keep content clear of the buttons (`buttonsWidth` from
 * the left edge); apps/web app.css and the shell's styles.css use the same numbers.
 */
export const TITLEBAR = { height: 38, buttonsWidth: 76, trafficLights: { x: 16, y: 12 } } as const;

/** Whether app windows on this platform use the inset title bar. Windows and Linux keep the system one. */
export function usesInsetTitleBar(platform: string): boolean {
  return platform === "darwin";
}

/** BrowserWindow options for the title bar of an app window (empty: the system title bar). */
export function titleBarOptions(platform: string): { titleBarStyle?: "hiddenInset"; trafficLightPosition?: { x: number; y: number } } {
  if (!usesInsetTitleBar(platform)) return {};
  return { titleBarStyle: "hiddenInset", trafficLightPosition: { ...TITLEBAR.trafficLights } };
}

/**
 * Who makes room for the window buttons on a page of an inset window: the app's own pages and
 * the web app do it themselves ("page"); any other site (a sign-in provider, a gateway's login
 * page) gets a drag strip from the shell ("shell"), unless the web app says it handles it.
 * Nothing for blank pages and built-in viewers.
 */
export function frameHandler(url: string, localOrigin: string): "page" | "shell" | "none" {
  if (url === localOrigin || url.startsWith(localOrigin + "/")) return "page";
  return /^https?:\/\//i.test(url) ? "shell" : "none";
}
