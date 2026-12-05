package devmail

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

// SMTPOptions configures the submission server.
type SMTPOptions struct {
	// RequireAuth rejects MAIL FROM before AUTH (default false: devmail
	// accepts unauthenticated local submissions too).
	RequireAuth bool
	// Logger logs deliveries (envelope only, never bodies). nil = discard.
	Logger *log.Logger
	// OnDeliver is called after a message was delivered (tests).
	OnDeliver func(d Delivery)
}

// Delivery describes one accepted message.
type Delivery struct {
	From     string
	To       []string // local recipients that received it
	External []string // recipients that were dropped
	Size     int
	Raw      []byte
}

// NewSMTPServer returns a go-smtp server that delivers to local accounts'
// INBOX and drops (logs) external recipients. AUTH PLAIN/LOGIN is offered
// over plaintext because devmail is local-only.
func NewSMTPServer(st *Store, opts SMTPOptions) *smtp.Server {
	logger := opts.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	be := &smtpBackend{store: st, opts: opts, log: logger}
	s := smtp.NewServer(be)
	s.Domain = "devmail.localhost"
	s.AllowInsecureAuth = true
	s.MaxMessageBytes = 50 << 20
	s.MaxRecipients = 100
	s.ReadTimeout = 2 * time.Minute
	s.WriteTimeout = 2 * time.Minute
	s.EnableSMTPUTF8 = true
	s.ErrorLog = logger
	return s
}

// ServeSMTP listens on addr and serves in the background.
func ServeSMTP(st *Store, addr string, opts SMTPOptions) (net.Listener, *smtp.Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, nil, err
	}
	srv := NewSMTPServer(st, opts)
	go func() { _ = srv.Serve(ln) }()
	return ln, srv, nil
}

type smtpBackend struct {
	store *Store
	opts  SMTPOptions
	log   *log.Logger
	mu    sync.Mutex
}

func (b *smtpBackend) NewSession(c *smtp.Conn) (smtp.Session, error) {
	return &smtpSession{be: b}, nil
}

type smtpSession struct {
	be     *smtpBackend
	authed *User
	from   string
	rcpts  []string
}

var _ smtp.AuthSession = (*smtpSession)(nil)

func (s *smtpSession) AuthMechanisms() []string { return []string{sasl.Plain, sasl.Login, "XOAUTH2"} }

func (s *smtpSession) Auth(mech string) (sasl.Server, error) {
	check := func(user, pass string) error {
		u := s.be.store.User(user)
		if u == nil || !u.checkPassword(pass) {
			return smtp.ErrAuthFailed
		}
		s.authed = u
		return nil
	}
	switch strings.ToUpper(mech) {
	case sasl.Plain:
		return sasl.NewPlainServer(func(identity, username, password string) error {
			return check(username, password)
		}), nil
	case sasl.Login:
		return &loginServer{login: check}, nil
	case "XOAUTH2":
		return &xoauth2Server{auth: func(user, token string) error {
			u := s.be.store.User(user)
			if u == nil || !u.checkToken(token) {
				return smtp.ErrAuthFailed
			}
			s.authed = u
			return nil
		}}, nil
	}
	return nil, smtp.ErrAuthUnknownMechanism
}

func (s *smtpSession) Mail(from string, opts *smtp.MailOptions) error {
	if s.be.opts.RequireAuth && s.authed == nil {
		return smtp.ErrAuthRequired
	}
	s.from = from
	return nil
}

func (s *smtpSession) Rcpt(to string, opts *smtp.RcptOptions) error {
	if !strings.Contains(to, "@") {
		return &smtp.SMTPError{Code: 501, EnhancedCode: smtp.EnhancedCode{5, 1, 3}, Message: "Bad recipient address"}
	}
	s.rcpts = append(s.rcpts, to)
	return nil
}

func (s *smtpSession) Data(r io.Reader) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	d := s.be.store.Deliver(s.from, s.rcpts, raw, time.Now())
	if len(d.External) > 0 {
		s.be.log.Printf("devmail smtp: dropped external recipients %v (from %s)", d.External, s.from)
	}
	s.be.log.Printf("devmail smtp: delivered %d bytes from %s to %v", d.Size, s.from, d.To)
	if s.be.opts.OnDeliver != nil {
		s.be.opts.OnDeliver(d)
	}
	return nil
}

func (s *smtpSession) Reset() {
	s.from = ""
	s.rcpts = nil
}

func (s *smtpSession) Logout() error { return nil }

// Deliver puts raw into the INBOX of every local recipient (prefixing
// Return-Path / Delivered-To / Received trace headers) and reports which
// recipients were external.
func (st *Store) Deliver(from string, rcpts []string, raw []byte, at time.Time) Delivery {
	d := Delivery{From: from, Size: len(raw), Raw: raw}
	seen := map[string]bool{}
	for _, rc := range rcpts {
		rc = strings.ToLower(strings.TrimSpace(rc))
		if seen[rc] {
			continue
		}
		seen[rc] = true
		u := st.User(rc)
		if u == nil {
			d.External = append(d.External, rc)
			continue
		}
		var buf bytes.Buffer
		fmt.Fprintf(&buf, "Return-Path: <%s>\r\n", from)
		fmt.Fprintf(&buf, "Delivered-To: %s\r\n", rc)
		fmt.Fprintf(&buf, "Received: from localhost by devmail.localhost with ESMTP; %s\r\n", at.Format(time.RFC1123Z))
		buf.Write(raw)
		inbox := u.EnsureMailbox("INBOX")
		inbox.Append(buf.Bytes(), nil, at)
		d.To = append(d.To, rc)
	}
	return d
}

// junkFlag is used by the seed for spam.
var junkFlag = imap.Flag("$Junk")
