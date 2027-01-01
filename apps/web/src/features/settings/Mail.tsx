import { ApiError, COMPOSE_FONTS, COMPOSE_SIZES, composeFontStyle, isValidEmail } from "@postern/core";
import { MAILBOX_SOUNDS, type ID, type Identity, type Mailbox, type MailboxSound, type Rule, type Split, type Space, type Tag, type Template } from "@postern/protocol";
import { ArrowDown, ArrowUp, CircleAlert, FileDown, MoreHorizontal, PanelLeft, Pause, Play, Plus, RefreshCw, Trash2 } from "lucide-react";
import { lazy, Suspense, useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { toast } from "sonner";
import { useDateFormat, useHasCapability, useHubOffline, useSingleton, useSorted } from "../../app/hooks";
import { openExternal, providerSignInInBrowser } from "../../app/client";
import { useEngine, useMC } from "../../app/session";
import { RECONNECT_KEY, setSpace, ui } from "../../app/ui";
import { useConfirm } from "../../components/confirm";
import { cx, Dialog, Menu, MenuContent, MenuItem, MenuTrigger, Spinner, Switch } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { GOOGLE_NEEDS_HUB } from "../../lib/hubStatus";
import { inSentence, N_, plural, t } from "../../lib/i18n";
import { playSound } from "../../lib/sounds";
import { sanitizeHtml } from "../../lib/sanitize";
import { COLOR_SWATCHES, ColorPicker, Empty, errorMessage, Page, Row, SavedInput, savedToast, Section, useLoad, useUpdateSettings } from "./common";
import { RuleEditor } from "./RuleEditor";
import { draftForQuickStep, ruleMatchText, triggerChip } from "./ruleModel";
import { OpenAlerts, RuleLimits, RunOnFolderDialog, ServerFilters } from "./RulePages";
import { mailboxStatusText } from "./mailboxStatus";
import { startGrant } from "../mailboxes/grants";
import { FindAddresses, MoreAccess, SharedVia } from "../mailboxes/extras";
import { fontLabel, sizeLabel } from "../compose/composeFontNames";

const SOUND_LABELS: Record<MailboxSound, string> = {
  default: N_("Default"),
  chime: N_("Chime"),
  bell: N_("Bell"),
  ping: N_("Ping"),
  none: N_("No sound"),
};

const SignatureSettingsEditor = lazy(() => import("./RichEditors").then((m) => ({ default: m.SignatureSettingsEditor })));
const AddressSignatures = lazy(() => import("./Signatures").then((m) => ({ default: m.AddressSignatures })));
const TemplateEditor = lazy(() => import("./RichEditors").then((m) => ({ default: m.TemplateEditor })));

/**
 * These lists live in the synced store. Right after signing in the store is still empty: show
 * that it is loading instead of "nothing here yet".
 */
function StoreList({ children }: { children: ReactNode }) {
  const ready = !!useSingleton("user");
  if (!ready)
    return (
      <Section>
        <div className="set-row" aria-busy>
          <Spinner size={14} />
        </div>
      </Section>
    );
  return <>{children}</>;
}

// ───────────────────────────── mailboxes ──

function ReconnectDialog({ mb, onClose }: { mb: Mailbox; onClose: () => void }) {
  const mc = useMC();
  const engine = useEngine();
  // Google's sign-in comes back to the Hub: it can't be redone while the Hub is away.
  const googleBlocked = useHubOffline() && mb.provider === "gmail";
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const oauth = mb.provider === "gmail" || mb.provider === "microsoft";
  const submit = async () => {
    if (busy || googleBlocked || (!oauth && !password)) return;
    setBusy(true);
    try {
      // Microsoft: the browser sign-in when the Hub offers it (https); otherwise the code step below.
      const r =
        mb.provider === "gmail"
          ? await mc.api.mailboxes.oauthStart({ provider: "gmail", mailboxId: mb.id, loginHint: mb.email, returnTo: "/settings/mailboxes" })
          : mb.provider === "microsoft"
            ? await mc.api.mailboxes
                .oauthStart({ provider: "microsoft", mailboxId: mb.id, loginHint: mb.email, returnTo: "/settings/mailboxes" })
                .catch((e: unknown) => {
                  if (e instanceof ApiError && e.code === "not_configured") return null;
                  throw e;
                })
            : null;
      if (r) {
        if (providerSignInInBrowser(engine)) {
          // This app can't leave for Google's page: finish in the browser; the mailbox status follows by itself.
          openExternal(r.authUrl);
          toast(t("Finish signing in to {provider} in your browser.", { provider: mb.providerLabel }));
          onClose();
        } else {
          try {
            sessionStorage.setItem(RECONNECT_KEY, mb.id);
          } catch {
            /* private mode */
          }
          location.assign(r.authUrl);
        }
        return;
      }
      if (mb.provider === "microsoft") {
        // Microsoft signs in with a code: the add-mailbox dialog runs that step, starting at this address.
        onClose();
        ui.set({ addMailboxOpen: true, addMailboxEmail: mb.email });
        return;
      }
      const next = await mc.api.mailboxes.updateCredentials(mb.id, mb.provider === "jmap" ? { token: password } : { password });
      mc.store.upsert("mailbox", next);
      toast(t("{email} is connected again.", { email: mb.email }));
      onClose();
    } catch (e) {
      toast.error(t("{email} is not reconnected. {reason}", { email: mb.email, reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      outsideClose={false}
      onSubmit={() => void submit()}
      title={t("Reconnect {email}", { email: mb.email })}
      description={
        googleBlocked
          ? `${t(GOOGLE_NEEDS_HUB)}. ${t("The mail you already have keeps working here.")}`
          : oauth
            ? t("Sign in to {provider} again so mail keeps arriving.", { provider: mb.providerLabel })
            : mb.provider === "jmap"
              ? t("Enter a new API token.")
              : t("Enter the password, or a new app password.")
      }
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t("Cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || googleBlocked || (!oauth && !password)}>
            {busy ? <Spinner size={12} /> : null} {oauth ? t("Continue to {provider}", { provider: mb.providerLabel }) : t("Reconnect")}
          </button>
        </>
      }
    >
      {!oauth && (
        <div className="field">
          <label htmlFor="reconnect-secret">{mb.provider === "jmap" ? t("API token") : t("Password")}</label>
          <input id="reconnect-secret" className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoFocus autoComplete="off" />
        </div>
      )}
    </Dialog>
  );
}

/** Out of office, and the extra permissions Gmail and Outlook can give (calendar, mailbox settings). */
function MailboxExtras({ mb }: { mb: Mailbox }) {
  const mc = useMC();
  const engine = useEngine();
  const ooo = useLoad(() => mc.api.mailboxes.outOfOffice(mb.id), [mc, mb.id]);
  const o = ooo.data;
  return (
    <>
      <Row label={t("Out of office")} description={o ? (o.active ? t("On: answering now.") : o.enabled ? t("Set, but outside its dates.") : t("Off.")) : undefined}>
        <Link to={`/settings/out-of-office#ooo-${mb.id}`} className="btn btn-sm btn-ghost">
          {t("Change…")}
        </Link>
      </Row>
      {mb.calendar && (
        <Row label={t("Calendar")} description={mb.calendar === "connected" ? t("Invitations you answer also change your {provider} calendar, and invitations show conflicts.", { provider: mb.providerLabel }) : t("Let Postern use the {provider} calendar: answers show in your calendar, and invitations show conflicts.", { provider: mb.providerLabel })}>
          {mb.calendar === "connected" ? (
            <span className="chip chip-ok">{t("Connected")}</span>
          ) : (
            <button type="button" className="btn btn-sm" onClick={() => void startGrant(mc, engine, mb, "calendar", "/settings/mailboxes")}>
              {t("Connect calendar")}
            </button>
          )}
        </Row>
      )}
      {mb.mailSettings && (
        <Row label={t("Mailbox settings")} description={mb.mailSettings === "connected" ? t("Postern may change the out-of-office reply and read the server filters.") : t("Needed to change the out-of-office reply at {provider} and to show its server filters.", { provider: mb.providerLabel })}>
          {mb.mailSettings === "connected" ? (
            <span className="chip chip-ok">{t("Allowed")}</span>
          ) : (
            <button type="button" className="btn btn-sm" onClick={() => void startGrant(mc, engine, mb, "mailSettings", "/settings/mailboxes")}>
              {t("Allow mailbox settings")}
            </button>
          )}
        </Row>
      )}
    </>
  );
}

export function MailboxSettings() {
  const mc = useMC();
  const mailboxes = useSorted("mailbox");
  const fmt = useDateFormat();
  const [params, setParams] = useSearchParams();
  const [reconnect, setReconnect] = useState<Mailbox | null>(null);
  const [confirm, confirmDialog] = useConfirm();

  // /settings/mailboxes?reconnect=<id> opens the reconnect dialog (the sidebar's "Reconnect" can link here).
  const wanted = params.get("reconnect");
  useEffect(() => {
    if (!wanted) return;
    const mb = mailboxes.find((m) => m.id === wanted);
    if (!mb) return;
    setReconnect(mb);
    const next = new URLSearchParams(params);
    next.delete("reconnect");
    setParams(next, { replace: true });
  }, [wanted, mailboxes, params, setParams]);

  /** Shows the change at once; puts the old value back and says why when it can't be saved. */
  const update = async (mb: Mailbox, patch: Parameters<typeof mc.api.mailboxes.update>[1], local: Partial<Mailbox> = {}) => {
    mc.store.upsert("mailbox", { ...mb, ...local });
    try {
      mc.store.upsert("mailbox", await mc.api.mailboxes.update(mb.id, patch));
    } catch (e) {
      mc.store.upsert("mailbox", mb);
      toast.error(t("That wasn't saved. {reason}", { reason: errorMessage(e) }));
      throw e;
    }
  };

  return (
    <Page
      title={t("Mailboxes")}
      description={t("The mail accounts you've connected. Your mail stays with Gmail, Outlook and the rest; your Hub keeps the sign-ins and settings for all your devices.")}
      actions={
        <button type="button" className="btn btn-sm btn-primary" onClick={() => ui.set({ addMailboxOpen: true })}>
          <Plus /> {t("Add mailbox")}
        </button>
      }
    >
      <StoreList>
        {!mailboxes.length && (
          <Section>
            <Empty>{t("No mailboxes yet. Add Gmail, Outlook, iCloud, Fastmail or any other mail account.")}</Empty>
          </Section>
        )}
        {mailboxes.map((mb) => {
          const st = mailboxStatusText(mb);
          const paused = mb.status === "paused";
          return (
            <Section key={mb.id}>
              <div className="mb-card-head" style={{ "--mb": mb.color } as React.CSSProperties}>
                <span className="mb-card-swatch" />
                <div className="mb-card-text">
                  <div className="mb-card-email">{mb.email}</div>
                  <div className={cx("mb-card-status", `tone-${st.tone}`)}>
                    {st.tone === "error" && <CircleAlert size={13} />} {mb.providerLabel} · {st.text}
                    {mb.lastSyncAt && mb.status === "live" ? ` · ${t("checked {when}", { when: inSentence(fmt.list(mb.lastSyncAt)) })}` : ""}
                  </div>
                  <SharedVia mb={mb} />
                  {st.details && (
                    <details className="tech-details">
                      <summary>{t("Technical details")}</summary>
                      <code className="mono">{st.details}</code>
                    </details>
                  )}
                  {mb.status === "backfilling" && (
                    <div className="progress progress-sm" role="progressbar" aria-valuenow={Math.round(mb.backfill.progress * 100)} aria-valuemin={0} aria-valuemax={100} aria-label={t("Download progress")}>
                      <span style={{ width: `${Math.round(mb.backfill.progress * 100)}%`, background: mb.color }} />
                    </div>
                  )}
                </div>
                {mb.status === "auth_error" && (
                  <button type="button" className="btn btn-sm btn-primary" onClick={() => setReconnect(mb)}>
                    {t("Reconnect")}
                  </button>
                )}
              </div>
              <Row label={t("Color")}>
                <ColorPicker value={mb.color} onChange={(c) => void update(mb, { color: c }, { color: c }).catch(() => undefined)} label={t("Mailbox color")} />
              </Row>
              <Row label={t("Sender name")} htmlFor={`dn-${mb.id}`} description={t("The name people see on mail you send from this mailbox.")}>
                <SavedInput id={`dn-${mb.id}`} value={mb.displayName} onSave={(v) => mc.api.mailboxes.update(mb.id, { displayName: v }).then((next) => mc.store.upsert("mailbox", next))} />
              </Row>
              <MailboxExtras mb={mb} />
              <Row label={t("Notifications")} htmlFor={`nt-${mb.id}`} description={mb.notify === "people" ? t("Not newsletters or automated mail.") : undefined}>
                <select id={`nt-${mb.id}`} className="select select-sm" value={mb.notify} onChange={(e) => void update(mb, { notify: e.target.value as Mailbox["notify"] }, { notify: e.target.value as Mailbox["notify"] }).catch(() => undefined)}>
                  <option value="default">{t("Use my default")}</option>
                  <option value="all">{t("All new mail")}</option>
                  <option value="people">{t("People only")}</option>
                  <option value="vip">{t("VIPs only")}</option>
                  <option value="none">{t("None")}</option>
                </select>
              </Row>
              <Row label={t("Sound")} htmlFor={`snd-${mb.id}`}>
                <select
                  id={`snd-${mb.id}`}
                  className="select select-sm"
                  value={mb.sound ?? "default"}
                  onChange={(e) => {
                    const sound = e.target.value as MailboxSound;
                    // Hear it while choosing.
                    playSound(sound, { preview: true });
                    void update(mb, { sound }, { sound }).catch(() => undefined);
                  }}
                >
                  {MAILBOX_SOUNDS.map((v) => (
                    <option key={v} value={v}>
                      {t(SOUND_LABELS[v])}
                    </option>
                  ))}
                </select>
              </Row>
              <MoreAccess mb={mb} />
              <div className="set-row set-row-end">
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={() =>
                    void update(mb, { paused: !paused }, { status: paused ? "connecting" : "paused" })
                      .then(() => toast(paused ? t("{email} is getting mail again.", { email: mb.email }) : t("{email} is paused. No new mail is fetched.", { email: mb.email })))
                      .catch(() => undefined)
                  }
                >
                  {paused ? <Play /> : <Pause />} {paused ? t("Resume") : t("Pause")}
                </button>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={() =>
                    confirm({
                      title: t("Download {email} again?", { email: mb.email }),
                      description: t("All mail of this mailbox is fetched again from {provider}. Nothing is deleted, but it can take a while and uses data.", { provider: mb.providerLabel }),
                      confirmLabel: t("Download again"),
                      danger: false,
                      done: t("Downloading {email} again.", { email: mb.email }),
                      run: () => mc.api.mailboxes.resync(mb.id),
                    })
                  }
                >
                  <RefreshCw /> {t("Download again…")}
                </button>
{/* A shared mailbox opens with the sign-in of the mailbox it was added through. */}
                {!mb.sharedVia && (
                <button type="button" className="btn btn-sm btn-ghost" onClick={() => setReconnect(mb)}>
                  {t("Update sign-in")}
                </button>
                )}
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() =>
                    confirm({
                      title: t("Remove {email}?", { email: mb.email }),
                      description: t("Its mail disappears from Postern on all your devices. Nothing is deleted at {provider}.", { provider: mb.providerLabel }),
                      confirmLabel: t("Remove mailbox"),
                      done: t("{email} was removed.", { email: mb.email }),
                      run: async () => {
                        await mc.api.mailboxes.remove(mb.id);
                        mc.store.remove("mailbox", mb.id);
                      },
                    })
                  }
                >
                  <Trash2 /> {t("Remove…")}
                </button>
              </div>
            </Section>
          );
        })}
      </StoreList>
      {reconnect && <ReconnectDialog mb={reconnect} onClose={() => setReconnect(null)} />}
      {confirmDialog}
    </Page>
  );
}

// ───────────────────────────── identities ──

export function IdentitySettings() {
  const mc = useMC();
  const identities = useSorted("identity");
  const mailboxes = useSorted("mailbox");
  const hub = useSingleton("hub");
  const canFind = !!hub?.capabilities.includes("aliasDiscovery");
  const hasLibrary = !!hub?.capabilities.includes("signatureLibrary");
  const canDelegate = !!hub?.capabilities.includes("sharedMailboxes");
  const [finding, setFinding] = useState<Mailbox | null>(null);
  const [adding, setAdding] = useState<ID | null>(null);
  const [newEmail, setNewEmail] = useState("");
  const [newName, setNewName] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirm, confirmDialog] = useConfirm();
  const patch = (i: Identity, change: Partial<Identity>) => mc.api.identities.update(i.id, change).then((next) => mc.store.upsert("identity", next));
  const stopAdding = () => {
    setAdding(null);
    setNewEmail("");
    setNewName("");
  };
  const addAlias = async (mb: Mailbox) => {
    if (busy) return;
    if (!isValidEmail(newEmail.trim())) {
      toast.error(t("Enter a full email address, for example name@example.com."));
      return;
    }
    setBusy(true);
    try {
      const i = await mc.api.identities.create({ mailboxId: mb.id, email: newEmail.trim(), name: newName.trim() || mb.displayName, signatureHtml: "", isDefault: false });
      mc.store.upsert("identity", i);
      stopAdding();
      toast(t("{email} was added.", { email: i.email }));
    } catch (e) {
      toast.error(t("The address wasn't added. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Page
      title={hasLibrary ? t("Identities") : t("Identities & signatures")}
      description={hasLibrary ? t("The addresses you send from, each with its own name. A reply starts from the address the message was sent to.") : t("The addresses you send from, each with its own name and signature. A reply starts from the address the message was sent to.")}
    >
      <StoreList>
        {!mailboxes.length && (
          <Section>
            <Empty>
              {t("Add a mailbox first. Its address appears here.")} <Link to="/settings/mailboxes">{t("Go to Mailboxes")}</Link>
            </Empty>
          </Section>
        )}
        {mailboxes.map((mb) => (
          <Section key={mb.id} title={mb.email}>
            {identities
              .filter((i) => i.mailboxId === mb.id)
              .map((i) => (
                <div key={i.id} className="ident">
                  <Row label={i.email} description={i.isDefault ? t("Default for this mailbox") : undefined}>
                    <div className="inline-controls">
                      {!i.isDefault && (
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          onClick={() =>
                            void patch(i, { isDefault: true })
                              .then(() => toast(t("{email} is now the default.", { email: i.email })))
                              .catch((e: unknown) => toast.error(t("That wasn't saved. {reason}", { reason: errorText(e) })))
                          }
                        >
                          {t("Make default")}
                        </button>
                      )}
                      {!i.isDefault && (
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          aria-label={t("Delete {email}", { email: i.email })}
                          onClick={() =>
                            confirm({
                              title: t("Delete {email}?", { email: i.email }),
                              description: hasLibrary ? t("You can no longer send from this address. Your signatures stay, and so does mail you already sent.") : t("You can no longer send from this address, and its signature is deleted. Mail you already sent stays."),
                              confirmLabel: t("Delete address"),
                              done: t("{email} was deleted.", { email: i.email }),
                              run: async () => {
                                await mc.api.identities.remove(i.id);
                                mc.store.remove("identity", i.id);
                              },
                            })
                          }
                        >
                          <Trash2 />
                        </button>
                      )}
                    </div>
                  </Row>
                  <Row label={t("Name")} htmlFor={`in-${i.id}`}>
                    <SavedInput id={`in-${i.id}`} value={i.name} onSave={(v) => patch(i, { name: v })} />
                  </Row>
                  {canDelegate && mb.provider === "microsoft" && (!!mb.sharedVia || i.email.toLowerCase() !== mb.email.toLowerCase() || !!i.delegation) && (
                    <Row label={t("Sending for someone else")} htmlFor={`dg-${i.id}`} description={i.delegation === "onBehalf" ? t("People see “{you} on behalf of {name}”.", { you: mailboxes.find((x) => x.id === mb.sharedVia)?.displayName ?? mb.displayName, name: i.name || i.email }) : t("The mail comes from {email} alone.", { email: i.email })}>
                      <select
                        id={`dg-${i.id}`}
                        className="select select-sm"
                        value={i.delegation ?? "sendAs"}
                        onChange={(e) =>
                          void patch(i, { delegation: e.target.value as NonNullable<Identity["delegation"]> }).catch((err: unknown) => toast.error(t("That wasn't saved. {reason}", { reason: errorText(err) })))
                        }
                      >
                        <option value="sendAs">{t("Send as")}</option>
                        <option value="onBehalf">{t("Send on behalf of")}</option>
                      </select>
                    </Row>
                  )}
                  <Row label={t("Reply-to")} htmlFor={`rt-${i.id}`} description={t("Optional. Replies go to this address instead.")}>
                    <SavedInput
                      id={`rt-${i.id}`}
                      type="email"
                      value={i.replyTo ?? ""}
                      onSave={(v) => {
                        if (v && !isValidEmail(v)) return Promise.reject(new Error(t("Enter a full email address, or leave it empty.")));
                        return patch(i, { replyTo: v }); // the Hub clears it on "", and ignores a missing value
                      }}
                    />
                  </Row>
                  <Row label={t("Font")} htmlFor={`cf-${i.id}`} description={t("New messages from this address are written and sent in it.")}>
                    <div className="inline-controls compose-font-controls">
                      <select
                        id={`cf-${i.id}`}
                        className="select select-sm"
                        value={i.composeFont ?? ""}
                        onChange={(e) => void patch(i, { composeFont: e.target.value }).then(() => savedToast()).catch((err: unknown) => toast.error(t("That wasn't saved. {reason}", { reason: errorText(err) })))}
                      >
                        <option value="">{t("Default font")}</option>
                        {COMPOSE_FONTS.map((f) => (
                          <option key={f.key} value={f.key}>
                            {fontLabel(f.key, f.name)}
                          </option>
                        ))}
                      </select>
                      <select
                        className="select select-sm"
                        aria-label={t("Size")}
                        value={i.composeFontSize ?? 0}
                        onChange={(e) => void patch(i, { composeFontSize: Number(e.target.value) }).then(() => savedToast()).catch((err: unknown) => toast.error(t("That wasn't saved. {reason}", { reason: errorText(err) })))}
                      >
                        {COMPOSE_SIZES.map((s) => (
                          <option key={s.px} value={s.px}>
                            {sizeLabel(s.px)}
                          </option>
                        ))}
                      </select>
                    </div>
                  </Row>
                  <div className="compose-font-preview" style={styleOf(composeFontStyle(i.composeFont, i.composeFontSize))} aria-hidden>
                    {t("The quick brown fox jumps over the lazy dog.")}
                  </div>
                  {hasLibrary ? (
                    <Suspense fallback={null}>
                      <AddressSignatures identity={i} />
                    </Suspense>
                  ) : (
                    <Row label={i.signatures ? t("Signatures") : t("Signature")} stack>
                      <Suspense
                        fallback={
                          <div className="sig-editor" aria-busy>
                            <Spinner size={14} />
                          </div>
                        }
                      >
                        <SignatureSettingsEditor identity={i} onSave={(change) => patch(i, change)} />
                      </Suspense>
                    </Row>
                  )}
                </div>
              ))}
            {adding === mb.id ? (
              <form
                className="set-row inline-form"
                onSubmit={(e) => {
                  e.preventDefault();
                  void addAlias(mb);
                }}
              >
                <input className="input input-sm" type="email" placeholder={t("alias@example.com")} value={newEmail} onChange={(e) => setNewEmail(e.target.value)} aria-label={t("Address")} autoFocus />
                <input className="input input-sm" placeholder={t("Name (optional)")} value={newName} onChange={(e) => setNewName(e.target.value)} aria-label={t("Name")} />
                <button type="button" className="btn btn-sm btn-ghost" onClick={stopAdding}>
                  {t("Cancel")}
                </button>
                <button type="submit" className="btn btn-sm btn-primary" disabled={!newEmail.trim() || busy}>
                  {busy ? <Spinner size={12} /> : null} {t("Add")}
                </button>
              </form>
            ) : (
              <div className="set-row set-row-end">
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => {
                    stopAdding();
                    setAdding(mb.id);
                  }}
                >
                  <Plus /> {t("Add an address")}
                </button>
                {canFind && (
                  <button type="button" className="btn btn-sm btn-ghost" onClick={() => setFinding(mb)}>
                    {t("Find addresses…")}
                  </button>
                )}
              </div>
            )}
          </Section>
        ))}
      </StoreList>
      {finding && <FindAddresses mb={finding} onClose={() => setFinding(null)} />}
      {confirmDialog}
    </Page>
  );
}

// ───────────────────────────── spaces & tags ──

export function SpaceSettings() {
  const mc = useMC();
  const spaces = useSorted("space");
  const mailboxes = useSorted("mailbox");
  const [draft, setDraft] = useState<{ id?: ID; name: string; color: string; mailboxIds: ID[] } | null>(null);
  const [busy, setBusy] = useState(false);
  const [confirm, confirmDialog] = useConfirm();
  const save = async () => {
    if (!draft || !draft.name.trim() || busy) return;
    setBusy(true);
    try {
      const input = { name: draft.name.trim(), color: draft.color, mailboxIds: draft.mailboxIds };
      const s: Space = draft.id ? await mc.api.spaces.update(draft.id, input) : await mc.api.spaces.create(input);
      mc.store.upsert("space", s);
      setDraft(null);
      savedToast(draft.id ? t("Space saved") : t("Space added"));
    } catch (e) {
      toast.error(t("The space wasn't saved. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Page
      title={t("Spaces")}
      description={t("Group mailboxes, like Work and Life. Each space has its own Inbox and counts; switch between them in the sidebar.")}
      actions={
        <button type="button" className="btn btn-sm btn-primary" onClick={() => setDraft({ name: "", color: COLOR_SWATCHES[3]!, mailboxIds: [] })}>
          <Plus /> {t("New space")}
        </button>
      }
    >
      <StoreList>
        <Section>
          {!spaces.length && <Empty>{t("No spaces yet. All your mailboxes show together.")}</Empty>}
          {spaces.map((s) => (
            <Row
              key={s.id}
              label={
                <span className="inline-controls">
                  <span className="dot" style={{ "--dot": s.color } as React.CSSProperties} /> {s.name}
                </span>
              }
              description={
                s.mailboxIds
                  .map((id) => mailboxes.find((m) => m.id === id)?.email)
                  .filter(Boolean)
                  .join(", ") || t("No mailboxes in this space yet")
              }
            >
              <div className="inline-controls">
                <button type="button" className="btn btn-sm btn-ghost" onClick={() => setDraft({ id: s.id, name: s.name, color: s.color, mailboxIds: s.mailboxIds })}>
                  {t("Edit")}
                </button>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  aria-label={t("Delete the space {name}", { name: s.name })}
                  onClick={() =>
                    confirm({
                      title: t("Delete the space “{name}”?", { name: s.name }),
                      description: t("Only the grouping is deleted. Its mailboxes and their mail stay."),
                      confirmLabel: t("Delete space"),
                      done: t("The space “{name}” was deleted.", { name: s.name }),
                      run: async () => {
                        await mc.api.spaces.remove(s.id);
                        mc.store.remove("space", s.id);
                        // Lists must not stay filtered by a space that is gone.
                        if (ui.get().spaceId === s.id) setSpace(null);
                      },
                    })
                  }
                >
                  <Trash2 />
                </button>
              </div>
            </Row>
          ))}
        </Section>
      </StoreList>
      <Dialog
        open={!!draft}
        onOpenChange={(o) => !o && setDraft(null)}
        outsideClose={false}
        onSubmit={() => void save()}
        title={draft?.id ? t("Edit space") : t("New space")}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setDraft(null)}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={!draft?.name.trim() || busy}>
              {busy ? <Spinner size={12} /> : null} {t("Save")}
            </button>
          </>
        }
      >
        {draft && (
          <>
            <div className="field">
              <label htmlFor="sp-name">{t("Name")}</label>
              <input id="sp-name" className="input" value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} autoFocus maxLength={60} />
            </div>
            <div className="field">
              <span className="label">{t("Color")}</span>
              <ColorPicker value={draft.color} onChange={(c) => setDraft((d) => (d ? { ...d, color: c } : d))} label={t("Color")} />
            </div>
            <div className="field">
              <span className="label">{t("Mailboxes")}</span>
              {!mailboxes.length && <span className="hint">{t("Add a mailbox first.")}</span>}
              {mailboxes.map((m) => (
                <label key={m.id} className="check-row">
                  <input type="checkbox" className="checkbox" checked={draft.mailboxIds.includes(m.id)} onChange={(e) => setDraft({ ...draft, mailboxIds: e.target.checked ? [...draft.mailboxIds, m.id] : draft.mailboxIds.filter((x) => x !== m.id) })} />
                  <span className="dot" style={{ "--dot": m.color } as React.CSSProperties} /> {m.email}
                </label>
              ))}
            </div>
          </>
        )}
      </Dialog>
      {confirmDialog}
    </Page>
  );
}

export function TagSettings() {
  const mc = useMC();
  const tags = useSorted("tag");
  const counts = useSingleton("counts");
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirm, confirmDialog] = useConfirm();
  const patch = (tg: Tag, change: Partial<Tag>) => mc.api.tags.update(tg.id, change).then((next) => mc.store.upsert("tag", next));
  const add = async () => {
    const n = name.trim();
    if (!n || busy) return;
    setBusy(true);
    try {
      // Colours come from the same swatches the picker offers.
      mc.store.upsert("tag", await mc.api.tags.create({ name: n, color: COLOR_SWATCHES[tags.length % COLOR_SWATCHES.length]! }));
      setName("");
    } catch (e) {
      toast.error(t("The tag wasn't added. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Page title={t("Tags")} description={t("One set of tags for all your mailboxes. They are saved as Gmail labels, Outlook categories or keywords at your mail provider.")}>
      <StoreList>
        <Section>
          {!tags.length && <Empty>{t("No tags yet. Add one below, or tag a conversation with L.")}</Empty>}
          {tags.map((tg) => {
            const n = counts?.tags[tg.id]?.total ?? 0;
            return (
              <Row key={tg.id} label={<SavedInput className="input input-sm input-bare" value={tg.name} required onSave={(v) => patch(tg, { name: v })} ariaLabel={t("Tag name")} />} description={plural(n, "{n} conversation", "{n} conversations")}>
                <div className="inline-controls">
                  <ColorPicker
                    value={tg.color}
                    onChange={(c) => {
                      mc.store.upsert("tag", { ...tg, color: c });
                      void patch(tg, { color: c }).catch((e: unknown) => {
                        mc.store.upsert("tag", tg);
                        toast.error(t("That wasn't saved. {reason}", { reason: errorText(e) }));
                      });
                    }}
                    label={t("Tag color")}
                  />
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    aria-label={t("Delete the tag {name}", { name: tg.name })}
                    onClick={() =>
                      confirm({
                        title: t("Delete the tag “{name}”?", { name: tg.name }),
                        description: n > 0 ? plural(n, "It is taken off {n} conversation. The conversation itself stays.", "It is taken off {n} conversations. The conversations themselves stay.") : t("No conversation uses it."),
                        confirmLabel: t("Delete tag"),
                        done: t("The tag “{name}” was deleted.", { name: tg.name }),
                        run: async () => {
                          await mc.api.tags.remove(tg.id);
                          mc.store.remove("tag", tg.id);
                        },
                      })
                    }
                  >
                    <Trash2 />
                  </button>
                </div>
              </Row>
            );
          })}
          <form
            className="set-row"
            onSubmit={(e) => {
              e.preventDefault();
              void add();
            }}
          >
            <input className="input input-sm" placeholder={t("New tag")} value={name} onChange={(e) => setName(e.target.value)} aria-label={t("New tag name")} maxLength={60} />
            <button type="submit" className="btn btn-sm" disabled={!name.trim() || busy}>
              {busy ? <Spinner size={12} /> : <Plus />} {t("Add")}
            </button>
          </form>
        </Section>
      </StoreList>
      {confirmDialog}
    </Page>
  );
}

// ───────────────────────────── rules ──

export function RuleSettings() {
  const mc = useMC();
  const rules = useSorted("rule");
  const fmt = useDateFormat();
  const ruleSettings = useLoad(() => mc.api.rules.settings(), [mc]);
  const [editing, setEditing] = useState<Rule | "new" | "quickstep" | null>(null);
  const [running, setRunning] = useState<Rule | null>(null);
  const [moving, setMoving] = useState(false);
  const [confirm, confirmDialog] = useConfirm();
  // /settings/rules?new=quickstep (the reading toolbar's "New Quick Step…") opens the editor for one.
  const [params, setParams] = useSearchParams();
  useEffect(() => {
    if (params.get("new") !== "quickstep") return;
    setEditing("quickstep");
    const next = new URLSearchParams(params);
    next.delete("new");
    setParams(next, { replace: true });
  }, [params, setParams]);

  /** Rules run top to bottom: swap places with the neighbour. */
  const move = async (index: number, by: 1 | -1) => {
    const a = rules[index];
    const b = rules[index + by];
    if (!a || !b || moving) return;
    setMoving(true);
    // Distinct numbers even when both had the same order before.
    const orderA = b.sortOrder === a.sortOrder ? a.sortOrder + by : b.sortOrder;
    const orderB = a.sortOrder;
    mc.store.upsert("rule", { ...a, sortOrder: orderA });
    mc.store.upsert("rule", { ...b, sortOrder: orderB });
    try {
      const [na, nb] = await Promise.all([mc.api.rules.update(a.id, { sortOrder: orderA }), mc.api.rules.update(b.id, { sortOrder: orderB })]);
      mc.store.upsert("rule", na);
      mc.store.upsert("rule", nb);
    } catch (e) {
      mc.store.upsert("rule", a);
      mc.store.upsert("rule", b);
      toast.error(t("The order wasn't changed. {reason}", { reason: errorText(e) }));
    } finally {
      setMoving(false);
    }
  };

  return (
    <Page
      title={t("Rules")}
      description={t("Sort new mail automatically, in all your mailboxes. Rules run on your Hub, from top to bottom.")}
      actions={
        <>
          <Link to="/settings/rule-import" className="btn btn-sm">
            <FileDown /> {t("Import")}
          </Link>
          <button type="button" className="btn btn-sm btn-primary" onClick={() => setEditing("new")}>
            <Plus /> {t("New rule")}
          </button>
        </>
      }
    >
      <OpenAlerts />
      <StoreList>
        <Section>
          {!rules.length && <Empty>{t("No rules yet. A rule can tag, archive or move mail as it arrives.")}</Empty>}
          {rules.map((r, i) => (
            <Row
              key={r.id}
              label={r.name}
              description={
                <>
                  {r.mode === "test" && <span className="chip chip-info rule-mode">{t("Test")}</span>}
                  {triggerChip(r) && <span className="chip rule-mode rule-trigger">{triggerChip(r)}</span>}
                  {r.query.trim() && !r.conditions?.length ? <code className="mono">{r.query}</code> : ruleMatchText(r) || t("Everything you run it on")} · {plural(r.matchCount, "matched {n} time", "matched {n} times")}
                  {r.lastMatchedAt ? ` · ${t("last {when}", { when: inSentence(fmt.list(r.lastMatchedAt)) })}` : ""}
                  {r.trigger === "periodic" && r.lastRunAt ? ` · ${t("ran {when}", { when: inSentence(fmt.list(r.lastRunAt)) })}` : ""}
                </>
              }
            >
              <div className="inline-controls">
                <Switch
                  checked={r.enabled}
                  onChange={(v) => {
                    mc.store.upsert("rule", { ...r, enabled: v });
                    mc.api.rules
                      .update(r.id, { enabled: v })
                      .then((x) => mc.store.upsert("rule", x))
                      .catch((e: unknown) => {
                        mc.store.upsert("rule", r);
                        toast.error(t("That wasn't saved. {reason}", { reason: errorText(e) }));
                      });
                  }}
                  label={t("Use the rule {name}", { name: r.name })}
                />
                <button type="button" className="icon-btn icon-btn-sm" aria-label={t("Move {name} up", { name: r.name })} title={t("Move up")} disabled={i === 0 || moving} onClick={() => void move(i, -1)}>
                  <ArrowUp />
                </button>
                <button type="button" className="icon-btn icon-btn-sm" aria-label={t("Move {name} down", { name: r.name })} title={t("Move down")} disabled={i === rules.length - 1 || moving} onClick={() => void move(i, 1)}>
                  <ArrowDown />
                </button>
                <button type="button" className="btn btn-sm btn-ghost" onClick={() => setEditing(r)}>
                  {t("Edit")}
                </button>
                <Menu>
                  <MenuTrigger asChild>
                    <button type="button" className="icon-btn icon-btn-sm" aria-label={t("More for {name}", { name: r.name })} title={t("More")}>
                      <MoreHorizontal />
                    </button>
                  </MenuTrigger>
                  <MenuContent align="end">
                    <MenuItem icon={<Play />} onSelect={() => setRunning(r)}>
                      {t("Run on folder…")}
                    </MenuItem>
                  </MenuContent>
                </Menu>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  aria-label={t("Delete the rule {name}", { name: r.name })}
                  onClick={() =>
                    confirm({
                      title: t("Delete the rule “{name}”?", { name: r.name }),
                      description: t("New mail is no longer sorted by it. Mail it already sorted stays where it is."),
                      confirmLabel: t("Delete rule"),
                      done: t("The rule “{name}” was deleted.", { name: r.name }),
                      run: async () => {
                        await mc.api.rules.remove(r.id);
                        mc.store.remove("rule", r.id);
                      },
                    })
                  }
                >
                  <Trash2 />
                </button>
              </div>
            </Row>
          ))}
        </Section>
      </StoreList>
      <ServerFilters />
      <RuleLimits load={ruleSettings} />
      {editing && <RuleEditor rule={editing === "new" || editing === "quickstep" ? null : editing} initial={editing === "quickstep" ? draftForQuickStep() : undefined} settings={ruleSettings.data} onClose={() => setEditing(null)} />}
      {running && <RunOnFolderDialog rule={running} onClose={() => setRunning(null)} />}
      {confirmDialog}
    </Page>
  );
}

// ───────────────────────────── splits ──

export function SplitSettings() {
  const mc = useMC();
  // Saved searches are splits too, but they live in the sidebar and are managed there.
  const splits = useSorted("split").filter((s) => s.placement !== "sidebar");
  const canSave = useHasCapability("savedSearches");
  const settings = useSingleton("settings");
  const updateSettings = useUpdateSettings();
  const [name, setName] = useState("");
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirm, confirmDialog] = useConfirm();
  const patch = (s: Split, change: { name?: string; enabled?: boolean; query?: string }) => mc.api.splits.update(s.id, change).then((next) => mc.store.upsert("split", next));
  const add = async () => {
    if (!name.trim() || !query.trim() || busy) return;
    setBusy(true);
    try {
      mc.store.upsert("split", await mc.api.splits.create({ name: name.trim(), query: query.trim(), enabled: true }));
      setName("");
      setQuery("");
    } catch (e) {
      toast.error(t("The tab wasn't added. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Page title={t("Split inbox")} description={t("Shows your Inbox as tabs, so people don't drown in newsletters and notifications.")}>
      <Section>
        <Row label={t("Split inbox")} description={settings.splitInbox ? t("On. Your Inbox shows the tabs below.") : t("Off. Your Inbox is one list.")}>
          <Switch checked={settings.splitInbox} onChange={(v) => void updateSettings({ account: { splitInbox: v } })} label={t("Split inbox")} />
        </Row>
      </Section>
      <StoreList>
        <Section title={t("Tabs")}>
          {splits.map((s) => (
            <Row
              key={s.id}
              label={s.builtin ? t(s.name) : <SavedInput className="input input-sm input-bare" value={s.name} required onSave={(v) => patch(s, { name: v })} ariaLabel={t("Tab name")} />}
              description={
                s.builtin ? (
                  t("Sorted automatically")
                ) : (
                  <SavedInput className="input input-sm input-bare input-mono" value={s.query ?? ""} required onSave={(v) => patch(s, { query: v })} ariaLabel={t("What goes into {name}", { name: s.name })} />
                )
              }
            >
              <div className="inline-controls">
                <Switch
                  checked={s.enabled}
                  onChange={(v) => {
                    mc.store.upsert("split", { ...s, enabled: v });
                    patch(s, { enabled: v }).catch((e: unknown) => {
                      mc.store.upsert("split", s);
                      toast.error(t("That wasn't saved. {reason}", { reason: errorText(e) }));
                    });
                  }}
                  label={t("Show the tab {name}", { name: s.name })}
                />
                {!s.builtin && canSave && (
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    aria-label={t("Show {name} in the sidebar instead", { name: s.name })}
                    title={t("Show in the sidebar instead")}
                    onClick={() =>
                      mc.api.splits.update(s.id, { placement: "sidebar" }).then(
                        (next) => {
                          mc.store.upsert("split", next);
                          toast(t("“{name}” is now a saved search in the sidebar.", { name: s.name }));
                        },
                        (e: unknown) => toast.error(t("That wasn't saved. {reason}", { reason: errorText(e) })),
                      )
                    }
                  >
                    <PanelLeft />
                  </button>
                )}
                {!s.builtin && (
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    aria-label={t("Delete the tab {name}", { name: s.name })}
                    onClick={() =>
                      confirm({
                        title: t("Delete the tab “{name}”?", { name: s.name }),
                        description: t("Only the tab is deleted. Its mail stays in your Inbox."),
                        confirmLabel: t("Delete tab"),
                        done: t("The tab “{name}” was deleted.", { name: s.name }),
                        run: async () => {
                          await mc.api.splits.remove(s.id);
                          mc.store.remove("split", s.id);
                        },
                      })
                    }
                  >
                    <Trash2 />
                  </button>
                )}
              </div>
            </Row>
          ))}
          <form
            className="set-row"
            onSubmit={(e) => {
              e.preventDefault();
              void add();
            }}
          >
            <input className="input input-sm" placeholder={t("Tab name")} value={name} onChange={(e) => setName(e.target.value)} aria-label={t("Tab name")} maxLength={40} />
            <input className="input input-sm input-mono" placeholder="from:@client.com" value={query} onChange={(e) => setQuery(e.target.value)} aria-label={t("What goes into the tab, written like a search")} spellCheck={false} />
            <button type="submit" className="btn btn-sm" disabled={!name.trim() || !query.trim() || busy}>
              {busy ? <Spinner size={12} /> : <Plus />} {t("Add tab")}
            </button>
          </form>
        </Section>
      </StoreList>
      {confirmDialog}
    </Page>
  );
}

// ───────────────────────────── templates ──

export function TemplateSettings() {
  const mc = useMC();
  const templates = useSorted("template");
  const [editing, setEditing] = useState<Template | "new" | null>(null);
  const [confirm, confirmDialog] = useConfirm();
  const previews = useMemo(() => new Map(templates.map((tp) => [tp.id, sanitizeHtml(tp.html).replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim().slice(0, 120)])), [templates]);
  // Fetch the editor while the page is read, so "New template" opens at once.
  useEffect(() => {
    void import("./RichEditors").catch(() => undefined);
  }, []);
  return (
    <Page
      title={t("Templates")}
      description={t("Text you send often. Type ; and the template's shortcut while writing to insert it.")}
      actions={
        <button type="button" className="btn btn-sm btn-primary" onClick={() => setEditing("new")}>
          <Plus /> {t("New template")}
        </button>
      }
    >
      <StoreList>
        <Section>
          {!templates.length && <Empty>{t("No templates yet.")}</Empty>}
          {templates.map((tp) => (
            <Row
              key={tp.id}
              label={
                <span className="inline-controls">
                  {tp.name} {tp.shortcut && <code className="chip mono">;{tp.shortcut}</code>}
                </span>
              }
              description={previews.get(tp.id)}
            >
              <div className="inline-controls">
                <button type="button" className="btn btn-sm btn-ghost" onClick={() => setEditing(tp)}>
                  {t("Edit")}
                </button>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  aria-label={t("Delete the template {name}", { name: tp.name })}
                  onClick={() =>
                    confirm({
                      title: t("Delete the template “{name}”?", { name: tp.name }),
                      description: t("Its text is gone for good. Messages you already wrote with it stay as they are."),
                      confirmLabel: t("Delete template"),
                      done: t("The template “{name}” was deleted.", { name: tp.name }),
                      run: async () => {
                        await mc.api.templates.remove(tp.id);
                        mc.store.remove("template", tp.id);
                      },
                    })
                  }
                >
                  <Trash2 />
                </button>
              </div>
            </Row>
          ))}
        </Section>
      </StoreList>
      {editing && (
        <Suspense
          fallback={
            <div className="set-row" aria-busy>
              <Spinner size={14} />
            </div>
          }
        >
          <TemplateEditor tpl={editing === "new" ? null : editing} onClose={() => setEditing(null)} />
        </Suspense>
      )}
      {confirmDialog}
    </Page>
  );
}

/** "font-family:x;font-size:12px" as a React style object. */
function styleOf(css: string): React.CSSProperties {
  const out: Record<string, string> = {};
  for (const decl of css.split(";")) {
    const i = decl.indexOf(":");
    if (i > 0) out[decl.slice(0, i).trim().replace(/-([a-z])/g, (_m, c: string) => c.toUpperCase())] = decl.slice(i + 1).trim();
  }
  return out;
}
