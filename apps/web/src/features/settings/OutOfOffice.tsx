import { ApiError } from "@postern/core";
import type { Mailbox, OutOfOffice } from "@postern/protocol";
import { Palmtree } from "lucide-react";
import { useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { toast } from "sonner";
import { useDateFormat, useSorted } from "../../app/hooks";
import { useEngine, useMC } from "../../app/session";
import { Spinner, Switch } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { currentLanguage, t } from "../../lib/i18n";
import { canGrant, startGrant } from "../mailboxes/grants";
import { Empty, HubOffline, LoadError, Page, savedToast, Section, useIsHubOfflineError, useLoad } from "./common";
import {
  activeOutOfOffice,
  contactsOnlyLabel,
  markOutOfOfficeLoaded,
  oooDraft,
  oooInput,
  oooProblems,
  outOfOfficeSnapshot,
  outOfOfficeStale,
  rememberOutOfOffice,
  subscribeOutOfOffice,
  viaText,
  type OooDraft,
} from "./outOfOfficeModel";

/** The Hub's 400 says "end: The end must be after the start": show the part after the field. */
function hubMessage(e: unknown): string {
  if (e instanceof ApiError && e.status === 400 && currentLanguage() === "en") return e.message.replace(/^[a-zA-Z.]+:\s*/, "");
  return errorText(e);
}

function OutOfOfficeForm({ mb, o, onSaved }: { mb: Mailbox; o: OutOfOffice; onSaved: (o: OutOfOffice) => void }) {
  const mc = useMC();
  const engine = useEngine();
  const [d, setD] = useState<OooDraft>(() => oooDraft(o));
  const [saving, setSaving] = useState(false);
  const [tried, setTried] = useState(false);
  useEffect(() => setD(oooDraft(o)), [o]);
  const problems = tried ? oooProblems(d) : {};
  const id = (f: string) => `ooo-${mb.id}-${f}`;
  const contacts = contactsOnlyLabel(o.via);

  const save = async (next: OooDraft = d) => {
    setTried(true);
    if (Object.keys(oooProblems(next)).length || saving) return;
    setSaving(true);
    try {
      const saved = await mc.api.mailboxes.setOutOfOffice(mb.id, oooInput(next, o.via));
      onSaved(saved);
      if (saved.needsPermission) toast.error(t("Nothing was changed: Postern needs your permission to change the settings of {email}.", { email: mb.email }));
      else savedToast(saved.enabled ? (saved.active ? t("Out of office is on.") : t("Out of office is set.")) : t("Out of office is off."));
    } catch (e) {
      toast.error(t("Out of office wasn't saved. {reason}", { reason: hubMessage(e) }));
    } finally {
      setSaving(false);
    }
  };

  if (o.needsPermission)
    return (
      <div className="set-row is-stack">
        <p className="hint">{t("{provider} needs your permission before Postern may change its out-of-office reply.", { provider: mb.providerLabel })}</p>
        {canGrant(mb, "mailSettings") && (
          <button type="button" className="btn btn-sm btn-primary ooo-grant" onClick={() => void startGrant(mc, engine, mb, "mailSettings")}>
            {t("Allow Postern to change mailbox settings")}
          </button>
        )}
      </div>
    );

  return (
    <form
      className="ooo-form"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div className="set-row">
        <div className="set-row-text">
          <label className="set-row-label" htmlFor={id("on")}>
            {t("Out of office")}
          </label>
          <span className="set-row-desc">{o.active ? t("Answering now.") : o.enabled ? t("Set, but outside its dates.") : t("Off.")}</span>
        </div>
        <Switch
          id={id("on")}
          checked={d.enabled}
          onChange={(enabled) => {
            const next = { ...d, enabled };
            setD(next);
            // Turning it off saves at once; turning it on waits for the message.
            if (!enabled) void save(next);
          }}
        />
      </div>
      {d.enabled && (
        <div className="set-row is-stack ooo-fields">
          <div className="ooo-dates">
            <div className="field">
              <label htmlFor={id("start")}>{t("Start (optional)")}</label>
              <input id={id("start")} type="datetime-local" className="input input-sm" value={d.start} onChange={(e) => setD({ ...d, start: e.target.value })} />
            </div>
            <div className="field">
              <label htmlFor={id("end")}>{t("End (optional)")}</label>
              <input id={id("end")} type="datetime-local" className="input input-sm" value={d.end} min={d.start || undefined} aria-invalid={problems.end ? true : undefined} onChange={(e) => setD({ ...d, end: e.target.value })} />
              {problems.end && <p className="error-text">{problems.end}</p>}
            </div>
          </div>
          <p className="hint">{t("Without a start it begins now; without an end it runs until you turn it off.")}</p>
          {o.via !== "graph" && (
            <div className="field">
              <label htmlFor={id("subject")}>{t("Subject")}</label>
              <input id={id("subject")} className="input input-sm" value={d.subject} placeholder={t("Re: and the subject of their message")} onChange={(e) => setD({ ...d, subject: e.target.value })} aria-invalid={problems.subject ? true : undefined} />
              {problems.subject && <p className="error-text">{problems.subject}</p>}
            </div>
          )}
          <div className="field">
            <label htmlFor={id("message")}>{t("Message")}</label>
            <textarea id={id("message")} className="textarea" rows={5} value={d.message} placeholder={t("Thanks for your message. I'm away until Monday and will answer when I'm back.")} onChange={(e) => setD({ ...d, message: e.target.value })} aria-invalid={problems.message ? true : undefined} />
            {problems.message && <p className="error-text">{problems.message}</p>}
          </div>
          {o.via === "graph" && (
            <div className="field">
              <label htmlFor={id("external")}>{t("Message for people outside your organisation (optional)")}</label>
              <textarea id={id("external")} className="textarea" rows={3} value={d.externalMessage} placeholder={t("Empty: the same message for everyone")} onChange={(e) => setD({ ...d, externalMessage: e.target.value })} />
            </div>
          )}
          {contacts && (
            <label className="check-row">
              <input type="checkbox" className="checkbox" checked={d.contactsOnly} onChange={(e) => setD({ ...d, contactsOnly: e.target.checked })} /> {contacts}
            </label>
          )}
          <div className="ooo-actions">
            <button type="submit" className="btn btn-sm btn-primary" disabled={saving}>
              {saving ? <Spinner size={12} /> : null} {t("Save")}
            </button>
          </div>
        </div>
      )}
      <div className="set-row ooo-via">
        <span className="hint">{viaText(o.via)}</span>
      </div>
      {o.error && <p className="hint tone-error ooo-error">{o.error}</p>}
    </form>
  );
}

function MailboxOutOfOffice({ mb }: { mb: Mailbox }) {
  const mc = useMC();
  const hubAway = useIsHubOfflineError();
  const load = useLoad(() => mc.api.mailboxes.outOfOffice(mb.id), [mc, mb.id, mb.mailSettings]);
  useEffect(() => {
    if (load.data) rememberOutOfOffice(mb.id, load.data);
  }, [load.data, mb.id]);
  return (
    <Section title={mb.email}>
      {load.error && load.data === null ? (
        hubAway(load.error) ? (
          <HubOffline onRetry={load.reload} />
        ) : (
          <LoadError what={t("the out-of-office settings")} error={load.error} onRetry={load.reload} />
        )
      ) : !load.data ? (
        <div className="set-row" aria-busy>
          <Spinner size={14} />
        </div>
      ) : (
        <OutOfOfficeForm
          mb={mb}
          o={load.data}
          onSaved={(o) => {
            load.setData(() => o);
            rememberOutOfOffice(mb.id, o);
          }}
        />
      )}
    </Section>
  );
}

/** Settings → Out of office: every mailbox, each with its own reply. */
export function OutOfOfficeSettings() {
  const mailboxes = useSorted("mailbox");
  // /settings/out-of-office#ooo-<mailbox id> (from a mailbox's settings) scrolls to that mailbox.
  useEffect(() => {
    const id = location.hash.slice(1);
    if (id) requestAnimationFrame(() => document.getElementById(id)?.scrollIntoView({ block: "start" }));
  }, []);
  return (
    <Page title={t("Out of office")} description={t("An automatic reply for people who write while you are away, per mailbox. It runs at your mail provider where it can, so it works while your devices are off.")}>
      {!mailboxes.length && (
        <Section>
          <Empty>{t("Add a mailbox first.")}</Empty>
        </Section>
      )}
      {mailboxes.map((mb) => (
        <div key={mb.id} id={`ooo-${mb.id}`}>
          <MailboxOutOfOffice mb={mb} />
        </div>
      ))}
    </Page>
  );
}

// ───────────────────────────── the banner in the mail list ──

function useOutOfOfficeState(): ReadonlyMap<string, OutOfOffice> {
  return useSyncExternalStore(subscribeOutOfOffice, outOfOfficeSnapshot, outOfOfficeSnapshot);
}

/** "Out of office is on for me@example.com until 9 Jan" with Turn off; above the mail list while one is answering. */
export function OutOfOfficeBanner() {
  const mc = useMC();
  const mailboxes = useSorted("mailbox");
  const fmt = useDateFormat();
  const map = useOutOfOfficeState();
  const [busy, setBusy] = useState(false);
  const ids = mailboxes.map((m) => m.id).join(",");
  useEffect(() => {
    if (!ids || !outOfOfficeStale()) return;
    markOutOfOfficeLoaded();
    for (const mb of mailboxes) {
      mc.api.mailboxes
        .outOfOffice(mb.id)
        .then((o) => rememberOutOfOffice(mb.id, o))
        .catch(() => undefined); // older Hubs, Hub away: no banner
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mc, ids]);
  const active = useMemo(() => activeOutOfOffice(mailboxes, map), [mailboxes, map]);
  if (!active.length) return null;
  const turnOff = async () => {
    setBusy(true);
    try {
      for (const { mailbox } of active) {
        const o = map.get(mailbox.id)!;
        const saved = await mc.api.mailboxes.setOutOfOffice(mailbox.id, { enabled: false, start: o.start, end: o.end, subject: o.subject, message: o.message, externalMessage: o.externalMessage, contactsOnly: o.contactsOnly });
        rememberOutOfOffice(mailbox.id, saved);
      }
      toast(t("Out of office is off."));
    } catch (e) {
      toast.error(t("Out of office wasn't turned off. {reason}", { reason: hubMessage(e) }));
    } finally {
      setBusy(false);
    }
  };
  const first = active[0]!;
  const text =
    active.length > 1
      ? t("Out of office is on for {n} mailboxes", { n: active.length })
      : first.until
        ? t("Out of office is on for {email} until {date}", { email: first.mailbox.email, date: fmt.list(first.until) })
        : t("Out of office is on for {email}", { email: first.mailbox.email });
  return (
    <div className="ooo-banner" role="status">
      <Palmtree aria-hidden />
      <span>{text}</span>
      <button type="button" className="ooo-banner-action" onClick={() => void turnOff()} disabled={busy}>
        {busy ? <Spinner size={12} /> : null} {t("Turn off")}
      </button>
    </div>
  );
}
