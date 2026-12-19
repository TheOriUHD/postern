package automation

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"postern/hub/internal/api"
	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/provider"
)

// The mailbox's provider calendar for invitations (batch 2J): answering in
// Google Calendar / Outlook, removing cancelled events, conflicts, and the
// invite's .ics for "Add to Calendar".

// InviteActionResult.calendar values.
const (
	calUpdated      = "updated"
	calNotConnected = "not_connected"
	calNotFound     = "not_found"
	calUnsupported  = "unsupported"
	calFailed       = "failed"
)

// grantsReader is implemented by mail-core (mail.Service.MailboxGrants):
// which extra OAuth grants a mailbox has and whether it can have any.
type grantsReader interface {
	MailboxGrants(ctx context.Context, userID, mailboxID string) (grants []string, possible bool, err error)
}

// calendarOf finds the provider calendar of an adapter (tests replace it).
var calendarOf = func(a provider.Adapter) (provider.Calendar, bool) {
	c, ok := a.(provider.Calendar)
	return c, ok
}

// calendarAccess says up front whether the mailbox's calendar can be used:
// "" (try it), calUnsupported (no provider calendar: IMAP, JMAP) or
// calNotConnected (a Google / Microsoft mailbox without the calendar grant).
func (s *Service) calendarAccess(ctx context.Context, userID, mailboxID string) string {
	gr, ok := s.core.(grantsReader)
	if !ok {
		return ""
	}
	grants, possible, err := gr.MailboxGrants(ctx, userID, mailboxID)
	switch {
	case err != nil:
		return ""
	case !possible:
		return calUnsupported
	case !slices.Contains(grants, provider.GrantCalendar):
		return calNotConnected
	}
	return ""
}

// withCalendar runs fn with the mailbox's provider calendar and turns the
// outcome into InviteActionResult.calendar (+ calendarError). fn returns
// the calendar value for success. Errors never leave as errors: answering by
// mail still works without the calendar. fn's errors are kept out of
// WithAdapter, so a calendar failure never counts against the mailbox's
// connection.
func (s *Service) withCalendar(ctx context.Context, userID, mailboxID string, fn func(cal provider.Calendar) (string, error)) (string, string) {
	if st := s.calendarAccess(ctx, userID, mailboxID); st != "" {
		return st, ""
	}
	var (
		status string
		ferr   error
		has    bool
	)
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	err := s.core.WithAdapter(cctx, userID, mailboxID, func(a provider.Adapter, _ provider.Caps) error {
		cal, ok := calendarOf(a)
		if !ok {
			return nil
		}
		has = true
		status, ferr = fn(cal)
		return nil
	})
	switch {
	case err != nil:
		return calFailed, "The mailbox isn't connected: " + truncate(err.Error(), 200)
	case !has:
		return calUnsupported, ""
	case errors.Is(ferr, provider.ErrNeedsPermission):
		return calNotConnected, ""
	case ferr != nil:
		s.log.Warn("invite: provider calendar", "mailbox", mailboxID, "err", ferr)
		return calFailed, truncate(ferr.Error(), 300)
	}
	return status, ""
}

// inviteRoutes registers the invite routes (every engine: a device engine
// reaches the provider calendar itself).
func (s *Service) inviteRoutes(srv *api.Server) {
	srv.Handle("GET /api/v1/messages/{id}/invite/conflicts", api.Authed, s.handleInviteConflicts)
	srv.Handle("GET /api/v1/messages/{id}/invite.ics", api.Authed, s.handleInviteICS)
}

// InviteConflicts is protocol InviteConflicts.
type InviteConflicts struct {
	Calendar  string           `json:"calendar"`
	Conflicts []InviteConflict `json:"conflicts"`
	DayEvents []InviteDayEvent `json:"dayEvents"`
	Error     string           `json:"error,omitempty"`
}

// InviteConflict is one entry of InviteConflicts.conflicts.
type InviteConflict struct {
	Start   string `json:"start"`
	End     string `json:"end"`
	AllDay  bool   `json:"allDay"`
	Summary string `json:"summary,omitempty"`
	Status  string `json:"status"` // busy | tentative | oof
}

// InviteDayEvent is one entry of InviteConflicts.dayEvents.
type InviteDayEvent struct {
	Start   string `json:"start"`
	End     string `json:"end"`
	AllDay  bool   `json:"allDay"`
	Summary string `json:"summary,omitempty"`
}

const (
	isoLayout    = "2006-01-02T15:04:05.000Z"
	maxDayEvents = 10
)

func (s *Service) inviteOf(ctx context.Context, userID, messageID string) (*mailapi.Content, *mailapi.CalendarInvite, error) {
	content, err := s.core.MessageContent(ctx, userID, messageID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, nil, httpx.NotFound("Message")
		}
		return nil, nil, httpx.Internal(err)
	}
	if strings.TrimSpace(content.ICS) == "" {
		return nil, nil, httpx.NotFound("Calendar invitation")
	}
	inv, err := mailmime.ParseInvite(content.ICS, nil)
	if err != nil {
		return content, nil, httpx.BadRequest("The calendar invitation could not be read")
	}
	return content, inv, nil
}

// handleInviteConflicts serves GET /api/v1/messages/{id}/invite/conflicts:
// the mailbox calendar's events overlapping the invite (busy, tentative,
// out of office) and that day's other events (in the user's time zone, at
// most 10); the invite's own event is left out.
func (s *Service) handleInviteConflicts(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	content, inv, err := s.inviteOf(ctx, p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	out, err := s.inviteConflicts(ctx, p.UserID, content.Message.MailboxID, inv)
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}

func (s *Service) inviteConflicts(ctx context.Context, userID, mailboxID string, inv *mailapi.CalendarInvite) (*InviteConflicts, error) {
	start, end := parseISO(inv.Start), parseISO(inv.End)
	if start.IsZero() {
		return nil, httpx.BadRequest("The calendar invitation has no start")
	}
	if !end.After(start) {
		end = start.Add(time.Hour)
		if inv.AllDay {
			end = start.AddDate(0, 0, 1)
		}
	}
	loc := s.location(ctx, userID)
	var dayStart time.Time
	if inv.AllDay {
		// An all-day date is the same calendar day everywhere.
		dayStart = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	} else {
		ls := start.In(loc)
		dayStart = time.Date(ls.Year(), ls.Month(), ls.Day(), 0, 0, 0, 0, loc)
	}
	dayEnd := dayStart.AddDate(0, 0, 1)
	if inv.AllDay {
		// Busy time of the invite in the user's zone.
		start, end = dayStart, time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc)
	}
	from, to := dayStart, dayEnd
	if start.Before(from) {
		from = start
	}
	if end.After(to) {
		to = end
	}
	out := &InviteConflicts{Calendar: "connected", Conflicts: []InviteConflict{}, DayEvents: []InviteDayEvent{}}
	var events []provider.CalendarEvent
	st, cerr := s.withCalendar(ctx, userID, mailboxID, func(cal provider.Calendar) (string, error) {
		evs, err := cal.CalendarEvents(ctx, from, to, 100)
		events = evs
		return calUpdated, err
	})
	switch st {
	case calUnsupported:
		out.Calendar = "unsupported"
		return out, nil
	case calNotConnected:
		out.Calendar = "not_connected"
		return out, nil
	case calFailed:
		out.Error = cerr
		return out, nil
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Start.Before(events[j].Start) })
	for _, ev := range events {
		if ev.Cancelled || ev.MyStatus == "declined" || isInviteItself(ev, inv, start, end) {
			continue
		}
		evEnd := ev.End
		if !evEnd.After(ev.Start) {
			evEnd = ev.Start.Add(time.Minute)
		}
		if ev.Start.Before(end) && evEnd.After(start) && ev.ShowAs != "free" {
			out.Conflicts = append(out.Conflicts, InviteConflict{Start: iso(ev.Start), End: iso(ev.End), AllDay: ev.AllDay,
				Summary: ev.Summary, Status: ev.ShowAs})
		}
		if ev.Start.Before(dayEnd) && evEnd.After(dayStart) && len(out.DayEvents) < maxDayEvents {
			out.DayEvents = append(out.DayEvents, InviteDayEvent{Start: iso(ev.Start), End: iso(ev.End), AllDay: ev.AllDay, Summary: ev.Summary})
		}
	}
	return out, nil
}

// isInviteItself: the calendar's own copy of the invitation (the same UID,
// or — Graph gives each occurrence its own iCalUId — the same title at the
// same time).
func isInviteItself(ev provider.CalendarEvent, inv *mailapi.CalendarInvite, start, end time.Time) bool {
	if inv.UID != "" && ev.ICalUID == inv.UID {
		return true
	}
	return ev.Start.Equal(start) && ev.End.Equal(end) && strings.EqualFold(strings.TrimSpace(ev.Summary), strings.TrimSpace(inv.Summary))
}

func iso(t time.Time) string { return t.UTC().Format(isoLayout) }

// handleInviteICS serves GET /api/v1/messages/{id}/invite.ics: the
// invitation's calendar object as sent, for "Add to Calendar".
func (s *Service) handleInviteICS(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	content, err := s.core.MessageContent(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return httpx.NotFound("Message")
		}
		return httpx.Internal(err)
	}
	if strings.TrimSpace(content.ICS) == "" {
		return httpx.NotFound("Calendar invitation")
	}
	h := w.Header()
	h.Set("Content-Type", "text/calendar; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="invite.ics"`)
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(content.ICS))
	return nil
}
