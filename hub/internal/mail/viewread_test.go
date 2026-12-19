package mail

import (
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// view.markAllRead reads what the list shows: the unified Inbox of every
// mailbox (or one), never mail outside it.
func TestViewMarkAllRead(t *testing.T) {
	a, b := imapAccount("a@example.com"), imapAccount("b@example.com")
	e := newTestEnv(t, a, b)
	now := e.clock.now()
	a.Deliver("INBOX", msg("a1@x", "A one", addr("Ann", "ann@x.com"), now.Add(-3*time.Hour)))
	a.Deliver("Archive", msg("a2@x", "A archived", addr("Ann", "ann@x.com"), now.Add(-2*time.Hour)))
	b.Deliver("INBOX", msg("b1@x", "B one", addr("Ben", "ben@x.com"), now.Add(-time.Hour)))
	ma, mb := e.addMailbox(userA, a), e.addMailbox(userA, b)
	e.sync(ma.ID)
	e.sync(mb.ID)
	seen := func(h string) bool { return e.msgByHeader(userA, h).Seen }

	// One mailbox only.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "v1", Type: "view.markAllRead", View: "inbox", Mailbox: mb.ID}))
	if seen("a1@x") || !seen("b1@x") {
		t.Fatalf("mailbox filter: a1 %v b1 %v", seen("a1@x"), seen("b1@x"))
	}
	// The unified Inbox: the archived message stays unread.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "v2", Type: "view.markAllRead", View: "inbox"}))
	if !seen("a1@x") || seen("a2@x") {
		t.Fatalf("unified inbox: a1 %v a2 %v", seen("a1@x"), seen("a2@x"))
	}
	e.runOps(ma.ID)
	if op := lastOp(t, a); op.Kind != provider.OpSetSeen || len(op.Refs) != 1 {
		t.Fatalf("op %+v", op)
	}
	// A folder view.
	var archive string
	_ = e.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE remote_id = 'Archive' AND mailbox_id = ?`, ma.ID).Scan(&archive)
	e.mustOK(e.exec(userA, mailapi.Command{ID: "v3", Type: "view.markAllRead", View: "folder:" + archive}))
	if !seen("a2@x") {
		t.Fatal("folder view not read")
	}
	if r := e.exec(userA, mailapi.Command{ID: "v4", Type: "view.markAllRead", View: "search"}); r[0].OK {
		t.Fatal("search must be refused")
	}
}
