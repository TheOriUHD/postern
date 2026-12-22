package mail

import (
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// The Sent view goes by the user's own messages: a reply that arrives later
// neither moves the conversation up nor is what it opens at.
func TestSentViewOrdersByOwnMessage(t *testing.T) {
	acc := imapAccount("me@work.com")
	e := newTestEnv(t, acc)
	mb := e.addMailbox(userA, acc)
	at := e.clock.now().Add(-10 * time.Hour)
	me, them := addr("Me", "me@work.com"), addr("Carol", "carol@x.org")
	acc.Deliver("Sent", msg("ask@x", "Application", me, at))
	acc.Deliver("Sent", msg("bill@x", "Refund", me, at.Add(time.Hour)))
	acc.Deliver("INBOX", msg("answer@x", "Re: Application", them, at.Add(5*time.Hour), func(m *provider.Message) { m.InReplyTo, m.References = "ask@x", []string{"ask@x"} }))
	e.sync(mb.ID)

	sent := e.threads(userA, "sent")
	if got := titles(sent); got != "Refund|Application" {
		t.Fatalf("sent order = %s", got)
	}
	mine := e.msgByHeader(userA, "ask@x")
	app := sent[1]
	if app.SentMessageID != mine.ID || app.SentAt != mine.ReceivedAt || app.LastMessageAt <= app.SentAt {
		t.Fatalf("sent fields: %+v", app)
	}
	// Elsewhere the reply still counts.
	if got := titles(e.threads(userA, "all")); got != "Application|Refund" {
		t.Fatalf("all mail order = %s", got)
	}
	// Paging follows the same order, by date and in reverse.
	for order, want := range map[string]string{"": "Refund|Application", "asc": "Application|Refund"} {
		var got []mailapi.ThreadSummary
		lq := listQuery{View: "sent", Limit: 1, Order: order}
		for {
			p, err := e.s.listThreads(e.ctx, userA, lq)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, p.Threads...)
			if p.NextCursor == nil {
				break
			}
			lq.Cursor = *p.NextCursor
		}
		if titles(got) != want {
			t.Fatalf("paged %q = %s, want %s", order, titles(got), want)
		}
	}
}
