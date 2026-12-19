package microsoft

import (
	"context"
	"errors"
	"html"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// Outlook's automatic replies (mailboxSettings.automaticRepliesSetting).
// Reading needs MailboxSettings.Read, changing MailboxSettings.ReadWrite (the
// "mailSettings" grant); a 403 without them is provider.ErrNeedsPermission.
//
// Mapping to provider.Vacation:
//   - status disabled / alwaysEnabled / scheduled ↔ Enabled + Start/End.
//     Graph wants both ends of a schedule: an open end is written as
//     openEndYears from the start and read back as open.
//   - internalReplyMessage ↔ Message, externalReplyMessage ↔
//     ExternalMessage ("" = the same text). Both are HTML at Graph.
//   - externalAudience none ↔ ContactsOnly ("only my organisation"); all and
//     contactsOnly read as false, and a write with ContactsOnly false keeps
//     contactsOnly when that is what the mailbox has.
//   - Outlook's automatic replies have no subject: Subject is not stored.

var _ provider.VacationResponder = (*Adapter)(nil)

const openEndYears = 10

type graphDateTime struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

type autoReplies struct {
	Status                 string         `json:"status"`
	ExternalAudience       string         `json:"externalAudience,omitempty"`
	ScheduledStartDateTime *graphDateTime `json:"scheduledStartDateTime,omitempty"`
	ScheduledEndDateTime   *graphDateTime `json:"scheduledEndDateTime,omitempty"`
	InternalReplyMessage   string         `json:"internalReplyMessage"`
	ExternalReplyMessage   string         `json:"externalReplyMessage"`
}

const autoRepliesPath = "/me/mailboxSettings/automaticRepliesSetting"

// VacationVia implements provider.VacationResponder.
func (a *Adapter) VacationVia() string { return "graph" }

func (a *Adapter) getAutoReplies(ctx context.Context) (*autoReplies, error) {
	var ar autoReplies
	if err := a.getJSON(ctx, autoRepliesPath, &ar); err != nil {
		return nil, settingsError(err)
	}
	return &ar, nil
}

// GetVacation implements provider.VacationResponder.
func (a *Adapter) GetVacation(ctx context.Context) (*provider.Vacation, error) {
	ar, err := a.getAutoReplies(ctx)
	if err != nil {
		return nil, err
	}
	v := &provider.Vacation{
		Enabled:      ar.Status == "alwaysEnabled" || ar.Status == "scheduled",
		Message:      htmlToText(ar.InternalReplyMessage),
		ContactsOnly: ar.ExternalAudience == "none",
	}
	if ext := htmlToText(ar.ExternalReplyMessage); ext != v.Message {
		v.ExternalMessage = ext
	}
	if ar.Status == "scheduled" {
		v.Start = parseGraphTime(ar.ScheduledStartDateTime)
		v.End = parseGraphTime(ar.ScheduledEndDateTime)
		if !v.Start.IsZero() && v.End.Sub(v.Start) >= (openEndYears-1)*365*24*time.Hour {
			v.End = time.Time{}
		}
	}
	return v, nil
}

// SetVacation implements provider.VacationResponder.
func (a *Adapter) SetVacation(ctx context.Context, v provider.Vacation) error {
	cur, err := a.getAutoReplies(ctx)
	if err != nil {
		return err
	}
	ar := autoReplies{Status: "disabled", ExternalAudience: "all"}
	if v.ContactsOnly {
		ar.ExternalAudience = "none"
	} else if cur.ExternalAudience == "contactsOnly" {
		ar.ExternalAudience = "contactsOnly"
	}
	ar.InternalReplyMessage = textToHTML(v.Message)
	ext := v.ExternalMessage
	if strings.TrimSpace(ext) == "" {
		ext = v.Message
	}
	ar.ExternalReplyMessage = textToHTML(ext)
	if v.Enabled {
		ar.Status = "alwaysEnabled"
		if !v.Start.IsZero() || !v.End.IsZero() {
			start, end := v.Start, v.End
			if start.IsZero() {
				start = a.now()
			}
			if end.IsZero() {
				end = start.AddDate(openEndYears, 0, 0)
			}
			ar.Status = "scheduled"
			ar.ScheduledStartDateTime = graphTime(start)
			ar.ScheduledEndDateTime = graphTime(end)
		}
	}
	body := map[string]any{"automaticRepliesSetting": ar}
	if err := a.sendJSON(ctx, http.MethodPatch, "/me/mailboxSettings", body, nil); err != nil {
		return settingsError(err)
	}
	return nil
}

func graphTime(t time.Time) *graphDateTime {
	return &graphDateTime{DateTime: t.UTC().Format("2006-01-02T15:04:05.0000000"), TimeZone: "UTC"}
}

// parseGraphTime reads a dateTimeTimeZone. Graph answers in the zone it was
// written in (UTC from Postern) or the mailbox's zone; IANA names are
// honoured, Windows zone names fall back to UTC.
func parseGraphTime(g *graphDateTime) time.Time {
	if g == nil || g.DateTime == "" {
		return time.Time{}
	}
	loc := time.UTC
	if tz := strings.TrimSpace(g.TimeZone); tz != "" && !strings.EqualFold(tz, "UTC") {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05.9999999", "2006-01-02T15:04:05", time.RFC3339Nano} {
		if t, err := time.ParseInLocation(layout, g.DateTime, loc); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// textToHTML is the plain message as the simple HTML Outlook stores.
func textToHTML(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if s == "" {
		return ""
	}
	return "<html><body><div>" + strings.ReplaceAll(html.EscapeString(s), "\n", "<br>") + "</div></body></html>"
}

func htmlToText(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return strings.TrimSpace(mimebuild.HTMLToText(s))
}

// settingsError turns Graph's 403 for a missing MailboxSettings permission
// into provider.ErrNeedsPermission (mail access itself is fine, so this must
// not look like a sign-in problem).
func settingsError(err error) error {
	var he *restutil.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusForbidden && !isThrottleCode(he.Code) && !permanent403[strings.ToLower(he.Code)] {
		return provider.ErrNeedsPermission
	}
	return err
}
