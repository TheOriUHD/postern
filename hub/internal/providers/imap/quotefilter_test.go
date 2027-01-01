package imap

import (
	"context"
	"io"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

type readConn struct {
	net.Conn
	r io.Reader
}

func (c readConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func filtered(t *testing.T, in string) string {
	t.Helper()
	whole, err := io.ReadAll(newQuoteFilter(readConn{r: strings.NewReader(in)}))
	if err != nil {
		t.Fatal(err)
	}
	bytewise, err := io.ReadAll(iotest.OneByteReader(newQuoteFilter(readConn{r: iotest.OneByteReader(strings.NewReader(in))})))
	if err != nil {
		t.Fatal(err)
	}
	if string(whole) != string(bytewise) {
		t.Fatalf("depends on how the bytes arrive:\n%q\n%q", whole, bytewise)
	}
	return string(whole)
}

func TestQuoteFilterLeavesValidDataAlone(t *testing.T) {
	for _, in := range []string{
		"* OK [CAPABILITY IMAP4rev1] \"odd\"text\r\na1 OK \"x\"y\r\n",
		"* LIST (\\HasNoChildren) \"/\" INBOX\r\n* LIST () \"/\" \"Sent \\\"x\\\" Mail\"\r\n",
		`* 1 FETCH (UID 1 INTERNALDATE "17-Jul-2026 02:44:25 -0700" FLAGS (\Seen) ENVELOPE ("Wed" "Re: \"hi\" (a) \\" (("A \"B\" C" NIL "a" "b.c")) NIL NIL (("" NIL "x" "y")("N" NIL "x" "y")) NIL NIL NIL "<m@x>") RFC822.SIZE 12)` + "\r\n",
		`* 2 FETCH (BODYSTRUCTURE (("TEXT" "PLAIN" ("CHARSET" "utf-8") NIL NIL "7BIT" 10 2 NIL NIL NIL) "MIXED" ("BOUNDARY" "x") NIL NIL))` + "\r\n",
		"* 3 FETCH (BODY[HEADER.FIELDS (\"Subject\")] {20}\r\nA: \"x\"y)))((\"z\"\r\n\r\n ENVELOPE ({3}\r\na\"b NIL))\r\n* 4 FETCH (UID 4)\r\n",
	} {
		if out := filtered(t, in); out != in {
			t.Errorf("changed\n in %q\nout %q", in, out)
		}
	}
}

func TestQuoteFilterRepairs(t *testing.T) {
	cases := map[string]string{
		`* 1 FETCH (ENVELOPE (NIL NIL NIL NIL NIL ((""Doe, Jane"" NIL "jane" "x.org")) NIL))`: `((\"Doe, Jane\"" NIL`,
		`* 1 FETCH (ENVELOPE (NIL "a "b" c" ((""N"" NIL "n" "x.org"))))`:                      `"a \"b\" c" ((`,
	}
	for in, want := range cases {
		want = strings.Replace(want, `((\"Doe, Jane\""`, `(("\"Doe, Jane\""`, 1)
		if out := filtered(t, in+"\r\n"); !strings.Contains(out, want) {
			t.Errorf("%q\nwant %q in %q", in, want, out)
		}
	}
}

// rewriteServer passes everything on to the test server, but answers FETCH
// ENVELOPE the way iCloud does for names with quotes of their own.
func (e *env) breakEnvelopes(t *testing.T, from, to string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	target := e.imapAddr
	e.imapAddr = ln.Addr().String()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				up, err := net.Dial("tcp", target)
				if err != nil {
					return
				}
				defer up.Close()
				go func() { _, _ = io.Copy(up, c); _ = up.Close() }()
				buf := make([]byte, 256<<10)
				for {
					n, err := up.Read(buf)
					if n > 0 {
						if _, werr := c.Write([]byte(strings.ReplaceAll(string(buf[:n]), from, to))); werr != nil {
							return
						}
					}
					if err != nil {
						return
					}
				}
			}()
		}
	}()
}

func fetchAll(t *testing.T, a *Adapter, n int) ([]string, error) {
	t.Helper()
	var names []string
	err := a.do(context.Background(), func(c *imapclient.Client) error {
		sel, err := a.selectFolder(c, "INBOX", true)
		if err != nil {
			return err
		}
		uids := make([]goimap.UID, n)
		for i := range uids {
			uids[i] = goimap.UID(i + 1)
		}
		msgs, _, err := a.fetchMessages(context.Background(), c, "INBOX", sel.UIDValidity, uids, false)
		for _, m := range msgs {
			names = append(names, m.From.Name+"|"+m.From.Email+"|"+m.Subject)
		}
		return err
	})
	return names, err
}

func TestSyncSurvivesUnescapedQuotes(t *testing.T) {
	e := newEnv(t, envOpts{bare: true})
	e.mbox("INBOX").Append([]byte("From: Jane <jane@x.org>\r\nTo: a@example.test\r\nSubject: One\r\n\r\nx\r\n"), nil, time.Now().Add(-240*time.Hour))
	e.add("INBOX", "Two", time.Now().Add(-240*time.Hour))
	e.breakEnvelopes(t, `"Jane"`, `""Doe, Jane""`)
	a := e.adapter()
	got, err := fetchAll(t, a, 2)
	if err != nil || len(got) != 2 || got[1] != `"Doe, Jane"|jane@x.org|One` {
		t.Fatalf("%v %q", err, got)
	}
	if a.plain.Load() {
		t.Error("fell back to plain headers")
	}
}

// A summary that can't be read at all costs one attempt, not the mailbox.
func TestSyncFallsBackToHeaders(t *testing.T) {
	e := newEnv(t, envOpts{bare: true})
	e.mbox("INBOX").Append([]byte("From: =?utf-8?Q?J=C3=A4ne?= <jane@x.org>\r\nTo: a@example.test\r\nSubject: =?utf-8?Q?Gr=C3=BC=C3=9Fe?=\r\nMessage-ID: <1@x>\r\n\r\nx\r\n"), nil, time.Now().Add(-240*time.Hour))
	e.breakEnvelopes(t, `ENVELOPE (`, `ENVELOPE (%%% `)
	a := e.adapter()
	if _, err := fetchAll(t, a, 1); err == nil {
		t.Fatal("the broken response was accepted")
	}
	got, err := fetchAll(t, a, 1)
	if err != nil || len(got) != 1 || got[0] != "Jäne|jane@x.org|Grüße" {
		t.Fatalf("%v %q", err, got)
	}
}

func TestHeaderAddresses(t *testing.T) {
	h := textproto.MIMEHeader{"To": {`"Doe, Jane" <jane@x.org>, bob@y.org`}, "Cc": {`""Doe, Jane"" <jane@x.org>, Bob <bob@y.org>`}}
	if l := headerAddresses(h, "To"); len(l) != 2 || l[0].Name != "Doe, Jane" || l[1].Email != "bob@y.org" {
		t.Errorf("%+v", l)
	}
	if l := headerAddresses(h, "Cc"); len(l) != 2 || l[0].Name != "Doe, Jane" || l[0].Email != "jane@x.org" || l[1].Name != "Bob" {
		t.Errorf("%+v", l)
	}
}
