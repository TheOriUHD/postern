package mimebuild

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	gomail "github.com/emersion/go-message/mail"
)

func TestEncodeFlowed(t *testing.T) {
	long := "The quick brown fox jumps over the lazy dog and keeps running far beyond the end of the line."
	cases := []struct{ name, in, want string }{
		{"short", "Hi Bob,\n\nthanks!", "Hi Bob,\n\nthanks!"},
		{"trailing spaces trimmed", "Hello   \nworld ", "Hello\nworld"},
		{"long line wrapped with soft breaks", long,
			"The quick brown fox jumps over the lazy dog and keeps running far \nbeyond the end of the line."},
		{"quotes never re-wrapped", "> " + long + "  ", "> " + long},
		{"nested quote", "> > x", "> > x"},
		{"signature separator untouched", "Text\n-- \nAlice", "Text\n-- \nAlice"},
		{"stuffing", " indented\nFrom the start\nFromage", "  indented\n From the start\nFromage"},
		{"long word stays whole", strings.Repeat("x", 100) + " tail", strings.Repeat("x", 100) + " \ntail"},
		{"wrapped piece starting with > is stuffed", strings.Repeat("a ", 35) + "> b", strings.Repeat("a ", 35) + "\n > b"},
		{"crlf", "a\r\nb", "a\nb"},
	}
	for _, c := range cases {
		if got := EncodeFlowed(c.in); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	// Every line fits, and unwrapping gives the text back (RFC 3676 §4.2, delsp=no).
	text := long + "\n" + strings.Repeat("word ", 60) + "end\n> quoted " + long
	enc := EncodeFlowed(text)
	for _, l := range strings.Split(enc, "\n") {
		if len(l) > FlowedWidth && !strings.HasPrefix(l, ">") {
			t.Errorf("line too long (%d): %q", len(l), l)
		}
	}
	if got := decodeFlowed(enc); got != text {
		t.Errorf("round trip:\n got %q\nwant %q", got, text)
	}
}

// decodeFlowed is a minimal RFC 3676 reader (delsp=no) for the round trip.
func decodeFlowed(s string) string {
	var out []string
	cur, open := "", false
	for _, l := range strings.Split(s, "\n") {
		if l != "-- " && !strings.HasPrefix(l, ">") && strings.HasPrefix(l, " ") {
			l = l[1:]
		}
		flowed := l != "-- " && strings.HasSuffix(l, " ")
		cur += l
		open = flowed
		if !open {
			out = append(out, cur)
			cur = ""
		}
	}
	if open {
		out = append(out, cur)
	}
	return strings.Join(out, "\n")
}

func TestBuildPlainTextFlowed(t *testing.T) {
	m := &Message{
		From:        Address{Email: "alice@example.com"},
		To:          []Address{{Email: "bob@example.com"}},
		Subject:     "Plain",
		Date:        time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		MessageID:   "plain@example.com",
		Text:        strings.Repeat("Grüße aus Berlin ", 8) + "\n-- \nAlice",
		HTML:        "<p>must not be sent</p>",
		PlainText:   true,
		Inline:      []Part{{Filename: "x.png", ContentType: "image/png", ContentID: "x@y", Data: []byte("png")}},
		Attachments: []Part{{Filename: "a.txt", ContentType: "text/plain", Data: []byte("file")}},
		Boundary:    fixedBoundary,
	}
	raw, err := Build(m)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("text/html")) || bytes.Contains(raw, []byte("multipart/alternative")) || bytes.Contains(raw, []byte("must not be sent")) {
		t.Fatalf("plain text message has HTML:\n%s", raw)
	}
	if !bytes.Contains(raw, []byte("Content-Type: "+FlowedContentType)) {
		t.Fatalf("missing flowed content type:\n%s", raw)
	}
	mr, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	var body string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ct := p.Header.Get("Content-Type")
		parts = append(parts, ct)
		if strings.HasPrefix(ct, "text/plain; charset=utf-8; format=flowed") {
			b, _ := io.ReadAll(p.Body)
			body = string(b)
		}
	}
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "text/plain; charset=utf-8; format=flowed") {
		t.Fatalf("parts: %v", parts)
	}
	want := EncodeFlowed(m.Text)
	if body != strings.ReplaceAll(want, "\n", "\r\n") && body != want {
		t.Fatalf("body:\n%q\nwant\n%q", body, want)
	}
	if !strings.Contains(body, "-- \r\nAlice") && !strings.Contains(body, "-- \nAlice") {
		t.Fatalf("signature separator lost: %q", body)
	}
}
