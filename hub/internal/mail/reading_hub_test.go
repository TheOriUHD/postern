package mail

// Reading, through the engine: search finds what people type, and mail stored
// by an older version is read again.

import (
	"testing"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

func TestSearchAccentsAndCJK(t *testing.T) {
	acct := imapAccount("me@work.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	// The subject as a Mac sends it: letters and accents apart.
	acct.Deliver("INBOX", msg("s@x", "Mu\u0308ller Pru\u0308fung", addr("Jürgen Müller", "j@acme.com"), e.clock.now().Add(-time.Hour),
		func(m *provider.Message) { m.HasAttachments = true }))
	acct.SetRaw("s@x", withAttachment("s@x", "x", "这是一封中文邮件。これは日本語のメールです。", "Übersicht.txt", "text/plain", []byte("x")))
	e.sync(mbx.ID)
	if _, err := e.s.ensureBody(e.ctx, userA, e.msgByHeader(userA, "s@x").ID); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"邮件", "中文邮件", "日本語のメール", "body:邮件", "subject:Müller", "subject:muller", "subject:prüfung",
		"from:muller", "from:Jurgen", "filename:ubersicht", "filename:Übersicht", "Muller"} {
		_, threads, _, err := e.s.SearchThreads(e.ctx, userA, q, nil, 10)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		if len(threads) != 1 {
			t.Errorf("%q: %d hits", q, len(threads))
		}
	}
	for _, q := range []string{"件邮", "subject:maller"} {
		if _, threads, _, _ := e.s.SearchThreads(e.ctx, userA, q, nil, 10); len(threads) != 0 {
			t.Errorf("%q: %d hits, want none", q, len(threads))
		}
	}
}

func TestReindexRereadsStoredMail(t *testing.T) {
	acct := imapAccount("me@work.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	acct.Deliver("INBOX", msg("old@x", "Quote", addr("Alice", "alice@acme.com"), e.clock.now().Add(-time.Hour)))
	acct.SetRaw("old@x", []byte("From: Alice <alice@acme.com>\r\nSubject: Quote\r\nMessage-ID: <old@x>\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: text/plain; charset=iso-8859-1\r\n\r\nit\x92s fine\r\n"))
	e.sync(mbx.ID)
	id := e.msgByHeader(userA, "old@x").ID
	if _, err := e.s.ensureBody(e.ctx, userA, id); err != nil {
		t.Fatal(err)
	}
	// As an older version stored it.
	if err := e.s.writeBlob(e.ctx, userA, id, "json", []byte(`{"text":"it\u0092s fine","headers":{}}`)); err != nil {
		t.Fatal(err)
	}
	if err := e.s.d.Store.Tx(e.ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE mail_messages SET snippet = ?, subject = ? WHERE id = ?`, "it\u0092s fine", "Gr\xfc\xdfe", id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.s.reindexMessage(e.ctx, userA, id)
	m := e.msgByHeader(userA, "old@x")
	if m.Snippet != "it’s fine" || m.Subject != "Grüße" {
		t.Errorf("snippet %q subject %q", m.Snippet, m.Subject)
	}
	c, err := e.s.loadContent(e.ctx, userA, id)
	if err != nil || c.Text != "it’s fine\n" && c.Text != "it’s fine" {
		t.Errorf("content %q %v", c.Text, err)
	}
}
