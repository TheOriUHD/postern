import type { CalendarInvite, ID } from "@postern/protocol";
import { Check, HelpCircle, MapPin, Users, X } from "lucide-react";
import { useSettings } from "../../app/hooks";
import { useMC } from "../../app/session";
import { cx } from "../../components/ui";
import { getLocale, plural, t } from "../../lib/i18n";

/** "Mar 12, 09:00 – 10:30", "Mar 12 – 14", "Mar 12, 09:00 – Mar 13, 17:00", all in the app's language. */
export function inviteWhen(start: Date, end: Date | undefined, allDay: boolean, opts: { locale: string; hour12?: boolean }): string {
  const base: Intl.DateTimeFormatOptions = allDay ? { weekday: "short", month: "short", day: "numeric" } : { weekday: "short", month: "short", day: "numeric", hour: "numeric", minute: "2-digit", hour12: opts.hour12 };
  const f = new Intl.DateTimeFormat(opts.locale, base);
  // An all-day event ends at midnight after its last day.
  const last = end && allDay ? new Date(end.getTime() - 1) : end;
  const text = last && last.getTime() > start.getTime() ? f.formatRange(start, last) : f.format(start);
  return allDay ? `${text} · ${t("All day")}` : text;
}

export function InviteCard({ invite, messageId }: { invite: CalendarInvite; messageId: ID }) {
  const mc = useMC();
  const settings = useSettings();
  const locale = getLocale();
  const start = new Date(invite.start);
  const end = invite.end ? new Date(invite.end) : undefined;
  const month = start.toLocaleString(locale, { month: "short" });
  const canceled = invite.method === "CANCEL";
  const respond = (r: "accepted" | "tentative" | "declined") => mc.commands.respondInvite(messageId, r);
  const status = invite.myStatus;
  const going = invite.attendees.filter((a) => a.status === "accepted").length;
  return (
    <div className={cx("invite", canceled && "is-canceled")}>
      <div className="invite-date" aria-hidden>
        <span className="invite-month">{month}</span>
        <span className="invite-day tabular">{start.getDate()}</span>
      </div>
      <div className="invite-main">
        <div className="invite-title">
          {canceled && <span className="chip invite-cancel">{t("Canceled")}</span>}
          {invite.summary}
        </div>
        <div className="invite-when tabular">
          {inviteWhen(start, end, invite.allDay, { locale, hour12: settings.timeFormat === "12h" ? true : settings.timeFormat === "24h" ? false : undefined })}
        </div>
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
        {!canceled && invite.method === "REQUEST" && (
          <div className="invite-actions" role="group" aria-label={t("Your response")}>
            <button type="button" className={cx("rsvp", status === "accepted" && "is-on rsvp-yes")} aria-pressed={status === "accepted"} onClick={() => respond("accepted")}>
              <Check /> {t("Going")}
            </button>
            <button type="button" className={cx("rsvp", status === "tentative" && "is-on rsvp-maybe")} aria-pressed={status === "tentative"} onClick={() => respond("tentative")}>
              <HelpCircle /> {t("Maybe")}
            </button>
            <button type="button" className={cx("rsvp", status === "declined" && "is-on rsvp-no")} aria-pressed={status === "declined"} onClick={() => respond("declined")}>
              <X /> {t("Can't go")}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
