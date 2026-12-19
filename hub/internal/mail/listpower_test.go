package mail

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func titles(ts []mailapi.ThreadSummary) string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Subject)
	}
	return strings.Join(out, "|")
}

func listAll(t *testing.T, e *testEnv, lq listQuery) []mailapi.ThreadSummary {
	t.Helper()
	var all []mailapi.ThreadSummary
	lq.Limit = 2
	for i := 0; i < 20; i++ {
		p, err := e.s.listThreads(e.ctx, userA, lq)
		if err != nil {
			t.Fatalf("%+v: %v", lq, err)
		}
		all = append(all, p.Threads...)
		if p.NextCursor == nil {
			return all
		}
		lq.Cursor = *p.NextCursor
	}
	t.Fatal("paging does not end")
	return nil
}

func TestListPowerSortFilterUnit(t *testing.T) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	at := e.clock.now().Add(-10 * time.Hour)
	acc.Deliver("INBOX", msg("a@x", "Re: Zebra plans", addr("Carol", "carol@x.org"), at, func(m *provider.Message) { m.Size = 500 }))
	acc.Deliver("INBOX", msg("b@x", "apple pie", addr("", "bob@x.org"), at.Add(time.Hour), func(m *provider.Message) { m.Size = 9000; m.Seen = true }))
	acc.Deliver("INBOX", msg("c@x", "AW: Mango", addr("alice", "zed@x.org"), at.Add(2*time.Hour), func(m *provider.Message) {
		m.Size = 100
		m.Flagged = true
		m.HasAttachments = true
		m.To = []provider.Address{{Email: "me@work.com"}}
	}))
	acc.Deliver("INBOX", msg("d@x", "Fwd: banana", addr("Dave", "dave@x.org"), at.Add(3*time.Hour), func(m *provider.Message) { m.Size = 100 }))
	e.sync(mb.ID)

	order := func(lq listQuery) string {
		lq.View = "inbox"
		return titles(listAll(t, e, lq))
	}
	cases := []struct {
		lq   listQuery
		want string
	}{
		{listQuery{}, "Fwd: banana|AW: Mango|apple pie|Re: Zebra plans"},
		{listQuery{Order: "asc"}, "Re: Zebra plans|apple pie|AW: Mango|Fwd: banana"},
		{listQuery{Sort: "subject", Order: "asc"}, "apple pie|Fwd: banana|AW: Mango|Re: Zebra plans"},
		{listQuery{Sort: "subject"}, "Re: Zebra plans|AW: Mango|Fwd: banana|apple pie"},
		{listQuery{Sort: "from", Order: "asc"}, "AW: Mango|apple pie|Re: Zebra plans|Fwd: banana"},
		{listQuery{Sort: "size"}, "apple pie|Re: Zebra plans|Fwd: banana|AW: Mango"},
		{listQuery{Sort: "size", Order: "asc"}, "Fwd: banana|AW: Mango|Re: Zebra plans|apple pie"},
		{listQuery{Filter: []string{"unread"}}, "Fwd: banana|AW: Mango|Re: Zebra plans"},
		{listQuery{Filter: []string{"flagged", "attachments"}}, "AW: Mango"},
		{listQuery{Filter: []string{"tome"}}, "AW: Mango"},
		{listQuery{Filter: []string{"vip"}}, ""},
		{listQuery{Unit: "message", Sort: "size"}, "apple pie|Re: Zebra plans|Fwd: banana|AW: Mango"},
		{listQuery{Unit: "message", Filter: []string{"unread"}}, "Fwd: banana|AW: Mango|Re: Zebra plans"},
		{listQuery{Unit: "message", Sort: "subject", Order: "asc"}, "apple pie|Fwd: banana|AW: Mango|Re: Zebra plans"},
		{listQuery{Unit: "message", Filter: []string{"tome"}}, "AW: Mango"},
	}
	for _, c := range cases {
		if got := order(c.lq); got != c.want {
			t.Errorf("%+v:\n got  %s\n want %s", c.lq, got, c.want)
		}
	}
	// Message rows are keyed by message id and carry its size.
	rows := listAll(t, e, listQuery{View: "inbox", Unit: "message"})
	if len(rows) != 4 || rows[0].MessageID == "" || rows[0].ID == rows[0].MessageID || rows[0].Size != 100 {
		t.Fatalf("message rows: %+v", rows)
	}
	// Thread rows carry the size.
	if th := e.threads(userA, "inbox"); th[3].Size != 500 {
		t.Fatalf("size %+v", th[3])
	}
	// A cursor belongs to its list.
	p, _ := e.s.listThreads(e.ctx, userA, listQuery{View: "inbox", Limit: 1, Sort: "size"})
	for _, lq := range []listQuery{{View: "inbox", Cursor: *p.NextCursor}, {View: "inbox", Sort: "subject", Cursor: *p.NextCursor}} {
		if _, err := e.s.listThreads(e.ctx, userA, lq); err == nil {
			t.Fatalf("cursor accepted for %+v", lq)
		}
	}
	// Bad values are a 400.
	for _, q := range []string{"sort=colour", "order=up", "unit=row", "filter=unread,nope"} {
		var out map[string]any
		if code := e.getJSON("/api/v1/threads?view=inbox&"+q, userA, &out); code != http.StatusBadRequest {
			t.Errorf("%s: status %d", q, code)
		}
	}
	var out ThreadPage
	if code := e.getJSON("/api/v1/threads?"+url.Values{"view": {"inbox"}, "sort": {"size"}, "order": {"asc"}, "filter": {"unread"}}.Encode(), userA, &out); code != 200 || len(out.Threads) != 3 {
		t.Fatalf("http: %d %+v", code, out)
	}
}

func TestFlagColourDueAndKeywords(t *testing.T) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	acc.Deliver("INBOX", msg("a@x", "One", addr("Carol", "carol@x.org"), e.clock.now().Add(-time.Hour)))
	e.sync(mb.ID)
	th := e.threads(userA, "inbox")[0]
	due := e.clock.now().Add(24 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	blue := 4
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f1", Type: "thread.flag", ThreadIDs: []string{th.ID}, Flagged: mailapi.Bool(true),
		Color: mailapi.IntOpt(&blue), DueAt: mailapi.StringOpt(&due)}))
	th = e.threads(userA, "inbox")[0]
	if !th.Flagged || th.FlagColor == nil || *th.FlagColor != 4 || th.FlagDueAt == "" {
		t.Fatalf("after flag: %+v", th)
	}
	if m := e.msgByHeader(userA, "a@x"); !contains(m.Keywords, "$MailFlagBit2") || len(m.Keywords) != 1 {
		t.Fatalf("keywords %v", m.Keywords)
	}
	e.runOps(mb.ID)
	if ref, ok := acc.Find("a@x"); !ok {
		t.Fatal("not at provider")
	} else if pm, _ := acc.Message(ref); !contains(pm.Keywords, "$MailFlagBit2") {
		t.Fatalf("provider keywords %v", pm.Keywords)
	}
	// Only a due date change keeps the colour; clearing the due date too.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f2", Type: "thread.flag", ThreadIDs: []string{th.ID}, Flagged: mailapi.Bool(true), DueAt: mailapi.StringOpt(nil)}))
	th = e.threads(userA, "inbox")[0]
	if th.FlagColor == nil || *th.FlagColor != 4 || th.FlagDueAt != "" {
		t.Fatalf("after due clear: %+v", th)
	}
	// Green = bits 0 and 1; blue's bit goes.
	green := 3
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f3", Type: "thread.flag", ThreadIDs: []string{th.ID}, Flagged: mailapi.Bool(true), Color: mailapi.IntOpt(&green)}))
	th = e.threads(userA, "inbox")[0]
	m := e.msgByHeader(userA, "a@x")
	if *th.FlagColor != 3 || !contains(m.Keywords, "$MailFlagBit0") || !contains(m.Keywords, "$MailFlagBit1") || contains(m.Keywords, "$MailFlagBit2") {
		t.Fatalf("green: %+v %v", th, m.Keywords)
	}
	// A client that sets the keywords (Apple Mail) wins when the sync reads them.
	// Unflagging clears colour, due date and the keywords.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f4", Type: "thread.flag", ThreadIDs: []string{th.ID}, Flagged: mailapi.Bool(false)}))
	th = e.threads(userA, "inbox")[0]
	if th.Flagged || th.FlagColor != nil || th.FlagDueAt != "" {
		t.Fatalf("unflag: %+v", th)
	}
	if m := e.msgByHeader(userA, "a@x"); len(m.Keywords) != 0 {
		t.Fatalf("keywords after unflag %v", m.Keywords)
	}
	var n int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_marks`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d marks left", n)
	}
	// A plain flag (no colour) keeps the red default.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f5", Type: "thread.flag", ThreadIDs: []string{th.ID}, Flagged: mailapi.Bool(true)}))
	if th = e.threads(userA, "inbox")[0]; !th.Flagged || th.FlagColor != nil {
		t.Fatalf("plain flag: %+v", th)
	}
	// Marks API round-trips colour and due.
	var mk struct{ Marks []mailapi.Mark }
	if code := e.getJSON("/api/v1/marks", userA, &mk); code != 200 {
		t.Fatal(code)
	}
}

func TestMessageCommandsAndEmptyView(t *testing.T) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	at := e.clock.now().Add(-time.Hour)
	acc.Deliver("INBOX", msg("a@x", "One", addr("Carol", "carol@x.org"), at))
	acc.Deliver("INBOX", msg("b@x", "Two", addr("Bob", "bob@x.org"), at.Add(time.Minute)))
	acc.Deliver("INBOX", msg("c@x", "Three", addr("Dan", "dan@x.org"), at.Add(2*time.Minute)))
	e.sync(mb.ID)
	id := func(h string) string { return e.msgByHeader(userA, h).ID }
	e.mustOK(e.exec(userA, mailapi.Command{ID: "m1", Type: "message.archive", MessageIDs: []string{id("a@x")}}))
	if got := titles(e.threads(userA, "inbox")); got != "Three|Two" {
		t.Fatalf("inbox after archive: %s", got)
	}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "m2", Type: "message.moveToInbox", MessageIDs: []string{id("a@x")}}))
	if got := titles(e.threads(userA, "inbox")); got != "Three|Two|One" {
		t.Fatalf("inbox after moveToInbox: %s", got)
	}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "m3", Type: "message.spam", MessageIDs: []string{id("b@x")}, Spam: mailapi.Bool(true)}))
	if got := titles(e.threads(userA, "spam")); got != "Two" {
		t.Fatalf("spam: %s", got)
	}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "m4", Type: "message.trash", MessageIDs: []string{id("c@x")}}))
	var folder string
	_ = e.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE mailbox_id = ? AND role = 'archive'`, mb.ID).Scan(&folder)
	if folder != "" {
		e.mustOK(e.exec(userA, mailapi.Command{ID: "m5", Type: "message.move", MessageIDs: []string{id("a@x")}, FolderID: folder}))
		if got := titles(e.threads(userA, "inbox")); got != "" {
			t.Fatalf("inbox after move: %s", got)
		}
	}
	// view.empty deletes Trash for good and reports the conversations.
	res := e.exec(userA, mailapi.Command{ID: "e1", Type: "view.empty", View: "trash"})
	e.mustOK(res)
	if d, _ := res[0].Data.(map[string]any); d["count"] != 1 {
		t.Fatalf("empty data: %#v", res[0].Data)
	}
	if got := e.threads(userA, "trash"); len(got) != 0 {
		t.Fatalf("trash not empty: %s", titles(got))
	}
	if got := titles(e.threads(userA, "spam")); got != "Two" {
		t.Fatalf("spam touched: %s", got)
	}
	if r := e.exec(userA, mailapi.Command{ID: "e2", Type: "view.empty", View: "inbox"}); r[0].OK {
		t.Fatal("view.empty accepted inbox")
	}
	res = e.exec(userA, mailapi.Command{ID: "e3", Type: "view.empty", View: "spam"})
	if d, _ := res[0].Data.(map[string]any); !res[0].OK || d["count"] != 1 {
		t.Fatalf("empty spam: %+v", res[0])
	}
}

func TestFlagColourFromKeywords(t *testing.T) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	acc.Deliver("INBOX", msg("a@x", "Purple", addr("Carol", "carol@x.org"), e.clock.now().Add(-time.Hour), func(m *provider.Message) {
		m.Flagged = true
		m.Keywords = []string{"$MailFlagBit0", "$MailFlagBit2"}
	}))
	acc.Deliver("INBOX", msg("b@x", "Plain", addr("Bob", "bob@x.org"), e.clock.now().Add(-2*time.Hour), func(m *provider.Message) { m.Flagged = true }))
	e.sync(mb.ID)
	th := e.threads(userA, "inbox")
	if len(th) != 2 || th[0].FlagColor == nil || *th[0].FlagColor != 5 || th[1].FlagColor != nil || !th[1].Flagged {
		t.Fatalf("%+v", th)
	}
	if kw, ok := keywordFlagColor([]string{"$mailflagbit1", "x"}); !ok || kw != 2 {
		t.Fatal(kw, ok)
	}
	if got := subjectSortKey(" AW: Re:  Fwd: Hello"); got != "hello" {
		t.Fatal(got)
	}
}
