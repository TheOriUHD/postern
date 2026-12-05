package mail

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// What a failing mailbox shows (M-037): a full plain sentence, never the Go
// error, never a "Sync problem:" prefix.
func TestSyncProblemSentences(t *testing.T) {
	imap := &mailboxRow{Provider: string(provider.KindIMAP), Config: mailboxConfig{IMAP: &ServerConfig{Host: "mail.example.com", Port: 993}}}
	gmail := &mailboxRow{Provider: string(provider.KindGmail)}
	dial := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(203, 0, 113, 7), Port: 993}, Err: syscall.ECONNREFUSED}
	cases := []struct {
		name string
		err  error
		mbx  *mailboxRow
		want string
	}{
		{"refused", fmt.Errorf("imap: connect: %w", dial), imap, "Can't reach the mail server at mail.example.com. Trying again."},
		{"dns", &net.DNSError{Err: "no such host", Name: "mail.example.com", IsNotFound: true}, imap, "Can't reach the mail server at mail.example.com. Trying again."},
		{"timeout", fmt.Errorf("gmail: history.list: %w", context.DeadlineExceeded), gmail, "Can't reach Gmail. Trying again."},
		{"eof", fmt.Errorf("imap: read: %w", io.ErrUnexpectedEOF), imap, "Can't reach the mail server at mail.example.com. Trying again."},
		{"reset text", errors.New("read tcp 10.0.0.2:51234->203.0.113.7:993: read: connection reset by peer"), imap,
			"Can't reach the mail server at mail.example.com. Trying again."},
		{"tls", fmt.Errorf("imap: %w", x509.UnknownAuthorityError{}), imap,
			"Can't make a secure connection to the mail server at mail.example.com. Check the server address and security setting of this mailbox."},
		{"tls text", errors.New("tls: first record does not look like a TLS handshake"), imap,
			"Can't make a secure connection to the mail server at mail.example.com. Check the server address and security setting of this mailbox."},
		{"auth", &provider.AuthError{Err: errors.New("535 5.7.8 bad credentials")}, imap,
			"The mail provider no longer accepts the sign-in for this mailbox. Reconnect it to keep receiving mail."},
		{"storage", errors.New("imap: APPEND failed: NO [OVERQUOTA] Quota exceeded (mailbox for user is full)"), imap,
			"This mailbox is full at the provider. Free up space there and syncing continues."},
		{"rate typed", &provider.RateLimitError{RetryAfter: time.Minute, Err: errors.New("http 429 userRateLimitExceeded: Quota exceeded for quota metric")}, gmail,
			"Gmail is limiting how fast this mailbox can sync. Syncing continues by itself; nothing needs to be done."},
		{"rate text", errors.New("NO [THROTTLED] Too many simultaneous connections"), imap,
			"The mail server at mail.example.com is limiting how fast this mailbox can sync. Syncing continues by itself; nothing needs to be done."},
		{"server", errors.New("http 502: Bad Gateway"), gmail, "Gmail is having trouble right now. Trying again."},
		{"unknown", errors.New("sql: Scan error on column index 3, name \"refs\": unsupported Scan"), gmail, "Something went wrong while syncing. Trying again."},
		{"no host", fmt.Errorf("dial: %w", syscall.ETIMEDOUT), &mailboxRow{Provider: string(provider.KindIMAP)}, "Can't reach the mail server. Trying again."},
	}
	for _, c := range cases {
		got := syncProblem(c.err, serverName(c.mbx))
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if strings.Contains(got, c.err.Error()) || strings.HasPrefix(got, "Sync problem") || !strings.HasSuffix(got, ".") {
			t.Errorf("%s: %q is not a plain sentence", c.name, got)
		}
	}
}

// The mailbox carries the sentence; the raw error stays in last_error.
func TestSyncFailureStatusMessage(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	refused := fmt.Errorf("imap: dial tcp 203.0.113.7:993: %w", syscall.ECONNREFUSED)
	acct.SyncErrs = []error{refused, refused, refused}
	// SY-11: a live mailbox shows the problem once it persists.
	for i := 0; i < failSurfaceCount; i++ {
		if err := e.s.syncNow(e.ctx, mbx.ID); err == nil {
			t.Fatal("sync should fail")
		}
		if m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID); i < failSurfaceCount-1 && m.Status != StatusLive {
			t.Fatalf("failure %d already surfaced: %s", i+1, m.Status)
		}
	}
	m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID)
	if m.Status != StatusDegraded || m.StatusMessage != "Can't reach the mail server at imap.example.com. Trying again." {
		t.Fatalf("status %s: %q", m.Status, m.StatusMessage)
	}
	if !strings.Contains(m.LastError, "connection refused") {
		t.Fatalf("raw error not kept for the admin: %q", m.LastError)
	}
	// Recovered: the message goes away.
	e.sync(mbx.ID)
	if m, _ = e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID); m.Status != StatusLive || m.StatusMessage != "" {
		t.Fatalf("after recovery: %s %q", m.Status, m.StatusMessage)
	}
}
