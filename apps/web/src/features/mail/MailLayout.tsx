import { parseMailto } from "@postern/core";
import { useEffect, useLayoutEffect, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { Navigate, useParams, useSearchParams } from "react-router";
import { desktop } from "../../app/client";
import { useCollection, useConnection, useHasCapability, useSettings } from "../../app/hooks";
import { useMC } from "../../app/session";
import { isLocalView, ui, useMailRoute } from "../../app/ui";
import { ErrorBoundary } from "../../components/ErrorBoundary";
import { cx } from "../../components/ui";
import { t } from "../../lib/i18n";
import { ComposerView, preloadComposer } from "../compose/LazyComposer";
import { bodyFromText } from "../compose/shared";
import { compose, openCompose } from "../compose/store";
import { AttachmentsView } from "./AttachmentsView";
import { isPhone } from "./columns";
import { BOTTOM_MIN_ROWS, clampListWidth, effectivePane, loadListWidth, previewLinesThatFit, saveListWidth, usualListWidth } from "./layout";
import { ListDivider } from "./ListDivider";
import { HEADER_HEIGHT, rowHeight, TABLE_HEAD_HEIGHT, TABLE_ROW_HEIGHT, TABLE_SECTION_HEIGHT } from "./listModel";
import { DraftsList, ScheduledList } from "./LocalViews";
import { Pickers } from "./Pickers";
import { ReadingPane } from "./ReadingPane";
import { Sidebar } from "./Sidebar";
import { ThreadList } from "./ThreadList";
import { Welcome } from "./Welcome";

/**
 * Floating and full-screen composers. Drawn into <body>, outside the mail screen: when Settings
 * is open the mail screen is kept but hidden and inert, and a composer must stay usable there.
 */
function ComposeHost({ openThreadId }: { openThreadId: string | null }) {
  const windows = compose.useStore((s) => s.windows);
  const floating = windows.filter((w) => !w.threadId || w.threadId !== openThreadId || w.full);
  if (!floating.length || typeof document === "undefined") return null;
  const full = floating.filter((w) => w.full);
  const docked = floating.filter((w) => !w.full);
  return createPortal(
    <>
      {docked.length > 0 && (
        <div className="compose-dock">
          {docked.map((w) => (
            <ErrorBoundary key={w.key} variant="pane">
              <ComposerView win={w} />
            </ErrorBoundary>
          ))}
        </div>
      )}
      {full.map((w) => (
        <div key={w.key} className="compose-full-overlay">
          <ErrorBoundary variant="pane">
            <ComposerView win={w} />
          </ErrorBoundary>
        </div>
      ))}
    </>,
    document.body,
  );
}

/**
 * The room list and message share, and how tall the list's head is. Measured before the first
 * paint, so the layout never shows one arrangement and then jumps to another.
 */
function useRoom(main: HTMLElement | null, key: string) {
  const [room, setRoom] = useState({ width: 0, height: 0, head: 0 });
  useLayoutEffect(() => {
    if (!main || typeof ResizeObserver === "undefined") return;
    const head = main.querySelector<HTMLElement>(".list-head");
    const measure = () =>
      setRoom((prev) => {
        // A list that is hidden behind the message measures nothing: what was there before holds.
        const next = { width: main.clientWidth || prev.width, height: main.clientHeight || prev.height, head: head?.offsetHeight || prev.head };
        return next.width === prev.width && next.height === prev.height && next.head === prev.head ? prev : next;
      });
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(main);
    if (head) ro.observe(head);
    return () => ro.disconnect();
  }, [main, key]);
  return room;
}

const isMacDesktop = desktop?.platform === "darwin";

export function MailLayout() {
  const mc = useMC();
  const route = useMailRoute();
  const settings = useSettings();
  const params = useParams();
  const sidebarOpen = ui.useStore((s) => s.sidebarOpen);
  const collapsed = ui.useStore((s) => s.sidebarCollapsed);
  const locked = ui.useStore((s) => s.locked);
  const mailboxes = useCollection("mailbox");
  const conn = useConnection();

  // mailto: links routed to the web app (PWA protocol handler: /mail/inbox?mailto=…).
  const [search, setSearch] = useSearchParams();
  useEffect(() => {
    const raw = search.get("mailto");
    if (!raw) return;
    const p = parseMailto(raw);
    if (p) openCompose({ initial: { to: p.to, cc: p.cc, bcc: p.bcc, subject: p.subject, html: bodyFromText(p.body) } });
    const next = new URLSearchParams(search);
    next.delete("mailto");
    setSearch(next, { replace: true });
  }, [search, setSearch]);

  // Load the editor in the background once the inbox is up.
  useEffect(() => {
    const ric = (window as unknown as { requestIdleCallback?: (cb: () => void) => void }).requestIdleCallback ?? ((cb: () => void) => setTimeout(cb, 1500));
    ric(preloadComposer);
  }, []);

  // Counts follow the current space.
  useEffect(() => {
    mc.sync.setCountsScope({ space: route.spaceId ?? undefined });
  }, [mc, route.spaceId]);

  const columnsCap = useHasCapability("listColumns");
  const [main, setMain] = useState<HTMLElement | null>(null);
  const room = useRoom(main, route.view);
  const [listSplit, setListSplit] = useState(loadListWidth);

  if (!params.view) return <Navigate to="/mail/inbox" replace />;

  const hasThread = !!route.threadId;
  const columns = columnsCap && settings.listLayout === "columns";
  const local = isLocalView(route.view);
  const table = columns && !isPhone();
  const compact = settings.density === "compact";
  // The list's head and five conversations; two section headings ("Pinned", "Today") must not cost one.
  // (+4: the pane's lines.)
  const listMin = (lines: number) =>
    4 + room.head + (table ? TABLE_HEAD_HEIGHT + 2 * TABLE_SECTION_HEIGHT + BOTTOM_MIN_ROWS * TABLE_ROW_HEIGHT[compact ? "compact" : "comfortable"] : 2 * HEADER_HEIGHT + BOTTOM_MIN_ROWS * rowHeight(settings.density, lines));
  const wantedLines = settings.previewLines ?? 2;
  const previewLines = settings.readingPane === "bottom" && !table && !compact ? previewLinesThatFit(wantedLines, room.height, listMin) : wantedLines;
  const listMinHeight = listMin(previewLines);
  const pane = effectivePane(settings.readingPane, { width: room.width, height: room.height, table, listMinHeight });
  // Beside each other, the table's width is the person's own (this device).
  const divided = table && pane === "right" && room.width > 0 && !local;
  const listWidth = divided ? (listSplit === null ? usualListWidth(room.width) : clampListWidth(listSplit, room.width)) : 0;
  const mainStyle = { ...(divided ? { "--list-split": `${listWidth}px` } : null), ...(pane === "bottom" ? { "--list-min": `${listMinHeight}px` } : null) } as CSSProperties;
  // Signed in and synced, but no mailbox yet: a welcome instead of an empty inbox.
  const welcome = !local && mailboxes.size === 0 && !!conn.lastSyncAt;

  return (
    <div className={cx("app", collapsed && "is-collapsed", sidebarOpen && "is-drawer-open", `pane-${pane}`, hasThread && "has-thread", columns && !local && "is-columns", local && "is-local", !!desktop && "is-desktop", isMacDesktop && "is-desktop-mac")}>
      {!welcome && <SkipLinks message={hasThread && !local} />}
      <div className="sidebar-wrap" inert={!sidebarOpen && collapsed ? true : undefined}>
        <ErrorBoundary variant="pane">
          <Sidebar />
        </ErrorBoundary>
      </div>
      {sidebarOpen && <div className="drawer-scrim" onClick={() => ui.set({ sidebarOpen: false })} aria-hidden />}
      <main ref={setMain} className={cx("main", welcome && "is-welcome")} style={mainStyle}>
        {welcome ? (
          <ErrorBoundary variant="pane">
            <Welcome />
          </ErrorBoundary>
        ) : (
          <ErrorBoundary variant="pane" resetKey={`${route.view}|${route.q ?? ""}`}>
            {route.view === "drafts" ? <DraftsList /> : route.view === "scheduled" ? <ScheduledList /> : route.view === "attachments" ? <AttachmentsView /> : <ThreadList maxPreviewLines={pane === "bottom" ? previewLines : undefined} />}
          </ErrorBoundary>
        )}
        {divided && !welcome && main && (
          <ListDivider
            main={main}
            room={room.width}
            width={listWidth}
            onChange={(w) => {
              saveListWidth(w);
              setListSplit(w);
              // The variable was written by the drag: put the usual width back at once on a reset.
              main.style.setProperty("--list-split", `${w ?? usualListWidth(room.width)}px`);
            }}
          />
        )}
        {!local && !welcome && (
          <ErrorBoundary variant="pane" resetKey={route.threadId}>
            <ReadingPane threadId={locked ? null : route.threadId} />
          </ErrorBoundary>
        )}
      </main>
      <ComposeHost openThreadId={route.threadId} />
      {/* Radix portals the pickers into <body>, so they work above Settings too. */}
      <Pickers />
      {/* Phones get "New message" in the list header (it no longer floats over the rows). */}
    </div>
  );
}

/** Move keyboard focus to an element (made focusable for the moment if it isn't). */
function focusTarget(selector: string): void {
  const el = document.querySelector<HTMLElement>(selector);
  if (!el) return;
  if (!el.hasAttribute("tabindex")) el.setAttribute("tabindex", "-1");
  el.focus();
}

/**
 * The first things Tab reaches: jump past the sidebar to the list, or to the open message.
 * Hidden until focused.
 */
function SkipLinks({ message }: { message: boolean }) {
  return (
    <nav className="skip-links" aria-label={t("Skip links")}>
      <a
        href="#message-list"
        className="skip-link"
        onClick={(e) => {
          e.preventDefault();
          focusTarget(".list-scroll");
        }}
      >
        {t("Skip to message list")}
      </a>
      {message && (
        <a
          href="#message"
          className="skip-link"
          onClick={(e) => {
            e.preventDefault();
            focusTarget(".reading-scroll");
          }}
        >
          {t("Skip to message")}
        </a>
      )}
    </nav>
  );
}
