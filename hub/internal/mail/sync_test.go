package mail

import (
	"errors"
	"postern/hub/internal/store"
	"testing"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func TestSyncEndToEnd(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	base := e.clock.now().Add(-72 * time.Hour)

	// History: a thread of two messages, a newsletter and a sent message.
	acct.Deliver("INBOX", msg("a1@x", "Project kickoff", addr("Alice", "alice@acme.com"), base))
	acct.Deliver("INBOX", msg("a2@x", "Re: Project kickoff", addr("Bob", "bob@acme.com"), base.Add(time.Hour), replyTo("a1@x")))
	acct.Deliver("INBOX", msg("n1@x", "Weekly digest", addr("News", "news@letters.com"), base.Add(2*time.Hour), func(m *provider.Message) {
		m.Headers = map[string][]string{"List-Id": {"<weekly.letters.com>"}, "List-Unsubscribe": {"<https://letters.com/u>"}}
	}))
	acct.Deliver("Sent", msg("s1@x", "Re: Project kickoff", addr("Me", "me@example.com"), base.Add(3*time.Hour), replyTo("a2@x", "a1@x"),
		func(m *provider.Message) {
			m.To = []provider.Address{{Name: "Alice", Email: "alice@acme.com"}}
			m.Seen = true
		}))
	for i := 0; i < 450; i++ { // enough for several backfill batches
		acct.Deliver("Archive", msg("old"+itoa(i)+"@x", "Old "+itoa(i), addr("Old", "old@past.com"), base.Add(-time.Duration(i+1)*time.Hour),
			func(m *provider.Message) { m.Seen = true }))
	}

	mbx := e.addMailbox(userA, acct)
	h0 := e.head()
	e.sync(mbx.ID)

	m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
	if !m.BackfillDone || m.Status != StatusLive {
		t.Fatalf("after backfill: done=%v status=%s", m.BackfillDone, m.Status)
	}
	// A backfill announces the head of each list thread by thread (D-009) and
	// nothing below it: no change per historical message, no message changes,
	// and one invalidation of the lists, when it is done.
	cs := e.changesSince(userA, h0)
	announced := map[string]bool{}
	for _, c := range cs {
		if c.Entity == entThread && c.Op == "upsert" {
			announced[c.ID] = true
		}
	}
	if n := countEntity(cs, entMessage, ""); n != 0 {
		t.Fatalf("backfill emitted %d message changes, want 0", n)
	}
	if len(announced) < 3 || len(announced) > listHead+2 {
		t.Fatalf("backfill announced %d of 452 threads, want the list heads only (at most %d)", len(announced), listHead+2)
	}
	lists := 0
	for _, c := range cs {
		if c.Entity == entInvalidate && c.ID == "threads" {
			lists++
		}
	}
	if lists != 1 || countEntity(cs, entMailbox, "") == 0 {
		t.Fatalf("backfill should invalidate the lists once (got %d) and report progress", lists)
	}

	inbox := e.threads(userA, "inbox")
	if len(inbox) != 2 {
		t.Fatalf("inbox threads = %d, want 2: %s", len(inbox), jsonOf(inbox))
	}
	kick := inbox[0] // our reply (base+3h) is the newest message
	if inbox[1].Subject != "Weekly digest" || inbox[1].Category != "newsletters" {
		t.Fatalf("second inbox thread = %+v", inbox[1])
	}
	if kick.MessageCount != 3 || kick.UnreadCount != 2 || !kick.InInbox || kick.Category != "people" {
		t.Fatalf("kickoff thread = %+v", kick)
	}
	if len(kick.Participants) != 3 {
		t.Fatalf("participants = %+v", kick.Participants)
	}
	if got := len(e.threads(userA, "sent")); got != 1 {
		t.Fatalf("sent threads = %d", got)
	}
	all, err := e.s.listThreads(e.ctx, userA, listQuery{View: "archive", Limit: 200})
	if err != nil || len(all.Threads) != 200 || all.NextCursor == nil {
		t.Fatalf("archive page 1: n=%d cursor=%v err=%v", len(all.Threads), all.NextCursor, err)
	}
	page2, err := e.s.listThreads(e.ctx, userA, listQuery{View: "archive", Limit: 200, Cursor: *all.NextCursor})
	if err != nil || len(page2.Threads) != 200 {
		t.Fatalf("archive page 2: %d %v", len(page2.Threads), err)
	}
	page3, _ := e.s.listThreads(e.ctx, userA, listQuery{View: "archive", Limit: 200, Cursor: *page2.NextCursor})
	if len(page3.Threads) != 50 || page3.NextCursor != nil {
		t.Fatalf("archive page 3: %d cursor=%v", len(page3.Threads), page3.NextCursor)
	}
	seen := map[string]bool{}
	for _, p := range [][]mailapi.ThreadSummary{all.Threads, page2.Threads, page3.Threads} {
		for _, th := range p {
			if seen[th.ID] {
				t.Fatalf("thread %s on two pages", th.ID)
			}
			seen[th.ID] = true
		}
	}
	// Contacts: alice is known (we wrote to her), old@past is not.
	cf, _ := e.s.contactFlagsFor(e.ctx, e.d.Store.R, userA, []string{"alice@acme.com", "old@past.com"})
	if !cf["alice@acme.com"].known || cf["old@past.com"].known {
		t.Fatalf("contacts: %+v", cf)
	}
	if len(e.notes.take()) != 0 {
		t.Fatal("historical mail must not notify")
	}

	// Live: new mail arrives.
	h1 := e.head()
	ref := acct.Deliver("INBOX", msg("a3@x", "Re: Project kickoff", addr("Alice", "alice@acme.com"), e.clock.now(), replyTo("s1@x", "a1@x", "a2@x")))
	e.sync(mbx.ID)
	cs = e.changesSince(userA, h1)
	if countEntity(cs, entThread, "upsert") == 0 || countEntity(cs, entMessage, "upsert") == 0 {
		t.Fatalf("live mail should emit thread+message upserts: %v", cs)
	}
	a3 := e.msgByHeader(userA, "a3@x")
	if a3 == nil || a3.ThreadID != kick.ID {
		t.Fatalf("live reply not threaded: %+v", a3)
	}
	if len(e.auto.calls) != 1 || !contains(e.auto.calls[0], a3.ID) {
		t.Fatalf("automation calls = %v", e.auto.calls)
	}
	notes := e.notes.take()
	if len(notes) != 1 || notes[0].Kind != core.NotifyMail || notes[0].Title != "Alice" || notes[0].ThreadID != kick.ID {
		t.Fatalf("notifications = %+v", notes)
	}

	// Flags changed by another client.
	acct.Update(ref, func(m *provider.Message) { m.Seen = true; m.Flagged = true })
	h2 := e.head()
	e.sync(mbx.ID)
	a3 = e.msgByHeader(userA, "a3@x")
	if !a3.Seen || !a3.Flagged {
		t.Fatalf("flags not applied: %+v", a3)
	}
	if countEntity(e.changesSince(userA, h2), entMessage, "upsert") != 1 {
		t.Fatal("flag change should emit the message")
	}
	if got := e.threads(userA, "starred"); len(got) != 1 || got[0].ID != kick.ID {
		t.Fatalf("starred = %+v", got)
	}

	// Moved by another client (IMAP: delete + add with new UID): same message id, archived.
	acct.MoveTo(ref, "Archive")
	e.sync(mbx.ID)
	a3b := e.msgByHeader(userA, "a3@x")
	if a3b == nil || a3b.ThreadID != kick.ID || !a3b.InArchive || a3b.InInbox {
		t.Fatalf("after remote move: %+v", a3b)
	}

	// UIDVALIDITY reset: refs change, local data is kept and reconciled.
	before := map[string]string{}
	for _, id := range []string{"a1@x", "a2@x", "n1@x"} {
		before[id] = e.msgByHeader(userA, id).ID
	}
	var countBefore int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ?`, mbx.ID).Scan(&countBefore)
	acct.ResetFolder("INBOX")
	e.sync(mbx.ID)
	for id, mid := range before {
		got := e.msgByHeader(userA, id)
		if got == nil || got.ID != mid || got.Stale {
			t.Fatalf("message %s after reset: %+v (want id %s)", id, got, mid)
		}
	}
	var countAfter int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ?`, mbx.ID).Scan(&countAfter)
	if countAfter != countBefore {
		t.Fatalf("reset changed message count %d → %d", countBefore, countAfter)
	}
	if len(e.threads(userA, "inbox")) != 2 {
		t.Fatal("inbox changed after reset")
	}

	// Remote delete of the whole newsletter thread.
	nref, _ := acct.Find("n1@x")
	acct.Remove(nref)
	h3 := e.head()
	e.sync(mbx.ID)
	if e.msgByHeader(userA, "n1@x") != nil {
		t.Fatal("deleted message still stored")
	}
	cs = e.changesSince(userA, h3)
	if countEntity(cs, entThread, "delete") != 1 || countEntity(cs, entMessage, "delete") != 1 {
		t.Fatalf("delete changes: %v", cs)
	}
	if len(e.threads(userA, "inbox")) != 1 {
		t.Fatal("inbox should have one thread")
	}
}

func TestSyncErrorsAndStatus(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)

	acct.SyncErrs = []error{errors.New("connection reset")}
	if err := e.s.syncNow(e.ctx, mbx.ID); err == nil {
		t.Fatal("want error")
	}
	m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
	if m.Status != StatusDegraded || m.LastError == "" {
		t.Fatalf("status %s err %q", m.Status, m.LastError)
	}
	e.sync(mbx.ID)
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
	if m.Status != StatusLive || m.StatusMessage != "" {
		t.Fatalf("recovered status %s %q", m.Status, m.StatusMessage)
	}

	acct.SyncErrs = []error{&provider.AuthError{Err: errors.New("bad password")}, &provider.AuthError{Err: errors.New("bad password")}}
	_ = e.s.syncNow(e.ctx, mbx.ID)
	_ = e.s.syncNow(e.ctx, mbx.ID)
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
	if m.Status != StatusAuthError {
		t.Fatalf("status = %s", m.Status)
	}
	notes := e.notes.take()
	if len(notes) != 1 || notes[0].Kind != core.NotifySystem {
		t.Fatalf("auth error should notify exactly once: %+v", notes)
	}
	// New credentials reset the auth state.
	if err := e.s.saveCredentials(e.ctx, m, m.Config, mailboxCreds{Password: "new"}); err != nil {
		t.Fatal(err)
	}
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
	if m.Status != StatusConnecting || m.AuthNotified || m.CredsVersion != 1 {
		t.Fatalf("after credentials: %+v", m)
	}
	creds, err := e.s.loadCreds(e.ctx, userA, mbx.ID)
	if err != nil || creds.Password != "new" {
		t.Fatalf("creds %+v %v", creds, err)
	}

	// Rate limits are honored by the backoff.
	w := e.s.getWorker(mbx.ID, userA)
	var b time.Duration
	d := w.handleError(e.ctx, &provider.RateLimitError{RetryAfter: 42 * time.Second, Err: errors.New("slow down")}, &b)
	if d != 42*time.Second {
		t.Fatalf("retry after = %v", d)
	}
	d1 := w.handleError(e.ctx, errors.New("x"), &b)
	d2 := w.handleError(e.ctx, errors.New("x"), &b)
	if d2 <= d1/2 {
		t.Fatalf("backoff should grow: %v %v", d1, d2)
	}
}

func TestSyncLoopRunsWorkers(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.Caps.Watch = true
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	acct.Deliver("INBOX", msg("x1@x", "Hello", addr("Al", "al@x.com"), e.clock.now().Add(-time.Hour)))

	ctx, cancel := contextWithCancel(e)
	done := make(chan error, 1)
	go func() { done <- e.s.Run(ctx) }()
	waitFor(t, func() bool {
		m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
		return m != nil && m.Status == StatusLive
	})
	waitFor(t, func() bool { return e.msgByHeader(userA, "x1@x") != nil })
	// Watch wake-up triggers a sync.
	acct.Deliver("INBOX", msg("x2@x", "Second", addr("Al", "al@x.com"), e.clock.now()))
	waitFor(t, func() bool { acct.WakeWatchers(); return e.msgByHeader(userA, "x2@x") != nil })
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop")
	}
}

// A Google or Microsoft mailbox whose sign-in was rejected is tried again
// after a while; one whose next sync works is live again and would be
// reported again if it fails later. A rejected password waits for new
// credentials.
func TestAuthErrorRetry(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)

	acct.SyncErrs = []error{&provider.AuthError{Err: errors.New("http 401")}}
	_ = e.s.syncNow(e.ctx, mbx.ID)
	m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
	if m.Status != StatusAuthError || !m.AuthNotified {
		t.Fatalf("status %s notified %v", m.Status, m.AuthNotified)
	}
	if e.s.authRetryDue(m) {
		t.Fatal("a rejected password must not be retried")
	}
	for _, kind := range []provider.Kind{provider.KindGmail, provider.KindMicrosoft} {
		g := *m
		g.Provider = string(kind)
		if e.s.authRetryDue(&g) {
			t.Fatalf("%s: retried right after the error", kind)
		}
		g.LastErrorAt = store.FormatTime(e.s.nowUTC().Add(-authRetryEvery - time.Minute))
		if !e.s.authRetryDue(&g) {
			t.Fatalf("%s: not retried after %v", kind, authRetryEvery)
		}
	}

	e.sync(mbx.ID)
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
	if m.Status != StatusLive || m.StatusMessage != "" || m.AuthNotified {
		t.Fatalf("after a working sync: status %s %q notified %v", m.Status, m.StatusMessage, m.AuthNotified)
	}
}
