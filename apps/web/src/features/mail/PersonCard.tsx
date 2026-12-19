import { formatBytes } from "@postern/core";
import type { Address, Contact, PersonCard as Card } from "@postern/protocol";
import { Ban, Copy, Crown, ExternalLink, FileText, Mail, Phone } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { useCollection, useDateFormat, useHasCapability, useMyEmails } from "../../app/hooks";
import { useMC } from "../../app/session";
import { useMailRoute } from "../../app/ui";
import { Avatar, Popover, Spinner } from "../../components/ui";
import { copyWithToast } from "../../lib/clipboard";
import { errorText } from "../../lib/errors";
import { getLocale, N_, t } from "../../lib/i18n";
import { openCompose } from "../compose/store";
import { DownloadLink } from "./Attachments";

/**
 * The person card: who someone is (address book and mail), how to reach them, what you wrote
 * about lately. Opened from a name or address in the message view. Uses GET /contacts/lookup
 * (capability "providerContacts"); older Hubs: the contact from autocomplete and GET /contacts/{id}.
 */

const SOURCE_LABELS: Record<NonNullable<Contact["sources"]>[number], string> = {
  google: N_("From your Google contacts"),
  microsoft: N_("From your Microsoft contacts"),
  carddav: N_("From CardDAV"),
  mail: N_("Collected from mail"),
};

/** "1990-04-02" → "April 2, 1990"; "--04-02" → "April 2". */
export function formatBirthday(b: string, locale = getLocale()): string {
  const m = /^(?:(\d{4})|--)-?(\d{2})-(\d{2})$/.exec(b);
  if (!m) return b;
  const year = m[1] ? Number(m[1]) : 2000;
  const d = new Date(year, Number(m[2]) - 1, Number(m[3]));
  return d.toLocaleDateString(locale, m[1] ? { year: "numeric", month: "long", day: "numeric" } : { month: "long", day: "numeric" });
}

async function loadCard(mc: ReturnType<typeof useMC>, email: string, lookup: boolean, signal: AbortSignal): Promise<Card | null> {
  if (lookup) {
    try {
      return await mc.api.contacts.lookup(email, signal);
    } catch (e) {
      if ((e as { status?: number }).status === 404) return null;
      throw e;
    }
  }
  const e = email.toLowerCase();
  const found = (await mc.api.contacts.list({ q: email, limit: 5 }, signal)).contacts.find((c) => c.emails.some((x) => x.toLowerCase() === e));
  return found ? await mc.api.contacts.get(found.id) : null;
}

export function PersonCardBody({ address, onDone }: { address: Address; onDone?: () => void }) {
  const mc = useMC();
  const route = useMailRoute();
  const fmt = useDateFormat();
  const me = useMyEmails();
  const lookup = useHasCapability("providerContacts");
  const contacts = useCollection("contact");
  const [card, setCard] = useState<Card | null | undefined>(undefined);
  const [error, setError] = useState<unknown>(null);
  useEffect(() => {
    const ctrl = new AbortController();
    loadCard(mc, address.email, lookup, ctrl.signal).then(
      (c) => setCard(c),
      (e: unknown) => {
        if (!ctrl.signal.aborted) setError(e);
      },
    );
    return () => ctrl.abort();
  }, [mc, address.email, lookup]);

  // VIP / blocked change in the store (here or elsewhere): show the newest.
  const contact = card ? (contacts.get(card.contact.id) ?? card.contact) : null;
  const name = contact?.name || address.name || address.email;
  const mine = me.includes(address.email.toLowerCase());
  const emails = contact?.emails.length ? contact.emails : [address.email];

  const write = (email: string) => {
    openCompose({ initial: { to: [{ name: contact?.name || address.name, email }] } });
    onDone?.();
  };
  const patch = async (change: { vip?: boolean; blocked?: boolean }) => {
    if (!contact) return;
    try {
      const next = await mc.api.contacts.update(contact.id, change);
      mc.store.upsert("contact", next);
      setCard((c) => (c ? { ...c, contact: next } : c));
      if (change.vip !== undefined) toast(change.vip ? t("{name} is a VIP now.", { name }) : t("{name} is no longer a VIP.", { name }));
      if (change.blocked !== undefined) toast(change.blocked ? t("{name} is blocked.", { name }) : t("{name} is no longer blocked.", { name }));
    } catch (e) {
      toast.error(t("That wasn't saved. {reason}", { reason: errorText(e) }));
    }
  };

  const sub = [contact?.jobTitle, contact?.company].filter(Boolean).join(" · ");
  return (
    <div className="person-card" role="group" aria-label={t("About {name}", { name })}>
      <div className="person-head">
        <Avatar address={{ name, email: address.email }} size={44} vip={!!contact?.vip} />
        <div>
          <div className="person-name">{name}</div>
          {sub && <div className="person-sub">{sub}</div>}
        </div>
      </div>
      <div className="person-actions">
        <button type="button" className="btn btn-sm btn-primary" onClick={() => write(emails[0]!)}>
          <Mail aria-hidden /> {t("New message")}
        </button>
        {contact && !mine && (
          <button type="button" className="btn btn-sm" aria-pressed={contact.vip} onClick={() => void patch({ vip: !contact.vip })}>
            <Crown aria-hidden /> {contact.vip ? t("Remove from VIPs") : t("VIP")}
          </button>
        )}
        {contact && !mine && (
          <button type="button" className="btn btn-sm btn-ghost" onClick={() => void patch({ blocked: !contact.blocked })}>
            <Ban aria-hidden /> {contact.blocked ? t("Unblock") : t("Block")}
          </button>
        )}
      </div>

      <Section title={t("Email")}>
        {emails.map((e) => (
          <div key={e} className="person-line">
            <button type="button" className="person-link" onClick={() => write(e)} title={t("New message to {email}", { email: e })}>
              {e}
            </button>
            <button type="button" className="icon-btn icon-btn-sm" aria-label={t("Copy {email}", { email: e })} onClick={() => void copyWithToast(e, t("Address copied"))}>
              <Copy aria-hidden />
            </button>
          </div>
        ))}
      </Section>

      {card === undefined && !error && <Spinner size={14} label={t("Loading")} />}
      {error ? <p className="hint">{t("Couldn't load more about {name}. {reason}", { name, reason: errorText(error) })}</p> : null}

      {!!contact?.phones?.length && (
        <Section title={t("Phone numbers")}>
          {contact.phones.map((p, i) => (
            <div key={i} className="person-line">
              {p.label && <span className="person-label">{p.label}</span>}
              <a className="person-link" href={`tel:${p.number.replace(/[^\d+]/g, "")}`}>
                <Phone aria-hidden size={12} /> {p.number}
              </a>
            </div>
          ))}
        </Section>
      )}
      {!!contact?.addresses?.length && (
        <Section title={t("Address")}>
          {contact.addresses.map((a, i) => (
            <div key={i} className="person-line">
              {a.label && <span className="person-label">{a.label}</span>}
              <span>{a.text}</span>
            </div>
          ))}
        </Section>
      )}
      {contact?.birthday && (
        <Section title={t("Birthday")}>
          <div className="person-line">
            <span>{formatBirthday(contact.birthday)}</span>
          </div>
        </Section>
      )}
      {(!!contact?.sources?.length || contact?.webUrl) && (
        <div className="person-section person-sources">
          {contact?.sources?.map((s) => <div key={s}>{t(SOURCE_LABELS[s])}</div>)}
          {contact?.webUrl && (
            <a className="person-link" href={contact.webUrl} target="_blank" rel="noopener noreferrer">
              <ExternalLink aria-hidden size={12} /> {/google\./.test(contact.webUrl) ? t("Open in Google Contacts") : t("Open in your address book")}
            </a>
          )}
        </div>
      )}
      {!!card?.recentThreads.length && (
        <Section title={t("Recent conversations")}>
          {card.recentThreads.slice(0, 5).map((th) => (
            <div key={th.id} className="person-line">
              <button
                type="button"
                className="person-link"
                onClick={() => {
                  route.openThread(th.id);
                  onDone?.();
                }}
              >
                {th.subject || t("(no subject)")}
              </button>
              <span className="person-label tabular">{fmt.list(th.lastMessageAt)}</span>
            </div>
          ))}
        </Section>
      )}
      {!!card?.recentFiles?.length && (
        <Section title={t("Recent files")}>
          {card.recentFiles.slice(0, 6).map((f) => (
            <div key={`${f.messageId}:${f.attachment.id}`} className="person-line">
              <FileText aria-hidden size={13} />
              <DownloadLink a={f.attachment} className="person-link" label={f.fromMe ? t("Download {name}, which you sent", { name: f.attachment.filename }) : t("Download {name}", { name: f.attachment.filename })}>
                {f.attachment.filename}
              </DownloadLink>
              <span className="person-label tabular">{formatBytes(f.attachment.size)}</span>
            </div>
          ))}
        </Section>
      )}
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="person-section">
      <div className="person-section-title">{title}</div>
      {children}
    </div>
  );
}

/** A name or address that opens the person card. */
export function PersonTrigger({ address, children, className }: { address: Address; children: ReactNode; className?: string }) {
  const [open, setOpen] = useState(false);
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      align="start"
      trigger={
        <button type="button" className={className ? `addr-person ${className}` : "addr-person"} aria-label={t("About {name}", { name: address.name || address.email })}>
          {children}
        </button>
      }
    >
      {open && <PersonCardBody address={address} onDone={() => setOpen(false)} />}
    </Popover>
  );
}
