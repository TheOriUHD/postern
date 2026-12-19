package mail

import (
	"net/textproto"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

func listHeaders(listID, unsub string, oneClick bool) func(*provider.Message) {
	return func(m *provider.Message) {
		h := textproto.MIMEHeader{}
		if listID != "" {
			h.Set("List-Id", "<"+listID+">")
		}
		if unsub != "" {
			h.Set("List-Unsubscribe", unsub)
		}
		if oneClick {
			h.Set("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
		}
		m.Headers = h
	}
}

func TestSubscriptionsAggregate(t *testing.T) {
	work := imapAccount("me@example.com")
	home := imapAccount("me@home.test")
	e := newTestEnv(t, work, home)
	now := e.clock.now()
	day := 24 * time.Hour

	// A weekly list at two mailboxes: 3 mails in the last 30 days, one older.
	for i, ago := range []time.Duration{2 * day, 9 * day, 16 * day, 45 * day} {
		acct := work
		if i == 1 {
			acct = home
		}
		acct.Deliver("INBOX", msg("wk"+itoa(i)+"@x", "Weekly "+itoa(i), addr("Shop News", "news@shop.test"), now.Add(-ago),
			listHeaders("weekly.shop.test", "<https://shop.test/u?i="+itoa(i)+">", true)))
	}
	// The same sender's second list is its own subscription; already archived.
	work.Deliver("Archive", msg("deal@x", "Deal", addr("Shop Deals", "news@shop.test"), now.Add(-3*day),
		listHeaders("deals.shop.test", "<mailto:leave@shop.test>", false)))
	// A newsletter without List-Id groups by sender.
	work.Deliver("INBOX", msg("blog@x", "New post", addr("Blog", "hello@blog.test"), now.Add(-1*day),
		listHeaders("", "<https://blog.test/unsub>", false)))
	// Not subscriptions: a person, mail in Trash, mail older than a year.
	work.Deliver("INBOX", msg("p@x", "Hi", addr("Ann", "ann@friends.test"), now.Add(-1*day)))
	work.Deliver("Trash", msg("tr@x", "Gone", addr("Junk", "junk@spam.test"), now.Add(-1*day), listHeaders("junk.test", "<https://spam.test/u>", false)))
	work.Deliver("INBOX", msg("old@x", "Old", addr("Old", "old@past.test"), now.Add(-400*day), listHeaders("old.test", "", false)))

	mw, mh := e.addMailbox(userA, work), e.addMailbox(userA, home)
	e.sync(mw.ID)
	e.sync(mh.ID)
	e.mustOK(e.exec(userA, mailapi.Command{ID: "b1", Type: "sender.block", Email: "hello@blog.test", Blocked: ptr(true)}))

	var res struct {
		Subscriptions []Subscription `json:"subscriptions"`
		Days          int            `json:"days"`
	}
	if code := e.getJSON("/api/v1/subscriptions", userA, &res); code != 200 {
		t.Fatalf("status %d", code)
	}
	if res.Days != 30 || len(res.Subscriptions) != 3 {
		t.Fatalf("got %d subscriptions: %+v", len(res.Subscriptions), res.Subscriptions)
	}
	// Most mail in 30 days first, then the newest.
	weekly, blog, deals := res.Subscriptions[0], res.Subscriptions[1], res.Subscriptions[2]
	if weekly.ID != "list:weekly.shop.test" || weekly.RecentCount != 3 || weekly.Name != "Shop News" || weekly.Email != "news@shop.test" ||
		len(weekly.MailboxIDs) != 2 || len(weekly.InboxThreadIDs) != 4 || weekly.Unsubscribe != "oneclick" || weekly.ThreadID == "" {
		t.Errorf("weekly: %+v", weekly)
	}
	if d := e.detail(userA, weekly.ThreadID); len(d.Messages) == 0 || d.Messages[0].Subject != "Weekly 0" {
		t.Errorf("weekly unsubscribe thread is not the newest")
	}
	if deals.ID != "list:deals.shop.test" || deals.RecentCount != 1 || len(deals.InboxThreadIDs) != 0 || deals.Unsubscribe != "mailto" {
		t.Errorf("deals: %+v", deals)
	}
	if blog.ID != "from:hello@blog.test" || !blog.Blocked || blog.Unsubscribe != "url" || blog.RecentCount != 1 {
		t.Errorf("blog: %+v", blog)
	}
	// A shorter window: one mail each, newest first.
	if e.getJSON("/api/v1/subscriptions?days=5", userA, &res); res.Subscriptions[0].ID != "from:hello@blog.test" || res.Subscriptions[0].RecentCount != 1 ||
		res.Subscriptions[1].ID != "list:weekly.shop.test" || res.Subscriptions[1].RecentCount != 1 {
		t.Errorf("days=5 order: %+v", res.Subscriptions)
	}
	if code := e.getJSON("/api/v1/subscriptions?days=0", userA, nil); code != 400 {
		t.Errorf("days=0: %d", code)
	}
	// Another user sees nothing.
	if e.getJSON("/api/v1/subscriptions", userB, &res); len(res.Subscriptions) != 0 {
		t.Errorf("user B sees %d", len(res.Subscriptions))
	}

	// An unsubscribe the engine carried out is remembered for the list.
	e.auto.result = map[string]string{"method": "mailto_sent", "to": "leave@shop.test"}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "u1", Type: "thread.unsubscribe", ThreadID: deals.ThreadID}))
	// Opening the sender's page is not.
	e.auto.result = map[string]string{"method": "url", "url": "https://shop.test/u"}
	e.mustOK(e.exec(userA, mailapi.Command{ID: "u2", Type: "thread.unsubscribe", ThreadID: weekly.ThreadID}))
	e.getJSON("/api/v1/subscriptions", userA, &res)
	for _, s := range res.Subscriptions {
		if got := s.UnsubscribedAt != ""; got != (s.ID == "list:deals.shop.test") {
			t.Errorf("%s unsubscribedAt=%q", s.ID, s.UnsubscribedAt)
		}
	}
}
func ptr[T any](v T) *T { return &v }
