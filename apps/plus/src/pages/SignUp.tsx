import { useEffect, useReducer, useRef, useState, type FormEvent } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { useFocusHeading, useInterval } from "../app/hooks";
import { go } from "../app/navigation";
import { useFree, useSession } from "../app/session";
import { Downloads, OpenWebApp } from "../components/downloads";
import { EncryptionExplainer, NewEncryptionPassword, RecoveryKeyView, unlockHub } from "../components/encryption";
import { AuthLayout, useLegal } from "../components/layout";
import { PeriodToggle, PlanPicker } from "../components/plans";
import { Turnstile } from "../components/Turnstile";
import { Alert, Button, CodeInput, Field, PasswordInput, Spinner, cx } from "../components/ui";
import { api, ApiError } from "../lib/api";
import { setupEncryption } from "../lib/crypto";
import { errorText } from "../lib/errors";
import { getLang, t } from "../lib/i18n";
import { safeNext, withNext } from "../lib/next";
import { SIGNUP_STORE, initialSignup, persistable, progressStep, restore, signupReducer, stepForSession, visibleSteps, type SignupStep } from "../lib/signup";
import type { InviteInfo, Session } from "../lib/types";

const STORE = SIGNUP_STORE;

function loadSaved(): unknown {
  try {
    return JSON.parse(sessionStorage.getItem(STORE) ?? "null");
  } catch {
    return null;
  }
}

function stepLabel(s: SignupStep): string {
  switch (s) {
    case "email":
      return t("Email");
    case "account":
      return t("Account");
    case "plan":
      return t("Plan");
    case "encryption":
      return t("Encryption");
    default:
      return t("Done");
  }
}

export function SignUpPage() {
  const { config, session, setSession, refresh } = useSession();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const next = params.get("next");
  const inviteParam = params.get("invite");
  const [state, dispatch] = useReducer(signupReducer, undefined, () =>
    restore(initialSignup({ plan: params.get("plan"), period: params.get("period"), invite: inviteParam, email: params.get("email") ?? "" }), session ? null : loadSaved()),
  );
  const [error, setError] = useState<string | null>(null);
  const titleRef = useFocusHeading<HTMLHeadingElement>(state.step);
  // The account password, to warn when the encryption password is the same. Memory only.
  const accountPassword = useRef("");
  // The new keys live only in this component while the recovery key is on screen.
  const [keys, setKeys] = useState<{ recoveryKey: string; dek: Uint8Array } | null>(null);
  const unlock = useRef<Promise<void> | null>(null);
  const startedSignedIn = useRef(!!session);

  // Someone already set up who opens /signup: on to where they were going.
  useEffect(() => {
    if (!startedSignedIn.current || !session) return;
    startedSignedIn.current = false;
    if (inviteParam && session.needs.includes("plan")) {
      navigate(`/family/join?token=${encodeURIComponent(inviteParam)}`, { replace: true });
      return;
    }
    if (stepForSession(session) === "done") go(navigate, safeNext(next, "/"));
  }, [session, inviteParam, navigate, next]);

  useEffect(() => {
    if (session) dispatch({ type: "session", session });
  }, [session]);

  useEffect(() => {
    try {
      if (state.step === "done") sessionStorage.removeItem(STORE);
      else sessionStorage.setItem(STORE, JSON.stringify(persistable(state)));
    } catch {
      /* private mode */
    }
  }, [state]);

  useEffect(() => setError(null), [state.step]);

  // Waiting for the Hub: poll the session every 2 seconds.
  useInterval(
    () => {
      refresh().catch(() => undefined);
    },
    2000,
    state.step === "hub" && session?.hub?.status !== "failed",
  );

  if (!config) return null;
  const invite = !!state.invite;
  const free = config.billing === false;
  // Neither a family invite nor free Postern+ has a plan to choose.
  const steps = visibleSteps(invite || free);
  const current = progressStep(state.step, invite || free);
  const currentIndex = steps.indexOf(current);

  const progress = (
    <ol className="setup-steps" aria-label={t("Sign-up progress")}>
      {steps.map((s, i) => (
        <li key={s} className={cx(i === currentIndex && "is-current", i < currentIndex && "is-done")} aria-current={i === currentIndex ? "step" : undefined}>
          <span className="setup-step-n tabular" aria-hidden="true">
            {i + 1}
          </span>
          {stepLabel(s)}
        </li>
      ))}
    </ol>
  );

  const err = error && <Alert kind="error">{error}</Alert>;

  switch (state.step) {
    case "email":
      return (
        <AuthLayout title={invite ? (free ? t("Join Postern+") : t("Join Postern+ Family")) : t("Create your Postern+ account")} subtitle={invite ? undefined : free ? t("Postern+ is invite-only and free during the beta.") : t("{n} days free, no card needed.", { n: config.trialDays })} titleRef={titleRef}>
          {progress}
          {state.notice === "expired" && !error && <Alert kind="warn">{t("That code expired. Enter your email again for a new one.")}</Alert>}
          {err}
          <EmailStep
            initialEmail={state.email}
            invite={state.invite}
            onError={setError}
            onStarted={(email, signupId) => dispatch({ type: "started", email, signupId })}
          />
          <p className="auth-foot">
            {t("Already have an account?")} <Link to={withNext("/signin", next)}>{t("Sign in")}</Link>
          </p>
        </AuthLayout>
      );
    case "code":
      return (
        <AuthLayout title={t("Check your email")} subtitle={t("We sent a 6-digit code to {email}. It's valid for 15 minutes. Not there? Look in your spam folder.", { email: state.email })} titleRef={titleRef}>
          {progress}
          {err}
          <CodeStep
            signupId={state.signupId!}
            onError={setError}
            onVerified={(signupToken) => dispatch({ type: "verified", signupToken })}
            onExpired={() => dispatch({ type: "expired" })}
            onChangeEmail={() => dispatch({ type: "changeEmail" })}
          />
        </AuthLayout>
      );
    case "account":
      return (
        <AuthLayout title={t("Set up your account")} subtitle={t("This is how you sign in to Postern+ and your apps.")} titleRef={titleRef}>
          {progress}
          {err}
          <AccountStep
            email={state.email}
            signupToken={state.signupToken!}
            onError={setError}
            onExpired={() => dispatch({ type: "expired" })}
            onDone={(s, password) => {
              accountPassword.current = password;
              setSession(s);
            }}
          />
        </AuthLayout>
      );
    case "plan":
      if (free)
        return (
          <AuthLayout title={t("Setting up your Hub")} titleRef={titleRef}>
            {progress}
            {err}
            <FreeHubStep onError={setError} onDone={setSession} />
          </AuthLayout>
        );
      return (
        <AuthLayout title={t("Choose your plan")} subtitle={config.beta ? t("Postern+ is free during the beta. Your trial starts now; you can change the plan later.") : t("Your {n}-day trial starts now. No card needed; you choose whether to subscribe before it ends.", { n: config.trialDays })} wide titleRef={titleRef}>
          {progress}
          {err}
          <PlanStep plan={state.plan} period={state.period} onChoose={(plan, period) => dispatch({ type: "choose", plan, period })} onError={setError} onDone={setSession} />
        </AuthLayout>
      );
    case "hub":
      return (
        <AuthLayout title={session?.hub?.status === "failed" ? t("Your Hub couldn't be created") : t("Setting up your Hub")} titleRef={titleRef}>
          {progress}
          {session?.hub?.status === "failed" ? (
            <Alert kind="error">{t("Creating your Hub failed. Write to support@posternmail.app and we'll set it up for you.")}</Alert>
          ) : (
            <div className="waiting" role="status">
              <Spinner />
              <p>{t("Your own Hub is starting. This usually takes less than a minute.")}</p>
            </div>
          )}
        </AuthLayout>
      );
    case "encryption":
      return (
        <AuthLayout title={t("Choose your encryption password")} wide titleRef={titleRef}>
          {progress}
          <EncryptionExplainer />
          {err}
          <EncryptionStep
            hubUserId={session?.hub?.hubUserId ?? ""}
            avoid={accountPassword.current}
            onError={setError}
            onConflict={() => void refresh()}
            onDone={(k) => {
              setKeys(k);
              // Unlock the Hub while the recovery key is on screen, so mail starts syncing.
              unlock.current = unlockHub(k.dek);
              unlock.current.catch(() => undefined);
              dispatch({ type: "encryptionSet" });
            }}
          />
        </AuthLayout>
      );
    case "recovery":
      return (
        <AuthLayout title={t("Save your recovery key")} subtitle={t("If you forget your encryption password, this key is the only way back to your Hub's data. We don't keep a copy.")} wide titleRef={titleRef}>
          {progress}
          {err}
          {keys ? (
            <RecoveryStep
              recoveryKey={keys.recoveryKey}
              dek={keys.dek}
              email={session?.account.email ?? state.email}
              unlock={unlock}
              onDone={async () => {
                const s = await refresh().catch(() => null);
                setKeys(null);
                dispatch({ type: "recoverySaved", session: s });
              }}
            />
          ) : (
            <Alert kind="info">{t("Your recovery key was shown when you set the encryption password.")}</Alert>
          )}
        </AuthLayout>
      );
    case "done":
      return (
        <AuthLayout title={t("You're all set")} subtitle={t("Sign in to the Postern apps with your Postern+ account. They'll ask for your encryption password once per device.")} titleRef={titleRef}>
          {next && safeNext(next, "") ? (
            <Button variant="primary" block onClick={() => go(navigate, safeNext(next))}>
              {t("Continue")}
            </Button>
          ) : (
            <>
              <OpenWebApp />
              <h2 className="subhead">{t("Get the apps")}</h2>
              <Downloads config={config} />
              <p className="auth-foot">
                <Link to="/">{t("Go to your account")}</Link>
              </p>
            </>
          )}
        </AuthLayout>
      );
  }
}

function EmailStep({ initialEmail, invite, onError, onStarted }: { initialEmail: string; invite: string | null; onError: (e: string | null) => void; onStarted: (email: string, signupId: string) => void }) {
  const { config } = useSession();
  const [email, setEmail] = useState(initialEmail);
  const [betaCode, setBetaCode] = useState("");
  const [betaError, setBetaError] = useState<string | null>(null);
  const [turnstileToken, setTurnstileToken] = useState<string | null>(null);
  const [turnstileReset, setTurnstileReset] = useState(0);
  const [turnstileBroken, setTurnstileBroken] = useState(false);
  const [busy, setBusy] = useState(false);
  const legal = useLegal();
  const [inviteInfo, setInviteInfo] = useState<InviteInfo | null | "error">(null);

  useEffect(() => {
    if (!invite) return;
    let live = true;
    api
      .get<InviteInfo>(`/api/family/invite?token=${encodeURIComponent(invite)}`)
      .then((i) => {
        if (!live) return;
        setInviteInfo(i);
        if (i.valid) setEmail(i.email);
      })
      .catch(() => live && setInviteInfo("error"));
    return () => {
      live = false;
    };
  }, [invite]);

  if (invite && inviteInfo === null) return <Spinner label={t("Loading the invite")} />;
  if (invite && (inviteInfo === "error" || (inviteInfo && !inviteInfo.valid))) {
    return (
      <Alert kind="warn" title={t("This invite isn't valid anymore")}>
        <p>{t("Invites expire after 7 days. Ask the person who invited you for a new one.")}</p>
      </Alert>
    );
  }
  if (invite && inviteInfo && inviteInfo !== "error" && inviteInfo.accountExists) {
    return (
      <>
        <Alert kind="info">{t("{name} invited {email}. That address already has a Postern+ account: sign in to join.", { name: inviteInfo.ownerName, email: inviteInfo.email })}</Alert>
        <Link className="btn btn-primary btn-block" to={`/signin?email=${encodeURIComponent(inviteInfo.email)}&next=${encodeURIComponent(`/family/join?token=${invite}`)}`}>
          {t("Sign in to join")}
        </Link>
      </>
    );
  }

  const needsBeta = !invite;
  const siteKey = config?.turnstileSiteKey;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    onError(null);
    setBetaError(null);
    if (siteKey && !turnstileToken && !turnstileBroken) {
      onError(t("Wait for the security check to finish."));
      return;
    }
    setBusy(true);
    try {
      const r = await api.post<{ signupId: string }>("/api/signup/start", {
        email: email.trim(),
        lang: getLang(),
        betaCode: needsBeta ? betaCode.trim() : undefined,
        inviteToken: invite ?? undefined,
        turnstileToken: turnstileToken ?? undefined,
      });
      onStarted(email.trim(), r.signupId);
    } catch (err) {
      if (ApiError.is(err, "beta_code_invalid")) setBetaError(t("That access code isn't valid."));
      else onError(errorText(err));
      if (siteKey) {
        setTurnstileToken(null);
        setTurnstileReset((n) => n + 1);
      }
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="stack" onSubmit={submit}>
      {invite && inviteInfo && inviteInfo !== "error" && <Alert kind="info">{config?.billing === false ? t("{name} invited you to their Postern+ Hub. Your account and data there stay private to you.", { name: inviteInfo.ownerName }) : t("{name} invited you to their Postern+ Family plan. Your own Hub account and data stay private to you.", { name: inviteInfo.ownerName })}</Alert>}
      <Field label={t("Email")} hint={invite ? t("The invite is for this address.") : t("We'll send a code to check it's yours.")}>
        {(id, d) => <input id={id} className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="email" autoFocus={!invite} required readOnly={!!invite} aria-describedby={d} />}
      </Field>
      {needsBeta && (
        <Field label={t("Access code")} hint={t("Postern+ is invite-only. Enter the access code you were given.")} error={betaError}>
          {(id, d) => <input id={id} className="input input-mono" value={betaCode} onChange={(e) => setBetaCode(e.target.value)} autoComplete="off" autoCapitalize="characters" spellCheck={false} required aria-describedby={d} aria-invalid={!!betaError || undefined} />}
        </Field>
      )}
      {siteKey && <Turnstile siteKey={siteKey} onToken={setTurnstileToken} resetKey={turnstileReset} onError={() => setTurnstileBroken(true)} />}
      <Button type="submit" variant="primary" block busy={busy}>
        {t("Continue")}
      </Button>
      <p className="fine-print">
        {t("The privacy policy says what Postern+ stores about you.")} {legal?.privacy && <a href={legal.privacy}>{t("Privacy")}</a>}
        {legal?.privacy && legal.imprint && " · "}
        {legal?.imprint && <a href={legal.imprint}>{t("Imprint")}</a>}
      </p>
    </form>
  );
}

function CodeStep({ signupId, onError, onVerified, onExpired, onChangeEmail }: { signupId: string; onError: (e: string | null) => void; onVerified: (token: string) => void; onExpired: () => void; onChangeEmail: () => void }) {
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [cooldown, setCooldown] = useState(60);
  const [resent, setResent] = useState(false);
  useInterval(() => setCooldown((c) => Math.max(0, c - 1)), 1000, cooldown > 0);

  const verify = async (value: string) => {
    setBusy(true);
    onError(null);
    try {
      const r = await api.post<{ signupToken: string }>("/api/signup/verify", { signupId, code: value });
      onVerified(r.signupToken);
    } catch (err) {
      if (ApiError.is(err, "gone")) onExpired();
      else onError(errorText(err));
      setCode("");
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      className="stack"
      onSubmit={(e) => {
        e.preventDefault();
        void verify(code);
      }}
    >
      <Field label={t("Code")}>
        {(id) => (
          <CodeInput
            id={id}
            value={code}
            onChange={(v) => {
              setCode(v);
              if (v.length === 6 && !busy) void verify(v);
            }}
            autoFocus
          />
        )}
      </Field>
      <Button type="submit" variant="primary" block busy={busy} disabled={code.length !== 6}>
        {t("Verify")}
      </Button>
      <div className="row-between">
        <button type="button" className="link-btn" onClick={onChangeEmail}>
          {t("Use a different email")}
        </button>
        <button
          type="button"
          className="link-btn"
          disabled={cooldown > 0}
          onClick={async () => {
            onError(null);
            try {
              await api.post("/api/signup/resend", { signupId });
              setResent(true);
              setCooldown(60);
            } catch (err) {
              if (ApiError.is(err, "gone")) onExpired();
              else onError(errorText(err));
            }
          }}
        >
          {cooldown > 0 ? t("Send again in {n} s", { n: cooldown }) : t("Send a new code")}
        </button>
      </div>
      {resent && (
        <p className="hint" role="status">
          {t("A new code is on its way.")}
        </p>
      )}
    </form>
  );
}

function AccountStep({ email, signupToken, onError, onExpired, onDone }: { email: string; signupToken: string; onError: (e: string | null) => void; onExpired: () => void; onDone: (s: Session, password: string) => void }) {
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [pwError, setPwError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const free = useFree();
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    onError(null);
    if (password.length < 10) {
      setPwError(t("Use at least 10 characters."));
      return;
    }
    setPwError(null);
    setBusy(true);
    try {
      const s = await api.post<Session>("/api/signup/complete", { signupToken, name: name.trim(), password });
      onDone(s, password);
    } catch (err) {
      if (ApiError.is(err, "gone")) onExpired();
      else if (ApiError.is(err, "password_weak")) setPwError(errorText(err));
      else onError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="stack" onSubmit={submit} noValidate>
      <input type="email" value={email} autoComplete="username" readOnly hidden />
      <Field label={t("Your name")} hint={free ? t("Shown to people who share your Hub.") : t("Shown to people in your family plan.")}>
        {(id, d) => <input id={id} className="input" value={name} onChange={(e) => setName(e.target.value)} autoComplete="name" autoFocus required aria-describedby={d} />}
      </Field>
      <Field label={t("Account password")} hint={t("At least 10 characters.")} error={pwError}>
        {(id, d) => <PasswordInput id={id} value={password} onChange={setPassword} autoComplete="new-password" required minLength={10} describedBy={d} invalid={!!pwError} />}
      </Field>
      <Button type="submit" variant="primary" block busy={busy} disabled={!name.trim()}>
        {t("Create account")}
      </Button>
    </form>
  );
}

function PlanStep({ plan, period, onChoose, onError, onDone }: { plan: "plus" | "family"; period: "month" | "year"; onChoose: (plan: "plus" | "family", period: "month" | "year") => void; onError: (e: string | null) => void; onDone: (s: Session) => void }) {
  const { config } = useSession();
  const [busy, setBusy] = useState(false);
  if (!config) return null;
  const submit = async () => {
    setBusy(true);
    onError(null);
    try {
      onDone(await api.post<Session>("/api/hub", { plan, period }));
    } catch (err) {
      onError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="stack">
      <PeriodToggle period={period} onChange={(p) => onChoose(plan, p)} plans={config.plans} />
      <PlanPicker plans={config.plans} plan={plan} period={period} onChange={(p) => onChoose(p, period)} trialDays={config.trialDays} />
      <Button variant="primary" block size="lg" busy={busy} onClick={submit}>
        {t("Start my free trial")}
      </Button>
    </div>
  );
}

/** Free Postern+ has nothing to choose: the Hub is created right away. */
function FreeHubStep({ onError, onDone }: { onError: (e: string | null) => void; onDone: (s: Session) => void }) {
  const [failed, setFailed] = useState(false);
  const started = useRef(false);
  const create = async () => {
    setFailed(false);
    onError(null);
    try {
      onDone(await api.post<Session>("/api/hub", {}));
    } catch (err) {
      onError(errorText(err));
      setFailed(true);
    }
  };
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void create();
  });
  if (failed)
    return (
      <div className="stack">
        <Button variant="primary" block onClick={() => void create()}>
          {t("Try again")}
        </Button>
        <p className="auth-foot">
          <Link to="/">{t("Go to your account")}</Link>
        </p>
      </div>
    );
  return (
    <div className="waiting" role="status">
      <Spinner />
    </div>
  );
}

function EncryptionStep({ hubUserId, avoid, onError, onConflict, onDone }: { hubUserId: string; avoid: string; onError: (e: string | null) => void; onConflict: () => void; onDone: (k: { recoveryKey: string; dek: Uint8Array }) => void }) {
  const [busy, setBusy] = useState(false);
  return (
    <NewEncryptionPassword
      busy={busy}
      avoid={avoid || undefined}
      submitLabel={busy ? t("Making your keys…") : t("Set encryption password")}
      onSubmit={async (password) => {
        setBusy(true);
        onError(null);
        try {
          const r = await setupEncryption(password, hubUserId);
          await api.post("/api/encryption/setup", r.body);
          onDone({ recoveryKey: r.recoveryKey, dek: r.dek });
        } catch (err) {
          if (ApiError.is(err, "conflict")) onConflict();
          else onError(errorText(err));
        } finally {
          setBusy(false);
        }
      }}
    />
  );
}

function RecoveryStep({ recoveryKey, dek, email, unlock, onDone }: { recoveryKey: string; dek: Uint8Array; email: string; unlock: { current: Promise<void> | null }; onDone: () => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [unlockError, setUnlockError] = useState<string | null>(null);
  const finish = async () => {
    setBusy(true);
    setUnlockError(null);
    try {
      try {
        await (unlock.current ?? unlockHub(dek));
      } catch {
        // One more try: the Hub may have restarted and has a new key.
        unlock.current = unlockHub(dek);
        await unlock.current;
      }
      await onDone();
    } catch (err) {
      setUnlockError(errorText(err));
      setBusy(false);
    }
  };
  return (
    <>
      <RecoveryKeyView recoveryKey={recoveryKey} email={email} onContinue={finish} busy={busy} continueLabel={t("Continue")} />
      {unlockError && (
        <Alert kind="error" title={t("Your Hub isn't unlocked yet")}>
          <p>{unlockError}</p>
          <p>{t("You can continue and unlock it later on the Encryption page.")}</p>
          <button type="button" className="link-btn" onClick={() => void onDone()}>
            {t("Continue without unlocking")}
          </button>
        </Alert>
      )}
    </>
  );
}
