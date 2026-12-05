package mail

import (
	"bytes"
	"encoding/base64"
	"io"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/providers"
	"postern/hub/internal/providers/devmail"
)

// D-010: opening a large message downloads its text, not its attachments.
// The attachments are listed with their sizes, fetched once when opened and
// kept; downloading the original still gives the whole message. Real IMAP
// adapter against the in-process devmail server.
func TestLargeMessageFetchesTextFirst(t *testing.T) {
	st := devmail.NewStore()
	email := "alice@example.test"
	u := devmail.CreateAccount(st, email, "pw")
	ln, srv, err := devmail.ServeIMAP(st, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	sln, ssrv, err := devmail.ServeSMTP(st, "127.0.0.1:0", devmail.SMTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ssrv.Close() })
	pdf := bytes.Repeat([]byte("%PDF-1.7 attachment bytes "), 20000) // ~520 KB
	enc := base64.StdEncoding.EncodeToString(pdf)
	// 72-character lines (as some mailers write them): the size estimated
	// from the encoded size (76 per line) is close, but not exact.
	var lines strings.Builder
	for len(enc) > 72 {
		lines.WriteString(enc[:72] + "\r\n")
		enc = enc[72:]
	}
	lines.WriteString(enc + "\r\n")
	now := time.Now().UTC()
	raw := "From: Ann <ann@example.org>\r\nTo: " + email + "\r\nSubject: Contract\r\nDate: " + now.Format(time.RFC1123Z) +
		"\r\nMessage-ID: <contract@example.org>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"b1\"\r\n\r\n" +
		"--b1\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nPlease sign the attached contract.\r\n" +
		"--b1\r\nContent-Type: application/pdf; name=\"contract.pdf\"\r\nContent-Disposition: attachment; filename=\"contract.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		lines.String() + "--b1--\r\n"
	in, _ := u.Mailbox("INBOX")
	in.Append([]byte(raw), nil, now)

	e := newTestEnv(t)
	e.s.providers = providers.Registry()
	e.clock.t = now
	ih, ip := splitHP(t, ln.Addr().String())
	sh, sp := splitHP(t, sln.Addr().String())
	resp, b := e.do("POST", "/api/v1/mailboxes", userA, map[string]any{"kind": "password", "email": email, "password": "pw",
		"imap": map[string]any{"host": ih, "port": ip, "security": "none"}, "smtp": map[string]any{"host": sh, "port": sp, "security": "none"}})
	if resp.StatusCode != 200 {
		t.Fatalf("add mailbox: %d %s", resp.StatusCode, b)
	}
	var mbx Mailbox
	_ = jsonUnmarshal(b, &mbx)
	e.sync(mbx.ID)
	e.s.bgWG.Wait()
	m := e.msgByHeader(userA, "contract@example.org")
	if m == nil {
		t.Fatal("not synced")
	}
	body, err := e.s.messageBody(e.ctx, userA, m.ID, "")
	if err != nil || !strings.Contains(body.Text, "Please sign") {
		t.Fatalf("body: %+v %v", body, err)
	}
	stored, err := e.s.readBlob(e.ctx, userA, m.ID, "eml")
	if err != nil || len(stored) > 8<<10 {
		t.Fatalf("stored source is %d bytes (the message is %d): %v", len(stored), len(raw), err)
	}
	var attID, section string
	var size int64
	if err := e.d.Store.R.QueryRow(`SELECT id, size, COALESCE(section, '') FROM mail_attachments WHERE message_id = ?`, m.ID).Scan(&attID, &size, &section); err != nil {
		t.Fatal(err)
	}
	if section != "2" || size < int64(len(pdf))*95/100 || size > int64(len(pdf))*105/100 {
		t.Fatalf("attachment row: section %q size %d (real %d)", section, size, len(pdf))
	}
	// Not downloaded yet: the size is an estimate.
	if atts, err := e.s.loadAttachments(e.ctx, e.d.Store.R, []string{m.ID}); err != nil || len(atts[m.ID]) != 1 || !atts[m.ID][0].SizeEstimated || atts[m.ID][0].Size != size {
		t.Fatalf("before the fetch: %+v %v", atts, err)
	}
	if size == int64(len(pdf)) {
		t.Fatalf("the estimate is already exact (%d): the test can't tell it from the real size", size)
	}
	seq := e.head()
	// The original, downloaded: the whole message.
	if r, b := e.do("GET", "/api/v1/messages/"+m.ID+"/raw", userA, nil); r.StatusCode != 200 || !bytes.Contains(b, []byte(lines.String()[:200])) || len(b) < len(raw)-100 {
		t.Fatalf("original: %d, %d bytes of %d", r.StatusCode, len(b), len(raw))
	}
	for i := 0; i < 2; i++ {
		rc, meta, err := e.s.OpenAttachment(e.ctx, userA, attID)
		if err != nil {
			t.Fatalf("open attachment (%d): %v", i, err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		if !bytes.Equal(data, pdf) || meta.Size != int64(len(pdf)) || meta.Filename != "contract.pdf" {
			t.Fatalf("attachment (%d): %d bytes, meta %+v", i, len(data), meta)
		}
		if i == 0 {
			_ = srv.Close() // the second open is served from what was kept
		}
	}
	// After the fetch: the real size is stored and the message was emitted
	// with it, no longer marked as an estimate.
	if atts, err := e.s.loadAttachments(e.ctx, e.d.Store.R, []string{m.ID}); err != nil || len(atts[m.ID]) != 1 || atts[m.ID][0].SizeEstimated || atts[m.ID][0].Size != int64(len(pdf)) {
		t.Fatalf("after the fetch: %+v %v", atts, err)
	}
	var emitted *mailapi.Message
	for _, c := range e.changesSince(userA, seq) {
		if c.Entity == entMessage && c.ID == m.ID && c.Op == "upsert" {
			emitted = new(mailapi.Message)
			if err := jsonUnmarshal(c.Data, emitted); err != nil {
				t.Fatal(err)
			}
		}
	}
	if emitted == nil || len(emitted.Attachments) != 1 || emitted.Attachments[0].Size != int64(len(pdf)) || emitted.Attachments[0].SizeEstimated {
		t.Fatalf("message change after the fetch: %+v", emitted)
	}
	// Removing the message removes the kept part too.
	if _, err := e.s.readBlob(e.ctx, userA, m.ID, partBlob(2)); err != nil {
		t.Fatalf("the opened part was not kept: %v", err)
	}
	e.s.removeBlobs(userA, m.ID)
	if _, err := e.s.readBlob(e.ctx, userA, m.ID, partBlob(2)); err == nil {
		t.Fatal("kept part survived the message")
	}
	if p, _ := mailmime.Parse(stored); len(p.Attachments) != 1 {
		t.Fatalf("stored source attachments: %+v", p.Attachments)
	}
}
