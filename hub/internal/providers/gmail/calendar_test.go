package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

// fakeGCal is a minimal Google Calendar API (primary calendar) for the
// calendar adapter tests.
type fakeGCal struct {
	mu        sync.Mutex
	events    map[string]map[string]any // id → event
	instances map[string][]map[string]any
	reqs      []string // "METHOD path?query"
	bodies    map[string]map[string]any
	forbid    bool // answer 403 insufficientPermissions
}

func newFakeGCal(t *testing.T) (*fakeGCal, *Adapter) {
	f := &fakeGCal{events: map[string]map[string]any{}, instances: map[string][]map[string]any{}, bodies: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	a := newAdapter(provider.Config{Kind: provider.KindGmail, Email: "alice@gmail.test",
		Creds: provider.Credentials{OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: testToken})}}, srv.URL)
	return f, a
}

func (f *fakeGCal) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if f.forbid {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":{"code":403,"message":"Request had insufficient authentication scopes.","status":"PERMISSION_DENIED","errors":[{"reason":"insufficientPermissions","message":"Insufficient Permission"}]}}`)
		return
	}
	const prefix = "/calendar/v3/calendars/primary/events"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, prefix)
	if r.Body != nil {
		var body map[string]any
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			_ = json.Unmarshal(b, &body)
			f.bodies[r.Method+" "+r.URL.Path] = body
		}
	}
	q := r.URL.Query()
	writeList := func(items []map[string]any) {
		if items == nil {
			items = []map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
	switch {
	case r.Method == http.MethodGet && rest == "" && q.Get("iCalUID") != "":
		var items []map[string]any
		for _, e := range f.events {
			if e["iCalUID"] == q.Get("iCalUID") {
				items = append(items, e)
			}
		}
		writeList(items)
	case r.Method == http.MethodGet && rest == "":
		var items []map[string]any
		for _, e := range f.events {
			items = append(items, e)
		}
		writeList(items)
	case r.Method == http.MethodGet && strings.HasSuffix(rest, "/instances"):
		id := strings.TrimSuffix(strings.TrimPrefix(rest, "/"), "/instances")
		var items []map[string]any
		for _, e := range f.instances[id] {
			if os, _ := e["originalStartTime"].(map[string]any); os != nil && os["dateTime"] == q.Get("originalStart") {
				items = append(items, e)
			}
		}
		writeList(items)
	case r.Method == http.MethodPatch:
		_, _ = io.WriteString(w, `{}`)
	case r.Method == http.MethodPost && rest == "/import":
		_, _ = io.WriteString(w, `{"id":"imported"}`)
	case r.Method == http.MethodDelete:
		id := strings.TrimPrefix(rest, "/")
		if _, ok := f.events[id]; !ok {
			w.WriteHeader(http.StatusGone)
			_, _ = io.WriteString(w, `{"error":{"code":410,"message":"Resource has been deleted"}}`)
			return
		}
		delete(f.events, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func gcalEvent(id, uid, summary, start, end string, attendees ...map[string]any) map[string]any {
	return map[string]any{"id": id, "iCalUID": uid, "status": "confirmed", "summary": summary,
		"start": map[string]any{"dateTime": start}, "end": map[string]any{"dateTime": end}, "attendees": attendees}
}

func TestGoogleCalendarFindAndRespond(t *testing.T) {
	f, a := newFakeGCal(t)
	f.events["ev1"] = gcalEvent("ev1", "uid-1@corp.test", "Planning", "2026-11-10T10:00:00+01:00", "2026-11-10T11:00:00+01:00",
		map[string]any{"email": "olga@corp.test", "organizer": true, "responseStatus": "accepted"},
		map[string]any{"email": "alice@gmail.test", "self": true, "responseStatus": "needsAction", "optional": true})
	ctx := context.Background()
	ev, err := a.FindCalendarEvent(ctx, "uid-1@corp.test", time.Time{})
	if err != nil || ev == nil {
		t.Fatalf("find: %v %v", ev, err)
	}
	if ev.ID != "ev1" || ev.MyStatus != "needs-action" || !ev.Start.Equal(time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)) || ev.ShowAs != "tentative" {
		t.Errorf("event: %+v", ev)
	}
	if err := a.RespondToCalendarEvent(ctx, ev, provider.CalendarResponse{Status: "accepted", Comment: "See you", SendResponse: true}); err != nil {
		t.Fatal(err)
	}
	last := f.reqs[len(f.reqs)-1]
	if !strings.HasPrefix(last, "PATCH /calendar/v3/calendars/primary/events/ev1?") || !strings.Contains(last, "sendUpdates=all") {
		t.Errorf("patch request: %s", last)
	}
	body := f.bodies["PATCH /calendar/v3/calendars/primary/events/ev1"]
	att, _ := body["attendees"].([]any)
	if len(att) != 2 {
		t.Fatalf("attendees: %+v", body)
	}
	self := att[1].(map[string]any)
	if self["responseStatus"] != "accepted" || self["comment"] != "See you" || self["optional"] != true {
		t.Errorf("self attendee: %+v", self)
	}
	if other := att[0].(map[string]any); other["responseStatus"] != "accepted" || other["organizer"] != true {
		t.Errorf("organizer attendee changed: %+v", other)
	}
	// Quietly: sendUpdates=none.
	if err := a.RespondToCalendarEvent(ctx, ev, provider.CalendarResponse{Status: "declined"}); err != nil {
		t.Fatal(err)
	}
	if last := f.reqs[len(f.reqs)-1]; !strings.Contains(last, "sendUpdates=none") {
		t.Errorf("quiet patch: %s", last)
	}
	if a.CalendarProposesTimes() {
		t.Error("Google can't propose times")
	}
	if ev, err := a.FindCalendarEvent(ctx, "missing@x", time.Time{}); ev != nil || err != nil {
		t.Errorf("missing: %v %v", ev, err)
	}
}

func TestGoogleCalendarOccurrence(t *testing.T) {
	f, a := newFakeGCal(t)
	f.events["series"] = gcalEvent("series", "weekly@corp.test", "Weekly", "2026-11-02T09:00:00Z", "2026-11-02T09:30:00Z")
	f.instances["series"] = []map[string]any{{
		"id": "series_20261109T090000Z", "iCalUID": "weekly@corp.test", "status": "confirmed", "summary": "Weekly",
		"recurringEventId": "series", "originalStartTime": map[string]any{"dateTime": "2026-11-09T09:00:00Z"},
		"start": map[string]any{"dateTime": "2026-11-09T09:00:00Z"}, "end": map[string]any{"dateTime": "2026-11-09T09:30:00Z"},
	}}
	ev, err := a.FindCalendarEvent(context.Background(), "weekly@corp.test", time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC))
	if err != nil || ev == nil || ev.ID != "series_20261109T090000Z" {
		t.Fatalf("occurrence: %+v %v", ev, err)
	}
}

func TestGoogleCalendarNeedsPermission(t *testing.T) {
	f, a := newFakeGCal(t)
	f.forbid = true
	_, err := a.FindCalendarEvent(context.Background(), "uid", time.Time{})
	if !errors.Is(err, provider.ErrNeedsPermission) {
		t.Fatalf("want ErrNeedsPermission, got %v", err)
	}
	if provider.IsAuthError(err) {
		t.Error("a missing calendar scope must not look like a broken mailbox")
	}
	if _, err := a.CalendarEvents(context.Background(), time.Now(), time.Now().Add(time.Hour), 10); !errors.Is(err, provider.ErrNeedsPermission) {
		t.Errorf("events: %v", err)
	}
}

func TestGoogleCalendarImportDeleteList(t *testing.T) {
	f, a := newFakeGCal(t)
	ctx := context.Background()
	err := a.ImportCalendarEvent(ctx, provider.CalendarImport{ICalUID: "new@corp.test", Sequence: 2, Summary: "Kickoff",
		Start: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC),
		TimeZone: "Europe/Berlin", RRule: "FREQ=WEEKLY;BYDAY=TU", Organizer: provider.CalendarPerson{Email: "olga@corp.test", Name: "Olga"},
		Attendees: []provider.CalendarPerson{{Email: "Alice@Gmail.test", Status: "needs-action"}, {Email: "dan@corp.test", Status: "accepted"}},
		MyEmail:   "alice@gmail.test", MyStatus: "tentative"})
	if err != nil {
		t.Fatal(err)
	}
	body := f.bodies["POST /calendar/v3/calendars/primary/events/import"]
	if body["iCalUID"] != "new@corp.test" || body["summary"] != "Kickoff" {
		t.Errorf("import body: %+v", body)
	}
	start := body["start"].(map[string]any)
	if start["dateTime"] != "2026-11-10T10:00:00+01:00" || start["timeZone"] != "Europe/Berlin" {
		t.Errorf("start: %+v", start)
	}
	if rec, _ := body["recurrence"].([]any); len(rec) != 1 || rec[0] != "RRULE:FREQ=WEEKLY;BYDAY=TU" {
		t.Errorf("recurrence: %+v", body["recurrence"])
	}
	att := body["attendees"].([]any)
	if att[0].(map[string]any)["responseStatus"] != "tentative" || att[1].(map[string]any)["responseStatus"] != "accepted" {
		t.Errorf("attendees: %+v", att)
	}

	f.events["ev9"] = gcalEvent("ev9", "x@corp.test", "Lunch", "2026-11-10T11:00:00Z", "2026-11-10T12:00:00Z")
	f.events["ev9"]["transparency"] = "transparent"
	f.events["oof"] = gcalEvent("oof", "y@corp.test", "Away", "2026-11-10T08:00:00Z", "2026-11-10T18:00:00Z")
	f.events["oof"]["eventType"] = "outOfOffice"
	evs, err := a.CalendarEvents(ctx, time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC), 50)
	if err != nil || len(evs) != 2 {
		t.Fatalf("events: %+v %v", evs, err)
	}
	shows := map[string]string{}
	for _, e := range evs {
		shows[e.ID] = e.ShowAs
	}
	if shows["ev9"] != "free" || shows["oof"] != "oof" {
		t.Errorf("showAs: %v", shows)
	}
	q := f.reqs[len(f.reqs)-1]
	if !strings.Contains(q, "singleEvents=true") || !strings.Contains(q, "timeMin=2026-11-10T00%3A00%3A00Z") {
		t.Errorf("list query: %s", q)
	}

	if err := a.DeleteCalendarEvent(ctx, &provider.CalendarEvent{ID: "ev9"}); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteCalendarEvent(ctx, &provider.CalendarEvent{ID: "ev9"}); err != nil {
		t.Errorf("deleting twice: %v", err)
	}
	if !strings.Contains(f.reqs[len(f.reqs)-1], "sendUpdates=none") {
		t.Errorf("delete query: %s", f.reqs[len(f.reqs)-1])
	}
}
