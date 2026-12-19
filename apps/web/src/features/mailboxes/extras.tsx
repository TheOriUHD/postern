import { formatRelative, isValidEmail } from "@postern/core";
import type { DiscoveredAlias, Mailbox, MailboxExtra } from "@postern/protocol";
import { Check, Plus, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { useNavigate } from "react-router";
import { toast } from "sonner";
import { useCollection, useHasCapability } from "../../app/hooks";
import { openExternal, providerSignInInBrowser } from "../../app/client";
import { useEngine, useMC } from "../../app/session";
import { EXTRAS_KEY } from "../../app/ui";
import { Dialog, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { getLocale, N_, plural, t } from "../../lib/i18n";

/**
 * Optional provider access per mailbox (Mailbox.extras): contacts, cloud links for large files,
 * Microsoft shared mailboxes. Asking for more is a new sign-in at Google or Microsoft
 * (POST /mailboxes/oauth/start with `extras`), started from Settings and from the composer.
 */


const ORDER: MailboxExtra[] = ["contacts", "cloudFiles", "sharedMailboxes"];

export function extraLabel(mb: Pick<Mailbox, "provider">, x: MailboxExtra): string {
  if (x === "contacts") return t("Contacts (read only)");
  if (x === "sharedMailboxes") return t("Shared mailboxes");
  return mb.provider === "gmail" ? t("Google Drive links for large files") : t("OneDrive links for large files");
}

/** "Allow OneDrive links…" / "Allow Google Drive links…" */
export function allowCloudLabel(mb: Pick<Mailbox, "provider">): string {
  return mb.provider === "gmail" ? t("Allow Google Drive links…") : t("Allow OneDrive links…");
}

export const canAsk = (mb: Mailbox, x: MailboxExtra) => !!mb.extras?.available.includes(x) && !mb.extras.granted.includes(x);
export const hasExtra = (mb: Mailbox | undefined, x: MailboxExtra) => !!mb?.extras?.granted.includes(x);

/**
 * Starts the sign-in that adds `extra` to a mailbox's access (everything already granted is
 * asked for again, so nothing is lost). Same way the app re-authenticates OAuth mailboxes.
 */
export function useAskForExtra() {
  const mc = useMC();
  const engine = useEngine();
  const navigate = useNavigate();
  return useCallback(
    async (mb: Mailbox, extra: MailboxExtra) => {
      if (mb.provider !== "gmail" && mb.provider !== "microsoft") return;
      const extras = [...new Set([...(mb.extras?.granted ?? []), extra])];
      try {
        const r = await mc.api.mailboxes.oauthStart({ provider: mb.provider, mailboxId: mb.id, loginHint: mb.email, returnTo: location.pathname, extras });
        try {
          sessionStorage.setItem(EXTRAS_KEY, mb.id);
        } catch {
          /* private mode */
        }
        if (r.authUrl.startsWith("/")) navigate(r.authUrl);
        else if (providerSignInInBrowser(engine)) {
          openExternal(r.authUrl);
          toast(t("Finish signing in to {provider} in your browser.", { provider: mb.providerLabel }));
        } else location.assign(r.authUrl);
      } catch (e) {
        toast.error(t("Couldn't ask {provider} for access. {reason}", { provider: mb.providerLabel, reason: errorText(e) }));
      }
    },
    [mc, engine, navigate],
  );
}

/** Settings ▸ Mailboxes: "More access" for one mailbox. Nothing on Hubs or providers without it. */
export function MoreAccess({ mb }: { mb: Mailbox }) {
  const mc = useMC();
  const ask = useAskForExtra();
  const providerContacts = useHasCapability("providerContacts");
  const cloudLinks = useHasCapability("cloudLinks");
  const shared = useHasCapability("sharedMailboxes");
  const [syncing, setSyncing] = useState(false);
  const [adding, setAdding] = useState(false);
  const offered = ORDER.filter((x) => mb.extras?.available.includes(x) && (x === "contacts" ? providerContacts : x === "cloudFiles" ? cloudLinks : shared));
  if (!offered.length || mb.sharedVia) return null;
  const sync = async () => {
    setSyncing(true);
    try {
      await mc.api.mailboxes.syncContacts(mb.id);
      toast(t("Contacts of {email} are synced.", { email: mb.email }));
    } catch (e) {
      toast.error(t("Contacts weren't synced. {reason}", { reason: errorText(e) }));
    } finally {
      setSyncing(false);
    }
  };
  const company = mb.provider === "gmail" ? "Google" : mb.provider === "microsoft" ? "Microsoft" : mb.providerLabel;
  return (
    <div className="more-access">
      <div className="more-access-title">{t("More access")}</div>
      {offered.map((x) => {
        const on = hasExtra(mb, x);
        const oauth = mb.provider === "gmail" || mb.provider === "microsoft";
        return (
          <div key={x} className="more-access-row">
            <div className="more-access-text">
              <div className="more-access-label">{extraLabel(mb, x)}</div>
              {on && x === "contacts" && mb.contacts && (
                <div className="more-access-desc">
                  {plural(mb.contacts.count, "{n} contact", "{n} contacts")}
                  {mb.contacts.syncedAt ? ` · ${t("synced {when}", { when: formatRelative(mb.contacts.syncedAt, { locale: getLocale() }) })}` : ""}
                  {mb.contacts.error ? ` · ${mb.contacts.error}` : ""}
                </div>
              )}
            </div>
            {on ? (
              <span className="more-access-on">
                <Check aria-hidden /> {t("On")}
              </span>
            ) : oauth ? (
              <button type="button" className="btn btn-sm" onClick={() => void ask(mb, x)}>
                {t("Allow…")}
              </button>
            ) : (
              <span className="more-access-desc">{t("Not found for this mailbox")}</span>
            )}
            {on && x === "contacts" && (
              <button type="button" className="btn btn-sm btn-ghost" onClick={() => void sync()} disabled={syncing}>
                {syncing ? <Spinner size={12} /> : <RefreshCw aria-hidden />} {t("Sync now")}
              </button>
            )}
            {on && x === "sharedMailboxes" && mb.provider === "microsoft" && (
              <button type="button" className="btn btn-sm btn-ghost" onClick={() => setAdding(true)}>
                <Plus aria-hidden /> {t("Add shared mailbox…")}
              </button>
            )}
          </div>
        );
      })}
      <div className="more-access-foot">{t("Postern asks {company} for this access only when you turn it on.", { company })}</div>
      {adding && <AddSharedMailbox parent={mb} onClose={() => setAdding(false)} />}
    </div>
  );
}

/** "Add shared mailbox…": the address (and a name) of a Microsoft shared or delegated mailbox. */
export function AddSharedMailbox({ parent, onClose }: { parent: Mailbox; onClose: () => void }) {
  const mc = useMC();
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async () => {
    if (busy) return;
    if (!isValidEmail(email.trim())) {
      setError(t("Enter a full email address, for example name@example.com."));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const mb = await mc.api.mailboxes.addShared(parent.id, { email: email.trim(), displayName: name.trim() || undefined });
      mc.store.upsert("mailbox", mb);
      toast(t("{email} was added.", { email: mb.email }));
      onClose();
    } catch (e) {
      setError(errorText(e));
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
      title={t("Add shared mailbox")}
      description={t("A shared mailbox or a colleague's mailbox you have access to. It uses the sign-in of {email}.", { email: parent.email })}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t("Cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || !email.trim()}>
            {busy ? <Spinner size={12} /> : null} {t("Add mailbox")}
          </button>
        </>
      }
    >
      <div className="field">
        <label htmlFor="shared-email">{t("Address")}</label>
        <input id="shared-email" className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoFocus autoComplete="off" placeholder={t("sales@example.com")} />
      </div>
      <div className="field">
        <label htmlFor="shared-name">{t("Name (optional)")}</label>
        <input id="shared-name" className="input" value={name} onChange={(e) => setName(e.target.value)} autoComplete="off" />
      </div>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
    </Dialog>
  );
}

/** "Shared · via {email}" under a shared mailbox; nothing for an ordinary one. */
export function SharedVia({ mb }: { mb: Mailbox }) {
  const mailboxes = useCollection("mailbox");
  if (!mb.sharedVia) return null;
  return <div className="mb-card-shared">{t("Shared · via {email}", { email: mailboxes.get(mb.sharedVia)?.email ?? "" })}</div>;
}

/** How an identity appears in From pickers: "Ana <ana@…>", "Sales <sales@…> (on behalf)". */
export function identityLabel(i: { name: string; email: string; delegation?: "sendAs" | "onBehalf" }): string {
  const base = i.name ? `${i.name} <${i.email}>` : i.email;
  return i.delegation === "onBehalf" ? `${base} ${t("(on behalf)")}` : base;
}

/** Identities ▸ "Find addresses…": the send-as addresses the provider knows for a mailbox. */
export function FindAddresses({ mb, onClose }: { mb: Mailbox; onClose: () => void }) {
  const mc = useMC();
  const [state, setState] = useState<{ aliases: DiscoveredAlias[]; supported: boolean } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    mc.api.mailboxes.aliases(mb.id).then(
      (r) => live && setState(r),
      (e: unknown) => live && setError(errorText(e)),
    );
    return () => {
      live = false;
    };
  }, [mc, mb.id]);
  const add = async (a: DiscoveredAlias) => {
    setBusy(a.email);
    try {
      const i = await mc.api.identities.create({ mailboxId: mb.id, email: a.email, name: a.name || mb.displayName, signatureHtml: "", isDefault: false });
      mc.store.upsert("identity", i);
      setState((s) => (s ? { ...s, aliases: s.aliases.map((x) => (x.email === a.email ? { ...x, hasIdentity: true } : x)) } : s));
      toast(t("{email} was added.", { email: i.email }));
    } catch (e) {
      toast.error(t("The address wasn't added. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(null);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={t("Addresses of {email}", { email: mb.email })}
      footer={
        <button type="button" className="btn" onClick={onClose}>
          {t("Done")}
        </button>
      }
    >
      {!state && !error && <Spinner label={t("Looking for addresses")} />}
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      {state && !state.supported && <p className="hint">{t("This provider doesn't list extra addresses. Add one by hand.")}</p>}
      {state?.supported && (
        <ul className="alias-list">
          {state.aliases.map((a) => (
            <li key={a.email} className="alias-row">
              <div className="alias-text">
                <div className="alias-email">{a.name ? `${a.name} <${a.email}>` : a.email}</div>
                {!a.verified && <div className="alias-note">{t("Not verified by the provider")}</div>}
              </div>
              {a.hasIdentity ? (
                <span className="alias-state">
                  <Check aria-hidden /> {a.primary ? t(ALIAS_PRIMARY) : t("Added")}
                </span>
              ) : (
                <button type="button" className="btn btn-sm" onClick={() => void add(a)} disabled={busy === a.email}>
                  {busy === a.email ? <Spinner size={12} /> : <Plus aria-hidden />} {t("Add")}
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  );
}

const ALIAS_PRIMARY = N_("Main address");
