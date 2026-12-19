import {
  CreditCard,
  Database,
  Gauge,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Menu,
  ShieldCheck,
  Trash2,
  Users,
  WalletCards,
  X,
} from "lucide-react";
import { useEffect, useId, useState, type ReactNode } from "react";
import { Link, Navigate, NavLink, Outlet, useLocation, useNavigate } from "react-router";
import { useFree, useSession } from "../app/session";
import { t } from "../lib/i18n";
import type { Lang } from "../lib/types";
import { Alert, Button, cx, Loading, Wordmark } from "./ui";

export function LanguageSwitch({ compact }: { compact?: boolean }) {
  const { lang, changeLang } = useSession();
  const id = useId();
  return (
    <div className={cx("lang-switch", compact && "lang-switch-compact")}>
      <label htmlFor={id} className="sr-only">
        {t("Language")}
      </label>
      <select id={id} className="select select-sm" value={lang} onChange={(e) => changeLang(e.target.value as Lang)}>
        <option value="en" lang="en">
          English
        </option>
        <option value="de" lang="de">
          Deutsch
        </option>
      </select>
    </div>
  );
}

/** The website's legal pages in the portal's language. */
export function useLegal(): { imprint?: string; privacy?: string } | null {
  const { config, lang } = useSession();
  const l = config?.legal;
  if (!l) return null;
  return lang === "de" ? { imprint: l.imprintDe ?? l.imprint, privacy: l.privacyDe ?? l.privacy } : { imprint: l.imprint, privacy: l.privacy };
}

function LegalLinks() {
  const legal = useLegal();
  if (!legal) return null;
  return (
    <nav className="legal" aria-label={t("Legal")}>
      {legal.imprint && <a href={legal.imprint}>{t("Imprint")}</a>}
      {legal.privacy && <a href={legal.privacy}>{t("Privacy")}</a>}
    </nav>
  );
}

/** Sign-in, sign-up and the other pages without an account menu: one centered card. */
export function AuthLayout({ title, subtitle, children, wide, titleRef }: { title: ReactNode; subtitle?: ReactNode; children?: ReactNode; wide?: boolean; titleRef?: React.Ref<HTMLHeadingElement> }) {
  return (
    <div className="auth">
      <a className="skip-link" href="#main">
        {t("Skip to content")}
      </a>
      <div className="auth-backdrop" aria-hidden="true">
        <span style={{ background: "#e0623f" }} />
        <span style={{ background: "#4b63e6" }} />
        <span style={{ background: "#169873" }} />
      </div>
      <main id="main" className={cx("auth-card", wide && "auth-card-wide")}>
        <div className="auth-brand">
          <Wordmark size={18} />
        </div>
        <h1 className="auth-title display" tabIndex={-1} ref={titleRef}>
          {title}
        </h1>
        {subtitle && <div className="auth-sub">{subtitle}</div>}
        {children}
      </main>
      <footer className="auth-footer">
        <LanguageSwitch compact />
        <LegalLinks />
      </footer>
    </div>
  );
}

/** Full-page message while the portal starts or when the service can't be reached. */
export function BootScreen() {
  const { bootError, retryBoot } = useSession();
  if (!bootError) {
    return (
      <div className="boot">
        <Wordmark size={22} />
        <Loading />
      </div>
    );
  }
  return (
    <AuthLayout title={t("Can't reach Postern+")} subtitle={t("Check your connection. If it works, Postern+ may be down for a moment.")}>
      <Button variant="primary" onClick={retryBoot} block>
        {t("Try again")}
      </Button>
    </AuthLayout>
  );
}

/** Pages that need a signed-in account. */
export function RequireSession({ children }: { children: ReactNode }) {
  const { session } = useSession();
  const loc = useLocation();
  if (session === undefined) return <BootScreen />;
  if (!session) return <Navigate to={`/signin?next=${encodeURIComponent(loc.pathname + loc.search)}`} replace />;
  return <>{children}</>;
}

const BANNER_KEY = "postern-plus-2fa-banner-dismissed";

function TwoFactorBanner() {
  const { session } = useSession();
  const loc = useLocation();
  const [dismissed, setDismissed] = useState(() => {
    try {
      return sessionStorage.getItem(BANNER_KEY) === "1";
    } catch {
      return false;
    }
  });
  if (!session?.recommend2fa || dismissed || loc.pathname === "/security") return null;
  return (
    <div className="banner" role="region" aria-label={t("Recommendation")}>
      <ShieldCheck aria-hidden="true" />
      <p>
        {t("Protect your account with two-factor authentication or a passkey.")} <Link to="/security#two-factor">{t("Set it up")}</Link>
      </p>
      <button
        type="button"
        className="icon-btn"
        aria-label={t("Dismiss")}
        onClick={() => {
          setDismissed(true);
          try {
            sessionStorage.setItem(BANNER_KEY, "1");
          } catch {
            /* dismissed for this page only */
          }
        }}
      >
        <X aria-hidden="true" />
      </button>
    </div>
  );
}

/** The signed-in portal: sidebar on wide screens, a menu button on phones. */
export function PortalLayout() {
  const { session, signOut } = useSession();
  const navigate = useNavigate();
  const loc = useLocation();
  const [menuOpen, setMenuOpen] = useState(false);
  const navId = useId();
  const free = useFree();

  useEffect(() => setMenuOpen(false), [loc.pathname]);

  if (!session) return null;
  const sub = session.subscription;
  const showFamily = sub?.plan === "family" || session.hub?.role === "member";
  const items: { to: string; label: string; icon: ReactNode; end?: boolean }[] = [
    { to: "/", label: t("Overview"), icon: <LayoutDashboard aria-hidden="true" />, end: true },
    ...(free
      ? []
      : [
          { to: "/plan", label: t("Plan"), icon: <WalletCards aria-hidden="true" /> },
          { to: "/billing", label: t("Billing"), icon: <CreditCard aria-hidden="true" /> },
        ]),
    ...(showFamily ? [{ to: "/family", label: t("Family"), icon: <Users aria-hidden="true" /> }] : []),
    { to: "/security", label: t("Security"), icon: <ShieldCheck aria-hidden="true" /> },
    { to: "/encryption", label: t("Encryption"), icon: <KeyRound aria-hidden="true" /> },
    { to: "/data", label: t("Your data"), icon: <Database aria-hidden="true" /> },
    { to: "/delete", label: t("Delete account"), icon: <Trash2 aria-hidden="true" /> },
    ...(session.account.operator ? [{ to: "/ops", label: t("Operator console"), icon: <Gauge aria-hidden="true" /> }] : []),
  ];

  const doSignOut = async () => {
    await signOut();
    navigate("/signin", { replace: true });
  };

  return (
    <div className="portal">
      <a className="skip-link" href="#main">
        {t("Skip to content")}
      </a>
      <header className="topbar">
        <Link to="/" className="topbar-brand" aria-label={t("Postern+ overview")}>
          <Wordmark size={17} />
        </Link>
        <button type="button" className="icon-btn menu-btn" aria-expanded={menuOpen} aria-controls={navId} onClick={() => setMenuOpen((o) => !o)}>
          {menuOpen ? <X aria-hidden="true" /> : <Menu aria-hidden="true" />}
          <span className="sr-only">{t("Menu")}</span>
        </button>
      </header>
      <nav id={navId} className={cx("sidebar", menuOpen && "is-open")} aria-label={t("Account")}>
        <Link to="/" className="sidebar-brand" aria-label={t("Postern+ overview")}>
          <Wordmark size={18} />
        </Link>
        <ul className="nav-list">
          {items.map((i) => (
            <li key={i.to}>
              <NavLink to={i.to} end={i.end} className={({ isActive }) => cx("nav-item", isActive && "is-active", i.to === "/delete" && "nav-danger")}>
                {i.icon}
                <span>{i.label}</span>
              </NavLink>
            </li>
          ))}
        </ul>
        <div className="sidebar-foot">
          <p className="sidebar-account" title={session.account.email}>
            <span className="sidebar-name">{session.account.name || session.account.email}</span>
            {session.account.name && <span className="sidebar-email">{session.account.email}</span>}
          </p>
          <LanguageSwitch />
          <button type="button" className="nav-item" onClick={doSignOut}>
            <LogOut aria-hidden="true" />
            <span>{t("Sign out")}</span>
          </button>
        </div>
      </nav>
      <main id="main" className="main" tabIndex={-1}>
        <TwoFactorBanner />
        <div className="main-inner">
          <Outlet />
        </div>
        <LegalLinks />
      </main>
    </div>
  );
}

/** Shown in place of a page whose data couldn't be loaded. */
export function LoadError({ error, retry }: { error: string; retry: () => void }) {
  return (
    <Alert kind="error">
      <p>{error}</p>
      <Button size="sm" onClick={retry}>
        {t("Try again")}
      </Button>
    </Alert>
  );
}
