package imap

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/provider"
)

func b64Lines(data []byte) string {
	enc := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return b.String()
}

func filler(n int, seed byte) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(i*7) + seed
	}
	return out
}

// bigMessage: text and HTML alternatives, an inline image referenced by cid,
// a PDF and a small text attachment.
func bigMessage(subject string) []byte {
	return []byte("From: Ann <ann@example.org>\r\nTo: Alice <alice@example.test>\r\nSubject: " + subject + "\r\n" +
		"Date: " + time.Now().Format(time.RFC1123Z) + "\r\nMessage-ID: <" + subject + "@example.org>\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"outer\"\r\n\r\nThis is a multi-part message.\r\n" +
		"--outer\r\nContent-Type: multipart/related; boundary=\"rel\"\r\n\r\n" +
		"--rel\r\nContent-Type: multipart/alternative; boundary=\"alt\"\r\n\r\n" +
		"--alt\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nHello =C3=A9 plain text\r\n" +
		"--alt\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Hello <b>HTML</b></p><img src=\"cid:logo@x\">\r\n" +
		"--alt--\r\n" +
		"--rel\r\nContent-Type: image/png\r\nContent-ID: <logo@x>\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64Lines(filler(90<<10, 1)) +
		"--rel--\r\n" +
		"--outer\r\nContent-Type: application/pdf; name=\"spec.pdf\"\r\nContent-Disposition: attachment; filename=\"spec.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64Lines(filler(400<<10, 2)) +
		"--outer\r\nContent-Type: text/plain; name=\"notes.txt\"\r\nContent-Disposition: attachment; filename=\"notes.txt\"\r\n\r\nsmall notes\r\n" +
		"--outer--\r\n")
}

func TestFetchTextLeavesOutLargeParts(t *testing.T) {
	e := newEnv(t, envOpts{})
	full := bigMessage("partial")
	e.mbox("INBOX").Append(full, nil, e.clock.Now())
	e.add("INBOX", "small", e.clock.Now())
	signed := strings.Replace(string(bigMessage("signed")), "multipart/mixed; boundary=\"outer\"", "multipart/signed; protocol=\"application/pkcs7-signature\"; boundary=\"outer\"", 1)
	e.mbox("INBOX").Append([]byte(signed), nil, e.clock.Now())
	a := e.adapter()
	refs := refsIn(t, a, "INBOX")
	ctx := context.Background()
	var big, small, sig provider.MessageRef
	for _, r := range refs {
		raw, _ := a.FetchRaw(ctx, r)
		switch {
		case bytes.Contains(raw, []byte("Subject: partial")):
			big = r
		case bytes.Contains(raw, []byte("Subject: small")):
			small = r
		case bytes.Contains(raw, []byte("Subject: signed")):
			sig = r
		}
	}
	stored, err := a.FetchRaw(ctx, big)
	if err != nil {
		t.Fatal(err)
	}

	raw, omitted, err := a.FetchText(ctx, big)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 16<<10 || len(omitted) != 2 {
		t.Fatalf("partial fetch: %d bytes (message %d), %d parts left out: %+v", len(raw), len(stored), len(omitted), omitted)
	}
	want, _ := mailmime.Parse(stored)
	got, err := mailmime.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != want.Text || got.HTML != want.HTML || got.Headers.Get("Subject") != "partial" {
		t.Fatalf("bodies differ:\ntext %q / %q\nhtml %q / %q", got.Text, want.Text, got.HTML, want.HTML)
	}
	if len(got.Attachments) != len(want.Attachments) {
		t.Fatalf("attachments %d, want %d", len(got.Attachments), len(want.Attachments))
	}
	for i, w := range want.Attachments {
		g := got.Attachments[i]
		if g.Index != w.Index || g.Filename != w.Filename || g.ContentType != w.ContentType || g.Inline != w.Inline || g.ContentID != w.ContentID {
			t.Fatalf("attachment %d: %+v, want %+v", i, g, w)
		}
	}
	for _, o := range omitted {
		_, wantData, err := mailmime.OpenPart(stored, o.Index)
		if err != nil {
			t.Fatalf("part %d of the original: %v", o.Index, err)
		}
		data, err := a.FetchPart(ctx, big, o.Section)
		if err != nil {
			t.Fatalf("FetchPart %s: %v", o.Section, err)
		}
		if !bytes.Equal(data, wantData) {
			t.Fatalf("part %s: %d bytes, want %d", o.Section, len(data), len(wantData))
		}
		if d := o.Size - int64(len(wantData)); d < -int64(len(wantData))/20 || d > int64(len(wantData))/20 {
			t.Errorf("part %s size estimate %d, real %d", o.Section, o.Size, len(wantData))
		}
	}
	// The small text attachment came along (below the limit).
	for _, w := range want.Attachments {
		if w.Filename == "notes.txt" {
			for _, o := range omitted {
				if o.Index == w.Index {
					t.Fatal("a small part was left out")
				}
			}
		}
	}

	// Fetched whole: a small message and a signed one.
	for name, r := range map[string]provider.MessageRef{"small": small, "signed": sig} {
		raw, omitted, err := a.FetchText(ctx, r)
		whole, _ := a.FetchRaw(ctx, r)
		if err != nil || len(omitted) != 0 || !bytes.Equal(raw, whole) {
			t.Fatalf("%s: %d bytes, %d omitted, %v", name, len(raw), len(omitted), err)
		}
	}
	// A stale identity is permanent, as for FetchRaw.
	stale := big
	stale.RemoteID = "1:1"
	if _, _, err := a.FetchText(ctx, stale); !provider.IsPermanent(err) {
		t.Errorf("stale: %v", err)
	}
	if _, err := a.FetchPart(ctx, big, "9"); err == nil {
		t.Error("a part that does not exist")
	}
}
