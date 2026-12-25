import { Command } from "cmdk";
import { Dialog as RDialog } from "radix-ui";
import { useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { DesktopMenuCommand } from "@postern/protocol";
import { desktop } from "../../app/client";
import { useSettings, useSorted } from "../../app/hooks";
import { useMC } from "../../app/session";
import { ShellHosted, ui, useMailRoute } from "../../app/ui";
import { Dialog, Keys } from "../../components/ui";
import { menuCommands } from "../../lib/desktopMenu";
import { N_, t } from "../../lib/i18n";
import { defaultKeys, eventCombo, FIXED_KEYS, isTypingTarget, resolveAllBindings, resolveBindings, SequenceMatcher, SHORTCUTS } from "../../lib/shortcuts";
import { useThreadActions } from "../mail/actions";
import { openRow } from "../mail/rows";
import { useAppNotifications } from "../notify";
import { onConversationList, RegistryContext, targetIds, useBuildRegistry, useCommandRegistry, type Cmd } from "./commands";
import { useQuickSteps, useQuickStepShortcuts } from "../mail/QuickSteps";

/** Word-prefix matching (stricter than cmdk's fuzzy default): every typed word must start a word in the item. */
function paletteFilter(value: string, search: string): number {
  const v = value.toLowerCase();
  const terms = search.toLowerCase().trim().split(/\s+/).filter(Boolean);
  if (!terms.length) return 1;
  const words = v.split(/[\s@.:/_-]+/);
  let score = 0;
  for (const term of terms) {
    if (words.some((w) => w.startsWith(term))) score += 2;
    else if (v.includes(term)) score += 1;
    else return 0;
  }
  return score / (terms.length * 2) + (v.startsWith(terms[0]!) ? 0.5 : 0);
}

const GROUP_ORDER: string[] = [N_("Conversation"), N_("Compose"), N_("Navigation"), N_("Go to"), N_("Folders"), N_("Tags"), N_("Spaces"), N_("App")];

/**
 * The command palette. The app shell shows it on every signed-in screen; a screen below the
 * shell that still renders it gets nothing (it would be a second palette).
 */
export function CommandPalette({ commands }: { commands: Cmd[] }) {
  const hosted = useContext(ShellHosted);
  return hosted ? null : <PaletteDialog commands={commands} />;
}

function PaletteDialog({ commands }: { commands: Cmd[] }) {
  const open = ui.useStore((s) => s.paletteOpen);
  const settings = useSettings();
  const bindings = useMemo(() => resolveBindings(settings.customShortcuts, settings.shortcuts), [settings.customShortcuts, settings.shortcuts]);
  const route = useMailRoute();
  const [value, setValue] = useState("");
  const hasTarget = open && onConversationList(route) && targetIds(route.threadId).length > 0;
  const hasThread = open && onConversationList(route) && !!route.threadId;
  const grouped = useMemo(() => {
    const m = new Map<string, Cmd[]>();
    const order = GROUP_ORDER.map((g) => t(g));
    for (const c of commands) {
      const isReply = c.id.startsWith("thread.reply") || c.id === "thread.forward";
      if (isReply ? !hasThread : !hasTarget && c.group === t("Conversation")) continue;
      m.set(c.group, [...(m.get(c.group) ?? []), c]);
    }
    return [...m.entries()].sort((a, b) => order.indexOf(a[0]) - order.indexOf(b[0]));
  }, [commands, hasTarget, hasThread]);
  useEffect(() => {
    if (open) setValue("");
  }, [open]);
  const close = () => ui.set({ paletteOpen: false });
  const search = () => {
    close();
    route.goView("search", { q: value });
  };
  return (
    <RDialog.Root open={open} onOpenChange={(o) => ui.set({ paletteOpen: o })}>
      <RDialog.Portal>
        <RDialog.Overlay className="dialog-overlay palette-overlay" />
        <RDialog.Content className="palette" aria-describedby={undefined}>
          <RDialog.Title className="sr-only">{t("Command palette")}</RDialog.Title>
          <Command className="cmdk" label={t("Command palette")} loop filter={paletteFilter}>
            <Command.Input className="cmdk-input cmdk-input-lg" placeholder={t("Type a command or search…")} value={value} onValueChange={setValue} autoFocus />
            <Command.List className="cmdk-list cmdk-list-lg">
              <Command.Empty className="cmdk-empty">
                {value ? (
                  <button type="button" className="link-btn" onClick={search}>
                    {t("Search mail for “{q}”", { q: value })}
                  </button>
                ) : (
                  t("No matching commands")
                )}
              </Command.Empty>
              {grouped.map(([group, cmds]) => (
                <Command.Group key={group} heading={group} className="cmdk-group">
                  {cmds.map((c) => (
                    <Command.Item
                      key={c.id}
                      value={`${c.label} ${c.keywords ?? ""} ${c.id}`}
                      className="cmdk-item"
                      onSelect={() => {
                        close();
                        // Let the dialog unmount before running (focus returns to the app).
                        setTimeout(c.run, 0);
                      }}
                    >
                      <span style={{ flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis" }}>{c.label}</span>
                      {c.shortcut && bindings.get(c.shortcut) && <Keys keys={bindings.get(c.shortcut)!} />}
                    </Command.Item>
                  ))}
                </Command.Group>
              ))}
              {value.length > 1 && (
                <Command.Group heading={t("Search")} className="cmdk-group" forceMount>
                  <Command.Item value={`search ${value}`} className="cmdk-item" forceMount onSelect={search}>
                    {t("Search mail for “{q}”", { q: value })}
                  </Command.Item>
                </Command.Group>
              )}
            </Command.List>
          </Command>
        </RDialog.Content>
      </RDialog.Portal>
    </RDialog.Root>
  );
}

/** The "?" list of shortcuts. Hosted by the app shell like the palette. */
export function ShortcutHelp() {
  const hosted = useContext(ShellHosted);
  return hosted ? null : <HelpDialog />;
}

function HelpDialog() {
  const open = ui.useStore((s) => s.helpOpen);
  const settings = useSettings();
  const route = useMailRoute();
  const set = settings.shortcuts;
  const bindings = resolveBindings(settings.customShortcuts, set);
  const groups = [...new Set(SHORTCUTS.map((s) => s.group))];
  const close = () => ui.set({ helpOpen: false });
  const rows = (g: string) => [
    ...SHORTCUTS.filter((s) => s.group === g && bindings.has(s.id)).flatMap((s) => {
      // Send follows "Send with" in Reading & sending; ⌘↵ always works as well.
      const keys = s.id === "compose.send" ? settings.sendShortcut : bindings.get(s.id)!;
      // Without a key in this set (or turned off), the row is left out.
      if (!keys || (set === "off" && !keys.startsWith("mod+") && s.id !== "compose.send")) return [];
      const extra = s.id === "compose.send" ? (settings.sendShortcut === "enter" ? ["mod+enter"] : []) : settings.customShortcuts[s.id] === undefined ? defaultKeys(s, set).slice(1) : [];
      return [{ id: s.id, label: s.label, keys, extra: extra.slice(0, 1) }];
    }),
    ...FIXED_KEYS.filter((s) => s.group === g && (s.id !== "fixed.tags" || set !== "off")).map((s) => ({ id: s.id, label: s.label, keys: s.keys, extra: s.id === "fixed.tags" ? ["9"] : ([] as string[]) })),
  ];
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => ui.set({ helpOpen: o })}
      title={t("Keyboard shortcuts")}
      description={
        <>
          {set === "off" ? t("Single-key shortcuts are turned off.") : set === "outlook" ? t("Outlook's keys. They work whenever you're not typing in a text field.") : t("These work whenever you're not typing in a text field.")}{" "}
          <button
            type="button"
            className="link-btn"
            onClick={() => {
              close();
              route.navigate("/settings/shortcuts");
            }}
          >
            {t("Change them in Settings")}
          </button>
        </>
      }
      wide
    >
      <div className="help-grid">
        {groups.map((g) => (
          <section key={g} className="help-group">
            <h3 className="help-heading">{t(g)}</h3>
            {rows(g).map((s) => (
              <div key={s.id} className="help-row">
                <span>{t(s.label)}</span>
                <span className="help-keys">
                  <Keys keys={s.keys} />
                  {s.extra.map((k) => (
                    <span key={k} className="help-keys">
                      <span className="keys-then">{s.id === "fixed.tags" ? t("to") : t("or")}</span>
                      <Keys keys={k} />
                    </span>
                  ))}
                </span>
              </div>
            ))}
          </section>
        ))}
      </div>
    </Dialog>
  );
}

/** Actions that only mean something with a mail list on screen: elsewhere their keys are left alone. */
function needsList(id: string): boolean {
  return id.startsWith("thread.") || id.startsWith("select.") || id === "nav.next" || id === "nav.prev" || id === "nav.open" || id === "nav.back";
}

/** Keys a reading pane or a scrolled area keeps for itself (arrows scroll the message there). */
const SCROLL_KEYS = new Set(["arrowup", "arrowdown"]);

const INTERACTIVE = 'a[href], button, summary, input, select, textarea, [role="button"], [role="link"], [role="menuitem"], [role="tab"], [role="switch"], [role="checkbox"], [role="radio"], [contenteditable="true"]';

/**
 * Global keyboard shortcuts (j/k, e, #, g i …) bound to the command registry. The app shell
 * runs them for every signed-in screen; below the shell this is a no-op.
 */
export function useGlobalShortcuts(byId: Map<string, () => void>) {
  const hosted = useContext(ShellHosted);
  useShortcutListener(byId, !hosted);
}

function useShortcutListener(byId: Map<string, () => void>, enabled: boolean) {
  const settings = useSettings();
  const route = useMailRoute();
  const mc = useMC();
  const actions = useThreadActions();
  const tags = useSorted("tag");
  // 1–9 toggle the tags in the order the sidebar shows them.
  const tagsRef = useRef(tags);
  tagsRef.current = tags;
  const actionsRef = useRef(actions);
  actionsRef.current = actions;
  // Read when a key arrives, so navigating does not tear the listener down and up again.
  const routeRef = useRef(route);
  routeRef.current = route;
  const byIdRef = useRef(byId);
  byIdRef.current = byId;
  useEffect(() => {
    if (!enabled) return;
    const matcher = new SequenceMatcher();
    const bindings = resolveAllBindings(settings.customShortcuts, settings.shortcuts);
    const globalIds = new Set(SHORTCUTS.filter((s) => s.global).map((s) => s.id));
    const off = settings.shortcuts === "off";
    const ownKeys = new Set(bindings.map(([, k]) => k));
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing) return;
      const target = e.target as HTMLElement | null;
      const typing = isTypingTarget(target);
      const inOverlay = !!target?.closest?.('[role="dialog"]:not(.composer), [role="menu"], [role="alertdialog"], .cmdk');
      const combo = eventCombo(e);
      const r = routeRef.current;
      if (combo === "esc" && !typing && !inOverlay) {
        const s = ui.get();
        if (s.sidebarOpen) {
          // Narrow windows: Esc closes the slide-in sidebar first.
          ui.set({ sidebarOpen: false });
          return;
        }
        if (!r.inMail) return;
        if (s.selection.size) {
          ui.set({ selection: new Set() });
          return;
        }
        if (r.threadId) r.closeThread();
        return;
      }
      if (combo === "enter" && !typing && !inOverlay) {
        // A focused button, link or checkbox gets its own Enter.
        if (target?.closest?.(INTERACTIVE) || !onConversationList(r)) return;
        const f = ui.get().focusedId;
        if (f && f !== r.threadId && f !== ui.get().openMessageId) {
          e.preventDefault();
          openRow(mc.store, r, f);
        }
        return;
      }
      // The list is a listbox: Up / Down move its cursor in every set (j / k do too, in Gmail's).
      const inList = !!target?.closest?.('[role="listbox"], [role="grid"]');
      if (SCROLL_KEYS.has(combo) && inList && !ownKeys.has(combo) && !typing && !inOverlay && onConversationList(r)) {
        const run = byIdRef.current.get(combo === "arrowdown" ? "nav.next" : "nav.prev");
        if (run) {
          e.preventDefault();
          run();
        }
        return;
      }
      // 1–9: add or remove the 1st–9th tag (any set but "off"; the user's own keys come first).
      if (/^[1-9]$/.test(combo) && !off && !typing && !inOverlay && !ownKeys.has(combo) && onConversationList(r)) {
        const tag = tagsRef.current[Number(combo) - 1];
        const ids = targetIds(r.threadId, mc.store);
        if (tag && ids.length) {
          e.preventDefault();
          actionsRef.current.tag(ids, tag.id);
        }
        return;
      }
      const allow = (id: string, keys: string) => {
        // Send belongs to the composer.
        if (id === "compose.send") return false;
        if (globalIds.has(id)) return true;
        if (typing || inOverlay) return false;
        // Drafts, Scheduled, Settings: no conversation is on screen to act on.
        if (needsList(id) && !onConversationList(r)) return false;
        // Arrows scroll the message (and move in menus) outside the list.
        if (SCROLL_KEYS.has(keys) && target?.closest?.(".reading-pane, .reading-scroll")) return false;
        if (off) return keys.startsWith("mod+");
        return true;
      };
      const hit = matcher.match(combo, bindings, allow);
      if (hit === "pending") {
        e.preventDefault();
        return;
      }
      if (!hit) return;
      const run = byIdRef.current.get(hit);
      if (!run) return;
      e.preventDefault();
      run();
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
      matcher.reset();
    };
  }, [enabled, settings.customShortcuts, settings.shortcuts, mc]);
}

/**
 * Desktop app: offers the conversation, Go and View commands in the native menus with their
 * current keys, and keeps "enabled" in step with what is on screen. A chosen item comes back
 * through `onCommand` and runs from the registry (see `useAppNotifications`).
 */
function useDesktopMenu(byId: Map<string, () => void>, enabled: boolean) {
  const settings = useSettings();
  const route = useMailRoute();
  const routeRef = useRef(route);
  routeRef.current = route;
  const sent = useRef<string | null>(null);
  const bridge = desktop && typeof desktop.setMenuCommands === "function" ? desktop : null;
  const compact = settings.density === "compact";
  const columns = settings.listLayout === "columns";
  const steps = useQuickSteps();
  const quickMenu = useMemo(() => steps.map((q) => ({ id: q.id, name: q.name, shortcut: q.quickStep?.shortcut })), [steps]);
  useEffect(() => {
    if (!bridge) return;
    const send = (list: DesktopMenuCommand[]) => {
      const key = JSON.stringify(list);
      if (key === sent.current) return;
      sent.current = key;
      try {
        bridge.setMenuCommands!(list);
      } catch {
        /* an older or busy shell: the keys still work in the page */
      }
    };
    if (!enabled) {
      send([]);
      return;
    }
    // Only ⌘/Ctrl and Alt chords become menu keys, so "Single-key shortcuts: off" changes nothing here.
    const bindings = resolveBindings(settings.customShortcuts, settings.shortcuts);
    const update = () => {
      const r = routeRef.current;
      send(menuCommands({ bindings, hasTarget: onConversationList(r) && targetIds(r.threadId).length > 0, available: (id) => byId.has(id), compact, columns, platform: bridge.platform, quickSteps: quickMenu }));
    };
    update();
    // Selection and keyboard focus live in the ui store; the open conversation in the route.
    return ui.subscribe(update);
  }, [bridge, enabled, byId, settings.customShortcuts, settings.shortcuts, compact, columns, route.inMail, route.view, route.threadId, quickMenu]);
}

/**
 * Hosts everything that must work on every signed-in screen, mail or not: the command registry,
 * the keyboard shortcuts, the palette, the shortcut help, new-mail / sent / failed notices, the
 * unread badge and the desktop app's menu commands, mailto: links and notification clicks.
 * Rendered once by the app shell around the routes.
 */
export function AppCommands({ enabled, children }: { enabled: boolean; children: ReactNode }) {
  const registry = useBuildRegistry(enabled);
  useShortcutListener(registry.byId, enabled);
  useAppNotifications(registry.byId, enabled);
  useDesktopMenu(registry.byId, enabled);
  useQuickStepShortcuts(enabled);
  return (
    <RegistryContext.Provider value={enabled ? registry : null}>
      <ShellHosted.Provider value={enabled}>
        {children}
        {enabled && (
          <>
            <PaletteDialog commands={registry.commands} />
            <HelpDialog />
          </>
        )}
      </ShellHosted.Provider>
    </RegistryContext.Provider>
  );
}

export { useCommandRegistry };
