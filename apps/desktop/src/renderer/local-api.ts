import type {
  CheckResult,
  ConnectMode,
  ConnectProgress,
  DesktopOptions,
  DesktopOptionsPatch,
  FindRequest,
  FindResult,
  LocalState,
  OptionsAction,
  RecentHub,
  RetryResult,
  StartupState,
} from "../shared/ipc";
import { language, setLanguageSource, translate, type ShellLanguage } from "../shared/i18n.ts";

const ATTRIBUTES = ["title", "aria-label", "placeholder", "alt"];

/** Puts the page's own HTML into the language in use (the English in the file is the key). */
function translatePage(): void {
  if (language() === "en") return;
  document.documentElement.lang = language();
  const english = (s: string) => s.replace(/\s+/g, " ").trim();
  const walker = document.createTreeWalker(document.documentElement, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const text = node.textContent ?? "";
    const key = english(text);
    if (!key || node.parentElement?.closest("script, style")) continue;
    node.textContent = text.replace(/^(\s*)[\s\S]*?(\s*)$/, (_all, before: string, after: string) => `${before}${translate(key)}${after}`);
  }
  for (const name of ATTRIBUTES) {
    for (const el of document.querySelectorAll(`[${name}]`)) {
      const value = english(el.getAttribute(name) ?? "");
      if (value) el.setAttribute(name, translate(value));
    }
  }
}

/** API the preload exposes to the app's own pages as window.mcLocal. */
export interface LocalApi {
  /** Known before the first paint (the page lays itself out for it). */
  platform: string;
  /** The language to draw the page in (main/i18n.ts). */
  lang: ShellLanguage;
  state(): Promise<LocalState>;
  check(url: string): Promise<CheckResult>;
  use(url: string, allowInsecure: boolean, mode: ConnectMode): Promise<CheckResult>;
  /** "Continue with Postern+": signs in through the browser and opens the user's Postern+ Hub. */
  plusSignIn(mode: ConnectMode): Promise<CheckResult>;
  onProgress(cb: (p: ConnectProgress) => void): void;
  /** Asks first; resolves with the list as it is afterwards. */
  removeRecent(url: string): Promise<RecentHub[]>;
  startEmbedded(): Promise<CheckResult>;
  /** "Back": closes the connect screen (and anything it started). */
  cancel(): void;
  /** "Cancel" while signing in or starting. */
  cancelConnect(): void;
  showSignIn(): void;
  /** `passive`: only ask whether the app is back (it is restarting by itself); don't start anything. */
  retry(url: string, passive?: boolean): Promise<RetryResult>;
  change(): void;
  openLink(url: string): void;
  startup(): Promise<StartupState>;
  onStartup(cb: (s: StartupState) => void): void;
  retryStart(): Promise<StartupState>;
  openLogs(): void;
  options(): Promise<DesktopOptions>;
  setOptions(patch: DesktopOptionsPatch): Promise<DesktopOptions>;
  optionsAction(action: OptionsAction): Promise<DesktopOptions>;
  onOptions(cb: (o: DesktopOptions) => void): void;
  find(req: FindRequest): void;
  onFindResult(cb: (r: FindResult) => void): void;
}

declare global {
  interface Window {
    mcLocal: LocalApi;
  }
}

setLanguageSource(() => window.mcLocal.lang);
translatePage();

export function $(id: string): HTMLElement {
  const el = document.getElementById(id);
  if (!el) throw new Error(`#${id} missing`);
  return el;
}

/** Lays the page out for the platform before anything is painted (title-bar strip on a Mac only). */
export function applyPlatform(): void {
  document.documentElement.dataset.platform = window.mcLocal.platform;
}

/** Fills a "Details" disclosure with technical text, or hides it when there is none. */
export function setDetails(box: HTMLElement, text: string | undefined | null): void {
  const pre = box.querySelector("pre");
  if (pre) pre.textContent = text ?? "";
  box.hidden = !text;
  if (!text) box.removeAttribute("open");
}

const ICONS: Record<"error" | "warn" | "ok" | "info", string> = {
  error:
    '<circle cx="10" cy="10" r="7.25" stroke="currentColor" stroke-width="1.5"/><path d="M10 6.2v4.6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/><circle cx="10" cy="13.6" r=".95" fill="currentColor"/>',
  warn: '<path d="M8.7 3.6a1.5 1.5 0 0 1 2.6 0l6 10.4a1.5 1.5 0 0 1-1.3 2.25H4a1.5 1.5 0 0 1-1.3-2.25l6-10.4Z" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"/><path d="M10 7.6v3.6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/><circle cx="10" cy="13.7" r=".9" fill="currentColor"/>',
  ok: '<circle cx="10" cy="10" r="7.25" stroke="currentColor" stroke-width="1.5"/><path d="m6.7 10.2 2.2 2.2 4.4-4.6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/>',
  info: '<circle cx="10" cy="10" r="7.25" stroke="currentColor" stroke-width="1.5"/><path d="M10 9v4.6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/><circle cx="10" cy="6.4" r=".95" fill="currentColor"/>',
};

/** Icon markup is static and app-owned (never user data). */
export function iconSvg(kind: keyof typeof ICONS): string {
  return ICONS[kind];
}
