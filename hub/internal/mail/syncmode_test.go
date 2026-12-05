package mail

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/core"
)

type fakeActivity struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (f *fakeActivity) set(userID string, t time.Time) {
	f.mu.Lock()
	f.last[userID] = t
	f.mu.Unlock()
}

func (f *fakeActivity) LastWebActivity(_ context.Context, userID string) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last[userID], nil
}

func storedIDs(e *testEnv, mailboxID string) map[string]bool {
	ids, _ := queryStrings(e.ctx, e.d.Store.R, `SELECT message_id_header FROM mail_messages WHERE mailbox_id = ?`, mailboxID)
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func TestWatchAndFullMode(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	act := &fakeActivity{last: map[string]time.Time{}}
	e.d.Activity = act
	now := e.clock.now()
	acct.Deliver("INBOX", msg("new@x", "Recent", addr("A", "a@x.com"), now.Add(-24*time.Hour)))
	acct.Deliver("INBOX", msg("old@x", "Old", addr("A", "a@x.com"), now.Add(-10*24*time.Hour)))
	acct.Deliver("Archive", msg("arch@x", "Archived", addr("B", "b@x.com"), now.Add(-time.Hour)))
	acct.Deliver("Sent", msg("sent@x", "Sent", addr("Me", "me@example.com"), now.Add(-2*time.Hour)))
	acct.SetRaw("new@x", []byte("From: a@x.com\r\nSubject: Recent\r\nMessage-ID: <new@x>\r\n\r\nbody\r\n"))

	// Never used the web app: watch mode.
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	got := storedIDs(e, mbx.ID)
	if !got["new@x"] || got["old@x"] || got["arch@x"] || got["sent@x"] {
		t.Fatalf("watch mode keeps recent inbox headers only: %v", got)
	}
	m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID)
	if m.SyncMode != modeWatch || !m.BackfillDone {
		t.Fatalf("mailbox %s done=%v", m.SyncMode, m.BackfillDone)
	}
	last := acct.SyncOpts[len(acct.SyncOpts)-1]
	if len(last.Folders) != 1 || last.Folders[0] != "INBOX" || last.BackfillBefore.IsZero() ||
		now.Sub(last.BackfillBefore) < 6*24*time.Hour || now.Sub(last.BackfillBefore) > 8*24*time.Hour {
		t.Fatalf("watch sync options %+v", last)
	}
	if len(acct.Fetched) != 0 || e.msgByHeader(userA, "new@x").BodyState == "available" {
		t.Fatal("watch mode must not fetch bodies")
	}

	// New mail still runs rules and notifies in watch mode.
	acct.Deliver("INBOX", msg("live@x", "Live", addr("C", "c@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	if len(e.auto.calls) == 0 || len(e.notes.take()) != 1 {
		t.Fatal("rules/notifications must run in watch mode")
	}
	// Archived on the provider side: pruned from the watch copy.
	ref, _ := acct.Find("live@x")
	acct.MoveTo(ref, "Archive")
	e.sync(mbx.ID)
	if storedIDs(e, mbx.ID)["live@x"] {
		t.Fatal("message that left the inbox should be pruned")
	}

	// The first web request switches to full mode and starts the backfill.
	act.set(userA, e.clock.now())
	resp, _ := e.doCookie(http.MethodGet, "/api/v1/counts", userA)
	if resp.StatusCode != 200 {
		t.Fatalf("counts %d", resp.StatusCode)
	}
	if mode := e.s.syncMode(e.ctx, userA); mode != modeFull {
		t.Fatalf("mode after web use: %s", mode)
	}
	seq := e.head()
	e.sync(mbx.ID)
	got = storedIDs(e, mbx.ID)
	if !got["old@x"] || !got["arch@x"] || !got["sent@x"] || !got["live@x"] {
		t.Fatalf("full mode backfill: %v", got)
	}
	if last := acct.SyncOpts[len(acct.SyncOpts)-1]; last.Folders != nil {
		t.Fatalf("full mode syncs every folder: %+v", last)
	}
	if countEntity(e.changesSince(userA, seq), "mailbox", "upsert") == 0 {
		t.Fatal("mailbox progress not emitted")
	}
	if len(e.notes.take()) != 0 {
		t.Fatal("historical backfill must not notify")
	}
	if len(e.threads(userA, "sent")) != 1 || len(e.threads(userA, "archive")) == 0 {
		t.Fatal("full copy views")
	}

	// A week without the web app: back to watch mode. Only the inbox is
	// synced from now on, but the copy stays for POSTERN_HUB_MAIL_COPY_DAYS.
	act.set(userA, e.clock.now().Add(-8*24*time.Hour))
	if changed, mode := e.s.evaluateMode(e.ctx, userA); !changed || mode != modeWatch {
		t.Fatalf("re-evaluate: %v %s", changed, mode)
	}
	acct.Deliver("INBOX", msg("late-in@x", "Late inbox", addr("D", "d@x.com"), e.clock.now()))
	acct.Deliver("Archive", msg("late-arch@x", "Late archive", addr("D", "d@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	got = storedIDs(e, mbx.ID)
	if !got["new@x"] || !got["old@x"] || !got["arch@x"] || !got["sent@x"] {
		t.Fatalf("the copy must survive the switch to watch mode: %v", got)
	}
	if !got["late-in@x"] || got["late-arch@x"] {
		t.Fatalf("watch mode syncs the inbox only: %v", got)
	}
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID)
	if m.SyncMode != modeWatch || !m.FullStateKept || !m.BackfillDone {
		t.Fatalf("watch with copy: mode=%s kept=%v done=%v", m.SyncMode, m.FullStateKept, m.BackfillDone)
	}

	// Back in the web app while the copy is still there: the mailbox catches
	// up from where full mode stopped. No backfill, never "backfilling".
	act.set(userA, e.clock.now())
	if changed, mode := e.s.evaluateMode(e.ctx, userA); !changed || mode != modeFull {
		t.Fatalf("return: %v %s", changed, mode)
	}
	seq = e.head()
	syncs := len(acct.SyncOpts)
	e.sync(mbx.ID)
	got = storedIDs(e, mbx.ID)
	if !got["late-arch@x"] || !got["late-in@x"] || !got["old@x"] {
		t.Fatalf("catch-up: %v", got)
	}
	m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID)
	if m.SyncMode != modeFull || m.FullStateKept || !m.BackfillDone || m.Resyncing || m.Status != StatusLive {
		t.Fatalf("after catch-up: %+v", m)
	}
	if n := len(acct.SyncOpts) - syncs; n != 1 {
		t.Fatalf("catch-up took %d sync calls, want one incremental pass", n)
	}
	for _, c := range e.changesSince(userA, seq) {
		if c.Entity == "mailbox" && (containsBytes(c.Data, `"backfilling"`) || containsBytes(c.Data, `"done":false`)) {
			t.Fatalf("catch-up announced a backfill: %s", c.Data)
		}
	}
	if len(e.notes.take()) != 0 {
		t.Fatal("mail synced by the catch-up was already announced or is history: no notification")
	}

	// Past the retention the copy is dropped; coming back backfills again.
	act.set(userA, e.clock.now().Add(-31*24*time.Hour))
	if changed, mode := e.s.evaluateMode(e.ctx, userA); !changed || mode != modeWatch {
		t.Fatalf("expiry: %v %s", changed, mode)
	}
	e.sync(mbx.ID)
	got = storedIDs(e, mbx.ID)
	if !got["new@x"] || got["old@x"] || got["arch@x"] || got["sent@x"] || got["late-arch@x"] {
		t.Fatalf("watch mode past the retention: %v", got)
	}
	if m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID); m.FullStateKept {
		t.Fatal("the full-mode cursor must go with the copy")
	}

	// hubMailCopy "always" keeps the full copy without web use.
	e.settings.set(userA, "hubMailCopy", "always")
	if _, mode := e.s.evaluateMode(e.ctx, userA); mode != modeFull {
		t.Fatalf("always: %s", mode)
	}
	e.sync(mbx.ID)
	if !storedIDs(e, mbx.ID)["arch@x"] {
		t.Fatal("always: full copy")
	}
}

// Snooze wake-ups, follow-ups, mute and the screener keep working in watch mode.
func TestWatchModeKeepsAutomation(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	e.d.Activity = &fakeActivity{last: map[string]time.Time{}}
	e.settings.set(userA, "screener", true)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	if m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID); m.SyncMode != modeWatch {
		t.Fatal("expected watch mode")
	}
	// Snoozed on a device (the Hub doesn't have the old thread).
	until := store_fmt(e.clock.now().Add(time.Hour))
	postMarks(e, userA, map[string]any{"messageIdHeaders": []string{"old-thread@x"}, "snoozedUntil": until})
	// Screener on new mail from strangers.
	acct.Deliver("INBOX", msg("st@x", "Hello", addr("S", "s@stranger.com"), e.clock.now()))
	e.sync(mbx.ID)
	if len(e.threads(userA, "screener")) != 1 || len(e.notes.take()) != 0 {
		t.Fatal("screener in watch mode")
	}
	e.clock.advance(time.Hour + time.Second)
	e.s.runDueTimers(e.ctx)
	notes := e.notes.take()
	if len(notes) != 1 || notes[0].Kind != core.NotifySnooze || notes[0].MessageIDHeader != "old-thread@x" {
		t.Fatalf("snooze wake-up in watch mode: %+v", notes)
	}
}
