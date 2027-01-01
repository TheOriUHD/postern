package mailmime

// What senders really do and what a reader expects to see.

import (
	"encoding/base64"
	"strings"
	"testing"
)

func readMsg(t *testing.T, header, body string) *Parsed {
	t.Helper()
	return mustParse(t, []byte("Subject: x\r\nMIME-Version: 1.0\r\n"+header+"\r\n\r\n"+body))
}

func TestCharsetGuessing(t *testing.T) {
	cases := []struct{ name, charset, body, want string }{
		{"latin1 label is windows-1252", "iso-8859-1", "it\x92s 10 \x80 \x93q\x94", "it’s 10 € “q”"},
		{"one bad byte keeps utf-8", "utf-8", "Grüße aus Köln: \xc3", "Grüße aus Köln: �"},
		{"a few bad bytes keep utf-8", "", "Müller und Jürgen \xfc", "Müller und Jürgen �"},
		{"real windows-1252 labelled utf-8", "utf-8", "Gr\xfc\xdfe aus K\xf6ln", "Grüße aus Köln"},
		{"real windows-1252 without a label", "", "Gr\xfc\xdfe \x96 bis bald", "Grüße – bis bald"},
		{"utf-8 labelled ascii", "us-ascii", "Grüße ✓", "Grüße ✓"},
		{"windows-1252 labelled ascii", "us-ascii", "Gr\xfc\xdfe", "Grüße"},
	}
	for _, c := range cases {
		ct := "Content-Type: text/plain"
		if c.charset != "" {
			ct += "; charset=" + c.charset
		}
		if got := readMsg(t, ct, c.body).Text; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if got := DecodeHeader("=?iso-8859-1?Q?it=92s?="); got != "it’s" {
		t.Errorf("latin1 header word: %q", got)
	}
}

func TestFormatFlowed(t *testing.T) {
	flowed := "one wrapped \r\nparagraph.\r\n\r\n> quoted and \r\n> wrapped\r\n>> deeper\r\n -- stuffed\r\n-- \r\nSignature\r\n"
	got := readMsg(t, "Content-Type: text/plain; charset=utf-8; format=flowed", flowed).Text
	want := "one wrapped paragraph.\n\n> quoted and wrapped\n>> deeper\n-- stuffed\n-- \nSignature"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	got = readMsg(t, "Content-Type: text/plain; format=flowed; delsp=yes", "Donaudampf \r\nschiff\r\n").Text
	if got != "Donaudampfschiff" {
		t.Errorf("delsp: %q", got)
	}
}

func TestAttachmentsAReaderMustSee(t *testing.T) {
	png := base64.StdEncoding.EncodeToString([]byte("png"))
	body := "--b\r\nContent-Type: text/html\r\n\r\n<p><img src=\"cid:a%40x\"></p>\r\n" +
		"--b\r\nContent-Type: image/png\r\nContent-ID: <a@x>\r\nContent-Transfer-Encoding: base64\r\n\r\n" + png + "\r\n" +
		"--b\r\nContent-Type: image/png\r\nContent-Disposition: attachment; filename=\"scan.png\"\r\nContent-ID: <s@x>\r\nContent-Transfer-Encoding: base64\r\n\r\n" + png + "\r\n--b--\r\n"
	p := readMsg(t, "Content-Type: multipart/related; boundary=b", body)
	if len(p.Attachments) != 2 || !p.Attachments[0].Inline || p.Attachments[1].Inline {
		t.Errorf("attachments: %+v", p.Attachments)
	}
}

func TestFileNames(t *testing.T) {
	for in, want := range map[string]string{
		"invoice\u202efdp.exe":       "invoicefdp.exe",
		"a\u200bb\ufeff\u00ad.pdf":   "ab.pdf",
		"family 👨\u200d👩\u200d👧.jpg": "family 👨\u200d👩\u200d👧.jpg",
		"../../x.txt":                "x.txt",
	} {
		if got := CleanFilename(in); got != want {
			t.Errorf("CleanFilename(%q) = %q, want %q", in, got, want)
		}
	}
	for name, want := range map[string]bool{
		"invoice\u202efdp.exe": true, "invoice.pdf.exe": true, "photo.jpg .scr": true,
		"setup.exe": false, "report.v2.pdf": false, "my.app.js": false, "a\u202eb.pdf": false,
	} {
		if Disguised(name) != want {
			t.Errorf("Disguised(%q) = %v", name, !want)
		}
	}
}

func TestBase64Endings(t *testing.T) {
	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	text := "Hallo Welt, das ist der Text.\n"
	for name, c := range map[string]struct{ body, want string }{
		"list footer":            {enc(text) + "\r\n\r\n_______________________________________________\r\nMailman list footer\r\n", text},
		"footer after padding":   {enc("ab") + "\r\nScanned by a virus checker\r\n", "ab"},
		"footer after blank":     {enc(text) + "\r\n\r\nScanned by a virus checker\r\n", text},
		"padded chunks":          {enc("ab") + "\r\n" + enc("cd") + "\r\n", "abcd"},
		"blank line in the data": {enc("abc") + "\r\n\r\n" + enc("def"), "abcdef"},
	} {
		got := readMsg(t, "Content-Type: text/plain\r\nContent-Transfer-Encoding: base64", c.body).Text
		if got != strings.TrimRight(c.want, "\n") && got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestBouncesAndEncryption(t *testing.T) {
	bounce := "--b\r\nContent-Type: text/plain\r\n\r\nNot delivered.\r\n--b\r\nContent-Type: message/delivery-status\r\n\r\nStatus: 5.1.1\r\n" +
		"--b\r\nContent-Type: message/rfc822\r\n\r\nSubject: original\r\n\r\nbody\r\n--b--\r\n"
	p := readMsg(t, "Content-Type: multipart/report; report-type=delivery-status; boundary=b", bounce)
	if p.Text != "Not delivered." || len(p.Attachments) != 1 || p.Attachments[0].Filename != "original.eml" {
		t.Errorf("bounce: %q %+v", p.Text, p.Attachments)
	}
	pgp := "--b\r\nContent-Type: application/pgp-encrypted\r\n\r\nVersion: 1\r\n--b\r\nContent-Type: application/octet-stream; name=encrypted.asc\r\n\r\nx\r\n--b--\r\n"
	p = readMsg(t, "Content-Type: multipart/encrypted; boundary=b", pgp)
	if p.Encrypted != "pgp" || len(p.Attachments) != 1 || p.Attachments[0].Filename != "encrypted.asc" {
		t.Errorf("pgp: %q %+v", p.Encrypted, p.Attachments)
	}
	p = readMsg(t, "Content-Type: application/pkcs7-mime; smime-type=enveloped-data; name=smime.p7m", "x")
	if p.Encrypted != "smime" || len(p.Attachments) != 1 {
		t.Errorf("smime: %q %+v", p.Encrypted, p.Attachments)
	}
	p = readMsg(t, "Content-Type: text/plain", "-----BEGIN PGP MESSAGE-----\r\n\r\nx\r\n-----END PGP MESSAGE-----\r\n")
	if p.Encrypted != "pgp" {
		t.Errorf("inline pgp: %q", p.Encrypted)
	}
}

func TestInvitationTravelsWithAForward(t *testing.T) {
	body := "--b\r\nContent-Type: text/plain\r\n\r\nJoin us.\r\n--b\r\nContent-Type: text/calendar; method=REQUEST\r\n\r\nBEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n--b--\r\n"
	p := readMsg(t, "Content-Type: multipart/alternative; boundary=b", body)
	if len(p.Attachments) != 1 || !p.Attachments[0].Calendar || p.Attachments[0].Filename != InviteName || p.Attachments[0].Inline {
		t.Fatalf("attachments: %+v", p.Attachments)
	}
}
