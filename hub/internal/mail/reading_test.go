package mail

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"

	"postern/hub/internal/mail/tnef"
)

// The reading features end to end: quoted history marks, the plain-text
// view, signature checks with keys learned from earlier mail, winmail.dat,
// attached messages and the attachments zip.

func b64wrap(b []byte) string {
	s := base64.StdEncoding.EncodeToString(b)
	var out strings.Builder
	for i := 0; i < len(s); i += 76 {
		out.WriteString(s[i:min(i+76, len(s))] + "\r\n")
	}
	return out.String()
}

func openBody(t *testing.T, e *testEnv, msgID, query string) MessageBody {
	t.Helper()
	m := e.msgByHeader(userA, msgID)
	var b MessageBody
	if code := e.getJSON("/api/v1/messages/"+m.ID+"/body"+query, userA, &b); code != http.StatusOK {
		t.Fatalf("body %s: %d", msgID, code)
	}
	return b
}

func TestReadingQuoteAndPlainText(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	raw := []byte("From: Ann <ann@x.com>\r\nTo: me@example.com\r\nSubject: Re: Lunch\r\nMessage-ID: <q@x>\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/alternative; boundary=a\r\n\r\n--a\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" +
		"Yes!\r\n\r\nAm 3. März 2026 um 10:00 schrieb Bob <me@example.com>:\r\n> Lunch?\r\n" +
		"--a\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<div>Yes! <a href=\"https://evil.example/x\">paypal.com</a></div>" +
		"<div class=\"gmail_quote\"><div class=\"gmail_attr\">Am 3. März 2026 um 10:00 schrieb Bob:</div><blockquote>Lunch?</blockquote></div>\r\n--a--\r\n")
	acct.SetRaw("q@x", raw)
	acct.Deliver("INBOX", msg("q@x", "Re: Lunch", addr("Ann", "ann@x.com"), e.clock.now()))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)

	b := openBody(t, e, "q@x", "")
	if !strings.Contains(b.HTML, `data-quote=""`) || !strings.Contains(b.HTML, `data-mismatch="paypal.com"`) || !strings.Contains(b.HTML, `data-host="evil.example"`) {
		t.Errorf("html marks: %s", b.HTML)
	}
	if b.QuoteLine == nil || *b.QuoteLine != 2 {
		t.Errorf("quoteLine %v", b.QuoteLine)
	}
	if b.Signature != nil {
		t.Errorf("unsigned mail has a signature: %+v", b.Signature)
	}
	tb := openBody(t, e, "q@x", "?format=text")
	if tb.HTML != "" || !strings.HasPrefix(tb.Text, "Yes!") || tb.RemoteContent != "none" || tb.QuoteLine == nil {
		t.Errorf("text view: %+v", tb)
	}
	m := e.msgByHeader(userA, "q@x")
	if resp, _ := e.do(http.MethodGet, "/api/v1/messages/"+m.ID+"/body?format=pdf", userA, nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad format: %d", resp.StatusCode)
	}
	// The thread's newest body carries the marks too.
	var d struct {
		NewestBody *MessageBody `json:"newestBody"`
	}
	e.getJSON("/api/v1/threads/"+m.ThreadID, userA, &d)
	if d.NewestBody == nil || !strings.Contains(d.NewestBody.HTML, "data-quote") || d.NewestBody.QuoteLine == nil {
		t.Errorf("newestBody: %+v", d.NewestBody)
	}
}

func TestReadingPGPKeyLearnedFromAutocrypt(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	ann, err := openpgp.NewEntity("Ann", "", "ann@x.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	part := "Content-Type: text/plain; charset=utf-8\r\n\r\nSigned hello\r\n"
	var sig bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&sig, ann, strings.NewReader(part), nil); err != nil {
		t.Fatal(err)
	}
	signed := func(id string) []byte {
		return []byte("From: Ann <ann@x.com>\r\nTo: me@example.com\r\nSubject: Signed\r\nMessage-ID: <" + id + ">\r\nMIME-Version: 1.0\r\n" +
			"Content-Type: multipart/signed; protocol=\"application/pgp-signature\"; micalg=pgp-sha256; boundary=s\r\n\r\n--s\r\n" + part +
			"\r\n--s\r\nContent-Type: application/pgp-signature\r\n\r\n" + sig.String() + "\r\n--s--\r\n")
	}
	var pub bytes.Buffer
	ann.Serialize(&pub)
	autocrypt := []byte("From: Ann <ann@x.com>\r\nTo: me@example.com\r\nSubject: Hi\r\nMessage-ID: <ac@x>\r\n" +
		"Autocrypt: addr=ann@x.com; keydata=" + base64.StdEncoding.EncodeToString(pub.Bytes()) + "\r\n\r\nHi\r\n")
	acct.SetRaw("s1@x", signed("s1@x"))
	acct.Deliver("INBOX", msg("s1@x", "Signed", addr("Ann", "ann@x.com"), e.clock.now().Add(-time.Hour)))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)

	b := openBody(t, e, "s1@x", "")
	if b.Signature == nil || b.Signature.Kind != "pgp" || b.Signature.Status != "unknownKey" || b.Signature.KeyID == "" {
		t.Fatalf("before the key: %+v", b.Signature)
	}
	if !strings.Contains(b.Text, "Signed hello") {
		t.Errorf("text %q", b.Text)
	}
	// The signature is the badge, not a file.
	if m := e.msgByHeader(userA, "s1@x"); m.HasAttachments || m.AttachmentNames != "" {
		t.Errorf("signature counted as an attachment: %+v", m)
	}
	// Mail with an Autocrypt header teaches the key; the signed mail verifies.
	// Mail that could be forged teaches it too, but doesn't confirm whose it is.
	acct.SetRaw("ac0@x", bytes.ReplaceAll(autocrypt, []byte("<ac@x>"), []byte("<ac0@x>")))
	acct.Deliver("INBOX", msg("ac0@x", "Hi", addr("Ann", "ann@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	openBody(t, e, "ac0@x", "")
	if b = openBody(t, e, "s1@x", ""); b.Signature == nil || b.Signature.Status != "untrusted" || !strings.Contains(b.Signature.Detail, "not confirmed") {
		t.Fatalf("after a key from mail that could be forged: %+v", b.Signature)
	}
	acct.SetRaw("ac@x", autocrypt)
	acct.Deliver("INBOX", msg("ac@x", "Hi", addr("Ann", "ann@x.com"), e.clock.now(), authHeader("mx.example.com; dmarc=pass header.from=x.com")))
	e.sync(mbx.ID)
	openBody(t, e, "ac@x", "")
	b = openBody(t, e, "s1@x", "")
	if b.Signature == nil || b.Signature.Status != "valid" || b.Signature.Email != "ann@x.com" {
		t.Fatalf("after the key: %+v", b.Signature)
	}
	// Keys are per user.
	var n int
	e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_pgp_keys WHERE user_id = ?`, userB).Scan(&n)
	if n != 0 {
		t.Fatalf("user B has %d keys", n)
	}
}

func TestReadingWinmailEmbeddedAndZip(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	dat := tnef.NewBuilder().File("REPORT~1.PDF", "Report.pdf", "application/pdf", []byte("%PDF-1.4 r")).Bytes()
	inner := "From: Carl <carl@x.com>\r\nTo: Ann <ann@x.com>\r\nSubject: Original\r\nDate: Tue, 3 Mar 2026 10:00:00 +0000\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=i\r\n\r\n--i\r\nContent-Type: text/html\r\n\r\n" +
		"<p>Inner <img src=\"cid:logo@x\"> <a href=\"https://b.example\">bank.de</a></p>\r\n--i\r\n" +
		"Content-Type: image/png\r\nContent-ID: <logo@x>\r\nContent-Transfer-Encoding: base64\r\n\r\niVBORw0KGgo=\r\n--i\r\n" +
		"Content-Type: text/plain; name=notes.txt\r\nContent-Disposition: attachment; filename=notes.txt\r\n\r\nnotes\r\n--i--\r\n"
	raw := []byte("From: Ann <ann@x.com>\r\nTo: me@example.com\r\nSubject: Files\r\nMessage-ID: <f@x>\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nSee attached.\r\n" +
		"--b\r\nContent-Type: application/ms-tnef; name=winmail.dat\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64wrap(dat) +
		"--b\r\nContent-Type: message/rfc822\r\nContent-Disposition: attachment\r\n\r\n" + inner +
		"--b\r\nContent-Type: text/plain; name=notes.txt\r\nContent-Disposition: attachment; filename=notes.txt\r\n\r\nouter notes\r\n--b--\r\n")
	acct.SetRaw("f@x", raw)
	acct.Deliver("INBOX", msg("f@x", "Files", addr("Ann", "ann@x.com"), e.clock.now()))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	m := e.msgByHeader(userA, "f@x")
	openBody(t, e, "f@x", "")
	full, err := e.s.Message(e.ctx, userA, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	var eml string
	for _, a := range full.Attachments {
		names = append(names, a.Filename)
		if a.Message {
			eml = a.ID
		}
	}
	if strings.Join(names, ",") != "Report.pdf,Original.eml,notes.txt" || eml == "" {
		t.Fatalf("attachments %v (message %q)", names, eml)
	}
	resp, body := e.do(http.MethodGet, "/api/v1/attachments/"+full.Attachments[0].ID, userA, nil)
	if resp.StatusCode != 200 || string(body) != "%PDF-1.4 r" {
		t.Fatalf("tnef file: %d %q", resp.StatusCode, body)
	}

	var em EmbeddedMessage
	if code := e.getJSON("/api/v1/attachments/"+eml+"/message", userA, &em); code != http.StatusOK {
		t.Fatalf("embedded: %d", code)
	}
	if em.Subject != "Original" || em.From.Email != "carl@x.com" || len(em.To) != 1 || em.Date != "2026-03-03T10:00:00Z" {
		t.Errorf("headers: %+v", em)
	}
	if len(em.Attachments) != 2 || !strings.Contains(em.HTML, `data-mismatch="bank.de"`) || !strings.Contains(em.HTML, em.Attachments[0].ID+"?exp=") {
		t.Fatalf("embedded body: %+v", em)
	}
	notes := em.Attachments[1]
	if notes.Filename != "notes.txt" || !strings.HasPrefix(notes.ID, eml+"~") {
		t.Fatalf("nested attachment: %+v", notes)
	}
	// The signed URL works without a session; the nested id with one.
	resp, body = e.do(http.MethodGet, notes.URL, "", nil)
	if resp.StatusCode != 200 || strings.TrimSpace(string(body)) != "notes" {
		t.Fatalf("signed nested url: %d %q", resp.StatusCode, body)
	}
	if resp, _ := e.do(http.MethodGet, "/api/v1/attachments/"+notes.ID, userB, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("another user opened a nested attachment: %d", resp.StatusCode)
	}
	if resp, _ := e.do(http.MethodGet, "/api/v1/attachments/"+full.Attachments[0].ID+"/message", userA, nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a pdf opened as a message: %d", resp.StatusCode)
	}

	resp, body = e.do(http.MethodGet, "/api/v1/messages/"+m.ID+"/attachments.zip", userA, nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" || !strings.Contains(resp.Header.Get("Content-Disposition"), `filename="Files.zip"`) {
		t.Fatalf("zip: %d %v", resp.StatusCode, resp.Header)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range zr.File {
		got = append(got, f.Name)
	}
	if strings.Join(got, ",") != "Report.pdf,Original.eml,notes.txt" {
		t.Errorf("zip entries %v", got)
	}

	// A message without attachments has no zip.
	acct.Deliver("INBOX", msg("plain@x", "Plain", addr("Bo", "bo@x.com"), e.clock.now()))
	e.sync(mbx.ID)
	p := e.msgByHeader(userA, "plain@x")
	if resp, _ := e.do(http.MethodGet, "/api/v1/messages/"+p.ID+"/attachments.zip", userA, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("zip of a plain message: %d", resp.StatusCode)
	}
}

func TestUniqueZipNames(t *testing.T) {
	used := map[string]bool{}
	var got []string
	for _, n := range []string{"a.pdf", "A.pdf", "a.pdf", "../x", "b"} {
		got = append(got, uniqueName(used, zipName(n)))
	}
	if strings.Join(got, "|") != "a.pdf|A (2).pdf|a (3).pdf|.._x|b" {
		t.Errorf("names %v", got)
	}
}

// A key someone mails from their own address says nothing about another person,
// whatever addresses it names, and a forged mail can't replace a confirmed key.
func TestReadingPGPKeyOfSomeoneElse(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	eve, err := openpgp.NewEntity("Eve", "", "eve@evil.test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := eve.AddUserId("Ann", "", "ann@x.com", nil); err != nil {
		t.Fatal(err)
	}
	var pub, sig bytes.Buffer
	eve.Serialize(&pub)
	part := "Content-Type: text/plain; charset=utf-8\r\n\r\nPay here\r\n"
	if err := openpgp.ArmoredDetachSign(&sig, eve, strings.NewReader(part), nil); err != nil {
		t.Fatal(err)
	}
	now := e.clock.now()
	acct.SetRaw("key@x", []byte("From: Eve <eve@evil.test>\r\nMessage-ID: <key@x>\r\nAutocrypt: addr=eve@evil.test; keydata="+
		base64.StdEncoding.EncodeToString(pub.Bytes())+"\r\n\r\nHi\r\n"))
	acct.Deliver("INBOX", msg("key@x", "Hi", addr("Eve", "eve@evil.test"), now.Add(-time.Hour), authHeader("mx.example.com; dmarc=pass header.from=evil.test")))
	acct.SetRaw("forged@x", []byte("From: Ann <ann@x.com>\r\nMessage-ID: <forged@x>\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: multipart/signed; protocol=\"application/pgp-signature\"; boundary=s\r\n\r\n--s\r\n"+part+
		"\r\n--s\r\nContent-Type: application/pgp-signature\r\n\r\n"+sig.String()+"\r\n--s--\r\n"))
	acct.Deliver("INBOX", msg("forged@x", "Invoice", addr("Ann", "ann@x.com"), now))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	openBody(t, e, "key@x", "")
	if b := openBody(t, e, "forged@x", ""); b.Signature == nil || b.Signature.Status != "unknownKey" {
		t.Fatalf("signed with Eve's key as Ann: %+v", b.Signature)
	}
}
