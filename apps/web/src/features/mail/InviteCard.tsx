import type { CalendarInvite, ID, InviteActionResult, InviteConflicts } from "@postern/protocol";
import { CalendarClock, CalendarPlus, CalendarX, Check, HelpCircle, MapPin, MessageSquarePlus, Repeat, Users, X } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { useCollection, useSettings } from "../../app/hooks";
import { useEngine, useMC } from "../../app/session";
import { cx, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { getLocale, plural, t } from "../../lib/i18n";
import { canGrant, startGrant } from "../mailboxes/grants";
import { answerToast, conflictLine, icsFileName, proposalDefaults, proposalTimes, removeToast, rruleSummary, timeRange, type InviteAnswer } from "./inviteModel";

/** "Mar 12, 09:00 – 10:30", "Mar 12 – 14", "Mar 12, 09:00 – Mar 13, 17:00", all in the app's language. */
export function inviteWhen(start: Date, end: Date | undefined, allDay: boolean, opts: { locale: string; hour12?: boolean }): string {
  const base: Intl.DateTimeFormatOptions = allDay ? { weekday: "short", month: "short", day: "numeric" } : { weekday: "short", month: "short", day: "numeric", hour: "numeric", minute: "2-digit", hour12: opts.hour12 };
  const f = new Intl.DateTimeFormat(opts.locale, base);
  // An all-day event ends at midnight after its last day.
  const last = end && allDay ? new Date(end.getTime() - 1) : end;
  const text = last && last.getTime() > start.getTime() ? f.formatRange(start, last) : f.format(start);
  return allDay ? `${text} · ${t("All day")}` : text;
}

function download(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Busy times around the invite from the mailbox's own calendar (Google / Outlook). */
function useConflicts(messageId: ID, enabled: boolean, calendar: string | undefined) {
  const mc = useMC();
  const [c, setC] = useState<InviteConflicts | null>(null);
  useEffect(() => {
    if (!enabled) return;
    const ctrl = new AbortController();
    mc.api.messages
      .inviteConflicts(messageId, ctrl.signal)
      .then(setC)
      .catch(() => setC(null)); // older Hubs, the Hub away: no conflicts line
    return () => ctrl.abort();
  }, [mc, messageId, enabled, calendar]);
  return c;
}

export function InviteCard({ invite, messageId }: { invite: CalendarInvite; messageId: ID }) {
  const mc = useMC();
  const engine = useEngine();
  const settings = useSettings();
  const mailboxes = useCollection("mailbox");
  const locale = getLocale();
  const hour12 = settings.timeFormat === "12h" ? true : settings.timeFormat === "24h" ? false : undefined;
  const start = new Date(invite.start);
  const end = invite.end ? new Date(invite.end) : undefined;
  const month = start.toLocaleString(locale, { month: "short" });
  const canceled = invite.method === "CANCEL";
  const request = invite.method === "REQUEST" && !canceled;
  const mailbox = mailboxes.get(mc.store.get("message", messageId)?.mailboxId ?? "");
  const status = invite.myStatus;
  const going = invite.attendees.filter((a) => a.status === "accepted").length;
  const repeats = invite.recurring ? rruleSummary(invite.rrule) : null;

  const [note, setNote] = useState<string | null>(null);
  const [silent, setSilent] = useState(false);
  const [proposal, setProposal] = useState<{ start: string; end: string; decline: boolean } | null>(null);
  const [proposalError, setProposalError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const conflicts = useConflicts(messageId, request, mailbox?.calendar);
  const line = conflictLine(conflicts, hour12);
  const dayEvents = conflicts?.calendar === "connected" ? conflicts.dayEvents.filter((e) => !conflicts.conflicts.some((c) => c.start === e.start && c.summary === e.summary)) : [];

  const respond = async (r: InviteAnswer) => {
    setBusy(r);
    const h = mc.commands.respondInvite(messageId, r, { comment: note ?? undefined, sendResponse: !silent });
    const res = await h.done;
    setBusy(null);
    if (!res.ok) return; // the app says why and puts the answer back
    toast(answerToast(r, res.data as InviteActionResult | undefined));
    setNote(null);
  };

  const propose = async () => {
    if (!proposal) return;
    const times = proposalTimes(proposal);
    if ("problem" in times) {
      setProposalError(times.problem);
      return;
    }
    setBusy("propose");
    const answer: InviteAnswer = proposal.decline ? "declined" : "tentative";
    const h = mc.commands.proposeInviteTime(messageId, times.start, times.end, { comment: note ?? undefined, ...(proposal.decline ? { response: "declined" as const } : {}) });
    const res = await h.done;
    setBusy(null);
    if (!res.ok) return;
    toast(answerToast(answer, res.data as InviteActionResult | undefined, { proposed: true }));
    setProposal(null);
    setNote(null);
  };

  const remove = async () => {
    setBusy("remove");
    const res = await mc.commands.removeInviteEvent(messageId).done;
    setBusy(null);
    if (!res.ok) return;
    const r = removeToast(res.data as InviteActionResult | undefined);
    if (r.ok) toast(r.text);
    else toast.error(r.text);
  };

  const addToCalendar = async () => {
    try {
      download(await mc.api.messages.inviteIcs(messageId), icsFileName(invite.summary));
    } catch (e) {
      toast.error(t("The calendar file didn't download. {reason}", { reason: errorText(e) }));
    }
  };

  const connect = mailbox && canGrant(mailbox, "calendar") ? () => void startGrant(mc, engine, mailbox, "calendar") : null;

  return (
    <div className={cx("invite", canceled && "is-canceled")}>
      <div className="invite-date" aria-hidden>
        <span className="invite-month">{month}</span>
        <span className="invite-day tabular">{start.getDate()}</span>
      </div>
      <div className="invite-main">
        <div className="invite-title">
          {canceled && <span className="chip invite-cancel">{t("Canceled")}</span>}
          {invite.counter && <span className="chip chip-info">{t("New time proposed")}</span>}
          {invite.summary}
        </div>
        <div className="invite-when tabular">{inviteWhen(start, end, invite.allDay, { locale, hour12 })}</div>
        {(repeats || invite.recurrenceId) && (
          <div className="invite-row">
            <Repeat aria-hidden /> {invite.recurrenceId ? t("One occurrence of a repeating event") : repeats ? t("Repeats: {rule}", { rule: repeats }) : t("Repeats")}
          </div>
        )}
        {invite.location && (
          <div className="invite-row">
            <MapPin /> {invite.location}
          </div>
        )}
        <div className="invite-row">
          <Users aria-hidden /> {plural(invite.attendees.length, "{n} invited", "{n} invited")}
          {going > 0 && ` · ${plural(going, "{n} going", "{n} going")}`}
          {invite.organizer && ` · ${t("organized by {name}", { name: invite.organizer.name ?? invite.organizer.email })}`}
        </div>
        {request && line && (
          <div className={cx("invite-row invite-conflicts", `is-${line.tone}`)}>
            <CalendarClock aria-hidden />
            <span>{line.text}</span>
            {line.tone === "connect" && connect && (
              <button type="button" className="link-btn" onClick={connect}>
                {t("Connect calendar")}
              </button>
            )}
          </div>
        )}
        {request && dayEvents.length > 0 && (
          <div className="invite-day-events">
            {t("Also that day:")} {dayEvents.map((e) => `${timeRange(e.start, e.end, e.allDay, hour12)} ${e.summary ?? t("Busy")}`).join(" · ")}
          </div>
        )}
        {request && (
          <>
            <div className="invite-actions" role="group" aria-label={t("Your response")}>
              <button type="button" className={cx("rsvp", status === "accepted" && "is-on rsvp-yes")} aria-pressed={status === "accepted"} disabled={!!busy} onClick={() => void respond("accepted")}>
                {busy === "accepted" ? <Spinner size={12} /> : <Check />} {t("Going")}
              </button>
              <button type="button" className={cx("rsvp", status === "tentative" && "is-on rsvp-maybe")} aria-pressed={status === "tentative"} disabled={!!busy} onClick={() => void respond("tentative")}>
                {busy === "tentative" ? <Spinner size={12} /> : <HelpCircle />} {t("Maybe")}
              </button>
              <button type="button" className={cx("rsvp", status === "declined" && "is-on rsvp-no")} aria-pressed={status === "declined"} disabled={!!busy} onClick={() => void respond("declined")}>
                {busy === "declined" ? <Spinner size={12} /> : <X />} {t("Can't go")}
              </button>
            </div>
            <div className="invite-more">
              {note === null && (
                <button type="button" className="link-btn" onClick={() => setNote("")}>
                  <MessageSquarePlus aria-hidden /> {t("Add a note")}
                </button>
              )}
              {!proposal && (
                <button
                  type="button"
                  className="link-btn"
                  onClick={() => {
                    setProposal({ ...proposalDefaults(invite), decline: false });
                    setProposalError(null);
                  }}
                >
                  <CalendarClock aria-hidden /> {t("Propose new time")}
                </button>
              )}
              <button type="button" className="link-btn" onClick={() => void addToCalendar()}>
                <CalendarPlus aria-hidden /> {t("Add to Calendar")}
              </button>
              <label className="check-row invite-silent">
                <input type="checkbox" className="checkbox" checked={silent} onChange={(e) => setSilent(e.target.checked)} /> {t("Don't send a response")}
              </label>
            </div>
            {note !== null && (
              <div className="invite-note">
                <textarea className="textarea" rows={2} aria-label={t("Note to the organizer")} placeholder={t("A note to the organizer, sent with your answer")} value={note} autoFocus onChange={(e) => setNote(e.target.value)} />
                {silent && <p className="hint">{t("The note is only sent with a response.")}</p>}
              </div>
            )}
            {proposal && (
              <div className="invite-propose" role="group" aria-label={t("Propose new time")}>
                <div className="invite-propose-times">
                  <label className="field">
                    <span>{t("Start")}</span>
                    <input type="datetime-local" className="input input-sm" value={proposal.start} onChange={(e) => setProposal({ ...proposal, start: e.target.value })} />
                  </label>
                  <label className="field">
                    <span>{t("End")}</span>
                    <input type="datetime-local" className="input input-sm" value={proposal.end} min={proposal.start} aria-invalid={proposalError ? true : undefined} onChange={(e) => setProposal({ ...proposal, end: e.target.value })} />
                  </label>
                </div>
                <label className="check-row">
                  <input type="checkbox" className="checkbox" checked={proposal.decline} onChange={(e) => setProposal({ ...proposal, decline: e.target.checked })} /> {t("Answer “Can't go” for the original time")}
                </label>
                {proposalError && <p className="error-text">{proposalError}</p>}
                <div className="invite-propose-actions">
                  <button type="button" className="btn btn-sm" onClick={() => setProposal(null)}>
                    {t("Cancel")}
                  </button>
                  <button type="button" className="btn btn-sm btn-primary" disabled={!!busy} onClick={() => void propose()}>
                    {busy === "propose" ? <Spinner size={12} /> : null} {t("Send proposal")}
                  </button>
                </div>
              </div>
            )}
          </>
        )}
        {canceled && (
          <div className="invite-actions">
            <button type="button" className="rsvp" disabled={!!busy} onClick={() => void remove()}>
              {busy === "remove" ? <Spinner size={12} /> : <CalendarX />} {t("Remove from calendar")}
            </button>
          </div>
        )}
        {!request && !canceled && (
          <div className="invite-more">
            <button type="button" className="link-btn" onClick={() => void addToCalendar()}>
              <CalendarPlus aria-hidden /> {t("Add to Calendar")}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
