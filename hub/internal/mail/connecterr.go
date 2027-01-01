package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers"
)

// What a person reads when a mailbox can't be connected, or the provider
// fails a request: a sentence naming the server and the cause, and what to do.
// The error itself goes into the answer's "detail" and the log, never into the
// sentence. Each sentence here has its translation in the i18n catalog.

// connectCause is why a server didn't take a connection.
type connectCause int

const (
	causeOther connectCause = iota
	causeNotFound
	causeRefused
	causeNoAnswer
	causeCertName
	causeCertExpired
	causeCertUntrusted
	causeNoTLS
	causeNoStartTLS
	causeBusy
	causeIMAPOff
	causeAppPassword
	causeSignIn
)

func classifyConnect(err error) connectCause {
	text := strings.ToLower(err.Error())
	has := func(marks ...string) bool {
		for _, m := range marks {
			if strings.Contains(text, m) {
				return true
			}
		}
		return false
	}
	// What the server itself says wins over how the refusal was classified.
	switch {
	case has("application-specific password", "application specific password", "app-specific password", "app password required"):
		return causeAppPassword
	case has("not enabled for imap", "imap access is disabled", "imap access is not enabled", "imap4 is disabled", "imap is disabled", "enable imap"):
		return causeIMAPOff
	}
	if provider.IsAuthError(err) {
		return causeSignIn
	}
	var (
		dns       *net.DNSError
		host      x509.HostnameError
		invalid   x509.CertificateInvalidError
		authority x509.UnknownAuthorityError
		record    tls.RecordHeaderError
		verify    *tls.CertificateVerificationError
		ne        net.Error
	)
	switch {
	case errors.As(err, &dns) && !dns.IsTimeout:
		return causeNotFound
	case errors.As(err, &host):
		return causeCertName
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return causeCertExpired
	case errors.As(err, &authority), errors.As(err, &invalid), errors.As(err, &verify):
		return causeCertUntrusted
	case errors.As(err, &record):
		return causeNoTLS
	case errors.Is(err, syscall.ECONNREFUSED):
		return causeRefused
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout(),
		errors.Is(err, io.EOF), has("closed before greeting"):
		return causeNoAnswer
	case has("starttls with"):
		return causeNoStartTLS
	case has("login temporarily failed", "[unavailable]", "[limit]", "too many simultaneous", "try again later"):
		return causeBusy
	}
	return causeOther
}

// connectSentences are the causes that name the server: [incoming, outgoing].
// %s is the server, %d (where present) the port.
var connectSentences = map[connectCause][2]string{
	causeNotFound: {"The incoming mail server %s was not found. Check the spelling of the server name.",
		"The outgoing mail server %s was not found. Check the spelling of the server name."},
	causeRefused: {"The incoming mail server %s refused the connection on port %d. Check the port and the security setting.",
		"The outgoing mail server %s refused the connection on port %d. Check the port and the security setting."},
	causeNoAnswer: {"The incoming mail server %s didn't answer on port %d. Check the server name and the port, then try again.",
		"The outgoing mail server %s didn't answer on port %d. Check the server name and the port, then try again."},
	causeCertName: {"The certificate of the incoming mail server %s isn't valid for this name. Enter the server name your mail provider gives.",
		"The certificate of the outgoing mail server %s isn't valid for this name. Enter the server name your mail provider gives."},
	causeCertExpired: {"The certificate of the incoming mail server %s has expired. Your mail provider has to renew it.",
		"The certificate of the outgoing mail server %s has expired. Your mail provider has to renew it."},
	causeCertUntrusted: {"The certificate of the incoming mail server %s comes from an issuer that isn't trusted. Check the server name, or ask your mail provider.",
		"The certificate of the outgoing mail server %s comes from an issuer that isn't trusted. Check the server name, or ask your mail provider."},
	causeNoTLS: {"The incoming mail server %s doesn't use TLS on port %d. Choose STARTTLS, or the port your mail provider gives.",
		"The outgoing mail server %s doesn't use TLS on port %d. Choose STARTTLS, or the port your mail provider gives."},
	causeNoStartTLS: {"The incoming mail server %s doesn't offer STARTTLS on port %d. Choose TLS, or the port your mail provider gives.",
		"The outgoing mail server %s doesn't offer STARTTLS on port %d. Choose TLS, or the port your mail provider gives."},
	causeBusy: {"The incoming mail server %s is busy and didn't accept the sign-in. Wait a few minutes, then try again.",
		"The outgoing mail server %s is busy and didn't accept the sign-in. Wait a few minutes, then try again."},
	causeOther: {"Couldn't connect to the incoming mail server %s. Check the server name, port and security setting.",
		"Couldn't connect to the outgoing mail server %s. Check the server name, port and security setting."},
}

const (
	msgSignInIncoming = "The incoming mail server %s rejected the sign-in. Check the username and password. " +
		"Gmail, iCloud, Yahoo and many others need an app password when two-step verification is on."
	msgSignInOutgoing = "The outgoing mail server %s rejected the sign-in. Check the username and password."
	msgSignInNoServer = "The mail provider rejected the sign-in. Sign in again."
	msgNoServer       = "Couldn't connect to the mail server. Try again in a moment."
	msgIMAPOff        = "IMAP access is switched off for this mailbox. Switch IMAP on in your mail provider's settings, then try again."
	msgAppPassword    = "This mail provider needs an app password instead of your usual password. " +
		"Create one in your account's security settings and enter it here."

	msgGmailSteps = "Gmail rejected the sign-in. It needs an app password, not your Google password: switch on 2-Step Verification " +
		"in your Google Account, create an app password at myaccount.google.com/apppasswords and enter it here."
	msgICloudSteps = "iCloud Mail rejected the sign-in. It needs an app password: sign in at account.apple.com, open " +
		"Sign-In and Security → App-Specific Passwords, create one and enter it here."
	msgYahooSteps = "Yahoo Mail rejected the sign-in. It needs an app password: open Account Security in your Yahoo account, " +
		"generate an app password and enter it here."
	msgAOLSteps = "AOL Mail rejected the sign-in. It needs an app password: open Account Security in your AOL account, " +
		"generate an app password and enter it here."
	msgMicrosoftSteps = "Outlook.com and Microsoft 365 don't accept a password from mail apps any more. " +
		"Add the mailbox again and choose to sign in with Microsoft."
)

// providerSteps is what the provider behind an IMAP or SMTP server asks for
// after a refused sign-in ("" = nothing special).
func providerSteps(imapHost string) string {
	switch h := strings.ToLower(strings.TrimSuffix(imapHost, ".")); h {
	case "imap.gmail.com", "imap.googlemail.com":
		return msgGmailSteps
	case "imap.mail.me.com":
		return msgICloudSteps
	case "imap.mail.yahoo.com":
		return msgYahooSteps
	case "imap.aol.com":
		return msgAOLSteps
	case "outlook.office365.com", "imap-mail.outlook.com":
		return msgMicrosoftSteps
	default:
		return providers.SignInHelp(h)
	}
}

// connectMessage is the sentence for a failed connection check. host is the
// server of a mailbox without IMAP settings (JMAP).
func connectMessage(err error, cfg provider.Config, host string) (code, msg string) {
	var oe *provider.OutgoingError
	dir, server, port := 0, host, 443
	if cfg.IMAP != nil {
		server, port = cfg.IMAP.Host, cfg.IMAP.Port
	}
	imapHost := server
	if errors.As(err, &oe) && cfg.SMTP != nil {
		dir, server, port = 1, cfg.SMTP.Host, cfg.SMTP.Port
	}
	cause := classifyConnect(err)
	code = httpx.CodeProviderError
	switch cause {
	case causeSignIn, causeAppPassword, causeIMAPOff:
		code = httpx.CodeAuthFailed
		steps := providerSteps(imapHost)
		switch {
		case steps != "":
			return code, steps
		case cause == causeIMAPOff:
			return code, msgIMAPOff
		case cause == causeAppPassword:
			return code, msgAppPassword
		case server == "":
			return code, msgSignInNoServer
		case dir == 1:
			return code, fmt.Sprintf(msgSignInOutgoing, server)
		}
		return code, fmt.Sprintf(msgSignInIncoming, server)
	}
	if server == "" {
		return code, msgNoServer
	}
	s := connectSentences[cause][dir]
	if strings.Contains(s, "%d") {
		return code, fmt.Sprintf(s, server, port)
	}
	return code, fmt.Sprintf(s, server)
}

// connectError turns a Check failure into a 422 with guidance.
func connectError(err error, cfg provider.Config, host string) error {
	code, msg := connectMessage(err, cfg, host)
	return (&httpx.Error{Status: http.StatusUnprocessableEntity, Code: code, Message: msg}).WithDetail(err)
}

// The requests to a provider that providerErr explains, keyed by the words
// their callers use.
var providerFailures = map[string]string{
	"Couldn't create the folder":       "The folder wasn't created",
	"Couldn't change the folder":       "The folder wasn't changed",
	"Couldn't delete the folder":       "The folder wasn't deleted",
	"Couldn't reach the cloud storage": "The cloud storage couldn't be reached",
	"Couldn't open the mailbox":        "The mailbox couldn't be opened",
	"Couldn't read the addresses":      "The addresses couldn't be read",
}

const (
	msgNoAnswerTail = "%s: the mail server didn't answer. Try again in a moment."
	msgNotAllowed   = "%s: the mail server didn't allow it."
)

func failureHead(what string) string {
	if h, ok := providerFailures[what]; ok {
		return h
	}
	return what
}

func providerErr(err error, what string) error {
	if provider.IsAuthError(err) {
		return (&httpx.Error{Status: http.StatusUnprocessableEntity, Code: httpx.CodeAuthFailed,
			Message: "The mail provider no longer accepts the sign-in for this mailbox. Reconnect the mailbox, then try again."}).WithDetail(err)
	}
	if errors.Is(err, mailapi.ErrNotFound) {
		return httpx.NotFound("Mailbox")
	}
	return (&httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError,
		Message: fmt.Sprintf(msgNoAnswerTail, failureHead(what))}).WithDetail(err)
}
