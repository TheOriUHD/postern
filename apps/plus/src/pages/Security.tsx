import QRCode from "qrcode";
import { Download, KeyRound, Laptop } from "lucide-react";
import { useEffect, useId, useState, type FormEvent } from "react";
import { Link, useLocation } from "react-router";
import { useLoad } from "../app/hooks";
import { useSession, useSignedIn } from "../app/session";
import { actionError, useStepUp } from "../app/stepup";
import { AuditList } from "../components/audit";
import { LoadError } from "../components/layout";
import { Alert, Badge, Button, CodeInput, CopyButton, Dialog, Field, Loading, PageHeader, PasswordInput, Section, saveFile } from "../components/ui";
import { api, ApiError } from "../lib/api";
import { errorText } from "../lib/errors";
import { date, dateTime } from "../lib/format";
import { plural, t } from "../lib/i18n";
import { defaultPasskeyName, passkeyCancelled, passkeyErrorText, passkeysSupported, registerPasskey } from "../lib/passkeys";
import type { Account, AuditEntry, Passkey, PortalSession } from "../lib/types";

/** Shared state for one section's action: busy, error and a success notice. */
function useAction() {
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const run = async (key: string, fn: () => Promise<void>) => {
    setBusy(key);
    setError(null);
    setNotice(null);
    try {
      await fn();
    } catch (e) {
      const text = actionError(e);
      if (text) setError(text);
    } finally {
      setBusy(null);
    }
  };
  const messages = (
    <>
      {error && <Alert kind="error">{error}</Alert>}
      {notice && <Alert kind="success">{notice}</Alert>}
    </>
  );
  return { busy, error, notice, setError, setNotice, run, messages };
}

export function SecurityPage() {
  const loc = useLocation();
  useEffect(() => {
    if (!loc.hash) return;
    document.getElementById(loc.hash.slice(1))?.scrollIntoView();
  }, [loc.hash]);
  return (
    <>
      <PageHeader title={t("Security")} description={t("Your Postern+ sign-in: password, two-factor authentication, passkeys and where you're signed in.")} />
      <ProfileSection />
      <PasswordSection />
      <TwoFactorSection />
      <PasskeysSection />
      <SessionsSection />
      <ActivitySection />
    </>
  );
}

function ProfileSection() {
  const { account } = useSignedIn();
  const { session, setSession } = useSession();
  const a = useAction();
  const [name, setName] = useState(account.name);
  const [editingEmail, setEditingEmail] = useState(false);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const setAccount = (acc: Account) => session && setSession({ ...session, account: acc });

  return (
    <Section title={t("Account")}>
      {a.messages}
      <form
        className="inline-form"
        onSubmit={(e) => {
          e.preventDefault();
          void a.run("name", async () => {
            setAccount(await api.patch<Account>("/api/account", { name: name.trim() }));
            a.setNotice(t("Name saved."));
          });
        }}
      >
        <Field label={t("Name")}>{(id) => <input id={id} className="input" value={name} onChange={(e) => setName(e.target.value)} autoComplete="name" required />}</Field>
        <Button type="submit" busy={a.busy === "name"} disabled={name.trim() === account.name || !name.trim()}>
          {t("Save")}
        </Button>
      </form>

      <div className="divider" />
      <div className="row-between wrap">
        <div>
          <p className="label">{t("Email")}</p>
          <p>{account.email}</p>
          {account.pendingEmail && (
            <p className="hint">
              {t("Waiting for confirmation of {email}.", { email: account.pendingEmail })} <Link to="/verify">{t("Enter the code")}</Link>
            </p>
          )}
        </div>
        {!editingEmail && (
          <Button size="sm" onClick={() => setEditingEmail(true)}>
            {t("Change email")}
          </Button>
        )}
      </div>
      {editingEmail && (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            void a.run("email", async () => {
              try {
                const r = await api.post<{ pendingEmail: string }>("/api/account/email", { password, email: email.trim() });
                setAccount({ ...account, pendingEmail: r.pendingEmail });
                setEditingEmail(false);
                setPassword("");
                a.setNotice(t("We sent a code to {email}. Enter it to finish the change.", { email: r.pendingEmail }));
              } catch (err) {
                if (ApiError.is(err, "reauth_required")) throw new Error(t("Incorrect password."), { cause: err });
                throw err;
              }
            });
          }}
        >
          <Field label={t("New email")} hint={t("Your Hub account changes to this address too.")}>
            {(id, d) => <input id={id} className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="email" required aria-describedby={d} autoFocus />}
          </Field>
          <Field label={t("Current password")}>{(id) => <PasswordInput id={id} value={password} onChange={setPassword} autoComplete="current-password" required />}</Field>
          <div className="button-row">
            <Button onClick={() => setEditingEmail(false)}>{t("Cancel")}</Button>
            <Button type="submit" variant="primary" busy={a.busy === "email"}>
              {t("Send code")}
            </Button>
          </div>
        </form>
      )}
    </Section>
  );
}

function PasswordSection() {
  const a = useAction();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (next.length < 10) return a.setError(t("Use at least 10 characters."));
    if (next !== confirm) return a.setError(t("The passwords don't match."));
    void a.run("password", async () => {
      try {
        await api.post("/api/account/password", { password: current, newPassword: next });
      } catch (err) {
        if (ApiError.is(err, "reauth_required")) throw new Error(t("Your current password isn't right."), { cause: err });
        throw err;
      }
      setCurrent("");
      setNext("");
      setConfirm("");
      a.setNotice(t("Password changed. Other browsers were signed out of Postern+."));
    });
  };
  return (
    <Section title={t("Account password")} description={t("Used to sign in to Postern+ and the apps. It's not your encryption password.")}>
      {a.messages}
      <form className="stack narrow" onSubmit={submit} noValidate>
        <input type="text" autoComplete="username" hidden readOnly />
        <Field label={t("Current password")}>{(id) => <PasswordInput id={id} value={current} onChange={setCurrent} autoComplete="current-password" required />}</Field>
        <Field label={t("New password")} hint={t("At least 10 characters.")}>
          {(id, d) => <PasswordInput id={id} value={next} onChange={setNext} autoComplete="new-password" required describedBy={d} />}
        </Field>
        <Field label={t("Repeat new password")}>{(id) => <PasswordInput id={id} value={confirm} onChange={setConfirm} autoComplete="new-password" required />}</Field>
        <div>
          <Button type="submit" variant="primary" busy={a.busy === "password"} disabled={!current || !next}>
            {t("Change password")}
          </Button>
        </div>
      </form>
    </Section>
  );
}

function RecoveryCodes({ codes, email }: { codes: string[]; email: string }) {
  const text = codes.join("\n");
  return (
    <div className="stack">
      <Alert kind="warn">{t("Save these codes now. Each works once, if you lose your authenticator app. You won't see them again.")}</Alert>
      <ul className="recovery-codes mono">
        {codes.map((c) => (
          <li key={c}>{c}</li>
        ))}
      </ul>
      <div className="button-row">
        <CopyButton text={text} size="md" />
        <Button onClick={() => saveFile("postern-plus-recovery-codes.txt", `${t("Postern+ recovery codes for {email}", { email })}\n\n${text}\n`)}>
          <Download aria-hidden="true" />
          {t("Download")}
        </Button>
      </div>
    </div>
  );
}

function TwoFactorSection() {
  const { account } = useSignedIn();
  const { refresh } = useSession();
  const stepUp = useStepUp();
  const a = useAction();
  const [setup, setSetup] = useState<{ secret: string; uri: string; qr: string } | null>(null);
  const [code, setCode] = useState("");
  const [codes, setCodes] = useState<string[] | null>(null);
  const [disabling, setDisabling] = useState(false);
  const [disablePassword, setDisablePassword] = useState("");
  const [disableCode, setDisableCode] = useState("");
  const [disableError, setDisableError] = useState<string | null>(null);
  const secretId = useId();

  const begin = () =>
    a.run("setup", async () => {
      const r = await api.post<{ secret: string; uri: string; qrSvg?: string }>("/api/account/totp/setup");
      // Drawn here from the otpauth URI: no server-made markup goes into the page.
      const qr = await QRCode.toDataURL(r.uri, { margin: 1, width: 200, errorCorrectionLevel: "M" });
      setSetup({ secret: r.secret, uri: r.uri, qr });
      setCode("");
    });

  const enable = (e: FormEvent) => {
    e.preventDefault();
    void a.run("enable", async () => {
      const r = await api.post<{ recoveryCodes: string[] }>("/api/account/totp/enable", { code });
      setSetup(null);
      setCodes(r.recoveryCodes);
      await refresh();
      a.setNotice(t("Two-factor authentication is on."));
    });
  };

  return (
    <Section id="two-factor" title={t("Two-factor authentication")} description={t("Sign-in also asks for a code from an authenticator app, so a stolen password isn't enough.")} actions={account.totpEnabled ? <Badge tone="ok">{t("On")}</Badge> : <Badge>{t("Off")}</Badge>}>
      {a.messages}
      {codes && <RecoveryCodes codes={codes} email={account.email} />}
      {codes && (
        <Button size="sm" onClick={() => setCodes(null)}>
          {t("I saved the codes")}
        </Button>
      )}

      {!account.totpEnabled && !setup && !codes && (
        <div>
          <Button variant="primary" onClick={begin} busy={a.busy === "setup"}>
            {t("Set up two-factor authentication")}
          </Button>
        </div>
      )}

      {setup && (
        <div className="totp-setup">
          <img src={setup.qr} width={200} height={200} alt={t("QR code for your authenticator app")} className="qr" />
          <div className="stack">
            <ol className="steps-list">
              <li>{t("Open your authenticator app (for example 1Password, Google Authenticator or the iPhone's Passwords app) and scan the QR code.")}</li>
              <li>
                {t("Can't scan it? Enter this key instead:")}
                <span className="secret">
                  <code id={secretId} className="mono">
                    {setup.secret.replace(/(.{4})/g, "$1 ").trim()}
                  </code>
                  <CopyButton text={setup.secret} />
                </span>
              </li>
              <li>{t("Enter the 6-digit code the app shows.")}</li>
            </ol>
            <form className="inline-form" onSubmit={enable}>
              <Field label={t("Code")}>{(id) => <CodeInput id={id} value={code} onChange={setCode} />}</Field>
              <Button type="submit" variant="primary" busy={a.busy === "enable"} disabled={code.length !== 6}>
                {t("Turn on")}
              </Button>
              <Button onClick={() => setSetup(null)}>{t("Cancel")}</Button>
            </form>
          </div>
        </div>
      )}

      {account.totpEnabled && !codes && (
        <div className="stack">
          <p className="muted">{account.recoveryCodesLeft === 0 ? t("You have no recovery codes left. Get new ones.") : plural(account.recoveryCodesLeft, "{n} recovery code left.", "{n} recovery codes left.")}</p>
          <div className="button-row">
            <Button
              busy={a.busy === "codes"}
              onClick={() =>
                a.run("codes", async () => {
                  const r = await stepUp((cred) => api.post<{ recoveryCodes: string[] }>("/api/account/recovery-codes", cred));
                  setCodes(r.recoveryCodes);
                  await refresh();
                })
              }
            >
              {t("Get new recovery codes")}
            </Button>
            <Button variant="ghost" onClick={() => (setDisabling(true), setDisablePassword(""), setDisableCode(""), setDisableError(null))}>
              {t("Turn off")}
            </Button>
          </div>
        </div>
      )}

      <Dialog open={disabling} onClose={() => setDisabling(false)} title={t("Turn off two-factor authentication?")}>
        <form
          className="stack"
          onSubmit={async (e) => {
            e.preventDefault();
            setDisableError(null);
            try {
              await api.post("/api/account/totp/disable", { password: disablePassword, code: disableCode });
              setDisabling(false);
              await refresh();
              a.setNotice(t("Two-factor authentication is off."));
            } catch (err) {
              setDisableError(ApiError.is(err, "reauth_required") ? t("Incorrect password.") : errorText(err));
            }
          }}
        >
          <p>{t("Your account is then protected by your password alone. Your recovery codes stop working.")}</p>
          {disableError && <Alert kind="error">{disableError}</Alert>}
          <Field label={t("Password")}>{(id) => <PasswordInput id={id} value={disablePassword} onChange={setDisablePassword} autoComplete="current-password" required autoFocus />}</Field>
          <Field label={t("Code from your authenticator app")}>{(id) => <CodeInput id={id} value={disableCode} onChange={setDisableCode} />}</Field>
          <div className="dialog-actions">
            <Button onClick={() => setDisabling(false)}>{t("Cancel")}</Button>
            <Button type="submit" variant="danger" disabled={!disablePassword || disableCode.length !== 6}>
              {t("Turn off")}
            </Button>
          </div>
        </form>
      </Dialog>
    </Section>
  );
}

function PasskeysSection() {
  const { config } = useSignedIn();
  const { refresh } = useSession();
  const a = useAction();
  const list = useLoad(() => api.get<Passkey[]>("/api/account/passkeys"), []);
  const [name, setName] = useState(() => defaultPasskeyName());
  const [renaming, setRenaming] = useState<Passkey | null>(null);
  const [newName, setNewName] = useState("");
  const [removing, setRemoving] = useState<Passkey | null>(null);
  const supported = config.passkeys && passkeysSupported();

  const add = (e: FormEvent) => {
    e.preventDefault();
    void a.run("add", async () => {
      const begin = await api.post<{ token: string; options: unknown }>("/api/account/passkeys/register/begin");
      let credential;
      try {
        credential = await registerPasskey(begin.options);
      } catch (err) {
        if (passkeyCancelled(err)) return;
        throw new Error(passkeyErrorText(err), { cause: err });
      }
      await api.post<Passkey>("/api/account/passkeys/register/finish", { token: begin.token, name: name.trim() || defaultPasskeyName(), credential });
      a.setNotice(t("Passkey added. You can now sign in with it."));
      list.reload();
      void refresh();
    });
  };

  return (
    <Section title={t("Passkeys")} description={t("Sign in with your fingerprint, face or device PIN instead of your password. A passkey counts as two factors.")}>
      {a.messages}
      {list.loading && !list.data ? (
        <Loading />
      ) : list.error ? (
        <LoadError error={errorText(list.error)} retry={list.reload} />
      ) : list.data && list.data.length > 0 ? (
        <ul className="list">
          {list.data.map((p) => (
            <li key={p.id} className="list-row">
              <KeyRound aria-hidden="true" className="list-icon" />
              <div className="list-main">
                <span className="list-title">{p.name}</span>
                <span className="list-sub">
                  {t("Added {date}", { date: date(p.createdAt) })}
                  {p.lastUsedAt ? ` · ${t("Last used {date}", { date: date(p.lastUsedAt) })}` : ""}
                </span>
              </div>
              <Button size="sm" variant="ghost" onClick={() => (setRenaming(p), setNewName(p.name))} aria-label={t("Rename {name}", { name: p.name })}>
                {t("Rename")}
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setRemoving(p)} aria-label={t("Remove {name}", { name: p.name })}>
                {t("Remove")}
              </Button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">{t("No passkeys yet.")}</p>
      )}
      {supported ? (
        <form className="inline-form" onSubmit={add}>
          <Field label={t("Name for the new passkey")}>{(id) => <input id={id} className="input" value={name} onChange={(e) => setName(e.target.value)} maxLength={60} />}</Field>
          <Button type="submit" variant="primary" busy={a.busy === "add"}>
            {t("Add passkey")}
          </Button>
        </form>
      ) : (
        <p className="hint">{t("This browser can't create passkeys.")}</p>
      )}

      <Dialog open={!!renaming} onClose={() => setRenaming(null)} title={t("Rename passkey")}>
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            const p = renaming!;
            void a.run("rename", async () => {
              await api.patch(`/api/account/passkeys/${encodeURIComponent(p.id)}`, { name: newName.trim() });
              setRenaming(null);
              list.reload();
            });
          }}
        >
          <Field label={t("Name")}>{(id) => <input id={id} className="input" value={newName} onChange={(e) => setNewName(e.target.value)} maxLength={60} required autoFocus />}</Field>
          <div className="dialog-actions">
            <Button onClick={() => setRenaming(null)}>{t("Cancel")}</Button>
            <Button type="submit" variant="primary" busy={a.busy === "rename"}>
              {t("Save")}
            </Button>
          </div>
        </form>
      </Dialog>

      <Dialog open={!!removing} onClose={() => setRemoving(null)} title={t("Remove {name}?", { name: removing?.name ?? "" })}>
        <div className="stack">
          <p>{t("You can't sign in with this passkey anymore. Remove it from the device or password manager too.")}</p>
          <div className="dialog-actions">
            <Button onClick={() => setRemoving(null)}>{t("Cancel")}</Button>
            <Button
              variant="danger"
              busy={a.busy === "remove"}
              onClick={() => {
                const p = removing!;
                void a.run("remove", async () => {
                  await api.del(`/api/account/passkeys/${encodeURIComponent(p.id)}`);
                  setRemoving(null);
                  a.setNotice(t("Passkey removed."));
                  list.reload();
                  void refresh();
                });
              }}
            >
              {t("Remove")}
            </Button>
          </div>
        </div>
      </Dialog>
    </Section>
  );
}

function SessionsSection() {
  const stepUp = useStepUp();
  const a = useAction();
  const list = useLoad(() => api.get<PortalSession[]>("/api/account/sessions"), []);
  const [everywhere, setEverywhere] = useState(false);
  const [includeApps, setIncludeApps] = useState(true);
  const checkId = useId();
  return (
    <Section title={t("Where you're signed in")} description={t("Browsers signed in to Postern+. Signing out everywhere can also sign out every app and web app on your Hub.")}>
      {a.messages}
      {list.loading && !list.data ? (
        <Loading />
      ) : list.error ? (
        <LoadError error={errorText(list.error)} retry={list.reload} />
      ) : (
        <ul className="list">
          {(list.data ?? []).map((s) => (
            <li key={s.id} className="list-row">
              <Laptop aria-hidden="true" className="list-icon" />
              <div className="list-main">
                <span className="list-title">
                  {s.device || t("Unknown browser")} {s.current && <Badge tone="accent">{t("This browser")}</Badge>}
                </span>
                <span className="list-sub">
                  {s.ip} · {t("Last active {date}", { date: dateTime(s.lastSeenAt) })}
                </span>
              </div>
              {!s.current && (
                <Button
                  size="sm"
                  variant="ghost"
                  busy={a.busy === s.id}
                  onClick={() =>
                    a.run(s.id, async () => {
                      await api.del(`/api/account/sessions/${encodeURIComponent(s.id)}`);
                      list.reload();
                    })
                  }
                >
                  {t("Sign out")}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      <div>
        <Button onClick={() => setEverywhere(true)}>{t("Sign out everywhere else")}</Button>
      </div>
      <Dialog open={everywhere} onClose={() => setEverywhere(false)} title={t("Sign out everywhere else?")}>
        <div className="stack">
          {a.error && <Alert kind="error">{a.error}</Alert>}
          <p>{t("Every other browser is signed out of Postern+. This browser stays signed in.")}</p>
          <label className="check" htmlFor={checkId}>
            <input id={checkId} type="checkbox" className="checkbox" checked={includeApps} onChange={(e) => setIncludeApps(e.target.checked)} />
            <span>{t("Also sign out every app and the web app. They sign in again through the browser.")}</span>
          </label>
          <div className="dialog-actions">
            <Button onClick={() => setEverywhere(false)}>{t("Cancel")}</Button>
            <Button
              variant="danger"
              busy={a.busy === "everywhere"}
              onClick={() =>
                a.run("everywhere", async () => {
                  await stepUp((cred) => api.post("/api/account/signout-everywhere", { ...cred, includeApps }));
                  setEverywhere(false);
                  a.setNotice(includeApps ? t("Signed out everywhere else, including the apps.") : t("Signed out of every other browser."));
                  list.reload();
                })
              }
            >
              {t("Sign out")}
            </Button>
          </div>
        </div>
      </Dialog>
    </Section>
  );
}

function ActivitySection() {
  const log = useLoad(() => api.get<AuditEntry[]>("/api/account/audit"), []);
  const [all, setAll] = useState(false);
  const entries = log.data ?? [];
  return (
    <Section title={t("Recent security activity")} description={t("If something here wasn't you, change your password and sign out everywhere.")}>
      {log.loading && !log.data ? (
        <Loading />
      ) : log.error ? (
        <LoadError error={errorText(log.error)} retry={log.reload} />
      ) : (
        <>
          <AuditList entries={all ? entries : entries.slice(0, 10)} />
          {!all && entries.length > 10 && (
            <div>
              <Button size="sm" variant="ghost" onClick={() => setAll(true)}>
                {t("Show all")}
              </Button>
            </div>
          )}
        </>
      )}
    </Section>
  );
}
