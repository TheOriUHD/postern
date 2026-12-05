package imap

import (
	"context"
	"errors"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"postern/hub/internal/provider"
)

// reIdleEvery restarts IDLE before the 29-minute server timeout (RFC 2177)
// and NAT idle timeouts.
var reIdleEvery = 25 * time.Minute

// Watch implements provider.Adapter: IDLE on INBOX over a dedicated
// connection. wake is called once after connecting (changes may have
// happened while disconnected) and whenever the server reports new mail,
// expunges or flag changes. Returns ErrNotSupported (and Caps().Watch turns
// false) when the server lacks IDLE; the engine then polls.
func (a *Adapter) Watch(ctx context.Context, wake func()) error {
	a.noIdleMu.Lock()
	noIdle := a.noIdle
	a.noIdleMu.Unlock()
	if noIdle {
		return provider.ErrNotSupported
	}
	return a.idleInbox(ctx, wake, reIdleEvery, nil)
}

// idleInbox dials a dedicated connection, selects INBOX read-only and IDLEs
// until ctx ends or the connection fails, restarting IDLE every reIdle.
// ready (optional) is called once INBOX is selected, before the first IDLE.
func (a *Adapter) idleInbox(ctx context.Context, wake func(), reIdle time.Duration, ready func()) error {
	kick := make(chan struct{}, 1)
	notify := func() {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	opts := &imapclient.Options{UnilateralDataHandler: &imapclient.UnilateralDataHandler{
		Expunge: func(uint32) { notify() },
		Mailbox: func(*imapclient.UnilateralDataMailbox) { notify() },
		Fetch: func(m *imapclient.FetchMessageData) {
			_, _ = m.Collect() // drain so the reader never blocks
			notify()
		},
	}}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout+30*time.Second)
	c, err := a.dial(dctx, opts)
	cancel()
	if err != nil {
		return err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()

	caps := c.Caps()
	if !caps.Has(goimap.CapIdle) && !caps.Has(goimap.CapIMAP4rev2) {
		a.noIdleMu.Lock()
		a.noIdle = true
		a.noIdleMu.Unlock()
		_ = c.Logout().Wait()
		return provider.ErrNotSupported
	}
	if _, err := c.Select("INBOX", &goimap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return mapError(err)
	}
	if ready != nil {
		ready()
	}

	// Deliver wake-ups from a single goroutine, coalescing bursts.
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-kick:
				select {
				case <-time.After(200 * time.Millisecond):
				case <-done:
					return
				}
				// Drop kicks that arrived during the coalescing delay.
				select {
				case <-kick:
				default:
				}
				wake()
			}
		}
	}()
	notify() // catch up on changes made while we were disconnected

	for {
		idle, err := c.Idle()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return mapError(err)
		}
		timer := time.NewTimer(reIdle)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = idle.Close()
			return ctx.Err()
		case <-c.Closed():
			timer.Stop()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("imap: IDLE connection closed by server")
		case <-timer.C:
			if err := idle.Close(); err != nil {
				return mapError(err)
			}
			if err := idle.Wait(); err != nil {
				return mapError(err)
			}
		}
	}
}
