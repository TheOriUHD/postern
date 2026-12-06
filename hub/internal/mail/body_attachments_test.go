package mail

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// Attachments exist only once a body is stored. A client that was handed a
// message before that holds it without them, and must learn them from the
// change feed: otherwise a mail that is only an attachment shows nothing.

// pdfOnly is a mail whose whole content is one PDF.
func pdfOnly(msgID string) []byte {
	return []byte("From: Ann <ann@x.com>\r\nTo: me@example.com\r\nSubject: Scan\r\nMessage-ID: <" + msgID + ">\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: application/pdf; name=scan.pdf\r\n" +
		"Content-Disposition: attachment; filename=scan.pdf\r\nContent-Transfer-Encoding: base64\r\n\r\nJVBERi0xLjQKJSVFT0YK\r\n--b--\r\n")
}

// deliverWithAttachment delivers a mail the provider already reports as
// having attachments (IMAP BODYSTRUCTURE, or a device's copy from its Hub),
// so storing the body changes no thread summary.
func deliverWithAttachment(e *testEnv, acct *fakeprovider.Account, msgID string) {
	acct.Deliver("INBOX", msg(msgID, "Scan", addr("Ann", "ann@x.com"), e.clock.now().Add(-40*24*time.Hour), func(m *provider.Message) {
		m.HasAttachments = true
	}))
	acct.SetRaw(msgID, pdfOnly(msgID))
}

// messageAnnounced returns the attachments of the last upsert of message id
// in cs, and whether there was one.
func messageAnnounced(t *testing.T, e *testEnv, seq int64, id string) ([]mailapi.Attachment, bool) {
	t.Helper()
	var atts []mailapi.Attachment
	found := false
	for _, c := range e.changesSince(userA, seq) {
		if c.Entity != entMessage || c.ID != id || c.Op != "upsert" {
			continue
		}
		var m mailapi.Message
		if err := json.Unmarshal(c.Data, &m); err != nil {
			t.Fatal(err)
		}
		atts, found = m.Attachments, true
	}
	return atts, found
}

func wantPDFAnnounced(t *testing.T, e *testEnv, seq int64, id string) {
	t.Helper()
	atts, ok := messageAnnounced(t, e, seq, id)
	if !ok {
		t.Fatal("the message was not announced: clients keep it without its attachments")
	}
	if len(atts) != 1 || atts[0].Filename != "scan.pdf" || atts[0].Inline {
		t.Fatalf("announced attachments: %+v", atts)
	}
}

// Opening a message whose body is being fetched ahead of time (the read-ahead
// that opening its thread starts) joins that download; the stored body must
// still be announced like an opened one.
func TestOpenedBodyJoiningReadAheadIsAnnounced(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	deliverWithAttachment(e, acct, "scan@x")
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	m := e.msgByHeader(userA, "scan@x")
	if m.BodyState != "fetchable" {
		t.Fatalf("body state %q", m.BodyState)
	}
	seq := e.head()

	acct.FetchDelay = 300 * time.Millisecond
	ahead := make(chan error, 1)
	go func() {
		_, err := e.s.ensureBodyFor(e.ctx, userA, m.ID, bodyBackground)
		ahead <- err
	}()
	waitFor(t, func() bool {
		e.s.flightMu.Lock()
		defer e.s.flightMu.Unlock()
		return e.s.flights[userA+"\x00"+m.ID] != nil
	})
	if _, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := <-ahead; err != nil {
		t.Fatal(err)
	}
	if n := len(acct.Fetched); n != 1 {
		t.Fatalf("fetched %d times", n)
	}
	wantPDFAnnounced(t, e, seq, m.ID)
}

// A body fetched ahead of time for a message a client was just handed
// without it (its thread opened) is announced when it brings attachments;
// bodies of messages nobody was handed stay off the feed.
func TestBodyFetchedAheadAnnouncesAttachmentsOfHandedOutMessage(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	deliverWithAttachment(e, acct, "scan@x")
	deliverWithAttachment(e, acct, "quiet@x")
	acct.Deliver("INBOX", msg("plain@x", "Plain", addr("Bo", "bo@x.com"), e.clock.now().Add(-41*24*time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	scan, quiet, plain := e.msgByHeader(userA, "scan@x"), e.msgByHeader(userA, "quiet@x"), e.msgByHeader(userA, "plain@x")

	// The thread is opened before the body is there: no attachments yet.
	d := e.detail(userA, scan.ThreadID)
	if len(d.Messages) != 1 || d.Messages[0].BodyState != "fetchable" || len(d.Messages[0].Attachments) != 0 {
		t.Fatalf("detail before the body: %+v", d.Messages)
	}
	e.detail(userA, plain.ThreadID)
	seq := e.head()

	for _, id := range []string{scan.ID, quiet.ID, plain.ID} {
		if _, err := e.s.ensureBodyFor(e.ctx, userA, id, bodyBackground); err != nil {
			t.Fatal(err)
		}
	}
	wantPDFAnnounced(t, e, seq, scan.ID)
	if _, ok := messageAnnounced(t, e, seq, quiet.ID); ok {
		t.Fatal("a body fetched ahead for a message nobody was handed was announced")
	}
	if _, ok := messageAnnounced(t, e, seq, plain.ID); ok {
		t.Fatal("a body without attachments was announced")
	}
	// Opening the thread again after the body was stored: the attachment is there.
	if d := e.detail(userA, scan.ThreadID); len(d.Messages[0].Attachments) != 1 {
		t.Fatalf("detail after the body: %+v", d.Messages[0].Attachments)
	}
	// Opening it now (the body is stored) announces nothing new.
	seq = e.head()
	if _, err := e.s.messageBody(e.ctx, userA, scan.ID, ""); err != nil {
		t.Fatal(err)
	}
	if cs := e.changesSince(userA, seq); len(cs) != 0 {
		t.Fatalf("reading a stored body emitted %+v", cs)
	}
}

// The same body stored twice at once (a download and the sync) must not fail
// one of them: each write has its own temporary file.
func TestConcurrentBlobWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "msg_x.eml")
	var wg sync.WaitGroup
	errs := make([]error, 16)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = writeFileSync(path, []byte(strings.Repeat("x", 64<<10)))
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("concurrent write: %v", err)
		}
	}
	if b, err := os.ReadFile(path); err != nil || len(b) != 64<<10 {
		t.Fatalf("blob: %d bytes, %v", len(b), err)
	}
	if left, _ := filepath.Glob(path + ".*"); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}
