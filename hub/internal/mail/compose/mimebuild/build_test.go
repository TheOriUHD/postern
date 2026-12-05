package mimebuild

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gomail "github.com/emersion/go-message/mail"
)

var update = flag.Bool("update", false, "rewrite golden files")

// Golden compares got (CRLF) with testdata/name (stored with LF).
func Golden(t *testing.T, path string, got []byte, update bool) {
	t.Helper()
	norm := bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n"))
	if update {
		if err := os.WriteFile(path, norm, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update): %v", err)
	}
	if !bytes.Equal(norm, want) {
		t.Errorf("output differs from %s (run with -update to accept)\n--- got ---\n%s", path, norm)
	}
}

func fixedBoundary(n int) string { return fmt.Sprintf("BOUNDARY-%d", n) }

func TestBuildGoldenReplyInlineAttachmentUnicode(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake-image-bytes")
	m := &Message{
		From:       Address{Name: "Jürgen Müller", Email: "juergen@example.de"},
		To:         []Address{{Name: "Zoë Ångström", Email: "zoe@example.com"}},
		Cc:         []Address{{Name: "Team, Ops", Email: "ops@example.com"}},
		ReplyTo:    []Address{{Email: "replies@example.de"}},
		Subject:    "Re: Größenordnung — Bericht Q3 ✓",
		Date:       time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC),
		MessageID:  "01jcfixedulid@example.de",
		InReplyTo:  "orig-2@example.com",
		References: []string{"root@example.com", "orig-2@example.com"},
		UserAgent:  "Postern/test",
		HTML:       `<p>Hallo Zoë,</p><p>siehe <a href="https://example.de/bericht">Bericht</a>:</p><img src="cid:img1@mc" alt="Diagramm"><ul><li>Punkt eins</li><li>Punkt zwei</li></ul>`,
		Inline:     []Part{{Filename: "diagramm.png", ContentType: "image/png", ContentID: "img1@mc", Data: png}},
		Attachments: []Part{
			{Filename: "Prüfbericht – Größe.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4 fake")},
			{Filename: "notes.txt", ContentType: "text/plain; charset=utf-8", Data: []byte("plain notes\n")},
		},
		Boundary: fixedBoundary,
	}
	raw, err := Build(m)
	if err != nil {
		t.Fatal(err)
	}
	checkCRLF(t, raw)
	Golden(t, filepath.Join("testdata", "reply_inline_attachment_unicode.golden"), raw, *update)

	// Parse it back: structure, decoded names and no Bcc header.
	r, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subj, _ := r.Header.Subject()
	if subj != m.Subject {
		t.Errorf("subject roundtrip: %q", subj)
	}
	from, _ := r.Header.AddressList("From")
	if len(from) != 1 || from[0].Name != "Jürgen Müller" {
		t.Errorf("from roundtrip: %+v", from)
	}
	if r.Header.Get("Bcc") != "" {
		t.Error("Bcc header present")
	}
	var names []string
	var sawHTML, sawText, sawInline bool
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch h := p.Header.(type) {
		case *gomail.InlineHeader:
			ct, _, _ := h.ContentType()
			body, _ := io.ReadAll(p.Body)
			switch {
			case ct == "text/html":
				sawHTML = strings.Contains(string(body), "Hallo Zoë")
			case ct == "text/plain":
				sawText = strings.Contains(string(body), "Bericht <https://example.de/bericht>") && strings.Contains(string(body), "- Punkt eins")
			case ct == "image/png":
				sawInline = bytes.Equal(body, png) && h.Get("Content-Id") == "<img1@mc>"
			}
		case *gomail.AttachmentHeader:
			fn, _ := h.Filename()
			names = append(names, fn)
		}
	}
	if !sawHTML || !sawText || !sawInline {
		t.Errorf("parts: html=%v text=%v inline=%v", sawHTML, sawText, sawInline)
	}
	if strings.Join(names, "|") != "Prüfbericht – Größe.pdf|notes.txt" {
		t.Errorf("attachment names: %q", names)
	}
}

func TestBuildSimpleText(t *testing.T) {
	raw, err := Build(&Message{
		From: Address{Email: "a@example.com"}, To: []Address{{Email: "b@example.com"}},
		Subject: "Hi", Date: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), MessageID: "x@example.com",
		Text: "Hello\nWorld",
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.Contains(s, "Content-Type: text/plain; charset=utf-8\r\n") || strings.Contains(s, "multipart") {
		t.Errorf("unexpected structure:\n%s", s)
	}
	if !strings.Contains(s, "\r\n\r\nHello\r\nWorld") {
		t.Errorf("body:\n%q", s)
	}
}

func TestBuildCalendarAndBccOnly(t *testing.T) {
	raw, err := Build(&Message{
		From: Address{Email: "a@example.com"}, Subject: "Accepted: Sync", MessageID: "x@example.com",
		Date: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Text: "Accepted",
		Calendar: &Calendar{Method: "reply", Data: []byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n")},
		Boundary: fixedBoundary,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{"To: undisclosed-recipients:;", "multipart/alternative; boundary=BOUNDARY-0", "text/calendar; charset=utf-8; method=REPLY"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
}

func TestCapReferences(t *testing.T) {
	var ids []string
	for i := 0; i < 30; i++ {
		ids = append(ids, fmt.Sprintf("<m%d@x>", i))
	}
	ids = append(ids, "m29@x", "bad id")
	got := CapReferences(ids, 5)
	if strings.Join(got, ",") != "m0@x,m26@x,m27@x,m28@x,m29@x" {
		t.Errorf("got %v", got)
	}
}

func TestSanitizeFilename(t *testing.T) {
	if got := SanitizeFilename(`..\..\etc/pass"wd`); got != "passwd" {
		t.Errorf("got %q", got)
	}
	if got := SanitizeFilename(""); got != "attachment" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("ä", 200) + ".pdf"
	got := SanitizeFilename(long)
	if len(got) > 180 || !strings.HasSuffix(got, ".pdf") {
		t.Errorf("long name: %d %q", len(got), got[len(got)-8:])
	}
}

func checkCRLF(t *testing.T, raw []byte) {
	t.Helper()
	for i, b := range raw {
		if b == '\n' && (i == 0 || raw[i-1] != '\r') {
			t.Fatalf("bare LF at offset %d", i)
		}
	}
}
