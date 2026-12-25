import { LogIn, RefreshCw, WifiOff, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { BrowserRouter, Navigate, Route, Routes, useLocation, useParams, useSearchParams, type Location } from "react-router";
import { Toaster, toast } from "sonner";
import { ErrorBoundary } from "../components/ErrorBoundary";
import { cx, Dialog, Logo, Spinner, TooltipProvider } from "../components/ui";
import { AppLoginPage, InvitePage, LoginPage, PairPage, SetupPage } from "../features/auth/AuthPages";
import { MailLayout } from "../features/mail/MailLayout";
import { LinkCheckDialog, LinkCheckPage } from "../features/mail/linkCheck";
import { AddMailboxDialog } from "../features/mailboxes/AddMailbox";
import { PairDeviceDialog } from "../features/mailboxes/PairDevice";
import { PairingApprovals } from "../features/notify";
import { AppCommands } from "../features/palette/CommandPalette";
import { SettingsLayout } from "../features/settings/SettingsLayout";
import { errorText, readable } from "../lib/errors";
import { setHubTranslates } from "../lib/errors";
import { plural, saveLanguage, setLanguage, t } from "../lib/i18n";
import { useApplyAppearance } from "../lib/theme";
import { desktop, type Boot } from "./client";
import { useCollection, useConnection, usePendingCommands, useSettings, useSingleton } from "./hooks";
import { SessionProvider, useMC, useSession } from "./session";
import { UnlockGate } from "../features/auth/Unlock";
import { GRANT_KEY } from "../features/mailboxes/grants";
import { isLocalView, lastMailPath, parkedMailLocation, parseMailPath, RECONNECT_KEY, rememberMailPath, setSidebarCollapsed, setSpace, ui, useMailRoute } from "./ui";

function Splash({ children }: { children?: ReactNode }) {
  return (
    <div className="splash">
      <span className="splash-logo">
        <Logo size={40} />
      </span>
      {children ?? (
        // Starting from the saved copy takes a few milliseconds: only show the spinner when it lasts.
        <span className="splash-wait">
          <Spinner />
        </span>
      )}
    </div>
  );
}

/**
 * The desktop app signs in to the Hub on the user's behalf, so it has no sign-in page.
 * If that sign-in is gone anyway, the desktop app starts it again.
 */
function EngineSignedOut() {
  const { engine } = useSession();
  return (
    <Splash>
      <div className="splash-msg">
        <LogIn />
        <p>{t("This computer is signed out.")}</p>
        <p className="hint">
          {desktop
            ? t("Sign in again to keep reading your mail here.")
            : t("Sign in again from the Postern app, or use the web app at {hub}.", { hub: engine?.hubHost ?? "" })}
        </p>
        {desktop && (
          <button type="button" className="btn btn-primary" onClick={() => desktop?.changeHub()}>
            {t("Sign in again")}
          </button>
        )}
      </div>
    </Splash>
  );
}

/** Sign-in, setup, invite and device-code pages: never shown in the desktop app. */
function NotInEngine({ children }: { children: ReactNode }) {
  const { status, engine } = useSession();
  if (!engine) return <>{children}</>;
  if (status === "booting") return <Splash />;
  if (status === "signedIn") return <Navigate to="/mail/inbox" replace />;
  return <EngineSignedOut />;
}

/** Waits between automatic tries on the "Can't reach your Hub" screen, in seconds (the last one repeats). */
const RETRY_STEPS = [5, 10, 20, 30, 60];

/**
 * Nothing is saved on this device and the Hub doesn't answer. Tries again by itself (sooner when
 * the network comes back or the computer wakes up); the desktop app can switch to another Hub.
 */
function Unreachable() {
  const { recheck } = useSession();
  const [tries, setTries] = useState(0);
  const [left, setLeft] = useState(RETRY_STEPS[0]!);
  const [checking, setChecking] = useState(false);
  const wait = RETRY_STEPS[Math.min(tries, RETRY_STEPS.length - 1)]!;

  useEffect(() => {
    if (checking) return;
    setLeft(wait);
    const started = Date.now();
    const tick = setInterval(() => {
      const remaining = wait - Math.floor((Date.now() - started) / 1000);
      if (remaining > 0) {
        setLeft(remaining);
        return;
      }
      clearInterval(tick);
      setChecking(true);
    }, 1000);
    const now = () => setChecking(true);
    window.addEventListener("online", now);
    return () => {
      clearInterval(tick);
      window.removeEventListener("online", now);
    };
  }, [wait, checking]);

  // One quiet try at a time; the screen stays (no start-screen flash) unless the Hub answers.
  useEffect(() => {
    if (!checking) return;
    let alive = true;
    void recheck().finally(() => {
      if (!alive) return;
      setChecking(false);
      setTries((n) => n + 1);
    });
    return () => {
      alive = false;
    };
  }, [checking, recheck]);

  const changeHub = desktop && typeof desktop.changeHub === "function" ? () => desktop!.changeHub() : null;
  return (
    <Splash>
      <div className="splash-msg">
        <WifiOff />
        <p>{t("Can't reach your Hub.")}</p>
        <p className="hint">{t("Check your connection. No mail is saved on this device yet, so there's nothing to show until your Hub answers.")}</p>
        <p className="hint splash-retry" aria-live="off">
          {checking ? t("Trying again…") : plural(left, "Trying again in {n} second.", "Trying again in {n} seconds.")}
        </p>
        <div className="splash-actions">
          <button type="button" className="btn" onClick={() => setChecking(true)} disabled={checking}>
            {checking ? <Spinner size={12} /> : null} {t("Try again now")}
          </button>
          {changeHub && (
            <button type="button" className="btn btn-ghost" onClick={changeHub}>
              {t("Use a different Hub")}
            </button>
          )}
        </div>
      </div>
    </Splash>
  );
}

/**
 * Desktop app: "Postern is restarting…" while the part of the app that serves this window
 * restarts after a problem. Drawn here, in the app's own style; subscribing tells the desktop
 * app not to draw its own strip. When it stops for good the desktop app shows its own page.
 */
function RestartingNotice() {
  const [status, setStatus] = useState<"ok" | "restarting" | "stopped">(() => {
    try {
      return typeof desktop?.getAppStatus === "function" ? desktop.getAppStatus() : "ok";
    } catch {
      return "ok";
    }
  });
  useEffect(() => {
    if (typeof desktop?.onAppStatus !== "function") return;
    const off = desktop.onAppStatus(setStatus);
    if (typeof desktop.getAppStatus === "function") setStatus(desktop.getAppStatus());
    return off;
  }, []);
  if (status !== "restarting") return null;
  return (
    <div className="restart-notice" role="status">
      <Spinner size={14} label={t("Restarting")} />
      <span>
        <strong>{t("Postern is restarting…")}</strong> {t("This only takes a moment. Nothing you wrote is lost.")}
      </span>
    </div>
  );
}

/** Desktop app: after sleep or unlock, reconnect at once and fetch what arrived meanwhile. */
function ResumeRefresh() {
  const { status, mc, recheck } = useSession();
  const statusRef = useRef(status);
  statusRef.current = status;
  useEffect(() => {
    if (typeof desktop?.onResume !== "function") return;
    return desktop.onResume(() => {
      const now = statusRef.current;
      if (now === "unreachable") {
        void recheck();
        return;
      }
      if (now !== "signedIn") return;
      mc.sync.reconnectNow();
      if (mc.sync.locked) return;
      void mc.sync.pull();
      mc.cache.retryFailed();
      mc.cache.revalidateActive();
    });
  }, [mc, recheck]);
  return null;
}

/** Routes that need a signed-in session. */
function Authed({ children }: { children: ReactNode }) {
  const { status, engine } = useSession();
  const location = useLocation();
  if (status === "booting") return <Splash />;
  if (engine && (status === "setup" || status === "signedOut")) return <EngineSignedOut />;
  if (status === "setup") return <Navigate to="/setup" replace />;
  if (status === "unreachable") return <Unreachable />;
  if (status === "signedOut") return <Navigate to={`/login?returnTo=${encodeURIComponent(location.pathname + location.search)}`} replace />;
  return <>{children}</>;
}

function Appearance() {
  const hub = useSingleton("hub");
  useEffect(() => setHubTranslates(!!hub?.capabilities.includes("localizedText")), [hub]);
  const s = useSettings();
  // Until the account's settings are loaded, keep the look that was set before first paint.
  const loaded = !!useSingleton("user");
  useApplyAppearance(s, loaded);
  useEffect(() => {
    // Until the account's settings are loaded, keep the language this device already uses.
    if (!loaded) return;
    saveLanguage(s.language);
    void setLanguage(s.language);
  }, [s.language, loaded]);
  return null;
}

/** Handles ?mailboxAdded= / ?mailboxError= after the Google sign-in redirect. */
function OAuthReturn() {
  const [params, setParams] = useSearchParams();
  const mailboxes = useCollection("mailbox");
  useEffect(() => {
    const added = params.get("mailboxAdded");
    const err = params.get("mailboxError");
    if (!added && !err) return;
    let reconnect: string | null = null;
    let grant: { id: string; grant: string } | null = null;
    try {
      reconnect = sessionStorage.getItem(RECONNECT_KEY);
      sessionStorage.removeItem(RECONNECT_KEY);
      const g = sessionStorage.getItem(GRANT_KEY);
      sessionStorage.removeItem(GRANT_KEY);
      grant = g ? (JSON.parse(g) as { id: string; grant: string }) : null;
    } catch {
      /* private mode */
    }
    if (grant) reconnect = grant.id;
    if (added && grant) {
      const email = mailboxes.get(added)?.email ?? "";
      toast(grant.grant === "calendar" ? t("Calendar connected for {email}.", { email }) : grant.grant === "mailSettings" ? t("Postern may now read and change the settings of {email}.", { email }) : t("Access for {email} is updated.", { email }), { id: "oauth-return" });
    } else if (added) {
      const email = mailboxes.get(added)?.email;
      if (reconnect) toast(email ? t("{email} is connected again.", { email }) : t("The mailbox is connected again."), { id: "oauth-return" });
      else toast(t("Mailbox connected. Your mail is downloading now."), { id: "oauth-return" });
    }
    if (err)
      toast.error(
        reconnect || grant
          ? t("Couldn't reconnect the mailbox. {reason}", { reason: readable(err) ?? t("Try signing in again.") })
          : t("Couldn't connect the mailbox. {reason}", { reason: readable(err) ?? t("Try adding it again.") }),
        { id: "oauth-return" },
      );
    const next = new URLSearchParams(params);
    next.delete("mailboxAdded");
    next.delete("mailboxError");
    setParams(next, { replace: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [params, setParams]);
  return null;
}

const RESTART_PATIENCE_MS = 30_000;

/** "You're offline" / "Can't reach your Hub": says it once, can be put away, never blocks a click behind it. */
function ConnectionBanner() {
  const conn = useConnection();
  const { status } = useSession();
  const [stuck, setStuck] = useState(false);
  const [dismissed, setDismissed] = useState(false);
  // The network is up but the Hub has not answered for a while: say so instead of a silent "Connecting…".
  useEffect(() => {
    if (conn.status !== "connecting" || conn.live) {
      setStuck(false);
      return;
    }
    const id = setTimeout(() => setStuck(true), 20_000);
    return () => clearTimeout(id);
  }, [conn.status, conn.live]);
  // The Hub announces a restart (an update, usually): a short loss after that is not an outage.
  const mc = useMC();
  const [restarting, setRestarting] = useState(false);
  const wasAway = useRef(false);
  useEffect(() => mc.sync.events.on("hubUpdating", ({ updating }) => setRestarting(updating)), [mc]);
  useEffect(() => {
    if (!restarting) return;
    const id = setTimeout(() => setRestarting(false), RESTART_PATIENCE_MS);
    return () => clearTimeout(id);
  }, [restarting]);
  useEffect(() => {
    if (!conn.live) wasAway.current = restarting;
    else if (wasAway.current) {
      wasAway.current = false;
      setRestarting(false);
    }
  }, [conn.live, restarting]);
  const away = status === "signedIn" && (conn.status === "offline" || stuck);
  useEffect(() => {
    if (!away) setDismissed(false);
  }, [away]);
  if (status === "signedIn" && restarting && !conn.live)
    return (
      <div className="offline-pill conn-pill is-updating" role="status">
        <RefreshCw className="spin-slow" aria-hidden />
        <span className="conn-pill-text">{t("Updating your Hub…")}</span>
      </div>
    );
  if (!away || dismissed) return null;
  const noNetwork = typeof navigator !== "undefined" && navigator.onLine === false;
  return (
    <div className="offline-pill conn-pill" role="status">
      <WifiOff aria-hidden />
      <span className="conn-pill-text">{noNetwork ? t("You're offline. Changes are sent when you're back.") : t("Can't reach your Hub. Changes are sent when it's back.")}</span>
      <button type="button" className="conn-pill-close" aria-label={t("Hide this message")} onClick={() => setDismissed(true)}>
        <X aria-hidden />
      </button>
    </div>
  );
}

/** Small jobs that follow the user around the signed-in app. */
function ShellEffects() {
  const route = useMailRoute();
  const conn = useConnection();
  const spaces = useCollection("space");
  const spaceId = ui.useStore((s) => s.spaceId);
  const { pathname, search } = route.location;

  // "Back to mail" in Settings returns to the folder, search or conversation that was open.
  useEffect(() => {
    if (route.inMail) rememberMailPath(pathname + search);
  }, [route.inMail, pathname, search]);

  // Narrow windows: going anywhere closes the slide-in sidebar.
  useEffect(() => {
    ui.set({ sidebarOpen: false });
  }, [route.inMail, route.view]);

  // Drafts and Scheduled have no conversation list: forget the row that was focused or selected
  // in the last one, so no shortcut can act on a conversation that isn't on screen.
  useEffect(() => {
    if (route.inMail && isLocalView(route.view)) ui.set({ focusedId: null, selection: new Set(), anchorId: null, listIds: [] });
  }, [route.inMail, route.view]);

  // A space that no longer exists (deleted here or on another device) must not keep filtering every list.
  useEffect(() => {
    if (conn.lastSyncAt && spaceId && !spaces.has(spaceId)) setSpace(null);
  }, [conn.lastSyncAt, spaceId, spaces]);

  // W-096: switching to a space while a folder, mailbox filter or conversation outside it is open
  // would leave an empty list: go to the space's Inbox instead. Only on the switch itself.
  const mc = useMC();
  const lastSpace = useRef(spaceId);
  useEffect(() => {
    if (lastSpace.current === spaceId) return;
    lastSpace.current = spaceId;
    if (!spaceId || !route.inMail) return;
    const inSpace = new Set(spaces.get(spaceId)?.mailboxIds ?? []);
    if (!inSpace.size) return;
    const v = route.view;
    const folder = v.startsWith("folder:") ? mc.store.get("folder", v.slice(7)) : undefined;
    const thread = route.threadId ? mc.store.get("thread", route.threadId) : undefined;
    const outside =
      (folder && !inSpace.has(folder.mailboxId)) || (route.mailbox && !inSpace.has(route.mailbox)) || (thread && thread.mailboxIds.length > 0 && !thread.mailboxIds.some((id) => inSpace.has(id)));
    if (outside) route.goView("inbox");
  }, [spaceId, spaces, route, mc]);

  // Wide windows: the list's menu button brings a collapsed sidebar back (on narrow ones it opens the drawer).
  useEffect(
    () =>
      ui.subscribe(() => {
        const s = ui.get();
        if (s.sidebarOpen && s.sidebarCollapsed && !window.matchMedia("(max-width: 980px)").matches) setSidebarCollapsed(false);
      }),
    [],
  );
  return null;
}

/** Signing out removes the mail saved on this device, so it is confirmed first — from Settings and from the palette alike. */
function SignOutDialog() {
  const open = ui.useStore((s) => s.signOutOpen);
  const { signOut, engine } = useSession();
  const pending = usePendingCommands();
  const [busy, setBusy] = useState(false);
  const close = () => {
    if (!busy) ui.set({ signOutOpen: false });
  };
  const go = async () => {
    setBusy(true);
    try {
      await signOut();
      ui.set({ signOutOpen: false });
    } catch (e) {
      toast.error(t("Couldn't sign out. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => !o && close()}
      title={t("Sign out?")}
      description={
        <>
          {engine ? t("The mail saved on this computer is removed.") : t("The mail saved in this browser is removed.")} {t("Nothing is deleted from your mailboxes.")}
          {pending > 0 && <> {plural(pending, "{n} change that hasn't been sent yet will be lost.", "{n} changes that haven't been sent yet will be lost.")}</>}
        </>
      }
      footer={
        <>
          <button type="button" className="btn" onClick={close} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="button" className="btn btn-danger" onClick={() => void go()} disabled={busy}>
            {busy ? <Spinner size={12} /> : null} {t("Sign out")}
          </button>
        </>
      }
    />
  );
}

/**
 * Desktop app on macOS: the strip along the top of the window that moves it, on every page that
 * isn't the mail screen (Settings, sign-in, the start and "Can't reach your Hub" screens). Drawn
 * only while the window buttons are over the page (base.css `.window-drag`); elsewhere nothing.
 * On wide Settings it covers the navigation column only, so nothing that scrolls passes under it.
 */
function WindowDragStrip({ settings }: { settings: boolean }) {
  if (!desktop) return null;
  return <div className={cx("window-drag", settings && "is-settings")} aria-hidden />;
}

/** /mail without a view goes to the Inbox; the mail screen itself is drawn by the mail layer below. */
function MailGate() {
  const { view } = useParams();
  return view ? null : <Navigate to="/mail/inbox" replace />;
}

function Shell() {
  const { status } = useSession();
  const location = useLocation();
  const signedIn = status === "signedIn";
  const onMail = !!parseMailPath(location.pathname)?.hasView;

  // The mail screen stays mounted at the last mail location while Settings is open, so coming
  // back finds the same folder, scroll position, selection and open composers.
  const [mailLocation, setMailLocation] = useState<Location | null>(null);
  if (signedIn && onMail && mailLocation !== location) setMailLocation(location);
  if (!signedIn && mailLocation) setMailLocation(null);
  // Signed in straight onto Settings: the mail screen is mounted (parked) anyway, at the last mail
  // location, so a new message, a mailto: link or "Edit" on a failed send opens its composer right
  // there, on top of Settings, without leaving it.
  const parked = useMemo(() => (signedIn && !mailLocation ? parkedMailLocation(lastMailPath()) : null), [signedIn, mailLocation]);
  const mailShown = mailLocation ?? parked;

  useEffect(() => {
    if (status === "signedOut") ui.set({ paletteOpen: false, helpOpen: false, addMailboxOpen: false, pairOpen: false, signOutOpen: false });
  }, [status]);

  return (
    <AppCommands enabled={signedIn}>
      <Appearance />
      <OAuthReturn />
      {signedIn && <ShellEffects />}
      {mailShown && (
        <div className={cx("mail-layer", !onMail && "is-parked")} inert={!onMail}>
          <ErrorBoundary variant="page" resetKey={mailShown.pathname}>
            <Routes location={mailShown}>
              <Route path="/mail/:view/:threadId?" element={<MailLayout />} />
            </Routes>
          </ErrorBoundary>
        </div>
      )}
      <ErrorBoundary variant="page" resetKey={location.pathname}>
        <Routes>
          <Route path="/setup" element={<NotInEngine><SetupPage /></NotInEngine>} />
          <Route path="/login" element={<NotInEngine><LoginPage /></NotInEngine>} />
          <Route path="/invite/:code" element={<NotInEngine><InvitePage /></NotInEngine>} />
          <Route path="/app-login" element={<NotInEngine><AppLoginPage /></NotInEngine>} />
          <Route path="/pair" element={<NotInEngine><PairPage /></NotInEngine>} />
          <Route path="/link-check" element={<LinkCheckPage />} />
          <Route
            path="/mail/:view?/:threadId?"
            element={
              <Authed>
                <MailGate />
              </Authed>
            }
          />
          <Route
            path="/settings/:section?"
            element={
              <Authed>
                <SettingsLayout />
              </Authed>
            }
          />
          <Route path="*" element={<RootRedirect />} />
        </Routes>
      </ErrorBoundary>
      {/* The mail screen draws its own drag regions; every other page gets the strip. */}
      {!(mailShown && onMail) && <WindowDragStrip settings={location.pathname.startsWith("/settings")} />}
      <ConnectionBanner />
      {signedIn && (
        <>
          <AddMailboxDialog />
          <PairDeviceDialog />
          <PairingApprovals />
          <SignOutDialog />
          <LinkCheckDialog />
        </>
      )}
    </AppCommands>
  );
}

function RootRedirect() {
  const { status, engine } = useSession();
  if (status === "booting") return <Splash />;
  if (engine && status !== "signedIn" && status !== "unreachable") return <EngineSignedOut />;
  if (status === "setup") return <Navigate to="/setup" replace />;
  if (status === "signedOut") return <Navigate to="/login" replace />;
  return <Navigate to="/mail/inbox" replace />;
}

export function App({ boot }: { boot: Boot }) {
  return (
    <SessionProvider boot={boot}>
      <TooltipProvider delayDuration={500} skipDelayDuration={300}>
        <BrowserRouter>
          <Shell />
        </BrowserRouter>
        <RestartingNotice />
        <ResumeRefresh />
        <UnlockGate />
        <Toaster position="bottom-center" gap={8} offset={20} visibleToasts={4} style={{ zIndex: "var(--z-toast)" }} toastOptions={{ unstyled: true, classNames: { toast: "toast" } }} />
      </TooltipProvider>
    </SessionProvider>
  );
}
