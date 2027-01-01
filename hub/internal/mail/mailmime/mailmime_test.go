package mailmime

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

func crlf(s string) []byte { return []byte(strings.ReplaceAll(s, "\n", "\r\n")) }

func mustParse(t *testing.T, raw []byte) *Parsed {
	t.Helper()
	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.Attachments == nil {
		t.Fatal("Attachments must be non-nil")
	}
	return p
}

func TestPlain(t *testing.T) {
	p := mustParse(t, crlf(`From: Alice <alice@example.com>
To: bob@example.com
Subject: =?UTF-8?Q?Gr=C3=BC=C3=9Fe?=
Content-Type: text/plain; charset=utf-8

Hello Bob,
how are you?
`))
	if p.Text != "Hello Bob,\nhow are you?" {
		t.Fatalf("text = %q", p.Text)
	}
	if p.HTML != "" {
		t.Fatalf("html = %q", p.HTML)
	}
	if got := p.Headers.Get("Subject"); got != "Grüße" {
		t.Fatalf("subject = %q", got)
	}
	if len(p.Attachments) != 0 {
		t.Fatalf("attachments = %v", p.Attachments)
	}
}

func TestNoContentTypeLF(t *testing.T) {
	p := mustParse(t, []byte("Subject: hi\n\nJust text\n"))
	if p.Text != "Just text" {
		t.Fatalf("text = %q", p.Text)
	}
}

func TestAlternative(t *testing.T) {
	p := mustParse(t, crlf(`Content-Type: multipart/alternative; boundary="b1"

--b1
Content-Type: text/plain; charset=us-ascii

Plain version
--b1
Content-Type: text/html; charset=utf-8
Content-Transfer-Encoding: quoted-printable

<p>HTML <b>version</b> =E2=9C=93</p>
--b1--
`))
	if p.Text != "Plain version" {
		t.Fatalf("text = %q", p.Text)
	}
	if !strings.Contains(p.HTML, "<b>version</b> ✓") {
		t.Fatalf("html = %q", p.HTML)
	}
}

func TestMixedWithAttachment(t *testing.T) {
	pdf := []byte("%PDF-1.4 fake pdf bytes \x00\x01\x02")
	raw := crlf(`Content-Type: multipart/mixed; boundary=outer

--outer
Content-Type: multipart/alternative; boundary=inner

--inner
Content-Type: text/plain

See attached.
--inner
Content-Type: text/html

<div>See <i>attached</i>.</div>
--inner--
--outer
Content-Type: application/pdf; name="report.pdf"
Content-Disposition: attachment; filename="report.pdf"
Content-Transfer-Encoding: base64

` + base64.StdEncoding.EncodeToString(pdf) + `
--outer--
`)
	p := mustParse(t, raw)
	if p.Text != "See attached." || !strings.Contains(p.HTML, "<i>attached</i>") {
		t.Fatalf("text=%q html=%q", p.Text, p.HTML)
	}
	if len(p.Attachments) != 1 {
		t.Fatalf("attachments = %+v", p.Attachments)
	}
	a := p.Attachments[0]
	if a.Filename != "report.pdf" || a.ContentType != "application/pdf" || a.Inline || a.Size != int64(len(pdf)) {
		t.Fatalf("attachment = %+v", a)
	}
	got, data, err := OpenPart(raw, a.Index)
	if err != nil || !bytes.Equal(data, pdf) || got != a {
		t.Fatalf("OpenPart = %+v %q %v", got, data, err)
	}
	if _, _, err := OpenPart(raw, 999); err == nil {
		t.Fatal("expected error for unknown index")
	}
}

func TestRelatedCID(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfakepng")
	raw := crlf(`Content-Type: multipart/related; boundary="rel"; type="text/html"

--rel
Content-Type: text/html; charset=utf-8

<html><body><img src="cid:logo@example.com"> Hi</body></html>
--rel
Content-Type: image/png
Content-ID: <logo@example.com>
Content-Transfer-Encoding: base64

` + base64.StdEncoding.EncodeToString(png) + `
--rel
Content-Type: image/gif
Content-ID: <unused@x>
Content-Transfer-Encoding: base64

R0lGODlhAQABAAAAACw=
--rel--
`)
	p := mustParse(t, raw)
	if !strings.Contains(p.HTML, "cid:logo@example.com") {
		t.Fatalf("html = %q", p.HTML)
	}
	if len(p.Attachments) != 2 {
		t.Fatalf("attachments = %+v", p.Attachments)
	}
	a := p.Attachments[0]
	if !a.Inline || a.ContentID != "logo@example.com" || a.ContentType != "image/png" || a.Filename != "attachment-1.png" {
		t.Fatalf("inline part = %+v", a)
	}
	// Nothing shows the second picture: it is a file, not a hidden part.
	if p.Attachments[1].Inline {
		t.Fatalf("unreferenced related image must be listed: %+v", p.Attachments[1])
	}
	_, data, err := OpenPart(raw, a.Index)
	if err != nil || !bytes.Equal(data, png) {
		t.Fatalf("OpenPart: %q %v", data, err)
	}
}

func TestLegacyCharsets(t *testing.T) {
	latin1 := append([]byte("Content-Type: text/plain; charset=iso-8859-1\r\nContent-Transfer-Encoding: 8bit\r\n\r\n"), []byte("Gr\xfc\xdfe aus K\xf6ln")...)
	if p := mustParse(t, latin1); p.Text != "Grüße aus Köln" {
		t.Fatalf("latin1 text = %q", p.Text)
	}
	win := append([]byte("Content-Type: text/plain; charset=windows-1252\r\n\r\n"), []byte("\x93quoted\x94 \x80 5")...)
	if p := mustParse(t, win); p.Text != "“quoted” € 5" {
		t.Fatalf("cp1252 text = %q", p.Text)
	}
	koi := append([]byte("Content-Type: text/plain; charset=koi8-r\r\n\r\n"), []byte("\xf0\xd2\xc9\xd7\xc5\xd4")...)
	if p := mustParse(t, koi); p.Text != "Привет" {
		t.Fatalf("koi8-r text = %q", p.Text)
	}
	jp := append([]byte("Content-Type: text/plain; charset=iso-2022-jp\r\n\r\n"), []byte("\x1b$B$3$s$K$A$O\x1b(B")...)
	if p := mustParse(t, jp); p.Text != "こんにちは" {
		t.Fatalf("iso-2022-jp text = %q", p.Text)
	}
	gb := append([]byte("Content-Type: text/plain; charset=gb2312\r\n\r\n"), []byte("\xc4\xe3\xba\xc3")...)
	if p := mustParse(t, gb); p.Text != "你好" {
		t.Fatalf("gb2312 text = %q", p.Text)
	}
	// No charset declared, invalid UTF-8 → Windows-1252 fallback.
	none := append([]byte("Content-Type: text/plain\r\n\r\n"), []byte("caf\xe9")...)
	if p := mustParse(t, none); p.Text != "café" {
		t.Fatalf("fallback text = %q", p.Text)
	}
	// Unknown charset label → still readable.
	unk := []byte("Content-Type: text/plain; charset=x-made-up\r\n\r\nhello")
	if p := mustParse(t, unk); p.Text != "hello" {
		t.Fatalf("unknown charset text = %q", p.Text)
	}
	// HTML with only a <meta charset> declaration.
	meta := append([]byte("Content-Type: text/html\r\n\r\n<meta charset=\"iso-8859-1\"><p>"), []byte("na\xefve</p>")...)
	if p := mustParse(t, meta); !strings.Contains(p.HTML, "naïve") {
		t.Fatalf("meta charset html = %q", p.HTML)
	}
}

func TestEncodings(t *testing.T) {
	b64 := crlf("Content-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: base64\n\n" +
		"SGVsbG8g8J+Mjeyg\nIHdvcmxk\n")
	if p := mustParse(t, b64); p.Text != "Hello 🌍" && !strings.HasPrefix(p.Text, "Hello ") {
		t.Fatalf("base64 text = %q", p.Text)
	}
	good := crlf("Content-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: base64\n\n" +
		base64.StdEncoding.EncodeToString([]byte("Hello 🌍 world")) + "\n")
	if p := mustParse(t, good); p.Text != "Hello 🌍 world" {
		t.Fatalf("base64 text = %q", p.Text)
	}
	qp := crlf("Content-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: quoted-printable\n\n" +
		"Soft=\nbreak and =C3=A9 and broken =ZZ end\n")
	if p := mustParse(t, qp); p.Text != "Softbreak and é and broken =ZZ end" {
		t.Fatalf("qp text = %q", p.Text)
	}
	junkB64 := crlf("Content-Type: text/plain\nContent-Transfer-Encoding: base64\n\n!!!SGk=???\n")
	if p := mustParse(t, junkB64); p.Text != "Hi" {
		t.Fatalf("junk base64 text = %q", p.Text)
	}
}

func TestEncodedFilenames(t *testing.T) {
	raw := crlf(`Content-Type: multipart/mixed; boundary=XX

--XX
Content-Type: text/plain

body
--XX
Content-Type: application/octet-stream; name="=?UTF-8?B?w4RyZ2VyLnR4dA==?="
Content-Disposition: attachment

data1
--XX
Content-Type: application/pdf
Content-Disposition: attachment; filename*=UTF-8''%E2%82%AC%20rate.pdf

data2
--XX
Content-Type: application/pdf
Content-Disposition: attachment; filename*=iso-8859-1'de'M%FCller.pdf

data3
--XX
Content-Type: application/pdf
Content-Disposition: attachment;
 filename*0*=UTF-8''long%20na;
 filename*1="me.pdf"

data4
--XX
Content-Type: image/jpeg
Content-Disposition: attachment; filename=my photo.jpg

data5
--XX
Content-Type: application/zip
Content-Disposition: attachment; filename="../../etc/passwd"

data6
--XX
Content-Type: application/x-thing

data7
--XX--
`)
	p := mustParse(t, raw)
	want := []string{"Ärger.txt", "€ rate.pdf", "Müller.pdf", "long name.pdf", "my photo.jpg", "passwd", "attachment-7"}
	if len(p.Attachments) != len(want) {
		t.Fatalf("attachments = %+v", p.Attachments)
	}
	for i, w := range want {
		if p.Attachments[i].Filename != w {
			t.Errorf("attachment %d filename = %q, want %q", i, p.Attachments[i].Filename, w)
		}
	}
	if p.Text != "body" {
		t.Fatalf("text = %q", p.Text)
	}
	for _, a := range p.Attachments {
		_, data, err := OpenPart(raw, a.Index)
		if err != nil || !bytes.HasPrefix(data, []byte("data")) {
			t.Fatalf("OpenPart(%d) = %q %v", a.Index, data, err)
		}
	}
}

func TestNestedAndAppleStyle(t *testing.T) {
	raw := crlf(`Content-Type: multipart/mixed; boundary=m

--m
Content-Type: text/plain

Part one
--m
Content-Type: image/png; name=pic.png
Content-Disposition: inline; filename=pic.png
Content-Transfer-Encoding: base64

iVBORw0KGgo=
--m
Content-Type: text/plain

Part two
--m
Content-Type: multipart/mixed; boundary=deep

--deep
Content-Type: multipart/alternative; boundary=alt

--alt
Content-Type: text/plain

Deep text
--alt
Content-Type: text/html

<p>Deep html</p>
--alt--
--deep--
--m--
`)
	p := mustParse(t, raw)
	if p.Text != "Part one\n\nPart two\n\nDeep text" {
		t.Fatalf("text = %q", p.Text)
	}
	if !strings.Contains(p.HTML, "Part one") || !strings.Contains(p.HTML, "<p>Deep html</p>") {
		t.Fatalf("html = %q", p.HTML)
	}
	if len(p.Attachments) != 1 || p.Attachments[0].Filename != "pic.png" || p.Attachments[0].Inline {
		t.Fatalf("attachments = %+v", p.Attachments)
	}
}

func TestBrokenBoundary(t *testing.T) {
	// Boundary declared but never used.
	p := mustParse(t, crlf("Content-Type: multipart/mixed; boundary=nothere\n\nJust some text without parts\n"))
	if !strings.Contains(p.Text, "Just some text") {
		t.Fatalf("text = %q", p.Text)
	}
	// Missing closing boundary: keep what was parsed.
	p = mustParse(t, crlf("Content-Type: multipart/alternative; boundary=b\n\n--b\nContent-Type: text/plain\n\nfirst\n--b\nContent-Type: text/html\n\n<p>second</p>\n"))
	if p.Text != "first" || !strings.Contains(p.HTML, "second") {
		t.Fatalf("text=%q html=%q", p.Text, p.HTML)
	}
	// Multipart without boundary parameter.
	p = mustParse(t, crlf("Content-Type: multipart/mixed\n\nhello\n"))
	if p.Text != "hello" {
		t.Fatalf("text = %q", p.Text)
	}
	// Garbage, binary, no headers.
	for _, raw := range [][]byte{
		[]byte("\x00\x01\x02\xff\xfe"),
		[]byte("no header here\njust text"),
		[]byte(":::\n\n"),
		[]byte("Content-Type: multipart/mixed; boundary=\"a\"\n\n--a\n\n--a\n--a--"),
		[]byte("Content-Type: multipart/mixed; boundary=a\n\n--a\nContent-Type: multipart/mixed; boundary=a\n\n--a\n--a--\n--a--"),
	} {
		if _, err := Parse(raw); err != nil {
			t.Fatalf("Parse(%q): %v", raw, err)
		}
	}
	if _, err := Parse(nil); err == nil {
		t.Fatal("expected error for empty input")
	}
}

func TestDeepNestingDoesNotExplode(t *testing.T) {
	var b strings.Builder
	n := 200
	for i := 0; i < n; i++ {
		b.WriteString("Content-Type: multipart/mixed; boundary=b" + itoa(i) + "\r\n\r\n--b" + itoa(i) + "\r\n")
	}
	b.WriteString("Content-Type: text/plain\r\n\r\ndeep\r\n")
	if _, err := Parse([]byte(b.String())); err != nil {
		t.Fatal(err)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestCalendarAndForward(t *testing.T) {
	raw := crlf(`Content-Type: multipart/mixed; boundary=gmix

--gmix
Content-Type: multipart/alternative; boundary=galt

--galt
Content-Type: text/plain; charset=UTF-8

You have been invited
--galt
Content-Type: text/html; charset=UTF-8

<p>You have been invited</p>
--galt
Content-Type: text/calendar; charset=UTF-8; method=REQUEST
Content-Transfer-Encoding: 7bit

BEGIN:VCALENDAR
METHOD:REQUEST
BEGIN:VEVENT
UID:abc
DTSTART:20261110T100000Z
SUMMARY:Sync
END:VEVENT
END:VCALENDAR
--galt--
--gmix
Content-Type: application/ics; name="invite.ics"
Content-Disposition: attachment; filename="invite.ics"
Content-Transfer-Encoding: base64

QkVHSU46VkNBTEVOREFSDQpFTkQ6VkNBTEVOREFSDQo=
--gmix
Content-Type: message/rfc822
Content-Disposition: attachment

From: Carol <carol@example.com>
Subject: =?UTF-8?Q?Original_n=C3=B6te?=

Inner body
--gmix--
`)
	p := mustParse(t, raw)
	if !strings.Contains(p.ICS, "UID:abc") {
		t.Fatalf("ics = %q", p.ICS)
	}
	if p.Text != "You have been invited" {
		t.Fatalf("text = %q", p.Text)
	}
	if len(p.Attachments) != 2 {
		t.Fatalf("attachments = %+v", p.Attachments)
	}
	if p.Attachments[0].Filename != "invite.ics" || p.Attachments[0].ContentType != "application/ics" {
		t.Fatalf("ics attachment = %+v", p.Attachments[0])
	}
	if p.Attachments[1].Filename != "Original nöte.eml" || p.Attachments[1].ContentType != "message/rfc822" {
		t.Fatalf("rfc822 attachment = %+v", p.Attachments[1])
	}
	inv, err := ParseInvite(p.ICS, nil)
	if err != nil || inv.UID != "abc" || inv.Method != "REQUEST" {
		t.Fatalf("invite = %+v %v", inv, err)
	}
	_, data, err := OpenPart(raw, p.Attachments[1].Index)
	if err != nil || !bytes.Contains(data, []byte("Inner body")) {
		t.Fatalf("rfc822 OpenPart = %q %v", data, err)
	}
}

func TestOpenPartIndexesMatchParse(t *testing.T) {
	raw := crlf(`Content-Type: multipart/mixed; boundary=a

--a
Content-Type: multipart/related; boundary=r

--r
Content-Type: text/html

<img src="cid:one"><img src="CID:Two">
--r
Content-ID: <one>
Content-Type: image/png

ONE
--r
Content-ID: <Two>
Content-Type: image/jpeg

TWO
--r--
--a
Content-Type: text/csv; charset=iso-8859-1; name=data.csv
Content-Disposition: attachment

a;b
--a--
`)
	p := mustParse(t, raw)
	if len(p.Attachments) != 3 {
		t.Fatalf("attachments = %+v", p.Attachments)
	}
	wants := []string{"ONE", "TWO", "a;b"}
	for i, a := range p.Attachments {
		got, data, err := OpenPart(raw, a.Index)
		if err != nil || strings.TrimSpace(string(data)) != wants[i] || got.Index != a.Index {
			t.Fatalf("part %d: %+v %q %v", i, got, data, err)
		}
	}
	if !p.Attachments[0].Inline || !p.Attachments[1].Inline || p.Attachments[2].Inline {
		t.Fatalf("inline flags: %+v", p.Attachments)
	}
	// Indexes are depth-first: root=0, related=1, html=2, one=3, two=4, csv=5.
	if p.Attachments[0].Index != 3 || p.Attachments[1].Index != 4 || p.Attachments[2].Index != 5 {
		t.Fatalf("indexes: %+v", p.Attachments)
	}
}

func Test8BitHeaders(t *testing.T) {
	raw := append([]byte("Subject: Caf\xe9 caf\xc3\xa9\r\nFrom: =?iso-8859-1?q?J=F6rg?= <j@example.com>\r\n X-Folded: yes\r\n\r\nx"), []byte{}...)
	p := mustParse(t, raw)
	if s := p.Headers.Get("Subject"); s != "Café cafÃ©" {
		// invalid UTF-8 overall → Windows-1252 interpretation of the whole value
		t.Fatalf("subject = %q", s)
	}
	if f := p.Headers.Get("From"); f != "Jörg <j@example.com> X-Folded: yes" {
		t.Fatalf("from = %q", f)
	}
}

func TestHTMLToText(t *testing.T) {
	in := `<html><head><title>T</title><style>p{color:red}</style></head><body>
<h1>Hello</h1><p>First   paragraph with <a href="https://x.example">a link</a>&amp; entity.</p>
<script>alert(1)</script>
<ul><li>one</li><li>two</li></ul>
<div>line<br>break</div><table><tr><td>a</td><td>b</td></tr></table><img alt="logo" src="x.png">
<pre>  keep
   spacing</pre></body></html>`
	got := HTMLToText(in)
	for _, want := range []string{"Hello", "First paragraph with a link& entity.", "• one\n• two", "line\nbreak", "a b", "logo", "  keep\n   spacing"} {
		if !strings.Contains(got, want) {
			t.Errorf("HTMLToText missing %q in:\n%s", want, got)
		}
	}
	for _, bad := range []string{"alert", "color:red", "\n\n\n"} {
		if strings.Contains(got, bad) {
			t.Errorf("HTMLToText contains %q:\n%s", bad, got)
		}
	}
	if HTMLToText("") != "" {
		t.Fatal("empty")
	}
}

func TestSnippet(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Hi Bob,\n\nSee you   tomorrow.\n\n-- \nAlice\nCEO", "Hi Bob, See you tomorrow."},
		{"Sounds good!\n\nOn Mon, Jan 5, 2026 at 10:00 AM Alice <alice@example.com> wrote:\n> earlier\n> text", "Sounds good!"},
		{"Yes.\nOn Mon, Jan 5, 2026 at 10:00 AM Alice Smith <\nalice@example.com> wrote:\n> old", "Yes."},
		{"> quoted first\nreal reply", "real reply"},
		{"Gerne.\n\nAm 05.01.2026 um 10:00 schrieb Alice <a@b.de>:\n> alt", "Gerne."},
		{"Top\n-----Original Message-----\nFrom: x", "Top"},
		{"\u200c\u200c\u00a0Preheader\u200b text", "Preheader text"},
	}
	for _, c := range cases {
		if got := Snippet(c.in, 200); got != c.want {
			t.Errorf("Snippet(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	long := strings.Repeat("word ", 100)
	s := Snippet(long, 50)
	if len([]rune(s)) > 50 || !strings.HasPrefix(s, "word word") || strings.HasSuffix(s, " ") {
		t.Fatalf("long snippet = %q", s)
	}
	if got := Snippet(strings.Repeat("ä", 30), 10); got != strings.Repeat("ä", 10) {
		t.Fatalf("rune cut = %q", got)
	}
}

// Mail that is only attachments: every part is listed (not inline), whatever
// its disposition. An image only counts as inline when an HTML body shows it.
func TestAttachmentOnlyMail(t *testing.T) {
	const pdf = "JVBERi0xLjQKJSVFT0YK"
	const png = "iVBORw0KGgo="
	hdr := "From: a@example.test\r\nTo: b@example.test\r\nSubject: s\r\nMIME-Version: 1.0\r\n"
	cases := []struct {
		name, body string
		want       []string // filename/contentType of the listed (non-inline) parts
		inline     int
	}{
		{"pdf only", "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: application/pdf; name=a.pdf\r\nContent-Disposition: attachment; filename=a.pdf\r\nContent-Transfer-Encoding: base64\r\n\r\n" + pdf + "\r\n--b--\r\n",
			[]string{"a.pdf application/pdf"}, 0},
		{"pdf as the whole message", "Content-Type: application/pdf; name=top.pdf\r\nContent-Disposition: attachment; filename=top.pdf\r\nContent-Transfer-Encoding: base64\r\n\r\n" + pdf + "\r\n",
			[]string{"top.pdf application/pdf"}, 0},
		{"image only", "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: image/png; name=IMG_1.png\r\nContent-Disposition: inline; filename=IMG_1.png\r\nContent-Transfer-Encoding: base64\r\n\r\n" + png + "\r\n--b--\r\n",
			[]string{"IMG_1.png image/png"}, 0},
		{"unnamed inline image only", "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: image/png\r\nContent-Disposition: inline\r\nContent-Transfer-Encoding: base64\r\n\r\n" + png + "\r\n--b--\r\n",
			[]string{"attachment-1.png image/png"}, 0},
		{"unnamed image as the whole message", "Content-Type: image/png\r\nContent-Disposition: inline\r\nContent-Transfer-Encoding: base64\r\n\r\n" + png + "\r\n",
			[]string{"attachment-1.png image/png"}, 0},
		{"related image without html", "Content-Type: multipart/related; boundary=r\r\n\r\n--r\r\nContent-Type: text/plain\r\n\r\nScan attached.\r\n--r\r\nContent-Type: image/png\r\nContent-ID: <scan>\r\nContent-Transfer-Encoding: base64\r\n\r\n" + png + "\r\n--r--\r\n",
			[]string{"attachment-1.png image/png"}, 0},
		{"text and pdf", "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nSee attached.\r\n--b\r\nContent-Type: application/pdf; name=c.pdf\r\nContent-Disposition: attachment; filename=c.pdf\r\nContent-Transfer-Encoding: base64\r\n\r\n" + pdf + "\r\n--b--\r\n",
			[]string{"c.pdf application/pdf"}, 0},
		{"forwarded message", "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: message/rfc822\r\nContent-Disposition: attachment\r\n\r\nFrom: x@example.test\r\nSubject: Inner\r\n\r\nInner body\r\n--b--\r\n",
			[]string{"Inner.eml message/rfc822"}, 0},
		{"inline pdf without content-id", "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: application/pdf; name=e.pdf\r\nContent-Disposition: inline; filename=e.pdf\r\nContent-Transfer-Encoding: base64\r\n\r\n" + pdf + "\r\n--b--\r\n",
			[]string{"e.pdf application/pdf"}, 0},
		// Still inline: an unnamed inline image next to an HTML body.
		{"html with unnamed inline image", "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/html\r\n\r\n<p>Hi</p>\r\n--b\r\nContent-Type: image/png\r\nContent-Disposition: inline\r\nContent-Transfer-Encoding: base64\r\n\r\n" + png + "\r\n--b--\r\n",
			nil, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := mustParse(t, []byte(hdr+c.body))
			var got []string
			inline := 0
			for _, a := range p.Attachments {
				if a.Inline {
					inline++
					continue
				}
				got = append(got, a.Filename+" "+a.ContentType)
			}
			if strings.Join(got, ",") != strings.Join(c.want, ",") || inline != c.inline {
				t.Fatalf("listed %q, %d inline; want %q, %d inline (%+v)", got, inline, c.want, c.inline, p.Attachments)
			}
		})
	}
}
