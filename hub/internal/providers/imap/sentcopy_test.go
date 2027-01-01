package imap

import (
	"context"
	"net"
	"strings"
	"testing"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/devmail"
)

const sentRaw = "From: alice@example.test\r\nTo: bob@example.test\r\nSubject: s\r\nMessage-ID: <once@x>\r\n\r\nhello\r\n"

func TestSend_SentCopyNamesBcc(t *testing.T) {
	e := newEnv(t, envOpts{})
	a := e.adapter()
	res, err := a.Send(context.Background(), provider.OutgoingMessage{Raw: []byte(sentRaw),
		Recipients: []string{"bob@example.test", "hidden@example.test"}, SentFolderRemoteID: "Sent", From: provider.Address{Email: "alice@example.test"}})
	if err != nil || res.Ref == nil {
		t.Fatal(res, err)
	}
	raw, err := a.FetchRaw(context.Background(), *res.Ref)
	if err != nil || !strings.Contains(string(raw), "Bcc: <hidden@example.test>") {
		t.Errorf("Sent copy (%v):\n%s", err, raw)
	}
}

func TestSend_ReportsAMissingSentCopy(t *testing.T) {
	e := newEnv(t, envOpts{})
	res, err := e.adapter().Send(context.Background(), provider.OutgoingMessage{Raw: []byte(sentRaw),
		Recipients: []string{"bob@example.test"}, SentFolderRemoteID: "No such folder", From: provider.Address{Email: "alice@example.test"}})
	if err != nil || res.CopyErr == nil {
		t.Errorf("result %+v, err %v", res, err)
	}
}

func TestSend_UmlautDomainNeedsNothingFromTheServer(t *testing.T) {
	e := newEnv(t, envOpts{})
	srv := devmail.NewSMTPServer(e.st, devmail.SMTPOptions{})
	srv.EnableSMTPUTF8 = false
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	h, p := hostPort(t, ln.Addr().String())
	a := e.adapter(func(c *provider.Config) {
		c.SMTP = &provider.ServerConfig{Host: h, Port: p, Security: provider.SecurityNone}
	})
	if _, err = a.Send(context.Background(), provider.OutgoingMessage{Raw: []byte(sentRaw),
		Recipients: []string{"info@müller.example"}, From: provider.Address{Email: "alice@example.test"}}); err != nil {
		t.Error(err)
	}
}
