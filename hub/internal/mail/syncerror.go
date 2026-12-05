package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"syscall"

	"postern/hub/internal/provider"
)

// What a mailbox shows while its sync is failing (Mailbox.statusMessage).
//
// Clients display the text as it is, to people who do not know what IMAP is.
// So it is always a complete sentence saying what is wrong in their terms
// and, where they can do something, what. It never contains the error
// itself: that goes to the log and to mail_mailboxes.last_error (the admin's
// sync health page).

const (
	msgAuthFailed  = "The mail provider no longer accepts the sign-in for this mailbox. Reconnect it to keep receiving mail."
	msgSyncUnknown = "Something went wrong while syncing. Trying again."
)

// serverName names the other end of a mailbox's connection the way its owner
// would: the service for Gmail and Outlook, the server's address otherwise.
func serverName(m *mailboxRow) string {
	switch provider.Kind(m.Provider) {
	case provider.KindGmail:
		return "Gmail"
	case provider.KindMicrosoft:
		return "Outlook"
	case provider.KindJMAP:
		if u, err := url.Parse(m.Config.JMAPSessionURL); err == nil && u.Hostname() != "" {
			return "the mail server at " + u.Hostname()
		}
	default:
		if m.Config.IMAP != nil && m.Config.IMAP.Host != "" {
			return "the mail server at " + m.Config.IMAP.Host
		}
	}
	return "the mail server"
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

var (
	rateLimitRe = regexp.MustCompile(`(?i)rate.?limit|too many (requests|connections|simultaneous)|throttl|quotaexceeded|dailylimitexceeded|\bhttp 429\b|try again later`)
	storageRe   = regexp.MustCompile(`(?i)over.?quota|quota (exceeded|reached)|exceeded.{0,20}quota|mailbox (is )?full|insufficient storage|storage (limit|quota)|\bhttp 507\b`)
	tlsRe       = regexp.MustCompile(`(?i)\btls:|x509:|certificate|handshake failure`)
	networkRe   = regexp.MustCompile(`(?i)connection (refused|reset|closed|timed out)|no such host|i/o timeout|timed? ?out|deadline exceeded|broken pipe|network is unreachable|no route to host|closed network connection|unexpected eof|\beof\b|server misbehaving|dial tcp`)
	serverRe    = regexp.MustCompile(`(?i)\bhttp 5\d\d\b|temporar|unavailable|internal server error|bad gateway|backend error|try again`)
)

// syncProblem explains a failed sync step to the mailbox's owner. where is
// serverName's answer.
func syncProblem(err error, where string) string {
	if err == nil {
		return ""
	}
	if provider.IsAuthError(err) {
		return msgAuthFailed
	}
	msg := err.Error()
	var rl *provider.RateLimitError
	var (
		dnsErr   *net.DNSError
		opErr    *net.OpError
		netErr   net.Error
		certErr  *tls.CertificateVerificationError
		hostErr  x509.HostnameError
		authErr  x509.UnknownAuthorityError
		invalid  x509.CertificateInvalidError
		recHdr   tls.RecordHeaderError
		alertErr tls.AlertError
	)
	switch {
	case errors.As(err, &rl):
		return capitalize(where) + " is limiting how fast this mailbox can sync. Syncing continues by itself; nothing needs to be done."
	case storageRe.MatchString(msg):
		return "This mailbox is full at the provider. Free up space there and syncing continues."
	case rateLimitRe.MatchString(msg):
		return capitalize(where) + " is limiting how fast this mailbox can sync. Syncing continues by itself; nothing needs to be done."
	case errors.As(err, &certErr) || errors.As(err, &hostErr) || errors.As(err, &authErr) || errors.As(err, &invalid) ||
		errors.As(err, &recHdr) || errors.As(err, &alertErr) || tlsRe.MatchString(msg):
		return "Can't make a secure connection to " + where + ". Check the server address and security setting of this mailbox."
	case errors.As(err, &dnsErr), errors.As(err, &opErr), errors.As(err, &netErr),
		errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF),
		errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE),
		errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.ETIMEDOUT),
		networkRe.MatchString(msg):
		return "Can't reach " + where + ". Trying again."
	case serverRe.MatchString(msg):
		return capitalize(where) + " is having trouble right now. Trying again."
	}
	return msgSyncUnknown
}
