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

// "dmarc=pass" counts only from the mailbox's own server.
func TestSenderChecksOfAnotherServerDontCount(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	now := e.clock.now()
	hdr := func(v string) map[string][]string { return map[string][]string{"Authentication-Results": {v}} }
	check := func(want bool, v string) {
		t.Helper()
		row, err := e.s.loadMailbox(e.ctx, e.d.Store.R, userA, mbx.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.s.verifiedSender(e.ctx, e.d.Store.R, row, hdr(v), "shop.test"); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
	check(true, "mail.example.com; dmarc=pass header.from=shop.test")
	check(false, "mail.example.com; dmarc=fail header.from=shop.test")
	check(false, "evil.test; dmarc=pass header.from=shop.test")
	check(false, "mx.hoster.test; dmarc=pass header.from=shop.test")
	// The hoster's servers have names of their own: most mail carries them.
	for i := 0; i < authMin+2; i++ {
		acct.Deliver("INBOX", msg("h"+itoa(i)+"@x", "Hi", addr("Ann", "ann@x.com"), now.Add(-time.Duration(i)*time.Minute), authHeader("mx.hoster.test; dmarc=none")))
	}
	e.sync(mbx.ID)
	e.clock.advance(2 * authRetry)
	check(true, "mx.hoster.test; dmarc=pass header.from=shop.test")
	check(false, "evil.test; dmarc=pass header.from=shop.test")
}
