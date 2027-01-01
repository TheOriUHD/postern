import { displayName } from "@postern/core";
import type { OutboxItem } from "@postern/protocol";
import { CircleAlert, Clock, Pencil, Send, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { toast } from "sonner";
import { useCollection, useConnection, useDateFormat, useHubOffline } from "../../app/hooks";
import { useMC } from "../../app/session";
import { useConfirm } from "../../components/confirm";
import { IconButton, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { outboxOwnerNote } from "../../lib/hubStatus";
import { inSentence, plural, t } from "../../lib/i18n";
import { discardDraft } from "../compose/actions";
import { openCompose } from "../compose/store";
import { SearchBar } from "./SearchBar";
import { outboxRows } from "./sidebarModel";
import { PhoneComposeButton, SidebarButton } from "./ThreadList";

function Head({ title, sub }: { title: string; sub?: string }) {
  return (
    <header className="list-head drag-region">
      <div className="list-search-row">
        <SidebarButton />
        <SearchBar />
        <PhoneComposeButton />
      </div>
      <div className="list-title-row">
        <div className="list-heading">
          <h1 className="list-title">{title}</h1>
          {sub && <span className="list-sub tabular">{sub}</span>}
        </div>
      </div>
    </header>
  );
}

function Loading() {
  return (
    <div className="list-skeleton" aria-busy="true" aria-label={t("Loading")}>
      {Array.from({ length: 4 }, (_, i) => (
        <div key={i} className="skeleton-row" style={{ height: 74 }}>
          <div className="skeleton" style={{ width: `${35 + i * 9}%`, height: 11 }} />
          <div className="skeleton" style={{ width: `${60 + i * 7}%`, height: 11 }} />
        </div>
      ))}
    </div>
  );
}

export function DraftsList() {
  const mc = useMC();
  const conn = useConnection();
  const drafts = useCollection("draft");
  const identities = useCollection("identity");
  const mailboxes = useCollection("mailbox");
  const fmt = useDateFormat();
  const list = useMemo(() => [...drafts.values()].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt)), [drafts]);
  // Right after signing in nothing has arrived yet: that is not "no drafts".
  const ready = list.length > 0 || !!conn.lastSyncAt || mailboxes.size > 0;
  return (
    <section className="list-pane is-wide" aria-label={t("Drafts")}>
      <Head title={t("Drafts")} sub={list.length ? plural(list.length, "{n} draft", "{n} drafts") : undefined} />
      <div className="list-scroll" role="list">
        {!ready && <Loading />}
        {ready && !list.length && (
          <div className="empty">
            <h2 className="empty-title display">{t("No drafts")}</h2>
            <p className="empty-body">{t("Drafts save as you type and follow you to every device.")}</p>
          </div>
        )}
        {list.map((d) => {
          const ident = d.identityId ? identities.get(d.identityId) : undefined;
          const color = ident ? mailboxes.get(ident.mailboxId)?.color : undefined;
          const to = d.to.map((a) => displayName(a)).join(", ");
          const open = () => openCompose({ draftId: d.id, threadId: d.threadId });
          return (
            <div key={d.id} className="row-wrap local-wrap" role="listitem">
              <div className="row local-row">
                <span className="spine">{color && <span style={{ background: color }} />}</span>
                <button type="button" className="row-main local-open" onClick={open} aria-label={t("Edit the draft {subject}", { subject: d.subject || t("(no subject)") })}>
                  <span className="row-line1">
                    <span className="row-draft">{t("Draft")}</span>
                    <span className="row-sender">
                      <span className="row-sender-name">{to || t("No recipients yet")}</span>
                    </span>
                  </span>
                  <span className="row-subject">{d.subject || t("(no subject)")}</span>
                  <span className="row-line3">
                    <span className="row-snippet">{(d.plainText ? (d.text ?? "") : d.html.replace(/<[^>]+>/g, " ").replace(/&nbsp;/g, " ")).replace(/\s+/g, " ").trim().slice(0, 140)}</span>
                  </span>
                </button>
                <div className="row-actions-static">
                  {/* The date sits on the button's line, as in Scheduled. */}
                  <time className="row-time tabular outbox-when" dateTime={d.updatedAt}>
                    {fmt.list(d.updatedAt)}
                  </time>
                  <IconButton size="sm" label={t("Delete draft")} onClick={() => discardDraft(d, mc)}>
                    <Trash2 />
                  </IconButton>
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}

/** A reason that another sentence can follow. */
const sentence = (s: string) => (/[.!?…]$/.test(s.trim()) ? s.trim() : `${s.trim()}.`);

function OutboxRow({ o, hubOffline }: { o: OutboxItem; hubOffline: boolean }) {
  const mc = useMC();
  const fmt = useDateFormat();
  const [busy, setBusy] = useState<"send" | "edit" | null>(null);
  const [confirm, confirmDialog] = useConfirm();
  const failed = o.status === "failed";
  const note = outboxOwnerNote(o, hubOffline);
  // Waiting with an error: it was already tried.
  const tried = !failed && !!o.error;
  const send = () => {
    setBusy("send");
    void mc.api.outbox
      .sendNow(o.id)
      .then((i) => {
        mc.store.upsert("outbox", i);
        toast(t("Sending “{subject}”", { subject: o.subject || t("(no subject)") }), { id: `outbox-${o.id}` });
      })
      .catch((e: unknown) => toast.error(t("Couldn't send it. {reason}", { reason: errorText(e) }), { id: `outbox-${o.id}` }))
      .finally(() => setBusy(null));
  };
  const sendNow = () => {
    if (failed && o.maybeSent) confirm({ title: t("It may already have been delivered. Send it again?"), confirmLabel: t("Send again"), danger: false, run: send });
    else send();
  };
  const edit = () => {
    setBusy("edit");
    void mc.api.outbox
      .cancel(o.id)
      .then((d) => {
        mc.store.upsert("outbox", { ...o, status: "canceled" });
        if (d) {
          mc.store.upsert("draft", d);
          openCompose({ draftId: d.id });
        }
      })
      .catch((e: unknown) => toast.error(t("Couldn't stop it. {reason}", { reason: errorText(e) })))
      .finally(() => setBusy(null));
  };
  return (
    <div className="row-wrap local-wrap" role="listitem">
      <div className={failed ? "row local-row is-failed" : "row local-row"}>
        <span className="spine" />
        <div className="row-main">
          <div className="row-line1">
            {failed ? (
              <span className="row-failed">
                <CircleAlert aria-hidden /> {t("Not sent")}
              </span>
            ) : (
              <Clock className="row-icon" aria-hidden />
            )}
            <span className="row-sender">
              <span className="row-sender-name">{o.to.map((a) => displayName(a)).join(", ") || t("No recipients")}</span>
            </span>
          </div>
          <div className="row-subject">{o.subject || t("(no subject)")}</div>
          {failed && <div className="row-line3 error-text">{errorText(o.error, t("Your mail provider didn't accept it."))}</div>}
          {tried && (
            <div className="row-line3 outbox-tried">
              {t("Not sent yet: {reason} Trying again {time}.", { reason: sentence(errorText(o.error, t("Your mail provider didn't accept it."))), time: inSentence(fmt.future(o.sendAt)) })}
            </div>
          )}
          {note && <div className="row-line3 owner-note">{note}</div>}
        </div>
        <div className="row-actions-static">
          <span className="row-time is-snoozed tabular outbox-when">{failed ? fmt.list(o.sendAt) : fmt.future(o.sendAt)}</span>
          <button type="button" className="btn btn-sm" onClick={sendNow} disabled={!!busy}>
            {busy === "send" ? <Spinner size={12} /> : <Send aria-hidden />} {failed ? t("Try again") : t("Send now")}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-ghost"
            disabled={!!busy}
            onClick={() =>
              failed
                ? edit()
                : confirm({
                    title: t("Stop sending this message?"),
                    description: t("It goes back to Drafts, where you can change it and send it again."),
                    confirmLabel: t("Stop and edit"),
                    danger: false,
                    run: edit,
                  })
            }
          >
            {busy === "edit" ? <Spinner size={12} /> : <Pencil aria-hidden />} {failed ? t("Edit") : t("Stop and edit")}
          </button>
        </div>
      </div>
      {confirmDialog}
    </div>
  );
}

export function ScheduledList() {
  const outbox = useCollection("outbox");
  const conn = useConnection();
  const hubOffline = useHubOffline();
  const { failed, scheduled } = useMemo(() => outboxRows(outbox.values()), [outbox]);
  const n = failed.length + scheduled.length;
  const ready = n > 0 || !!conn.lastSyncAt;
  return (
    <section className="list-pane is-wide" aria-label={t("Scheduled")}>
      <Head title={t("Scheduled")} sub={n ? plural(n, "{n} message", "{n} messages") : undefined} />
      <div className="list-scroll" role="list">
        {!ready && <Loading />}
        {ready && !n && (
          <div className="empty">
            <h2 className="empty-title display">{t("Nothing scheduled")}</h2>
            <p className="empty-body">{t("Use Send later in the composer. It goes out on time, even when your devices are off.")}</p>
          </div>
        )}
        {failed.length > 0 && (
          <div className="banner banner-danger local-banner" role="alert">
            <CircleAlert aria-hidden />
            <div className="banner-body">{plural(failed.length, "{n} message couldn't be sent. Try again, or edit it and send it again.", "{n} messages couldn't be sent. Try again, or edit them and send them again.")}</div>
          </div>
        )}
        {failed.map((o) => (
          <OutboxRow key={o.id} o={o} hubOffline={hubOffline} />
        ))}
        {scheduled.length > 0 && failed.length > 0 && <div className="list-section list-section-static">{t("Scheduled")}</div>}
        {scheduled.map((o) => (
          <OutboxRow key={o.id} o={o} hubOffline={hubOffline} />
        ))}
      </div>
    </section>
  );
}
