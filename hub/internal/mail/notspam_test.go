package mail

import (
	"net/textproto"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func TestNotSpamIsRemembered(t *testing.T) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	e.sync(mb.ID)
	n := 0
	deliver := func(from, auth string) string {
		t.Helper()
		n++
		id := string(rune('a'+n)) + "@x"
		acc.Deliver("Junk", msg(id, "Mail "+id, addr("Shop", from), e.clock.now().Add(-time.Second), func(m *provider.Message) {
			m.Headers = textproto.MIMEHeader{"Authentication-Results": {"mx.example.com; dkim=pass header.d=" + auth + "; dmarc=pass header.from=" + auth}}
		}))
		e.sync(mb.ID)
		return id
	}
	spamHas := func(id string) bool {
		m := e.msgByHeader(userA, id)
		return m != nil && m.InSpam
	}
	yes, no := true, false

	first := deliver("news@shop.org", "shop.org")
	if !spamHas(first) {
		t.Fatal("setup: not in Spam")
	}
	th := e.threads(userA, "spam")[0]
	// Dragged to the Inbox.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "m1", Type: "thread.moveToInbox", ThreadIDs: []string{th.ID}}))
	e.runOps(mb.ID)
	if op := lastOp(t, acc); op.Kind != provider.OpNotSpam {
		t.Errorf("the provider is told %q, want not_spam", op.Kind)
	}
	if id := deliver("news@shop.org", "shop.org"); spamHas(id) || len(e.threads(userA, "inbox")) != 2 {
		t.Error("later mail of the sender stays in Spam")
	}
	// Someone else writing in that name, and another address there, stay in Spam.
	if id := deliver("news@shop.org", "evil.top"); !spamHas(id) {
		t.Error("unverified mail taken out of Spam")
	}
	if id := deliver("other@shop.org", "shop.org"); !spamHas(id) {
		t.Error("another address taken out of Spam")
	}
	// Reported as spam again: forgotten.
	inbox := e.threads(userA, "inbox")[0]
	e.mustOK(e.exec(userA, mailapi.Command{ID: "s1", Type: "thread.spam", ThreadIDs: []string{inbox.ID}, Spam: &yes}))
	if id := deliver("news@shop.org", "shop.org"); !spamHas(id) {
		t.Error("still remembered after Report spam")
	}
	// What a rule or the Hub itself moves teaches nothing.
	id := deliver("auto@shop.org", "shop.org")
	if _, err := e.s.Exec(e.ctx, userA, "rules", []mailapi.Command{{ID: "r1", Type: "message.spam", MessageIDs: []string{e.msgByHeader(userA, id).ID}, Spam: &no}}); err != nil {
		t.Fatal(err)
	}
	if id := deliver("auto@shop.org", "shop.org"); !spamHas(id) {
		t.Error("learned from a rule")
	}
	// Blocking wins.
	e.mustOK(e.exec(userA, mailapi.Command{ID: "m2", Type: "message.spam", MessageIDs: []string{e.msgByHeader(userA, "e@x").ID}, Spam: &no}))
	e.mustOK(e.exec(userA, mailapi.Command{ID: "b1", Type: "sender.block", Email: "other@shop.org", Blocked: &yes}))
	if id := deliver("other@shop.org", "shop.org"); !spamHas(id) {
		t.Error("a blocked sender taken out of Spam")
	}
}
