package gmail

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/devmail"
)

// The doorbell's production endpoint is fixed (imap.gmail.com:993 TLS);
// these tests point the unexported Adapter.doorbell hook at an in-process
// devmail server (XOAUTH2) behind a proxy that can drop connections.

const doorbellUser = "someone@gmail.com"

type doorbellProxy struct {
	ln      net.Listener
	mu      sync.Mutex
	pairs   [][2]net.Conn // client side, server side
	accepts int
}

func newDoorbellProxy(t *testing.T, target string) *doorbellProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &doorbellProxy{ln: ln}
	t.Cleanup(func() { _ = ln.Close(); p.dropAll() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			u, err := net.Dial("tcp", target)
			if err != nil {
				_ = c.Close()
				continue
			}
			p.mu.Lock()
			p.accepts++
			p.pairs = append(p.pairs, [2]net.Conn{c, u})
			p.mu.Unlock()
			pipe := func(dst, src net.Conn) { _, _ = io.Copy(dst, src); _ = dst.Close(); _ = src.Close() }
			go pipe(u, c)
			go pipe(c, u)
		}
	}()
	return p
}

// dropAll cuts every connection after ending the server-side IDLE with
// DONE (go-imap's imapserver does not wait for its IDLE goroutine when a
// connection breaks mid-IDLE, which the race detector reports in devmail).
func (p *doorbellProxy) dropAll() {
	p.mu.Lock()
	pairs := p.pairs
	p.pairs = nil
	p.mu.Unlock()
	for _, pr := range pairs {
		_, _ = pr[1].Write([]byte("DONE\r\n"))
	}
	if len(pairs) > 0 {
		time.Sleep(100 * time.Millisecond)
	}
	for _, pr := range pairs {
		_ = pr[0].Close()
		_ = pr[1].Close()
	}
}

func (p *doorbellProxy) acceptCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.accepts
}

func (p *doorbellProxy) server() provider.ServerConfig {
	h, ps, _ := net.SplitHostPort(p.ln.Addr().String())
	port, _ := strconv.Atoi(ps)
	return provider.ServerConfig{Host: h, Port: port, Security: provider.SecurityNone}
}

// rotatingTokens hands out tok until expire(), then the next one.
type rotatingTokens struct {
	mu        sync.Mutex
	tok       string
	next      []string
	expired   bool
	refreshes int
}

func (r *rotatingTokens) Token() (*oauth2.Token, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.expired && len(r.next) > 0 {
		r.tok, r.next, r.expired = r.next[0], r.next[1:], false
		r.refreshes++
	}
	return &oauth2.Token{AccessToken: r.tok, Expiry: time.Now().Add(time.Hour)}, nil
}

func (r *rotatingTokens) expire() { r.mu.Lock(); r.expired = true; r.mu.Unlock() }

func (r *rotatingTokens) refreshCount() int { r.mu.Lock(); defer r.mu.Unlock(); return r.refreshes }

type logWriter struct{ t *testing.T }

func (w logWriter) Write(p []byte) (int, error) { w.t.Log(string(p)); return len(p), nil }

func newDoorbellAdapter(t *testing.T, serverToken string, ts oauth2.TokenSource) (*Adapter, *devmail.Store, *devmail.User, *doorbellProxy) {
	t.Helper()
	st := devmail.NewStore()
	u := devmail.CreateAccount(st, doorbellUser, "unused")
	u.SetOAuthToken(serverToken)
	ln, srv, err := devmail.ServeIMAP(st, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	p := newDoorbellProxy(t, ln.Addr().String())
	a := newAdapter(provider.Config{
		Kind:   provider.KindGmail,
		Email:  doorbellUser,
		Creds:  provider.Credentials{OAuth: ts},
		Logger: slog.New(slog.NewTextHandler(logWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}, "http://127.0.0.1:1") // the REST API is not used here
	a.doorbell = p.server()
	return a, st, u, p
}

func startWatch(t *testing.T, a *Adapter, p *doorbellProxy) (<-chan struct{}, <-chan error) {
	ctx, cancel := context.WithCancel(context.Background())
	wakes := make(chan struct{}, 100)
	done := make(chan error, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		done <- a.Watch(ctx, func() { wakes <- struct{}{} })
	}()
	t.Cleanup(func() {
		p.dropAll() // end IDLE cleanly (see dropAll), then stop during the backoff
		cancel()
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Error("watch did not stop on cancel")
		}
	})
	return wakes, done
}

func expectWake(t *testing.T, wakes <-chan struct{}, done <-chan error, within time.Duration, what string) {
	t.Helper()
	select {
	case <-wakes:
	case err := <-done:
		t.Fatalf("%s: watch ended: %v", what, err)
	case <-time.After(within):
		t.Fatalf("%s: no wake within %s", what, within)
	}
}

func settle(wakes <-chan struct{}) {
	time.Sleep(300 * time.Millisecond) // let IDLE start, then forget earlier wakes
	for {
		select {
		case <-wakes:
		default:
			return
		}
	}
}

func deliverTo(st *devmail.Store, subject string) {
	st.Deliver("friend@example.test", []string{doorbellUser}, []byte("Subject: "+subject+"\r\n\r\nhello\r\n"), time.Now())
}

func TestWatchDoorbellWakesAndReconnects(t *testing.T) {
	ts := &rotatingTokens{tok: "at-1", next: []string{"at-2"}}
	a, st, u, p := newDoorbellAdapter(t, "at-1", ts)
	if c := a.Caps(); !c.Watch || c.PollInterval != pollInterval {
		t.Fatalf("caps with OAuth: %+v", c)
	}
	wakes, done := startWatch(t, a, p)
	expectWake(t, wakes, done, 5*time.Second, "initial catch-up")
	settle(wakes)

	start := time.Now()
	deliverTo(st, "instant")
	expectWake(t, wakes, done, 2*time.Second, "new mail")
	t.Logf("new mail → wake in %s", time.Since(start).Round(time.Millisecond))

	// Gmail drops the session and the access token has expired meanwhile.
	u.SetOAuthToken("at-2")
	ts.expire()
	p.dropAll()
	expectWake(t, wakes, done, 5*time.Second, "catch-up after reconnect")
	if ts.refreshCount() != 1 || p.acceptCount() < 2 {
		t.Fatalf("refreshes=%d connections=%d", ts.refreshCount(), p.acceptCount())
	}
	settle(wakes)
	deliverTo(st, "after reconnect")
	expectWake(t, wakes, done, 2*time.Second, "new mail after reconnect")
	if !a.Caps().Watch {
		t.Fatal("Caps.Watch turned false on a working doorbell")
	}
}

func TestWatchIMAPRejectedFallsBackToPolling(t *testing.T) {
	a, _, _, p := newDoorbellAdapter(t, "server-token", oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "other-token"}))
	_, done := startWatch(t, a, p)
	select {
	case err := <-done:
		if !errors.Is(err, provider.ErrNotSupported) {
			t.Fatalf("rejected IMAP login: %v, want ErrNotSupported", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch kept retrying a rejected login")
	}
	if c := a.Caps(); c.Watch || c.PollInterval != pollInterval {
		t.Fatalf("caps after rejection: %+v", c)
	}
	if err := a.Watch(context.Background(), func() {}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("second watch: %v", err)
	}
}
