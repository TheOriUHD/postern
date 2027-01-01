import { ApiError } from "@postern/core";
import type { Device, Passkey, SecurityEvent, TotpSetup } from "@postern/protocol";
import { Copy, Download, ExternalLink, Fingerprint, KeyRound, Laptop, Monitor, Plus, Smartphone, Trash2, Watch } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { isDemo, openExternal } from "../../app/client";
import { useDateFormat, useHubOffline, useSingleton } from "../../app/hooks";
import { useEngine, useMC } from "../../app/session";
import { ui } from "../../app/ui";
import { useConfirm } from "../../components/confirm";
import { Dialog, Spinner } from "../../components/ui";
import { copyWithToast } from "../../lib/clipboard";
import { withCompanionsBelow } from "../../lib/devices";
import { inSentence, N_, t } from "../../lib/i18n";
import { QrCode } from "../mailboxes/PairDevice";
import { EncryptionSection } from "./Encryption";
import { LanguageSection } from "./General";
import { PlusAccountSection, usePlusStatus } from "../plus/PlusAccount";
import { deviceName } from "../auth/AuthPages";
import { Empty, errorMessage, HubOffline, Loaded, Page, Row, savedToast, Section, useIsHubOfflineError, useLoad, useReloadWhenHubBack } from "./common";

export function AccountSettings() {
  const mc = useMC();
  const engine = useEngine();
  const user = useSingleton("user");
  const [name, setName] = useState(user?.name ?? "");
  const [email, setEmail] = useState(user?.email ?? "");
  const [cur, setCur] = useState("");
  // Changing the sign-in email needs the current password (the Hub asks again after 10 minutes).
  const [emailPw, setEmailPw] = useState("");
  const [next, setNext] = useState("");
  const [del, setDel] = useState(false);
  const [delPw, setDelPw] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const hubOffline = useHubOffline();
  // A Postern+ Hub: the plan, and deleting the account goes through Postern+ (it ends the plan too).
  const plus = usePlusStatus();

  useEffect(() => {
    setName(user?.name ?? "");
    setEmail(user?.email ?? "");
  }, [user?.name, user?.email]);

  const emailChanged = email.trim() !== (user?.email ?? "");
  const profileChanged = name.trim() !== (user?.name ?? "") || emailChanged;
  const saveProfile = async () => {
    if (!profileChanged || !name.trim() || !email.trim() || busy) return;
    setBusy("profile");
    try {
      const u = await mc.api.account.update({ name: name.trim(), email: email.trim(), ...(emailChanged && emailPw ? { currentPassword: emailPw } : {}) });
      mc.store.setSingleton("user", u);
      setEmailPw("");
      savedToast(t("Profile saved"));
    } catch (e) {
      toast.error(t("Your profile wasn't saved. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(null);
    }
  };

  const canChangePassword = !!cur && next.length >= 10;
  const changePassword = async () => {
    if (!canChangePassword || busy) return;
    setBusy("pw");
    try {
      await mc.api.account.changePassword({ currentPassword: cur, newPassword: next });
      setCur("");
      setNext("");
      toast(t("Password changed. Your other devices were signed out."));
    } catch (e) {
      toast.error(t("Your password wasn't changed. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(null);
    }
  };

  const exportData = async () => {
    setBusy("export");
    try {
      const blob = await mc.api.account.export();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `postern-export-${new Date().toISOString().slice(0, 10)}.json`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      toast(t("Your settings were downloaded."));
    } catch (e) {
      toast.error(t("The export didn't work. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(null);
    }
  };

  const deleteAccount = async () => {
    if (!delPw || busy) return;
    setBusy("delete");
    try {
      await mc.api.account.delete(delPw);
      await mc.wipe();
      location.assign(engine ? "/" : "/login");
    } catch (e) {
      toast.error(t("Your account wasn't deleted. {reason}", { reason: errorMessage(e) }));
      setBusy(null);
    }
  };

  const signOutRow = (
    <Row label={t("Sign out")} description={engine ? t("Signs this computer out and removes the mail saved on it.") : t("Signs out this browser and removes the mail saved in it.")}>
      <button type="button" className="btn btn-sm" onClick={() => ui.set({ signOutOpen: true })}>
        {t("Sign out…")}
      </button>
    </Row>
  );
  const description = t("Your account: one sign-in for all your mailboxes, on every device.");

  if (hubOffline)
    return (
      <Page title={t("Account")} description={description}>
        <Section>
          <HubOffline what={t("Your profile, password and account data are kept on your Hub")} />
        </Section>
        <LanguageSection />
        <Section>{signOutRow}</Section>
      </Page>
    );

  return (
    <Page title={t("Account")} description={description}>
      {plus && <PlusAccountSection status={plus} />}
      <Section title={t("Profile")}>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void saveProfile();
          }}
        >
          <Row label={t("Name")} htmlFor="acc-name">
            <input id="acc-name" className="input input-sm" value={name} onChange={(e) => setName(e.target.value)} autoComplete="name" />
          </Row>
          <Row label={t("Sign-in email")} htmlFor="acc-email">
            <input id="acc-email" className="input input-sm" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="email" />
          </Row>
          {emailChanged && (
            <Row label={t("Current password")} description={t("Needed to change the sign-in email.")} htmlFor="acc-email-pw">
              <input id="acc-email-pw" className="input input-sm" type="password" value={emailPw} onChange={(e) => setEmailPw(e.target.value)} autoComplete="current-password" />
            </Row>
          )}
          <div className="set-row set-row-end">
            <button type="submit" className="btn btn-sm btn-primary" disabled={busy === "profile" || !profileChanged || !name.trim() || !email.trim()}>
              {busy === "profile" ? <Spinner size={12} /> : null} {t("Save")}
            </button>
          </div>
        </form>
      </Section>
      <LanguageSection />
      {user?.zeroAccess ? (
        <Section title={t("Password")}>
          <Row label={t("Your password is also your encryption password")} description={t("Change it under Security → Encryption password, so your data stays unlocked with it.")} />
        </Section>
      ) : (
        <Section title={t("Password")} description={t("Changing it signs out your other devices.")}>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void changePassword();
            }}
          >
            <Row label={t("Current password")} htmlFor="pw-cur">
              <input id="pw-cur" className="input input-sm" type="password" value={cur} onChange={(e) => setCur(e.target.value)} autoComplete="current-password" />
            </Row>
            <Row label={t("New password")} htmlFor="pw-new" description={t("At least 10 characters.")}>
              <input id="pw-new" className="input input-sm" type="password" value={next} onChange={(e) => setNext(e.target.value)} autoComplete="new-password" />
            </Row>
            <div className="set-row set-row-end">
              <button type="submit" className="btn btn-sm btn-primary" disabled={!canChangePassword || busy === "pw"}>
                {busy === "pw" ? <Spinner size={12} /> : null} {t("Change password")}
              </button>
            </div>
          </form>
        </Section>
      )}
      <Section title={t("Your data")}>
        <Row label={t("Export settings")} description={t("A file with your mailboxes (without passwords), identities, rules, templates and settings.")}>
          <button type="button" className="btn btn-sm" onClick={() => void exportData()} disabled={busy === "export"}>
            {busy === "export" ? <Spinner size={12} /> : <Download />} {t("Download")}
          </button>
        </Row>
        {signOutRow}
      </Section>
      {!plus && (
        <Section title={t("Delete account")} danger>
          <Row label={t("Delete your account and everything in it")} description={t("Removes your account, mailbox sign-ins and settings from your Hub and signs out every device. Nothing is deleted at your mail providers.")}>
            <button type="button" className="btn btn-sm btn-danger" onClick={() => setDel(true)}>
              {t("Delete account…")}
            </button>
          </Row>
        </Section>
      )}
      <Dialog
        open={del}
        onOpenChange={(o) => {
          if (busy === "delete") return;
          setDel(o);
          if (!o) setDelPw("");
        }}
        outsideClose={false}
        onSubmit={() => void deleteAccount()}
        title={t("Delete your account?")}
        description={t("This can't be undone. Enter your password to confirm.")}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setDel(false)} disabled={busy === "delete"}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-danger" disabled={!delPw || busy === "delete"}>
              {busy === "delete" ? <Spinner size={12} /> : null} {t("Delete account")}
            </button>
          </>
        }
      >
        <div className="field">
          <label htmlFor="del-pw">{t("Password")}</label>
          <input id="del-pw" className="input" type="password" value={delPw} onChange={(e) => setDelPw(e.target.value)} autoComplete="current-password" autoFocus />
        </div>
      </Dialog>
    </Page>
  );
}

const EVENT_LABEL: Record<SecurityEvent["kind"], string> = {
  login: N_("Signed in"),
  login_failed: N_("Failed sign-in attempt"),
  logout: N_("Signed out"),
  device_paired: N_("Device connected"),
  device_revoked: N_("Device signed out"),
  password_changed: N_("Password changed"),
  totp_enabled: N_("Two-step verification turned on"),
  totp_disabled: N_("Two-step verification turned off"),
  passkey_added: N_("Passkey added"),
  passkey_removed: N_("Passkey removed"),
  mailbox_added: N_("Mailbox added"),
  mailbox_removed: N_("Mailbox removed"),
  export: N_("Settings exported"),
  vault_access: N_("Mailbox sign-ins sent to one of your devices"),
  encryption_enabled: N_("Encryption password turned on"),
  encryption_disabled: N_("Encryption password turned off"),
  password_recovered: N_("New password set with the recovery key"),
  recovery_failed: N_("Failed attempt with a recovery key"),
};

export function SecuritySettings() {
  const mc = useMC();
  const engine = useEngine();
  const user = useSingleton("user");
  const hub = useSingleton("hub");
  const fmt = useDateFormat();
  const [totp, setTotp] = useState<TotpSetup | null>(null);
  const [code, setCode] = useState("");
  const [recovery, setRecovery] = useState<string[] | null>(null);
  const [disableOpen, setDisableOpen] = useState(false);
  const [pw, setPw] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const hubOffline = useHubOffline();
  const isOfflineErr = useIsHubOfflineError();
  const [confirm, confirmDialog] = useConfirm();
  // A new passkey and two-step verification need the password when the sign-in is not recent.
  const [proof, setProof] = useState<{ run: (password: string) => Promise<void>; pw: string; error: string | null } | null>(null);
  /** True when the Hub asked for the password: the dialog is open and repeats the action with it. */
  const askPassword = (e: unknown, run: (password: string) => Promise<void>, tried?: string) => {
    if (!ApiError.is(e, "reauth_required") || (e.details as { password?: unknown } | undefined)?.password !== true) return false;
    setProof({ run, pw: "", error: tried ? t("That password isn't right.") : null });
    return true;
  };

  // Passkeys are tied to the Hub's own web address, so apps that aren't served from it manage them there.
  const passkeys = useLoad<Passkey[]>(() => (engine ? Promise.resolve([]) : mc.api.account.passkeys().then((r) => r.passkeys)), [mc, !!engine]);
  const events = useLoad<SecurityEvent[]>(() => mc.api.account.securityEvents(50).then((r) => r.events), [mc]);
  const reloadAll = () => {
    passkeys.reload();
    events.reload();
  };
  useReloadWhenHubBack(reloadAll);

  const addPasskey = async (password?: string) => {
    setBusy("passkey");
    try {
      const begin = await mc.api.account.passkeyRegisterBegin(password);
      setProof(null);
      const { startRegistration } = await import("@simplewebauthn/browser");
      const credential = await startRegistration({ optionsJSON: begin.options.publicKey as never });
      const pk = await mc.api.account.passkeyRegisterFinish({ flowId: begin.flowId, credential, name: deviceName() });
      passkeys.setData((p) => [...p, pk]);
      toast(t("Passkey added"));
    } catch (e) {
      if (askPassword(e, addPasskey, password)) return;
      // Closing the system dialog is not an error.
      const name = (e as { name?: string }).name;
      if (name !== "NotAllowedError" && name !== "AbortError") toast.error(t("The passkey wasn't added. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(null);
    }
  };

  const startTotp = async (password?: string) => {
    setBusy("totp-start");
    try {
      setCode("");
      setTotp(await mc.api.account.totpSetup(password));
      setProof(null);
    } catch (e) {
      if (askPassword(e, startTotp, password)) return;
      toast.error(t("Couldn't start the setup. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(null);
    }
  };

  const codeReady = code.replace(/\s/g, "").length === 6;
  const enableTotp = async () => {
    if (!codeReady || busy) return;
    setBusy("totp");
    try {
      const r = await mc.api.account.totpEnable(code.replace(/\s/g, ""));
      setRecovery(r.recoveryCodes);
      setTotp(null);
      setCode("");
      if (user) mc.store.setSingleton("user", { ...user, totpEnabled: true });
    } catch (e) {
      toast.error(t("That code didn't work. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(null);
    }
  };

  const disableTotp = async () => {
    if (!pw || busy) return;
    setBusy("totp-off");
    try {
      await mc.api.account.totpDisable(pw);
      if (user) mc.store.setSingleton("user", { ...user, totpEnabled: false });
      setDisableOpen(false);
      setPw("");
      toast(t("Two-step verification is off."));
    } catch (e) {
      toast.error(t("Two-step verification is still on. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(null);
    }
  };

  const passkeysAvailable = hub?.auth.passkeys && typeof window.PublicKeyCredential !== "undefined";
  const description = t("Protect your account. It holds the sign-ins for all your mailboxes.");

  if (hubOffline || isOfflineErr(events.error))
    return (
      <Page title={t("Security")} description={description}>
        <Section>
          <HubOffline what={t("Two-step verification, passkeys and the security log are kept on your Hub")} onRetry={reloadAll} />
        </Section>
      </Page>
    );

  return (
    <Page title={t("Security")} description={description}>
      {!engine && <EncryptionSection onChange={events.reload} />}
      <Section title={t("Two-step verification")}>
        <Row label={user?.totpEnabled ? t("On, with an authenticator app") : t("Off")} description={user?.totpEnabled ? t("You enter a code from your app when you sign in with a password.") : t("Adds a code from an authenticator app when you sign in with a password.")}>
          {user?.totpEnabled ? (
            <button type="button" className="btn btn-sm" onClick={() => setDisableOpen(true)}>
              {t("Turn off…")}
            </button>
          ) : (
            <button type="button" className="btn btn-sm btn-primary" onClick={() => void startTotp()} disabled={busy === "totp-start"}>
              {busy === "totp-start" ? <Spinner size={12} /> : <KeyRound />} {t("Set up")}
            </button>
          )}
        </Row>
      </Section>
      {engine ? (
        <Section title={t("Passkeys")} description={t("Passkeys are tied to your Hub's web address, so they are managed in the web app.")}>
          <Row label={t("Manage passkeys in the web app at {hub}", { hub: engine.hubHost })}>
            <button type="button" className="btn btn-sm" onClick={() => openExternal(`${engine.hubUrl.replace(/\/+$/, "")}/settings/security`)}>
              <ExternalLink /> {t("Open web app")}
            </button>
          </Row>
        </Section>
      ) : (
        <Section title={t("Passkeys")} description={passkeysAvailable ? t("Sign in with Face ID, Touch ID, Windows Hello or a security key.") : t("Passkeys only work when your Hub is opened over a secure (https) address.")}>
          <Loaded load={passkeys} what={t("your passkeys")}>
            {(list) =>
              list.length === 0 ? (
                <Empty>{t("No passkeys yet.")}</Empty>
              ) : (
                list.map((p) => (
                  <Row
                    key={p.id}
                    label={
                      <span className="inline-controls">
                        <Fingerprint size={15} /> {p.name}
                      </span>
                    }
                    description={t("Added {when}", { when: inSentence(fmt.list(p.createdAt)) }) + (p.lastUsedAt ? ` · ${t("last used {when}", { when: inSentence(fmt.list(p.lastUsedAt)) })}` : "")}
                  >
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={() =>
                        confirm({
                          title: t("Remove the passkey “{name}”?", { name: p.name }),
                          description: t("You won't be able to sign in with it any more. You can add it again later."),
                          confirmLabel: t("Remove passkey"),
                          done: t("Passkey removed"),
                          run: async () => {
                            await mc.api.account.deletePasskey(p.id);
                            passkeys.setData((x) => x.filter((k) => k.id !== p.id));
                          },
                        })
                      }
                    >
                      <Trash2 /> {t("Remove")}
                    </button>
                  </Row>
                ))
              )
            }
          </Loaded>
          {passkeysAvailable && (
            <div className="set-row set-row-end">
              <button type="button" className="btn btn-sm" onClick={() => void addPasskey()} disabled={busy === "passkey"}>
                {busy === "passkey" ? <Spinner size={12} /> : <Plus />} {t("Add a passkey")}
              </button>
            </div>
          )}
        </Section>
      )}
      <Section title={t("Recent security activity")}>
        <Loaded load={events} what={t("the security activity")}>
          {(list) =>
            list.length === 0 ? (
              <Empty>{t("Nothing has happened yet.")}</Empty>
            ) : (
              <ul className="sec-log">
                {list.map((e) => (
                  <li key={e.id} className={e.kind === "login_failed" ? "is-warn" : undefined}>
                    <span className="sec-kind">{t(EVENT_LABEL[e.kind] ?? "Account activity")}</span>
                    <span className="sec-meta">{[e.deviceName, e.ip, e.detail].filter(Boolean).join(" · ")}</span>
                    <time className="sec-time tabular">{fmt.full(e.at)}</time>
                  </li>
                ))}
              </ul>
            )
          }
        </Loaded>
      </Section>

      <Dialog
        open={!!totp}
        onOpenChange={(o) => !o && setTotp(null)}
        outsideClose={false}
        onSubmit={() => void enableTotp()}
        title={t("Set up two-step verification")}
        description={t("Scan this with an authenticator app (1Password, Authy, Google Authenticator…), then enter the 6-digit code it shows.")}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setTotp(null)}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={!codeReady || busy === "totp"}>
              {busy === "totp" ? <Spinner size={12} /> : null} {t("Turn on")}
            </button>
          </>
        }
      >
        {totp && (
          <div className="totp-setup">
            <QrCode value={totp.otpauthUrl} size={180} />
            <div className="stack">
              <div className="label">{t("Or enter this key")}</div>
              <code className="mono totp-secret">{totp.secret.replace(/(.{4})/g, "$1 ").trim()}</code>
              <div className="field">
                <label htmlFor="totp-code">{t("Code from the app")}</label>
                <input id="totp-code" className="input input-mono otp-input" inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} maxLength={7} autoFocus />
              </div>
            </div>
          </div>
        )}
      </Dialog>

      {/* Shown once: only "I saved them" closes it — not Esc, not a click outside. */}
      <Dialog
        open={!!recovery}
        onOpenChange={() => undefined}
        locked
        title={t("Save your recovery codes")}
        description={t("Each code works once if you lose your phone. Keep them somewhere safe: they are not shown again.")}
        footer={
          <>
            <button type="button" className="btn" onClick={() => void copyWithToast((recovery ?? []).join("\n"), t("Recovery codes copied"))}>
              <Copy /> {t("Copy")}
            </button>
            <button type="button" className="btn btn-primary" onClick={() => setRecovery(null)}>
              {t("I saved them")}
            </button>
          </>
        }
      >
        <ol className="recovery-codes mono">{recovery?.map((c) => <li key={c}>{c}</li>)}</ol>
      </Dialog>

      <Dialog
        open={disableOpen}
        onOpenChange={(o) => {
          setDisableOpen(o);
          if (!o) setPw("");
        }}
        outsideClose={false}
        onSubmit={() => void disableTotp()}
        title={t("Turn off two-step verification?")}
        description={t("Your password alone will be enough to sign in. Enter it to confirm.")}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setDisableOpen(false)}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-danger" disabled={!pw || busy === "totp-off"}>
              {busy === "totp-off" ? <Spinner size={12} /> : null} {t("Turn off")}
            </button>
          </>
        }
      >
        <div className="field">
          <label htmlFor="totp-off-pw">{t("Password")}</label>
          <input id="totp-off-pw" className="input" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="current-password" autoFocus />
        </div>
      </Dialog>
      <Dialog
        open={!!proof}
        onOpenChange={(o) => !o && setProof(null)}
        outsideClose={false}
        onSubmit={() => {
          if (proof?.pw && !busy) void proof.run(proof.pw);
        }}
        title={t("Confirm it's you")}
        description={t("Enter your password to continue.")}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setProof(null)}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={!proof?.pw || !!busy}>
              {busy ? <Spinner size={12} /> : null} {t("Continue")}
            </button>
          </>
        }
      >
        <div className="field">
          <label htmlFor="proof-pw">{t("Password")}</label>
          <input
            id="proof-pw"
            className="input"
            type="password"
            value={proof?.pw ?? ""}
            onChange={(e) => setProof((p) => p && { ...p, pw: e.target.value, error: null })}
            aria-invalid={!!proof?.error}
            aria-describedby={proof?.error ? "proof-error" : undefined}
            autoComplete="current-password"
            autoFocus
          />
          {proof?.error && (
            <span id="proof-error" className="error-text" role="alert">
              {proof.error}
            </span>
          )}
        </div>
      </Dialog>
      {confirmDialog}
    </Page>
  );
}

/** "with Pat's iPhone" for a watch whose phone is in the list. */
function companionOf(d: Device, all: Device[]): string | null {
  const parent = d.parentId ? all.find((p) => p.id === d.parentId) : undefined;
  return parent ? t("with {name}", { name: parent.name }) : null;
}

function DeviceIcon({ d }: { d: Device }) {
  if (d.client === "ios" || d.client === "android") return <Smartphone />;
  if (d.client === "watchos") return <Watch />;
  if (d.client === "desktop") return <Laptop />;
  return <Monitor />;
}

export function DeviceSettings() {
  const mc = useMC();
  const me = useSingleton("device");
  const fmt = useDateFormat();
  const hubOffline = useHubOffline();
  const isOfflineErr = useIsHubOfflineError();
  const devices = useLoad<Device[]>(() => mc.api.devices.list().then((r) => r.devices), [mc]);
  useReloadWhenHubBack(devices.reload);
  const [confirm, confirmDialog] = useConfirm();
  const [renaming, setRenaming] = useState<Device | null>(null);
  const [newName, setNewName] = useState("");
  const [busy, setBusy] = useState(false);

  const rename = async () => {
    const d = renaming;
    const name = newName.trim();
    if (!d || !name || busy) return;
    if (name === d.name) {
      setRenaming(null);
      return;
    }
    setBusy(true);
    try {
      const nd = await mc.api.devices.rename(d.id, name);
      devices.setData((list) => list.map((x) => (x.id === d.id ? { ...nd, current: x.current } : x)));
      setRenaming(null);
      toast(t("Renamed to {name}", { name }));
    } catch (e) {
      toast.error(t("The name wasn't changed. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };

  const details = (d: Device & { current: boolean }, all: Device[]) =>
    [
      // Sessions created without an app report no platform.
      d.platform && d.platform.toLowerCase() !== "unknown" ? d.platform : null,
      // A watch is connected through (and signed out with) its phone.
      companionOf(d, all),
      d.current ? t("active now") : t("last seen {when}", { when: inSentence(fmt.list(d.lastSeenAt)) }),
      d.lastIp || null,
      d.pushEnabled ? t("notifications on") : null,
    ]
      .filter(Boolean)
      .join(" · ");

  return (
    <Page
      title={t("Devices")}
      description={t("Everywhere you're signed in. Signing a device out ends its session and removes the mail saved on it the next time it connects.")}
      actions={
        <button type="button" className="btn btn-sm btn-primary" onClick={() => ui.set({ pairOpen: true })} disabled={hubOffline} title={hubOffline ? t("Connecting a device needs your Hub, which can't be reached right now") : undefined}>
          <Plus /> {t("Connect a device")}
        </button>
      }
    >
      <Section>
        {hubOffline || isOfflineErr(devices.error) ? (
          <HubOffline what={t("The list of your devices is kept on your Hub")} onRetry={devices.reload} />
        ) : (
          <Loaded load={devices} what={t("your devices")}>
            {(list) =>
              list.length === 0 ? (
                <Empty>{t("No devices are signed in.")}</Empty>
              ) : (
                withCompanionsBelow(
                  list.map((d) => ({ ...d, current: d.id === me?.id })).sort((a, b) => Number(b.current) - Number(a.current) || b.lastSeenAt.localeCompare(a.lastSeenAt)),
                ).map((d) => (
                    <Row
                      key={d.id}
                      label={
                        <span className="inline-controls">
                          <DeviceIcon d={d} /> {d.name} {d.current && <span className="chip chip-accent">{t("This device")}</span>}
                        </span>
                      }
                      description={details(d, list)}
                    >
                      <div className="inline-controls">
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          onClick={() => {
                            setNewName(d.name);
                            setRenaming(d);
                          }}
                        >
                          {t("Rename")}
                        </button>
                        {!d.current && (
                          <button
                            type="button"
                            className="btn btn-sm"
                            onClick={() =>
                              confirm({
                                title: t("Sign out {name}?", { name: d.name }),
                                description: list.some((c) => c.parentId === d.id)
                                  ? t("Its session ends now, and the mail saved on it is removed the next time it connects. The watch connected through it is signed out too.")
                                  : t("Its session ends now, and the mail saved on it is removed the next time it connects."),
                                confirmLabel: t("Sign out device"),
                                done: t("{name} was signed out", { name: d.name }),
                                run: async () => {
                                  await mc.api.devices.revoke(d.id);
                                  devices.setData((x) => x.filter((k) => k.id !== d.id && k.parentId !== d.id));
                                },
                              })
                            }
                          >
                            {t("Sign out…")}
                          </button>
                        )}
                      </div>
                    </Row>
                  ))
              )
            }
          </Loaded>
        )}
      </Section>
      <Dialog
        open={!!renaming}
        onOpenChange={(o) => !o && setRenaming(null)}
        outsideClose={false}
        onSubmit={() => void rename()}
        title={t("Rename device")}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setRenaming(null)}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={!newName.trim() || busy}>
              {busy ? <Spinner size={12} /> : null} {t("Save")}
            </button>
          </>
        }
      >
        <div className="field">
          <label htmlFor="dev-name">{t("Name")}</label>
          <input id="dev-name" className="input" value={newName} onChange={(e) => setNewName(e.target.value)} autoFocus maxLength={80} />
        </div>
      </Dialog>
      {confirmDialog}
      {isDemo && <p className="hint">{t("In the demo, devices are simulated.")}</p>}
    </Page>
  );
}
