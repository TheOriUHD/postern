import { ApiError, b64, newDeviceKey, type DeviceKey } from "@postern/core";
import { withWordmark } from "../plus/PlusWordmark";
import type { AppCodeRequest, InviteInfo, PairingClaim } from "@postern/protocol";
import { Fingerprint, KeyRound, Laptop, LogIn, ShieldCheck, Smartphone } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Link, Navigate, useLocation, useNavigate, useParams, useSearchParams } from "react-router";
import { clientKind, isDemo } from "../../app/client";
import { useSession } from "../../app/session";
import { ui } from "../../app/ui";
import { Logo, Spinner } from "../../components/ui";
import { errorText, readable } from "../../lib/errors";
import { t } from "../../lib/i18n";
import { RecoverDialog } from "./Unlock";
import { isAppLoginPath, safeReturnTo, withReturnTo } from "../../lib/returnTo";
import { plusLang, plusLoginAction } from "../plus/model";
import { PlusSignInButton } from "../plus/PlusSignIn";

export function deviceName(): string {
  const ua = navigator.userAgent;
  const browser = /Edg\//.test(ua) ? "Edge" : /Firefox\//.test(ua) ? "Firefox" : /Chrome\//.test(ua) ? "Chrome" : /Safari\//.test(ua) ? "Safari" : "Browser";
  const os = /Mac OS X/.test(ua) ? "macOS" : /Windows/.test(ua) ? "Windows" : /Android/.test(ua) ? "Android" : /iPhone|iPad/.test(ua) ? "iOS" : /Linux/.test(ua) ? "Linux" : "";
  return window.mailclientDesktop ? `Postern on ${os || "desktop"}` : `${browser}${os ? ` on ${os}` : ""}`;
}

export function AuthLayout({ children, title, subtitle, wide }: { children?: ReactNode; title: string; subtitle?: ReactNode; wide?: boolean }) {
  const { hub } = useSession();
  return (
    <div className="auth">
      <div className="auth-backdrop" aria-hidden>
        <span style={{ background: "#e0623f" }} />
        <span style={{ background: "#4b63e6" }} />
        <span style={{ background: "#169873" }} />
      </div>
      <main className={wide ? "auth-card auth-card-wide" : "auth-card"}>
        <div className="auth-brand">
          <Logo size={30} />
          <span>{withWordmark(hub?.name ?? "Postern")}</span>
        </div>
        <h1 className="auth-title display">{title}</h1>
        {subtitle && <p className="auth-sub">{subtitle}</p>}
        {children}
      </main>
      {isDemo && <p className="auth-demo">{t("Demo mode — nothing leaves this browser. Sign in as jordan@ellis.family with the password “demo”.")}</p>}
    </div>
  );
}

/** What went wrong, in words for a person (never "Failed to fetch"). */
function errMsg(e: unknown): string {
  return errorText(e);
}

// ───────────────────────────── setup ──

export function SetupPage() {
  const { mc, hub, status, signedIn } = useSession();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const returnTo = safeReturnTo(params.get("returnTo"));
  // Started from an app's sign-in window (the desktop app on a brand-new Hub): once the account
  // exists, go straight back to "Sign in on …?" there instead of opening the mailbox.
  const forApp = isAppLoginPath(returnTo);
  const [step, setStep] = useState<0 | 1 | 2>(0);
  const [hubName, setHubName] = useState(hub?.name && hub.name !== "Postern" ? hub.name : "");
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  // From another machine the Hub asks for the one-time code from its log (`postern-hub setup-code`).
  const [setupCode, setSetupCode] = useState("");
  const needsCode = hub?.setupCodeRequired === true;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (status === "signedIn" && step < 2) return <Navigate to={returnTo} replace />;
  if (status !== "setup" && status !== "booting" && step < 2) return <Navigate to={withReturnTo("/login", returnTo)} replace />;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (password.length < 10) {
      setError(t("Use at least 10 characters for your password."));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const res = await mc.api.setup({ hubName: hubName || undefined, name, email, password, client: clientKind, deviceName: deviceName(), ...(needsCode ? { setupCode: setupCode.trim() } : {}) });
      // For an app's sign-in the "You're in" step is skipped: being signed in leads back to returnTo above.
      if (!forApp) setStep(2);
      await signedIn(res);
    } catch (err) {
      setError(errMsg(err));
      // A wrong or missing setup code: back to the step that asks for it.
      if (needsCode && ApiError.is(err) && (err.details as { setupCode?: boolean } | undefined)?.setupCode) setStep(0);
    } finally {
      setBusy(false);
    }
  };

  const steps = [t("Name your Hub"), t("Create your account"), t("Add a mailbox")];
  return (
    <AuthLayout title={step === 0 ? t("Set up your Hub") : step === 1 ? t("Create the admin account") : t("You're in")} subtitle={step === 0 ? t("Your Hub keeps your account, mailbox sign-ins and settings in sync between your devices and delivers instant notifications. It hosts no addresses: you connect the mailboxes you already have.") : step === 1 ? t("This account manages your Hub. You can invite family or teammates later.") : t("Connect your first mailbox. You can add more at any time.")}>
      <ol className="setup-steps" aria-label={t("Setup progress")}>
        {steps.map((s, i) => (
          <li key={s} className={i === step ? "is-current" : i < step ? "is-done" : ""} aria-current={i === step ? "step" : undefined}>
            <span className="setup-step-n tabular">{i + 1}</span>
            {s}
          </li>
        ))}
      </ol>
      {error && <p className="error-text" role="alert">{error}</p>}
      {step === 0 && (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            setStep(1);
          }}
        >
          <div className="field">
            <label htmlFor="hub-name">{t("Hub name")}</label>
            <input id="hub-name" className="input" value={hubName} onChange={(e) => setHubName(e.target.value)} placeholder={t("For example: Ellis Family Mail")} autoFocus />
            <span className="hint">{t("Shown on the sign-in page and in notifications.")}</span>
          </div>
          {needsCode && (
            <div className="field">
              <label htmlFor="setup-code">{t("Setup code")}</label>
              <input id="setup-code" className="input tabular" value={setupCode} onChange={(e) => setSetupCode(e.target.value)} placeholder="XXXX-XXXX-XXXX" required autoComplete="one-time-code" autoCapitalize="characters" spellCheck={false} aria-describedby="setup-code-hint" />
              <span className="hint" id="setup-code-hint">
                {t("Proves you run this Hub. Find it in the Hub's log, or run “postern-hub setup-code” on the server.")}
              </span>
            </div>
          )}
          <button type="submit" className="btn btn-primary btn-lg btn-block">
            {t("Continue")}
          </button>
        </form>
      )}
      {step === 1 && (
        <form className="stack" onSubmit={submit}>
          <div className="field">
            <label htmlFor="su-name">{t("Your name")}</label>
            <input id="su-name" className="input" value={name} onChange={(e) => setName(e.target.value)} required autoFocus autoComplete="name" />
          </div>
          <div className="field">
            <label htmlFor="su-email">{t("Email")}</label>
            <input id="su-email" className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoComplete="email" />
            <span className="hint">{t("Your sign-in name. It doesn't have to be a mailbox you'll connect.")}</span>
          </div>
          <div className="field">
            <label htmlFor="su-pass">{t("Password")}</label>
            <input id="su-pass" className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={10} autoComplete="new-password" aria-describedby="su-pass-hint" />
            <span className="hint" id="su-pass-hint">
              {password.length >= 10 ? t("Long enough. You can add two-step verification after setup.") : t("At least 10 characters.")}
            </span>
          </div>
          <div className="row-between">
            <button type="button" className="btn btn-ghost" onClick={() => setStep(0)}>
              {t("Back")}
            </button>
            <button type="submit" className="btn btn-primary btn-lg" disabled={busy}>
              {busy ? <Spinner size={14} /> : null} {t("Create account")}
            </button>
          </div>
        </form>
      )}
      {step === 2 && (
        <div className="stack">
          <button
            type="button"
            className="btn btn-primary btn-lg btn-block"
            onClick={() => {
              navigate("/mail/inbox");
              setTimeout(() => ui.set({ addMailboxOpen: true }), 50);
            }}
          >
            {t("Add your first mailbox")}
          </button>
          <button type="button" className="btn btn-ghost btn-block" onClick={() => navigate("/mail/inbox")}>
            {t("Skip for now")}
          </button>
        </div>
      )}
    </AuthLayout>
  );
}

// ───────────────────────────── login ──

/** Sign-in on a Postern+ Hub: straight on to the Postern+ account (single sign-on). */
function HostedLogin({ returnTo, error }: { returnTo: string; error: string | null }) {
  const { mc } = useSession();
  const start = () => location.assign(mc.api.auth.oidcStartUrl({ client: clientKind, returnTo }));
  useEffect(() => {
    // After a failed attempt, wait for a click instead of looping.
    if (!error && !isDemo) start();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return (
    <AuthLayout title={t("Sign in")} subtitle={t("Your Hub is hosted by Postern+. Sign in with your Postern+ account.")}>
      {error && (
        <p className="error-text" role="alert">
          {error}
        </p>
      )}
      <button type="button" className="btn btn-primary btn-lg btn-block" onClick={start}>
        <ShieldCheck /> {t("Continue with Postern+")}
      </button>
    </AuthLayout>
  );
}

export function LoginPage() {
  const { mc, hub, status, signedIn, signedOutReason } = useSession();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const returnTo = safeReturnTo(params.get("returnTo"));
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [totp, setTotp] = useState("");
  const [needTotp, setNeedTotp] = useState(false);
  const [useRecovery, setUseRecovery] = useState(false);
  const [recoverOpen, setRecoverOpen] = useState(false);
  // Only accounts with an encryption password get the recovery key link, after a failed attempt.
  const [canRecover, setCanRecover] = useState(false);
  const [busy, setBusy] = useState(false);
  // ?error= comes back from single sign-on: never show a raw code.
  const [error, setError] = useState<string | null>(() => (params.get("error") ? (readable(params.get("error")) ?? t("Signing in didn't work. Try again.")) : null));
  const totpRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (needTotp) totpRef.current?.focus();
  }, [needTotp]);

  if (status === "signedIn") return <Navigate to={returnTo} replace />;
  // A Postern+ Hub signs in through the Postern+ account only.
  if (hub?.hosted) return <HostedLogin returnTo={returnTo} error={error} />;
  if (status === "setup") return <Navigate to={withReturnTo("/setup", returnTo)} replace />;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const res = await mc.api.auth.login({
        email,
        password,
        client: clientKind,
        deviceName: deviceName(),
        ...(needTotp ? (useRecovery ? { recoveryCode: totp.trim() } : { totp: totp.replace(/\s/g, "") }) : {}),
      });
      // Encryption password: the password just typed also unlocks the data (UnlockGate asks otherwise).
      await mc.zeroAccess.afterPasswordSignIn(res.user, password).catch(() => false);
      await signedIn(res);
      navigate(returnTo, { replace: true });
    } catch (err) {
      if (err instanceof ApiError && err.code === "totp_required") {
        if (needTotp) setError(useRecovery ? t("That recovery code didn't work. Check it and try again.") : t("That code didn't work. Enter the newest code from your app."));
        setNeedTotp(true);
      } else {
        // A 401 here is a wrong email or password, not an ended session.
        setError(err instanceof ApiError && err.status === 401 ? t("Incorrect email or password.") : errMsg(err));
        if (err instanceof ApiError && err.status === 401 && !isDemo) void mc.zeroAccess.usesEncryptionPassword(email).then(setCanRecover);
      }
    } finally {
      setBusy(false);
    }
  };

  const passkey = async () => {
    setError(null);
    setBusy(true);
    try {
      const begin = await mc.api.auth.passkeyLoginBegin({});
      const { startAuthentication } = await import("@simplewebauthn/browser");
      const credential = await startAuthentication({ optionsJSON: begin.options.publicKey as never });
      const res = await mc.api.auth.passkeyLoginFinish({ flowId: begin.flowId, credential, client: clientKind, deviceName: deviceName() });
      await signedIn(res);
      navigate(returnTo, { replace: true });
    } catch (err) {
      const name = (err as { name?: string }).name;
      if (name !== "NotAllowedError" && name !== "AbortError") setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const oidc = () => {
    if (isDemo) {
      setError(t("Single sign-on isn't available in the demo."));
      return;
    }
    location.assign(mc.api.auth.oidcStartUrl({ client: clientKind, returnTo }));
  };

  const passkeys = hub?.auth.passkeys && typeof window.PublicKeyCredential !== "undefined";
  // A Postern+ Hub leads with its own way in (single sign-on through the portal); a self-hosted
  // Hub never shows it.
  const plus = needTotp ? null : plusLoginAction(hub, plusLang());
  const continueWithPlus = () => {
    if (!plus) return;
    if (plus.kind === "oidc") oidc();
    else location.assign(plus.url);
  };
  const otherSso = hub?.auth.oidc && plus?.kind !== "oidc";
  return (
    <AuthLayout title={needTotp ? t("Two-step verification") : t("Sign in")} subtitle={needTotp ? (useRecovery ? t("Enter one of your recovery codes.") : t("Enter the 6-digit code from your authenticator app.")) : t("One account for all your mailboxes, on every device.")}>
      {signedOutReason && !error && (
        <p className="banner auth-notice" role="status">
          {signedOutReason === "revoked"
            ? t("This device was signed out from another device, and the mail saved on it was removed. Sign in again to use it.")
            : t("You were signed out because your sign-in ended, and the mail saved on this device was removed. Sign in again to continue.")}
        </p>
      )}
      {error && (
        <p className="error-text" role="alert">
          {error}
        </p>
      )}
      {plus && (
        <>
          <PlusSignInButton onClick={continueWithPlus} disabled={busy} />
          <div className="auth-or">
            <span>{t("or")}</span>
          </div>
        </>
      )}
      <form className="stack" onSubmit={submit}>
        {!needTotp ? (
          <>
            <div className="field">
              <label htmlFor="li-email">{t("Email")}</label>
              <input id="li-email" className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus autoComplete="username webauthn" />
            </div>
            <div className="field">
              <label htmlFor="li-pass">{t("Password")}</label>
              <input id="li-pass" className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" />
            </div>
          </>
        ) : (
          <div className="field">
            <label htmlFor="li-totp">{useRecovery ? t("Recovery code") : t("Code")}</label>
            <input
              id="li-totp"
              ref={totpRef}
              className="input input-mono otp-input"
              inputMode={useRecovery ? "text" : "numeric"}
              autoComplete="one-time-code"
              value={totp}
              onChange={(e) => setTotp(e.target.value)}
              maxLength={useRecovery ? 32 : 7}
              placeholder={useRecovery ? "xxxx-xxxx" : "123 456"}
              required
            />
            <button type="button" className="link-btn" style={{ justifySelf: "start" }} onClick={() => setUseRecovery((r) => !r)}>
              {useRecovery ? t("Use an authenticator code") : t("Use a recovery code instead")}
            </button>
          </div>
        )}
        <button type="submit" className="btn btn-primary btn-lg btn-block" disabled={busy}>
          {busy ? <Spinner size={14} /> : <LogIn />} {needTotp ? t("Verify") : t("Sign in")}
        </button>
      </form>
      {!needTotp && (passkeys || otherSso) && (
        <>
          <div className="auth-or">
            <span>{t("or")}</span>
          </div>
          <div className="stack">
            {passkeys && (
              <button type="button" className="btn btn-lg btn-block" onClick={() => void passkey()} disabled={busy}>
                <Fingerprint /> {t("Sign in with a passkey")}
              </button>
            )}
            {otherSso && hub?.auth.oidc && (
              <button type="button" className="btn btn-lg btn-block" onClick={oidc} disabled={busy}>
                <ShieldCheck /> {t("Continue with {name}", { name: hub.auth.oidc.name })}
              </button>
            )}
          </div>
        </>
      )}
      <p className="auth-foot">
        <Link to="/pair">{t("Sign in with a code from another device")}</Link>
        {!needTotp && canRecover && (
          <>
            <br />
            <button type="button" className="link-btn" onClick={() => setRecoverOpen(true)}>
              {t("Forgot your encryption password?")}
            </button>
          </>
        )}
      </p>
      <RecoverDialog
        open={recoverOpen}
        onOpenChange={setRecoverOpen}
        email={email}
        onRecovered={(addr) => {
          setEmail(addr);
          setPassword("");
          setError(null);
        }}
      />
    </AuthLayout>
  );
}

// ───────────────────────────── invite ──

export function InvitePage() {
  const { code = "" } = useParams();
  const { mc, signedIn, status } = useSession();
  const navigate = useNavigate();
  const [info, setInfo] = useState<InviteInfo | null>(null);
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [lookupError, setLookupError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let stale = false;
    setLookupError(null);
    mc.api.auth
      .invite(code)
      .then((i) => {
        if (stale) return;
        setInfo(i);
        if (i.email) setEmail(i.email);
      })
      .catch((e: unknown) => !stale && setLookupError(errMsg(e)));
    return () => {
      stale = true;
    };
  }, [code, mc, attempt]);
  if (status === "signedIn") return <Navigate to="/mail/inbox" replace />;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const res = await mc.api.auth.register({ inviteCode: code, name, email, password, client: clientKind, deviceName: deviceName() });
      await signedIn(res);
      navigate("/mail/inbox", { replace: true });
      setTimeout(() => ui.set({ addMailboxOpen: true }), 50);
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  if (!info && lookupError)
    return (
      <AuthLayout title={t("Your invite couldn't be checked")} subtitle={lookupError}>
        <button type="button" className="btn btn-primary btn-block" onClick={() => setAttempt((n) => n + 1)}>
          {t("Try again")}
        </button>
      </AuthLayout>
    );
  if (!info)
    return (
      <AuthLayout title={t("Checking your invite…")}>
        <Spinner />
      </AuthLayout>
    );
  if (!info.valid)
    return (
      <AuthLayout title={t("This invite can't be used")} subtitle={t("It may have expired or already been used. Ask whoever invited you for a new link.")}>
        <Link className="btn btn-block" to="/login">
          {t("Go to sign in")}
        </Link>
      </AuthLayout>
    );
  return (
    <AuthLayout title={t("Join {hub}", { hub: info.hubName || "Postern" })} subtitle={t("Create your account. Your mailboxes and settings stay private to you.")}>
      {error && <p className="error-text" role="alert">{error}</p>}
      <form className="stack" onSubmit={submit}>
        <div className="field">
          <label htmlFor="iv-name">{t("Your name")}</label>
          <input id="iv-name" className="input" value={name} onChange={(e) => setName(e.target.value)} required autoFocus autoComplete="name" />
        </div>
        <div className="field">
          <label htmlFor="iv-email">{t("Email")}</label>
          <input id="iv-email" className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required readOnly={!!info.email} autoComplete="email" />
        </div>
        <div className="field">
          <label htmlFor="iv-pass">{t("Password")}</label>
          <input id="iv-pass" className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={10} autoComplete="new-password" />
          <span className="hint">{t("At least 10 characters.")}</span>
        </div>
        <button type="submit" className="btn btn-primary btn-lg btn-block" disabled={busy}>
          {busy ? <Spinner size={14} /> : null} {t("Create account")}
        </button>
      </form>
    </AuthLayout>
  );
}

// ───────────────────────────── app login (mobile PKCE) ──

/**
 * Opens the app with its one-time code: a top-level form post to the Hub, which answers with the
 * redirect to postern://…?code=…. The code never passes through this page's scripts (HS-01).
 */
function submitAppCodeForm(action: string, ticket: string) {
  const form = document.createElement("form");
  form.method = "POST";
  form.action = action;
  form.style.display = "none";
  const input = document.createElement("input");
  input.type = "hidden";
  input.name = "ticket";
  input.value = ticket;
  form.appendChild(input);
  document.body.appendChild(form);
  form.submit();
}

/** base64url (URL parameter) → base64 (API). */
function fromBase64Url(s: string): string {
  const b = s.replace(/-/g, "+").replace(/_/g, "/");
  return b + "=".repeat((4 - (b.length % 4)) % 4);
}

export function AppLoginPage() {
  const { mc, hub, status, signOut } = useSession();
  const location = useLocation();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The browser session is older than a few minutes: confirm with the password, or sign in again.
  const [reauth, setReauth] = useState<null | "password" | "signin">(null);
  const [password, setPassword] = useState("");
  const req = useMemo<AppCodeRequest | null>(() => {
    const redirectUri = params.get("redirect_uri");
    const state = params.get("state");
    const codeChallenge = params.get("code_challenge");
    if (!redirectUri || !state || !codeChallenge) return null;
    return {
      redirectUri,
      state,
      codeChallenge,
      codeChallengeMethod: "S256",
      client: (params.get("client") as AppCodeRequest["client"]) ?? "ios",
      deviceName: params.get("device_name") ?? t("Phone"),
      // Apps that support the encryption password send their device key (base64url).
      ...(params.get("device_key") ? { publicKey: fromBase64Url(params.get("device_key")!) } : {}),
    };
  }, [params]);
  if (status === "booting") return <AuthLayout title={t("One moment…")}><Spinner /></AuthLayout>;
  // A brand-new Hub has no account yet: create it first, then come back here (not to the mailbox).
  if (status === "setup") return <Navigate to={withReturnTo("/setup", location.pathname + location.search)} replace />;
  if (status !== "signedIn") return <Navigate to={withReturnTo("/login", location.pathname + location.search)} replace />;
  if (!req || !/^(postern|exp):\/\//.test(req.redirectUri))
    return <AuthLayout title={t("This sign-in link is incomplete")} subtitle={t("Start signing in again from the app.")} />;
  const approve = async (e?: FormEvent) => {
    e?.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const me = mc.store.getSingleton("user");
      // Encryption password: the app gets the account key, sealed to its device key. Without the
      // key in this tab, the password is needed once to get it.
      if (me?.zeroAccess && req.publicKey && !mc.zeroAccess.hasAccountKey && !(reauth === "password" && password)) {
        setReauth("password");
        setBusy(false);
        return;
      }
      const sealedAccountKey = await mc.zeroAccess.accountKeyForDevice(req.publicKey, reauth === "password" ? password : undefined);
      const body = { ...req, ...(sealedAccountKey ? { sealedAccountKey } : {}) };
      const r = await mc.api.auth.appCode(reauth === "password" ? { ...body, password } : body);
      submitAppCodeForm(r.action, r.ticket);
    } catch (err) {
      if (ApiError.is(err, "reauth_required")) {
        const viaPassword = (err.details as { password?: boolean } | undefined)?.password === true;
        // The first answer only asks for the password; after that it says what was wrong.
        setError(
          reauth !== "password"
            ? null
            : hub?.hosted
              ? t("That isn't your encryption password. It's the one you chose when your Hub was set up, not the password you sign in to Postern+ with.")
              : errMsg(err),
        );
        setReauth(viaPassword ? "password" : "signin");
      } else {
        setError(errMsg(err));
      }
      setBusy(false);
    }
  };
  const signInAgain = async () => {
    setBusy(true);
    await signOut().catch(() => undefined);
    navigate(withReturnTo("/login", location.pathname + location.search), { replace: true });
  };
  const user = mc.store.getSingleton("user");
  return (
    <AuthLayout title={t("Sign in on {device}?", { device: req.deviceName })} subtitle={t("The Postern app is asking to sign in as {email}. It will sync your mail and settings.", { email: user?.email ?? "" })}>
      <div className="consent">
        {req.client === "android" || req.client === "ios" ? <Smartphone /> : <Laptop />}
        <div>
          <div className="pair-req-name">{req.deviceName}</div>
          <div className="hint">{req.client === "ios" ? "iOS" : req.client === "android" ? "Android" : req.client === "desktop" ? t("Desktop app") : req.client}</div>
        </div>
      </div>
      {error && (
        <p className="error-text" role="alert">
          {error}
        </p>
      )}
      {reauth === "signin" ? (
        <div className="stack">
          <p className="hint">{t("For your security, sign in again before allowing a new device.")}</p>
          <button type="button" className="btn btn-primary btn-lg btn-block" onClick={() => void signInAgain()} disabled={busy}>
            {busy ? <Spinner size={14} /> : <LogIn />} {t("Sign in again")}
          </button>
        </div>
      ) : (
        <form className="stack" onSubmit={(e) => void approve(e)}>
          {reauth === "password" && (
            <div className="field">
              <label htmlFor="al-pass">{hub?.hosted ? t("Encryption password") : t("Your password")}</label>
              <input id="al-pass" className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoFocus autoComplete="current-password" />
              <span className="hint">
                {hub?.hosted
                  ? t("The password you chose when your Hub was set up, not the one you sign in to Postern+ with. It unlocks your mail on {device}.", { device: req.deviceName })
                  : user?.zeroAccess && req.publicKey
                  ? t("Your password also unlocks your mail in the app on {device}.", { device: req.deviceName })
                  : t("For your security, confirm it's you before allowing a new device.")}
              </span>
            </div>
          )}
          <button type="submit" className="btn btn-primary btn-lg btn-block" disabled={busy}>
            {busy ? <Spinner size={14} /> : <KeyRound />} {t("Allow and open the app")}
          </button>
          <button type="button" className="btn btn-ghost btn-block" onClick={() => window.location.assign(`${req.redirectUri}${req.redirectUri.includes("?") ? "&" : "?"}error=access_denied&state=${encodeURIComponent(req.state)}`)}>
            {t("Cancel")}
          </button>
        </form>
      )}
    </AuthLayout>
  );
}

// ───────────────────────────── pair (new device) ──

export function PairPage() {
  const { mc, signedIn, status } = useSession();
  const navigate = useNavigate();
  const [code, setCode] = useState(() => decodeURIComponent(window.location.hash.replace(/^#/, "")).toUpperCase());
  const [claim, setClaim] = useState<PairingClaim | null>(null);
  const [state, setState] = useState<"enter" | "waiting" | "denied" | "expired">("enter");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  // A key for this pairing only: an approving device with an encryption password seals the
  // account key to it, so this browser can read the mail without asking for the password.
  const deviceKey = useRef<DeviceKey | null>(null);

  const submit = async (e?: FormEvent) => {
    e?.preventDefault();
    setBusy(true);
    setError(null);
    try {
      deviceKey.current ??= await newDeviceKey().catch(() => null);
      const publicKey = deviceKey.current ? b64(deviceKey.current.publicKey) : undefined;
      const c = await mc.api.pairing.claim({ code: code.trim().toUpperCase(), client: clientKind, deviceName: deviceName(), ...(publicKey ? { publicKey } : {}) });
      setClaim(c);
      setState("waiting");
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  // Auto-claim when opened from a pairing link (…/pair#CODE).
  useEffect(() => {
    if (code.length >= 8 && state === "enter" && window.location.hash) void submit();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (state !== "waiting" || !claim) return;
    let stop = false;
    const poll = async () => {
      if (stop) return;
      try {
        const s = await mc.api.pairing.status(claim.claimId, claim.pollToken);
        if (stop) return;
        if (s.status === "approved") {
          await signedIn(s.auth);
          if (s.sealedAccountKey && deviceKey.current) await mc.zeroAccess.acceptSealedAccountKey(deviceKey.current, s.sealedAccountKey).catch(() => false);
          navigate("/mail/inbox", { replace: true });
          return;
        }
        if (s.status === "denied" || s.status === "expired") {
          setState(s.status);
          return;
        }
      } catch {
        /* keep polling */
      }
      setTimeout(poll, 2000);
    };
    const timer = setTimeout(poll, 1200);
    return () => {
      stop = true;
      clearTimeout(timer);
    };
  }, [state, claim, mc, signedIn, navigate]);

  if (status === "signedIn" && state === "enter") return <Navigate to="/mail/inbox" replace />;

  if (state === "waiting")
    return (
      <AuthLayout title={t("Approve on your other device")} subtitle={t("Open Postern on a device where you're signed in and approve “{name}”.", { name: deviceName() })}>
        <div className="pair-wait">
          <span className="pair-pulse" aria-hidden />
          <div className="pair-code mono">{code}</div>
          <span className="hint">{t("Waiting for approval…")}</span>
        </div>
        <button type="button" className="btn btn-ghost btn-block" onClick={() => setState("enter")}>
          {t("Use a different code")}
        </button>
      </AuthLayout>
    );
  return (
    <AuthLayout
      title={state === "denied" ? t("The sign-in was denied") : state === "expired" ? t("That code has expired") : t("Sign in with a code from another device")}
      subtitle={t("On a device where you're signed in, open Settings → Devices → Connect a device, then enter the code shown there.")}
    >
      {error && <p className="error-text" role="alert">{error}</p>}
      <form className="stack" onSubmit={(e) => void submit(e)}>
        <div className="field">
          <label htmlFor="pair-code">{t("Code")}</label>
          <input id="pair-code" className="input input-mono pair-input" value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} placeholder="K7QF-2M9X" autoFocus autoComplete="off" spellCheck={false} />
        </div>
        <button type="submit" className="btn btn-primary btn-lg btn-block" disabled={busy || code.replace(/[^A-Z0-9]/g, "").length < 6}>
          {busy ? <Spinner size={14} /> : null} {t("Continue")}
        </button>
      </form>
      <p className="auth-foot">
        <Link to="/login">{t("Sign in with a password instead")}</Link>
      </p>
    </AuthLayout>
  );
}
