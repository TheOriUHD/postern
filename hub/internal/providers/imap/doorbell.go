package imap

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"strings"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// Doorbell defaults (see WatchInbox).
const (
	DoorbellReIdle     = 20 * time.Minute // well before the 29-minute IDLE limit and NAT timeouts
	doorbellMinBackoff = time.Second
	doorbellMaxBackoff = 5 * time.Minute
	doorbellHealthy    = time.Minute // a session this long resets the backoff
)

// DoorbellConfig configures WatchInbox.
type DoorbellConfig struct {
	// Server is the IMAP endpoint, e.g. imap.gmail.com:993 TLS.
	Server provider.ServerConfig
	// Username is the IMAP login (the mailbox address for XOAUTH2).
	Username string
	// Token supplies OAuth access tokens (SASL XOAUTH2, or OAUTHBEARER when
	// that is all the server offers). It is asked for a token before every
	// connection, so an expired token is refreshed on reconnect.
	Token oauth2.TokenSource
	// Logger receives one line when the doorbell gives up and debug lines on
	// reconnects (nil = discard). Tokens are never logged.
	Logger *slog.Logger
	// ReIdle restarts IDLE this often (0 = DoorbellReIdle).
	ReIdle time.Duration
}

// WatchInbox is an IMAP IDLE "doorbell" for adapters whose sync runs over
// another protocol (Gmail API, Microsoft Graph): it only tells the caller
// that INBOX changed. It keeps one dedicated connection, selects INBOX
// read-only and IDLEs, restarting IDLE every ReIdle. wake is called after
// every (re)connect (changes may have happened while disconnected) and
// whenever the server reports new mail (EXISTS), expunges or flag changes,
// with bursts coalesced.
//
// Dropped connections are re-established with exponential backoff (1 s up
// to 5 min, reset after a healthy session), fetching a fresh token each
// time. WatchInbox returns ctx.Err() when ctx ends, and
// provider.ErrNotSupported (after logging a one-line reason) when the
// doorbell cannot work for this account, so the engine falls back to
// polling:
//   - the very first attempt is rejected: no access token can be obtained
//     for IMAP (e.g. the IMAP scope was never consented), the server
//     rejects the login (e.g. IMAP disabled for the account or tenant), or
//     it refuses to select INBOX;
//   - the server does not support IDLE.
//
// Transport failures (DNS, TCP, TLS, connection resets, BYE) never end the
// watch, and neither do rejections after an earlier success (a revoked
// grant also fails the API sync, which stops the watch); both are retried
// with backoff.
func WatchInbox(ctx context.Context, cfg DoorbellConfig, wake func()) error {
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	log = log.With("host", cfg.Server.Host)
	reIdle := cfg.ReIdle
	if reIdle <= 0 {
		reIdle = DoorbellReIdle
	}
	var (
		everConnected bool
		warned        bool // a rejection after a success was logged
		backoff       = doorbellMinBackoff
	)
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		var established time.Time
		err := doorbellSession(ctx, cfg, log, reIdle, wake, func() {
			established = time.Now()
			everConnected = true
			warned = false
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, provider.ErrNotSupported) {
			log.Warn("imap doorbell disabled, polling instead: server does not support IDLE")
			return provider.ErrNotSupported
		}
		// Only failures before INBOX was open say anything about the
		// credentials; later ones are connection trouble.
		if reason, rejected := doorbellRejection(err); rejected && established.IsZero() {
			if !everConnected {
				log.Warn("imap doorbell disabled, polling instead: "+reason, "err", err)
				return provider.ErrNotSupported
			}
			if !warned {
				warned = true
				log.Warn("imap doorbell login failed, retrying: "+reason, "err", err)
			}
		}
		if !established.IsZero() && time.Since(established) >= doorbellHealthy {
			backoff = doorbellMinBackoff
		}
		delay := doorbellJitter(backoff)
		log.Debug("imap doorbell disconnected, reconnecting", "attempt", attempt, "in", delay.Round(time.Millisecond), "err", err)
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
		if backoff *= 2; backoff > doorbellMaxBackoff {
			backoff = doorbellMaxBackoff
		}
	}
}

// errDoorbellToken marks a failure to obtain an access token.
type errDoorbellToken struct{ err error }

func (e *errDoorbellToken) Error() string { return "imap token: " + e.err.Error() }
func (e *errDoorbellToken) Unwrap() error { return e.err }

// doorbellSession runs one connection: fetch a token, dial, IDLE.
func doorbellSession(ctx context.Context, cfg DoorbellConfig, log *slog.Logger, reIdle time.Duration, wake, ready func()) error {
	tok, err := restutil.AccessToken(cfg.Token)
	if err != nil {
		return &errDoorbellToken{err: err}
	}
	srv := cfg.Server
	a := &Adapter{
		cfg: provider.Config{
			Kind:  Kind,
			Email: cfg.Username,
			IMAP:  &srv,
			Creds: provider.Credentials{Username: cfg.Username, OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: tok})},
		},
		log:  log,
		now:  time.Now,
		user: cfg.Username,
	}
	return a.idleInbox(ctx, wake, reIdle, ready)
}

// doorbellRejection classifies errors that mean "IMAP will not work with
// these credentials" (as opposed to a transient network problem).
func doorbellRejection(err error) (reason string, rejected bool) {
	if err == nil {
		return "", false
	}
	var te *errDoorbellToken
	if errors.As(err, &te) {
		if provider.IsAuthError(te.err) {
			return "no IMAP access token (reconnect the mailbox to grant IMAP access)", true
		}
		return "", false // token endpoint unreachable: retry
	}
	if strings.Contains(strings.ToLower(err.Error()), "too many simultaneous connections") {
		return "", false // Gmail's per-account connection limit: temporary
	}
	if provider.IsAuthError(err) {
		return "the server rejected the IMAP login (IMAP may be disabled for this account or tenant)", true
	}
	if isConnError(err) {
		return "", false
	}
	var ie *goimap.Error
	if errors.As(err, &ie) && (ie.Type == goimap.StatusResponseTypeNo || ie.Type == goimap.StatusResponseTypeBad) {
		return "the server refused to open INBOX over IMAP: " + strings.TrimSpace(ie.Text), true
	}
	return "", false
}

func doorbellJitter(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}
