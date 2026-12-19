package gmail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// Google Calendar (batch 2J): answering invitations in the user's primary
// calendar, removing cancelled events and reading free/busy for conflicts.
// Needs the https://www.googleapis.com/auth/calendar.events scope (the
// mailbox's "calendar" grant); without it Google answers 403
// insufficientPermissions, which becomes provider.ErrNeedsPermission. These
// calls use the Calendar API's own quota, not the Gmail budget.

var _ provider.Calendar = (*Adapter)(nil)

const calendarBaseURL = "https://www.googleapis.com/calendar/v3"

// calURL builds a Calendar API URL (tests point baseURL at a fake that serves
// /calendar/v3 too).
func (a *Adapter) calURL(path string, q url.Values) string {
	base := calendarBaseURL
	if a.baseURL != defaultBaseURL {
		base = strings.TrimRight(a.baseURL, "/") + "/calendar/v3"
	}
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

// calCall performs one Calendar API call (one retry after a 401 with a
// fresh token).
func (a *Adapter) calCall(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var payload []byte
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("gmail: calendar: encode request: %w", err)
		}
		payload = b
	}
	return restutil.RetryUnauthorized(a.ts, func() error {
		var body io.Reader
		ct := ""
		if payload != nil {
			body, ct = bytes.NewReader(payload), "application/json; charset=UTF-8"
		}
		ctx, cancel := restutil.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		req, err := a.newRequest(ctx, method, a.calURL(path, q), body, ct)
		if err != nil {
			return err
		}
		resp, err := a.client.Do(req)
		if err != nil {
			return transportError(method, "calendar", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return a.calError(resp)
		}
		if out == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			return nil
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
			return fmt.Errorf("gmail: calendar %s: decode response: %w", method, err)
		}
		return nil
	})
}

// calError maps a Calendar API error. A missing scope is ErrNeedsPermission
// (never an AuthError: the mailbox itself still works).
func (a *Adapter) calError(resp *http.Response) error {
	body := restutil.ReadErrorBody(resp)
	if resp.StatusCode == http.StatusForbidden {
		var ge googleError
		_ = json.Unmarshal(body, &ge)
		reason := ""
		for _, e := range ge.Error.Errors {
			if e.Reason != "" {
				reason = e.Reason
				break
			}
		}
		herr := &restutil.HTTPError{Status: resp.StatusCode, Code: reason, Message: truncate(ge.Error.Message, 200)}
		switch {
		case reason == "insufficientPermissions" || strings.Contains(ge.Error.Message, "insufficient authentication scopes") ||
			(reason == "" && ge.Error.Status == "PERMISSION_DENIED"):
			return fmt.Errorf("%w: %v", provider.ErrNeedsPermission, herr)
		case reason == "accessNotConfigured":
			return &provider.PermanentError{Err: fmt.Errorf("the Google Calendar API isn't enabled for this Hub's Google project: %w", herr)}
		}
	}
	return mapAPIError(resp, body, a.now())
}

type gCalTime struct {
	Date     string `json:"date,omitempty"`
	DateTime string `json:"dateTime,omitempty"`
	TimeZone string `json:"timeZone,omitempty"`
}

type gCalAttendee struct {
	Email          string `json:"email"`
	DisplayName    string `json:"displayName,omitempty"`
	ResponseStatus string `json:"responseStatus,omitempty"`
	Comment        string `json:"comment,omitempty"`
	Self           bool   `json:"self,omitempty"`
	Organizer      bool   `json:"organizer,omitempty"`
}

type gCalEvent struct {
	ID                string            `json:"id"`
	ICalUID           string            `json:"iCalUID"`
	Status            string            `json:"status"`
	Summary           string            `json:"summary"`
	Start             gCalTime          `json:"start"`
	End               gCalTime          `json:"end"`
	Transparency      string            `json:"transparency"`
	EventType         string            `json:"eventType"`
	RecurringEventID  string            `json:"recurringEventId"`
	OriginalStartTime *gCalTime         `json:"originalStartTime"`
	AttendeesOmitted  bool              `json:"attendeesOmitted"`
	Attendees         []json.RawMessage `json:"attendees"`
}

type gCalList struct {
	Items         []gCalEvent `json:"items"`
	NextPageToken string      `json:"nextPageToken"`
}

// gCalData is CalendarEvent.Data: what patching one answer needs.
type gCalData struct {
	attendees []json.RawMessage
	omitted   bool
}

func parseGCalTime(t gCalTime) (time.Time, bool, bool) {
	if t.DateTime != "" {
		v, err := time.Parse(time.RFC3339, t.DateTime)
		return v, false, err == nil
	}
	if t.Date != "" {
		v, err := time.Parse("2006-01-02", t.Date)
		return v, true, err == nil
	}
	return time.Time{}, false, false
}

func fromGoogleStatus(s string) string {
	switch s {
	case "accepted":
		return "accepted"
	case "tentative":
		return "tentative"
	case "declined":
		return "declined"
	case "needsAction":
		return "needs-action"
	}
	return ""
}

func toGoogleStatus(s string) string {
	switch s {
	case "accepted", "tentative", "declined":
		return s
	}
	return "needsAction"
}

func (a *Adapter) toCalendarEvent(e gCalEvent) provider.CalendarEvent {
	ev := provider.CalendarEvent{ID: e.ID, ICalUID: e.ICalUID, Summary: e.Summary, Cancelled: e.Status == "cancelled",
		ShowAs: "busy", Data: &gCalData{attendees: e.Attendees, omitted: e.AttendeesOmitted}}
	ev.Start, ev.AllDay, _ = parseGCalTime(e.Start)
	ev.End, _, _ = parseGCalTime(e.End)
	for _, raw := range e.Attendees {
		var at gCalAttendee
		if json.Unmarshal(raw, &at) == nil && (at.Self || strings.EqualFold(at.Email, a.email)) {
			ev.MyStatus = fromGoogleStatus(at.ResponseStatus)
			break
		}
	}
	switch {
	case e.EventType == "outOfOffice":
		ev.ShowAs = "oof"
	case e.Transparency == "transparent" || ev.MyStatus == "declined":
		ev.ShowAs = "free"
	case e.Status == "tentative" || ev.MyStatus == "tentative" || ev.MyStatus == "needs-action":
		ev.ShowAs = "tentative"
	}
	return ev
}

// FindCalendarEvent implements provider.Calendar: events.list?iCalUID=… on
// the primary calendar; an occurrence through events.instances with
// originalStart.
func (a *Adapter) FindCalendarEvent(ctx context.Context, uid string, recurrenceID time.Time) (*provider.CalendarEvent, error) {
	if strings.TrimSpace(uid) == "" {
		return nil, nil
	}
	var list gCalList
	if err := a.calCall(ctx, http.MethodGet, "/calendars/primary/events", url.Values{"iCalUID": {uid}, "maxResults": {"50"}}, nil, &list); err != nil {
		if isCalNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	var master *gCalEvent
	for i := range list.Items {
		e := &list.Items[i]
		if e.Status == "cancelled" {
			continue
		}
		if !recurrenceID.IsZero() && e.OriginalStartTime != nil {
			if t, _, ok := parseGCalTime(*e.OriginalStartTime); ok && t.Equal(recurrenceID) {
				ev := a.toCalendarEvent(*e)
				return &ev, nil
			}
		}
		if master == nil || e.RecurringEventID == "" && master.RecurringEventID != "" {
			master = e
		}
	}
	if master == nil {
		return nil, nil
	}
	if recurrenceID.IsZero() {
		ev := a.toCalendarEvent(*master)
		return &ev, nil
	}
	seriesID := master.ID
	if master.RecurringEventID != "" {
		seriesID = master.RecurringEventID
	}
	var inst gCalList
	q := url.Values{"originalStart": {recurrenceID.UTC().Format(time.RFC3339)}, "maxResults": {"5"}}
	if err := a.calCall(ctx, http.MethodGet, "/calendars/primary/events/"+url.PathEscape(seriesID)+"/instances", q, nil, &inst); err != nil {
		if isCalNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	for _, e := range inst.Items {
		if e.Status != "cancelled" {
			ev := a.toCalendarEvent(e)
			return &ev, nil
		}
	}
	return nil, nil
}

func isCalNotFound(err error) bool {
	var h *restutil.HTTPError
	return errors.As(err, &h) && (h.Status == http.StatusNotFound || h.Status == http.StatusGone)
}

// RespondToCalendarEvent implements provider.Calendar: patches the user's own
// attendee entry (responseStatus, comment); sendUpdates=all tells the
// organizer (Google mails external organizers an iTIP reply).
func (a *Adapter) RespondToCalendarEvent(ctx context.Context, ev *provider.CalendarEvent, r provider.CalendarResponse) error {
	d, _ := ev.Data.(*gCalData)
	if d == nil {
		return errors.New("gmail: calendar: event has no attendee data")
	}
	attendees := make([]map[string]any, 0, len(d.attendees))
	found := false
	for _, raw := range d.attendees {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("gmail: calendar: attendee: %w", err)
		}
		email, _ := m["email"].(string)
		self, _ := m["self"].(bool)
		if !found && (self || strings.EqualFold(email, a.email)) {
			found = true
			m["responseStatus"] = toGoogleStatus(r.Status)
			if c := strings.TrimSpace(r.Comment); c != "" {
				m["comment"] = c
			}
		}
		attendees = append(attendees, m)
	}
	if !found {
		// Invited through a group or another address: Google won't let a
		// guest add themselves; the caller answers by mail.
		return errors.New("gmail: calendar: you are not on the event's guest list")
	}
	body := map[string]any{"attendees": attendees}
	if d.omitted {
		body["attendeesOmitted"] = true
	}
	send := "none"
	if r.SendResponse {
		send = "all"
	}
	return a.calCall(ctx, http.MethodPatch, "/calendars/primary/events/"+url.PathEscape(ev.ID), url.Values{"sendUpdates": {send}}, body, nil)
}

// CalendarProposesTimes implements provider.Calendar: Google Calendar has no
// API to propose a new time.
func (a *Adapter) CalendarProposesTimes() bool { return false }

// ImportCalendarEvent implements provider.Calendar with events.import (a
// private copy keyed by the iCalendar UID; nobody is notified).
func (a *Adapter) ImportCalendarEvent(ctx context.Context, in provider.CalendarImport) error {
	if in.ICalUID == "" || in.Start.IsZero() {
		return errors.New("gmail: calendar: the invitation has no UID or start")
	}
	end := in.End
	if end.IsZero() || !end.After(in.Start) {
		end = in.Start.Add(time.Hour)
		if in.AllDay {
			end = in.Start.AddDate(0, 0, 1)
		}
	}
	tz := in.TimeZone
	if tz == "" {
		tz = "UTC"
	}
	when := func(t time.Time) gCalTime {
		if in.AllDay {
			return gCalTime{Date: t.Format("2006-01-02")}
		}
		out := gCalTime{DateTime: t.UTC().Format(time.RFC3339), TimeZone: tz}
		if loc, err := time.LoadLocation(tz); err == nil {
			out.DateTime = t.In(loc).Format(time.RFC3339)
		}
		return out
	}
	attendees := make([]gCalAttendee, 0, len(in.Attendees)+1)
	mine := false
	for _, p := range in.Attendees {
		at := gCalAttendee{Email: p.Email, DisplayName: p.Name, ResponseStatus: toGoogleStatus(p.Status)}
		if in.MyEmail != "" && strings.EqualFold(p.Email, in.MyEmail) {
			at.ResponseStatus, mine = toGoogleStatus(in.MyStatus), true
		}
		attendees = append(attendees, at)
	}
	if !mine && in.MyEmail != "" {
		attendees = append(attendees, gCalAttendee{Email: in.MyEmail, ResponseStatus: toGoogleStatus(in.MyStatus)})
	}
	body := map[string]any{
		"iCalUID":   in.ICalUID,
		"summary":   in.Summary,
		"start":     when(in.Start),
		"end":       when(end),
		"status":    "confirmed",
		"attendees": attendees,
		"sequence":  in.Sequence,
	}
	if in.Description != "" {
		body["description"] = in.Description
	}
	if in.Location != "" {
		body["location"] = in.Location
	}
	if in.Organizer.Email != "" {
		body["organizer"] = map[string]string{"email": in.Organizer.Email, "displayName": in.Organizer.Name}
	}
	if in.RRule != "" && in.RecurrenceID.IsZero() {
		body["recurrence"] = []string{"RRULE:" + in.RRule}
	}
	return a.calCall(ctx, http.MethodPost, "/calendars/primary/events/import", nil, body, nil)
}

// DeleteCalendarEvent implements provider.Calendar (sendUpdates=none: the
// user is a guest; the organizer cancelled it). Already gone is success.
func (a *Adapter) DeleteCalendarEvent(ctx context.Context, ev *provider.CalendarEvent) error {
	err := a.calCall(ctx, http.MethodDelete, "/calendars/primary/events/"+url.PathEscape(ev.ID), url.Values{"sendUpdates": {"none"}}, nil, nil)
	if err != nil && isCalNotFound(err) {
		return nil
	}
	return err
}

// CalendarEvents implements provider.Calendar: events.list with
// singleEvents=true, ordered by start.
func (a *Adapter) CalendarEvents(ctx context.Context, from, to time.Time, max int) ([]provider.CalendarEvent, error) {
	if max <= 0 || max > 250 {
		max = 250
	}
	q := url.Values{
		"timeMin":      {from.UTC().Format(time.RFC3339)},
		"timeMax":      {to.UTC().Format(time.RFC3339)},
		"singleEvents": {"true"},
		"orderBy":      {"startTime"},
		"maxResults":   {fmt.Sprint(max)},
	}
	var list gCalList
	if err := a.calCall(ctx, http.MethodGet, "/calendars/primary/events", q, nil, &list); err != nil {
		return nil, err
	}
	out := make([]provider.CalendarEvent, 0, len(list.Items))
	for _, e := range list.Items {
		if e.Status == "cancelled" {
			continue
		}
		out = append(out, a.toCalendarEvent(e))
	}
	return out, nil
}
