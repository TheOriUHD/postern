package imap

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

const smtpTimeout = 3 * time.Minute

// smtpConn wraps an authenticated SMTP client and its connection.
type smtpConn struct {
	*smtp.Client
	raw  net.Conn
	stop func() bool
}

func (s *smtpConn) Close() error {
	if s.stop != nil {
		s.stop()
	}
	return s.Client.Close()
}

// dialSMTP connects and authenticates to the submission server.
func (a *Adapter) dialSMTP(ctx context.Context) (*smtpConn, error) {
	sc := a.cfg.SMTP
	if sc == nil || sc.Host == "" {
		return nil, &provider.PermanentError{Err: errors.New("imap: SMTP server not configured")}
	}
	addr, sec := serverAddr(sc, 465, 587)
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	raw, err := provider.Dialer(dialTimeout, 0).DialContext(dctx, "tcp", addr)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("smtp: connect %s: %w", addr, err)
	}
	deadline := time.Now().Add(smtpTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = raw.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })

	var cl *smtp.Client
	tc := tlsConfig(sc)
	switch sec {
	case provider.SecurityTLS:
		t := tls.Client(raw, tc)
		if err := t.HandshakeContext(ctx); err != nil {
			stop()
			_ = raw.Close()
			return nil, fmt.Errorf("smtp: tls handshake with %s: %w", addr, err)
		}
		cl = smtp.NewClient(t)
	case provider.SecurityStartTLS:
		cl, err = smtp.NewClientStartTLS(raw, tc)
		if err != nil {
			stop()
			_ = raw.Close()
			return nil, mapSMTPError(fmt.Errorf("smtp: starttls with %s: %w", addr, err))
		}
	case provider.SecurityNone:
		if !isLocalHost(sc.Host) {
			a.log.Warn("smtp: plaintext connection to non-loopback host (explicitly configured)", "host", sc.Host)
		}
		cl = smtp.NewClient(raw)
	default:
		stop()
		_ = raw.Close()
		return nil, fmt.Errorf("smtp: unknown security %q", sec)
	}
	// go-smtp greets with EHLO localhost lazily (STARTTLS already did).
	s := &smtpConn{Client: cl, raw: raw, stop: stop}
	if err := a.smtpAuth(cl); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (a *Adapter) smtpAuth(cl *smtp.Client) error {
	creds := a.cfg.Creds
	ok, _ := cl.Extension("AUTH")
	var mech sasl.Client
	switch {
	case creds.OAuth != nil:
		tok, err := restutil.AccessToken(creds.OAuth)
		if err != nil {
			return err
		}
		switch {
		case cl.SupportsAuth("XOAUTH2"):
			mech = &xoauth2Client{user: a.user, token: tok}
		case cl.SupportsAuth("OAUTHBEARER"):
			mech = sasl.NewOAuthBearerClient(&sasl.OAuthBearerOptions{Username: a.user, Token: tok, Host: a.cfg.SMTP.Host, Port: a.cfg.SMTP.Port})
		default:
			return &provider.AuthError{Err: errors.New("smtp: server offers no OAuth mechanism")}
		}
	case creds.Password != "":
		if !ok {
			// No AUTH offered (local relay). Proceed unauthenticated.
			return nil
		}
		switch {
		case cl.SupportsAuth(sasl.Plain):
			mech = sasl.NewPlainClient("", a.user, creds.Password)
		case cl.SupportsAuth(sasl.Login):
			mech = sasl.NewLoginClient(a.user, creds.Password)
		default:
			return &provider.AuthError{Err: errors.New("smtp: no supported AUTH mechanism (PLAIN/LOGIN)")}
		}
	default:
		if !ok {
			return nil
		}
		return &provider.AuthError{Err: errors.New("smtp: no credentials configured")}
	}
	if err := cl.Auth(mech); err != nil {
		var se *smtp.SMTPError
		if errors.As(err, &se) && (se.Code == 454 || se.Code == 421 || se.Code == 451) {
			return fmt.Errorf("smtp: auth temporarily failed: %w", err)
		}
		if isConnError(err) {
			return fmt.Errorf("smtp: auth: %w", err)
		}
		return &provider.AuthError{Err: fmt.Errorf("smtp: %w", err)}
	}
	return nil
}

// mapSMTPError: 530/534/535 → AuthError, 5xx → PermanentError, else
// retryable.
func mapSMTPError(err error) error {
	if err == nil {
		return nil
	}
	var se *smtp.SMTPError
	if errors.As(err, &se) {
		switch {
		case se.Code == 530 || se.Code == 534 || se.Code == 535:
			return &provider.AuthError{Err: err}
		case se.Code >= 500:
			return &provider.PermanentError{Err: err}
		}
	}
	return err
}

// errMaybeDelivered: the end of the message was sent but no answer came
// back (connection dropped, timeout). The server may have queued it, so the
// send is not repeated (SY-06).
var errMaybeDelivered = errors.New("the connection to the mail server was lost after the whole message was sent, " +
	"so it may already have been delivered. Check your Sent folder (or ask a recipient) before sending it again")

// dataCloseError maps a failure of the final "." of DATA: an SMTP reply
// means the server did not take the message (as usual); anything else is
// ambiguous and must not be retried.
func dataCloseError(err error) error {
	var se *smtp.SMTPError
	if errors.As(err, &se) {
		return mapSMTPError(err)
	}
	return &provider.PermanentError{Err: provider.MaybeSent(fmt.Errorf("%w (%w)", errMaybeDelivered, err))}
}

func needs8Bit(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return true
		}
	}
	return false
}

func asciiOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// Send implements provider.Adapter: SMTP submission, then APPEND to the
// Sent folder (with \Seen) unless the server stores sent mail itself.
// Failures before the final "." of DATA are marked provider.NotSent (the
// server cannot have taken the message); a lost answer to the final "." is
// provider.ErrMaybeSent.
func (a *Adapter) Send(ctx context.Context, msg provider.OutgoingMessage) (provider.SendResult, error) {
	ctx, cancel := withTimeout(ctx, smtpTimeout)
	defer cancel()
	if len(msg.Recipients) == 0 {
		return provider.SendResult{}, provider.NotSent(&provider.PermanentError{Err: errors.New("smtp: no recipients")})
	}
	cl, err := a.dialSMTP(ctx)
	if err != nil {
		return provider.SendResult{}, provider.NotSent(err)
	}
	defer cl.Close()

	mo := &smtp.MailOptions{}
	if needs8Bit(msg.Raw) {
		if ok, _ := cl.Extension("8BITMIME"); ok {
			mo.Body = smtp.Body8BitMIME
		}
	}
	// Umlaut domains go out in their ASCII form, which needs nothing from the
	// server; only an umlaut before the @ needs SMTPUTF8.
	from := provider.ASCIIAddress(msg.From.Email)
	utf8Addr := !asciiOnly(from)
	rcpts := make([]string, len(msg.Recipients))
	for i, r := range msg.Recipients {
		rcpts[i] = provider.ASCIIAddress(r)
		utf8Addr = utf8Addr || !asciiOnly(rcpts[i])
	}
	if utf8Addr {
		if ok, _ := cl.Extension("SMTPUTF8"); !ok {
			return provider.SendResult{}, provider.NotSent(&provider.PermanentError{Err: errors.New("smtp: server does not support internationalized addresses (SMTPUTF8)")})
		}
		mo.UTF8 = true
	}
	if err := cl.Mail(from, mo); err != nil {
		return provider.SendResult{}, provider.NotSent(mapSMTPError(err))
	}
	for i, r := range rcpts {
		if err := cl.Rcpt(r, nil); err != nil {
			_ = cl.Reset()
			var se *smtp.SMTPError
			if errors.As(err, &se) {
				err = &provider.RecipientError{Address: msg.Recipients[i], Err: err}
			}
			return provider.SendResult{}, provider.NotSent(mapSMTPError(fmt.Errorf("smtp: %w", err)))
		}
	}
	w, err := cl.Data()
	if err != nil {
		return provider.SendResult{}, provider.NotSent(mapSMTPError(err))
	}
	if _, err := w.Write(msg.Raw); err != nil {
		_ = w.Close()
		// The final "." was never sent: the server did not take it.
		return provider.SendResult{}, provider.NotSent(mapSMTPError(err))
	}
	if err := w.Close(); err != nil {
		return provider.SendResult{}, dataCloseError(err)
	}
	_ = cl.Quit()

	res := provider.SendResult{}
	if a.Caps().ServerSavesSent || msg.SentFolderRemoteID == "" {
		return res, nil
	}
	// The message is out: a failed APPEND must not make the engine resend.
	// The sender's own copy says who got it as Bcc; what was sent never does.
	ref, err := a.appendMessage(ctx, msg.SentFolderRemoteID, provider.WithBcc(msg.Raw, msg.Recipients), []goimap.Flag{goimap.FlagSeen}, time.Time{})
	if err != nil {
		a.log.Warn("imap: sent message could not be saved to the Sent folder", "folder", msg.SentFolderRemoteID, "err", err)
		res.CopyErr = err
		return res, nil
	}
	res.Ref = ref
	return res, nil
}

var _ provider.SentFinder = (*Adapter)(nil)

// FindSent implements provider.SentFinder: UID SEARCH HEADER Message-ID in
// the Sent folder (EXAMINE). Where the server does not file sent mail
// itself, a copy without \Seen is Pending: rule mail stores it before the
// SMTP submission and marks it \Seen once the server took the message.
func (a *Adapter) FindSent(ctx context.Context, folder, messageIDHeader string) ([]provider.SentMatch, error) {
	id := strings.Trim(strings.TrimSpace(messageIDHeader), "<>")
	if folder == "" || id == "" {
		return nil, nil
	}
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	serverSaves := a.Caps().ServerSavesSent
	var out []provider.SentMatch
	err := a.do(ctx, func(c *imapclient.Client) error {
		sel, err := a.selectFolder(c, folder, true)
		if err != nil {
			return err
		}
		d, err := c.UIDSearch(&goimap.SearchCriteria{Header: []goimap.SearchCriteriaHeaderField{{Key: "Message-ID", Value: "<" + id + ">"}}}, nil).Wait()
		if err != nil {
			return mapError(err)
		}
		uids := d.AllUIDs()
		if len(uids) == 0 {
			return nil
		}
		bufs, err := c.Fetch(goimap.UIDSetNum(uids...), &goimap.FetchOptions{UID: true, Flags: true, Envelope: true}).Collect()
		if err != nil {
			return mapError(err)
		}
		for _, b := range bufs {
			if b.Envelope == nil || !strings.EqualFold(strings.Trim(b.Envelope.MessageID, "<> "), id) {
				continue // SEARCH HEADER matches substrings
			}
			seen := false
			for _, f := range b.Flags {
				if f == goimap.FlagSeen {
					seen = true
				}
			}
			out = append(out, provider.SentMatch{
				Ref:     provider.MessageRef{RemoteID: remoteID(sel.UIDValidity, b.UID), FolderRemoteID: folder},
				Pending: !serverSaves && !seen,
			})
		}
		return nil
	})
	return out, err
}

// Import implements provider.Importer with APPEND (flags and INTERNALDATE).
func (a *Adapter) Import(ctx context.Context, folder string, raw []byte, opt provider.ImportOptions) (*provider.MessageRef, error) {
	if len(raw) == 0 {
		return nil, &provider.PermanentError{Err: errors.New("imap: empty message")}
	}
	if folder == "" {
		folder = "INBOX"
	}
	var flags []goimap.Flag
	if opt.Seen {
		flags = append(flags, goimap.FlagSeen)
	}
	if opt.Flagged {
		flags = append(flags, goimap.FlagFlagged)
	}
	if opt.Answered {
		flags = append(flags, goimap.FlagAnswered)
	}
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return a.appendMessage(ctx, folder, raw, flags, opt.Received)
}

// appendMessage APPENDs raw and returns its ref when APPENDUID is available.
// A zero at means now.
func (a *Adapter) appendMessage(ctx context.Context, folder string, raw []byte, flags []goimap.Flag, at time.Time) (*provider.MessageRef, error) {
	if at.IsZero() {
		at = a.now()
	}
	var ref *provider.MessageRef
	err := a.do(ctx, func(c *imapclient.Client) error {
		raw := bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
		cmd := c.Append(folder, int64(len(raw)), &goimap.AppendOptions{Flags: flags, Time: at})
		if _, err := cmd.Write(raw); err != nil {
			_ = cmd.Close()
			return err
		}
		if err := cmd.Close(); err != nil {
			return err
		}
		data, err := cmd.Wait()
		if err != nil {
			return err
		}
		if data != nil && data.UID != 0 && data.UIDValidity != 0 {
			ref = &provider.MessageRef{RemoteID: remoteID(data.UIDValidity, data.UID), FolderRemoteID: folder}
		}
		return nil
	})
	return ref, err
}

// FetchRaw implements provider.Adapter.
func (a *Adapter) FetchRaw(ctx context.Context, ref provider.MessageRef) ([]byte, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	uv, uid, err := parseRemoteID(ref.RemoteID)
	if err != nil {
		return nil, &provider.PermanentError{Err: err}
	}
	var raw []byte
	err = a.do(ctx, func(c *imapclient.Client) error {
		sel, err := a.selectFolder(c, ref.FolderRemoteID, true)
		if err != nil {
			return err
		}
		if sel.UIDValidity != uv {
			return &provider.PermanentError{Err: errors.New("imap: UIDVALIDITY changed; message identity is stale")}
		}
		sec := &goimap.FetchItemBodySection{Peek: true}
		bufs, err := c.Fetch(goimap.UIDSetNum(uid), &goimap.FetchOptions{UID: true, BodySection: []*goimap.FetchItemBodySection{sec}}).Collect()
		if err != nil {
			return mapError(err)
		}
		for _, b := range bufs {
			if b.UID == uid {
				raw = b.FindBodySection(sec)
			}
		}
		if raw == nil {
			return &provider.PermanentError{Err: errGone}
		}
		return nil
	})
	return raw, err
}

// CreateFolder implements provider.Adapter.
func (a *Adapter) CreateFolder(ctx context.Context, name, parentRemoteID string) (provider.Folder, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	name = strings.TrimSpace(name)
	if name == "" {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("imap: empty folder name")}
	}
	if _, err := a.conn(ctx); err != nil {
		return provider.Folder{}, err
	}
	if strings.ContainsRune(name, a.delim) {
		return provider.Folder{}, &provider.PermanentError{Err: fmt.Errorf("imap: folder name must not contain %q", a.delim)}
	}
	full := name
	switch {
	case parentRemoteID != "":
		full = parentRemoteID + string(a.delim) + name
	case a.nsPrefix != "" && !a.gmail:
		full = a.nsPrefix + name
	}
	err := a.do(ctx, func(c *imapclient.Client) error {
		if err := c.Create(full, nil).Wait(); err != nil && !isAlreadyExists(err) {
			return err
		}
		_ = c.Subscribe(full).Wait()
		return nil
	})
	if err != nil {
		return provider.Folder{}, err
	}
	if _, err := a.listFolders(ctx); err != nil {
		return provider.Folder{}, err
	}
	if fi := a.folders[full]; fi != nil {
		return fi.Folder, nil
	}
	return provider.Folder{RemoteID: full, Name: name, Path: a.displayPath(full, a.delim), ParentRemoteID: parentRemoteID, Role: provider.RoleCustom, Selectable: true, Total: 0, Unread: 0}, nil
}
