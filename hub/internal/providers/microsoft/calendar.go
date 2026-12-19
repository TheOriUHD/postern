package microsoft

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/provider"
)

// Outlook calendar through Graph (batch 2J): answering invitations
// (accept / tentativelyAccept / decline, with a comment, with or without
// telling the organizer, with a proposed new time), removing cancelled
// events and reading the calendar view for conflicts. Needs the
// Calendars.ReadWrite scope (the mailbox's "calendar" grant); Graph's 403
// ErrorAccessDenied becomes provider.ErrNeedsPermission. Exchange puts an
// invitation in the calendar (tentative) when it arrives, so Graph has no
// import: an event that isn't there is reported as not found and the caller
// answers by mail.

var _ provider.Calendar = (*Adapter)(nil)

// preferUTC asks Graph for event times in UTC.
const preferUTC = `outlook.timezone="UTC"`

const graphEventSelect = "id,iCalUId,subject,start,end,isAllDay,showAs,isCancelled,responseStatus,type,seriesMasterId,originalStart"

type graphCalTime struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

type graphEvent struct {
	ID             string       `json:"id"`
	ICalUID        string       `json:"iCalUId"`
	Subject        string       `json:"subject"`
	Start          graphCalTime `json:"start"`
	End            graphCalTime `json:"end"`
	IsAllDay       bool         `json:"isAllDay"`
	ShowAs         string       `json:"showAs"`
	IsCancelled    bool         `json:"isCancelled"`
	Type           string       `json:"type"`
	SeriesMasterID string       `json:"seriesMasterId"`
	OriginalStart  string       `json:"originalStart"`
	ResponseStatus *struct {
		Response string `json:"response"`
	} `json:"responseStatus"`
}

type graphEventList struct {
	Value []graphEvent `json:"value"`
}

// calendarErr turns Graph's "access denied" (the token lacks
// Calendars.ReadWrite) into ErrNeedsPermission: the mailbox itself is fine,
// so it must never surface as an AuthError.
func calendarErr(err error) error {
	if err == nil {
		return nil
	}
	if st, code := errCode(err); st == http.StatusForbidden && !isThrottleCode(code) && !permanent403[strings.ToLower(code)] {
		return fmt.Errorf("%w: %v", provider.ErrNeedsPermission, err)
	}
	return err
}

func parseGraphCalTime(t graphCalTime) (time.Time, bool) {
	v := strings.TrimSpace(t.DateTime)
	if v == "" {
		return time.Time{}, false
	}
	loc := time.UTC
	if tz := strings.TrimSpace(t.TimeZone); tz != "" && !strings.EqualFold(tz, "UTC") {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05.9999999", "2006-01-02T15:04:05", time.RFC3339Nano} {
		if p, err := time.ParseInLocation(layout, v, loc); err == nil {
			return p, true
		}
	}
	return time.Time{}, false
}

func graphMyStatus(e graphEvent) string {
	if e.ResponseStatus == nil {
		return ""
	}
	switch e.ResponseStatus.Response {
	case "accepted":
		return "accepted"
	case "tentativelyAccepted":
		return "tentative"
	case "declined":
		return "declined"
	case "notResponded", "none":
		return "needs-action"
	}
	return "" // organizer
}

func toCalendarEvent(e graphEvent) provider.CalendarEvent {
	ev := provider.CalendarEvent{ID: e.ID, ICalUID: e.ICalUID, Summary: e.Subject, AllDay: e.IsAllDay,
		Cancelled: e.IsCancelled, MyStatus: graphMyStatus(e)}
	ev.Start, _ = parseGraphCalTime(e.Start)
	ev.End, _ = parseGraphCalTime(e.End)
	switch strings.ToLower(e.ShowAs) {
	case "free", "workingelsewhere":
		ev.ShowAs = "free"
	case "tentative":
		ev.ShowAs = "tentative"
	case "oof":
		ev.ShowAs = "oof"
	default:
		ev.ShowAs = "busy"
	}
	return ev
}

func (a *Adapter) listEvents(ctx context.Context, p string) ([]graphEvent, error) {
	var out graphEventList
	if err := a.getJSON(ctx, p, &out, preferUTC); err != nil {
		return nil, calendarErr(err)
	}
	return out.Value, nil
}

// FindCalendarEvent implements provider.Calendar: /me/events filtered by
// iCalUId (single events and series masters); an occurrence through
// /me/events/{id}/instances around the RECURRENCE-ID, matched on
// originalStart.
func (a *Adapter) FindCalendarEvent(ctx context.Context, uid string, recurrenceID time.Time) (*provider.CalendarEvent, error) {
	if strings.TrimSpace(uid) == "" {
		return nil, nil
	}
	q := url.Values{
		"$filter": {"iCalUId eq '" + strings.ReplaceAll(uid, "'", "''") + "'"},
		"$select": {graphEventSelect},
		"$top":    {"10"},
	}
	items, err := a.listEvents(ctx, "/me/events?"+q.Encode())
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	var master *graphEvent
	for i := range items {
		e := &items[i]
		if master == nil || e.Type == "seriesMaster" {
			master = e
		}
	}
	if master == nil {
		return nil, nil
	}
	if recurrenceID.IsZero() || master.Type != "seriesMaster" {
		ev := toCalendarEvent(*master)
		return &ev, nil
	}
	iq := url.Values{
		"startDateTime": {recurrenceID.Add(-48 * time.Hour).UTC().Format(time.RFC3339)},
		"endDateTime":   {recurrenceID.Add(48 * time.Hour).UTC().Format(time.RFC3339)},
		"$select":       {graphEventSelect},
		"$top":          {"50"},
	}
	inst, err := a.listEvents(ctx, "/me/events/"+url.PathEscape(master.ID)+"/instances?"+iq.Encode())
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	for _, e := range inst {
		if t, err := time.Parse(time.RFC3339Nano, e.OriginalStart); err == nil && t.Equal(recurrenceID) {
			ev := toCalendarEvent(e)
			return &ev, nil
		}
	}
	return nil, nil
}

// RespondToCalendarEvent implements provider.Calendar: POST
// /me/events/{id}/accept | tentativelyAccept | decline. With sendResponse
// Exchange mails the organizer the answer (and the proposed new time).
func (a *Adapter) RespondToCalendarEvent(ctx context.Context, ev *provider.CalendarEvent, r provider.CalendarResponse) error {
	var action string
	switch r.Status {
	case "accepted":
		action = "accept"
	case "tentative":
		action = "tentativelyAccept"
	case "declined":
		action = "decline"
	default:
		return fmt.Errorf("microsoft: calendar: unknown response %q", r.Status)
	}
	body := map[string]any{"sendResponse": r.SendResponse}
	if c := strings.TrimSpace(r.Comment); c != "" {
		body["comment"] = c
	}
	if !r.ProposedStart.IsZero() && !r.ProposedEnd.IsZero() && action != "accept" {
		body["proposedNewTime"] = map[string]any{
			"start": graphCalTime{DateTime: r.ProposedStart.UTC().Format("2006-01-02T15:04:05"), TimeZone: "UTC"},
			"end":   graphCalTime{DateTime: r.ProposedEnd.UTC().Format("2006-01-02T15:04:05"), TimeZone: "UTC"},
		}
		body["sendResponse"] = true // Graph requires it with a proposal
	}
	return calendarErr(a.sendJSON(ctx, http.MethodPost, "/me/events/"+url.PathEscape(ev.ID)+"/"+action, body, nil))
}

// CalendarProposesTimes implements provider.Calendar.
func (a *Adapter) CalendarProposesTimes() bool { return true }

// ImportCalendarEvent implements provider.Calendar: Graph can't add an
// invitation from its iCalendar form (and Exchange adds invitations itself).
func (a *Adapter) ImportCalendarEvent(context.Context, provider.CalendarImport) error {
	return provider.ErrNotSupported
}

// DeleteCalendarEvent implements provider.Calendar (DELETE /me/events/{id};
// already gone is success).
func (a *Adapter) DeleteCalendarEvent(ctx context.Context, ev *provider.CalendarEvent) error {
	_, _, err := a.request(ctx, http.MethodDelete, "/me/events/"+url.PathEscape(ev.ID), nil, "", 0)
	if err != nil && isNotFound(err) {
		return nil
	}
	return calendarErr(err)
}

// CalendarEvents implements provider.Calendar: /me/calendarView (occurrences
// expanded) ordered by start.
func (a *Adapter) CalendarEvents(ctx context.Context, from, to time.Time, max int) ([]provider.CalendarEvent, error) {
	if max <= 0 || max > 250 {
		max = 250
	}
	q := url.Values{
		"startDateTime": {from.UTC().Format(time.RFC3339)},
		"endDateTime":   {to.UTC().Format(time.RFC3339)},
		"$select":       {graphEventSelect},
		"$orderby":      {"start/dateTime"},
		"$top":          {fmt.Sprint(max)},
	}
	items, err := a.listEvents(ctx, "/me/calendarView?"+q.Encode())
	if err != nil {
		return nil, err
	}
	out := make([]provider.CalendarEvent, 0, len(items))
	for _, e := range items {
		if e.IsCancelled {
			continue
		}
		out = append(out, toCalendarEvent(e))
	}
	return out, nil
}
