package mail

import (
	"strings"
	"testing"
	"time"
)

// A device gets a message's content from its Hub when the Hub has it, and
// from the provider when it hasn't.
func TestDeviceFetchesBodyFromHubFirst(t *testing.T) {
	acct := imapAccount("me@example.com")
	at := time.Now().UTC().Add(-2 * time.Hour)
	acct.Deliver("INBOX", msg("h1@x", "On the Hub", addr("Ann", "ann@x.com"), at))
	acct.Deliver("INBOX", msg("h2@x", "Not on the Hub", addr("Ben", "ben@x.com"), at.Add(time.Minute)))
	acct.SetRaw("h1@x", []byte("From: ann@x.com\r\nSubject: On the Hub\r\nMessage-ID: <h1@x>\r\n\r\nhello from the hub copy\r\n"))
	acct.SetRaw("h2@x", []byte("From: ben@x.com\r\nSubject: Not on the Hub\r\nMessage-ID: <h2@x>\r\n\r\nstraight from the provider\r\n"))

	hub := newTestEnv(t, acct)
	hm := hub.addMailbox(userA, acct)
	hub.sync(hm.ID)
	h1 := hub.msgByHeader(userA, "h1@x")
	if _, err := hub.s.ensureBody(hub.ctx, userA, h1.ID); err != nil {
		t.Fatal(err)
	}
	// The endpoint: only what is stored, only the owner's.
	if resp, b := hub.do("GET", "/api/v1/message-source?mailbox="+hm.ID+"&messageId=h1%40x", userA, nil); resp.StatusCode != 200 || !strings.Contains(string(b), `"source"`) {
		t.Fatalf("source: %d %s", resp.StatusCode, b)
	}
	if resp, _ := hub.do("GET", "/api/v1/message-source?mailbox="+hm.ID+"&messageId=h2%40x", userA, nil); resp.StatusCode != 404 {
		t.Fatalf("not stored on the Hub: %d", resp.StatusCode)
	}
	if resp, _ := hub.do("GET", "/api/v1/message-source?mailbox="+hm.ID+"&messageId=h1%40x", userB, nil); resp.StatusCode != 404 {
		t.Fatalf("another user's message: %d", resp.StatusCode)
	}
	hubFetches := len(acct.Fetched)

	c := newClientEnv(t, acct)
	c.ctl.hub = hub.testEnvPtr()
	c.mirrorMailbox(hm.api())
	c.sync(hm.ID)

	d1 := c.msgByHeader(userA, "h1@x")
	if _, err := c.s.ensureBody(c.ctx, userA, d1.ID); err != nil {
		t.Fatal(err)
	}
	if len(acct.Fetched) != hubFetches {
		t.Fatalf("the device went to the provider for a message its Hub has (%d fetches)", len(acct.Fetched)-hubFetches)
	}
	if body, err := c.s.messageBody(c.ctx, userA, d1.ID, ""); err != nil || !strings.Contains(body.Text, "hello from the hub copy") {
		t.Fatalf("body from the Hub: %+v %v", body, err)
	}

	d2 := c.msgByHeader(userA, "h2@x")
	if _, err := c.s.ensureBody(c.ctx, userA, d2.ID); err != nil {
		t.Fatal(err)
	}
	if len(acct.Fetched) != hubFetches+1 {
		t.Fatalf("fallback to the provider: %d fetches", len(acct.Fetched)-hubFetches)
	}
	if body, err := c.s.messageBody(c.ctx, userA, d2.ID, ""); err != nil || !strings.Contains(body.Text, "straight from the provider") {
		t.Fatalf("body from the provider: %+v %v", body, err)
	}
}
