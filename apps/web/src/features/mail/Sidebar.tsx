import { UNIFIED_VIEWS } from "@postern/core";
import { withWordmark } from "../plus/PlusWordmark";
import type { Folder, ID, Mailbox } from "@postern/protocol";
import {
  AlarmClock,
  Archive,
  BellRing,
  Check,
  ChevronDown,
  ChevronRight,
  CircleAlert,
  Clock,
  CloudOff,
  FileText,
  Folder as FolderIcon,
  Inbox,
  Layers,
  Lock,
  MailMinus,
  Mails,
  Plus,
  RefreshCw,
  Send,
  Settings,
  ShieldAlert,
  SquarePen,
  Star,
  Trash2,
  TriangleAlert,
  UserCheck,
  WifiOff,
} from "lucide-react";
import { Children, Fragment, isValidElement, memo, useMemo, useState, type ReactNode } from "react";
import { Link, NavLink } from "react-router";
import { useCollection, useConnection, useEngineStatus, useShortcutKeys, useSingleton, useSorted } from "../../app/hooks";
import { useSession } from "../../app/session";
import { setSpace, ui, useMailRoute, viewPath, writeLS, type AnyView } from "../../app/ui";
import { Avatar, cx, IconButton, Logo, Menu, MenuContent, MenuItem, MenuLabel, MenuSep, MenuTrigger, Popover, Tip } from "../../components/ui";
import { hubStatusText } from "../../lib/hubStatus";
import { formatCount, plural, t } from "../../lib/i18n";
import { openCompose } from "../compose/store";
import { useQueueAttention } from "../settings/ruleQueueCount";
import { AttachmentsNavItem, SavedSearchesSection } from "./SavedSearches";
import { favoriteFolders, folderName, sidebarFolders } from "./folderModel";
import { folderUi, FolderRow, MailboxRow, useDrop, useMailDrops, type Drop } from "./FolderMenu";
import { folderShowsUnread, footerStatus, foldersByMailbox, outboxSummary, placeFitsSpace, viewCount, type NavCount } from "./sidebarModel";

const VIEW_ICONS: Record<string, ReactNode> = {
  inbox: <Inbox />,
  starred: <Star />,
  snoozed: <AlarmClock />,
  followups: <BellRing />,
  screener: <UserCheck />,
  sent: <Send />,
  all: <Mails />,
  archive: <Archive />,
  spam: <ShieldAlert />,
  trash: <Trash2 />,
  drafts: <FileText />,
  scheduled: <Clock />,
};

/** Big counts stay readable in a narrow column. */
function short(n: number): string {
  return n > 9999 ? `${formatCount(Math.floor(n / 1000))}k` : formatCount(n);
}

function CountBadge({ count }: { count: NavCount }) {
  if (!count) return null;
  const label =
    count.kind === "unread" ? plural(count.n, "{n} unread", "{n} unread") : count.kind === "failed" ? plural(count.n, "{n} couldn't be sent", "{n} couldn't be sent") : plural(count.n, "{n} item", "{n} items");
  return (
    <span className={cx("nav-count tabular", count.kind === "unread" && "is-unread", count.kind === "failed" && "is-failed")} aria-label={label}>
      {count.kind === "failed" && <CircleAlert aria-hidden />}
      {short(count.n)}
    </span>
  );
}

function NavItem({ to, icon, label, count, active, dotColor, iconColor, depth = 0, onClick, title, drop, notify }: { to: string; icon?: ReactNode; label: string; count?: NavCount; active: boolean; dotColor?: string; iconColor?: string; depth?: number; onClick?: () => void; title?: string; drop?: Drop; notify?: boolean }) {
  // Conversations dragged from the list can be dropped here (folder rows get theirs from FolderRow).
  const { over, handlers } = useDrop(drop);
  return (
    <Link to={to} className={cx("nav-item no-drag", active && "is-active", over && "is-drop-target")} aria-current={active ? "page" : undefined} style={depth ? ({ "--depth": depth } as React.CSSProperties) : undefined} onClick={onClick} title={title} {...handlers}>
      {dotColor ? <span className="nav-dot" style={{ background: dotColor }} /> : <span className="nav-icon" style={iconColor ? { color: iconColor } : undefined}>{icon}</span>}
      <span className="nav-label">{label}</span>
      {notify && <BellRing className="nav-notify" role="img" aria-label={t("Notifies about new mail")} />}
      <CountBadge count={count ?? null} />
    </Link>
  );
}

/** Rule mail that couldn't be sent waits for the user: a way to it from the mail screen. */
function RuleQueueLink({ onClick }: { onClick: () => void }) {
  const n = useQueueAttention();
  if (!n) return null;
  return (
    <Link to="/settings/rule-queue" className="nav-item no-drag rule-attn" onClick={onClick}>
      <span className="nav-icon">
        <TriangleAlert />
      </span>
      <span className="nav-label">{t("Rule mail needs you")}</span>
      <span className="nav-count is-unread">{formatCount(n)}</span>
    </Link>
  );
}

/**
 * The mark next to a mailbox that needs attention. Clicking or tapping it says what is wrong in
 * plain words and what to do, so nothing has to be guessed from an icon (or found by hovering).
 */
function MailboxHealth({ mb, onNavigate }: { mb: Mailbox; onNavigate: () => void }) {
  const [open, setOpen] = useState(false);
  if (mb.status === "backfilling" || mb.status === "connecting") {
    const pct = Math.round((mb.backfill?.progress ?? 0) * 100);
    return (
      <span className="health health-sync" role="img" aria-label={t("Downloading mail, {pct}% done", { pct })}>
        <span className="health-ring" style={{ "--p": `${pct}%` } as React.CSSProperties} aria-hidden />
        <span className="tabular" aria-hidden>
          {pct}%
        </span>
      </span>
    );
  }
  if (mb.status === "paused") return <span className="health">{t("Paused")}</span>;
  if (mb.status !== "auth_error" && mb.status !== "degraded") return null;
  const auth = mb.status === "auth_error";
  // statusMessage is a full sentence from the Hub: shown as it is.
  const problem = mb.statusMessage || (auth ? t("{email} needs you to sign in again.", { email: mb.email }) : t("Having trouble getting new mail."));
  const go = () => {
    setOpen(false);
    onNavigate();
  };
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      side="right"
      className="health-pop"
      trigger={
        auth ? (
          <button type="button" className="health health-error health-btn no-drag" title={problem}>
            <CircleAlert aria-hidden /> {t("Reconnect")}
          </button>
        ) : (
          <button type="button" className="health health-warn health-btn no-drag" title={problem} aria-label={t("Problem with {email}", { email: mb.email })}>
            <TriangleAlert aria-hidden />
          </button>
        )
      }
    >
      <strong>{mb.email}</strong>
      <span>{problem}</span>
      <span className="hint">{auth ? t("New mail only arrives again once you have signed in.") : t("The mailbox page shows more.")}</span>
      <Link to={auth ? `/settings/mailboxes?reconnect=${encodeURIComponent(mb.id)}` : "/settings/mailboxes"} className="btn btn-sm btn-primary" onClick={go}>
        {auth ? t("Sign in again") : t("Open mailbox")}
      </Link>
    </Popover>
  );
}

const ROLE_ICON: Partial<Record<Folder["role"], ReactNode>> = {
  inbox: <Inbox />,
  sent: <Send />,
  drafts: <FileText />,
  archive: <Archive />,
  trash: <Trash2 />,
  spam: <ShieldAlert />,
  all: <Mails />,
  starred: <Star />,
};

const folderCount = (f: Folder): NavCount => (!folderShowsUnread(f.role) || !f.unreadCount ? null : { kind: "unread", n: f.unreadCount });

const MailboxSection = memo(function MailboxSection({ mb, folders, inboxUnread, currentView, currentMailbox, onNavigate, drops }: { mb: Mailbox; folders: readonly Folder[]; inboxUnread: number; currentView: string; currentMailbox?: string; onNavigate: () => void; drops: ReturnType<typeof useMailDrops> }) {
  const key = `mc-mb-open-${mb.id}`;
  const [open, setOpen] = useState(() => {
    try {
      const saved = localStorage.getItem(key);
      return saved ? saved === "1" : currentMailbox === mb.id;
    } catch {
      return false;
    }
  });
  const toggle = () => {
    setOpen((o) => {
      writeLS(key, o ? "0" : "1");
      return !o;
    });
  };
  const showHidden = folderUi.useStore((s) => s.showHidden);
  const { system, custom } = useMemo(() => sidebarFolders(folders, showHidden), [folders, showHidden]);
  return (
    <div className="mb-section" style={{ "--mb": mb.color } as React.CSSProperties}>
      <MailboxRow mailbox={mb} drop={drops.mailbox(mb)}>
        <button type="button" className="mb-toggle no-drag" onClick={toggle} aria-expanded={open} aria-label={open ? t("Hide the folders of {name}", { name: mb.email }) : t("Show the folders of {name}", { name: mb.email })}>
          {open ? <ChevronDown /> : <ChevronRight />}
        </button>
        <Link to={viewPath("inbox", { mailbox: mb.id })} className={cx("mb-name no-drag", currentView === "inbox" && currentMailbox === mb.id && "is-active")} onClick={onNavigate} title={`${mb.email} · ${mb.providerLabel}`}>
          <span className="mb-tab" />
          <span className="mb-email">{mb.email}</span>
        </Link>
        <MailboxHealth mb={mb} onNavigate={onNavigate} />
        {inboxUnread > 0 && mb.status === "live" && <CountBadge count={{ kind: "unread", n: inboxUnread }} />}
      </MailboxRow>
      {open && (
        <div className="mb-folders">
          {system.map((f) => (
            <FolderRow key={f.id} folder={f} drop={drops.folder(f)}>
              <NavItem to={viewPath(`folder:${f.id}`)} icon={ROLE_ICON[f.role] ?? <FolderIcon />} iconColor={f.color || undefined} label={folderName(f)} count={folderCount(f)} active={currentView === `folder:${f.id}`} onClick={onNavigate} notify={f.notify} />
            </FolderRow>
          ))}
          {custom.map(({ folder: f, depth }) => (
            <FolderRow key={f.id} folder={f} drop={drops.folder(f)}>
              <NavItem to={viewPath(`folder:${f.id}`)} icon={<FolderIcon />} iconColor={f.color || undefined} label={f.name} title={f.path !== f.name ? f.path : undefined} count={folderCount(f)} active={currentView === `folder:${f.id}`} depth={depth} onClick={onNavigate} notify={f.notify} />
            </FolderRow>
          ))}
        </div>
      )}
    </div>
  );
});

function SpaceSwitcher() {
  const spaces = useSorted("space");
  const folders = useCollection("folder");
  const route = useMailRoute();
  const spaceId = ui.useStore((s) => s.spaceId);
  const current = spaces.find((s) => s.id === spaceId);
  if (!spaces.length) return null;
  const pick = (id: ID | null) => {
    setSpace(id);
    // A folder or mailbox outside the new space would leave an empty list: go to its Inbox instead.
    const ids = id ? (spaces.find((s) => s.id === id)?.mailboxIds ?? null) : null;
    if (route.inMail && !placeFitsSpace({ view: route.view, mailbox: route.mailbox, spaceMailboxIds: ids, folderMailbox: (f) => folders.get(f)?.mailboxId })) route.goView("inbox");
  };
  return (
    <Menu>
      <MenuTrigger asChild>
        <button type="button" className="space-switch no-drag" aria-label={t("Switch space, now {space}", { space: current?.name ?? t("All mailboxes") })}>
          {current ? <span className="space-swatch" style={{ background: current.color }} /> : <Layers className="space-all-icon" aria-hidden />}
          <span className="space-name">{current?.name ?? t("All mailboxes")}</span>
          <ChevronDown className="space-chev" />
        </button>
      </MenuTrigger>
      <MenuContent>
        <MenuLabel>{t("Spaces")}</MenuLabel>
        <MenuItem icon={<Layers />} onSelect={() => pick(null)} right={!current ? <Check size={14} /> : undefined}>
          {t("All mailboxes")}
        </MenuItem>
        {spaces.map((s) => (
          <MenuItem key={s.id} icon={<span className="dot" style={{ "--dot": s.color } as React.CSSProperties} />} onSelect={() => pick(s.id)} right={current?.id === s.id ? <Check size={14} /> : undefined}>
            {s.name}
          </MenuItem>
        ))}
        <MenuSep />
        <MenuItem icon={<Settings />} onSelect={() => route.navigate("/settings/spaces")}>
          {t("Edit spaces…")}
        </MenuItem>
      </MenuContent>
    </Menu>
  );
}

function FooterStatusLine() {
  const conn = useConnection();
  const mailboxes = useCollection("mailbox");
  const locked = ui.useStore((u) => u.locked);
  const s = useMemo(() => footerStatus(conn, [...mailboxes.values()], locked), [conn, mailboxes, locked]);
  let text: ReactNode;
  switch (s.kind) {
    case "offline":
      text = (
        <>
          <WifiOff aria-hidden /> {t("Offline. Changes are sent when you're back.")}
        </>
      );
      break;
    case "reconnect":
      text = (
        <>
          <CircleAlert aria-hidden /> {plural(s.n, "{n} mailbox needs you to sign in again", "{n} mailboxes need you to sign in again")}
        </>
      );
      break;
    case "trouble":
      text = (
        <>
          <TriangleAlert aria-hidden /> {plural(s.n, "{n} mailbox has trouble getting mail", "{n} mailboxes have trouble getting mail")}
        </>
      );
      break;
    case "downloading":
      text = t("Downloading mail, {pct}% done", { pct: s.n });
      break;
    case "connecting":
      text = t("Connecting…");
      break;
    case "locked":
      text = (
        <>
          <Lock aria-hidden /> {t("Mail is locked")}
        </>
      );
      break;
    case "none":
      text = t("No mailboxes yet");
      break;
    default:
      text = t("Up to date");
  }
  return (
    <span className={cx("me-status", `is-${s.tone}`)} role="status">
      {wrapText(text)}
    </span>
  );
}

/** Narrow windows: going somewhere from the slide-in sidebar puts it away. */
const closeDrawer = () => ui.set({ sidebarOpen: false });

export function Sidebar() {
  const route = useMailRoute();
  const { hub, fake } = useSession();
  const counts = useSingleton("counts");
  const syncedUser = useSingleton("user");
  // While the data is locked the synced profile can't load; the session still says who this is.
  const sessionUser = ui.useStore((u) => u.sessionUser);
  const user = syncedUser ?? sessionUser;
  const mailboxes = useSorted("mailbox");
  const folders = useCollection("folder");
  const tags = useSorted("tag");
  const drafts = useCollection("draft");
  const outbox = useCollection("outbox");
  const spaces = useCollection("space");
  const settings = useSingleton("settings");
  const conn = useConnection();
  const engineStatus = useEngineStatus();
  const hubStatus = hubStatusText(engineStatus);
  const composeKeys = useShortcutKeys("compose.new");
  const settingsKeys = useShortcutKeys("go.settings");
  const spaceId = route.spaceId;
  const space = spaceId ? spaces.get(spaceId) : undefined;
  const visibleMailboxes = useMemo(() => (space ? mailboxes.filter((m) => space.mailboxIds.includes(m.id)) : mailboxes), [mailboxes, space]);
  const byMailbox = useMemo(() => foldersByMailbox(folders.values()), [folders]);
  const showHidden = folderUi.useStore((s) => s.showHidden);
  const favorites = useMemo(() => favoriteFolders(folders.values(), visibleMailboxes, showHidden), [folders, visibleMailboxes, showHidden]);
  const drops = useMailDrops();
  const out = useMemo(() => outboxSummary(outbox.values()), [outbox]);
  // Before the first sync of a fresh sign-in the store is empty: don't offer "Add your first mailbox" yet.
  const bootstrapped = mailboxes.length > 0 || !!conn.lastSyncAt;

  const ordered: Array<{ id: AnyView; label: string; count: NavCount }> = [];
  for (const v of UNIFIED_VIEWS) {
    if (v.id === "screener" && !settings.screener) continue;
    if (v.id === "sent") {
      ordered.push({ id: "drafts", label: t("Drafts"), count: drafts.size ? { kind: "items", n: drafts.size } : null });
      // Failed sends are listed under Scheduled: the entry shows whenever there is one.
      if (out.show) ordered.push({ id: "scheduled", label: t("Scheduled"), count: out.count });
    }
    ordered.push({ id: v.id, label: t(v.id === "archive" ? "Archive|folder" : v.label), count: viewCount(v.id, counts) });
  }
  const mailboxById = new Map(mailboxes.map((m) => [m.id, m]));
  const noFolders: readonly Folder[] = [];

  return (
    <nav className="sidebar" aria-label={t("Mailboxes and folders")}>
      <div className="sidebar-top drag-region">
        <div className="brand">
          <Logo size={24} />
          <span className="brand-name" title={hub?.name}>
            {withWordmark(hub?.name ?? "Postern")}
          </span>
        </div>
        <IconButton
          className="no-drag"
          label={t("New message")}
          keys={composeKeys}
          onClick={() => {
            closeDrawer();
            openCompose({});
          }}
        >
          <SquarePen />
        </IconButton>
      </div>
      <div className="sidebar-space">
        <SpaceSwitcher />
      </div>
      <div className="sidebar-scroll">
        <div className="nav-group">
          {ordered.map((v) => (
            <NavItem key={v.id} to={viewPath(v.id)} icon={VIEW_ICONS[v.id]} label={v.label} count={v.count} active={route.view === v.id && !route.mailbox} onClick={closeDrawer} drop={drops.view(v.id)} />
          ))}
          {/* Manage subscriptions: every list and newsletter, unsubscribe and clear out in one place. */}
          <NavItem to="/settings/subscriptions" icon={<MailMinus />} label={t("Subscriptions")} active={false} onClick={closeDrawer} />
          <AttachmentsNavItem />
        </div>

        <SavedSearchesSection />

        {favorites.length > 0 && (
          <div className="nav-group">
            <div className="nav-heading">{t("Favorites")}</div>
            {favorites.map((f) => (
              <FolderRow key={f.id} folder={f} drop={drops.folder(f)}>
                <NavItem to={viewPath(`folder:${f.id}`)} dotColor={mailboxById.get(f.mailboxId)?.color} label={f.role === "inbox" ? `${folderName(f)} · ${mailboxById.get(f.mailboxId)?.email ?? ""}` : folderName(f)} title={`${f.path} · ${mailboxById.get(f.mailboxId)?.email ?? ""}`} count={folderCount(f)} active={route.view === `folder:${f.id}`} onClick={closeDrawer} />
              </FolderRow>
            ))}
          </div>
        )}

        <div className="nav-group">
          <div className="nav-heading">
            {t("Mailboxes")}
            <IconButton size="sm" className="nav-heading-action no-drag" label={t("Add a mailbox")} tipSide="right" onClick={() => ui.set({ addMailboxOpen: true, sidebarOpen: false })}>
              <Plus />
            </IconButton>
          </div>
          {visibleMailboxes.map((mb) => (
            <MailboxSection key={mb.id} mb={mb} folders={byMailbox.get(mb.id) ?? noFolders} inboxUnread={counts?.mailboxes[mb.id]?.inboxUnread ?? 0} currentView={route.view} currentMailbox={route.mailbox} onNavigate={closeDrawer} drops={drops} />
          ))}
          {bootstrapped && !mailboxes.length && (
            <button type="button" className="nav-item nav-add no-drag" onClick={() => ui.set({ addMailboxOpen: true, sidebarOpen: false })}>
              <span className="nav-icon">
                <Plus />
              </span>
              <span className="nav-label">{t("Add your first mailbox")}</span>
            </button>
          )}
        </div>

        {tags.length > 0 && (
          <div className="nav-group">
            <div className="nav-heading">{t("Tags")}</div>
            {tags.map((tag) => {
              const n = counts?.tags[tag.id]?.unread ?? 0;
              return <NavItem key={tag.id} to={viewPath(`tag:${tag.id}`)} dotColor={tag.color} label={tag.name} count={n ? { kind: "unread", n } : null} active={route.view === `tag:${tag.id}`} onClick={closeDrawer} drop={drops.tag(tag.id)} />;
            })}
          </div>
        )}
      </div>
      {fake && (
        <div className="demo-strip">
          <span className="chip">{t("Demo")}</span>
          <button type="button" className="link-btn" onClick={() => fake.deliverRandom()}>
            {t("Simulate new mail")}
          </button>
          {engineStatus && (
            <button type="button" className="link-btn" onClick={() => fake.setHubOnline(!engineStatus.hubOnline)}>
              {engineStatus.hubOnline ? t("Take Hub offline") : t("Bring Hub back")}
            </button>
          )}
        </div>
      )}
      {conn.status !== "offline" && hubStatus && (
        // This device fetches mail itself: the Hub is away (or catching up on what changed meanwhile). Mail keeps working.
        <Tip label={<span className="tooltip-text">{hubStatus.tip}</span>} side="top">
          <div className={cx("hub-link", `is-${hubStatus.tone}`)} role="status" tabIndex={0} aria-label={`${hubStatus.label}. ${hubStatus.tip}`}>
            {hubStatus.tone === "offline" ? <CloudOff aria-hidden /> : <RefreshCw className="spin-slow" aria-hidden />}
            <span className="hub-link-title">{hubStatus.title}</span>
            {hubStatus.detail && <span className="hub-link-detail">· {hubStatus.detail}</span>}
          </div>
        </Tip>
      )}
      <RuleQueueLink onClick={closeDrawer} />
      <div className="sidebar-foot">
        <NavLink to="/settings/account" className="me no-drag" onClick={closeDrawer}>
          <Avatar address={user ? { name: user.name, email: user.email } : undefined} size={26} />
          <span className="me-text">
            <span className="me-name">{user?.name}</span>
            <FooterStatusLine />
          </span>
        </NavLink>
        <IconButton
          className="no-drag"
          label={t("Settings")}
          keys={settingsKeys}
          onClick={() => {
            closeDrawer();
            route.navigate("/settings");
          }}
        >
          <Settings />
        </IconButton>
      </div>
    </nav>
  );
}

/** The status's words in their own box, so a long one ends in "…" (ellipsis needs an element, not bare text in a flex row). */
function wrapText(node: ReactNode): ReactNode {
  if (typeof node === "string") return <span className="me-status-text">{node}</span>;
  if (isValidElement<{ children?: ReactNode }>(node) && node.type === Fragment) {
    const kids = Children.toArray(node.props.children);
    return kids.map((k, i) => (typeof k === "string" ? <span key={i} className="me-status-text">{k.trim()}</span> : k));
  }
  return node;
}
