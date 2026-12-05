package mail

import (
	"errors"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// SY-01: a reply from a Microsoft mailbox keeps the answered mark on the Hub
// without queuing an op the provider cannot apply, and an op that is already
// queued (from before the fix) finishes instead of being undone.
func TestAnsweredStaysLocalForMicrosoft(t *testing.T) {
	ms := imapAccount("me@outlook.com")
	ms.Kind = provider.KindMicrosoft
	ms.ApplyErr = func(op provider.Operation) error {
		if op.Kind == provider.OpSetAnswered {
			return provider.ErrNotSupported
		}
		return nil
	}
	ms.Deliver("INBOX", msg("orig@x", "Hello", addr("Ann", "ann@x.com"), time.Now().UTC().Add(-time.Hour)))
	e := newTestEnv(t, ms)
	m := e.addMailbox(userA, ms)
	e.sync(m.ID)
	orig := e.msgByHeader(userA, "orig@x")
	if orig == nil {
		t.Fatal("message not synced")
	}
	e.notes.take()

	if err := e.s.onSentLocal(e.ctx, userA, mailapi.SentInfo{MailboxID: m.ID, InReplyToMessageID: orig.ID,
		To: []mailapi.Address{{Email: "ann@x.com"}}}, "reply@x", e.clock.now()); err != nil {
		t.Fatal(err)
	}
	if n := e.opCount(m.ID); n != 0 {
		t.Fatalf("queued %d ops for a Microsoft reply", n)
	}
	if !e.msgByHeader(userA, "orig@x").Answered {
		t.Fatal("answered mark not set")
	}

	// An op queued before the fix: ErrNotSupported finishes it.
	if err := e.s.d.Store.Tx(e.ctx, func(tx *store.Tx) error {
		return e.s.enqueueOps(e.ctx, tx, userA, m.ID, "", []pendingOp{{
			payload: opPayload{Kind: string(provider.OpSetAnswered), MessageIDs: []string{orig.ID}, Value: true},
			revert:  opRevert{Messages: []msgSnapshot{{ID: orig.ID, FolderIDs: orig.FolderIDs}}},
		}})
	}); err != nil {
		t.Fatal(err)
	}
	e.runOps(m.ID)
	if n := e.opCount(m.ID); n != 0 {
		t.Fatalf("op still queued: %d", n)
	}
	if !e.msgByHeader(userA, "orig@x").Answered {
		t.Fatal("answered mark reverted")
	}
	if notes := e.notes.take(); len(notes) != 0 {
		t.Fatalf("unexpected notifications: %+v", notes)
	}
	// The next sync keeps the Hub-local mark.
	e.sync(m.ID)
	if !e.msgByHeader(userA, "orig@x").Answered {
		t.Fatal("sync dropped the answered mark")
	}
}

// For IMAP the answered flag is still written to the server.
func TestAnsweredQueuedForIMAP(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.Deliver("INBOX", msg("orig@x", "Hello", addr("Ann", "ann@x.com"), time.Now().UTC().Add(-time.Hour)))
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	orig := e.msgByHeader(userA, "orig@x")
	if err := e.s.onSentLocal(e.ctx, userA, mailapi.SentInfo{MailboxID: m.ID, InReplyToMessageID: orig.ID}, "reply@x", e.clock.now()); err != nil {
		t.Fatal(err)
	}
	if n := e.opCount(m.ID); n != 1 {
		t.Fatalf("want 1 queued op, got %d", n)
	}
}

// SY-05: transient failures never undo a change by attempt count; only a
// failure that outlasts maxOpAge does.
func TestTransientOpFailuresKeepRetrying(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.Deliver("INBOX", msg("t1@x", "Hello", addr("Ann", "ann@x.com"), time.Now().UTC().Add(-time.Hour)))
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	row := e.msgByHeader(userA, "t1@x")
	acct.ApplyErr = func(op provider.Operation) error { return errors.New("dial tcp: connection refused") }
	e.mustOK(e.exec(userA, cmdMsgRead("c1", true, row.ID)))
	for i := 0; i < 30; i++ {
		e.runOps(m.ID)
		e.clock.advance(time.Hour)
	}
	if e.opCount(m.ID) != 1 || !e.msgByHeader(userA, "t1@x").Seen {
		t.Fatal("change undone during a transient outage")
	}
	if n := e.notes.take(); len(n) != 0 {
		t.Fatalf("notified during a transient outage: %+v", n)
	}
	e.clock.advance(maxOpAge)
	e.runOps(m.ID)
	if e.opCount(m.ID) != 0 || e.msgByHeader(userA, "t1@x").Seen {
		t.Fatal("change not undone after maxOpAge")
	}
}

// SY-09: an op whose message is stale (awaiting reconciliation) waits for it
// instead of being finished without applying the change.
func TestOpWaitsForStaleRefs(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.Deliver("INBOX", msg("s1@x", "Hello", addr("Ann", "ann@x.com"), time.Now().UTC().Add(-time.Hour)))
	acct.Deliver("INBOX", msg("s2@x", "Hello", addr("Ann", "ann@x.com"), time.Now().UTC().Add(-2*time.Hour)))
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	r1, r2 := e.msgByHeader(userA, "s1@x"), e.msgByHeader(userA, "s2@x")
	if _, err := e.d.Store.W.Exec(`UPDATE mail_messages SET stale = 1 WHERE id = ?`, r2.ID); err != nil {
		t.Fatal(err)
	}
	acct.ClearOps()
	e.mustOK(e.exec(userA, cmdMsgRead("c1", true, r1.ID, r2.ID)))
	for i := 0; i < 10; i++ {
		e.runOps(m.ID)
		e.clock.advance(time.Minute)
	}
	if len(acct.Ops()) != 0 || e.opCount(m.ID) != 1 {
		t.Fatalf("op ran with a stale ref (applied %d, queued %d)", len(acct.Ops()), e.opCount(m.ID))
	}
	if _, err := e.d.Store.W.Exec(`UPDATE mail_messages SET stale = 0 WHERE id = ?`, r2.ID); err != nil {
		t.Fatal(err)
	}
	e.runOps(m.ID)
	ops := acct.Ops()
	if e.opCount(m.ID) != 0 || len(ops) != 1 || len(ops[0].Refs) != 2 {
		t.Fatalf("op after reconciliation: queued %d, applied %+v", e.opCount(m.ID), ops)
	}
}

// SY-10: archiving a message that is already gone at the provider (another
// client, or our own move whose answer was lost) is done, not undone.
func TestArchiveOfGoneMessageIsDone(t *testing.T) {
	acct := imapAccount("me@example.com")
	ref := acct.Deliver("INBOX", msg("g1@x", "Hello", addr("Ann", "ann@x.com"), time.Now().UTC().Add(-time.Hour)))
	e := newTestEnv(t, acct)
	m := e.addMailbox(userA, acct)
	e.sync(m.ID)
	row := e.msgByHeader(userA, "g1@x")
	e.mustOK(e.exec(userA, tcmd("c1", "thread.archive", row.ThreadID)))
	acct.MoveTo(ref, "Archive") // the move happened, its answer was lost
	e.notes.take()
	e.runOps(m.ID)
	if e.opCount(m.ID) != 0 {
		t.Fatal("op still queued")
	}
	if n := e.notes.take(); len(n) != 0 {
		t.Fatalf("user notified of an undo: %+v", n)
	}
	if len(e.threads(userA, "inbox")) != 0 {
		t.Fatal("message sprang back into the inbox")
	}
	e.sync(m.ID)
	if len(e.threads(userA, "inbox")) != 0 || len(e.threads(userA, "archive")) != 1 {
		t.Fatal("after sync: not in the archive")
	}
}
