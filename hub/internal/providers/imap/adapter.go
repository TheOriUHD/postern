// Package imap implements the IMAP + SMTP provider adapter (iCloud, Yahoo,
// Fastmail-IMAP, Gmail with an app password, any standards-compliant
// server).
//
// Design notes:
//
//   - One lazily dialled main connection is reused across calls and
//     re-validated with NOOP after idling; Watch opens its own connection.
//   - RemoteIDs are "<uidvalidity>:<uid>"; Folder RemoteIDs are mailbox
//     names as decoded by go-imap (modified UTF-7 is decoded on receipt and
//     re-encoded on send, so the decoded name round-trips).
//   - Per-folder state (see state.go): UIDVALIDITY, UIDNEXT, HIGHESTMODSEQ,
//     the lowest backfilled UID and the set of known UIDs as a compact
//     sequence set. Flag changes come from CONDSTORE (CHANGEDSINCE) when
//     advertised, otherwise from a periodic FLAGS resync of the recent
//     window (every step) and of the whole folder (every few hours) compared
//     against per-bucket digests. Expunges are detected by comparing EXISTS
//     with the known count and diffing UID SEARCH results. go-imap v2 has no
//     QRESYNC/VANISHED support, so QRESYNC is not used.
//   - Backfill is newest-first in batches; with SyncOptions.BackfillBefore it
//     uses UID SEARCH SINCE, otherwise sequence ranges below the lowest
//     backfilled message.
//   - Gmail (imap.gmail.com / X-GM-EXT-1): "[Gmail]/All Mail", "Important"
//     and "Starred" are not synced (they duplicate other folders); All Mail
//     is the archive target. X-GM-THRID is fetched over a small side channel
//     (go-imap v2 cannot request X-GM-* items) and used as ProviderThreadID.
//     Gmail's SMTP saves sent mail itself (Caps.ServerSavesSent).
package imap

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"

	"postern/hub/internal/provider"
)

// Kind is the adapter kind.
const Kind = provider.KindIMAP

const (
	dialTimeout    = 20 * time.Second
	defaultTimeout = 2 * time.Minute // per Sync/Apply step unless ctx is earlier
	noopAfterIdle  = 60 * time.Second
	maxIdleConn    = 10 * time.Minute
	defaultBatch   = 200
)

// Adapter is one IMAP/SMTP account. Not safe for concurrent use except
// Watch (own connection) and Close.
type Adapter struct {
	cfg  provider.Config
	log  *slog.Logger
	now  func() time.Time
	user string

	mu       sync.Mutex // guards c, lastUsed, closed (Close may race)
	c        *imapclient.Client
	lastUsed time.Time
	closed   bool

	caps     goimap.CapSet
	gmail    bool
	delim    rune
	nsPrefix string // personal namespace prefix, e.g. "INBOX."
	retrying bool   // Apply: this operation was begun before (apply.go, moveTo)
	selected string // currently selected mailbox ("" = none)
	readOnly bool

	folders  map[string]*folderInfo // last LIST, by RemoteID
	gm       *gmSide                // Gmail X-GM-THRID side channel
	noIdle   bool                   // set by Watch when IDLE is unsupported
	noIdleMu sync.Mutex
	plain    atomic.Bool // the server sent an envelope or structure we can't read (fetchMessages)

	vacAddrs []string // own addresses for the Sieve vacation (managesieve_vacation.go)
}

var _ provider.Adapter = (*Adapter)(nil)

// New is the provider.Factory. It performs no I/O.
func New(cfg provider.Config) (provider.Adapter, error) {
	if cfg.IMAP == nil || cfg.IMAP.Host == "" {
		return nil, errors.New("imap: IMAP server not configured")
	}
	a := &Adapter{cfg: cfg, log: cfg.Logger, now: cfg.Now}
	if a.log == nil {
		a.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if a.now == nil {
		a.now = time.Now
	}
	a.user = cfg.Creds.Username
	if a.user == "" {
		a.user = cfg.Email
	}
	a.gmail = isGmailHost(cfg.IMAP.Host)
	return a, nil
}

func isGmailHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	return h == "imap.gmail.com" || h == "imap.googlemail.com" || strings.HasSuffix(h, ".gmail.com")
}

// Kind implements provider.Adapter.
func (a *Adapter) Kind() provider.Kind { return Kind }

// Caps implements provider.Adapter.
func (a *Adapter) Caps() provider.Caps {
	a.noIdleMu.Lock()
	noIdle := a.noIdle
	a.noIdleMu.Unlock()
	a.mu.Lock()
	gmail := a.gmail
	a.mu.Unlock()
	return provider.Caps{
		Labels:          false,
		ServerSavesSent: gmail, // Gmail's SMTP files sent mail itself
		Watch:           !noIdle,
		PollInterval:    2 * time.Minute,
		Threads:         gmail, // X-GM-THRID
		Keywords:        true,
		FolderCreate:    true,
	}
}

// Close implements provider.Adapter.
func (a *Adapter) Close() error {
	a.mu.Lock()
	c := a.c
	a.c = nil
	a.closed = true
	gm := a.gm
	a.gm = nil
	a.mu.Unlock()
	if gm != nil {
		gm.close()
	}
	if c != nil {
		_ = c.Logout().Wait()
		return c.Close()
	}
	return nil
}

// Check implements provider.Adapter: IMAP login (and SMTP login when SMTP
// is configured).
func (a *Adapter) Check(ctx context.Context) error {
	ctx, cancel := withTimeout(ctx, 45*time.Second)
	defer cancel()
	err := a.do(ctx, func(c *imapclient.Client) error {
		_, err := c.List("", "INBOX", nil).Collect()
		return err
	})
	if err != nil {
		return err
	}
	if a.cfg.SMTP != nil && a.cfg.SMTP.Host != "" {
		cl, err := a.dialSMTP(ctx)
		if err != nil {
			return &provider.OutgoingError{Err: err}
		}
		_ = cl.Quit()
		_ = cl.Close()
	}
	return nil
}

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) < d {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

// do runs f on the main connection, dialling or re-validating it first.
// The connection is closed if ctx ends while f runs (imapclient commands are
// not context-aware) and dropped after network errors so the next call
// redials.
func (a *Adapter) do(ctx context.Context, f func(c *imapclient.Client) error) error {
	c, err := a.conn(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	err = f(c)
	ctxDone := !stop()
	a.mu.Lock()
	a.lastUsed = a.now()
	a.mu.Unlock()
	if ctxDone || isConnError(err) {
		a.dropConn(c)
		if ctxDone && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return mapError(err)
}

func (a *Adapter) dropConn(c *imapclient.Client) {
	a.mu.Lock()
	if a.c == c {
		a.c = nil
		a.selected = ""
	}
	a.mu.Unlock()
	_ = c.Close()
}

func (a *Adapter) conn(ctx context.Context) (*imapclient.Client, error) {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil, errors.New("imap: adapter closed")
	}
	c, last := a.c, a.lastUsed
	a.mu.Unlock()
	if c != nil {
		select {
		case <-c.Closed():
			c = nil
		default:
		}
	}
	if c != nil {
		idle := a.now().Sub(last)
		switch {
		case idle > maxIdleConn:
			a.dropConn(c)
			c = nil
		case idle > noopAfterIdle:
			stop := context.AfterFunc(ctx, func() { _ = c.Close() })
			err := c.Noop().Wait()
			stop()
			if err != nil {
				a.dropConn(c)
				c = nil
			}
		}
	}
	if c != nil {
		return c, nil
	}
	c, err := a.dial(ctx, nil)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		_ = c.Close()
		return nil, errors.New("imap: adapter closed")
	}
	a.c = c
	a.lastUsed = a.now()
	a.selected = ""
	a.mu.Unlock()
	if err := a.learnServer(ctx, c); err != nil {
		a.dropConn(c)
		return nil, err
	}
	return c, nil
}

// learnServer records capabilities, the hierarchy delimiter and the
// personal namespace prefix.
func (a *Adapter) learnServer(ctx context.Context, c *imapclient.Client) error {
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	a.caps = c.Caps()
	if a.caps.Has("X-GM-EXT-1") {
		a.mu.Lock()
		a.gmail = true
		a.mu.Unlock()
	}
	if a.caps.Has(goimap.CapNamespace) || a.caps.Has(goimap.CapIMAP4rev2) {
		if ns, err := c.Namespace().Wait(); err == nil && len(ns.Personal) > 0 {
			a.nsPrefix = ns.Personal[0].Prefix
			if ns.Personal[0].Delim != 0 {
				a.delim = ns.Personal[0].Delim
			}
		}
	}
	if a.delim == 0 {
		l, err := c.List("", "", nil).Collect()
		if err != nil {
			return mapError(err)
		}
		if len(l) > 0 && l[0].Delim != 0 {
			a.delim = l[0].Delim
		}
	}
	if a.delim == 0 {
		a.delim = '/'
	}
	return nil
}

// tlsConfig builds the TLS configuration for host.
func tlsConfig(sc *provider.ServerConfig) *tls.Config {
	return &tls.Config{
		ServerName:         sc.Host,
		InsecureSkipVerify: sc.InsecureSkipVerify, //nolint:gosec // explicit, user-confirmed per mailbox
		MinVersion:         tls.VersionTLS12,
	}
}

// isLocalHost reports whether plaintext is acceptable without an explicit
// opt-in (loopback only).
func isLocalHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func serverAddr(sc *provider.ServerConfig, defTLS, defStartTLS int) (string, provider.Security) {
	sec := sc.Security
	if sec == "" {
		sec = provider.SecurityTLS
	}
	port := sc.Port
	if port == 0 {
		switch sec {
		case provider.SecurityTLS:
			port = defTLS
		default:
			port = defStartTLS
		}
	}
	return net.JoinHostPort(sc.Host, strconv.Itoa(port)), sec
}

// dial connects and authenticates. opts may carry a unilateral data handler
// (Watch).
func (a *Adapter) dial(ctx context.Context, opts *imapclient.Options) (*imapclient.Client, error) {
	sc := a.cfg.IMAP
	addr, sec := serverAddr(sc, 993, 143)
	if opts == nil {
		opts = &imapclient.Options{}
	}
	opts.TLSConfig = tlsConfig(sc)
	opts.WordDecoder = &mime.WordDecoder{CharsetReader: charset.Reader}

	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	raw, err := provider.Dialer(dialTimeout, 30*time.Second).DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("imap: connect %s: %w", addr, err)
	}
	stop := context.AfterFunc(dctx, func() { _ = raw.Close() })
	defer stop()

	var c *imapclient.Client
	switch sec {
	case provider.SecurityTLS:
		tc := tls.Client(raw, opts.TLSConfig)
		if err := tc.HandshakeContext(dctx); err != nil {
			_ = raw.Close()
			return nil, fmt.Errorf("imap: tls handshake with %s: %w", addr, err)
		}
		c = imapclient.New(newQuoteFilter(tc), opts)
	case provider.SecurityStartTLS:
		c, err = imapclient.NewStartTLS(raw, opts)
		if err != nil {
			_ = raw.Close()
			return nil, fmt.Errorf("imap: starttls with %s: %w", addr, err)
		}
	case provider.SecurityNone:
		if !isLocalHost(sc.Host) {
			a.log.Warn("imap: plaintext connection to non-loopback host (explicitly configured)", "host", sc.Host)
		}
		c = imapclient.New(newQuoteFilter(raw), opts)
	default:
		_ = raw.Close()
		return nil, fmt.Errorf("imap: unknown security %q", sec)
	}
	if err := c.WaitGreeting(); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("imap: greeting: %w", err)
	}
	if err := a.authenticate(c); err != nil {
		_ = c.Close()
		return nil, err
	}
	// Some servers only send the full capability list after login.
	if _, err := c.Capability().Wait(); err != nil {
		_ = c.Close()
		return nil, mapError(err)
	}
	return c, nil
}

// --- errors ---

// isConnError reports transport-level failures after which the connection
// must be discarded.
func isConnError(err error) bool {
	if err == nil {
		return false
	}
	var ie *goimap.Error
	if errors.As(err, &ie) {
		return ie.Type == goimap.StatusResponseTypeBye
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, os.ErrDeadlineExceeded) ||
		strings.Contains(err.Error(), "use of closed network connection") || strings.Contains(err.Error(), "connection closed")
}

// isParseError reports a response the IMAP library couldn't parse.
func isParseError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "in response-data") || strings.Contains(s, "imapwire: expected")
}

// errNoSuchFolder marks a NONEXISTENT/TRYCREATE response.
var errNoSuchFolder = errors.New("imap: no such folder")

// mapError converts IMAP status responses into the provider taxonomy.
// Transport errors stay plain (retryable).
func mapError(err error) error {
	if err == nil {
		return nil
	}
	var pe *provider.PermanentError
	var ae *provider.AuthError
	var re *provider.RateLimitError
	if errors.As(err, &pe) || errors.As(err, &ae) || errors.As(err, &re) {
		return err
	}
	var ie *goimap.Error
	if !errors.As(err, &ie) {
		return err
	}
	switch ie.Code {
	case goimap.ResponseCodeAuthenticationFailed, goimap.ResponseCodeAuthorizationFailed, goimap.ResponseCodeExpired, goimap.ResponseCodePrivacyRequired:
		return &provider.AuthError{Err: err}
	case goimap.ResponseCodeUnavailable, goimap.ResponseCodeServerBug, goimap.ResponseCodeInUse, goimap.ResponseCodeLimit, goimap.ResponseCodeOverQuota:
		if ie.Code == goimap.ResponseCodeOverQuota {
			return &provider.PermanentError{Err: err}
		}
		return err
	case goimap.ResponseCodeNonExistent, goimap.ResponseCodeTryCreate:
		return &provider.PermanentError{Err: fmt.Errorf("%w: %v", errNoSuchFolder, err)}
	case goimap.ResponseCodeNoPerm, goimap.ResponseCodeCannot, goimap.ResponseCodeAlreadyExists, goimap.ResponseCodeContactAdmin:
		return &provider.PermanentError{Err: err}
	}
	if ie.Type == goimap.StatusResponseTypeBad {
		return &provider.PermanentError{Err: err}
	}
	if ie.Type == goimap.StatusResponseTypeNo {
		return &provider.RefusedError{Err: err}
	}
	return err
}
