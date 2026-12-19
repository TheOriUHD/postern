package mail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/mail/automation"
	"postern/hub/internal/provider"
)

// The Hub's own out-of-office: a devmail mailbox has no ManageSieve, so the
// Hub answers new Inbox mail through the rule mail queue.
func TestOutOfOfficeOnTheHub(t *testing.T) {
	r := newRMEnv(t)
	get := func() OutOfOffice {
		t.Helper()
		var o OutOfOffice
		if code := r.getJSON("/api/v1/mailboxes/"+r.mbxID+"/out-of-office", userA, &o); code != 200 {
			t.Fatalf("GET: %d", code)
		}
		return o
	}
	put := func(body map[string]any, want int) OutOfOffice {
		t.Helper()
		resp, b := r.do("PUT", "/api/v1/mailboxes/"+r.mbxID+"/out-of-office", userA, body)
		if resp.StatusCode != want {
			t.Fatalf("PUT: %d %s", resp.StatusCode, b)
		}
		var o OutOfOffice
		_ = json.Unmarshal(b, &o)
		return o
	}
	if o := get(); o.Via != viaHub || o.Enabled || o.Active {
		t.Fatalf("before: %+v", o)
	}
	end := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	o := put(map[string]any{"enabled": true, "subject": "Away until Friday", "message": "I'm away until Friday.\nAsk Anna.",
		"end": end.Format(time.RFC3339), "externalMessage": "ignored", "contactsOnly": true}, 200)
	if o.Via != viaHub || !o.Enabled || !o.Active || o.End != end.Format(time.RFC3339) || o.ExternalMessage != "" {
		t.Fatalf("put: %+v", o)
	}
	if g := get(); g.Message != "I'm away until Friday.\nAsk Anna." || !g.Active || g.Subject != "Away until Friday" {
		t.Fatalf("get after put: %+v", g)
	}

	msgID := r.arrive("Question 1")
	r.drain()
	got := r.sentTo(rmShop)
	if len(got) != 1 {
		t.Fatalf("answers: %d", len(got))
	}
	h := got[0].Header
	if h.Get("Subject") != "Away until Friday" || h.Get("Auto-Submitted") != "auto-replied" || h.Get("In-Reply-To") != "<"+msgID+">" ||
		!strings.Contains(h.Get("From"), nmMe) || h.Get("X-Postern-Rule") != "" {
		t.Errorf("answer headers: %v", h)
	}
	if body, _ := io.ReadAll(got[0].Body); !strings.Contains(string(body), "Ask Anna.") {
		t.Errorf("answer body: %q", body)
	}
	if q := r.queue(); len(q.Items) != 1 || q.Items[0].RuleName != automation.OutOfOfficeName || q.Items[0].Kind != "reply" {
		t.Errorf("queue: %+v", q.Items)
	}

	// Once per sender in four days, also after a restart.
	r.arrive("Question 2")
	r.restart()
	r.arrive("Question 3")
	r.drain()
	if n := len(r.sentTo(rmShop)); n != 1 {
		t.Errorf("answers to the same sender: %d", n)
	}
	// Another sender is answered; mail sent by a rule of this Hub and lists are not.
	now := time.Now()
	r.deliver(nmMe, "INBOX", "bob@other.test", "Hi", now, now, false)
	r.sync(r.mbxID)
	r.drain()
	if n := len(r.sentTo("bob@other.test")); n != 1 {
		t.Errorf("answers to a second sender: %d", n)
	}
	// Saving again forgets whom it answered (a new absence).
	put(map[string]any{"enabled": true, "message": "Away again."}, 200)
	r.arrive("Question 4")
	r.drain()
	if got := r.sentTo(rmShop); len(got) != 2 || got[1].Header.Get("Subject") != "Re: Question 4" {
		t.Errorf("after saving again: %d answers", len(got))
	}
	// Off, or not yet in the range: nothing is answered.
	put(map[string]any{"enabled": true, "message": "Later.", "start": time.Now().Add(24 * time.Hour).Format(time.RFC3339)}, 200)
	if g := get(); !g.Enabled || g.Active {
		t.Fatalf("future range: %+v", g)
	}
	r.arrive("Question 5")
	put(map[string]any{"enabled": false, "message": "Later."}, 200)
	r.arrive("Question 6")
	r.drain()
	if n := len(r.sentTo(rmShop)); n != 2 {
		t.Errorf("answers while off: %d", n)
	}

	// Input checks.
	put(map[string]any{"enabled": true, "message": "  "}, 400)
	put(map[string]any{"enabled": true, "message": "x", "start": "2027-01-05T00:00:00Z", "end": "2027-01-04T00:00:00Z"}, 400)
	put(map[string]any{"enabled": true, "message": "x", "start": "tomorrow"}, 400)
	if resp, _ := r.do("GET", "/api/v1/mailboxes/"+r.mbxID+"/out-of-office", userB, nil); resp.StatusCode != 404 {
		t.Errorf("other user: %d", resp.StatusCode)
	}

	// devmail has no server filters.
	var fl ServerFilterList
	if code := r.getJSON("/api/v1/mailboxes/"+r.mbxID+"/server-filters", userA, &fl); code != 200 || fl.Source != "none" ||
		fl.Filters == nil || len(fl.Filters) != 0 || fl.Error != "" {
		t.Errorf("server filters: %d %+v", code, fl)
	}
}

// vacAdapter is a provider adapter with a responder and server filters.
type vacAdapter struct {
	provider.Adapter
	p *vacProvider
}

type vacProvider struct {
	mu      sync.Mutex
	v       provider.Vacation
	sets    int
	err     error // GetVacation / SetVacation / ServerFilters answer this
	filters []provider.ServerFilter
}

func (a *vacAdapter) VacationVia() string { return "gmail" }

func (a *vacAdapter) GetVacation(context.Context) (*provider.Vacation, error) {
	a.p.mu.Lock()
	defer a.p.mu.Unlock()
	if a.p.err != nil {
		return nil, a.p.err
	}
	v := a.p.v
	return &v, nil
}

func (a *vacAdapter) SetVacation(_ context.Context, v provider.Vacation) error {
	a.p.mu.Lock()
	defer a.p.mu.Unlock()
	if a.p.err != nil {
		return a.p.err
	}
	a.p.v = v
	a.p.sets++
	return nil
}

func (a *vacAdapter) ServerFilters(context.Context) (string, []provider.ServerFilter, string, error) {
	a.p.mu.Lock()
	defer a.p.mu.Unlock()
	return "gmail", a.p.filters, "https://mail.google.com/mail/u/0/#settings/filters", a.p.err
}

func TestOutOfOfficeAtTheProvider(t *testing.T) {
	acct := gmailAccount("me@gmail.com")
	e := newTestEnv(t, acct)
	vp := &vacProvider{filters: []provider.ServerFilter{{ID: "f1", Name: "From boss@x.com", Summary: "From boss@x.com → label Work", Enabled: true}}}
	base := e.s.providers
	e.s.providers = provider.Registry{provider.KindGmail: func(cfg provider.Config) (provider.Adapter, error) {
		a, err := base.New(cfg)
		if err != nil {
			return nil, err
		}
		return &vacAdapter{Adapter: a, p: vp}, nil
	}}
	m := e.addMailbox(userA, acct)
	path := "/api/v1/mailboxes/" + m.ID + "/out-of-office"

	start := e.clock.now().Add(-time.Hour).Truncate(time.Second)
	resp, b := e.do("PUT", path, userA, map[string]any{"enabled": true, "message": "Away", "start": start.Format(time.RFC3339), "contactsOnly": true})
	var o OutOfOffice
	if _ = json.Unmarshal(b, &o); resp.StatusCode != 200 || o.Via != "gmail" || !o.Active || !o.ContactsOnly {
		t.Fatalf("put: %d %s", resp.StatusCode, b)
	}
	if !vp.v.Enabled || vp.v.Message != "Away" || !vp.v.Start.Equal(start) || !vp.v.ContactsOnly {
		t.Fatalf("provider got %+v", vp.v)
	}
	// GET reads the provider (changed there since).
	vp.mu.Lock()
	vp.v.Message = "Changed at Gmail"
	vp.mu.Unlock()
	if e.getJSON(path, userA, &o); o.Message != "Changed at Gmail" || o.Via != "gmail" {
		t.Fatalf("get: %+v", o)
	}
	// A missing permission: the stored copy, needsPermission, nothing changed.
	vp.mu.Lock()
	vp.err = provider.ErrNeedsPermission
	vp.mu.Unlock()
	if e.getJSON(path, userA, &o); !o.NeedsPermission || o.Message != "Away" || o.Via != "gmail" {
		t.Fatalf("get without permission: %+v", o)
	}
	resp, b = e.do("PUT", path, userA, map[string]any{"enabled": false, "message": "Back"})
	if _ = json.Unmarshal(b, &o); resp.StatusCode != 200 || !o.NeedsPermission || o.Message != "Away" {
		t.Fatalf("put without permission: %d %s", resp.StatusCode, b)
	}
	var fl ServerFilterList
	if e.getJSON("/api/v1/mailboxes/"+m.ID+"/server-filters", userA, &fl); !fl.NeedsPermission || fl.Source != "gmail" {
		t.Fatalf("filters without permission: %+v", fl)
	}
	// Provider trouble: 502 on PUT, error text (not a 500) on GET and filters.
	vp.mu.Lock()
	vp.err = errors.New("connection reset")
	vp.mu.Unlock()
	if resp, b := e.do("PUT", path, userA, map[string]any{"enabled": false, "message": "Back"}); resp.StatusCode != 502 || !strings.Contains(string(b), "Gmail") {
		t.Fatalf("put on error: %d %s", resp.StatusCode, b)
	}
	if e.getJSON(path, userA, &o); !strings.Contains(o.Error, "connection reset") || o.Message != "Away" {
		t.Fatalf("get on error: %+v", o)
	}
	if code := e.getJSON("/api/v1/mailboxes/"+m.ID+"/server-filters", userA, &fl); code != 200 || !strings.Contains(fl.Error, "connection reset") {
		t.Fatalf("filters on error: %d %+v", code, fl)
	}
	vp.mu.Lock()
	vp.err = nil
	vp.mu.Unlock()
	fl = ServerFilterList{}
	if e.getJSON("/api/v1/mailboxes/"+m.ID+"/server-filters", userA, &fl); fl.Source != "gmail" || len(fl.Filters) != 1 ||
		fl.Filters[0].Summary != "From boss@x.com → label Work" || fl.ManageURL == "" || fl.NeedsPermission {
		t.Fatalf("filters: %+v", fl)
	}
	// The Hub never answers for a provider-backed mailbox.
	if row, _ := e.s.loadOOO(e.ctx, userA, m.ID); row == nil || row.Via != "gmail" {
		t.Fatalf("stored: %+v", row)
	}
}

// Sieve servers without "date": the Hub rewrites the script at the edges.
func TestOutOfOfficeSieveEdges(t *testing.T) {
	acct := imapAccount("me@example.org")
	e := newTestEnv(t, acct)
	vp := &vacProvider{}
	base := e.s.providers
	e.s.providers = provider.Registry{provider.KindIMAP: func(cfg provider.Config) (provider.Adapter, error) {
		a, err := base.New(cfg)
		if err != nil {
			return nil, err
		}
		return &sieveVacAdapter{vacAdapter{Adapter: a, p: vp}}, nil
	}}
	m := e.addMailbox(userA, acct)
	now := e.clock.now()
	resp, b := e.do("PUT", "/api/v1/mailboxes/"+m.ID+"/out-of-office", userA, map[string]any{"enabled": true, "message": "Away",
		"start": now.Add(time.Hour).Format(time.RFC3339), "end": now.Add(3 * time.Hour).Format(time.RFC3339)})
	if resp.StatusCode != 200 || vp.sets != 1 {
		t.Fatalf("put: %d %s", resp.StatusCode, b)
	}
	e.s.outOfOfficeEdges(e.ctx)
	if vp.sets != 1 {
		t.Fatal("rewritten before the range")
	}
	e.clock.advance(90 * time.Minute)
	e.s.outOfOfficeEdges(e.ctx)
	e.s.outOfOfficeEdges(e.ctx)
	if vp.sets != 2 {
		t.Fatalf("at the start: %d writes", vp.sets)
	}
	e.clock.advance(2 * time.Hour)
	e.s.outOfOfficeEdges(e.ctx)
	if vp.sets != 3 {
		t.Fatalf("at the end: %d writes", vp.sets)
	}
}

type sieveVacAdapter struct{ vacAdapter }

func (a *sieveVacAdapter) VacationVia() string { return "sieve" }
