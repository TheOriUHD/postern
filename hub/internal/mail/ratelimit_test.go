package mail

import (
	"errors"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// TestRateLimitIsNotAProblem: a provider that paces a mailbox (Gmail's
// per-user quota) is normal operation. The mailbox keeps "backfilling" with
// its progress and no message; only throttling that lasts longer than
// throttleSurfaceAfter, or a pause that long (a daily limit), is shown, in a
// calm sentence.
func TestRateLimitIsNotAProblem(t *testing.T) {
	acct := gmailAccount("me@gmail.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	for i := range 3 {
		acct.Deliver("INBOX", msg("rl"+string(rune('a'+i))+"@x", "Hello", addr("Al", "al@x.com"), e.clock.now().Add(-time.Hour)))
	}
	quota := func() error {
		return &provider.RateLimitError{Err: errors.New("http 403 rateLimitExceeded: Quota exceeded for quota metric 'Total Query Cost' and limit 'Units per minute per user'")}
	}
	status := func() *mailboxRow {
		t.Helper()
		m, err := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	// Throttled again and again for 14 minutes: still backfilling, quietly.
	w := e.s.getWorker(mbx.ID, userA)
	for i := 0; i < 8; i++ {
		acct.SyncErrs = []error{quota()}
		if err := e.s.syncNow(e.ctx, mbx.ID); err == nil {
			t.Fatal("want the rate limit error")
		}
		if m := status(); m.Status != StatusBackfilling || m.StatusMessage != "" || m.LastError == "" {
			t.Fatalf("after %d throttles: status %s %q last_error %q", i+1, m.Status, m.StatusMessage, m.LastError)
		}
		e.clock.advance(2 * time.Minute)
	}
	// Past 15 minutes without a successful step it is shown, calmly.
	acct.SyncErrs = []error{quota()}
	var b time.Duration
	if d := w.handleError(e.ctx, quota(), &b); d <= 0 || d > 3*time.Second {
		t.Fatalf("first retry after %v, want a short back-off", d)
	}
	if m := status(); m.Status != StatusDegraded || m.StatusMessage != "Gmail is limiting how fast this mailbox can sync. Syncing continues by itself; nothing needs to be done." {
		t.Fatalf("persistent throttling: %s %q", m.Status, m.StatusMessage)
	}
	acct.SyncErrs = nil

	// A successful step ends the streak and the message.
	e.sync(mbx.ID)
	if m := status(); m.Status != StatusLive || m.StatusMessage != "" {
		t.Fatalf("after recovery: %s %q", m.Status, m.StatusMessage)
	}
	acct.SyncErrs = []error{quota()}
	_ = e.s.syncNow(e.ctx, mbx.ID)
	if m := status(); m.Status != StatusLive || m.StatusMessage != "" {
		t.Fatalf("a new short throttle on a live mailbox: %s %q", m.Status, m.StatusMessage)
	}

	// A pause of an hour (daily limit) is shown at once.
	acct.SyncErrs = []error{&provider.RateLimitError{RetryAfter: time.Hour, Err: errors.New("http 403 dailyLimitExceeded")}}
	_ = e.s.syncNow(e.ctx, mbx.ID)
	if m := status(); m.Status != StatusDegraded {
		t.Fatalf("daily limit: %s %q", m.Status, m.StatusMessage)
	}
}
