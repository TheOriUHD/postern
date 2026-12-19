import { Fingerprint, KeyRound } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { useFocusHeading } from "../app/hooks";
import { afterSignIn } from "../app/navigation";
import { useSession } from "../app/session";
import { AuthLayout } from "../components/layout";
import { Alert, Button, CodeInput, Field, PasswordInput } from "../components/ui";
import { api, ApiError } from "../lib/api";
import { errorText } from "../lib/errors";
import { t } from "../lib/i18n";
import { withNext } from "../lib/next";
import { passkeyCancelled, passkeyErrorText, passkeysSupported, signInWithPasskey } from "../lib/passkeys";
import type { MfaChallenge, Session } from "../lib/types";

function isMfa(r: Session | MfaChallenge): r is MfaChallenge {
  return "mfa" in r && !!r.mfa;
}

function signInError(e: unknown): string {
  if (ApiError.is(e, "unauthorized")) return t("Incorrect email or password.");
  if (ApiError.is(e, "forbidden")) return t("This account can't sign in right now. Write to support@posternmail.app.");
  return errorText(e);
}

export function SignInPage() {
  const { session, setSession, config } = useSession();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const next = params.get("next");
  const [email, setEmail] = useState(params.get("email") ?? "");
  const [password, setPassword] = useState("");
  const [mfa, setMfa] = useState<MfaChallenge["mfa"] | null>(null);
  const [method, setMethod] = useState<"totp" | "recovery">("totp");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState<"password" | "passkey" | "mfa" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const titleRef = useFocusHeading<HTMLHeadingElement>(mfa ? "mfa" : "password");
  const passkeys = !!config?.passkeys && passkeysSupported();

  // Already signed in: straight on.
  useEffect(() => {
    if (session) afterSignIn(navigate, session, next);
  }, [session, navigate, next]);

  const done = (s: Session) => {
    setSession(s);
    afterSignIn(navigate, s, next);
  };

  const submitPassword = async (e: FormEvent) => {
    e.preventDefault();
    setBusy("password");
    setError(null);
    try {
      const r = await api.post<Session | MfaChallenge>("/api/signin", { email: email.trim(), password }, { quiet401: true });
      if (isMfa(r)) {
        setMfa(r.mfa);
        setMethod(r.mfa.methods.includes("totp") ? "totp" : "recovery");
        setCode("");
      } else done(r);
    } catch (err) {
      setError(signInError(err));
    } finally {
      setBusy(null);
    }
  };

  const submitCode = async (e: FormEvent) => {
    e.preventDefault();
    if (!mfa) return;
    setBusy("mfa");
    setError(null);
    try {
      const body = method === "totp" ? { token: mfa.token, totp: code } : { token: mfa.token, recoveryCode: code.trim().toLowerCase() };
      done(await api.post<Session>("/api/signin/mfa", body, { quiet401: true }));
    } catch (err) {
      if (ApiError.is(err, "gone")) {
        setMfa(null);
        setError(t("That took too long. Sign in again."));
      } else if (ApiError.is(err, "unauthorized") || ApiError.is(err, "code_invalid")) setError(method === "totp" ? t("That code isn't right.") : t("That recovery code isn't right or was already used."));
      else setError(errorText(err));
    } finally {
      setBusy(null);
    }
  };

  const passkey = async (asSecondFactor: boolean) => {
    setBusy("passkey");
    setError(null);
    try {
      const begin = asSecondFactor && mfa ? await api.post<{ token?: string; options: unknown }>("/api/signin/mfa/passkey/begin", { token: mfa.token }, { quiet401: true }) : await api.post<{ token: string; options: unknown }>("/api/signin/passkey/begin", {}, { quiet401: true });
      const credential = await signInWithPasskey(begin.options);
      const s =
        asSecondFactor && mfa
          ? await api.post<Session>("/api/signin/mfa/passkey/finish", { token: mfa.token, credential }, { quiet401: true })
          : await api.post<Session>("/api/signin/passkey/finish", { token: begin.token, credential }, { quiet401: true });
      done(s);
    } catch (err) {
      if (passkeyCancelled(err)) return;
      if (err instanceof ApiError) setError(ApiError.is(err, "unauthorized") ? t("This passkey isn't registered with Postern+.") : errorText(err));
      else setError(passkeyErrorText(err));
    } finally {
      setBusy(null);
    }
  };

  if (mfa) {
    return (
      <AuthLayout title={t("Two-factor authentication")} subtitle={method === "totp" ? t("Enter the 6-digit code from your authenticator app.") : t("Enter one of the recovery codes you saved when you turned on two-factor authentication.")} titleRef={titleRef}>
        {error && <Alert kind="error">{error}</Alert>}
        <form className="stack" onSubmit={submitCode}>
          {method === "totp" ? (
            <Field label={t("Code")}>{(id, d) => <CodeInput id={id} value={code} onChange={setCode} autoFocus describedBy={d} />}</Field>
          ) : (
            <Field label={t("Recovery code")} hint={t("Each recovery code works once.")}>
              {(id, d) => <input id={id} className="input input-mono" value={code} onChange={(e) => setCode(e.target.value)} autoComplete="off" spellCheck={false} autoCapitalize="off" autoFocus required aria-describedby={d} placeholder="xxxx-xxxx" />}
            </Field>
          )}
          <Button type="submit" variant="primary" block busy={busy === "mfa"} disabled={!!busy || (method === "totp" && code.length !== 6)}>
            {t("Sign in")}
          </Button>
        </form>
        <div className="stack-sm">
          {mfa.methods.includes("passkey") && passkeys && (
            <Button block onClick={() => passkey(true)} busy={busy === "passkey"} disabled={!!busy}>
              <Fingerprint aria-hidden="true" />
              {t("Use a passkey")}
            </Button>
          )}
          {mfa.methods.includes("totp") && method !== "totp" && (
            <button type="button" className="link-btn" onClick={() => (setMethod("totp"), setCode(""), setError(null))}>
              {t("Use your authenticator app")}
            </button>
          )}
          {mfa.methods.includes("recovery") && method !== "recovery" && (
            <button type="button" className="link-btn" onClick={() => (setMethod("recovery"), setCode(""), setError(null))}>
              {t("Use a recovery code")}
            </button>
          )}
          <button type="button" className="link-btn" onClick={() => (setMfa(null), setPassword(""), setError(null))}>
            {t("Back to sign-in")}
          </button>
        </div>
      </AuthLayout>
    );
  }

  return (
    <AuthLayout title={t("Sign in to Postern+")} subtitle={config?.billing === false ? t("Manage your security and data.") : t("Manage your plan, security and data.")} titleRef={titleRef}>
      {params.get("reset") === "1" && !error && <Alert kind="success">{t("Your password is changed. Sign in with the new one.")}</Alert>}
      {error && <Alert kind="error">{error}</Alert>}
      <form className="stack" onSubmit={submitPassword}>
        <Field label={t("Email")}>{(id) => <input id={id} className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="username webauthn" autoFocus required />}</Field>
        <Field label={t("Password")}>{(id) => <PasswordInput id={id} value={password} onChange={setPassword} autoComplete="current-password" required />}</Field>
        <div className="row-between">
          <Link to={withNext(`/signin/forgot${email ? `?email=${encodeURIComponent(email)}` : ""}`, next)} className="small-link">
            {t("Forgot your password?")}
          </Link>
        </div>
        <Button type="submit" variant="primary" block busy={busy === "password"} disabled={!!busy}>
          {t("Sign in")}
        </Button>
      </form>
      {passkeys && (
        <>
          <div className="auth-or">{t("or")}</div>
          <Button block onClick={() => passkey(false)} busy={busy === "passkey"} disabled={!!busy}>
            <KeyRound aria-hidden="true" />
            {t("Sign in with a passkey")}
          </Button>
        </>
      )}
      <p className="auth-foot">
        {t("New to Postern+?")} <Link to={withNext("/signup", next)}>{t("Create an account")}</Link>
      </p>
    </AuthLayout>
  );
}

/** Forgot the account password: a code by email, then a new password. The encryption password stays. */
export function ForgotPasswordPage() {
  const [params] = useSearchParams();
  const next = params.get("next");
  const navigate = useNavigate();
  const [email, setEmail] = useState(params.get("email") ?? "");
  const [resetId, setResetId] = useState<string | null>(null);
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const titleRef = useFocusHeading<HTMLHeadingElement>(resetId);

  const start = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const r = await api.post<{ resetId: string }>("/api/password/forgot", { email: email.trim() }, { quiet401: true });
      setResetId(r.resetId);
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const finish = async (e: FormEvent) => {
    e.preventDefault();
    if (password.length < 10) {
      setError(t("Use at least 10 characters."));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await api.post("/api/password/reset", { resetId, code, password }, { quiet401: true });
      navigate(withNext(`/signin?reset=1&email=${encodeURIComponent(email.trim())}`, next), { replace: true });
    } catch (err) {
      if (ApiError.is(err, "gone")) {
        setResetId(null);
        setCode("");
      }
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  if (!resetId) {
    return (
      <AuthLayout title={t("Reset your password")} subtitle={t("We'll email you a code. Your encryption password and your mail aren't affected.")} titleRef={titleRef}>
        {error && <Alert kind="error">{error}</Alert>}
        <form className="stack" onSubmit={start}>
          <Field label={t("Email")}>{(id) => <input id={id} className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="username" autoFocus required />}</Field>
          <Button type="submit" variant="primary" block busy={busy}>
            {t("Send code")}
          </Button>
        </form>
        <p className="auth-foot">
          <Link to={withNext("/signin", next)}>{t("Back to sign-in")}</Link>
        </p>
      </AuthLayout>
    );
  }
  return (
    <AuthLayout title={t("Choose a new password")} subtitle={t("If {email} has a Postern+ account, a 6-digit code is on its way. It's valid for 15 minutes.", { email: email.trim() })} titleRef={titleRef}>
      {error && <Alert kind="error">{error}</Alert>}
      <form className="stack" onSubmit={finish}>
        <Field label={t("Code")}>{(id) => <CodeInput id={id} value={code} onChange={setCode} autoFocus />}</Field>
        <Field label={t("New password")} hint={t("At least 10 characters.")}>
          {(id, d) => <PasswordInput id={id} value={password} onChange={setPassword} autoComplete="new-password" required minLength={10} describedBy={d} />}
        </Field>
        <Alert kind="info">{t("Every device is signed out of Postern+. Two-factor authentication stays on.")}</Alert>
        <Button type="submit" variant="primary" block busy={busy} disabled={code.length !== 6}>
          {t("Set new password")}
        </Button>
      </form>
    </AuthLayout>
  );
}
