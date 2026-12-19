import { formatBytes } from "@postern/core";
import type { AdminStatus, AdminUser, Invite, ProviderApps, Role, SyncHealth } from "@postern/protocol";
import { Copy, Plus, TriangleAlert, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { useDateFormat, useHubOffline, useSingleton } from "../../app/hooks";
import { useMC } from "../../app/session";
import { useConfirm } from "../../components/confirm";
import { cx, Dialog, Segmented, Spinner } from "../../components/ui";
import { copyWithToast } from "../../lib/clipboard";
import { formatCount, inSentence, plural, t } from "../../lib/i18n";
import { Empty, errorMessage, HubOffline, Loaded, Page, Row, savedToast, Section, useIsHubOfflineError, useLoad, useReloadWhenHubBack } from "./common";
import { formatLag, mailboxStatusText } from "./mailboxStatus";
import { UpdatesSection } from "./Updates";

function uptime(s: number): string {
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  return d ? `${plural(d, "{n} day", "{n} days")}, ${plural(h, "{n} hour", "{n} hours")}` : plural(h, "{n} hour", "{n} hours");
}

export function AdminSettings() {
  const mc = useMC();
  const hub = useSingleton("hub");
  const me = useSingleton("user");
  const fmt = useDateFormat();
  const isAdmin = me?.role === "admin";
  const [hubName, setHubName] = useState(hub?.name ?? "");
  const [inviteOpen, setInviteOpen] = useState(false);
  const [inviteEmail, setInviteEmail] = useState("");
  const [inviteRole, setInviteRole] = useState<Role>("member");
  const [newInvite, setNewInvite] = useState<Invite | null>(null);
  const [gId, setGId] = useState("");
  const [gSecret, setGSecret] = useState("");
  const [msId, setMsId] = useState("");
  const [msTenant, setMsTenant] = useState("common");
  const [tempPw, setTempPw] = useState<{ user: AdminUser; pw: string } | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const hubOffline = useHubOffline();
  const isOfflineErr = useIsHubOfflineError();
  const [confirm, confirmDialog] = useConfirm();

  const never = <T,>() => new Promise<T>(() => undefined);
  const status = useLoad<AdminStatus>(() => (isAdmin ? mc.api.admin.status() : never()), [mc, isAdmin]);
  const users = useLoad<AdminUser[]>(() => (isAdmin ? mc.api.admin.users().then((r) => r.users) : never()), [mc, isAdmin]);
  const invites = useLoad<Invite[]>(() => (isAdmin ? mc.api.admin.invites().then((r) => r.invites) : never()), [mc, isAdmin]);
  const providers = useLoad<ProviderApps>(() => (isAdmin ? mc.api.admin.providers() : never()), [mc, isAdmin]);
  const health = useLoad<SyncHealth[]>(() => (isAdmin ? mc.api.admin.syncHealth().then((r) => r.mailboxes) : never()), [mc, isAdmin]);
  const reloadAll = () => {
    status.reload();
    users.reload();
    invites.reload();
    providers.reload();
    health.reload();
  };
  useReloadWhenHubBack(reloadAll);

  useEffect(() => setHubName(hub?.name ?? ""), [hub?.name]);
  const p = providers.data;
  useEffect(() => {
    if (!p) return;
    setGId(p.google.clientId);
    setMsId(p.microsoft.clientId);
    setMsTenant(p.microsoft.tenant || "common");
  }, [p]);

  if (!isAdmin)
    return (
      <Page title={t("Admin")}>
        <Section>
          <Empty>{t("Only admins of your Hub can see this page.")}</Empty>
        </Section>
      </Page>
    );

  // The Hub is away: every request fails the same way — one calm state instead of five errors.
  if (hubOffline || [status, users, invites, providers, health].some((l) => isOfflineErr(l.error)))
    return (
      <Page title={t("Admin")} description={t("Settings for everyone on your Hub. Only admins see this.")}>
        <Section>
          <HubOffline what={t("These settings, the people and the invites are managed on your Hub")} onRetry={reloadAll} />
        </Section>
      </Page>
    );

  const saveHub = async (patch: { hubName?: string; registration?: "invite" | "closed" }) => {
    setBusy("hub");
    try {
      const h = await mc.api.admin.updateSettings(patch);
      mc.store.setSingleton("hub", h);
      savedToast();
    } catch (e) {
      toast.error(t("That wasn't saved. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(null);
    }
  };

  const createInvite = async () => {
    if (busy) return;
    setBusy("invite");
    try {
      const inv = await mc.api.admin.createInvite({ email: inviteEmail.trim() || undefined, role: inviteRole });
      setNewInvite(inv);
      invites.setData((list) => [...list, inv]);
    } catch (e) {
      toast.error(t("The invite wasn't created. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(null);
    }
  };

  const closeInvite = () => {
    setInviteOpen(false);
    // Start clean next time: no leftover address, role or link.
    setNewInvite(null);
    setInviteEmail("");
    setInviteRole("member");
  };

  const openInvites = (invites.data ?? []).filter((i) => !i.usedAt);

  return (
    <Page title={t("Admin")} description={t("Settings for everyone on your Hub. Only admins see this.")}>
      <Section title={t("Status")}>
        <Loaded load={status} what={t("the status of your Hub")}>
          {(st) => (
            <>
              {st.warnings.map((w) => (
                <div key={w} className="banner banner-warn admin-warn">
                  <TriangleAlert />
                  <div className="banner-body">{w}</div>
                </div>
              ))}
              <dl className="stats">
                <div>
                  <dt>{t("Version")}</dt>
                  <dd className="mono">{st.version}</dd>
                </div>
                <div>
                  <dt>{t("Running for")}</dt>
                  <dd className="tabular">{uptime(st.uptimeSeconds)}</dd>
                </div>
                <div>
                  <dt>{t("People")}</dt>
                  <dd className="tabular">{formatCount(st.users)}</dd>
                </div>
                <div>
                  <dt>{t("Database")}</dt>
                  <dd className="tabular">{formatBytes(st.dbSizeBytes)}</dd>
                </div>
                <div>
                  <dt>{t("Mail storage")}</dt>
                  <dd className="tabular">{formatBytes(st.blobSizeBytes)}</dd>
                </div>
                <div>
                  <dt>{t("Free disk space")}</dt>
                  <dd className="tabular">{formatBytes(st.freeDiskBytes)}</dd>
                </div>
                <div>
                  <dt>{t("Web address")}</dt>
                  <dd className="mono">{st.publicUrl ?? t("Not set")}</dd>
                </div>
                <div>
                  <dt>{t("Secure connection (https)")}</dt>
                  <dd>{st.tls ? t("Yes") : t("No")}</dd>
                </div>
                <div>
                  <dt>{t("Phone notifications")}</dt>
                  <dd>{st.relay.configured ? (st.relay.ok ? t("Working") : t("Can't be reached")) : t("Not set up")}</dd>
                </div>
                <div>
                  <dt>{t("Last backup")}</dt>
                  <dd>{st.lastBackupAt ? fmt.list(st.lastBackupAt) : t("Never")}</dd>
                </div>
              </dl>
            </>
          )}
        </Loaded>
      </Section>

      <Section title={t("Your Hub")}>
        <Row label={t("Name")} htmlFor="hub-name" description={t("Shown on the sign-in page and in notifications.")}>
          <form
            className="inline-controls"
            onSubmit={(e) => {
              e.preventDefault();
              if (hubName.trim() && hubName.trim() !== hub?.name) void saveHub({ hubName: hubName.trim() });
            }}
          >
            <input id="hub-name" className="input input-sm" value={hubName} onChange={(e) => setHubName(e.target.value)} />
            <button type="submit" className="btn btn-sm" disabled={!hubName.trim() || hubName.trim() === hub?.name || busy === "hub"}>
              {t("Save")}
            </button>
          </form>
        </Row>
        <Row label={t("New accounts")} description={t("By invite: admins add people with a link. Closed: nobody can join.")}>
          <Segmented label={t("New accounts")} value={hub?.auth.registration ?? "invite"} onChange={(v) => void saveHub({ registration: v })} options={[{ value: "invite", label: t("By invite") }, { value: "closed", label: t("Closed") }]} />
        </Row>
      </Section>

      <UpdatesSection />

      <Section title={t("People")}>
        <Loaded load={users} what={t("the people on your Hub")}>
          {(list) => (
            <>
              {list.map((u) => (
                <Row
                  key={u.id}
                  label={
                    <span className="inline-controls">
                      {u.name} {u.role === "admin" && <span className="chip">{t("Admin")}</span>} {u.disabled && <span className="chip">{t("Disabled")}</span>}
                    </span>
                  }
                  description={[u.email, plural(u.mailboxCount, "{n} mailbox", "{n} mailboxes"), u.totpEnabled ? t("two-step verification on") : null, u.lastSeenAt ? t("last seen {when}", { when: inSentence(fmt.list(u.lastSeenAt)) }) : null].filter(Boolean).join(" · ")}
                >
                  {u.id !== me?.id && (
                    <div className="inline-controls">
                      <button
                        type="button"
                        className="btn btn-sm btn-ghost"
                        onClick={() =>
                          confirm(
                            u.zeroAccess
                              ? {
                                  title: t("Start over for {name}?", { name: u.name }),
                                  description: t(
                                    "{name} has an encryption password, which you can't reset. They can set a new one with their recovery key on the sign-in page. Only if they lost that too: starting over turns the encryption password off, and their mailbox sign-ins and the mail saved on this Hub can't be read any more. Their mail stays with their mail providers; they sign in to their mailboxes again.",
                                    { name: u.name },
                                  ),
                                  confirmLabel: t("Start over"),
                                  run: async () => {
                                    const r = await mc.api.admin.resetPassword(u.id, { startOver: true });
                                    setTempPw({ user: u, pw: r.temporaryPassword });
                                  },
                                }
                              : {
                                  title: t("Reset the password of {name}?", { name: u.name }),
                                  description: t("Their current password stops working right away. You get a temporary password to pass on to them."),
                                  confirmLabel: t("Reset password"),
                                  run: async () => {
                                    const r = await mc.api.admin.resetPassword(u.id);
                                    setTempPw({ user: u, pw: r.temporaryPassword });
                                  },
                                },
                          )
                        }
                      >
                        {t("Reset password…")}
                      </button>
                      {u.disabled ? (
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          disabled={busy === `user-${u.id}`}
                          onClick={async () => {
                            setBusy(`user-${u.id}`);
                            try {
                              await mc.api.admin.updateUser(u.id, { disabled: false });
                              users.setData((x) => x.map((k) => (k.id === u.id ? { ...k, disabled: false } : k)));
                              toast(t("{name} can sign in again", { name: u.name }));
                            } catch (e) {
                              toast.error(t("{name} is still disabled. {reason}", { name: u.name, reason: errorMessage(e) }));
                            } finally {
                              setBusy(null);
                            }
                          }}
                        >
                          {t("Enable")}
                        </button>
                      ) : (
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          onClick={() =>
                            confirm({
                              title: t("Disable {name}?", { name: u.name }),
                              description: t("They are signed out everywhere and can't sign in until you enable them again. Their mailboxes and settings are kept."),
                              confirmLabel: t("Disable"),
                              done: t("{name} is disabled", { name: u.name }),
                              run: async () => {
                                await mc.api.admin.updateUser(u.id, { disabled: true });
                                users.setData((x) => x.map((k) => (k.id === u.id ? { ...k, disabled: true } : k)));
                              },
                            })
                          }
                        >
                          {t("Disable…")}
                        </button>
                      )}
                    </div>
                  )}
                </Row>
              ))}
            </>
          )}
        </Loaded>
        <div className="set-row set-row-end">
          <button type="button" className="btn btn-sm btn-primary" onClick={() => setInviteOpen(true)}>
            <Plus /> {t("Invite someone")}
          </button>
        </div>
      </Section>

      <Section title={t("Open invites")}>
        <Loaded load={invites} what={t("the invites")}>
          {() =>
            !openInvites.length ? (
              <Empty>{t("No open invites.")}</Empty>
            ) : (
              openInvites.map((i) => (
                <Row key={i.id} label={i.email ?? t("Anyone with the link")} description={`${i.role === "admin" ? t("Admin") : t("Member")} · ${t("expires {when}", { when: inSentence(fmt.future(i.expiresAt)) })}`}>
                  <div className="inline-controls">
                    <button type="button" className="btn btn-sm btn-ghost" onClick={() => void copyWithToast(i.url, t("Invite link copied"))}>
                      <Copy /> {t("Copy link")}
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      aria-label={t("Revoke invite")}
                      onClick={() =>
                        confirm({
                          title: t("Revoke this invite?"),
                          description: t("The link stops working. You can create a new invite at any time."),
                          confirmLabel: t("Revoke invite"),
                          done: t("Invite revoked"),
                          run: async () => {
                            await mc.api.admin.deleteInvite(i.id);
                            invites.setData((x) => x.filter((k) => k.id !== i.id));
                          },
                        })
                      }
                    >
                      <Trash2 />
                    </button>
                  </div>
                </Row>
              ))
            )
          }
        </Loaded>
      </Section>

      <Section title={t("Sign-in with Google and Microsoft")} description={t("Lets people add Gmail and Outlook mailboxes by signing in. Without this they can still use an app password.")}>
        <Loaded load={providers} what={t("the sign-in setup")}>
          {(pr) => (
            <>
              <div className="provider">
                <div className="provider-head">
                  <strong>Google (Gmail)</strong>
                  <span className={cx("chip", pr.google.source !== "none" && "chip-ok")}>{pr.google.source === "none" ? t("Not set up") : pr.google.source === "env" ? t("Set in the Hub's configuration") : t("Set up")}</span>
                </div>
                <ol className="provider-steps">
                  <li>{t("In Google Cloud Console, create a project and enable the Gmail API.")}</li>
                  <li>
                    {t("Configure the OAuth consent screen: user type External, then Publish app so its status is “In production”.")}{" "}
                    <span className="hint">{t("Unverified is fine for personal use (up to 100 people). Don't leave it in Testing: Google then ends the sign-in after 7 days and every Gmail mailbox asks to sign in again each week.")}</span>
                  </li>
                  <li>{t("Under Data Access, add the scope https://mail.google.com/.")}</li>
                  <li>
                    {t("Create an OAuth client ID of type “Web application” with exactly this redirect URI:")}
                    <div className="copy-field">
                      <code className="mono">{pr.google.redirectUri}</code>
                      <button type="button" className="icon-btn icon-btn-sm" aria-label={t("Copy redirect URI")} onClick={() => void copyWithToast(pr.google.redirectUri, t("Redirect URI copied"))}>
                        <Copy />
                      </button>
                    </div>
                  </li>
                  <li>{t("Paste the client ID and secret here.")}</li>
                </ol>
                <form
                  className="field-row"
                  onSubmit={async (e) => {
                    e.preventDefault();
                    setBusy("google");
                    try {
                      const next = await mc.api.admin.setGoogle({ clientId: gId.trim(), clientSecret: gSecret });
                      providers.setData(() => next);
                      setGSecret("");
                      savedToast(t("Google sign-in saved"));
                    } catch (err) {
                      toast.error(t("Google sign-in wasn't saved. {reason}", { reason: errorMessage(err) }));
                    } finally {
                      setBusy(null);
                    }
                  }}
                >
                  <input className="input input-sm" placeholder={t("Client ID")} value={gId} onChange={(e) => setGId(e.target.value)} aria-label={t("Google client ID")} disabled={pr.google.source === "env"} spellCheck={false} />
                  <input className="input input-sm" type="password" placeholder={pr.google.hasSecret ? "••••••••" : t("Client secret")} value={gSecret} onChange={(e) => setGSecret(e.target.value)} aria-label={t("Google client secret")} disabled={pr.google.source === "env"} autoComplete="off" />
                  <button type="submit" className="btn btn-sm btn-primary" disabled={!gId.trim() || pr.google.source === "env" || busy === "google"}>
                    {busy === "google" ? <Spinner size={12} /> : null} {t("Save")}
                  </button>
                </form>
              </div>
              <div className="provider">
                <div className="provider-head">
                  <strong>Microsoft (Outlook, Microsoft 365)</strong>
                  <span className={cx("chip", pr.microsoft.source !== "none" && "chip-ok")}>{pr.microsoft.source === "none" ? t("Not set up") : pr.microsoft.source === "env" ? t("Set in the Hub's configuration") : t("Set up")}</span>
                </div>
                <ol className="provider-steps">
                  <li>{t("In the Azure portal, register an app (“Accounts in any organizational directory and personal Microsoft accounts”).")}</li>
                  <li>{t("Under Authentication, enable “Allow public client flows”. People sign in with a code on Microsoft's page, so no redirect URI is needed.")}</li>
                  <li>{t("Add delegated permissions: IMAP.AccessAsUser.All, SMTP.Send, offline_access (or Mail.ReadWrite + Mail.Send for Graph).")}</li>
                </ol>
                <form
                  className="field-row"
                  onSubmit={async (e) => {
                    e.preventDefault();
                    setBusy("microsoft");
                    try {
                      const next = await mc.api.admin.setMicrosoft({ clientId: msId.trim(), tenant: msTenant.trim() || undefined });
                      providers.setData(() => next);
                      savedToast(t("Microsoft sign-in saved"));
                    } catch (err) {
                      toast.error(t("Microsoft sign-in wasn't saved. {reason}", { reason: errorMessage(err) }));
                    } finally {
                      setBusy(null);
                    }
                  }}
                >
                  <input className="input input-sm" placeholder={t("Application (client) ID")} value={msId} onChange={(e) => setMsId(e.target.value)} aria-label={t("Microsoft client ID")} disabled={pr.microsoft.source === "env"} spellCheck={false} />
                  <input className="input input-sm" placeholder="common" value={msTenant} onChange={(e) => setMsTenant(e.target.value)} aria-label={t("Tenant")} disabled={pr.microsoft.source === "env"} style={{ maxWidth: 160 }} spellCheck={false} />
                  <button type="submit" className="btn btn-sm btn-primary" disabled={!msId.trim() || pr.microsoft.source === "env" || busy === "microsoft"}>
                    {busy === "microsoft" ? <Spinner size={12} /> : null} {t("Save")}
                  </button>
                </form>
              </div>
            </>
          )}
        </Loaded>
      </Section>

      <Section title={t("Mailboxes on your Hub")}>
        <Loaded load={health} what={t("the mailboxes")}>
          {(list) =>
            !list.length ? (
              <Empty>{t("Nobody has added a mailbox yet.")}</Empty>
            ) : (
              <div className="table-scroll">
                <table className="health-table">
                  <thead>
                    <tr>
                      <th>{t("Mailbox")}</th>
                      <th>{t("Owner")}</th>
                      <th>{t("Status")}</th>
                      <th className="num">{t("Messages")}</th>
                      <th className="num">{t("Behind by")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {list.map((h) => {
                      const st = mailboxStatusText(h.mailbox);
                      const details = h.lastError || st.details;
                      return (
                        <tr key={h.mailbox.id}>
                          <td>
                            <span className="dot" style={{ "--dot": h.mailbox.color } as React.CSSProperties} /> {h.mailbox.email}
                          </td>
                          <td className="muted">{h.ownerEmail}</td>
                          <td className={cx(st.tone === "error" && "error-text", st.tone === "warn" && "tone-warn")}>
                            {st.text}
                            {details && (
                              <details className="tech-details">
                                <summary>{t("Technical details")}</summary>
                                <code className="mono">{details}</code>
                              </details>
                            )}
                          </td>
                          <td className="num tabular">{formatCount(h.messageCount)}</td>
                          <td className="num tabular">{h.lagSeconds !== undefined ? formatLag(h.lagSeconds) : "—"}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )
          }
        </Loaded>
      </Section>

      <Dialog
        open={inviteOpen}
        onOpenChange={(o) => !o && closeInvite()}
        outsideClose={false}
        onSubmit={newInvite ? undefined : () => void createInvite()}
        title={newInvite ? t("Invite ready") : t("Invite someone")}
        description={newInvite ? t("Send this link. It works once and expires in 7 days.") : t("They get their own private account on your Hub.")}
        footer={
          newInvite ? (
            <>
              <button type="button" className="btn" onClick={() => void copyWithToast(newInvite.url, t("Invite link copied"))}>
                <Copy /> {t("Copy link")}
              </button>
              <button type="button" className="btn btn-primary" onClick={closeInvite}>
                {t("Done")}
              </button>
            </>
          ) : (
            <>
              <button type="button" className="btn" onClick={closeInvite}>
                {t("Cancel")}
              </button>
              <button type="submit" className="btn btn-primary" disabled={busy === "invite"}>
                {busy === "invite" ? <Spinner size={12} /> : null} {t("Create invite link")}
              </button>
            </>
          )
        }
      >
        {newInvite ? (
          <div className="copy-field">
            <code className="mono">{newInvite.url}</code>
          </div>
        ) : (
          <>
            <div className="field">
              <label htmlFor="inv-email">{t("Their email (optional)")}</label>
              <input id="inv-email" className="input" type="email" value={inviteEmail} onChange={(e) => setInviteEmail(e.target.value)} autoFocus />
              <span className="hint">{t("With an address, only that person can use the link.")}</span>
            </div>
            <div className="field">
              <span className="label">{t("Role")}</span>
              <Segmented label={t("Role")} value={inviteRole} onChange={setInviteRole} options={[{ value: "member", label: t("Member") }, { value: "admin", label: t("Admin") }]} />
            </div>
          </>
        )}
      </Dialog>
      <Dialog
        open={!!tempPw}
        onOpenChange={(o) => !o && setTempPw(null)}
        outsideClose={false}
        title={t("Temporary password for {name}", { name: tempPw?.user.name ?? "" })}
        description={t("Pass it on privately. It isn't shown again, and they should change it after signing in.")}
        footer={
          <>
            <button type="button" className="btn" onClick={() => tempPw && void copyWithToast(tempPw.pw, t("Password copied"))}>
              <Copy /> {t("Copy")}
            </button>
            <button type="button" className="btn btn-primary" onClick={() => setTempPw(null)}>
              {t("Done")}
            </button>
          </>
        }
      >
        <div className="copy-field">
          <code className="mono">{tempPw?.pw}</code>
        </div>
      </Dialog>
      {confirmDialog}
    </Page>
  );
}
