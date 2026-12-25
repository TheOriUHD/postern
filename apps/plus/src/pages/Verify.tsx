import { useEffect, useState, type FormEvent } from "react";
import { Link, Navigate, useNavigate, useSearchParams } from "react-router";
import { useSession } from "../app/session";
import { AuthLayout, BootScreen } from "../components/layout";
import { Alert, Button, CodeInput, Field } from "../components/ui";
import { api, ApiError } from "../lib/api";
import { errorText } from "../lib/errors";
import { t } from "../lib/i18n";
import { SIGNUP_STORE } from "../lib/signup";
import type { Account } from "../lib/types";

/**
 * Code entry outside the sign-up page: a sign-up continued from the email's link
 * (`?signup=<signupId>&code=…`), or confirming a new email address for a signed-in account.
 */
export function VerifyPage() {
  const { session, setSession } = useSession();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const signupId = params.get("signup") ?? params.get("signupId");
  const [code, setCode] = useState((params.get("code") ?? "").replace(/\D/g, "").slice(0, 6));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);

  const verifySignup = async (value: string) => {
    setBusy(true);
    setError(null);
    try {
      const r = await api.post<{ signupToken: string }>("/api/signup/verify", { signupId, code: value });
      try {
        const saved = JSON.parse(sessionStorage.getItem(SIGNUP_STORE) ?? "{}") as Record<string, unknown>;
        sessionStorage.setItem(SIGNUP_STORE, JSON.stringify({ ...saved, step: "account", signupToken: r.signupToken }));
      } catch {
        /* storage blocked: the sign-up page starts again */
      }
      navigate("/signup", { replace: true });
    } catch (err) {
      setError(ApiError.is(err, "gone") ? t("This code expired. Start the sign-up again.") : errorText(err));
    } finally {
      setBusy(false);
    }
  };

  // A link with the code in it: verify straight away.
  useEffect(() => {
    if (signupId && code.length === 6) void verifySignup(code);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (signupId) {
    return (
      <AuthLayout title={t("Confirm your email")} subtitle={t("Enter the 6-digit code from the email we sent you. Not there? Look in your spam folder.")}>
        {error && <Alert kind="error">{error}</Alert>}
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            void verifySignup(code);
          }}
        >
          <Field label={t("Code")}>{(id) => <CodeInput id={id} value={code} onChange={setCode} autoFocus />}</Field>
          <Button type="submit" variant="primary" block busy={busy} disabled={code.length !== 6}>
            {t("Verify")}
          </Button>
        </form>
        <p className="auth-foot">
          <Link to="/signup">{t("Start again")}</Link>
        </p>
      </AuthLayout>
    );
  }

  if (session === undefined) return <BootScreen />;
  if (!session) return <Navigate to={`/signin?next=${encodeURIComponent("/verify" + (params.toString() ? `?${params}` : ""))}`} replace />;

  const pending = session.account.pendingEmail;
  if (done) {
    return (
      <AuthLayout title={t("Email address changed")} subtitle={t("You now sign in with {email}.", { email: done })}>
        <Link className="btn btn-primary btn-block" to="/security">
          {t("Back to security")}
        </Link>
      </AuthLayout>
    );
  }
  if (!pending) {
    return (
      <AuthLayout title={t("Nothing to confirm")} subtitle={t("There's no email change waiting for a code.")}>
        <Link className="btn btn-primary btn-block" to="/">
          {t("Go to your account")}
        </Link>
      </AuthLayout>
    );
  }

  const confirm = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const account = await api.post<Account>("/api/account/email/confirm", { code });
      setSession({ ...session, account });
      setDone(account.email);
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <AuthLayout title={t("Confirm your new email")} subtitle={t("We sent a 6-digit code to {email}. Not there? Look in your spam folder.", { email: pending })}>
      {error && <Alert kind="error">{error}</Alert>}
      <form className="stack" onSubmit={confirm}>
        <Field label={t("Code")}>{(id) => <CodeInput id={id} value={code} onChange={setCode} autoFocus />}</Field>
        <Button type="submit" variant="primary" block busy={busy} disabled={code.length !== 6}>
          {t("Confirm")}
        </Button>
      </form>
      <p className="auth-foot">
        <Link to="/security">{t("Cancel")}</Link>
      </p>
    </AuthLayout>
  );
}
