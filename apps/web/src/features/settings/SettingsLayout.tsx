import { Archive, ArrowLeft, ArrowUpDown, Bell, BadgeCheck, BookOpen, FileDown, Palmtree, Columns3, FileText, History, Inbox, Send, Signature, Keyboard, Layers, MailMinus, MonitorSmartphone, Palette, Shield, Sparkles, Tag, User, UserCheck, UserCog, Wand2, Workflow } from "lucide-react";
import { useEffect, useRef, type ReactNode } from "react";
import { Link, Navigate, NavLink, useParams } from "react-router";
import { openExternal } from "../../app/client";
import { useEngineStatus, useSingleton } from "../../app/hooks";
import { useEngine, type EngineInfo } from "../../app/session";
import { lastMailPath } from "../../app/ui";
import { ErrorBoundary } from "../../components/ErrorBoundary";
import { cx } from "../../components/ui";
import { hubStatusText } from "../../lib/hubStatus";
import { formatCount, plural, t } from "../../lib/i18n";
import { AccountSettings, DeviceSettings, SecuritySettings } from "./Account";
import { AdminSettings } from "./Admin";
import { CertificateSettings } from "./Certificates";
import { AiSettings, AppearanceSettings, NotificationSettings, ReadingSettings, ShortcutSettings } from "./General";
import { IdentitySettings, MailboxSettings, RuleSettings, SpaceSettings, SplitSettings, TagSettings, TemplateSettings } from "./Mail";
import { ImportExportSettings } from "./ImportExport";
import { settingsSections } from "./sections";
import { SignatureSettings } from "./Signatures";
import { CapturedSettings, QueueSettings, RuleActivitySettings } from "./RulePages";
import { OutOfOfficeSettings } from "./OutOfOffice";
import { RuleImportSettings } from "./RuleImport";
import { useQueueAttention } from "./ruleQueueCount";
import { SenderSettings } from "./Senders";
import { SubscriptionSettings } from "./Subscriptions";

/** What each section shows; names and order live in sections.ts (shared with the command palette). */
const VIEW: Record<string, { icon: ReactNode; el: ReactNode }> = {
  account: { icon: <User />, el: <AccountSettings /> },
  security: { icon: <Shield />, el: <SecuritySettings /> },
  devices: { icon: <MonitorSmartphone />, el: <DeviceSettings /> },
  mailboxes: { icon: <Inbox />, el: <MailboxSettings /> },
  identities: { icon: <BookOpen />, el: <IdentitySettings /> },
  signatures: { icon: <Signature />, el: <SignatureSettings /> },
  certificates: { icon: <BadgeCheck />, el: <CertificateSettings /> },
  spaces: { icon: <Layers />, el: <SpaceSettings /> },
  tags: { icon: <Tag />, el: <TagSettings /> },
  rules: { icon: <Workflow />, el: <RuleSettings /> },
  "rule-activity": { icon: <History />, el: <RuleActivitySettings /> },
  captured: { icon: <Archive />, el: <CapturedSettings /> },
  "rule-queue": { icon: <Send />, el: <QueueSettings /> },
  senders: { icon: <UserCheck />, el: <SenderSettings /> },
  subscriptions: { icon: <MailMinus />, el: <SubscriptionSettings /> },
  splits: { icon: <Columns3 />, el: <SplitSettings /> },
  templates: { icon: <FileText />, el: <TemplateSettings /> },
  "import-export": { icon: <ArrowUpDown />, el: <ImportExportSettings /> },
  "out-of-office": { icon: <Palmtree />, el: <OutOfOfficeSettings /> },
  "rule-import": { icon: <FileDown />, el: <RuleImportSettings /> },
  notifications: { icon: <Bell />, el: <NotificationSettings /> },
  appearance: { icon: <Palette />, el: <AppearanceSettings /> },
  reading: { icon: <Wand2 />, el: <ReadingSettings /> },
  shortcuts: { icon: <Keyboard />, el: <ShortcutSettings /> },
  ai: { icon: <Sparkles />, el: <AiSettings /> },
  admin: { icon: <UserCog />, el: <AdminSettings /> },
};

/** Desktop app: this device gets mail straight from the providers; the line shows whether its Hub is reachable. */
function HubIndicator({ engine }: { engine: EngineInfo }) {
  const status = hubStatusText(useEngineStatus());
  return (
    <div className={cx("set-conn", status && `is-${status.tone}`)} data-hub-link={status?.tone === "offline" ? "offline" : "connected"} role="note" title={status?.tip ?? t("Your Hub keeps your account, mailbox sign-ins and settings in sync and delivers instant notifications.")}>
      <span className="set-conn-dot" aria-hidden />
      <span className="set-conn-text">
        {t("Your Hub:")}{" "}
        <button type="button" className="set-conn-hub" title={t("Open the web app at {hub}", { hub: engine.hubHost })} onClick={() => openExternal(engine.hubUrl)}>
          {engine.hubHost}
        </button>
        <span className="set-conn-state"> · {status ? status.label : t("Connected")}</span>
      </span>
    </div>
  );
}

export function SettingsLayout() {
  const engine = useEngine();
  const { section } = useParams();
  const user = useSingleton("user");
  const main = useRef<HTMLElement>(null);
  // Every section starts at its top, not where the previous one was scrolled to.
  useEffect(() => {
    main.current?.scrollTo(0, 0);
  }, [section]);
  const queueAttention = useQueueAttention();
  const hub = useSingleton("hub");
  const visible = settingsSections(hub?.capabilities).filter((s) => !s.admin || user?.role === "admin");
  if (!section) return <Navigate to={window.matchMedia("(max-width: 760px)").matches ? "/settings/menu" : "/settings/account"} replace />;
  const current = visible.find((s) => s.id === section);
  const groups = [...new Set(visible.map((s) => s.group))];
  const menuOnly = section === "menu";
  // Reloaded or opened by a link: until the Hub has said what it can do, a section it may have waits.
  const waiting = !hub && settingsSections(undefined, true).some((s) => s.id === section);
  return (
    <div className={cx("settings", menuOnly && "is-menu")}>
      <nav className="set-nav" aria-label={t("Settings")}>
        {/* Back to the folder, search or conversation that was open (the mail screen stays alive behind Settings). */}
        <Link to={lastMailPath()} className="set-back">
          <ArrowLeft /> {t("Back to mail")}
        </Link>
        {groups.map((g) => (
          <div key={g} className="set-nav-group">
            <div className="nav-heading">{t(g)}</div>
            {visible
              .filter((s) => s.group === g)
              .map((s) => (
                <NavLink key={s.id} to={`/settings/${s.id}`} className={({ isActive }) => cx("nav-item", isActive && "is-active")}>
                  <span className="nav-icon">{VIEW[s.id]?.icon}</span>
                  <span className="nav-label">{t(s.label)}</span>
                  {s.id === "rule-queue" && queueAttention > 0 && (
                    <span className="nav-count is-unread" aria-label={plural(queueAttention, "{n} message needs you", "{n} messages need you")}>
                      {formatCount(queueAttention)}
                    </span>
                  )}
                </NavLink>
              ))}
          </div>
        ))}
        {engine && <HubIndicator engine={engine} />}
      </nav>
      <main className="set-main" ref={main}>
        <Link to="/settings/menu" className="set-mobile-back">
          <ArrowLeft /> {t("Settings")}
        </Link>
        {current ? <ErrorBoundary resetKey={section}>{VIEW[current.id]?.el}</ErrorBoundary> : menuOnly || waiting ? null : <Navigate to="/settings/account" replace />}
      </main>
    </div>
  );
}
