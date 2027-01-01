import { isValidEmail } from "@postern/core";
import type { Alert, AlertChannelKind, AlertChannels, AlertChannelsInput, ID, Mailbox, Rule, RuleActivity, RuleActivityOutcome, RuleCustodyDetail, RuleCustodyItem, RuleCustodyKind, RuleOutboundItem, RuleOutboundStage, RuleOutboundStatus, RuleSettings, ServerFilterList } from "@postern/protocol";
import { ChevronRight, Download, ExternalLink, Hourglass, Play, RotateCcw, Undo2 } from "lucide-react";
import { useCallback, useMemo, useRef, useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router";
import { toast } from "sonner";
import { useDateFormat, useSorted } from "../../app/hooks";
import { openExternal } from "../../app/client";
import { useEngine, useMC } from "../../app/session";
import { canGrant, startGrant } from "../mailboxes/grants";
import { useConfirm } from "../../components/confirm";
import { cx, Dialog, Segmented, Spinner, Switch } from "../../components/ui";
import { errorText, serverSentence } from "../../lib/errors";
import { formatCount, inSentence, N_, plural, t } from "../../lib/i18n";
import { Empty, HubOffline, LoadError, Page, Row, savedToast, Section, useIsHubOfflineError, useLoad, useReloadWhenHubBack, type Load } from "./common";
import { activitySummary, activityTriggerLabel, isNotImplemented, notRunLabel, notRunOnFolder, OUTCOME_LABEL, parseFieldError, runResultText, undoFailure } from "./ruleModel";
import { pollQueueAttention, queueAttentionNow, setQueueAttention, useQueueAttention } from "./ruleQueueCount";

// ───────────────────────────── shared bits ──

/** A Hub that doesn't have this part yet (501): calm, not an error. */
export function NotAvailable({ what }: { what: string }) {
  return (
    <div className="hub-offline" role="status">
      <Hourglass aria-hidden />
      <h2 className="hub-offline-title">{t("Not available on this Hub yet")}</h2>
      <p className="hub-offline-body">{t("Your Hub doesn't have {what} yet. It comes with a Hub update. Everything else works as usual.", { what })}</p>
    </div>
  );
}

/** Loading, failed, not built on this Hub, Hub away, or the content. */
function HubPart<T>({ load, what, notAvailable, children }: { load: Load<T>; what: string; notAvailable: string; children: (data: T) => ReactNode }) {
  const hubAway = useIsHubOfflineError();
  if (load.data === null || load.error) {
    if (load.error && isNotImplemented(load.error)) return <NotAvailable what={notAvailable} />;
    if (load.error && hubAway(load.error)) return <HubOffline onRetry={load.reload} />;
    if (load.error && load.data === null) return <LoadError what={what} error={load.error} onRetry={load.reload} />;
    if (load.data === null)
      return (
        <div className="set-row" aria-busy>
          <Spinner size={14} />
        </div>
      );
  }
  return (
    <>
      {load.error != null && <LoadError what={what} error={load.error} onRetry={load.reload} />}
      {children(load.data as T)}
    </>
  );
}

/** A page of a list from the Hub, with "Show older" that appends the next page. */
function usePaged<T extends { id: ID }>(fetchPage: (cursor?: string) => Promise<{ items: T[]; nextCursor?: string }>, deps: readonly unknown[]) {
  const load = useLoad(async () => {
    const r = await fetchPage();
    return { items: r.items, next: r.nextCursor };
  }, deps);
  const [more, setMore] = useState(false);
  const fetchRef = useRef(fetchPage);
  fetchRef.current = fetchPage;
  const loadMore = async () => {
    const next = load.data?.next;
    if (!next || more) return;
    setMore(true);
    try {
      const r = await fetchRef.current(next);
      load.setData((d) => ({ items: [...d.items, ...r.items.filter((x) => !d.items.some((y) => y.id === x.id))], next: r.nextCursor }));
    } catch (e) {
      toast.error(t("Couldn't load more. {reason}", { reason: errorText(e) }));
    } finally {
      setMore(false);
    }
  };
  const replace = (item: T) => load.setData((d) => ({ ...d, items: d.items.map((x) => (x.id === item.id ? item : x)) }));
  const drop = (id: ID) => load.setData((d) => ({ ...d, items: d.items.filter((x) => x.id !== id) }));
  return { load, more, loadMore, replace, drop };
}

function ShowOlder({ next, busy, onClick }: { next?: string; busy: boolean; onClick: () => void }) {
  if (!next) return null;
  return (
    <div className="set-row rp-more">
      <button type="button" className="btn btn-sm" onClick={onClick} disabled={busy}>
        {busy ? <Spinner size={12} /> : null} {t("Show older")}
      </button>
    </div>
  );
}

function download(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function emlName(subject: string, id: ID): string {
  const base = subject.replace(/[\\/:*?"<>|\r\n]+/g, " ").trim().slice(0, 60) || id;
  return `${base}.eml`;
}

async function downloadEml(get: () => Promise<Blob>, subject: string, id: ID) {
  try {
    download(await get(), emlName(subject, id));
  } catch (e) {
    toast.error(isNotImplemented(e) ? t("Your Hub can't do this yet.") : t("The download didn't work. {reason}", { reason: errorText(e) }));
  }
}

function useMailboxEmail(): (id: ID) => string {
  const mailboxes = useSorted("mailbox");
  return useCallback((id: ID) => mailboxes.find((m) => m.id === id)?.email ?? t("a removed mailbox"), [mailboxes]);
}

// ───────────────────────────── activity ──

const OUTCOMES: RuleActivityOutcome[] = ["done", "simulated", "skipped", "failed"];

function ActivityRow({ a, onUndone, onFinal }: { a: RuleActivity; onUndone: (a: RuleActivity) => void; onFinal: (id: ID) => void }) {
  const mc = useMC();
  const fmt = useDateFormat();
  const [busy, setBusy] = useState(false);
  const undo = async () => {
    if (busy) return;
    setBusy(true);
    try {
      const next = await mc.api.rules.undo(a.id);
      onUndone(next);
      toast(t("Undone: {what}", { what: activitySummary(a.summary) }));
    } catch (e) {
      const f = undoFailure(e);
      if (f.final) onFinal(a.id);
      toast.error(f.text);
    } finally {
      setBusy(false);
    }
  };
  return (
    <li className={cx("rp-row", `is-${a.outcome}`, a.undoneAt && "is-undone")}>
      <div className="rp-main">
        <div className="rp-line">
          <span className="rp-what">{activitySummary(a.summary)}</span>
          <span className={cx("chip", `rp-outcome-${a.outcome}`)}>{t(OUTCOME_LABEL[a.outcome])}</span>
          {a.mode === "test" && a.outcome !== "simulated" && <span className="chip">{t("Test")}</span>}
          {activityTriggerLabel(a.trigger) && <span className="chip rp-trigger">{activityTriggerLabel(a.trigger)}</span>}
        </div>
        <div className="rp-meta">
          <span className="rp-subject">{a.subject || t("(no subject)")}</span>
          <span>
            {t("from {sender}", { sender: a.from })} · {a.ruleName}
          </span>
        </div>
        {a.detail && <div className={cx("rp-detail", a.outcome === "failed" && "tone-error")}>{a.detail}</div>}
        {a.undoneAt && <div className="rp-detail">{t("Undone {when}", { when: inSentence(fmt.list(a.undoneAt)) })}</div>}
      </div>
      <div className="rp-side">
        <time className="rp-time tabular" dateTime={a.createdAt} title={fmt.full(a.createdAt)}>
          {fmt.list(a.createdAt)}
        </time>
        {a.undoable && !a.undoneAt && (
          <button type="button" className="btn btn-sm" onClick={() => void undo()} disabled={busy} aria-label={t("Undo: {what}", { what: activitySummary(a.summary) })}>
            {busy ? <Spinner size={12} /> : <Undo2 />} {t("Undo")}
          </button>
        )}
      </div>
    </li>
  );
}

export function RuleActivitySettings() {
  const mc = useMC();
  const rules = useSorted("rule");
  const [ruleId, setRuleId] = useState<ID>("");
  const [outcomes, setOutcomes] = useState<RuleActivityOutcome[]>([]);
  const { load, more, loadMore, replace } = usePaged((cursor) => mc.api.rules.activity({ ruleId: ruleId || undefined, outcome: outcomes.length ? outcomes : undefined, cursor, limit: 50 }), [mc, ruleId, outcomes.join(",")]);
  useReloadWhenHubBack(load.reload);
  const toggle = (o: RuleActivityOutcome) => setOutcomes((x) => (x.includes(o) ? x.filter((y) => y !== o) : [...x, o]));
  const filtered = !!ruleId || outcomes.length > 0;

  return (
    <Page title={t("Rule activity")} description={t("What your rules did, newest first. Rules in Test show what they would have done.")}>
      <Section>
        <div className="sender-tools rp-tools">
          <select className="select select-sm rp-rule" aria-label={t("Rule")} value={ruleId} onChange={(e) => setRuleId(e.target.value)}>
            <option value="">{t("All rules")}</option>
            {rules.map((r) => (
              <option key={r.id} value={r.id}>
                {r.name}
              </option>
            ))}
          </select>
          <div className="chips-wrap" role="group" aria-label={t("Show")}>
            {OUTCOMES.map((o) => (
              <button key={o} type="button" className={cx("pick-chip", outcomes.includes(o) && "is-on")} aria-pressed={outcomes.includes(o)} onClick={() => toggle(o)}>
                {t(OUTCOME_LABEL[o])}
              </button>
            ))}
          </div>
        </div>
        <HubPart load={load} what={t("the rule activity")} notAvailable={t("the activity log")}>
          {(data) =>
            data.items.length === 0 ? (
              <Empty>{filtered ? t("Nothing matches these filters.") : t("Nothing yet. When a rule acts on mail, it shows up here.")}</Empty>
            ) : (
              <>
                <ul className="rp-list" aria-label={t("Rule activity")}>
                  {data.items.map((a) => (
                    <ActivityRow key={a.id} a={a} onUndone={replace} onFinal={(id) => load.setData((d) => ({ ...d, items: d.items.map((x) => (x.id === id ? { ...x, undoable: false } : x)) }))} />
                  ))}
                </ul>
                <ShowOlder next={data.next} busy={more} onClick={() => void loadMore()} />
              </>
            )
          }
        </HubPart>
      </Section>
    </Page>
  );
}

// ───────────────────────────── captured ──

const KIND_LABEL: Record<RuleCustodyKind, string> = { capture: N_("Captured"), redirect_source: N_("Redirected"), deleted: N_("Deleted for good"), outgoing: N_("Sent by a rule") };

function CapturedReader({ item, onClose, onRestored, onDeleted }: { item: RuleCustodyItem; onClose: () => void; onRestored: (i: RuleCustodyItem) => void; onDeleted: (id: ID) => void }) {
  const mc = useMC();
  const fmt = useDateFormat();
  const mailbox = useMailboxEmail();
  const detail = useLoad<RuleCustodyDetail>(() => mc.api.rules.captured.get(item.id), [mc, item.id]);
  const [busy, setBusy] = useState<"restore" | null>(null);
  const [confirm, confirmDialog] = useConfirm();
  const restore = async () => {
    setBusy("restore");
    try {
      const r = await mc.api.rules.captured.restore(item.id);
      onRestored(r);
      toast(t("Put back in {mailbox}.", { mailbox: mailbox(item.mailboxId) }));
      onClose();
    } catch (e) {
      toast.error(t("It wasn't put back. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(null);
    }
  };
  const d = detail.data;
  const addr = (a: { name?: string; email: string }) => (a.name ? `${a.name} <${a.email}>` : a.email);
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      wide
      title={item.subject || t("(no subject)")}
      description={t("{kind} by {rule}", { kind: t(KIND_LABEL[item.kind]), rule: item.ruleName ?? t("a rule") })}
      footer={
        <>
          <button
            type="button"
            className="btn btn-ghost rp-danger"
            onClick={() =>
              confirm({
                title: t("Delete this message for good?"),
                description: t("Your Hub's copy is removed. This can't be undone."),
                confirmLabel: t("Delete"),
                done: t("Deleted."),
                run: async () => {
                  await mc.api.rules.captured.remove(item.id);
                  onDeleted(item.id);
                  onClose();
                },
              })
            }
          >
            {t("Delete")}
          </button>
          <span className="rp-spacer" />
          <button type="button" className="btn" onClick={() => void downloadEml(() => mc.api.rules.captured.eml(item.id), item.subject, item.id)}>
            <Download /> {t("Download .eml")}
          </button>
          <button type="button" className="btn btn-primary" onClick={() => void restore()} disabled={!!busy || !!item.restoredAt}>
            {busy ? <Spinner size={12} /> : <RotateCcw />} {item.restoredAt ? t("Already put back") : t("Restore to mailbox")}
          </button>
        </>
      }
    >
      {detail.error && !d ? (
        <LoadError what={t("this message")} error={detail.error} onRetry={detail.reload} />
      ) : !d ? (
        <Spinner size={14} />
      ) : (
        <div className="rp-reader">
          <dl className="rp-headers">
            <dt>{t("From")}</dt>
            <dd>{addr(d.from)}</dd>
            {d.to.length > 0 && (
              <>
                <dt>{t("To")}</dt>
                <dd>{d.to.map(addr).join(", ")}</dd>
              </>
            )}
            {d.cc.length > 0 && (
              <>
                <dt>{t("Cc")}</dt>
                <dd>{d.cc.map(addr).join(", ")}</dd>
              </>
            )}
            {d.receivedAt && (
              <>
                <dt>{t("Received")}</dt>
                <dd>{fmt.full(d.receivedAt)}</dd>
              </>
            )}
            <dt>{t("Mailbox")}</dt>
            <dd>{mailbox(d.mailboxId)}</dd>
          </dl>
          {d.attachments.length > 0 && (
            <ul className="rp-attachments">
              {d.attachments.map((a, i) => (
                <li key={i} className="chip">
                  {a.filename}
                </li>
              ))}
            </ul>
          )}
          <div className="rp-text">{d.text || t("This message has no plain text. Download the .eml file to see all of it.")}</div>
        </div>
      )}
      {confirmDialog}
    </Dialog>
  );
}

export function CapturedSettings() {
  const mc = useMC();
  const fmt = useDateFormat();
  const mailbox = useMailboxEmail();
  const [kind, setKind] = useState<RuleCustodyKind | "all">("all");
  const [open, setOpen] = useState<RuleCustodyItem | null>(null);
  const { load, more, loadMore, replace, drop } = usePaged((cursor) => mc.api.rules.captured.list({ kind: kind === "all" ? undefined : kind, cursor, limit: 50 }), [mc, kind]);
  useReloadWhenHubBack(load.reload);
  const unbuilt = isNotImplemented(load.error);
  return (
    <Page title={t("Captured mail")} description={t("Mail your rules took out of a mailbox and kept on your Hub. Read it, download it, or put it back.")}>
      <Section>
        {!unbuilt && (
          <div className="sender-tools">
            <Segmented
              label={t("Show")}
              value={kind}
              onChange={setKind}
              options={[
                { value: "all", label: t("All") },
                { value: "capture", label: t("Captured") },
                { value: "redirect_source", label: t("Redirected") },
                { value: "deleted", label: t("Deleted for good") },
              ]}
            />
          </div>
        )}
        <HubPart load={load} what={t("captured mail")} notAvailable={t("captured mail")}>
          {(data) =>
            data.items.length === 0 ? (
              <Empty>{kind === "all" ? t("Nothing here. A rule with “Capture” keeps mail here instead of in the mailbox.") : t("Nothing of this kind.")}</Empty>
            ) : (
              <>
                <ul className="rp-list" aria-label={t("Captured mail")}>
                  {data.items.map((c) => (
                    <li key={c.id} className="rp-row is-clickable">
                      <button type="button" className="rp-open" onClick={() => setOpen(c)}>
                        <div className="rp-main">
                          <div className="rp-line">
                            <span className="rp-what">{c.subject || t("(no subject)")}</span>
                            {c.kind !== "capture" && <span className="chip">{t(KIND_LABEL[c.kind])}</span>}
                            {c.restoredAt && <span className="chip chip-ok">{t("Put back")}</span>}
                          </div>
                          <div className="rp-meta">
                            <span>{c.from.name || c.from.email}</span>
                            <span>
                              {mailbox(c.mailboxId)}
                              {c.ruleName ? ` · ${c.ruleName}` : ""}
                            </span>
                          </div>
                          <div className="rp-detail">{c.expiresAt ? t("Kept until {date}", { date: fmt.list(c.expiresAt) }) : t("Kept until you delete it")}</div>
                        </div>
                        <div className="rp-side">
                          <time className="rp-time tabular" dateTime={c.createdAt} title={fmt.full(c.createdAt)}>
                            {fmt.list(c.createdAt)}
                          </time>
                        </div>
                      </button>
                    </li>
                  ))}
                </ul>
                <ShowOlder next={data.next} busy={more} onClick={() => void loadMore()} />
              </>
            )
          }
        </HubPart>
      </Section>
      {open && <CapturedReader item={open} onClose={() => setOpen(null)} onRestored={replace} onDeleted={drop} />}
    </Page>
  );
}

// ───────────────────────────── queue ──

const STATUS_LABEL: Record<RuleOutboundStatus, string> = { waiting: N_("Waiting"), sending: N_("Sending"), paused: N_("Paused"), needs_attention: N_("Needs you"), sent: N_("Sent"), restored: N_("Put back") };
const STAGES: RuleOutboundStage[] = ["custody_saved", "source_removed", "queued", "sent", "done"];
const STAGE_LABEL: Record<RuleOutboundStage, string> = { pending: N_("Not started"), custody_saved: N_("Copy saved"), source_removed: N_("Taken out of the mailbox"), queued: N_("Ready to send"), sent: N_("Sent"), done: N_("Done") };
const ERROR_LABEL: Record<NonNullable<RuleOutboundItem["errorClass"]>, string> = {
  temporary: N_("The mail server had a problem. It is tried again."),
  auth: N_("The mailbox needs you to sign in again."),
  rejected: N_("The mail was refused."),
  limit: N_("A daily limit was reached."),
  breaker: N_("Sending is paused because many messages went out in a short time."),
  unconfirmed: N_("We could not confirm whether this was sent. Check your Sent folder or ask a recipient; Retry sends it again."),
};
const KIND_WORD: Record<RuleOutboundItem["kind"], string> = { redirect: N_("Redirect"), forward: N_("Forward"), reply: N_("Automatic reply"), capture: N_("Capture"), delete: N_("Permanent delete"), copy: N_("Copy") };
/** Jobs that send mail (they have recipients); the other kinds keep or copy a message. */
const isSendingKind = (k: RuleOutboundItem["kind"]) => k === "redirect" || k === "forward" || k === "reply";

function RecipientsDialog({ item, onClose, onSaved }: { item: RuleOutboundItem; onClose: () => void; onSaved: (i: RuleOutboundItem) => void }) {
  const mc = useMC();
  const [text, setText] = useState(item.to.join(", "));
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    const to = text.split(/[,;\s]+/).filter(Boolean);
    const bad = to.find((x) => !isValidEmail(x));
    if (!to.length) return setErr(t("Add at least one address."));
    if (bad) return setErr(t("“{email}” isn't an email address.", { email: bad }));
    setBusy(true);
    try {
      const next = await mc.api.rules.queue.recipients(item.id, to);
      onSaved(next);
      toast(t("Recipient changed. It is sent again shortly."));
      onClose();
    } catch (e) {
      const fe = parseFieldError(e);
      setErr(fe ? fe.message : errorText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && !busy && onClose()}
      outsideClose={false}
      onSubmit={() => void submit()}
      title={t("Change recipient")}
      description={t("The message is sent to the new address. The rule itself stays as it is.")}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? <Spinner size={12} /> : null} {t("Send to this address")}
          </button>
        </>
      }
    >
      <div className="field">
        <label htmlFor="rq-to">{t("Send to")}</label>
        <input id="rq-to" className="input" value={text} autoFocus spellCheck={false} inputMode="email" aria-invalid={err ? true : undefined} aria-describedby={err ? "rq-to-err" : undefined} onChange={(e) => (setText(e.target.value), setErr(null))} />
        {err ? (
          <p className="error-text" id="rq-to-err" role="alert">
            {err}
          </p>
        ) : (
          <span className="hint">{t("Separate several addresses with commas.")}</span>
        )}
      </div>
    </Dialog>
  );
}

function QueueRow({ o, onChanged, onRecipients, confirm }: { o: RuleOutboundItem; onChanged: (o: RuleOutboundItem) => void; onRecipients: () => void; confirm: ReturnType<typeof useConfirm>[0] }) {
  const mc = useMC();
  const fmt = useDateFormat();
  const mailbox = useMailboxEmail();
  const [busy, setBusy] = useState(false);
  const open = o.status !== "sent" && o.status !== "restored";
  const retry = async () => {
    setBusy(true);
    try {
      onChanged(await mc.api.rules.queue.retry(o.id));
      toast(t("Trying again shortly."));
    } catch (e) {
      toast.error(t("It wasn't retried. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(false);
    }
  };
  const stageIdx = STAGES.indexOf(o.stage);
  return (
    <li className={cx("rp-row", `is-${o.status}`)}>
      <div className="rp-main">
        <div className="rp-line">
          <span className="rp-what">{o.subject || t("(no subject)")}</span>
          <span className={cx("chip", o.status === "needs_attention" ? "chip-danger" : o.status === "paused" || o.status === "waiting" ? "chip-info" : o.status === "sent" ? "chip-ok" : undefined)}>{t(STATUS_LABEL[o.status])}</span>
        </div>
        <div className="rp-meta">
          <span>
            {t(KIND_WORD[o.kind])}
            {o.to.length ? ` ${t("to|recipient")} ${o.to.join(", ")}` : ""}
          </span>
          <span>
            {mailbox(o.mailboxId)}
            {o.ruleName ? ` · ${o.ruleName}` : ""}
          </span>
        </div>
        <ol className="rp-stages" aria-label={t("Progress: {stage}", { stage: t(STAGE_LABEL[o.stage]) })}>
          {STAGES.map((s, i) => (
            <li key={s} className={cx(i < stageIdx && "is-done", i === stageIdx && "is-now")} aria-current={i === stageIdx ? "step" : undefined}>
              {t(STAGE_LABEL[s])}
            </li>
          ))}
        </ol>
        {(o.errorClass || o.error) && open && (
          <div className={cx("rp-detail", o.status === "needs_attention" && "tone-error")}>
            {o.errorClass ? t(ERROR_LABEL[o.errorClass]) : null}{" "}
            {/* For an unconfirmed send the Hub's sentence says the same as ours. */}
            {o.error && o.errorClass !== "unconfirmed" && o.error !== (o.errorClass ? t(ERROR_LABEL[o.errorClass]) : "") ? serverSentence(o.error) : null}
          </div>
        )}
        {o.errorClass === "auth" && open && (
          <div className="rp-detail">
            <Link to="/settings/mailboxes" className="link-btn">
              {t("Sign in to {mailbox} again", { mailbox: mailbox(o.mailboxId) })}
            </Link>
          </div>
        )}
        {o.bounce && <div className="rp-detail tone-error">{t("Bounced {when}: {reason}", { when: inSentence(fmt.list(o.bounce.at)), reason: o.bounce.reason })}</div>}
        <div className="rp-detail">
          {plural(o.attempts, "{n} try", "{n} tries")}
          {o.nextAttemptAt && open && o.status !== "needs_attention" ? ` · ${t("next try {when}", { when: inSentence(fmt.future(o.nextAttemptAt)) })}` : ""}
        </div>
        <div className="rp-actions">
          {open && (
            <>
              <button type="button" className="btn btn-sm" onClick={() => void retry()} disabled={busy || o.status === "sending"}>
                {busy ? <Spinner size={12} /> : <RotateCcw />} {t("Retry")}
              </button>
              {(o.kind === "redirect" || o.kind === "forward") && (
                <button type="button" className="btn btn-sm" onClick={onRecipients} disabled={o.status === "sending"}>
                  {t("Change recipient")}
                </button>
              )}
              <button
                type="button"
                className="btn btn-sm"
                disabled={o.status === "sending"}
                onClick={() =>
                  o.kind === "copy"
                    ? confirm({
                        title: t("Cancel this copy?"),
                        description: t("The message is not copied. It stays where it is."),
                        confirmLabel: t("Cancel copy"),
                        danger: false,
                        done: t("Cancelled."),
                        run: async () => onChanged(await mc.api.rules.queue.restore(o.id)),
                      })
                    : confirm({
                        title: t("Restore to mailbox?"),
                        description: isSendingKind(o.kind)
                          ? t("The message goes back into {mailbox} and is not sent.", { mailbox: mailbox(o.mailboxId) })
                          : t("The message goes back into {mailbox}.", { mailbox: mailbox(o.mailboxId) }),
                        confirmLabel: t("Restore"),
                        danger: false,
                        done: t("Put back in {mailbox}.", { mailbox: mailbox(o.mailboxId) }),
                        run: async () => onChanged(await mc.api.rules.queue.restore(o.id)),
                      })
                }
              >
                {o.kind === "copy" ? t("Cancel copy") : t("Restore to mailbox")}
              </button>
            </>
          )}
          <button type="button" className="btn btn-sm btn-ghost" onClick={() => void downloadEml(() => mc.api.rules.queue.eml(o.id), o.subject, o.id)}>
            <Download /> {t("Download .eml")}
          </button>
        </div>
      </div>
      <div className="rp-side">
        <time className="rp-time tabular" dateTime={o.createdAt} title={fmt.full(o.createdAt)}>
          {fmt.list(o.createdAt)}
        </time>
      </div>
    </li>
  );
}

type QueueFilter = "attention" | "open" | "all";
const QUEUE_STATUS: Record<QueueFilter, RuleOutboundStatus[] | undefined> = { attention: ["needs_attention"], open: ["waiting", "sending", "paused", "needs_attention"], all: undefined };

export function QueueSettings() {
  const mc = useMC();
  const count = useQueueAttention();
  const [filter, setFilter] = useState<QueueFilter>(() => (queueAttentionNow() > 0 ? "attention" : "all"));
  const [changing, setChanging] = useState<RuleOutboundItem | null>(null);
  const [confirm, confirmDialog] = useConfirm();
  const { load, more, loadMore, replace } = usePaged(async (cursor) => {
    const r = await mc.api.rules.queue.list({ status: QUEUE_STATUS[filter], cursor, limit: 50 });
    setQueueAttention(r.attention);
    return r;
  }, [mc, filter]);
  useReloadWhenHubBack(load.reload);
  const changed = (o: RuleOutboundItem) => {
    replace(o);
    void pollQueueAttention();
  };
  const unbuilt = isNotImplemented(load.error);
  return (
    <Page title={t("Sending queue")} description={t("Mail your rules send, like redirects and forwards, and where each message is. Nothing here is lost: a message that can't be sent waits for you.")}>
      <Section>
        {!unbuilt && (
          <div className="sender-tools">
            <Segmented
              label={t("Show")}
              value={filter}
              onChange={setFilter}
              options={[
                { value: "attention", label: count ? `${t("Needs you")} ${formatCount(count)}` : t("Needs you") },
                { value: "open", label: t("Not sent yet") },
                { value: "all", label: t("All") },
              ]}
            />
          </div>
        )}
        <HubPart load={load} what={t("the sending queue")} notAvailable={t("the sending queue")}>
          {(data) =>
            data.items.length === 0 ? (
              <Empty>{filter === "attention" ? t("Nothing needs you. Rule mail is on its way.") : filter === "open" ? t("Everything was sent.") : t("Nothing yet. When a rule redirects, forwards or replies, the message shows up here.")}</Empty>
            ) : (
              <>
                <ul className="rp-list" aria-label={t("Sending queue")}>
                  {data.items.map((o) => (
                    <QueueRow key={o.id} o={o} onChanged={changed} onRecipients={() => setChanging(o)} confirm={confirm} />
                  ))}
                </ul>
                <ShowOlder next={data.next} busy={more} onClick={() => void loadMore()} />
              </>
            )
          }
        </HubPart>
      </Section>
      {changing && <RecipientsDialog item={changing} onClose={() => setChanging(null)} onSaved={changed} />}
      {confirmDialog}
    </Page>
  );
}

// ───────────────────────────── alerts on the Rules page ──

export function OpenAlerts() {
  const mc = useMC();
  const fmt = useDateFormat();
  const load = useLoad(() => mc.api.alerts.list(), [mc]);
  const open = (load.data?.alerts ?? []).filter((a) => !a.dismissedAt);
  if (!open.length) return null;
  const dismiss = async (a: Alert) => {
    load.setData((d) => ({ alerts: d.alerts.map((x) => (x.id === a.id ? { ...x, dismissedAt: new Date().toISOString() } : x)) }));
    try {
      await mc.api.alerts.dismiss(a.id);
    } catch (e) {
      load.reload();
      toast.error(errorText(e));
    }
  };
  return (
    <Section title={t("Needs your attention")}>
      {open.map((a) => (
        <Row
          key={a.id}
          label={a.message}
          description={
            <>
              {fmt.list(a.createdAt)}
              {(a.kind === "queue_needs_attention" || a.outboundId) && (
                <>
                  {" · "}
                  <Link to="/settings/rule-queue" className="link-btn">
                    {t("Open the sending queue")}
                  </Link>
                </>
              )}
              {a.kind === "mailbox_needs_signin" && (
                <>
                  {" · "}
                  <Link to="/settings/mailboxes" className="link-btn">
                    {t("Open mailboxes")}
                  </Link>
                </>
              )}
            </>
          }
        >
          <button type="button" className="btn btn-sm btn-ghost" onClick={() => void dismiss(a)}>
            {t("Dismiss")}
          </button>
        </Row>
      ))}
    </Section>
  );
}

// ───────────────────────────── limits (Rules page) ──

function timeZones(): string[] {
  try {
    return (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.("timeZone") ?? [];
  } catch {
    return [];
  }
}

function NumberField({ id, label, hint, value, onChange, min = 1, max = 100_000, unit }: { id: string; label: string; hint?: string; value: number; onChange: (n: number) => void; min?: number; max?: number; unit?: string }) {
  const bad = !Number.isFinite(value) || value < min || value > max;
  return (
    <Row label={label} description={hint} htmlFor={id}>
      <span className="rb-unit">
        <input id={id} type="number" className="input input-sm rb-num" min={min} max={max} value={Number.isFinite(value) ? value : ""} aria-invalid={bad || undefined} onChange={(e) => onChange(e.target.valueAsNumber)} />
        <span className="rp-unit-word">{unit}</span>
      </span>
    </Row>
  );
}

export function RuleLimits({ load }: { load: Load<RuleSettings> }) {
  const mc = useMC();
  const [draft, setDraft] = useState<RuleSettings | null>(null);
  const [busy, setBusy] = useState(false);
  const zones = useMemo(timeZones, []);
  const s = draft ?? load.data;
  if (load.error && isNotImplemented(load.error)) return null;
  if (!s) {
    return (
      <Section title={t("Limits and storage")}>
        <Loaded2 load={load} />
      </Section>
    );
  }
  const set = (patch: Partial<RuleSettings>) => setDraft({ ...s, ...patch });
  const setL = (patch: Partial<RuleSettings["limits"]>) => setDraft({ ...s, limits: { ...s.limits, ...patch } });
  const nums = [s.limits.perRulePerDay, s.limits.perMailboxPerDay, s.limits.breakerPerMinute, s.limits.breakerPauseMinutes, s.custodyRetentionDays, s.activityRetentionDays];
  const valid = nums.every((n) => Number.isFinite(n) && n >= 1);
  const save = async () => {
    if (!draft || !valid || busy) return;
    setBusy(true);
    try {
      const next = await mc.api.rules.updateSettings(draft);
      load.setData(() => next);
      setDraft(null);
      savedToast();
    } catch (e) {
      const fe = parseFieldError(e);
      toast.error(t("That wasn't saved. {reason}", { reason: fe ? fe.message : errorText(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Section title={t("Limits and storage")} description={t("Rules that send mail stop at these limits. The mail waits in the sending queue, and you get an alert.")}>
      <NumberField id="rl-per-rule" label={t("Per rule, each day")} value={s.limits.perRulePerDay} onChange={(n) => setL({ perRulePerDay: n })} unit={t("messages")} />
      <NumberField id="rl-per-mb" label={t("Per mailbox, each day")} value={s.limits.perMailboxPerDay} onChange={(n) => setL({ perMailboxPerDay: n })} unit={t("messages")} />
      <NumberField id="rl-breaker" label={t("Pause sending after")} hint={t("More than this many in one minute pauses a mailbox's rule mail.")} value={s.limits.breakerPerMinute} onChange={(n) => setL({ breakerPerMinute: n })} unit={t("a minute")} />
      <NumberField id="rl-pause" label={t("Pause for")} value={s.limits.breakerPauseMinutes} onChange={(n) => setL({ breakerPauseMinutes: n })} unit={t("minutes")} />
      <NumberField id="rl-keep" label={t("Keep removed mail for")} hint={t("Copies of redirected mail and mail deleted for good. Captured mail stays until you delete it.")} value={s.custodyRetentionDays} max={3650} onChange={(n) => set({ custodyRetentionDays: n })} unit={t("days")} />
      <NumberField id="rl-log" label={t("Keep the activity log for")} value={s.activityRetentionDays} max={3650} onChange={(n) => set({ activityRetentionDays: n })} unit={t("days")} />
      <Row label={t("Time zone for “Time received”")} htmlFor="rl-tz">
        <select id="rl-tz" className="select select-sm" value={s.timeZone} onChange={(e) => set({ timeZone: e.target.value })}>
          <option value="">{t("Your time zone (from your apps)")}</option>
          {(zones.includes(s.timeZone) || !s.timeZone ? zones : [s.timeZone, ...zones]).map((z) => (
            <option key={z} value={z}>
              {z.replace(/_/g, " ")}
            </option>
          ))}
        </select>
      </Row>
      {draft && (
        <div className="set-row set-row-end">
          {!valid && <span className="error-text rp-grow">{t("Use whole numbers of 1 or more.")}</span>}
          <button type="button" className="btn btn-sm" onClick={() => setDraft(null)} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={() => void save()} disabled={busy || !valid}>
            {busy ? <Spinner size={12} /> : null} {t("Save")}
          </button>
        </div>
      )}
    </Section>
  );
}

function Loaded2<T>({ load }: { load: Load<T> }) {
  if (load.error) return <LoadError what={t("the rule settings")} error={load.error} onRetry={load.reload} />;
  return (
    <div className="set-row" aria-busy>
      <Spinner size={14} />
    </div>
  );
}

// ───────────────────────────── alert channels (Notifications page) ──

type ChannelDraft = { enabled: boolean; server: string; topic: string; secret: string; clearSecret: boolean };

function channelDraft(c: AlertChannels, k: AlertChannelKind): ChannelDraft {
  if (k === "ntfy") return { enabled: c.ntfy.enabled, server: c.ntfy.server, topic: c.ntfy.topic, secret: "", clearSecret: false };
  if (k === "discord") return { enabled: c.discord.enabled, server: "", topic: "", secret: "", clearSecret: false };
  return { enabled: c.gotify.enabled, server: c.gotify.server, topic: "", secret: "", clearSecret: false };
}

function channelInput(k: AlertChannelKind, d: ChannelDraft): AlertChannelsInput {
  const secret = d.clearSecret ? "" : d.secret.trim() || undefined;
  if (k === "ntfy") return { ntfy: { enabled: d.enabled, server: d.server.trim(), topic: d.topic.trim(), ...(secret !== undefined ? { token: secret } : {}) } };
  if (k === "discord") return { discord: { enabled: d.enabled, ...(secret !== undefined ? { webhookUrl: secret } : {}) } };
  return { gotify: { enabled: d.enabled, server: d.server.trim(), ...(secret !== undefined ? { token: secret } : {}) } };
}

const CHANNEL_NAME: Record<AlertChannelKind, string> = { ntfy: "ntfy", discord: "Discord", gotify: "Gotify" };

function ChannelCard({ kind, channels, onSaved }: { kind: AlertChannelKind; channels: AlertChannels; onSaved: (c: AlertChannels) => void }) {
  const mc = useMC();
  const [d, setD] = useState(() => channelDraft(channels, kind));
  const [busy, setBusy] = useState<"save" | "test" | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const saved = channelDraft(channels, kind);
  const dirty = d.enabled !== saved.enabled || d.server !== saved.server || d.topic !== saved.topic || !!d.secret || d.clearSecret;
  const secretSet = kind === "ntfy" ? channels.ntfy.tokenConfigured : kind === "discord" ? channels.discord.webhookConfigured : channels.gotify.tokenConfigured;
  const id = `al-${kind}`;
  const save = async (input = channelInput(kind, d)) => {
    setBusy("save");
    setErr(null);
    try {
      const next = await mc.api.alerts.updateChannels(input);
      onSaved(next);
      setD(channelDraft(next, kind));
      savedToast();
      return true;
    } catch (e) {
      const fe = parseFieldError(e);
      setErr(fe ? fe.message : errorText(e));
      return false;
    } finally {
      setBusy(null);
    }
  };
  const test = async () => {
    if (dirty && !(await save())) return;
    setBusy("test");
    try {
      const r = await mc.api.alerts.test(kind);
      if (r.ok) toast(t("Test sent to {name}. Check that it arrived.", { name: CHANNEL_NAME[kind] }));
      else toast.error(t("The test didn't arrive. {reason}", { reason: serverSentence(r.error) ?? "" }));
    } catch (e) {
      toast.error(t("The test didn't arrive. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(null);
    }
  };
  const secretLabel = kind === "discord" ? t("Webhook address") : kind === "ntfy" ? t("Access token (optional)") : t("App token");
  return (
    <div className="al-channel">
      <Row label={CHANNEL_NAME[kind]} description={kind === "ntfy" ? t("Push messages through ntfy.sh or your own ntfy server.") : kind === "discord" ? t("A message in a Discord channel.") : t("Push messages through your Gotify server.")}>
        <Switch
          checked={d.enabled}
          label={t("Send alerts to {name}", { name: CHANNEL_NAME[kind] })}
          onChange={(v) => {
            const next = { ...d, enabled: v };
            setD(next);
            if (!v || secretSet || kind === "ntfy") void save(channelInput(kind, next));
          }}
        />
      </Row>
      {d.enabled && (
        <div className="al-fields">
          {kind !== "discord" && (
            <div className="field">
              <label htmlFor={`${id}-server`}>{t("Server")}</label>
              <input id={`${id}-server`} className="input input-sm" type="url" spellCheck={false} placeholder={kind === "ntfy" ? "https://ntfy.sh" : "https://gotify.example.com"} value={d.server} onChange={(e) => setD({ ...d, server: e.target.value })} />
            </div>
          )}
          {kind === "ntfy" && (
            <div className="field">
              <label htmlFor={`${id}-topic`}>{t("Topic")}</label>
              <input id={`${id}-topic`} className="input input-sm" spellCheck={false} placeholder="my-mail-alerts" value={d.topic} onChange={(e) => setD({ ...d, topic: e.target.value })} />
            </div>
          )}
          <div className="field">
            <label htmlFor={`${id}-secret`}>{secretLabel}</label>
            <input
              id={`${id}-secret`}
              className="input input-sm"
              type="password"
              autoComplete="off"
              spellCheck={false}
              placeholder={d.clearSecret ? t("Will be removed") : secretSet ? t("Saved. Type to replace it.") : kind === "discord" ? "https://discord.com/api/webhooks/…" : ""}
              value={d.secret}
              onChange={(e) => setD({ ...d, secret: e.target.value, clearSecret: false })}
            />
            {secretSet && !d.secret && !d.clearSecret && (
              <button type="button" className="link-btn al-clear" onClick={() => setD({ ...d, clearSecret: true })}>
                {t("Remove it")}
              </button>
            )}
          </div>
          {err && (
            <p className="error-text" role="alert">
              {err}
            </p>
          )}
          <div className="row-end">
            <button type="button" className="btn btn-sm" onClick={() => void test()} disabled={!!busy}>
              {busy === "test" ? <Spinner size={12} /> : null} {t("Send test")}
            </button>
            <button type="button" className="btn btn-sm btn-primary" onClick={() => void save()} disabled={!!busy || !dirty}>
              {busy === "save" ? <Spinner size={12} /> : null} {t("Save")}
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

export function AlertChannelSettings() {
  const mc = useMC();
  const load = useLoad(() => mc.api.alerts.channels(), [mc]);
  const hubAway = useIsHubOfflineError();
  return (
    <Section title={t("Alerts about rules")} description={t("Get a message elsewhere when rule mail needs you: sending was paused, a message couldn't be sent, or a mailbox needs you to sign in.")}>
      {load.error && isNotImplemented(load.error) ? (
        <NotAvailable what={t("alerts")} />
      ) : load.error && hubAway(load.error) ? (
        <HubOffline onRetry={load.reload} />
      ) : !load.data ? (
        <Loaded2 load={load} />
      ) : (
        (["ntfy", "discord", "gotify"] as const).map((k) => <ChannelCard key={k} kind={k} channels={load.data!} onSaved={(c) => load.setData(() => c)} />)
      )}
    </Section>
  );
}

// ───────────────────────────── run on folder ──

/** Toast after a rule ran: what it did, with a way to the activity log. */
export function runToast(name: string, res: { matched: number; simulated?: boolean; notRun?: string[] }, openActivity: () => void): void {
  toast(runResultText(name, res), { action: { label: t("Rule activity"), onClick: openActivity }, duration: 6000 });
}

/** "Run on folder…": pick a folder of the rule's mailboxes (and its subfolders) and run the rule over the mail in it. */
export function RunOnFolderDialog({ rule, onClose }: { rule: Rule; onClose: () => void }) {
  const mc = useMC();
  const navigate = useNavigate();
  const mailboxes = useSorted("mailbox");
  const folders = useSorted("folder");
  const scope = rule.mailboxIds.length ? rule.mailboxIds : mailboxes.map((m) => m.id);
  const options = folders.filter((f) => scope.includes(f.mailboxId) && f.selectable && f.role !== "drafts");
  const [folderId, setFolderId] = useState<ID>(() => options.find((f) => f.role === "inbox")?.id ?? options[0]?.id ?? "");
  const [subfolders, setSubfolders] = useState(false);
  const [busy, setBusy] = useState(false);
  const left = notRunOnFolder(rule);
  const hasChildren = options.some((f) => f.parentId === folderId || options.find((x) => x.id === folderId && f.path.startsWith(`${x.path}/`)));
  const many = scope.length > 1;
  const run = async () => {
    if (!folderId || busy) return;
    setBusy(true);
    try {
      const res = await mc.api.rules.run(rule.id, { folderId, ...(subfolders && hasChildren ? { includeSubfolders: true } : {}) });
      runToast(rule.name, res, () => navigate("/settings/rule-activity"));
      onClose();
    } catch (e) {
      toast.error(t("The rule didn't run. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && !busy && onClose()}
      onSubmit={() => void run()}
      title={t("Run “{name}” on a folder", { name: rule.name })}
      description={t("The rule looks at the newest 10,000 messages in the folder and acts on those that match.")}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || !folderId}>
            {busy ? <Spinner size={12} /> : <Play />} {t("Run")}
          </button>
        </>
      }
    >
      <div className="field">
        <label htmlFor="rof-folder">{t("Folder")}</label>
        <select id="rof-folder" className="select" value={folderId} onChange={(e) => setFolderId(e.target.value)}>
          {options.map((f) => (
            <option key={f.id} value={f.id}>
              {many ? `${mailboxes.find((m) => m.id === f.mailboxId)?.email ?? ""} / ${f.path}` : f.path}
            </option>
          ))}
        </select>
      </div>
      {hasChildren && (
        <label className="check-row">
          <input type="checkbox" className="checkbox" checked={subfolders} onChange={(e) => setSubfolders(e.target.checked)} /> {t("Include subfolders")}
        </label>
      )}
      {rule.mode === "test" && <p className="rb-callout">{t("The rule is in Test: nothing is changed, the activity log shows what it would do.")}</p>}
      {left.length > 0 && <p className="hint">{t("{steps} won't run on mail that's already there.", { steps: left.map(notRunLabel).join(", ") })}</p>}
    </Dialog>
  );
}

// ───────────────────────────── server filters ──

const FILTER_SOURCE: Record<string, string> = { gmail: "Gmail", graph: "Outlook", sieve: "Sieve" };

function ServerFilterRow({ mb, d }: { mb: Mailbox; d: ServerFilterList }) {
  const mc = useMC();
  const engine = useEngine();
  const [open, setOpen] = useState(false);
  const provider = FILTER_SOURCE[d.source] ?? mb.providerLabel;
  if (d.needsPermission)
    return (
      <Row label={mb.email} description={t("{provider} may have server filters of its own that run before your rules. Postern needs your permission to show them.", { provider })}>
        {canGrant(mb, "mailSettings") && (
          <button type="button" className="btn btn-sm" onClick={() => void startGrant(mc, engine, mb, "mailSettings")}>
            {t("Allow Postern to read them")}
          </button>
        )}
      </Row>
    );
  return (
    <div className="set-row is-stack sf-row">
      <button type="button" className="sf-toggle" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        <ChevronRight className={cx("sf-caret", open && "is-open")} aria-hidden />
        <span className="sf-head">
          <span className="set-row-label">{mb.email}</span>
          <span className="set-row-desc">{plural(d.filters.length, "This mailbox also has {n} server filter ({provider}).", "This mailbox also has {n} server filters ({provider}).").replace("{provider}", provider)}</span>
        </span>
      </button>
      {open && (
        <ul className="sf-list">
          {d.filters.map((f) => (
            <li key={f.id} className={cx(!f.enabled && "is-off")}>
              <span className="sf-name">
                {f.name}
                {!f.enabled && <span className="chip">{t("Off")}</span>}
              </span>
              <span className="sf-summary">{f.summary}</span>
            </li>
          ))}
        </ul>
      )}
      {open && d.manageUrl && (
        <button type="button" className="link-btn sf-manage" onClick={() => openExternal(d.manageUrl!)}>
          {t("Manage at {provider}", { provider })} <ExternalLink aria-hidden />
        </button>
      )}
      {d.error && <p className="hint tone-error">{d.error}</p>}
    </div>
  );
}

/** On the Rules page: filters the mailboxes have at the provider, which run before Postern's rules. Hidden when none has any. */
export function ServerFilters() {
  const mc = useMC();
  const mailboxes = useSorted("mailbox");
  const key = mailboxes.map((m) => `${m.id}:${m.mailSettings ?? ""}`).join(",");
  const load = useLoad(
    () => Promise.all(mailboxes.map((mb) => mc.api.mailboxes.serverFilters(mb.id).then((d) => ({ mb, d }), () => null))),
    [mc, key],
  );
  const shown = (load.data ?? []).filter((x): x is { mb: Mailbox; d: ServerFilterList } => !!x && x.d.source !== "none" && (x.d.filters.length > 0 || !!x.d.needsPermission));
  if (!shown.length) return null;
  return (
    <Section title={t("Server filters")} description={t("Filters at your mail provider run before your rules, so a rule may never see mail they move. Change them at the provider.")}>
      {shown.map(({ mb, d }) => (
        <ServerFilterRow key={mb.id} mb={mb} d={d} />
      ))}
    </Section>
  );
}
