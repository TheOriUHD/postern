import { filterValue } from "@postern/core";
import type { AccountSettings, HubInfo, ID, QuickFilter, ThreadListQuery, ViewId } from "@postern/protocol";
import { createContext, useCallback, useMemo } from "react";
import { matchPath, useLocation, useNavigate, useSearchParams, type Location } from "react-router";
import type { ProviderPick } from "../features/mailboxes/providers";
import { createStore } from "../lib/store";
import { forgetAccountKeys } from "../features/auth/keyStore";
import { useSettings, useSingleton } from "./hooks";

function readLS(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function writeLS(key: string, value: string | null): void {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    /* private mode */
  }
}

let lastMail: string | null = null;

export type PickerKind = "snooze" | "followUp" | "move" | "tag" | "flagDue";

export const ui = createStore({
  selection: new Set<ID>() as ReadonlySet<ID>,
  anchorId: null as ID | null,
  focusedId: null as ID | null,
  listIds: [] as readonly ID[],
  sidebarOpen: false,
  sidebarCollapsed: readLS("mc-sidebar-collapsed") === "1",
  paletteOpen: false,
  helpOpen: false,
  addMailboxOpen: false,
  /** Add-mailbox dialog: start at this address (reconnecting a mailbox) instead of an empty form. */
  addMailboxEmail: null as string | null,
  /** Add-mailbox dialog: start at this provider (picked on the welcome screen). */
  addMailboxProvider: null as ProviderPick | null,
  pairOpen: false,
  /** "Sign out?" confirmation (signing out removes the mail saved on this device). */
  signOutOpen: false,
  /** Zero-access: the Hub keeps this user's data locked (it restarted) until the password unlocks it. */
  locked: false,
  /** The "Unlock your data" dialog is open. */
  unlockOpen: false,
  /** Who is signed in, from the session, for while the data (and so the synced profile) is locked. */
  sessionUser: null as { name: string; email: string } | null,
  picker: null as { kind: PickerKind; threadIds: ID[] } | null,
  searchFocusTick: 0,
  spaceId: readLS("mc-space") as ID | null,
  /** Quick filters of this window's list (Unread, Flagged…). Kept while switching folders, not synced. */
  quickFilters: [] as readonly QuickFilter[],
  /** Message lists (conversations off): the message whose row opened the conversation, to show it unfolded. */
  openMessageId: null as ID | null,
  /** Shift+Delete (Outlook keys) in Trash or Spam: these rows wait for "Delete forever?". */
  deleteForeverIds: null as ID[] | null,
});

/** Turn a quick filter on or off. */
export function toggleQuickFilter(f: QuickFilter): void {
  const cur = ui.get().quickFilters;
  ui.set({ quickFilters: cur.includes(f) ? cur.filter((x) => x !== f) : [...cur, f] });
}

/**
 * The list parameters that come from settings and the filter chips (sort, order, filter, unit),
 * for a Hub that knows them ("listPower"). Older Hubs get none: date order, conversations, no filters.
 */
export function listParams(settings: Pick<AccountSettings, "sortBy" | "sortOrder" | "conversationView">, hub: Pick<HubInfo, "capabilities"> | null | undefined, filters: readonly QuickFilter[], view: string): Partial<ThreadListQuery> {
  if (!hub?.capabilities.includes("listPower")) return {};
  const out: Partial<ThreadListQuery> = {};
  const sort = settings.sortBy ?? "date";
  const order = settings.sortOrder ?? "desc";
  if (sort !== "date" || order !== "desc") {
    out.sort = sort;
    out.order = order;
  }
  const filter = filterValue(filters);
  if (filter) out.filter = filter;
  // Drafts and Scheduled are local lists; Snoozed and Follow-ups are about conversations.
  if (settings.conversationView === false && view !== "snoozed" && view !== "followups") out.unit = "message";
  return out;
}

export function setSpace(id: ID | null): void {
  ui.set({ spaceId: id });
  writeLS("mc-space", id);
}

export function clearSelection(): void {
  ui.set({ selection: new Set(), anchorId: null });
}

/** Collapse or bring back the sidebar; remembered across restarts. */
export function setSidebarCollapsed(collapsed: boolean): void {
  ui.set({ sidebarCollapsed: collapsed, ...(collapsed ? {} : { sidebarOpen: false }) });
  writeLS("mc-sidebar-collapsed", collapsed ? "1" : "0");
}

export function toggleSidebar(): void {
  setSidebarCollapsed(!ui.get().sidebarCollapsed);
}

/** Personal leftovers in this browser that must not survive signing out. */
export function clearLocalTraces(): void {
  // The account key this browser remembered (features/auth/keyStore).
  void forgetAccountKeys();
  try {
    const drop: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i);
      if (k && (k === "mc-recent-searches" || k === "mc-space" || k === "mc-zero-day" || k === "mc-last-mail" || k === "mc-move-recent" || k === "mc-show-hidden-folders" || k.startsWith("mc-mb-open-"))) drop.push(k);
    }
    for (const k of drop) localStorage.removeItem(k);
  } catch {
    /* private mode */
  }
  lastMail = null;
  ui.set({ spaceId: null, selection: new Set(), anchorId: null, focusedId: null, listIds: [], quickFilters: [], openMessageId: null, picker: null, paletteOpen: false, helpOpen: false, addMailboxOpen: false, addMailboxEmail: null, addMailboxProvider: null, pairOpen: false, signOutOpen: false, sidebarOpen: false });
}

/** sessionStorage: set by "Update sign-in" before leaving for the provider, so the return can say "connected again". */
export const RECONNECT_KEY = "mc-reconnect";
/** Set while the browser is away at Google / Microsoft asking for more access (Mailbox.extras). */
export const EXTRAS_KEY = "mc-extras";

/** Views that aren't Hub thread lists. */
export type LocalView = "drafts" | "scheduled" | "attachments";
export type AnyView = ViewId | LocalView;

export function isLocalView(v: string): v is LocalView {
  return v === "drafts" || v === "scheduled" || v === "attachments";
}

export function viewPath(view: AnyView, opts: { threadId?: ID; q?: string; mailbox?: ID; split?: string } = {}): string {
  const params = new URLSearchParams();
  if (opts.q) params.set("q", opts.q);
  if (opts.mailbox) params.set("mailbox", opts.mailbox);
  if (opts.split) params.set("split", opts.split);
  const qs = params.toString();
  return `/mail/${encodeURIComponent(view)}${opts.threadId ? `/${encodeURIComponent(opts.threadId)}` : ""}${qs ? `?${qs}` : ""}`;
}

// ───────────────────────────── where the user was in mail ──

/** Called by the app shell on every mail location, so Settings can lead back to the same place. */
export function rememberMailPath(path: string): void {
  lastMail = path;
}

/** The mail location to return to ("Back to mail"): the folder, search or conversation last shown. */
export function lastMailPath(): string {
  return lastMail ?? "/mail/inbox";
}

/**
 * A router location for the mail screen while it is parked behind another page (it has never
 * been shown yet): the path from `lastMailPath()`, split into pathname and search. Anything that
 * isn't a mail path with a view becomes the Inbox.
 */
export function parkedMailLocation(path: string): Location {
  const hashAt = path.indexOf("#");
  const noHash = hashAt >= 0 ? path.slice(0, hashAt) : path;
  const q = noHash.indexOf("?");
  let pathname = q >= 0 ? noHash.slice(0, q) : noHash;
  let search = q >= 0 ? noHash.slice(q) : "";
  if (!parseMailPath(pathname)?.hasView) {
    pathname = "/mail/inbox";
    search = "";
  }
  return { pathname, search: search === "?" ? "" : search, hash: "", state: null, key: "parked" };
}

/** The view and conversation in a path, or null when it isn't a mail path. Works anywhere in the app. */
export function parseMailPath(pathname: string): { view: AnyView; threadId: ID | null; hasView: boolean } | null {
  const m = matchPath("/mail/:view?/:threadId?", pathname);
  if (!m) return null;
  const safe = (s: string) => {
    try {
      return decodeURIComponent(s);
    } catch {
      return s;
    }
  };
  return { view: (m.params.view ? safe(m.params.view) : "inbox") as AnyView, threadId: m.params.threadId ? safe(m.params.threadId) : null, hasView: !!m.params.view };
}

/** How a conversation was reached, kept in history state so closing it can step back instead of piling up entries. */
interface NavState {
  fromList?: boolean;
}

/**
 * True below the app shell once it runs the global keyboard shortcuts, the command palette, the
 * desktop menu commands and the notifications. Screens that used to mount those themselves
 * (the mail layout) then leave them to the shell.
 */
export const ShellHosted = createContext(false);

/**
 * Current mail route: view, open thread, list query and navigation helpers. Reads the location
 * rather than route params, so it also works outside the mail screen (app shell, Settings):
 * there `inMail` is false, `view` is "inbox" and `threadId` is null.
 */
export function useMailRoute() {
  const [search] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const spaceId = ui.useStore((s) => s.spaceId);
  const quickFilters = ui.useStore((s) => s.quickFilters);
  const settings = useSettings();
  const hub = useSingleton("hub");
  const parsed = useMemo(() => parseMailPath(location.pathname), [location.pathname]);
  const inMail = !!parsed;
  const view: AnyView = parsed?.view ?? "inbox";
  const threadId = parsed?.threadId ?? null;
  const q = inMail ? (search.get("q") ?? undefined) : undefined;
  const mailbox = inMail ? (search.get("mailbox") ?? undefined) : undefined;
  const split = inMail ? (search.get("split") ?? undefined) : undefined;
  const fromList = (location.state as NavState | null)?.fromList === true;

  const query = useMemo<ThreadListQuery>(() => {
    const out: ThreadListQuery = { view: isLocalView(view) ? "inbox" : view };
    if (view === "search") out.q = q ?? "";
    if (spaceId) out.space = spaceId;
    if (mailbox) out.mailbox = mailbox;
    if (split && view === "inbox") out.split = split;
    if (!isLocalView(view)) Object.assign(out, listParams(settings, hub, quickFilters, view));
    return out;
  }, [view, q, spaceId, mailbox, split, settings.sortBy, settings.sortOrder, settings.conversationView, hub, quickFilters]); // eslint-disable-line react-hooks/exhaustive-deps

  const keep = useCallback(
    (extra: { threadId?: ID } = {}) => viewPath(view, { threadId: extra.threadId, q, mailbox, split }),
    [view, q, mailbox, split],
  );

  return useMemo(
    () => ({
      view,
      threadId,
      /** False on Settings and every other screen that isn't mail. */
      inMail,
      q,
      mailbox,
      split,
      query,
      spaceId,
      location,
      openThread: (id: ID, replace = false) => {
        // Moving from one open conversation to another replaces it: Back always leads to the list.
        const swap = replace || !!threadId;
        // Only a conversation opened from the list on screen may later step back to it: from
        // Settings, a notification or the palette, the entry before is somewhere else.
        const state: NavState = { fromList: threadId ? fromList : inMail && !replace };
        navigate(keep({ threadId: id }), { replace: swap, state });
      },
      closeThread: () => {
        if (!threadId) return;
        // Opened from the list: step back to it, so Back doesn't reopen the conversation.
        if (fromList && window.history.length > 1) navigate(-1);
        else navigate(keep(), { replace: true });
      },
      goView: (v: AnyView, opts: { q?: string; mailbox?: ID; split?: string } = {}) => navigate(viewPath(v, opts)),
      setFilter: (patch: { mailbox?: ID | null; split?: string | null }) => {
        const next = new URLSearchParams(inMail ? search : undefined);
        for (const [k, v] of Object.entries(patch)) {
          if (v) next.set(k, v);
          else next.delete(k);
        }
        const qs = next.toString();
        navigate(`/mail/${encodeURIComponent(view)}${qs ? `?${qs}` : ""}`);
      },
      navigate,
    }),
    [view, threadId, inMail, q, mailbox, split, query, spaceId, location, keep, navigate, search, fromList],
  );
}
