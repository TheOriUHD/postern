import { parseRecoveryKey, recoveryAuth, WrongKeyError } from "@postern/core";
import { Lock, LockOpen } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Link } from "react-router";
import { useLoad } from "../app/hooks";
import { useSignedIn } from "../app/session";
import { EncryptionExplainer, NewEncryptionPassword, unlockHub } from "../components/encryption";
import { LoadError } from "../components/layout";
import { Alert, Badge, Button, Field, Loading, PageHeader, PasswordInput, Section } from "../components/ui";
import { api, ApiError } from "../lib/api";
import { accountKey, accountKeyFromRecovery, dataKey, rewrap } from "../lib/crypto";
import { errorText } from "../lib/errors";
import { t } from "../lib/i18n";
import type { Encryption } from "../lib/types";

function cryptoError(e: unknown): string {
  if (e instanceof WrongKeyError) return t("Incorrect encryption password.");
  if (ApiError.is(e, "reauth_required")) return t("Incorrect encryption password.");
  return errorText(e);
}

export function EncryptionPage() {
  const { hub, needs } = useSignedIn();
  const enc = useLoad<Encryption | null>(() => (hub && hub.status === "running" ? api.get<Encryption>("/api/encryption") : Promise.resolve(null)), [hub?.status]);
  const [mode, setMode] = useState<"idle" | "change" | "recover">("idle");
  const [notice, setNotice] = useState<string | null>(null);

  const header = <PageHeader title={t("Encryption")} description={t("Your Hub's stored data is encrypted. Only your encryption password or recovery key opens it.")} />;

  if (!hub) {
    return (
      <>
        {header}
        <Section title={t("How it works")}>
          <EncryptionExplainer />
          <p className="muted">{t("You set your encryption password once your Hub exists.")}</p>
        </Section>
      </>
    );
  }
  if (needs.includes("encryption") || !hub.encryptionSet) {
    return (
      <>
        {header}
        <Section title={t("Set your encryption password")}>
          <EncryptionExplainer />
          <Link className="btn btn-primary" to="/signup">
            {t("Set encryption password")}
          </Link>
        </Section>
      </>
    );
  }
  if (hub.status !== "running") {
    return (
      <>
        {header}
        <Alert kind="warn">{t("Your Hub isn't running right now, so its encryption settings can't be changed. Try again in a few minutes.")}</Alert>
      </>
    );
  }
  if (enc.loading && !enc.data) {
    return (
      <>
        {header}
        <Loading />
      </>
    );
  }
  if (enc.error || !enc.data) {
    return (
      <>
        {header}
        <LoadError error={errorText(enc.error)} retry={enc.reload} />
      </>
    );
  }
  const e = enc.data;

  return (
    <>
      {header}
      {notice && <Alert kind="success">{notice}</Alert>}

      <Section title={t("Status")} actions={e.locked ? <Badge tone="warn">{t("Locked")}</Badge> : <Badge tone="ok">{t("Unlocked")}</Badge>}>
        {e.locked ? (
          <UnlockForm
            enc={e}
            onDone={() => {
              setNotice(t("Your Hub is unlocked. Mail sync resumes in a moment."));
              enc.reload();
            }}
          />
        ) : (
          <p className="status-line">
            <LockOpen aria-hidden="true" />
            {t("Your Hub is unlocked and syncing. It locks again only when it restarts; then any of your signed-in apps unlocks it, or you do it here.")}
          </p>
        )}
      </Section>

      <Section title={t("How it works")}>
        <EncryptionExplainer />
      </Section>

      <Section title={t("Change encryption password")} description={t("Your apps and the web app are signed out and ask for the new password when they sign in again.")}>
        {mode === "change" ? (
          <ChangeForm
            enc={e}
            onCancel={() => setMode("idle")}
            onDone={() => {
              setMode("idle");
              setNotice(t("Encryption password changed. Sign in to your apps again with the new one."));
              enc.reload();
            }}
          />
        ) : (
          <Button onClick={() => (setMode("change"), setNotice(null))}>{t("Change encryption password")}</Button>
        )}
      </Section>

      <Section title={t("Forgot your encryption password?")} description={t("Use the recovery key you saved when you set it, then choose a new encryption password. Your recovery key keeps working.")}>
        {mode === "recover" ? (
          <RecoverForm
            onCancel={() => setMode("idle")}
            onDone={() => {
              setMode("idle");
              setNotice(t("New encryption password set. Your recovery key still works."));
              enc.reload();
            }}
          />
        ) : (
          <Button onClick={() => (setMode("recover"), setNotice(null))}>{t("Use my recovery key")}</Button>
        )}
      </Section>
    </>
  );
}

function UnlockForm({ enc, onDone }: { enc: Encryption; onDone: () => void }) {
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async (ev: FormEvent) => {
    ev.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const { k } = await accountKey(enc, password);
      await unlockHub(await dataKey(enc, k));
      setPassword("");
      onDone();
    } catch (err) {
      setError(cryptoError(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="stack narrow" onSubmit={submit}>
      <p className="status-line">
        <Lock aria-hidden="true" />
        {t("Your Hub restarted and is waiting for your encryption password. Until then it can't sync mail or send notifications.")}
      </p>
      {error && <Alert kind="error">{error}</Alert>}
      <input type="text" autoComplete="username" hidden readOnly />
      <Field label={t("Encryption password")}>{(id) => <PasswordInput id={id} value={password} onChange={setPassword} autoComplete="current-password" required autoFocus />}</Field>
      <div>
        <Button type="submit" variant="primary" busy={busy}>
          {t("Unlock")}
        </Button>
      </div>
    </form>
  );
}

function ChangeForm({ enc, onCancel, onDone }: { enc: Encryption; onCancel: () => void; onDone: () => void }) {
  const [current, setCurrent] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  return (
    <div className="stack narrow">
      {error && <Alert kind="error">{error}</Alert>}
      <NewEncryptionPassword
        busy={busy}
        submitLabel={t("Change encryption password")}
        onSubmit={async (password) => {
          if (!current) {
            setError(t("Enter your current encryption password."));
            return;
          }
          setBusy(true);
          setError(null);
          try {
            const { k, authKey } = await accountKey(enc, current);
            const next = await rewrap(k, enc.hubUserId, password);
            await api.post("/api/encryption/password", { currentAuthKey: authKey, ...next });
            onDone();
          } catch (err) {
            setError(cryptoError(err));
          } finally {
            setBusy(false);
          }
        }}
      >
        <Field label={t("Current encryption password")}>{(id) => <PasswordInput id={id} value={current} onChange={setCurrent} autoComplete="current-password" required autoFocus />}</Field>
      </NewEncryptionPassword>
      <div>
        <Button variant="ghost" onClick={onCancel}>
          {t("Cancel")}
        </Button>
      </div>
    </div>
  );
}

function RecoverForm({ onCancel, onDone }: { onCancel: () => void; onDone: () => void }) {
  const [key, setKey] = useState("");
  const [opened, setOpened] = useState<{ token: string; userId: string; k: Uint8Array } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const check = async (ev: FormEvent) => {
    ev.preventDefault();
    setBusy(true);
    setError(null);
    try {
      let rec: Uint8Array;
      try {
        rec = parseRecoveryKey(key);
      } catch {
        throw new Error(t("That isn't a recovery key. It has 13 groups of 4 letters and digits."));
      }
      const begin = await api.post<{ token: string; userId: string; wrappedKRecovery: string }>("/api/encryption/recover/begin", { recoveryAuth: await recoveryAuth(rec) });
      const k = await accountKeyFromRecovery(rec, begin.userId, begin.wrappedKRecovery);
      setOpened({ token: begin.token, userId: begin.userId, k });
    } catch (err) {
      if (err instanceof WrongKeyError || ApiError.is(err, "forbidden") || ApiError.is(err, "unauthorized") || ApiError.is(err, "reauth_required")) setError(t("That recovery key doesn't match this account."));
      else setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  if (!opened) {
    return (
      <form className="stack narrow" onSubmit={check}>
        {error && <Alert kind="error">{error}</Alert>}
        <Field label={t("Recovery key")} hint={t("13 groups of 4 characters, for example ABCD-EFGH-…")}>
          {(id, d) => <textarea id={id} className="textarea input-mono" rows={2} value={key} onChange={(e) => setKey(e.target.value)} autoComplete="off" spellCheck={false} autoCapitalize="characters" required autoFocus aria-describedby={d} />}
        </Field>
        <div className="button-row">
          <Button onClick={onCancel}>{t("Cancel")}</Button>
          <Button type="submit" variant="primary" busy={busy}>
            {t("Continue")}
          </Button>
        </div>
      </form>
    );
  }
  return (
    <div className="stack narrow">
      <Alert kind="success">{t("Recovery key accepted. Choose a new encryption password.")}</Alert>
      {error && <Alert kind="error">{error}</Alert>}
      <NewEncryptionPassword
        busy={busy}
        submitLabel={t("Set new encryption password")}
        onSubmit={async (password) => {
          setBusy(true);
          setError(null);
          try {
            const next = await rewrap(opened.k, opened.userId, password);
            await api.post("/api/encryption/recover/finish", { token: opened.token, ...next });
            onDone();
          } catch (err) {
            if (ApiError.is(err, "gone")) setOpened(null);
            setError(errorText(err));
          } finally {
            setBusy(false);
          }
        }}
      />
    </div>
  );
}
