import type { MailClient } from "@postern/core";
import type { DraftInput, ID } from "@postern/protocol";
import { ui } from "../../app/ui";
import { createStore } from "../../lib/store";
import { LocalDrafts, type LocalDraftCopy } from "./localDrafts";
import { ComposeSession, type SessionNotice } from "./session";

export interface ComposeWindow {
  key: string;
  /** Existing draft to edit. */
  draftId?: ID;
  /** Initial values for a new message. */
  initial?: Partial<DraftInput>;
  /** Reply or forward: recipients, quote and sender are worked out from this message. */
  prefill?: { mode: "reply" | "replyAll" | "forward"; messageId: ID };
  /** Thread the reply belongs to — shown inline under the conversation when it's open. */
  threadId?: ID;
  full: boolean;
  minimized: boolean;
  /** Bumped to move focus into the editor. 0: opened by the app itself (restored), takes no focus. */
  focusTick: number;
}

/**
 * The open composer windows. What each one contains lives in its `ComposeSession` (see
 * `session.ts`), not in the component that draws it: the mail screen mounts a window in the
 * conversation, the dock or the full-screen overlay as it sees fit, and may unmount it at any
 * time. None of that touches the text.
 */
export const compose = createStore({ windows: [] as ComposeWindow[] });

let seq = 0;
let client: MailClient | null = null;
let local = new LocalDrafts();
let notifier: ((n: SessionNotice) => void) | null = null;

const sessions = new Map<string, ComposeSession>();
/** Copies waiting to be opened in a window (key → the text this browser kept). */
const restores = new Map<string, LocalDraftCopy>();
/** Windows taken off screen while their session carries on (sending, discard that can be undone). */
const parked = new Map<string, ComposeWindow>();
/** What had the focus when a window was opened, to give it back on close. */
const openers = new Map<string, Element | null>();

// ───────────────────────────── set-up ──

/** The app's client, as soon as it exists: sessions then start with the click, not with the first paint. */
export function bindComposeClient(mc: MailClient): void {
  client = mc;
}

/** Where session notices (a failed upload) are shown. */
export function setComposeNotifier(fn: ((n: SessionNotice) => void) | null): void {
  notifier = fn;
}

/** Tests: use this storage for the copies kept in the browser. */
export function setLocalDrafts(l: LocalDrafts): void {
  local = l;
}

export function localDrafts(): LocalDrafts {
  return local;
}

// ───────────────────────────── sessions ──

/** The session behind a window; created on first use and kept for as long as the window lives. */
export function sessionFor(win: ComposeWindow, mc: MailClient): ComposeSession {
  let s = sessions.get(win.key);
  if (!s || s.isDisposed) {
    s = new ComposeSession({ mc, local, onDraftId: (key, id) => updateCompose(key, { draftId: id }), notify: (n) => {
      if (n.kind === "alreadySent") dropCompose(win.key);
      notifier?.(n);
    } }, win, restores.get(win.key));
    restores.delete(win.key);
    sessions.set(win.key, s);
    installGuards();
  }
  return s;
}

export function sessionByKey(key: string): ComposeSession | undefined {
  return sessions.get(key);
}

/** Draft ids this page is working on (another tab must not reopen their kept copies). */
export function liveDraftIds(): ID[] {
  return [...sessions.values()].filter((s) => !s.isDisposed).map((s) => s.id);
}

// ───────────────────────────── windows ──

/** How many composer windows fit side by side (each needs about 440 px; phones show one). */
export function maxOpenWindows(width: number = typeof window === "undefined" ? 1920 : window.innerWidth): number {
  if (width <= 760) return 1;
  return Math.max(1, Math.min(3, Math.floor((width - 20) / 452)));
}

/** Minimize the oldest windows beyond what fits; `prefer` always stays open. */
function fit(windows: ComposeWindow[], prefer?: string): ComposeWindow[] {
  const max = maxOpenWindows();
  const open = windows.filter((w) => !w.minimized && !w.full);
  if (open.length <= max) return windows;
  const keep = new Set<string>();
  if (prefer && open.some((w) => w.key === prefer)) keep.add(prefer);
  for (let i = open.length - 1; i >= 0 && keep.size < max; i--) keep.add(open[i]!.key);
  return windows.map((w) => (!w.minimized && !w.full && !keep.has(w.key) ? { ...w, minimized: true } : w));
}

function rememberOpener(key: string): void {
  if (typeof document === "undefined") return;
  openers.set(key, document.activeElement);
}

/** After a window is gone: focus goes back to where it was before the window opened. */
function returnFocus(key: string, inThread: boolean): void {
  const opener = openers.get(key);
  openers.delete(key);
  if (typeof document === "undefined") return;
  setTimeout(() => {
    const active = document.activeElement;
    // Only when focus was left hanging (it was inside the window); never pull it from where the user went.
    if (active && active !== document.body && active.isConnected) return;
    // The button or row it was opened from; for a reply opened by key, the conversation's reply bar.
    const target = opener instanceof HTMLElement && opener.isConnected && opener !== document.body ? opener : inThread ? document.querySelector<HTMLElement>(".reply-bar-btn") : null;
    target?.focus({ preventScroll: true });
  }, 0);
}

function windowOf(key: string): ComposeWindow | undefined {
  return compose.get().windows.find((w) => w.key === key);
}

export function openCompose(opts: { draftId?: ID; initial?: Partial<DraftInput>; prefill?: ComposeWindow["prefill"]; threadId?: ID; full?: boolean }): string {
  // Set aside while its files finish uploading: it is the same message, not a second window.
  const aside = opts.draftId ? [...parked.values()].find((w) => w.draftId === opts.draftId || sessions.get(w.key)?.id === opts.draftId) : undefined;
  if (aside) {
    unparkCompose(aside.key, { focus: true });
    return aside.key;
  }
  const { windows } = compose.get();
  const existing = opts.draftId
    ? windows.find((w) => w.draftId === opts.draftId || sessions.get(w.key)?.id === opts.draftId)
    : opts.threadId && opts.prefill
      ? windows.find((w) => w.threadId === opts.threadId && w.prefill?.mode === opts.prefill?.mode && w.prefill?.messageId === opts.prefill?.messageId)
      : undefined;
  if (existing) {
    compose.set((s) => ({ windows: fit(s.windows.map((w) => (w.key === existing.key ? { ...w, minimized: false, focusTick: w.focusTick + 1 } : w)), existing.key) }));
    return existing.key;
  }
  const key = `c${++seq}`;
  const win: ComposeWindow = { key, draftId: opts.draftId, initial: opts.initial, prefill: opts.prefill, threadId: opts.threadId, full: !!opts.full, minimized: false, focusTick: 1 };
  rememberOpener(key);
  // A composer must never open underneath the slide-in sidebar.
  if (ui.get().sidebarOpen) ui.set({ sidebarOpen: false });
  compose.set({ windows: fit([...windows, win], key) });
  // Start loading now (reply: the quoted text is requested while the editor is still arriving).
  if (client) sessionFor(win, client);
  return key;
}

export function updateCompose(key: string, patch: Partial<ComposeWindow>): void {
  compose.set((s) => {
    const next = s.windows.map((w) => (w.key === key ? { ...w, ...patch } : w));
    return { windows: patch.minimized === false || patch.full === false ? fit(next, key) : next };
  });
}

function removeWindow(key: string): void {
  compose.set((s) => ({ windows: s.windows.filter((w) => w.key !== key) }));
}

/**
 * Close a window. Safe from anywhere: unsaved text is saved first, and if that fails it stays
 * in this browser and the composer offers it again next time.
 */
export function closeCompose(key: string): void {
  const s = sessions.get(key);
  const win = windowOf(key);
  removeWindow(key);
  returnFocus(key, !!win?.threadId);
  if (!s) {
    restores.delete(key);
    return;
  }
  void s.uploadsSettled().then(() => s.flush()).then((ok) => {
    // Reopened in the meantime: it is in use again.
    if (windowOf(key) || parked.has(key)) return;
    if (!ok && win && !s.isDisposed) {
      // Not saved: the window comes back and says why, instead of the text going quiet.
      compose.set((st) => ({ windows: fit([...st.windows, { ...win, minimized: false, focusTick: 0 }], key) }));
      return;
    }
    s.dispose({ keepLocal: !ok });
    if (sessions.get(key) === s) sessions.delete(key);
  });
}

/** Close a window and end its session at once (sent, discarded for good, nothing worth keeping). */
export function dropCompose(key: string, opts: { keepLocal?: boolean } = {}): void {
  const win = windowOf(key) ?? parked.get(key);
  const wasOpen = !!windowOf(key);
  removeWindow(key);
  parked.delete(key);
  restores.delete(key);
  if (wasOpen) returnFocus(key, !!win?.threadId);
  else openers.delete(key);
  const s = sessions.get(key);
  if (s) {
    s.dispose(opts);
    sessions.delete(key);
  }
}

/** Take a window off screen while its session carries on (sending; discarded, can still be undone). */
export function parkCompose(key: string): void {
  const win = compose.get().windows.find((w) => w.key === key);
  if (!win) return;
  parked.set(key, win);
  removeWindow(key);
  returnFocus(key, !!win.threadId);
}

export function isOnScreen(key: string): boolean {
  return !!windowOf(key);
}

/** Bring a parked window back, as it was. `focus`: the user asked for it (Undo), so the caret goes back into the text. */
export function unparkCompose(key: string, opts: { focus?: boolean } = {}): void {
  const win = parked.get(key);
  if (!win) return;
  parked.delete(key);
  rememberOpener(key);
  const session = sessions.get(key);
  if (session && opts.focus) session.focusRestore = { target: "editor", at: Date.now() };
  const draftId = session?.view.draftId ?? win.draftId;
  compose.set((s) => ({ windows: fit([...s.windows.filter((w) => w.key !== key), { ...win, draftId, minimized: false, focusTick: win.focusTick + 1 }], key) }));
}

// ───────────────────────────── copies kept in this browser ──

/**
 * Open a window for every unsaved message this browser kept for this person (after a reload, a
 * crash, or a save that never got through). `skip`: drafts another tab is working on.
 * Returns how many were opened.
 */
export function restoreLocalDrafts(userId: string, skip: ReadonlySet<ID> = new Set()): number {
  let opened = 0;
  const busy = new Set<ID>(liveDraftIds());
  for (const w of compose.get().windows) if (w.draftId) busy.add(w.draftId);
  for (const copy of restores.values()) busy.add(copy.id);
  for (const copy of local.list(userId)) {
    if (busy.has(copy.id) || skip.has(copy.id)) continue;
    const key = `c${++seq}`;
    const win: ComposeWindow = { key, draftId: copy.onServer ? copy.id : undefined, prefill: copy.prefill, threadId: copy.threadId, full: false, minimized: false, focusTick: 0 };
    restores.set(key, copy);
    compose.set((s) => ({ windows: fit([...s.windows, win], key) }));
    if (client) sessionFor(win, client);
    opened++;
  }
  return opened;
}

/**
 * Someone else is using the app now (signed out, session ended): no window may carry over.
 * `keepLocal`: leave unsaved text in this browser for when the same person signs in again.
 */
export function resetCompose(opts: { keepLocal: boolean }): void {
  for (const s of sessions.values()) s.dispose({ keepLocal: opts.keepLocal });
  sessions.clear();
  restores.clear();
  parked.clear();
  openers.clear();
  compose.set({ windows: [] });
  if (!opts.keepLocal) local.clear();
}

// ───────────────────────────── page-level guards ──

let guards = false;

/** Save everything that is unsaved (page hidden or closing). The local copy is written first, synchronously. */
export function flushAllCompose(opts: { keepalive?: boolean } = {}): void {
  for (const s of sessions.values()) void s.flush(opts);
}

function installGuards(): void {
  if (guards || typeof window === "undefined" || typeof document === "undefined") return;
  guards = true;
  window.addEventListener("pagehide", () => flushAllCompose({ keepalive: true }));
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "hidden") flushAllCompose({ keepalive: true });
  });
  // Back online: failed saves go again at once instead of waiting for their next retry.
  window.addEventListener("online", () => {
    for (const s of sessions.values()) if (s.view.save === "error" && !s.view.conflict) void s.retrySave();
  });
  // Last line of defence: unsaved text that could not even be kept in this browser.
  window.addEventListener("beforeunload", (e) => {
    // The desktop app shows no "leave?" question: holding the window open there would just look stuck.
    const inDesktopApp = !!(window as { mailclientDesktop?: unknown }).mailclientDesktop;
    for (const s of sessions.values()) {
      s.persistLocalNow();
      // A file still on its way is only in this page.
      if ((s.unprotected || s.view.uploads.length > 0) && !inDesktopApp) {
        e.preventDefault();
        // Older browsers only ask when this is set.
        e.returnValue = "";
        return;
      }
    }
  });
  let resizeTimer: ReturnType<typeof setTimeout> | null = null;
  window.addEventListener("resize", () => {
    if (resizeTimer) clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => compose.set((s) => ({ windows: fit(s.windows) })), 150);
  });
}

/** Tests only: forget everything. */
export function resetComposeForTests(): void {
  for (const s of sessions.values()) s.dispose();
  sessions.clear();
  restores.clear();
  parked.clear();
  openers.clear();
  compose.set({ windows: [] });
  client = null;
  notifier = null;
  seq = 0;
}
