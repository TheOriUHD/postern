package mail

import (
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func cc(email string) func(*provider.Message) {
	return func(m *provider.Message) { m.Cc = []mailapi.Address{{Email: email}} }
}

// Anyone can write the user's own address into From. Such mail is not the
// user's: it gets warnings, its pictures stay out, and who it copies is no contact.
func TestMailForgedInTheUsersName(t *testing.T) {
	const fail = "mx.example.com; spf=fail smtp.mailfrom=evil.test; dkim=none; dmarc=fail header.from=example.com"
	const pass = "mx.example.com; dmarc=pass header.from=example.com"
	me := addr("Me", "me@example.com")
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	now := e.clock.now()
	acct.Deliver("Junk", msg("spam@x", "I know your password", me, now.Add(-5*time.Hour), authHeader(fail), cc("a1@evil.test")))
	acct.Deliver("INBOX", msg("forged@x", "I know your password", me, now.Add(-4*time.Hour), authHeader(fail), cc("a2@evil.test")))
	acct.Deliver("INBOX", msg("unchecked@x", "I know your password", me, now.Add(-4*time.Hour), cc("a3@evil.test")))
	acct.Deliver("INBOX", msg("foreign@x", "I know your password", me, now.Add(-4*time.Hour), authHeader("evil.test; dmarc=pass header.from=example.com"), cc("a4@evil.test")))
	acct.Deliver("Archive", msg("filed@x", "I know your password", me, now.Add(-4*time.Hour), authHeader(fail), cc("a5@evil.test")))
	// The user's own: sent, filed away from Sent, verified by their server, and a copy to themselves.
	acct.Deliver("Sent", msg("sent@x", "Lunch", me, now.Add(-3*time.Hour), cc("bob@x.com")))
	acct.Deliver("Archive", msg("moved@x", "Lunch", me, now.Add(-3*time.Hour)))
	acct.Deliver("INBOX", msg("verified@x", "Note to self", me, now.Add(-2*time.Hour), authHeader(pass)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	acct.Deliver("INBOX", msg("sent@x", "Lunch", me, now.Add(-3*time.Hour)))
	e.sync(mbx.ID)

	for id, own := range map[string]bool{"spam@x": false, "forged@x": false, "unchecked@x": false, "foreign@x": false, "filed@x": false,
		"moved@x": true, "verified@x": true} {
		m := e.msgByHeader(userA, id)
		if m.Outgoing != own {
			t.Errorf("%s: own = %v, want %v", id, m.Outgoing, own)
		}
	}
	for _, id := range []string{"spam@x", "forged@x"} {
		m := e.msgByHeader(userA, id)
		if len(m.Warnings) == 0 {
			t.Errorf("%s: no warning", id)
		}
		if e.s.remoteAllowed(e.ctx, userA, m, "") {
			t.Errorf("%s: pictures load", id)
		}
	}
	rows, err := queryStrings(e.ctx, e.d.Store.R, `SELECT CAST(outgoing AS TEXT) FROM mail_messages WHERE user_id = ? AND message_id_header = 'sent@x'`, userA)
	if err != nil || len(rows) != 2 || rows[0] != "1" || rows[1] != "1" {
		t.Errorf("a copy to oneself: %v %v", rows, err)
	}
	c, err := e.s.contactFlagsFor(e.ctx, e.d.Store.R, userA, []string{"a1@evil.test", "a2@evil.test", "a3@evil.test", "a4@evil.test", "a5@evil.test", "bob@x.com"})
	if err != nil {
		t.Fatal(err)
	}
	for k, f := range c {
		if f.known != (k == "bob@x.com") {
			t.Errorf("%s: written to before = %v", k, f.known)
		}
	}
	if !c["bob@x.com"].known {
		t.Error("bob is no contact")
	}
}

// "dmarc=pass" counts only from the mailbox's own server, and a name alone
// doesn't show it is: a sender can write any, the mailbox's own domain too.
func TestSenderChecksOfAnotherServerDontCount(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	e.s.authServers = nil
	mbx := e.addMailbox(userA, acct)
	now := e.clock.now()
	check := func(want bool, v string) {
		t.Helper()
		row, err := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.s.verifiedSender(e.ctx, e.d.Store.R, row, map[string][]string{"Authentication-Results": {v}}, "shop.test"); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
	// A server that adds none: plenty of mail, and nothing in it says who checks.
	for i := 0; i < 3*authMin; i++ {
		acct.Deliver("INBOX", msg("p"+itoa(i)+"@x", "Hi", addr("Ann", "ann@x.com"), now.Add(-time.Duration(60+i)*time.Minute)))
	}
	e.sync(mbx.ID)
	check(false, "mail.example.com; dmarc=pass header.from=shop.test")
	check(false, "evil.test; dmarc=pass header.from=shop.test")
	acct.Deliver("INBOX", msg("forged@x", "I know your password", addr("Me", "me@example.com"), now, authHeader("example.com; dmarc=pass header.from=example.com"), cc("a1@evil.test")))
	e.sync(mbx.ID)
	if m := e.msgByHeader(userA, "forged@x"); m.Outgoing {
		t.Error("forged check in the mailbox's own name: counts as the user's own mail")
	}
	// Filing it changes nothing.
	r, _ := acct.Find("forged@x")
	acct.MoveTo(r, "Archive")
	e.sync(mbx.ID)
	if m := e.msgByHeader(userA, "forged@x"); m == nil || m.Outgoing || m.InInbox {
		t.Errorf("moved by another program: %+v", m)
	}
	// A server that checks, under whatever name: most mail carries it.
	for i := 0; i < 4*authMin; i++ {
		acct.Deliver("INBOX", msg("h"+itoa(i)+"@x", "Hi", addr("Ann", "ann@x.com"), now.Add(-time.Duration(i)*time.Second), authHeader("mx"+itoa(i%3)+".hoster.test; dmarc=none")))
	}
	e.sync(mbx.ID)
	e.clock.advance(2 * authRetry)
	check(true, "mx7.hoster.test; dmarc=pass header.from=shop.test")
	check(false, "mx7.hoster.test; dmarc=fail header.from=shop.test")
	check(false, "mail.example.com; dmarc=pass header.from=shop.test")
}

// Archived in Postern, forged mail stays what it was.
func TestFiledForgedMailStaysForeign(t *testing.T) {
	a := newActionEnv(t, gmailAccount("me@example.com"), in("INBOX", msg("forged@x", "I know your password", addr("Me", "me@example.com"), time.Now().Add(-time.Hour))))
	if a.msgByHeader(userA, "forged@x").Outgoing {
		t.Fatal("own in the Inbox")
	}
	a.do(mailapi.Command{Type: "thread.archive", ThreadIDs: []string{a.thread("forged@x")}})
	r, _ := a.acct.Find("forged@x")
	a.acct.Update(r, func(m *provider.Message) { m.Subject += " " }) // listed again
	a.sync(a.mbx.ID)
	if m := a.msgByHeader(userA, "forged@x"); m.Outgoing || m.InInbox {
		t.Errorf("after archiving: own %v, in the Inbox %v", m.Outgoing, m.InInbox)
	}
}

// A note to oneself whose copy in Sent is listed later: never held back by the
// Screener, no warning about a stranger, and the user's own in the end.
func TestNoteToSelfBeforeItsSentCopy(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	e.settings.set(userA, "screener", true)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	me := addr("Me", "me@example.com")
	at := e.clock.now()
	acct.Deliver("INBOX", msg("note@x", "Buy milk", me, at))
	e.sync(mbx.ID)
	if n := len(e.threads(userA, "inbox")); n != 1 {
		t.Errorf("%d conversations in the Inbox, want the note", n)
	}
	if m := e.msgByHeader(userA, "note@x"); len(m.Warnings) != 0 {
		t.Errorf("warnings: %+v", m.Warnings)
	}
	acct.Deliver("Sent", msg("note@x", "Buy milk", me, at))
	e.sync(mbx.ID)
	rows, err := queryStrings(e.ctx, e.d.Store.R, `SELECT CAST(outgoing AS TEXT) FROM mail_messages WHERE user_id = ? AND message_id_header = 'note@x'`, userA)
	if err != nil || len(rows) != 2 || rows[0] != "1" || rows[1] != "1" {
		t.Errorf("own after the Sent copy: %v %v", rows, err)
	}
}
