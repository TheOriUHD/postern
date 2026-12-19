package microsoft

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

// fakeGraphCal is a minimal Graph calendar for the calendar adapter tests.
type fakeGraphCal struct {
	mu      sync.Mutex
	events  []map[string]any
	inst    map[string][]map[string]any
	reqs    []string
	prefer  []string
	bodies  map[string]map[string]any
	deleted []string
	denyCal bool
}

func newFakeGraphCal(t *testing.T) (*fakeGraphCal, *Adapter) {
	f := &fakeGraphCal{inst: map[string][]map[string]any{}, bodies: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	a, err := newAdapter(provider.Config{Kind: provider.KindMicrosoft, Email: "you@contoso.com",
		Creds:      provider.Credentials{OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "tok"})},
		HTTPClient: srv.Client(), Now: func() time.Time { return testNow }}, srv.URL+"/v1.0")
	if err != nil {
		t.Fatal(err)
	}
	return f, a
}

func (f *fakeGraphCal) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
	f.prefer = append(f.prefer, r.Header.Get("Prefer"))
	if f.denyCal {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":{"code":"ErrorAccessDenied","message":"Access is denied. Check credentials and try again."}}`)
		return
	}
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.bodies[r.URL.Path] = m
	}
	p := strings.TrimPrefix(r.URL.Path, "/v1.0")
	q := r.URL.Query()
	list := func(items []map[string]any) {
		if items == nil {
			items = []map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"value": items})
	}
	switch {
	case r.Method == http.MethodGet && p == "/me/events":
		var out []map[string]any
		for _, e := range f.events {
			if "iCalUId eq '"+e["iCalUId"].(string)+"'" == q.Get("$filter") {
				out = append(out, e)
			}
		}
		list(out)
	case r.Method == http.MethodGet && strings.HasSuffix(p, "/instances"):
		list(f.inst[strings.TrimSuffix(strings.TrimPrefix(p, "/me/events/"), "/instances")])
	case r.Method == http.MethodGet && p == "/me/calendarView":
		list(f.events)
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/me/events/"):
		w.WriteHeader(http.StatusAccepted)
	case r.Method == http.MethodDelete:
		id := strings.TrimPrefix(p, "/me/events/")
		for _, d := range f.deleted {
			if d == id {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":{"code":"ErrorItemNotFound","message":"not found"}}`)
				return
			}
		}
		f.deleted = append(f.deleted, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func graphEv(id, uid, typ, subject, start, end, showAs, response string) map[string]any {
	return map[string]any{"id": id, "iCalUId": uid, "type": typ, "subject": subject,
		"start": map[string]any{"dateTime": start, "timeZone": "UTC"}, "end": map[string]any{"dateTime": end, "timeZone": "UTC"},
		"showAs": showAs, "isAllDay": false, "isCancelled": false, "responseStatus": map[string]any{"response": response}}
}

func TestGraphCalendarFindRespondPropose(t *testing.T) {
	f, a := newFakeGraphCal(t)
	f.events = []map[string]any{graphEv("AAMk1", "040000008200E00074C5B7101A82E008", "singleInstance", "Planning",
		"2026-11-10T09:00:00.0000000", "2026-11-10T10:00:00.0000000", "tentative", "notResponded")}
	ctx := context.Background()
	ev, err := a.FindCalendarEvent(ctx, "040000008200E00074C5B7101A82E008", time.Time{})
	if err != nil || ev == nil {
		t.Fatalf("find: %v %v", ev, err)
	}
	if ev.ID != "AAMk1" || ev.MyStatus != "needs-action" || ev.ShowAs != "tentative" || !ev.Start.Equal(time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("event: %+v", ev)
	}
	if !strings.Contains(f.prefer[0], `outlook.timezone="UTC"`) {
		t.Errorf("prefer: %q", f.prefer[0])
	}
	if err := a.RespondToCalendarEvent(ctx, ev, provider.CalendarResponse{Status: "tentative", Comment: "Maybe", SendResponse: false}); err != nil {
		t.Fatal(err)
	}
	b := f.bodies["/v1.0/me/events/AAMk1/tentativelyAccept"]
	if b["comment"] != "Maybe" || b["sendResponse"] != false {
		t.Errorf("tentative body: %+v", b)
	}
	err = a.RespondToCalendarEvent(ctx, ev, provider.CalendarResponse{Status: "declined", SendResponse: false,
		ProposedStart: time.Date(2026, 11, 11, 14, 0, 0, 0, time.UTC), ProposedEnd: time.Date(2026, 11, 11, 15, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	b = f.bodies["/v1.0/me/events/AAMk1/decline"]
	pnt, _ := b["proposedNewTime"].(map[string]any)
	if b["sendResponse"] != true || pnt == nil || pnt["start"].(map[string]any)["dateTime"] != "2026-11-11T14:00:00" {
		t.Errorf("propose body: %+v", b)
	}
	if !a.CalendarProposesTimes() {
		t.Error("Graph proposes times")
	}
	if err := a.ImportCalendarEvent(ctx, provider.CalendarImport{}); !errors.Is(err, provider.ErrNotSupported) {
		t.Errorf("import: %v", err)
	}
}

func TestGraphCalendarOccurrenceDeleteAndView(t *testing.T) {
	f, a := newFakeGraphCal(t)
	f.events = []map[string]any{graphEv("SERIES", "weekly-uid", "seriesMaster", "Weekly", "2026-11-02T09:00:00.0000000", "2026-11-02T09:30:00.0000000", "busy", "accepted")}
	occ := graphEv("OCC9", "occ-uid-9", "occurrence", "Weekly", "2026-11-09T09:00:00.0000000", "2026-11-09T09:30:00.0000000", "busy", "accepted")
	occ["originalStart"] = "2026-11-09T09:00:00Z"
	other := graphEv("OCC16", "occ-uid-16", "occurrence", "Weekly", "2026-11-16T09:00:00.0000000", "2026-11-16T09:30:00.0000000", "busy", "accepted")
	other["originalStart"] = "2026-11-16T09:00:00Z"
	f.inst["SERIES"] = []map[string]any{other, occ}
	ctx := context.Background()
	ev, err := a.FindCalendarEvent(ctx, "weekly-uid", time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC))
	if err != nil || ev == nil || ev.ID != "OCC9" {
		t.Fatalf("occurrence: %+v %v", ev, err)
	}
	if err := a.DeleteCalendarEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteCalendarEvent(ctx, ev); err != nil {
		t.Errorf("already deleted: %v", err)
	}
	f.events = append(f.events, graphEv("FREE", "f", "singleInstance", "Focus", "2026-11-10T08:00:00.0000000", "2026-11-10T09:00:00.0000000", "free", "organizer"))
	evs, err := a.CalendarEvents(ctx, time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC), 20)
	if err != nil || len(evs) != 2 || evs[1].ShowAs != "free" || evs[1].MyStatus != "" {
		t.Fatalf("view: %+v %v", evs, err)
	}
	if q := f.reqs[len(f.reqs)-1]; !strings.HasPrefix(q, "GET /v1.0/me/calendarView?") || !strings.Contains(q, "startDateTime=2026-11-10T00%3A00%3A00Z") {
		t.Errorf("view query: %s", q)
	}
}

func TestGraphCalendarNeedsPermission(t *testing.T) {
	f, a := newFakeGraphCal(t)
	f.denyCal = true
	_, err := a.FindCalendarEvent(context.Background(), "uid", time.Time{})
	if !errors.Is(err, provider.ErrNeedsPermission) || provider.IsAuthError(err) {
		t.Fatalf("want ErrNeedsPermission (not an auth error), got %v", err)
	}
	if err := a.DeleteCalendarEvent(context.Background(), &provider.CalendarEvent{ID: "x"}); !errors.Is(err, provider.ErrNeedsPermission) {
		t.Errorf("delete: %v", err)
	}
}
