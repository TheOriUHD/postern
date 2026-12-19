package imap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"strings"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-smtp"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/devmail"
)

func TestUIDSetOperations(t *testing.T) {
	var s uidSet
	ref := map[uint32]bool{}
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 5000; i++ {
		u := uint32(r.IntN(400) + 1)
		if r.IntN(3) == 0 {
			s.Remove(u)
			delete(ref, u)
		} else {
			s.Add(u)
			ref[u] = true
		}
	}
	if s.Len() != len(ref) {
		t.Fatalf("len %d != %d", s.Len(), len(ref))
	}
	for u := uint32(0); u <= 401; u++ {
		if s.Contains(u) != ref[u] {
			t.Fatalf("contains(%d) mismatch", u)
		}
	}
	for i := 1; i < len(s); i++ {
		if s[i].lo <= s[i-1].hi+1 {
			t.Fatalf("ranges not normalized: %v", s)
		}
	}
	b, _ := json.Marshal(s)
	var back uidSet
	if err := json.Unmarshal(b, &back); err != nil || back.String() != s.String() {
		t.Fatalf("round trip: %v %q vs %q", err, back.String(), s.String())
	}
	dense := uidSet{}
	for u := uint32(1); u <= 100000; u++ {
		dense.Add(u)
	}
	if dense.String() != "1:100000" {
		t.Errorf("dense set = %q", dense.String())
	}
	if got := dense.NthFromTop(500); got != 99501 {
		t.Errorf("NthFromTop = %d", got)
	}
}

func TestDigestsRoundTrip(t *testing.T) {
	d := digests{}
	for u := uint32(1); u < 5000; u += 3 {
		d.add(u, `\seen`)
	}
	d.markDirty(70)
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var back digests
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if len(back) != len(d) {
		t.Fatalf("len %d vs %d", len(back), len(d))
	}
	for k, v := range d {
		if back[k] != v {
			t.Fatalf("bucket %d: %x vs %x", k, back[k], v)
		}
	}
	if back[1] != dirtyDigest {
		t.Error("dirty marker lost")
	}
	if len(b) > 800 {
		t.Errorf("digests too large: %d bytes for %d buckets", len(b), len(d))
	}
}

func TestStateSizeStaysCompact(t *testing.T) {
	st, _ := parseState(nil)
	fs := &folderState{UIDValidity: 1, UIDNext: 50001, Low: 1, Digest: digests{}}
	for u := uint32(1); u <= 50000; u++ {
		if u%997 == 0 {
			continue // a few expunged holes
		}
		fs.Known.Add(u)
		fs.Digest.add(u, "")
	}
	st.Folders["INBOX"] = fs
	n := len(st.marshal())
	if n > 8000 {
		t.Errorf("state for a 50k-message folder is %d bytes", n)
	}
	t.Logf("state for a 50k-message folder with 50 holes: %d bytes", n)
}

func TestDecodePreview(t *testing.T) {
	cases := []struct {
		p    previewPart
		raw  string
		want string
	}{
		{previewPart{encoding: "quoted-printable", charset: "iso-8859-1"}, "Gr=FC=DFe aus K=F6ln, sch=F6nen Tag=\r\n noch!", "Grüße aus Köln, schönen Tag noch!"},
		{previewPart{encoding: "base64"}, "SGVsbG8gd29ybGQsIHRoaXMgaXMgYmFzZTY0IQ==", "Hello world, this is base64!"},
		{previewPart{encoding: "base64"}, "SGVsbG8gd29ybGQsIHRoaXMgaXMgYmFzZT", "Hello world, this is bas"}, // truncated
		{previewPart{html: true}, "<html><head><style>p{color:red}</style></head><body><p>Hi &amp; welcome</p><img src=x></body>", "Hi & welcome"},
		{previewPart{}, "> quoted line\nreal text", "real text"},
		{previewPart{encoding: "quoted-printable"}, "caf=C3=A9 trunc=C", "café trunc"},
	}
	for _, c := range cases {
		c := c
		if got := decodePreview(&c.p, []byte(c.raw)); got != c.want {
			t.Errorf("decodePreview(%q) = %q, want %q", c.raw, got, c.want)
		}
	}
	long := strings.Repeat("word ", 100)
	if got := decodePreview(&previewPart{}, []byte(long)); len([]rune(got)) > snippetRunes+1 || !strings.HasSuffix(got, "…") {
		t.Errorf("snippet not truncated: %d", len([]rune(got)))
	}
}

func TestMsgIDs(t *testing.T) {
	got := msgIDs("<a@x> <b@y>\r\n\t<c@z>")
	if strings.Join(got, ",") != "a@x,b@y,c@z" {
		t.Errorf("msgIDs = %v", got)
	}
	if got := msgIDs("bare@id.example"); len(got) != 1 || got[0] != "bare@id.example" {
		t.Errorf("bare = %v", got)
	}
}

func TestLoginConnectionLimit(t *testing.T) {
	for _, code := range []goimap.ResponseCode{goimap.ResponseCodeAlert, ""} {
		err := mapAuthError(&goimap.Error{Type: goimap.StatusResponseTypeNo, Code: code,
			Text: "Too many simultaneous connections. (Failure)"})
		if err == nil || provider.IsAuthError(err) || provider.IsPermanent(err) {
			t.Errorf("connection limit [%s] should be retryable, got %v", code, err)
		}
		if _, rejected := doorbellRejection(err); rejected {
			t.Errorf("connection limit [%s] stopped the IMAP watch", code)
		}
	}
	err := mapAuthError(&goimap.Error{Type: goimap.StatusResponseTypeNo, Code: goimap.ResponseCodeAlert,
		Text: "Application-specific password required"})
	if !provider.IsAuthError(err) {
		t.Errorf("expected a sign-in error, got %v", err)
	}
}

func TestMapErrors(t *testing.T) {
	no := func(code goimap.ResponseCode) error {
		return &goimap.Error{Type: goimap.StatusResponseTypeNo, Code: code, Text: "x"}
	}
	if !provider.IsAuthError(mapAuthError(no(goimap.ResponseCodeAuthenticationFailed))) {
		t.Error("AUTHENTICATIONFAILED")
	}
	if provider.IsAuthError(mapAuthError(no(goimap.ResponseCodeUnavailable))) {
		t.Error("UNAVAILABLE must be retryable")
	}
	if !provider.IsPermanent(mapError(no(goimap.ResponseCodeNonExistent))) {
		t.Error("NONEXISTENT")
	}
	if err := mapError(no(goimap.ResponseCodeInUse)); provider.IsPermanent(err) || provider.IsAuthError(err) {
		t.Error("INUSE must be retryable")
	}
	if !isConnError(&net.OpError{Op: "read", Err: fmt.Errorf("reset")}) {
		t.Error("net errors are connection errors")
	}
}

// TestClassifyGmail checks Gmail folder handling without a Gmail server.
func TestClassifyGmail(t *testing.T) {
	a := &Adapter{gmail: true, delim: '/'}
	l := func(name string, attrs ...goimap.MailboxAttr) *goimap.ListData {
		return &goimap.ListData{Mailbox: name, Delim: '/', Attrs: attrs}
	}
	infos := a.classify([]*goimap.ListData{
		l("INBOX", goimap.MailboxAttrHasNoChildren),
		l("[Gmail]", goimap.MailboxAttrNoSelect, goimap.MailboxAttrHasChildren),
		l("[Gmail]/All Mail", goimap.MailboxAttrAll),
		l("[Gmail]/Drafts", goimap.MailboxAttrDrafts),
		l("[Gmail]/Important", goimap.MailboxAttrImportant),
		l("[Gmail]/Sent Mail", goimap.MailboxAttrSent),
		l("[Gmail]/Spam", goimap.MailboxAttrJunk),
		l("[Gmail]/Starred", goimap.MailboxAttrFlagged),
		l("[Gmail]/Trash", goimap.MailboxAttrTrash),
		l("Work"),
		l("Work/Acme"),
	})
	rep := reported(infos)
	byID := map[string]provider.Folder{}
	for _, f := range rep {
		byID[f.RemoteID] = f
	}
	for _, hidden := range []string{"[Gmail]", "[Gmail]/All Mail", "[Gmail]/Important", "[Gmail]/Starred"} {
		if _, ok := byID[hidden]; ok {
			t.Errorf("%s must not be reported/synced", hidden)
		}
	}
	if f := byID["[Gmail]/Sent Mail"]; f.Role != provider.RoleSent || f.Path != "Sent Mail" || f.ParentRemoteID != "" {
		t.Errorf("sent = %+v", f)
	}
	if f := byID["Work/Acme"]; f.ParentRemoteID != "Work" || f.Path != "Work/Acme" || f.Name != "Acme" {
		t.Errorf("label hierarchy = %+v", f)
	}
	if all := a.folderByRole(provider.RoleAll); all == nil || all.RemoteID != "[Gmail]/All Mail" {
		t.Errorf("archive target = %+v", all)
	}
	if rep[0].RemoteID != "INBOX" {
		t.Errorf("inbox must sort first: %v", rep[0])
	}
	cfg := provider.Config{IMAP: &provider.ServerConfig{Host: "imap.gmail.com"}}
	ad, _ := New(cfg)
	if c := ad.Caps(); !c.ServerSavesSent || !c.Threads || c.Labels {
		t.Errorf("gmail caps = %+v", c)
	}
}

// fakeGmailSide answers the X-GM-THRID side channel.
func fakeGmailSide(t *testing.T, uv uint32) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				fmt.Fprint(c, "* OK Gimap ready\r\n")
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					tag, cmd, _ := strings.Cut(strings.TrimSpace(line), " ")
					switch {
					case strings.HasPrefix(cmd, "AUTHENTICATE PLAIN "):
						fmt.Fprintf(c, "%s OK alice authenticated (Success)\r\n", tag)
					case strings.HasPrefix(cmd, "EXAMINE "):
						if !strings.Contains(cmd, `"[Gmail]/Sent Mail"`) && !strings.Contains(cmd, "INBOX") && !strings.Contains(cmd, "&APw-") {
							fmt.Fprintf(c, "%s NO unknown mailbox\r\n", tag)
							continue
						}
						fmt.Fprintf(c, "* FLAGS (\\Answered \\Flagged \\Draft \\Deleted \\Seen)\r\n* OK [UIDVALIDITY %d] UIDs valid.\r\n* 3 EXISTS\r\n%s OK [READ-ONLY] Examined\r\n", uv, tag)
					case strings.HasPrefix(cmd, "UID FETCH "):
						fmt.Fprintf(c, "* 1 FETCH (X-GM-THRID 1278455344230334865 UID 11)\r\n* 2 FETCH (UID 12 X-GM-THRID 1278455344230334865)\r\n* 3 FETCH (X-GM-THRID 1300000000000000001 UID 13)\r\n%s OK Success\r\n", tag)
					case strings.HasPrefix(cmd, "LOGOUT"):
						fmt.Fprintf(c, "* BYE\r\n%s OK\r\n", tag)
						return
					default:
						fmt.Fprintf(c, "%s BAD unknown\r\n", tag)
					}
				}
			}(c)
		}
	}()
	return ln.Addr().String()
}

func TestGmailThreadIDSideChannel(t *testing.T) {
	addr := fakeGmailSide(t, 77)
	h, p := hostPort(t, addr)
	a := &Adapter{cfg: provider.Config{IMAP: &provider.ServerConfig{Host: h, Port: p, Security: provider.SecurityNone}, Creds: provider.Credentials{Password: "app-pass"}}, user: "alice@gmail.com", gmail: true}
	ids, err := a.gmailThreadIDs(context.Background(), "INBOX", 77, []goimap.UID{11, 12, 13})
	if err != nil {
		t.Fatal(err)
	}
	if ids[11] != "1278455344230334865" || ids[12] != ids[11] || ids[13] != "1300000000000000001" {
		t.Fatalf("thread ids = %v", ids)
	}
	// UIDVALIDITY mismatch is refused rather than mis-attributed.
	if _, err := a.gmailThreadIDs(context.Background(), "INBOX", 78, []goimap.UID{11}); err == nil {
		t.Fatal("expected UIDVALIDITY mismatch error")
	}
	// Reconnects after an error, non-ASCII names are UTF-7 encoded.
	if _, err := a.gmailThreadIDs(context.Background(), "Entwürfe", 77, []goimap.UID{11}); err != nil {
		t.Fatal(err)
	}
	a.gm.close()
}

// TestSeededAccountEndToEnd syncs a seeded devmail account completely.
func TestSeededAccountEndToEnd(t *testing.T) {
	srv, err := devmail.Start(devmail.Options{IMAPAddr: "127.0.0.1:0", SMTPAddr: "127.0.0.1:0", HTTPAddr: "-", Seed: true})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	ih, ip := hostPort(t, srv.IMAPAddr)
	ad, _ := New(provider.Config{Kind: provider.KindIMAP, Email: "you@side.test",
		IMAP:  &provider.ServerConfig{Host: ih, Port: ip, Security: provider.SecurityNone},
		Creds: provider.Credentials{Password: devmail.DefaultPassword}})
	a := ad.(*Adapter)
	defer a.Close()
	sink := &recSink{}
	syncAll(t, a, nil, sink, provider.SyncOptions{BatchSize: 40})
	msgs := upserts(sink.take())
	if len(msgs) != 150 {
		t.Fatalf("synced %d messages, want 150", len(msgs))
	}
	var jp, latin, rtl, inline, attach, html, unsub bool
	for _, m := range msgs {
		switch {
		case m.Subject == "見積もりのご依頼":
			jp = m.From != nil && m.From.Name == "田中 太郎"
		case strings.Contains(m.Subject, "Überarbeitung"):
			latin = strings.Contains(m.Snippet, "Gespräch") && m.From != nil && m.From.Name == "Jürgen Müller"
		case strings.HasPrefix(m.Subject, "طلب"):
			rtl = true
		case strings.Contains(m.Subject, "Logo concepts") && m.Ref.FolderRemoteID == "INBOX":
			inline = !m.HasAttachments // inline cid image is not an attachment
		}
		if m.HasAttachments {
			attach = true
		}
		if m.Snippet != "" && strings.Contains(m.Snippet, "Lorem ipsum") {
			html = true
		}
		if m.Headers.Get("List-Unsubscribe-Post") == "List-Unsubscribe=One-Click" {
			unsub = true
		}
	}
	if !jp || !latin || !rtl || !inline || !html || !unsub {
		t.Errorf("seed corpus checks: jp=%v latin=%v rtl=%v inline=%v htmlSnippet=%v unsub=%v", jp, latin, rtl, inline, html, unsub)
	}
	_ = attach
	start := time.Now()
	sink2 := &recSink{}
	ad2, _ := New(provider.Config{Kind: provider.KindIMAP, Email: "you@work.test",
		IMAP:  &provider.ServerConfig{Host: ih, Port: ip, Security: provider.SecurityNone},
		Creds: provider.Credentials{Password: devmail.DefaultPassword}})
	defer ad2.Close()
	syncAll(t, ad2.(*Adapter), nil, sink2, provider.SyncOptions{})
	var invite, attachments bool
	for _, m := range upserts(sink2.take()) {
		if strings.HasPrefix(m.Subject, "Invitation: Atlas weekly sync") {
			invite = m.HasAttachments
		}
		if strings.Contains(m.Subject, "Invoice #2026-117") && m.HasAttachments {
			attachments = true
		}
	}
	if !invite || !attachments {
		t.Errorf("work account: invite=%v attachments=%v", invite, attachments)
	}
	t.Logf("full sync of a seeded account took %s", time.Since(start))
}

// SY-06: a failure after the final "." without an SMTP answer is ambiguous
// and is not retried; a server answer keeps its usual meaning.
func TestDataCloseErrorIsAmbiguous(t *testing.T) {
	err := dataCloseError(&net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")})
	if !provider.IsPermanent(err) || !errors.Is(err, errMaybeDelivered) {
		t.Fatalf("network error after DATA: %v", err)
	}
	err = dataCloseError(&smtp.SMTPError{Code: 451, Message: "try later"})
	if provider.IsPermanent(err) || errors.Is(err, errMaybeDelivered) {
		t.Fatalf("451 after DATA: %v", err)
	}
	err = dataCloseError(&smtp.SMTPError{Code: 554, Message: "rejected"})
	if !provider.IsPermanent(err) || errors.Is(err, errMaybeDelivered) {
		t.Fatalf("554 after DATA: %v", err)
	}
}
