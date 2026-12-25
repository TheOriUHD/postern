import { app } from "electron";
import fs from "node:fs";
import path from "node:path";
import type { RecentHub } from "../shared/ipc";

export interface WindowState {
  x?: number;
  y?: number;
  width: number;
  height: number;
  maximized: boolean;
  fullscreen: boolean;
}

/**
 * How the app uses the Hub:
 * - "direct": a local mail engine syncs mail from the providers; the Hub is the control plane (default);
 * - "remote": "through your Hub" — the Hub's web app, no mail kept on this computer;
 * - "embedded": a Hub run by the app on this computer ("Run a Hub on this computer").
 */
export type HubMode = "direct" | "remote" | "embedded";

/** A second (third, …) app window, reopened at the next launch. */
export interface ExtraWindowState {
  x: number;
  y: number;
  width: number;
  height: number;
  /** "/mail/…" or "/settings/…" (see restorableRoute). */
  route: string | null;
}

/** What the user chose in "Desktop App Options". */
export interface DesktopPrefs {
  /** "Quick compose from anywhere": off unless the user turns it on and picks a shortcut. */
  quickCompose: { enabled: boolean; accelerator: string };
  /** Menu-bar (macOS) / tray icon. */
  trayIcon: boolean;
  /** Windows/Linux: the close button keeps Postern running in the tray. */
  keepRunning: boolean;
  /** The one-time "Postern is still running" hint was shown. */
  keepRunningHintShown: boolean;
  /** Start hidden when opened at login. */
  openAtLoginHidden: boolean;
  spellcheck: { enabled: boolean; languages: string[] | null };
  /** The language the web app last showed (the account's setting); null: follow the system. */
  language: "de" | "en" | null;
  /** Chromium zoom level of the app windows (0 = 100 %). */
  zoomLevel: number;
  /** The web app's appearance, as it last told the shell. */
  theme: "system" | "light" | "dark";
  /** The background the web app last painted, per appearance: new windows open in it. */
  canvas: { light?: string; dark?: string };
  /** Updates (Linux): check at start and every 30 minutes, and from which channel. null channel = by this copy's version. */
  updates: { auto: boolean; channel: "stable" | "beta" | null };
}

/** Everything the desktop app remembers, in <userData>/desktop.json. Hub tokens live in hub-tokens.json. */
export interface DesktopConfig {
  version: 1;
  hubUrl: string | null;
  hubName: string;
  mode: HubMode;
  recentHubs: RecentHub[];
  window: WindowState;
  /** Other app windows open at the last quit, and where each was. */
  extraWindows: ExtraWindowState[];
  /** Where the main window was at the last quit, for the Hub it belongs to. */
  lastRoute: { hubUrl: string; route: string } | null;
  embedded: { port: number | null };
  /** Direct mode: the engine port per Hub id (a stable origin keeps the web app's storage). */
  direct: { ports: Record<string, number> };
  prefs: DesktopPrefs;
}

const DEFAULTS: DesktopConfig = {
  version: 1,
  hubUrl: null,
  hubName: "",
  mode: "remote",
  recentHubs: [],
  window: { width: 1280, height: 840, maximized: false, fullscreen: false },
  extraWindows: [],
  lastRoute: null,
  embedded: { port: null },
  direct: { ports: {} },
  prefs: {
    quickCompose: { enabled: false, accelerator: "" },
    trayIcon: true,
    keepRunning: true,
    keepRunningHintShown: false,
    openAtLoginHidden: true,
    spellcheck: { enabled: true, languages: null },
    language: null,
    zoomLevel: 0,
    theme: "system",
    canvas: {},
    updates: { auto: true, channel: null },
  },
};

function mergePrefs(p: Partial<DesktopPrefs> | undefined): DesktopPrefs {
  const d = DEFAULTS.prefs;
  const q = p?.quickCompose;
  const sp = p?.spellcheck;
  return {
    quickCompose: { enabled: q?.enabled === true && typeof q.accelerator === "string" && !!q.accelerator, accelerator: typeof q?.accelerator === "string" ? q.accelerator : "" },
    trayIcon: p?.trayIcon !== false,
    keepRunning: p?.keepRunning !== false,
    keepRunningHintShown: p?.keepRunningHintShown === true,
    openAtLoginHidden: p?.openAtLoginHidden !== false,
    language: p?.language === "de" || p?.language === "en" ? p.language : null,
    spellcheck: { enabled: sp?.enabled !== false, languages: Array.isArray(sp?.languages) ? sp.languages.filter((l): l is string => typeof l === "string").slice(0, 8) : null },
    zoomLevel: typeof p?.zoomLevel === "number" && Number.isFinite(p.zoomLevel) ? p.zoomLevel : d.zoomLevel,
    theme: p?.theme === "light" || p?.theme === "dark" ? p.theme : "system",
    canvas: { ...(typeof p?.canvas?.light === "string" ? { light: p.canvas.light } : {}), ...(typeof p?.canvas?.dark === "string" ? { dark: p.canvas.dark } : {}) },
    updates: {
      auto: p?.updates?.auto !== false,
      channel: p?.updates?.channel === "stable" || p?.updates?.channel === "beta" ? p.updates.channel : null,
    },
  };
}

const MAX_RECENT = 6;

let cache: DesktopConfig | null = null;

function file(): string {
  return path.join(app.getPath("userData"), "desktop.json");
}

export function loadConfig(): DesktopConfig {
  if (cache) return cache;
  let parsed: Partial<DesktopConfig> = {};
  try {
    parsed = JSON.parse(fs.readFileSync(file(), "utf8")) as Partial<DesktopConfig>;
  } catch {
    // first run or unreadable: start fresh
  }
  cache = {
    ...DEFAULTS,
    ...parsed,
    window: { ...DEFAULTS.window, ...(parsed.window ?? {}) },
    embedded: { ...DEFAULTS.embedded, ...(parsed.embedded ?? {}) },
    direct: { ports: { ...(parsed.direct?.ports ?? {}) } },
    recentHubs: Array.isArray(parsed.recentHubs) ? parsed.recentHubs.slice(0, MAX_RECENT) : [],
    extraWindows: Array.isArray(parsed.extraWindows) ? parsed.extraWindows.filter((w) => w && typeof w.width === "number" && typeof w.height === "number").slice(0, 8) : [],
    lastRoute: parsed.lastRoute && typeof parsed.lastRoute.hubUrl === "string" && typeof parsed.lastRoute.route === "string" ? parsed.lastRoute : null,
    prefs: mergePrefs(parsed.prefs),
  };
  return cache;
}

let writeTimer: NodeJS.Timeout | null = null;

/** Writes the config atomically (temp file + rename), owner-only. */
export function saveConfig(now = false): void {
  const write = () => {
    writeTimer = null;
    if (!cache) return;
    const target = file();
    const tmp = `${target}.${process.pid}.tmp`;
    try {
      fs.mkdirSync(path.dirname(target), { recursive: true });
      fs.writeFileSync(tmp, JSON.stringify(cache, null, 2), { mode: 0o600 });
      fs.renameSync(tmp, target);
    } catch (err) {
      console.error("[config] save failed:", err);
    }
  };
  if (writeTimer) clearTimeout(writeTimer);
  if (now) write();
  else writeTimer = setTimeout(write, 400);
}

export function updateConfig(patch: Partial<DesktopConfig>): DesktopConfig {
  const c = loadConfig();
  Object.assign(c, patch);
  saveConfig();
  return c;
}

/** Moves a Hub to the top of the recent list. */
export function rememberHub(url: string, name: string, mode: HubMode = "remote"): void {
  const c = loadConfig();
  const entry: RecentHub = { url, name, lastUsedAt: new Date().toISOString(), mode, ...(mode === "embedded" ? { embedded: true } : {}) };
  c.recentHubs = [entry, ...c.recentHubs.filter((h) => h.url !== url)].slice(0, MAX_RECENT);
  saveConfig();
}

export function forgetHub(url: string): RecentHub[] {
  const c = loadConfig();
  c.recentHubs = c.recentHubs.filter((h) => h.url !== url);
  saveConfig();
  return c.recentHubs;
}

export function flushConfig(): void {
  saveConfig(true);
}
