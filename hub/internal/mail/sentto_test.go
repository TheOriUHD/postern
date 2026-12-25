package mail

import (
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func TestSentViewRecipients(t *testing.T) {
	acc := imapAccount("me@example.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	e.sync(mb.ID)
	acc.Deliver("Sent", msg("s@x", "Offer", addr("Me", "me@example.com"), e.clock.now().Add(-time.Minute), func(m *provider.Message) {
		m.To = []provider.Address{{Name: "Anna", Email: "anna@x.org"}, {Email: "bob@x.org"}}
	}))
	e.sync(mb.ID)
	check := func(when string, l []mailapi.ThreadSummary) {
		t.Helper()
		if len(l) != 1 || len(l[0].SentTo) != 2 || l[0].SentTo[0].Name != "Anna" {
			t.Fatalf("%s: %s", when, jsonOf(l))
		}
	}
	check("new", e.threads(userA, "sent"))
	if _, err := e.d.Store.W.Exec(`UPDATE mail_threads SET sent_to = ''`); err != nil {
		t.Fatal(err)
	}
	check("stored by an older version", e.threads(userA, "sent"))
	var page ThreadPage
	e.getJSON("/api/v1/threads?view=sent&unit=message", userA, &page)
	check("message list", page.Threads)
}
