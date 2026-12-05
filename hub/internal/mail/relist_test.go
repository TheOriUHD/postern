package mail

import (
	"fmt"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// SY-02: after a full re-list (expired cursor), rows the listing did not
// see are removed once it completed, never mid-way, and never rows with a
// queued operation.
func TestRelistRemovesVanishedMessages(t *testing.T) {
	acct := gmailAccount("me@gmail.com")
	now := time.Now().UTC()
	var refs []provider.MessageRef
	for i := 0; i < 250; i++ {
		refs = append(refs, acct.Deliver("INBOX", msg(fmt.Sprintf("m%d@x", i), "Hi", addr("Ann", "ann@x.com"), now.Add(-time.Duration(i+1)*time.Minute))))
	}
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	if e.msgByHeader(userA, "m0@x") == nil || e.msgByHeader(userA, "m249@x") == nil {
		t.Fatal("backfill incomplete")
	}

	// A queued op on a message that vanishes too: it must survive the sweep.
	keep := e.msgByHeader(userA, "m2@x")
	acct.ApplyErr = func(op provider.Operation) error { return fmt.Errorf("temporary outage") }
	e.mustOK(e.exec(userA, cmdMsgRead("c1", true, keep.ID)))
	e.runOps(m.ID)
	if e.opCount(m.ID) != 1 {
		t.Fatal("op not queued")
	}

	e.clock.advance(time.Hour)
	acct.Vanish(refs[1])   // newest page
	acct.Vanish(refs[2])   // has a queued op
	acct.Vanish(refs[240]) // second page
	acct.ExpireCursor()

	// First step of the re-list (200 of 247): nothing is removed yet.
	w := e.s.getWorker(m.ID, userA)
	more, err := w.step(e.ctx)
	if err != nil || !more {
		t.Fatalf("first relist step: more=%v err=%v", more, err)
	}
	if e.msgByHeader(userA, "m1@x") == nil || e.msgByHeader(userA, "m240@x") == nil {
		t.Fatal("rows removed before the re-list completed")
	}
	e.sync(m.ID)
	if e.msgByHeader(userA, "m1@x") != nil || e.msgByHeader(userA, "m240@x") != nil {
		t.Fatal("vanished messages survived the re-list")
	}
	if e.msgByHeader(userA, "m2@x") == nil {
		t.Fatal("message with a queued op was removed")
	}
	for _, id := range []string{"m0@x", "m3@x", "m239@x", "m249@x"} {
		if e.msgByHeader(userA, id) == nil {
			t.Fatalf("%s removed although it still exists", id)
		}
	}
}

// A Relist scoped to folders (Graph) or bounded by a window only removes
// rows inside that scope.
func TestRelistSweepScope(t *testing.T) {
	acct := imapAccount("me@example.com")
	now := time.Now().UTC()
	acct.Deliver("INBOX", msg("in@x", "Hi", addr("Ann", "ann@x.com"), now.Add(-time.Hour)))
	acct.Deliver("Archive", msg("ar@x", "Hi", addr("Ann", "ann@x.com"), now.Add(-time.Hour)))
	acct.Deliver("INBOX", msg("old@x", "Hi", addr("Ann", "ann@x.com"), now.Add(-90*24*time.Hour)))
	acct.NoRelist = true
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	e.clock.advance(time.Hour)
	w := e.s.getWorker(m.ID, userA)
	since := e.clock.now()
	if err := w.sweepRelisted(e.ctx, []provider.Relist{{Since: since, Folders: []string{"INBOX"}, After: now.Add(-30 * 24 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	if e.msgByHeader(userA, "in@x") != nil {
		t.Fatal("untouched inbox row in scope kept")
	}
	if e.msgByHeader(userA, "ar@x") == nil {
		t.Fatal("row outside the folder scope removed")
	}
	if e.msgByHeader(userA, "old@x") == nil {
		t.Fatal("row older than the listing window removed")
	}
}

// SY-04: rows stored without sender and preview (incomplete Graph delta
// items) are read again once per worker start.
func TestRepairIncompleteRows(t *testing.T) {
	acct := imapAccount("me@outlook.com")
	acct.Kind = provider.KindMicrosoft
	now := time.Now().UTC()
	ref := acct.Deliver("INBOX", provider.Message{MessageID: "broken@x", ReceivedAt: now.Add(-time.Hour)})
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	if row := e.msgByHeader(userA, "broken@x"); row == nil || row.FromEmail != "" {
		t.Fatal("setup: incomplete row not stored")
	}
	// The provider has the full message.
	acct.Update(ref, func(pm *provider.Message) {
		pm.From, pm.Subject, pm.Snippet = addr("Ann", "ann@x.com"), "Invoice", "Please pay"
	})
	acct.Refreshable = true
	w := e.s.getWorker(m.ID, userA)
	w.repaired = false
	if _, err := w.step(e.ctx); err != nil {
		t.Fatal(err)
	}
	row := e.msgByHeader(userA, "broken@x")
	if row == nil || row.FromEmail != "ann@x.com" || row.Subject != "Invoice" {
		t.Fatalf("row not repaired: %+v", row)
	}
	if len(acct.Refreshed) != 1 {
		t.Fatalf("refreshed %d refs", len(acct.Refreshed))
	}
	if _, err := w.step(e.ctx); err != nil {
		t.Fatal(err)
	}
	if len(acct.Refreshed) != 1 {
		t.Fatal("repair ran twice in one worker lifetime")
	}
}
