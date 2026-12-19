package mail

import (
	"context"
	"fmt"
	"net/textproto"
	"testing"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func TestSnoozeWakeUp(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	before := e.threads(userA, "inbox")[0]
	until := store_fmt(e.clock.now().Add(3 * time.Hour))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "s1", Type: "thread.snooze", ThreadIDs: []string{f.thread}, Until: &until}))
	if e.s.sched.len() != 1 {
		t.Fatalf("timers = %d", e.s.sched.len())
	}
	e.clock.advance(time.Hour)
	e.s.runDueTimers(e.ctx)
	if len(e.threads(userA, "inbox")) != 0 {
		t.Fatal("woke too early")
	}
	e.clock.advance(2*time.Hour + time.Second)
	e.s.runDueTimers(e.ctx)
	inbox := e.threads(userA, "inbox")
	if len(inbox) != 1 || inbox[0].SnoozedUntil != "" {
		t.Fatalf("not back: %s", jsonOf(inbox))
	}
	var sortKey string
	_ = e.d.Store.R.QueryRow(`SELECT sort_key FROM mail_threads WHERE id = ?`, f.thread).Scan(&sortKey)
	if sortKey <= before.LastMessageAt {
		t.Fatalf("sort key not bumped: %s <= %s", sortKey, before.LastMessageAt)
	}
	notes := e.notes.take()
	if len(notes) != 1 || notes[0].Kind != core.NotifySnooze || notes[0].ThreadID != f.thread {
		t.Fatalf("notifications: %+v", notes)
	}
}

func TestFollowUp(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	// Archived thread with a follow-up and no reply → resurfaces in the inbox.
	e.mustOK(e.exec(userA, tcmd("a", "thread.archive", f.thread)))
	e.runOps(f.mbx.ID)
	e.sync(f.mbx.ID)
	at := store_fmt(e.clock.now().Add(48 * time.Hour))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f1", Type: "thread.followUp", ThreadIDs: []string{f.thread}, At: &at}))
	e.clock.advance(49 * time.Hour)
	e.s.runDueTimers(e.ctx)
	notes := e.notes.take()
	if len(notes) != 1 || notes[0].Kind != core.NotifyFollowUp {
		t.Fatalf("follow-up notification: %+v", notes)
	}
	if got := e.threads(userA, "inbox"); len(got) != 1 || got[0].FollowUpAt != "" {
		t.Fatalf("not resurfaced: %s", jsonOf(got))
	}
	e.runOps(f.mbx.ID)
	if op := lastOp(t, f.acct); op.Kind != provider.OpMoveToInbox {
		t.Fatalf("resurface op %+v", op)
	}

	// Follow-up with a reply in between → no notification, cleared.
	at2 := store_fmt(e.clock.now().Add(24 * time.Hour))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f2", Type: "thread.followUp", ThreadIDs: []string{f.thread}, At: &at2}))
	e.clock.advance(time.Hour)
	f.acct.Deliver("INBOX", msg("t3@x", "Re: Topic", addr("Ann", "ann@x.com"), e.clock.now(), replyTo("t2@x", "t1@x")))
	e.sync(f.mbx.ID)
	e.notes.take()
	if got := e.threads(userA, "followups"); len(got) != 0 {
		t.Fatalf("a reply should cancel the follow-up: %s", jsonOf(got))
	}
	e.clock.advance(24 * time.Hour)
	e.s.runDueTimers(e.ctx)
	for _, n := range e.notes.take() {
		if n.Kind == core.NotifyFollowUp {
			t.Fatal("follow-up fired despite a reply")
		}
	}
}

func TestFollowUpFromOnSentAndRestart(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	// Sent before its copy synced: remembered by Message-ID.
	at := e.clock.now().Add(72 * time.Hour)
	if err := e.s.OnSent(e.ctx, userA, mailapi.SentInfo{MailboxID: mbx.ID, MessageIDHeader: "<out1@me>", To: []mailapi.Address{{Email: "Pat@Partner.com", Name: "Pat"}},
		Subject: "Proposal", SentAt: e.clock.now(), FollowUpAt: &at}); err != nil {
		t.Fatal(err)
	}
	cf, _ := e.s.contactFlagsFor(e.ctx, e.d.Store.R, userA, []string{"pat@partner.com"})
	if !cf["pat@partner.com"].known {
		t.Fatal("recipient should be known")
	}
	acct.Deliver("Sent", msg("out1@me", "Proposal", addr("Me", "me@example.com"), e.clock.now(), func(m *provider.Message) {
		m.To = []provider.Address{{Email: "pat@partner.com"}}
		m.Seen = true
	}))
	e.sync(mbx.ID)
	got := e.threads(userA, "followups")
	if len(got) != 1 || got[0].FollowUpAt != store_fmt(at) {
		t.Fatalf("pending follow-up not applied: %s", jsonOf(got))
	}
	var sent int
	_ = e.d.Store.R.QueryRow(`SELECT c.sent_count FROM mail_contacts c JOIN mail_contact_emails ce ON ce.contact_id = c.id WHERE ce.email = 'pat@partner.com'`).Scan(&sent)
	if sent != 1 {
		t.Fatalf("sent count = %d (counted twice?)", sent)
	}

	// A new Service on the same database reloads the timers.
	s2, err := New(e.d, e.s.providers)
	if err != nil {
		t.Fatal(err)
	}
	s2.now = e.clock.now
	s2.sched.now = e.clock.now
	if err := s2.loadSchedule(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s2.sched.len() != 1 {
		t.Fatalf("restart timers = %d", s2.sched.len())
	}
}

func TestSchedulerHeap(t *testing.T) {
	now := time.Unix(1000, 0)
	s := newScheduler(func() time.Time { return now })
	s.set(timerItem{kind: timerSnooze, userID: "a", at: now.Add(3 * time.Second)})
	s.set(timerItem{kind: timerSnooze, userID: "b", at: now.Add(time.Second)})
	s.set(timerItem{kind: timerFollowUp, userID: "a", at: now.Add(2 * time.Second)})
	s.set(timerItem{kind: timerSnooze, userID: "a", at: now.Add(3 * time.Second)}) // same (kind, user, time): one timer
	if s.len() != 3 {
		t.Fatalf("len %d", s.len())
	}
	if got := s.due(now.Add(time.Second)); len(got) != 1 || got[0].userID != "b" {
		t.Fatalf("due %+v", got)
	}
	if got := s.due(now.Add(2 * time.Second)); len(got) != 1 || got[0].kind != timerFollowUp {
		t.Fatalf("due %+v", got)
	}
	if got := s.due(now.Add(3 * time.Second)); len(got) != 1 || got[0].userID != "a" {
		t.Fatalf("due %+v", got)
	}
	// run() fires precisely with the real clock.
	rs := newScheduler(time.Now)
	fired := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go rs.run(ctx, func(_ context.Context, it timerItem) { fired <- it.userID })
	rs.set(timerItem{kind: timerSnooze, userID: "x", at: time.Now().Add(30 * time.Millisecond)})
	select {
	case id := <-fired:
		if id != "x" {
			t.Fatal(id)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timer did not fire")
	}
}

func TestNotifyDecision(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.Local)
	inbox := &msgRow{InInbox: true}
	thread := &threadRow{}
	prefs := userPrefs{NotifyMode: "all"}
	quiet := userPrefs{NotifyMode: "all", QuietHours: quietHours{Enabled: true, Start: "11:00", End: "13:00"}}
	cases := []struct {
		name string
		m    *msgRow
		t    *threadRow
		mbx  string
		p    userPrefs
		c    contactFlags
		o    mailapi.RuleOutcome
		want bool
	}{
		{"all", inbox, thread, "default", prefs, contactFlags{}, mailapi.RuleOutcome{}, true},
		{"mode none", inbox, thread, "", userPrefs{NotifyMode: "none"}, contactFlags{}, mailapi.RuleOutcome{}, false},
		{"mode vip non-vip", inbox, thread, "", userPrefs{NotifyMode: "vip"}, contactFlags{}, mailapi.RuleOutcome{}, false},
		{"mode vip vip", inbox, thread, "", userPrefs{NotifyMode: "vip"}, contactFlags{vip: true}, mailapi.RuleOutcome{}, true},
		{"mailbox none wins", inbox, thread, "none", prefs, contactFlags{}, mailapi.RuleOutcome{}, false},
		{"mailbox all wins", inbox, thread, "all", userPrefs{NotifyMode: "none"}, contactFlags{}, mailapi.RuleOutcome{}, true},
		{"archived by rule", &msgRow{}, thread, "", prefs, contactFlags{}, mailapi.RuleOutcome{}, false},
		{"rule never", inbox, thread, "", prefs, contactFlags{}, mailapi.RuleOutcome{Notify: "never"}, false},
		{"rule always", &msgRow{}, &threadRow{ThreadSummary: mailapi.ThreadSummary{Muted: true}}, "none", prefs, contactFlags{}, mailapi.RuleOutcome{Notify: "always"}, true},
		{"muted", inbox, &threadRow{ThreadSummary: mailapi.ThreadSummary{Muted: true}}, "", prefs, contactFlags{}, mailapi.RuleOutcome{}, false},
		{"screened", inbox, &threadRow{ThreadSummary: mailapi.ThreadSummary{Screened: true}}, "", prefs, contactFlags{}, mailapi.RuleOutcome{}, false},
		{"blocked", inbox, thread, "", prefs, contactFlags{blocked: true}, mailapi.RuleOutcome{Notify: "always"}, false},
		{"quiet hours", inbox, thread, "", quiet, contactFlags{}, mailapi.RuleOutcome{}, false},
		{"quiet hours vip", inbox, thread, "", quiet, contactFlags{vip: true}, mailapi.RuleOutcome{}, true},
		{"spam", &msgRow{InSpam: true}, thread, "", prefs, contactFlags{}, mailapi.RuleOutcome{Notify: "always"}, false},
	}
	for _, c := range cases {
		if got := notifyDecision(c.m, c.t, c.mbx, c.p, c.c, c.o, now); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	if !inQuietHours(quietHours{Enabled: true, Start: "22:00", End: "07:00"}, time.Date(2026, 1, 1, 23, 30, 0, 0, time.Local), nil) ||
		inQuietHours(quietHours{Enabled: true, Start: "22:00", End: "07:00"}, time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local), nil) {
		t.Fatal("wrapping quiet hours")
	}
	// The user's time zone, not the Hub's: 14:00 UTC is 23:00 in Tokyo.
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("no tzdata")
	}
	q := quietHours{Enabled: true, Start: "22:00", End: "07:00"}
	at := time.Date(2026, 1, 1, 14, 0, 0, 0, time.UTC)
	if !inQuietHours(q, at, tokyo) || inQuietHours(q, at, time.UTC) {
		t.Fatal("quiet hours ignore the user's time zone")
	}
}

func TestQuietHoursUseAccountTimeZone(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	if p := e.s.prefs(e.ctx, userA); p.Location != time.Local {
		t.Fatalf("default location: %v", p.Location)
	}
	e.settings.set(userA, "timeZone", "America/New_York")
	if p := e.s.prefs(e.ctx, userA); p.Location == nil || p.Location.String() != "America/New_York" {
		t.Fatalf("location: %v", p.Location)
	}
}

func TestNewMailRulesScreenerAndMute(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	e.settings.set(userA, "screener", true)

	// A first-time sender is held in the Screener and doesn't notify.
	acct.Deliver("INBOX", msg("new1@x", "Hello there", addr("Stranger", "stranger@new.com"), e.clock.now()))
	e.sync(mbx.ID)
	if len(e.threads(userA, "inbox")) != 0 || len(e.threads(userA, "screener")) != 1 {
		t.Fatal("first-time sender not screened")
	}
	if len(e.notes.take()) != 0 {
		t.Fatal("screened mail notified")
	}
	m := e.msgByHeader(userA, "new1@x")
	if len(m.Warnings) == 0 || m.Warnings[len(m.Warnings)-1].Kind != "first_time_sender" {
		t.Fatalf("warnings %+v", m.Warnings)
	}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "sc1", Type: "sender.screen", Email: "stranger@new.com", Decision: "allow"}))
	if len(e.threads(userA, "inbox")) != 1 || len(e.threads(userA, "screener")) != 0 {
		t.Fatal("allow should release the thread")
	}

	// Rule outcomes: category override and notify never.
	e.auto.outcomes["*"] = mailapi.RuleOutcome{Category: "notifications", Notify: "never"}
	acct.Deliver("INBOX", msg("r1@x", "Your receipt", addr("Shop", "stranger@new.com"), e.clock.now()))
	e.sync(mbx.ID)
	th := e.threads(userA, "inbox")
	if th[0].Category != "notifications" {
		t.Fatalf("category override: %s", jsonOf(th[0]))
	}
	if len(e.notes.take()) != 0 {
		t.Fatal("notify never ignored")
	}
	p, _ := e.s.listThreads(e.ctx, userA, listQuery{View: "inbox", Split: "notifications"})
	if len(p.Threads) != 1 {
		t.Fatal("split filter")
	}
	delete(e.auto.outcomes, "*")

	// New replies to a muted thread skip the inbox.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "mu", Type: "thread.mute", ThreadIDs: []string{th[0].ID}, Muted: bp(true)}))
	acct.Deliver("INBOX", msg("r2@x", "Re: Your receipt", addr("Shop", "stranger@new.com"), e.clock.now(), replyTo("r1@x")))
	e.sync(mbx.ID)
	if m := e.msgByHeader(userA, "r2@x"); m.InInbox {
		t.Fatal("muted thread reply in inbox")
	}
	if len(e.notes.take()) != 0 {
		t.Fatal("muted thread notified")
	}
}

// A woken conversation comes back like new mail: unread, and in the inbox
// even when it was snoozed from the archive.
func TestSnoozeWakesUnreadInInbox(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	e.mustOK(e.exec(userA, mailapi.Command{ID: "r1", Type: "thread.markRead", ThreadIDs: []string{f.thread}, Read: bp(true)}))
	e.mustOK(e.exec(userA, tcmd("a1", "thread.archive", f.thread)))
	e.runOps(f.mbx.ID)
	e.sync(f.mbx.ID)
	if len(e.threads(userA, "inbox")) != 0 {
		t.Fatal("fixture: thread still in the inbox")
	}
	until := store_fmt(e.clock.now().Add(time.Hour))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "s1", Type: "thread.snooze", ThreadIDs: []string{f.thread}, Until: &until}))
	e.clock.advance(time.Hour + time.Second)
	e.s.runDueTimers(e.ctx)
	inbox := e.threads(userA, "inbox")
	if len(inbox) != 1 || inbox[0].ID != f.thread {
		t.Fatalf("snoozed from the archive, woke invisibly: %s", jsonOf(inbox))
	}
	if inbox[0].UnreadCount != 1 {
		t.Fatalf("woke as read: unread=%d", inbox[0].UnreadCount)
	}
	e.runOps(f.mbx.ID)
	kinds := map[provider.OpKind]bool{}
	for _, op := range f.acct.Ops() {
		kinds[op.Kind] = true
	}
	if !kinds[provider.OpMoveToInbox] || !kinds[provider.OpSetSeen] {
		t.Fatalf("provider ops: %+v", f.acct.Ops())
	}
}

// Out-of-office and other automatic replies don't answer the message: the
// follow-up stays.
func TestFollowUpSurvivesAutoReplies(t *testing.T) {
	f := newCmdFixture(t, imapAccount("me@example.com"))
	e := f.e
	at := store_fmt(e.clock.now().Add(24 * time.Hour))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "f1", Type: "thread.followUp", ThreadIDs: []string{f.thread}, At: &at}))
	e.clock.advance(time.Minute)
	f.acct.Deliver("INBOX", msg("oof1@x", "Automatic reply: Re: Topic", addr("Ann", "ann@x.com"), e.clock.now(), replyTo("t2@x", "t1@x"),
		func(m *provider.Message) {
			if m.Headers == nil {
				m.Headers = textproto.MIMEHeader{}
			}
			m.Headers.Set("Auto-Submitted", "auto-replied")
		}))
	e.clock.advance(time.Minute)
	// No headers passed on (some providers): the subject tells.
	f.acct.Deliver("INBOX", msg("oof2@x", "Abwesenheitsnotiz: Re: Topic", addr("Ben", "ben@x.com"), e.clock.now(), replyTo("t2@x", "t1@x")))
	e.clock.advance(time.Minute)
	f.acct.Deliver("INBOX", msg("ndr@x", "Undeliverable: Re: Topic", addr("", "MAILER-DAEMON@x.com"), e.clock.now(), replyTo("t2@x", "t1@x")))
	e.sync(f.mbx.ID)
	if got := e.threads(userA, "followups"); len(got) != 1 || got[0].FollowUpAt != at {
		t.Fatalf("an automatic reply cancelled the follow-up: %s", jsonOf(got))
	}
	// A real reply still does.
	e.clock.advance(time.Minute)
	f.acct.Deliver("INBOX", msg("t3@x", "Re: Topic", addr("Ann", "ann@x.com"), e.clock.now(), replyTo("t2@x", "t1@x")))
	e.sync(f.mbx.ID)
	if got := e.threads(userA, "followups"); len(got) != 0 {
		t.Fatalf("a real reply should cancel the follow-up: %s", jsonOf(got))
	}
}

// A burst notifies the first messages and sums up the rest; every new-mail
// notification carries the inbox's unread count for the app badge.
func TestNewMailBurstAndBadge(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	e.notes.take()
	for i := 0; i < 14; i++ {
		id := fmt.Sprintf("burst%d@x", i)
		acct.Deliver("INBOX", msg(id, fmt.Sprintf("Hello %d", i), addr("Ann", "ann@x.com"), e.clock.now().Add(time.Duration(i)*time.Second)))
	}
	e.sync(mbx.ID)
	notes := e.notes.take()
	if len(notes) != maxNotificationsPerBatch {
		t.Fatalf("notifications: %d", len(notes))
	}
	last := notes[len(notes)-1]
	if last.Subject != "5 more new messages" || last.ThreadID != "" {
		t.Fatalf("summary: %+v", last)
	}
	unread := 0
	for _, th := range e.threads(userA, "inbox") {
		if th.UnreadCount > 0 {
			unread++
		}
	}
	for _, n := range notes {
		if n.Badge == nil || *n.Badge != unread {
			t.Fatalf("badge %v, want %d", n.Badge, unread)
		}
	}
}
