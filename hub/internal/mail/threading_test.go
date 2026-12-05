package mail

import (
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/provider"
)

func TestCrossMailboxThreadsAndDedupe(t *testing.T) {
	work := imapAccount("me@work.com")
	home := gmailAccount("me@gmail.com")
	e := newTestEnv(t, work, home)
	mw := e.addMailbox(userA, work)
	mh := e.addMailbox(userA, home)
	at := e.clock.now().Add(-48 * time.Hour)

	// A conversation that moves between addresses.
	work.Deliver("INBOX", msg("c1@x", "Contract", addr("Carol", "carol@client.com"), at))
	home.Deliver("INBOX", msg("c2@x", "Re: Contract", addr("Carol", "carol@client.com"), at.Add(time.Hour), replyTo("c1@x"),
		func(m *provider.Message) { m.ProviderThreadID = "gthread-1" }))
	// The same message delivered to both mailboxes (cc'd to both addresses).
	dup := func(m *provider.Message) {
		m.InReplyTo, m.References = "c2@x", []string{"c1@x", "c2@x"}
		m.Cc = []provider.Address{{Email: "me@gmail.com"}}
	}
	work.Deliver("INBOX", msg("c3@x", "Re: Contract", addr("Dan", "dan@client.com"), at.Add(2*time.Hour), dup))
	home.Deliver("INBOX", msg("c3@x", "Re: Contract", addr("Dan", "dan@client.com"), at.Add(2*time.Hour), dup,
		func(m *provider.Message) { m.ProviderThreadID = "gthread-1"; m.Seen = true }))
	e.sync(mw.ID)
	e.sync(mh.ID)

	inbox := e.threads(userA, "inbox")
	if len(inbox) != 1 {
		t.Fatalf("want one cross-mailbox thread, got %d: %s", len(inbox), jsonOf(inbox))
	}
	th := inbox[0]
	if len(th.MailboxIDs) != 2 || th.MessageCount != 3 {
		t.Fatalf("thread = %+v", th)
	}
	if th.UnreadCount != 3 { // c3 is unread in one copy → unread
		t.Fatalf("unread = %d", th.UnreadCount)
	}
	d := e.detail(userA, th.ID)
	if len(d.Messages) != 3 {
		t.Fatalf("detail messages = %d (dedupe)", len(d.Messages))
	}
	last := d.Messages[2]
	if last.MessageIDHeader != "c3@x" || len(last.FolderIDs) != 2 {
		t.Fatalf("deduplicated message should merge folders: %+v", last)
	}
	// Mailbox filter only shows the thread for mailboxes that have it in their inbox.
	p, _ := e.s.listThreads(e.ctx, userA, listQuery{View: "inbox", Mailbox: mh.ID})
	if len(p.Threads) != 1 {
		t.Fatal("mailbox filter lost the thread")
	}

	// Marking the deduplicated message read applies to both copies.
	e.mustOK(e.exec(userA, cmdMsgRead("m1", true, last.ID)))
	for _, id := range []string{mw.ID, mh.ID} {
		var unseen int
		_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_messages WHERE mailbox_id = ? AND message_id_header = 'c3@x' AND seen = 0`, id).Scan(&unseen)
		if unseen != 0 {
			t.Fatalf("copy in %s still unread", id)
		}
	}
	if e.opCount(mw.ID) != 1 || e.opCount(mh.ID) != 0 { // home copy was already seen
		t.Fatalf("ops: work=%d home=%d", e.opCount(mw.ID), e.opCount(mh.ID))
	}
}

func TestThreadMerge(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID) // backfill done → live mode
	at := e.clock.now().Add(-time.Hour)

	acct.Deliver("INBOX", msg("p1@x", "First", addr("A", "a@x.com"), at))
	acct.Deliver("INBOX", msg("p2@x", "Second", addr("B", "b@x.com"), at.Add(time.Minute)))
	e.sync(mbx.ID)
	t1, t2 := e.msgByHeader(userA, "p1@x").ThreadID, e.msgByHeader(userA, "p2@x").ThreadID
	if t1 == t2 {
		t.Fatal("unrelated messages share a thread")
	}
	// Pin the second thread; the merged thread keeps it.
	e.mustOK(e.exec(userA, cmdPin("pin1", true, t2)))

	h := e.head()
	acct.Deliver("INBOX", msg("p3@x", "Re: both", addr("C", "c@x.com"), at.Add(2*time.Minute), func(m *provider.Message) {
		m.References = []string{"p1@x", "p2@x"}
		m.InReplyTo = "p2@x"
	}))
	e.sync(mbx.ID)
	m1, m2, m3 := e.msgByHeader(userA, "p1@x"), e.msgByHeader(userA, "p2@x"), e.msgByHeader(userA, "p3@x")
	if m1.ThreadID != m2.ThreadID || m2.ThreadID != m3.ThreadID {
		t.Fatalf("not merged: %s %s %s", m1.ThreadID, m2.ThreadID, m3.ThreadID)
	}
	inbox := e.threads(userA, "inbox")
	if len(inbox) != 1 || inbox[0].MessageCount != 3 || !inbox[0].Pinned {
		t.Fatalf("merged thread = %s", jsonOf(inbox))
	}
	gone := t1
	if m1.ThreadID == t1 {
		gone = t2
	}
	if countEntity(filterID(e.changesSince(userA, h), gone), entThread, "delete") == 0 {
		t.Fatal("merged-away thread should be deleted in the change log")
	}
	// A late-arriving parent joins via its Message-ID key.
	acct.Deliver("INBOX", msg("p0@x", "Original", addr("Z", "z@x.com"), at.Add(-time.Hour)))
	e.sync(mbx.ID)
	if got := e.msgByHeader(userA, "p0@x").ThreadID; got == m1.ThreadID {
		t.Fatal("unrelated parent joined") // p0 is not referenced by anyone
	}
	acct.Deliver("INBOX", msg("p4@x", "Re: Original", addr("Z", "z@x.com"), at.Add(3*time.Minute), replyTo("p0@x", "p3@x")))
	e.sync(mbx.ID)
	if e.msgByHeader(userA, "p0@x").ThreadID != e.msgByHeader(userA, "p3@x").ThreadID {
		t.Fatal("p4 should merge p0's thread with the p-thread")
	}
}

func TestThreadAggregatesUnit(t *testing.T) {
	s := &Service{}
	st := &threadRow{}
	reps := []*msgRow{
		{ID: "1", FromEmail: "a@x", FromName: "A", Subject: "Hello", ReceivedAt: "2026-01-01T00:00:00.000Z", InInbox: true, Category: "people"},
		{ID: "2", FromEmail: "me@x", Outgoing: true, Subject: "Re: Hello", ReceivedAt: "2026-01-02T00:00:00.000Z", Seen: true, InSent: true},
		{ID: "3", FromEmail: "me@x", Outgoing: true, Draft: true, Subject: "Re: Hello", ReceivedAt: "2026-01-03T00:00:00.000Z"},
	}
	marks := markAgg{pinned: true, screened: true, snoozed: "2026-02-01T00:00:00.000Z"}
	sum, agg := s.aggregate(st, reps, map[string]contactFlags{"a@x": {vip: true, screening: "pending"}}, marks, true)
	if !sum.Pinned || sum.SnoozedUntil != marks.snoozed || sum.Muted {
		t.Fatalf("mark aggregate: %+v", sum)
	}
	if sum.MessageCount != 2 || sum.UnreadCount != 1 || sum.DraftCount != 1 || sum.Subject != "Hello" {
		t.Fatalf("%+v", sum)
	}
	if sum.LastMessageAt != "2026-01-02T00:00:00.000Z" || sum.LastFrom.Email != "me@x" || !sum.IsVIP || !agg.sent {
		t.Fatalf("%+v", sum)
	}
	if sum.Screened {
		t.Fatal("a thread we replied to is never screened")
	}
}

func filterID(cs []changeRow, id string) []changeRow {
	var out []changeRow
	for _, c := range cs {
		if c.ID == id {
			out = append(out, c)
		}
	}
	return out
}

// Every message of the thread delivered to both mailboxes: the thread
// belongs to both (mailboxIds/folderIds are unions over all copies).
func TestThreadMailboxUnionOverCopies(t *testing.T) {
	work, home := imapAccount("me@work.com"), imapAccount("me@home.com")
	e := newTestEnv(t, work, home)
	mw, mh := e.addMailbox(userA, work), e.addMailbox(userA, home)
	at := e.clock.now().Add(-time.Hour)
	for _, a := range []*fakeprovider.Account{work, home} {
		a.Deliver("INBOX", msg("fl1@x", "Fwd: Flight confirmation", addr("Air", "air@line.com"), at))
		a.Deliver("INBOX", msg("fl2@x", "Re: Fwd: Flight confirmation", addr("Pat", "pat@x.com"), at.Add(time.Minute), replyTo("fl1@x")))
	}
	e.sync(mw.ID)
	e.sync(mh.ID)
	th := e.threads(userA, "inbox")
	if len(th) != 1 || th[0].MessageCount != 2 {
		t.Fatalf("threads: %s", jsonOf(th))
	}
	if len(th[0].MailboxIDs) != 2 || len(th[0].FolderIDs) != 2 {
		t.Fatalf("mailboxIds/folderIds must cover all copies: %+v / %+v", th[0].MailboxIDs, th[0].FolderIDs)
	}
	var stored string
	_ = e.d.Store.R.QueryRow(`SELECT mailbox_ids FROM mail_threads WHERE id = ?`, th[0].ID).Scan(&stored)
	if !strings.Contains(stored, ",") {
		t.Fatalf("stored mailbox_ids = %s", stored)
	}
	for _, id := range []string{mw.ID, mh.ID} {
		p, err := e.s.listThreads(e.ctx, userA, listQuery{View: "inbox", Mailbox: id})
		if err != nil || len(p.Threads) != 1 {
			t.Fatalf("mailbox filter %s: %v %v", id, p, err)
		}
	}
	d := e.detail(userA, th[0].ID)
	if len(d.Messages) != 2 || len(d.Messages[0].FolderIDs) != 2 {
		t.Fatalf("detail: %s", jsonOf(d.Messages))
	}
}
