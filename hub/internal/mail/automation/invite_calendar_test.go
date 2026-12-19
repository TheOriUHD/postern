package automation

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gomail "github.com/emersion/go-message/mail"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// fakeCalendar is a provider.Calendar recording what the Hub asked.
type fakeCalendar struct {
	proposes  bool
	event     *provider.CalendarEvent
	findErr   error
	importErr error
	events    []provider.CalendarEvent

	foundUID     string
	foundRID     time.Time
	responses    []provider.CalendarResponse
	imports      []provider.CalendarImport
	deleted      []string
	listFrom     time.Time
	listTo       time.Time
	listedEvents bool
}

func (f *fakeCalendar) FindCalendarEvent(_ context.Context, uid string, rid time.Time) (*provider.CalendarEvent, error) {
	f.foundUID, f.foundRID = uid, rid
	return f.event, f.findErr
}
func (f *fakeCalendar) RespondToCalendarEvent(_ context.Context, _ *provider.CalendarEvent, r provider.CalendarResponse) error {
	f.responses = append(f.responses, r)
	return nil
}
func (f *fakeCalendar) CalendarProposesTimes() bool { return f.proposes }
func (f *fakeCalendar) ImportCalendarEvent(_ context.Context, in provider.CalendarImport) error {
	if f.importErr != nil {
		return f.importErr
	}
	f.imports = append(f.imports, in)
	return nil
}
func (f *fakeCalendar) DeleteCalendarEvent(_ context.Context, ev *provider.CalendarEvent) error {
	f.deleted = append(f.deleted, ev.ID)
	return nil
}
func (f *fakeCalendar) CalendarEvents(_ context.Context, from, to time.Time, _ int) ([]provider.CalendarEvent, error) {
	f.listFrom, f.listTo, f.listedEvents = from, to, true
	return f.events, f.findErr
}

func withFakeCalendar(t *testing.T, fc *fakeCalendar) {
	old := calendarOf
	calendarOf = func(provider.Adapter) (provider.Calendar, bool) {
		if fc == nil {
			return nil, false
		}
		return fc, true
	}
	t.Cleanup(func() { calendarOf = old })
}

func addInvite(h *harness, id, icsText string) {
	m := mailapi.Message{ID: id, ThreadID: "thr_" + id, MailboxID: "mbx_work", From: mailapi.Address{Name: "Olga", Email: "olga@corp.test"},
		To: []mailapi.Address{{Email: "alice@acme.test"}}, Subject: "Invitation: Quarterly planning", MessageIDHeader: id + "@corp.test"}
	h.core.AddMessage(user1, mailapi.Content{Message: m, ICS: icsText})
}

// sentCalendar returns the decoded text/calendar part and the decoded text
// of a sent mail.
func sentCalendar(t *testing.T, raw []byte) (cal, text string) {
	t.Helper()
	r, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p.Body)
		switch ct := p.Header.Get("Content-Type"); {
		case strings.HasPrefix(ct, "text/calendar"):
			cal = string(b)
		case strings.HasPrefix(ct, "text/plain"):
			text = string(b)
		}
	}
	return cal, text
}

func TestInviteRespondInProviderCalendar(t *testing.T) {
	h := newHarness(t, false)
	fc := &fakeCalendar{event: &provider.CalendarEvent{ID: "ev1", ICalUID: "evt-123@corp.test"}}
	withFakeCalendar(t, fc)
	addInvite(h, "msg_inv", inviteICS)

	data, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.respond", MessageID: "msg_inv",
		Response: "accepted", Comment: "Looking forward"})
	if err != nil {
		t.Fatal(err)
	}
	res := data.(InviteActionResult)
	if res != (InviteActionResult{Status: "accepted", Sent: true, Calendar: "updated"}) {
		t.Errorf("result: %+v", res)
	}
	if fc.foundUID != "evt-123@corp.test" || !fc.foundRID.IsZero() {
		t.Errorf("looked up %q %v", fc.foundUID, fc.foundRID)
	}
	if len(fc.responses) != 1 || fc.responses[0] != (provider.CalendarResponse{Status: "accepted", Comment: "Looking forward", SendResponse: true}) {
		t.Errorf("calendar answer: %+v", fc.responses)
	}
	if n := len(h.core.Adapter.Messages()); n != 0 {
		t.Errorf("the calendar told the organizer; the Hub must not mail too (%d sent)", n)
	}
	if h.core.InviteStatus["msg_inv"] != "accepted" {
		t.Errorf("status: %v", h.core.InviteStatus)
	}

	// Don't send a response: the calendar records it quietly, nothing is mailed.
	data, err = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.respond", MessageID: "msg_inv",
		Response: "declined", SendResponse: mailapi.Bool(false)})
	if err != nil {
		t.Fatal(err)
	}
	if res := data.(InviteActionResult); res.Sent || res.Calendar != "updated" || fc.responses[1].SendResponse {
		t.Errorf("quiet answer: %+v %+v", res, fc.responses[1])
	}
	if n := len(h.core.Adapter.Messages()); n != 0 {
		t.Errorf("sendResponse false sent %d mails", n)
	}
}

func TestInviteRespondFallsBackToMail(t *testing.T) {
	h := newHarness(t, false)
	fc := &fakeCalendar{importErr: provider.ErrNotSupported} // Graph: not in the calendar, no import
	withFakeCalendar(t, fc)
	addInvite(h, "msg_inv", inviteICS)
	data, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.respond", MessageID: "msg_inv",
		Response: "tentative", Comment: "Might be late, sorry"})
	if err != nil {
		t.Fatal(err)
	}
	if res := data.(InviteActionResult); res != (InviteActionResult{Status: "tentative", Sent: true, Calendar: "not_found"}) {
		t.Errorf("result: %+v", res)
	}
	sent := h.core.Adapter.Messages()
	if len(sent) != 1 {
		t.Fatalf("sent %d", len(sent))
	}
	cal, text := sentCalendar(t, sent[0].Raw)
	if !strings.Contains(text, "Might be late, sorry") || !strings.Contains(cal, "COMMENT:Might be late\\, sorry") {
		t.Errorf("the mail should carry the note:\n%s\n%s", text, cal)
	}

	// Google: not in the calendar yet → imported with the answer, and mailed.
	fc2 := &fakeCalendar{}
	withFakeCalendar(t, fc2)
	data, err = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.respond", MessageID: "msg_inv", Response: "accepted"})
	if err != nil {
		t.Fatal(err)
	}
	if res := data.(InviteActionResult); res.Calendar != "updated" || !res.Sent || len(fc2.imports) != 1 {
		t.Fatalf("import: %+v %+v", res, fc2.imports)
	}
	in := fc2.imports[0]
	if in.ICalUID != "evt-123@corp.test" || in.MyStatus != "accepted" || in.MyEmail != "Alice@ACME.test" || in.TimeZone != "Europe/Berlin" ||
		in.Description != "Agenda attached" || !in.Start.Equal(time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)) || in.Sequence != 2 {
		t.Errorf("import: %+v", in)
	}
	if len(h.core.Adapter.Messages()) != 2 {
		t.Errorf("an imported copy doesn't tell the organizer: the Hub mails")
	}

	// No calendar grant: answered by mail, the app offers "Connect calendar".
	withFakeCalendar(t, &fakeCalendar{findErr: provider.ErrNeedsPermission})
	data, _ = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.respond", MessageID: "msg_inv", Response: "accepted"})
	if res := data.(InviteActionResult); res.Calendar != "not_connected" || !res.Sent {
		t.Errorf("needs permission: %+v", res)
	}
	// IMAP: no provider calendar.
	withFakeCalendar(t, nil)
	data, _ = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.respond", MessageID: "msg_inv", Response: "accepted"})
	if res := data.(InviteActionResult); res.Calendar != "unsupported" || !res.Sent {
		t.Errorf("unsupported: %+v", res)
	}
}

func TestInviteProposeNewTime(t *testing.T) {
	h := newHarness(t, false)
	// Google: no propose API → quiet tentative in the calendar + COUNTER mail.
	fc := &fakeCalendar{event: &provider.CalendarEvent{ID: "ev1"}}
	withFakeCalendar(t, fc)
	addInvite(h, "msg_inv", inviteICS)
	data, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.propose", MessageID: "msg_inv",
		Start: "2026-11-11T13:00:00.000Z", End: "2026-11-11T14:00:00.000Z", Comment: "Afternoon?"})
	if err != nil {
		t.Fatal(err)
	}
	if res := data.(InviteActionResult); res != (InviteActionResult{Status: "tentative", Sent: true, Calendar: "updated"}) {
		t.Errorf("result: %+v", res)
	}
	if len(fc.responses) != 1 || fc.responses[0].SendResponse || fc.responses[0].Status != "tentative" || !fc.responses[0].ProposedStart.IsZero() {
		t.Errorf("calendar: %+v", fc.responses)
	}
	sent := h.core.Adapter.Messages()
	if len(sent) != 1 {
		t.Fatalf("sent %d", len(sent))
	}
	raw := string(sent[0].Raw)
	if !strings.Contains(raw, "method=COUNTER") || !strings.Contains(raw, "New time proposed: Quarterly planning") {
		t.Errorf("counter mail:\n%s", raw)
	}
	cal, _ := sentCalendar(t, sent[0].Raw)
	for _, want := range []string{"METHOD:COUNTER", "DTSTART:20261111T130000Z", "DTEND:20261111T140000Z", "COMMENT:Afternoon?",
		"PARTSTAT=TENTATIVE", "UID:evt-123@corp.test", "SEQUENCE:2"} {
		if !strings.Contains(cal, want) {
			t.Errorf("COUNTER missing %q:\n%s", want, cal)
		}
	}

	// Graph: the proposal goes with the answer; nothing mailed by the Hub.
	fc2 := &fakeCalendar{proposes: true, event: &provider.CalendarEvent{ID: "AAMk"}}
	withFakeCalendar(t, fc2)
	data, err = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.propose", MessageID: "msg_inv",
		Start: "2026-11-11T13:00:00Z", End: "2026-11-11T14:00:00Z", Response: "declined"})
	if err != nil {
		t.Fatal(err)
	}
	r := fc2.responses[0]
	if res := data.(InviteActionResult); res.Status != "declined" || !res.Sent || res.Calendar != "updated" ||
		!r.SendResponse || !r.ProposedStart.Equal(time.Date(2026, 11, 11, 13, 0, 0, 0, time.UTC)) {
		t.Errorf("graph propose: %+v %+v", res, r)
	}
	if len(h.core.Adapter.Messages()) != 1 {
		t.Error("Graph sent the proposal; the Hub must not mail a COUNTER too")
	}
	if _, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.propose", MessageID: "msg_inv",
		Start: "2026-11-11T14:00:00Z", End: "2026-11-11T13:00:00Z"}); errCode(err) != "invalid_request" {
		t.Errorf("end before start: %v", err)
	}
}

func TestInviteRemoveCancelledEvent(t *testing.T) {
	h := newHarness(t, false)
	fc := &fakeCalendar{event: &provider.CalendarEvent{ID: "occ9"}}
	withFakeCalendar(t, fc)
	cancel := strings.Replace(strings.Replace(inviteICS, "METHOD:REQUEST", "METHOD:CANCEL", 1),
		"SEQUENCE:2\r\n", "SEQUENCE:3\r\nRECURRENCE-ID:20261110T090000Z\r\n", 1)
	addInvite(h, "msg_cancel", cancel)
	data, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.removeEvent", MessageID: "msg_cancel"})
	if err != nil {
		t.Fatal(err)
	}
	if res := data.(InviteActionResult); res != (InviteActionResult{Calendar: "updated"}) {
		t.Errorf("result: %+v", res)
	}
	if len(fc.deleted) != 1 || !fc.foundRID.Equal(time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("deleted %v (occurrence %v)", fc.deleted, fc.foundRID)
	}
	addInvite(h, "msg_inv", inviteICS)
	if _, err := h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.removeEvent", MessageID: "msg_inv"}); errCode(err) != "invalid_request" {
		t.Errorf("a REQUEST can't be removed: %v", err)
	}
	fc.event = nil
	data, _ = h.svc.HandleCommand(context.Background(), user1, mailapi.Command{Type: "invite.removeEvent", MessageID: "msg_cancel"})
	if res := data.(InviteActionResult); res.Calendar != "not_found" || res.Sent {
		t.Errorf("not found: %+v", res)
	}
}

func TestInviteReplyAnswersTheOccurrence(t *testing.T) {
	inst := strings.Replace(inviteICS, "SEQUENCE:2\r\n", "SEQUENCE:2\r\nRECURRENCE-ID;TZID=Europe/Berlin:20261110T100000\r\n", 1)
	rep, err := BuildInviteAnswer(inst, ReplyOptions{AttendeeEmail: "alice@acme.test", Response: "declined", Comment: "On holiday; back on the 20th", Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	s := string(rep.ICS)
	for _, want := range []string{"METHOD:REPLY", "RECURRENCE-ID;TZID=Europe/Berlin:20261110T100000", "PARTSTAT=DECLINED",
		`COMMENT:On holiday\; back on the 20th`} {
		if !strings.Contains(s, want) {
			t.Errorf("reply missing %q:\n%s", want, s)
		}
	}
	// A series with one changed occurrence: the series is answered.
	series := strings.Replace(inviteICS, "END:VEVENT\r\n", "RRULE:FREQ=WEEKLY\r\nEND:VEVENT\r\nBEGIN:VEVENT\r\nUID:evt-123@corp.test\r\n"+
		"RECURRENCE-ID;TZID=Europe/Berlin:20261117T100000\r\nDTSTART;TZID=Europe/Berlin:20261117T120000\r\nDTEND;TZID=Europe/Berlin:20261117T130000\r\n"+
		"SUMMARY:Quarterly planning (moved)\r\nORGANIZER:mailto:olga@corp.test\r\nEND:VEVENT\r\n", 1)
	rep, err = BuildInviteAnswer(series, ReplyOptions{AttendeeEmail: "alice@acme.test", Response: "accepted", Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(rep.ICS); strings.Contains(s, "RECURRENCE-ID") || strings.Contains(s, "(moved)") {
		t.Errorf("series answer:\n%s", s)
	}
}

func TestInviteConflictsAndICS(t *testing.T) {
	h := newHarness(t, false)
	h.svc.tzCache[user1] = time.UTC
	at := func(hh, mm int) time.Time { return time.Date(2026, 11, 10, hh, mm, 0, 0, time.UTC) }
	fc := &fakeCalendar{events: []provider.CalendarEvent{
		{ID: "a", Summary: "Standup", Start: at(7, 0), End: at(7, 15), ShowAs: "busy"},
		{ID: "self", ICalUID: "evt-123@corp.test", Summary: "Quarterly planning", Start: at(9, 0), End: at(10, 0), ShowAs: "tentative"},
		{ID: "b", Summary: "1:1 with Dan", Start: at(9, 30), End: at(10, 30), ShowAs: "busy"},
		{ID: "c", Summary: "Focus", Start: at(9, 0), End: at(12, 0), ShowAs: "free"},
		{ID: "d", Summary: "Declined", Start: at(9, 0), End: at(10, 0), ShowAs: "busy", MyStatus: "declined"},
		{ID: "e", Summary: "Away", Start: at(8, 0), End: at(9, 30), ShowAs: "oof"},
	}}
	withFakeCalendar(t, fc)
	addInvite(h, "msg_inv", inviteICS)
	var out InviteConflicts
	if c := h.do(user1, "GET", "/api/v1/messages/msg_inv/invite/conflicts", nil, &out); c != 200 {
		t.Fatalf("status %d", c)
	}
	if out.Calendar != "connected" || len(out.Conflicts) != 2 || out.Conflicts[0].Summary != "Away" || out.Conflicts[0].Status != "oof" ||
		out.Conflicts[1].Summary != "1:1 with Dan" || out.Conflicts[1].Start != "2026-11-10T09:30:00.000Z" {
		t.Errorf("conflicts: %+v", out.Conflicts)
	}
	if len(out.DayEvents) != 4 || out.DayEvents[0].Summary != "Standup" {
		t.Errorf("day events: %+v", out.DayEvents)
	}
	if !fc.listFrom.Equal(time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)) || !fc.listTo.Equal(time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("window %v..%v", fc.listFrom, fc.listTo)
	}

	withFakeCalendar(t, &fakeCalendar{findErr: provider.ErrNeedsPermission})
	out = InviteConflicts{}
	h.do(user1, "GET", "/api/v1/messages/msg_inv/invite/conflicts", nil, &out)
	if out.Calendar != "not_connected" || out.Conflicts == nil || out.DayEvents == nil {
		t.Errorf("not connected: %+v", out)
	}
	withFakeCalendar(t, nil)
	out = InviteConflicts{}
	h.do(user1, "GET", "/api/v1/messages/msg_inv/invite/conflicts", nil, &out)
	if out.Calendar != "unsupported" {
		t.Errorf("unsupported: %+v", out)
	}

	req, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/messages/msg_inv/invite.ics", nil)
	req.Header.Set("X-MC-Client", "web")
	req.Header.Set("X-Test-User", user1)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/calendar; charset=utf-8" ||
		res.Header.Get("Content-Disposition") != `attachment; filename="invite.ics"` || string(body) != inviteICS {
		t.Errorf("ics: %d %v %q", res.StatusCode, res.Header, body)
	}
	h.msg("msg_plain", "mbx_work", mailapi.Address{Email: "x@y.test"}, "No invite")
	if c := h.do(user1, "GET", "/api/v1/messages/msg_plain/invite.ics", nil, nil); c != 404 {
		t.Errorf("no invite: %d", c)
	}
	if c := h.do(user2, "GET", "/api/v1/messages/msg_inv/invite.ics", nil, nil); c != 404 {
		t.Errorf("another user's message: %d", c)
	}
}
