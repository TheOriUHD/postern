import type { EntityStore } from "@postern/core";
import type { AccountSettings, ID } from "@postern/protocol";
import { createContext, useContext, useMemo, useRef } from "react";
import { toast } from "sonner";
import { useCollection, useSettings, useSingleton, useSorted } from "../../app/hooks";
import { desktop } from "../../app/client";
import { useMC } from "../../app/session";
import { clearSelection, isLocalView, lastMailPath, setSpace, toggleSidebar, ui, useMailRoute, type AnyView } from "../../app/ui";
import { errorText } from "../../lib/errors";
import { t } from "../../lib/i18n";
import { undoLast } from "../../lib/undo";
import { openCompose } from "../compose/store";
import { useMarkAllRead, useThreadActions } from "../mail/actions";
import { zoomReading } from "../mail/readingZoom";
import { canDeleteForever, isMessageRow, openRow, openRowKey } from "../mail/rows";
import { settingsSections } from "../settings/sections";
import { quickSteps } from "../settings/ruleModel";
import { runQuickStep } from "../mail/QuickSteps";
import { isPhone } from "../mail/columns";

export interface Cmd {
  id: string;
  label: string;
  group: string;
  keywords?: string;
  /** Shortcut action id (for displaying the key binding). */
  shortcut?: string;
  run: () => void;
}

export interface Registry {
  commands: Cmd[];
  byId: Map<string, () => void>;
}

/**
 * Target rows for an action: selection → open conversation (in message lists, the message row
 * that opened it) → keyboard focus.
 */
export function targetIds(openThreadId: ID | null, store?: EntityStore): ID[] {
  const s = ui.get();
  if (s.selection.size) return [...s.selection];
  if (openThreadId) return [store ? (openRowKey(store, openThreadId, s.focusedId) ?? openThreadId) : openThreadId];
  if (s.focusedId) return [s.focusedId];
  return [];
}

/** True where conversation commands make sense: a mail list is on screen (not Drafts, Scheduled or Settings). */
export function onConversationList(route: { inMail: boolean; view: string }): boolean {
  return route.inMail && !isLocalView(route.view);
}

/** Dismiss the "… · Undo" toasts still on screen (after undoing with the keyboard they would lie). */
function dismissUndoToasts(): void {
  const label = t("Undo");
  for (const x of toast.getToasts()) {
    const action = (x as { action?: unknown }).action;
    if (action && typeof action === "object" && "label" in action && (action as { label?: unknown }).label === label) toast.dismiss(x.id);
  }
}

/** Z / ⌘Z: undo the last undoable action and say what was undone. */
export async function undoLastAction(): Promise<void> {
  const done = await undoLast();
  if (!done) {
    toast(t("Nothing to undo"), { id: "undo-result", duration: 2000 });
    return;
  }
  dismissUndoToasts();
  toast(done.label ? t("Undone: {what}", { what: t(done.label) }) : t("Undone"), { id: "undo-result", duration: 2500 });
}

/** Provided by the app shell: one registry for the whole signed-in app. */
export const RegistryContext = createContext<Registry | null>(null);

const EMPTY: Registry = { commands: [], byId: new Map() };

/**
 * The command registry (palette entries and shortcut actions). Below the app shell this returns
 * the shell's registry; elsewhere it builds its own.
 */
export function useCommandRegistry(): Registry {
  const shared = useContext(RegistryContext);
  const own = useBuildRegistry(!shared);
  return shared ?? own;
}

export function useBuildRegistry(enabled = true): Registry {
  const mc = useMC();
  const route = useMailRoute();
  const actions = useThreadActions();
  const settings = useSettings();
  const folders = useSorted("folder");
  const tags = useSorted("tag");
  const mailboxes = useSorted("mailbox");
  const spaces = useSorted("space");
  const identities = useCollection("identity");
  const rules = useSorted("rule");
  const steps = useMemo(() => quickSteps(rules), [rules]);
  const isAdmin = useSingleton("user")?.role === "admin";
  // The route changes on every navigation: read it when a command runs instead of rebuilding
  // the whole list (and re-subscribing every key and menu listener) each time.
  const routeRef = useRef(route);
  routeRef.current = route;
  const markAll = useMarkAllRead();
  const markAllRef = useRef(markAll);
  markAllRef.current = markAll;
  const compact = settings.density === "compact";
  const hub = useSingleton("hub");
  const columnsCap = !!hub?.capabilities.includes("listColumns");
  const columns = settings.listLayout === "columns";

  return useMemo(() => {
    if (!enabled) return EMPTY;
    const r = () => routeRef.current;
    const ids = () => (onConversationList(r()) ? targetIds(r().threadId, mc.store) : []);
    const withIds = (fn: (ids: ID[]) => void) => () => {
      const x = ids();
      if (x.length) fn(x);
    };
    const go = (v: AnyView) => () => r().goView(v);
    /** Things that need the mail screen on top (search) first lead back to it. */
    const inMail = (fn: () => void) => () => {
      if (!r().inMail) r().navigate(lastMailPath());
      fn();
    };
    /**
     * A new message opens where the user is: composers float above every signed-in page and the
     * mail screen that hosts them is mounted from sign-in on (App.tsx), so Settings stays open.
     */
    const compose = (initial?: NonNullable<Parameters<typeof openCompose>[0]>["initial"]) => () => {
      openCompose(initial ? { initial } : {});
    };
    const lastMessageId = () => {
      const tid = r().threadId;
      if (!tid) return undefined;
      const msgs = mc.store.threadMessages(tid);
      return msgs?.[msgs.length - 1]?.id;
    };
    const reply = (mode: "reply" | "replyAll" | "forward") => () => {
      const tid = r().threadId;
      const mid = lastMessageId();
      if (mid && tid) openCompose({ prefill: { mode, messageId: mid }, threadId: tid });
    };
    const move = (d: 1 | -1) => () => {
      if (!onConversationList(r())) return;
      const s = ui.get();
      const list = s.listIds;
      if (!list.length) return;
      const cur = openRowKey(mc.store, r().threadId, s.focusedId) ?? s.focusedId;
      const idx = cur ? list.indexOf(cur) : -1;
      const next = list[Math.max(0, Math.min(list.length - 1, idx < 0 ? 0 : idx + d))];
      if (!next) return;
      if (r().threadId) openRow(mc.store, r(), next, true);
      else ui.set({ focusedId: next });
    };
    const updateSettings = (patch: Partial<AccountSettings>) => {
      const prev = mc.store.getSingleton("settings");
      mc.store.setSingleton("settings", { ...prev, ...patch });
      mc.api.settings.update({ account: patch }).catch((e: unknown) => {
        // Put back only what this command changed; other settings may have moved on meanwhile.
        const now = mc.store.getSingleton("settings");
        const undo: Partial<AccountSettings> = {};
        for (const k of Object.keys(patch) as Array<keyof AccountSettings>) Object.assign(undo, { [k]: prev[k] });
        mc.store.setSingleton("settings", { ...now, ...undo });
        toast.error(t("That setting wasn't saved. {reason}", { reason: errorText(e) }));
      });
    };

    const list: Cmd[] = [
      // Conversation
      { id: "thread.archive", label: t("Archive"), group: t("Conversation"), shortcut: "thread.archive", run: withIds(actions.archive) },
      { id: "thread.trash", label: t("Move to Trash"), group: t("Conversation"), shortcut: "thread.trash", keywords: "delete", run: withIds(actions.trash) },
      { id: "thread.spam", label: t("Report spam"), group: t("Conversation"), shortcut: "thread.spam", run: withIds((x) => actions.spam(x)) },
      { id: "thread.star", label: t("Star or unstar"), group: t("Conversation"), shortcut: "thread.star", keywords: "flag", run: withIds((x) => actions.star(x)) },
      { id: "thread.snooze", label: t("Snooze…"), group: t("Conversation"), shortcut: "thread.snooze", keywords: "later remind", run: withIds((x) => ui.set({ picker: { kind: "snooze", threadIds: x } })) },
      { id: "thread.followUp", label: t("Set a follow-up…"), group: t("Conversation"), shortcut: "thread.followUp", keywords: "follow up remind me if no reply reminder", run: withIds((x) => ui.set({ picker: { kind: "followUp", threadIds: x } })) },
      { id: "thread.pin", label: t("Pin or unpin"), group: t("Conversation"), shortcut: "thread.pin", run: withIds((x) => actions.pin(x)) },
      { id: "thread.mute", label: t("Mute"), group: t("Conversation"), shortcut: "thread.mute", run: withIds((x) => actions.mute(x)) },
      { id: "thread.move", label: t("Move to folder…"), group: t("Conversation"), shortcut: "thread.move", run: withIds((x) => ui.set({ picker: { kind: "move", threadIds: x } })) },
      { id: "thread.tag", label: t("Tag…"), group: t("Conversation"), shortcut: "thread.tag", keywords: "label", run: withIds((x) => ui.set({ picker: { kind: "tag", threadIds: x } })) },
      {
        id: "thread.deleteForever",
        label: t("Delete forever…"),
        group: t("Conversation"),
        shortcut: "thread.deleteForever",
        keywords: "permanently remove",
        run: withIds((x) => {
          // Only where mail is deleted for good anyway (Trash, Spam), on conversations; it asks first.
          const v = r().view;
          if (canDeleteForever(mc.store, v, x)) ui.set({ deleteForeverIds: x });
          else if (x.some((id) => isMessageRow(mc.store, id))) toast(t("Deleting forever works on whole conversations. Turn on conversation view first."), { id: "delete-forever" });
          else toast(t("Deleting forever works in Trash and Spam. Elsewhere, move to Trash first."), { id: "delete-forever" });
        }),
      },
      { id: "thread.read", label: t("Mark as read"), group: t("Conversation"), shortcut: "thread.read", run: withIds((x) => actions.markRead(x, true)) },
      { id: "thread.unread", label: t("Mark as unread"), group: t("Conversation"), shortcut: "thread.unread", run: withIds((x) => actions.markRead(x, false)) },
      { id: "list.markAllRead", label: t("Mark all as read"), group: t("Conversation"), keywords: "read everything folder inbox", run: () => markAllRef.current?.() },
      { id: "thread.reply", label: t("Reply"), group: t("Compose"), shortcut: "thread.reply", run: reply("reply") },
      { id: "thread.replyAll", label: t("Reply all"), group: t("Compose"), shortcut: "thread.replyAll", run: reply("replyAll") },
      { id: "thread.forward", label: t("Forward"), group: t("Compose"), shortcut: "thread.forward", run: reply("forward") },
      { id: "compose.new", label: t("New message"), group: t("Compose"), shortcut: "compose.new", keywords: "write email compose", run: compose() },
      ...steps.map((q) => ({ id: `quickstep.${q.id}`, label: t("Quick Step: {name}", { name: q.name }), group: t("Conversation"), keywords: "quick step rule run", run: withIds((x) => void runQuickStep(mc, q, x, () => r().navigate("/settings/rule-activity"))) })),
      { id: "quickstep.new", label: t("New Quick Step…"), group: t("App"), keywords: "quick step rule create", run: () => r().navigate("/settings/rules?new=quickstep") },
      ...[...identities.values()].map((i) => ({ id: `compose.from.${i.id}`, label: t("New message from {email}", { email: i.email }), group: t("Compose"), run: compose({ identityId: i.id }) })),
      // Navigation
      { id: "nav.next", label: t("Next conversation"), group: t("Navigation"), shortcut: "nav.next", run: move(1) },
      { id: "nav.prev", label: t("Previous conversation"), group: t("Navigation"), shortcut: "nav.prev", run: move(-1) },
      {
        id: "nav.open",
        label: t("Open conversation"),
        group: t("Navigation"),
        shortcut: "nav.open",
        run: () => {
          if (!onConversationList(r())) return;
          const f = ui.get().focusedId ?? ui.get().listIds[0];
          if (f) openRow(mc.store, r(), f);
        },
      },
      {
        id: "nav.back",
        label: t("Back to list"),
        group: t("Navigation"),
        shortcut: "nav.back",
        run: () => {
          if (r().inMail) r().closeThread();
        },
      },
      { id: "nav.search", label: t("Search mail"), group: t("Navigation"), shortcut: "nav.search", run: inMail(() => ui.set({ searchFocusTick: ui.get().searchFocusTick + 1 })) },
      {
        id: "select.toggle",
        label: t("Select conversation"),
        group: t("Navigation"),
        shortcut: "select.toggle",
        run: () => {
          if (!onConversationList(r())) return;
          const s = ui.get();
          const id = s.focusedId ?? openRowKey(mc.store, r().threadId);
          if (!id) return;
          const next = new Set(s.selection);
          if (next.has(id)) next.delete(id);
          else next.add(id);
          ui.set({ selection: next, anchorId: id });
        },
      },
      {
        id: "select.all",
        label: t("Select all"),
        group: t("Navigation"),
        shortcut: "select.all",
        run: () => {
          if (onConversationList(r())) ui.set({ selection: new Set(ui.get().listIds) });
        },
      },
      { id: "select.none", label: t("Clear selection"), group: t("Navigation"), run: clearSelection },
      { id: "go.inbox", label: t("Go to Inbox"), group: t("Go to"), shortcut: "go.inbox", run: go("inbox") },
      { id: "go.starred", label: t("Go to Starred"), group: t("Go to"), shortcut: "go.starred", run: go("starred") },
      { id: "go.snoozed", label: t("Go to Snoozed"), group: t("Go to"), shortcut: "go.snoozed", run: go("snoozed") },
      { id: "go.followups", label: t("Go to Follow-ups"), group: t("Go to"), run: go("followups") },
      { id: "go.screener", label: t("Go to Screener"), group: t("Go to"), run: go("screener") },
      { id: "go.drafts", label: t("Go to Drafts"), group: t("Go to"), shortcut: "go.drafts", run: go("drafts") },
      { id: "go.scheduled", label: t("Go to Scheduled"), group: t("Go to"), keywords: "outbox failed", run: go("scheduled") },
      { id: "go.sent", label: t("Go to Sent"), group: t("Go to"), shortcut: "go.sent", run: go("sent") },
      { id: "go.archive", label: t("Go to Archive"), group: t("Go to"), shortcut: "go.archive", run: go("archive") },
      { id: "go.all", label: t("Go to All mail"), group: t("Go to"), shortcut: "go.all", run: go("all") },
      { id: "go.spam", label: t("Go to Spam"), group: t("Go to"), run: go("spam") },
      { id: "go.trash", label: t("Go to Trash"), group: t("Go to"), run: go("trash") },
      ...mailboxes.map((m) => ({ id: `go.mailbox.${m.id}`, label: t("Inbox of {email}", { email: m.email }), group: t("Go to"), keywords: m.providerLabel, run: () => r().goView("inbox", { mailbox: m.id }) })),
      ...folders
        .filter((f) => f.role === "custom" && !f.hidden)
        .map((f) => ({ id: `go.folder.${f.id}`, label: f.path, group: t("Folders"), keywords: mailboxes.find((m) => m.id === f.mailboxId)?.email, run: go(`folder:${f.id}`) })),
      ...tags.map((tg) => ({ id: `go.tag.${tg.id}`, label: tg.name, group: t("Tags"), keywords: "tag label", run: go(`tag:${tg.id}`) })),
      { id: "space.all", label: t("Show all mailboxes"), group: t("Spaces"), run: () => setSpace(null) },
      ...spaces.map((s) => ({ id: `space.${s.id}`, label: t("Switch to {space}", { space: s.name }), group: t("Spaces"), keywords: "space", run: () => setSpace(s.id) })),
      // Settings & app
      { id: "go.settings", label: t("Open settings"), group: t("App"), shortcut: "go.settings", keywords: "preferences", run: () => r().navigate("/settings") },
      ...settingsSections(hub?.capabilities).filter((s) => !s.admin || isAdmin).map((s) => ({ id: `settings.${s.id}`, label: t("Settings: {section}", { section: t(s.label) }), group: t("App"), keywords: s.keywords, run: () => r().navigate(`/settings/${s.id}`) })),
      { id: "app.addMailbox", label: t("Add a mailbox…"), group: t("App"), keywords: "connect account gmail outlook imap", run: () => ui.set({ addMailboxOpen: true }) },
      ...(typeof desktop?.openDesktopOptions === "function"
        ? [{ id: "app.desktopOptions", label: t("Desktop app options…"), group: t("App"), keywords: "tray menu bar login spelling quick compose", run: () => desktop!.openDesktopOptions!() }]
        : []),
      { id: "app.pair", label: t("Connect a device…"), group: t("App"), keywords: "pair qr phone computer code", run: () => ui.set({ pairOpen: true }) },
      { id: "app.theme.dark", label: t("Theme: dark"), group: t("App"), keywords: "appearance night", run: () => updateSettings({ theme: "dark" }) },
      { id: "app.theme.light", label: t("Theme: light"), group: t("App"), keywords: "appearance day", run: () => updateSettings({ theme: "light" }) },
      { id: "app.theme.system", label: t("Theme: match system"), group: t("App"), keywords: "appearance auto", run: () => updateSettings({ theme: "system" }) },
      { id: "app.density", label: compact ? t("Density: comfortable") : t("Density: compact"), group: t("App"), keywords: "rows spacing", run: () => updateSettings({ density: compact ? "comfortable" : "compact" }) },
      { id: "app.pane.right", label: t("Reading pane: right"), group: t("App"), run: () => updateSettings({ readingPane: "right" }) },
      { id: "app.pane.bottom", label: t("Reading pane: bottom"), group: t("App"), run: () => updateSettings({ readingPane: "bottom" }) },
      { id: "app.pane.off", label: t("Reading pane: off"), group: t("App"), run: () => updateSettings({ readingPane: "off" }) },
      // A phone never shows the table, so it isn't offered there.
      ...(columnsCap && !isPhone()
        ? [{ id: "app.columns", label: columns ? t("Use row layout") : t("Use column layout"), group: t("App"), keywords: "column layout table list mail spalten", run: () => updateSettings({ listLayout: columns ? "rows" : "columns" }) }]
        : []),
      { id: "app.sidebar", label: t("Show or hide the sidebar"), group: t("App"), shortcut: "app.sidebar", keywords: "toggle collapse", run: toggleSidebar },
      { id: "view.textBigger", label: t("Bigger text"), group: t("App"), shortcut: "view.textBigger", keywords: "zoom font size larger", run: () => zoomReading(1) },
      { id: "view.textSmaller", label: t("Smaller text"), group: t("App"), shortcut: "view.textSmaller", keywords: "zoom font size", run: () => zoomReading(-1) },
      { id: "view.textReset", label: t("Reset text size"), group: t("App"), shortcut: "view.textReset", keywords: "zoom font size 100", run: () => zoomReading(0) },
      { id: "app.undo", label: t("Undo the last action"), group: t("App"), shortcut: "app.undo", run: () => void undoLastAction() },
      { id: "app.help", label: t("Keyboard shortcuts"), group: t("App"), shortcut: "app.help", run: () => ui.set({ helpOpen: true }) },
      { id: "app.palette", label: t("Command palette"), group: t("App"), shortcut: "app.palette", run: () => ui.set({ paletteOpen: !ui.get().paletteOpen }) },
      { id: "app.signOut", label: t("Sign out"), group: t("App"), keywords: "log out", run: () => ui.set({ signOutOpen: true }) },
    ];
    return { commands: list, byId: new Map(list.map((c) => [c.shortcut ?? c.id, c.run])) };
  }, [enabled, mc, actions, folders, tags, mailboxes, spaces, identities, isAdmin, hub, compact, steps, columns, columnsCap]);
}
