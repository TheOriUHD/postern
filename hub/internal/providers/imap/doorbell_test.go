package imap

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/devmail"
)

// dropProxy forwards TCP connections to target and can cut them all (a
// server-side connection drop) or refuse new ones.
type dropProxy struct {
	ln     net.Listener
	target string

	mu      sync.Mutex
	pairs   [][2]net.Conn // client side, server side
	accepts int
	refuse  bool
}

func newDropProxy(t *testing.T, target string) *dropProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &dropProxy{ln: ln, target: target}
	t.Cleanup(func() { _ = ln.Close(); p.dropAll() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			p.mu.Lock()
			p.accepts++
			refuse := p.refuse
			p.mu.Unlock()
			if refuse {
				_ = c.Close()
				continue
			}
			u, err := net.Dial("tcp", target)
			if err != nil {
				_ = c.Close()
				continue
			}
			p.mu.Lock()
			p.pairs = append(p.pairs, [2]net.Conn{c, u})
			p.mu.Unlock()
			pipe := func(dst, src net.Conn) {
				_, _ = io.Copy(dst, src)
				_ = dst.Close()
				_ = src.Close()
			}
			go pipe(u, c)
			go pipe(c, u)
		}
	}()
	return p
}

// dropAll cuts every connection. It first ends the server-side IDLE with
// DONE: go-imap's imapserver does not wait for its IDLE goroutine when a
// connection breaks mid-IDLE, which the race detector reports in devmail's
// session (a test-server artefact, not a client behaviour).
func (p *dropProxy) dropAll() {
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

func (p *dropProxy) setRefuse(v bool) {
	p.mu.Lock()
	p.refuse = v
	p.mu.Unlock()
}

func (p *dropProxy) acceptCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.accepts
}

func (p *dropProxy) server(t *testing.T) provider.ServerConfig {
	h, port := hostPort(t, p.ln.Addr().String())
	return provider.ServerConfig{Host: h, Port: port, Security: provider.SecurityNone}
}

// fakeTokens mimics a refreshing token source: after expire() the next
// Token call "refreshes" to the next token in the sequence.
type fakeTokens struct {
	mu        sync.Mutex
	tok       string
	next      []string
	expired   bool
	calls     int
	refreshes int
	err       error
}

func (f *fakeTokens) Token() (*oauth2.Token, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if f.expired && len(f.next) > 0 {
		f.tok, f.next = f.next[0], f.next[1:]
		f.expired = false
		f.refreshes++
	}
	return &oauth2.Token{AccessToken: f.tok, Expiry: time.Now().Add(time.Hour)}, nil
}

func (f *fakeTokens) expire() {
	f.mu.Lock()
	f.expired = true
	f.mu.Unlock()
}

func (f *fakeTokens) stats() (calls, refreshes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, f.refreshes
}

type doorbellEnv struct {
	t     *testing.T
	st    *devmail.Store
	user  *devmail.User
	proxy *dropProxy
}

func newDoorbellEnv(t *testing.T, token string) *doorbellEnv {
	t.Helper()
	st := devmail.NewStore()
	u := devmail.CreateAccount(st, testUser, testPass)
	u.SetOAuthToken(token)
	ln, srv, err := devmail.ServeIMAP(st, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return &doorbellEnv{t: t, st: st, user: u, proxy: newDropProxy(t, ln.Addr().String())}
}

func (e *doorbellEnv) config(ts oauth2.TokenSource) DoorbellConfig {
	return DoorbellConfig{
		Server:   e.proxy.server(e.t),
		Username: testUser,
		Token:    ts,
		Logger:   slog.New(slog.NewTextHandler(testWriter{e.t}, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
}

func (e *doorbellEnv) deliver(subject string) {
	e.st.Deliver("bob@example.test", []string{testUser}, []byte("Subject: "+subject+"\r\n\r\nhi\r\n"), time.Now())
}

// run starts WatchInbox and returns the wake channel and the result channel;
// the watch is stopped (and awaited) at cleanup.
func (e *doorbellEnv) run(cfg DoorbellConfig) (<-chan struct{}, <-chan error, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	wakes := make(chan struct{}, 100)
	done := make(chan error, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		done <- WatchInbox(ctx, cfg, func() { wakes <- struct{}{} })
	}()
	e.t.Cleanup(func() {
		e.proxy.dropAll() // end IDLE cleanly (see dropAll), then stop during the backoff
		cancel()
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			e.t.Error("watch did not stop on cancel")
		}
	})
	return wakes, done, cancel
}

func waitWake(t *testing.T, wakes <-chan struct{}, done <-chan error, within time.Duration, what string) {
	t.Helper()
	select {
	case <-wakes:
	case err := <-done:
		t.Fatalf("%s: watch ended: %v", what, err)
	case <-time.After(within):
		t.Fatalf("%s: no wake within %s", what, within)
	}
}

func drain(ch <-chan struct{}) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func TestDoorbellWakesOnNewMailFlagsAndExpunge(t *testing.T) {
	e := newDoorbellEnv(t, "tok-1")
	wakes, done, cancel := e.run(e.config(&fakeTokens{tok: "tok-1"}))
	waitWake(t, wakes, done, 5*time.Second, "initial catch-up")
	time.Sleep(300 * time.Millisecond) // let IDLE start
	drain(wakes)

	start := time.Now()
	e.deliver("ping")
	waitWake(t, wakes, done, 2*time.Second, "new mail")
	t.Logf("new mail → wake in %s", time.Since(start).Round(time.Millisecond))

	inbox, _ := e.user.Mailbox("INBOX")
	uid := goimap.UID(inbox.Messages()[0].UID)
	time.Sleep(300 * time.Millisecond)
	drain(wakes)
	inbox.SetFlags(uid, goimap.StoreFlagsAdd, goimap.FlagSeen)
	waitWake(t, wakes, done, 2*time.Second, "flag change")

	time.Sleep(300 * time.Millisecond)
	drain(wakes)
	inbox.ExpungeUIDs(uid)
	waitWake(t, wakes, done, 2*time.Second, "expunge")

	e.proxy.dropAll()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("watch returned %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not stop on cancel")
	}
}

func TestDoorbellReconnectsAndRefreshesToken(t *testing.T) {
	e := newDoorbellEnv(t, "tok-1")
	ts := &fakeTokens{tok: "tok-1", next: []string{"tok-2"}}
	wakes, done, _ := e.run(e.config(ts))
	waitWake(t, wakes, done, 5*time.Second, "initial catch-up")

	// The access token expires and the server drops the session: the
	// old token no longer works, so the doorbell must refresh it.
	e.user.SetOAuthToken("tok-2")
	ts.expire()
	drain(wakes)
	e.proxy.dropAll()
	waitWake(t, wakes, done, 5*time.Second, "catch-up after reconnect")
	if calls, refreshes := ts.stats(); calls < 2 || refreshes != 1 {
		t.Fatalf("token calls=%d refreshes=%d, want a fresh token on reconnect", calls, refreshes)
	}
	if n := e.proxy.acceptCount(); n < 2 {
		t.Fatalf("connections=%d, want a reconnect", n)
	}

	time.Sleep(300 * time.Millisecond)
	drain(wakes)
	e.deliver("after reconnect")
	waitWake(t, wakes, done, 2*time.Second, "new mail after reconnect")
}

func TestDoorbellRetriesTransientFailures(t *testing.T) {
	e := newDoorbellEnv(t, "tok-1")
	e.proxy.setRefuse(true) // connection closed before the greeting
	wakes, done, _ := e.run(e.config(&fakeTokens{tok: "tok-1"}))
	deadline := time.Now().Add(5 * time.Second)
	for e.proxy.acceptCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	e.proxy.setRefuse(false)
	waitWake(t, wakes, done, 5*time.Second, "wake after transient failure")
}

func TestDoorbellRejectedLoginIsNotSupported(t *testing.T) {
	e := newDoorbellEnv(t, "good")
	wakes, done, _ := e.run(e.config(&fakeTokens{tok: "bad"}))
	select {
	case err := <-done:
		if !errors.Is(err, provider.ErrNotSupported) {
			t.Fatalf("rejected login: %v, want ErrNotSupported", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch kept retrying a rejected login")
	}
	if len(wakes) != 0 {
		t.Fatal("wake without a connection")
	}
	if n := e.proxy.acceptCount(); n != 1 {
		t.Fatalf("connections=%d, want exactly one attempt", n)
	}
}

func TestDoorbellTokenRejectionIsNotSupported(t *testing.T) {
	e := newDoorbellEnv(t, "good")
	consent := &oauth2.RetrieveError{Response: &http.Response{StatusCode: 400}, ErrorCode: "invalid_grant",
		ErrorDescription: "AADSTS65001: The user or administrator has not consented"}
	_, done, _ := e.run(e.config(&fakeTokens{err: consent}))
	select {
	case err := <-done:
		if !errors.Is(err, provider.ErrNotSupported) {
			t.Fatalf("token rejection: %v, want ErrNotSupported", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch kept retrying a rejected token refresh")
	}
	if n := e.proxy.acceptCount(); n != 0 {
		t.Fatalf("dialled %d times without a token", n)
	}
}

func TestDoorbellRejectionAfterSuccessKeepsRetrying(t *testing.T) {
	e := newDoorbellEnv(t, "tok-1")
	wakes, done, _ := e.run(e.config(&fakeTokens{tok: "tok-1"}))
	waitWake(t, wakes, done, 5*time.Second, "initial catch-up")
	e.user.SetOAuthToken("other") // e.g. a transient server-side auth outage
	e.proxy.dropAll()
	deadline := time.Now().Add(3 * time.Second)
	for e.proxy.acceptCount() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case err := <-done:
		t.Fatalf("watch gave up after an earlier success: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	e.user.SetOAuthToken("tok-1")
	waitWake(t, wakes, done, 6*time.Second, "wake after the server accepts again")
}

func TestReIdleKeepsDoorbellOpen(t *testing.T) {
	e := newDoorbellEnv(t, "tok-1")
	cfg := e.config(&fakeTokens{tok: "tok-1"})
	cfg.ReIdle = 150 * time.Millisecond
	wakes, done, _ := e.run(cfg)
	waitWake(t, wakes, done, 5*time.Second, "initial catch-up")
	time.Sleep(600 * time.Millisecond) // several re-IDLE cycles
	drain(wakes)
	e.deliver("after re-idle")
	waitWake(t, wakes, done, 2*time.Second, "new mail after re-IDLE")
	if n := e.proxy.acceptCount(); n != 1 {
		t.Fatalf("re-IDLE reconnected (%d connections)", n)
	}
}

func TestDoorbellRejectionClassification(t *testing.T) {
	for _, c := range []struct {
		err      error
		rejected bool
	}{
		{&provider.AuthError{Err: errors.New("login rejected [AUTHENTICATIONFAILED]: AUTHENTICATE failed.")}, true},
		{&provider.AuthError{Err: errors.New("login rejected [ALERT]: Too many simultaneous connections. (Failure)")}, false},
		{&errDoorbellToken{err: &provider.AuthError{Err: errors.New("oauth: invalid_grant")}}, true},
		{&errDoorbellToken{err: errors.New("oauth token: dial tcp: connection refused")}, false},
		{&provider.PermanentError{Err: &goimap.Error{Type: goimap.StatusResponseTypeBad, Text: "User is authenticated but not connected."}}, true},
		{&goimap.Error{Type: goimap.StatusResponseTypeBye, Text: "Session invalidated - AccessTokenExpired"}, false},
		{io.EOF, false},
	} {
		if _, got := doorbellRejection(c.err); got != c.rejected {
			t.Errorf("doorbellRejection(%v) = %v, want %v", c.err, got, c.rejected)
		}
	}
}
