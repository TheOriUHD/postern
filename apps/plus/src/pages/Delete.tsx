import { useState, type FormEvent } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { useFree, useSession, useSignedIn } from "../app/session";
import { AuthLayout } from "../components/layout";
import { Alert, Button, Field, PageHeader, PasswordInput, Section } from "../components/ui";
import { api, ApiError } from "../lib/api";
import { clearHintCookie } from "../lib/cookies";
import { errorText } from "../lib/errors";
import { date } from "../lib/format";
import { t } from "../lib/i18n";

export function DeletePage() {
  const { account, hub, subscription: sub } = useSignedIn();
  const { setSession } = useSession();
  const navigate = useNavigate();
  const free = useFree();
  const [confirm, setConfirm] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const member = hub?.role === "member";
  const familyOwner = !member && sub?.plan === "family" && sub.members > 1;
  const matches = confirm.trim().toLowerCase() === account.email.toLowerCase();

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!matches) {
      setError(t("Type your email address exactly as shown to confirm."));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const r = await api.post<{ deletesAt: string }>("/api/account/delete", { password, confirm: account.email });
      // The account is closed: sign out here too.
      await api.post("/api/signout", {}, { quiet401: true }).catch(() => undefined);
      clearHintCookie();
      setSession(null);
      navigate(`/deleted?at=${encodeURIComponent(r.deletesAt)}${member ? "&member=1" : ""}`, { replace: true });
    } catch (err) {
      setError(ApiError.is(err, "reauth_required") ? t("Incorrect password.") : errorText(err));
      setBusy(false);
    }
  };

  return (
    <>
      <PageHeader title={t("Delete account")} />
      <Section title={member ? t("Leave Postern+ and delete your data") : t("Delete your Postern+ account")}>
        <div className="prose">
          {member ? (
            <>
              <p>{free ? t("This deletes your user on the shared Hub and your Postern+ account. Everyone else's data stays as it is.") : t("This deletes your account on the family Hub and your Postern+ account. The family plan and everyone else's data stay as they are.")}</p>
              <ul>
                <li>{t("Your mailbox connections, settings, rules and search index on the Hub are deleted.")}</li>
                <li>{t("Your apps are signed out.")}</li>
                <li>{t("Your mail itself stays in your mailboxes at your mail providers.")}</li>
              </ul>
            </>
          ) : (
            <>
              <p>{t("This closes your account and deletes your Hub. It can't be undone.")}</p>
              <ul>
                {!free && <li>{t("Your plan ends now, without a refund for the rest of the period.")}</li>}
                <li>{t("Your Hub stops at once and its data is deleted within a minute. Backups are gone within 30 days.")}</li>
                {familyOwner && <li>{free ? t("Everyone who shares your Hub loses access to it. They get an email and keep their Postern+ accounts.") : t("Everyone in your family plan loses access to the Hub. They get an email and keep their Postern+ accounts.")}</li>}
                <li>{t("Your mail itself stays in your mailboxes at your mail providers.")}</li>
                {!free && <li>{t("We keep invoices with your billing address only, as tax law requires.")}</li>}
              </ul>
            </>
          )}
          {hub && (
            <p>
              {t("Want a copy first?")} <Link to="/data">{t("Export your data")}</Link>
            </p>
          )}
        </div>
        {error && <Alert kind="error">{error}</Alert>}
        <form className="stack narrow" onSubmit={submit} noValidate>
          <Field label={t("Type {email} to confirm", { email: account.email })}>
            {(id) => <input id={id} className="input" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="off" spellCheck={false} autoCapitalize="off" required />}
          </Field>
          <Field label={t("Password")}>{(id) => <PasswordInput id={id} value={password} onChange={setPassword} autoComplete="current-password" required />}</Field>
          <div>
            <Button type="submit" variant="danger" busy={busy} disabled={!matches || !password}>
              {member ? t("Delete my data and account") : t("Delete account and Hub")}
            </Button>
          </div>
        </form>
      </Section>
    </>
  );
}

export function DeletedPage() {
  const [params] = useSearchParams();
  const { config } = useSession();
  const at = params.get("at");
  const member = params.get("member") === "1";
  return (
    <AuthLayout title={t("Your account is deleted")} subtitle={member ? t("Your data on the family Hub is deleted and you're signed out.") : at ? t("Your Hub is stopped and its data is deleted. The last backups are gone by {date}.", { date: date(at) }) : t("Your Hub is stopped and its data is deleted.")}>
      <p className="muted">{t("We sent a confirmation to your email address.")}</p>
      {config?.siteUrl && (
        <a className="btn btn-block" href={config.siteUrl}>
          {t("Go to posternmail.app")}
        </a>
      )}
    </AuthLayout>
  );
}
