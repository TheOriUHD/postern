package mail

import (
	"testing"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Mail stored before attachment text was searchable gets it from the
// background reindex, once per mailbox.
func TestReindexAddsAttachmentText(t *testing.T) {
	acct := imapAccount("me@work.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	acct.Deliver("INBOX", msg("old@x", "Old invoice", addr("Alice", "alice@acme.com"), e.clock.now().Add(-time.Hour),
		func(m *provider.Message) { m.HasAttachments = true }))
	acct.SetRaw("old@x", withAttachment("old@x", "Old invoice", "See attached.", "old.pdf", "application/pdf", tinyPDF("Reference ZX-9921")))
	e.sync(mbx.ID)
	id := e.msgByHeader(userA, "old@x").ID
	if _, err := e.s.ensureBody(e.ctx, userA, id); err != nil {
		t.Fatal(err)
	}
	found := func() int {
		_, threads, _, err := e.s.SearchThreads(e.ctx, userA, "ZX-9921", nil, 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(threads)
	}
	if found() != 1 {
		t.Fatal("expected the stored body to be indexed with attachment text")
	}
	// Simulate mail from before 2H: its index row lacks the attachment text.
	m, err := e.s.loadMessage(e.ctx, e.s.d.Store.R, userA, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.d.Store.Tx(e.ctx, func(tx *store.Tx) error { return e.s.indexMessage(tx, m, "See attached.", "") }); err != nil {
		t.Fatal(err)
	}
	if found() != 0 {
		t.Fatal("setup: attachment text should be gone from the index")
	}
	for i := 0; i < 5; i++ {
		more, err := e.s.reindexStep(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
	}
	if found() != 1 {
		t.Fatal("reindex did not add the attachment text")
	}
	if more, _ := e.s.reindexStep(e.ctx); more {
		t.Error("the pass should have finished for the mailbox")
	}
}
