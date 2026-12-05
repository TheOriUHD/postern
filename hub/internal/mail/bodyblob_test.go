package mail

import (
	"os"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// HS-04: a body blob that a power loss left empty or truncated is fetched
// again instead of failing for good.
func TestBrokenBodyBlobIsFetchedAgain(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.Deliver("INBOX", msg("b1@x", "Hi", addr("Ann", "ann@x.com"), time.Now().UTC().Add(-time.Hour)))
	acct.SetRaw("b1@x", []byte("From: Ann <ann@x.com>\r\nSubject: Hi\r\nMessage-ID: <b1@x>\r\nContent-Type: text/plain\r\n\r\nHello there\r\n"))
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	m := e.msgByHeader(userA, "b1@x")
	if b, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil || b.Text == "" {
		t.Fatalf("first open: %v", err)
	}
	fetched := len(acct.Fetched)

	// Empty json blob (an unsynced write after a power loss).
	if err := os.WriteFile(e.s.blobPath(userA, m.ID, "json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.s.bodyCache.dropMessage(userA, m.ID)
	if b, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil || b.Text == "" {
		t.Fatalf("open after empty blob: %+v %v", b, err)
	}
	if len(acct.Fetched) != fetched+1 {
		t.Fatalf("body not fetched again (%d fetches)", len(acct.Fetched)-fetched)
	}

	// Garbage eml blob: the raw download heals too.
	if err := os.WriteFile(e.s.blobPath(userA, m.ID, "eml"), []byte("garbage that does not decrypt"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.s.bodyCache.dropMessage(userA, m.ID)
	raw, _, err := e.s.rawMessage(e.ctx, userA, m.ID)
	if err != nil || len(raw) == 0 {
		t.Fatalf("raw after corrupt blob: %v", err)
	}
	if len(acct.Fetched) != fetched+2 {
		t.Fatalf("raw not fetched again (%d fetches)", len(acct.Fetched)-fetched)
	}
}

// SY-08: prefetch skips messages larger than prefetchMaxSize, by their known
// size or (size unknown, Graph) by the fetch limit; opening one fetches it.
func TestPrefetchSkipsLargeMessages(t *testing.T) {
	acct := imapAccount("me@example.com")
	now := time.Now().UTC()
	big := strings.Repeat("x", prefetchMaxSize+1)
	acct.Deliver("INBOX", msg("small@x", "Small", addr("Ann", "ann@x.com"), now.Add(-time.Hour)))
	acct.Deliver("INBOX", msg("sized@x", "Sized", addr("Ann", "ann@x.com"), now.Add(-2*time.Hour), func(m *provider.Message) {
		m.Size = prefetchMaxSize + 1
	}))
	acct.Deliver("INBOX", msg("unsized@x", "Unsized", addr("Ann", "ann@x.com"), now.Add(-3*time.Hour)))
	acct.SetRaw("unsized@x", []byte("From: Ann <ann@x.com>\r\nSubject: Unsized\r\nMessage-ID: <unsized@x>\r\nContent-Type: text/plain\r\n\r\n"+big+"\r\n"))
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	e.s.getWorker(mbx.ID, userA).prefetchBodies(e.ctx)
	if e.msgByHeader(userA, "small@x").BodyState != "available" {
		t.Fatal("small body not prefetched")
	}
	for _, id := range []string{"sized@x", "unsized@x"} {
		if st := e.msgByHeader(userA, id).BodyState; st != "fetchable" {
			t.Fatalf("%s: body state %s after prefetch", id, st)
		}
	}
	for _, ref := range acct.Fetched {
		if m, _ := acct.Message(ref); m.MessageID == "sized@x" {
			t.Fatal("message of known large size was downloaded ahead")
		}
	}
	m := e.msgByHeader(userA, "unsized@x")
	if b, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil || !strings.Contains(b.Text, "xxx") {
		t.Fatalf("opening the large message: %v", err)
	}
}
