package microsoft

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/devmail"
	"postern/hub/internal/providers/internal/restutil"
)

// The doorbell's production endpoint is fixed (outlook.office365.com:993
// TLS); these tests point the unexported Adapter.doorbell hook at an
// in-process devmail server (XOAUTH2) behind a proxy that can drop
// connections.

const doorbellUser = "me@contoso.test"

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

type logWriter struct{ t *testing.T }

func (w logWriter) Write(p []byte) (int, error) { w.t.Log(string(p)); return len(p), nil }

// newDoorbellAdapter: Graph token "graph-at" (must not be used for IMAP),
// IMAP tokens from imapTS; devmail accepts serverToken.
func newDoorbellAdapter(t *testing.T, serverToken string, imapTS oauth2.TokenSource) (*Adapter, *devmail.Store, *devmail.User, *doorbellProxy) {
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
	a, err := newAdapter(provider.Config{
		Kind:  provider.KindMicrosoft,
		Email: doorbellUser,
		Creds: provider.Credentials{
			OAuth:     oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "graph-at"}),
			IMAPOAuth: imapTS,
		},
		Logger: slog.New(slog.NewTextHandler(logWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}, "http://127.0.0.1:1/v1.0") // Graph is not used here
	if err != nil {
		t.Fatal(err)
	}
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
	time.Sleep(300 * time.Millisecond)
	for {
		select {
		case <-wakes:
		default:
			return
		}
	}
}

// fakeIMAPTokenEndpoint is an Entra ID token endpoint for refresh_token
// grants. It issues "imap-at-N" for the IMAP scope, rotates the refresh
// token on every call and records the requests.
type fakeIMAPTokenEndpoint struct {
	*httptest.Server
	mu        sync.Mutex
	forms     []map[string]string
	expiresIn int
	reject    string // error code to answer with (400)
}

func newFakeIMAPTokenEndpoint(t *testing.T) *fakeIMAPTokenEndpoint {
	f := &fakeIMAPTokenEndpoint{expiresIn: 3600}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form := map[string]string{}
		for k := range r.PostForm {
			form[k] = r.PostForm.Get(k)
		}
		f.mu.Lock()
		f.forms = append(f.forms, form)
		n, exp, reject := len(f.forms), f.expiresIn, f.reject
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if reject != "" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": reject,
				"error_description": "AADSTS65001: The user or administrator has not consented to use the application.\r\nTrace ID: x"})
			return
		}
		if form["grant_type"] != "refresh_token" || !strings.Contains(" "+form["scope"]+" ", " "+IMAPScope+" ") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_scope"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "imap-at-" + strconv.Itoa(n), "token_type": "Bearer",
			"expires_in": exp, "refresh_token": "rt-" + strconv.Itoa(n+1), "scope": IMAPScope})
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeIMAPTokenEndpoint) requests() []map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]string(nil), f.forms...)
}

func TestWatchUsesIMAPOAuthAndReconnects(t *testing.T) {
	ep := newFakeIMAPTokenEndpoint(t)
	ep.expiresIn = 1 // already inside the reuse window: every connection refreshes
	var rotated []string
	var rmu sync.Mutex
	ts := IMAPTokenSource(IMAPTokenConfig{TokenURL: ep.URL, ClientID: "client-1", RefreshToken: "rt-1",
		OnRefreshToken: func(rt string) { rmu.Lock(); rotated = append(rotated, rt); rmu.Unlock() }})
	a, st, u, p := newDoorbellAdapter(t, "imap-at-1", ts)
	if c := a.Caps(); !c.Watch || c.PollInterval != 45*time.Second {
		t.Fatalf("caps with IMAPOAuth: %+v", c)
	}
	wakes, done := startWatch(t, a, p)
	expectWake(t, wakes, done, 5*time.Second, "initial catch-up")
	settle(wakes)

	start := time.Now()
	st.Deliver("boss@contoso.test", []string{doorbellUser}, []byte("Subject: now\r\n\r\nhi\r\n"), time.Now())
	expectWake(t, wakes, done, 2*time.Second, "new mail")
	t.Logf("new mail → wake in %s", time.Since(start).Round(time.Millisecond))

	// Exchange ends IMAP sessions when the access token expires: the
	// reconnect must redeem the (rotated) refresh token again.
	u.SetOAuthToken("imap-at-2")
	p.dropAll()
	expectWake(t, wakes, done, 5*time.Second, "catch-up after reconnect")
	reqs := ep.requests()
	if len(reqs) != 2 || reqs[0]["refresh_token"] != "rt-1" || reqs[1]["refresh_token"] != "rt-2" || p.acceptCount() < 2 {
		t.Fatalf("token requests %v, connections %d", reqs, p.acceptCount())
	}
	rmu.Lock()
	if len(rotated) != 2 || rotated[0] != "rt-2" || rotated[1] != "rt-3" {
		t.Fatalf("rotated refresh tokens %v", rotated)
	}
	rmu.Unlock()
	settle(wakes)
	st.Deliver("boss@contoso.test", []string{doorbellUser}, []byte("Subject: again\r\n\r\nhi\r\n"), time.Now())
	expectWake(t, wakes, done, 2*time.Second, "new mail after reconnect")
}

func TestWatchWithoutIMAPOAuthIsNotSupported(t *testing.T) {
	a, err := newAdapter(provider.Config{Kind: provider.KindMicrosoft, Email: doorbellUser,
		Creds: provider.Credentials{OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "graph-at"})}}, DefaultBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if a.Caps().Watch {
		t.Fatal("Caps.Watch without IMAPOAuth")
	}
	if err := a.Watch(context.Background(), func() {}); !errors.Is(err, provider.ErrNotSupported) {
		t.Fatalf("watch without IMAPOAuth: %v", err)
	}
}

func TestWatchIMAPDisabledFallsBackToPolling(t *testing.T) {
	// Tenant with IMAP disabled: AUTHENTICATE fails although the token is fine.
	a, _, _, p := newDoorbellAdapter(t, "something-else", oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "imap-at"}))
	_, done := startWatch(t, a, p)
	select {
	case err := <-done:
		if !errors.Is(err, provider.ErrNotSupported) {
			t.Fatalf("IMAP disabled: %v, want ErrNotSupported", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch kept retrying")
	}
	if p.acceptCount() != 1 {
		t.Fatalf("connections=%d, want one attempt", p.acceptCount())
	}
	if c := a.Caps(); c.Watch || c.PollInterval != 45*time.Second {
		t.Fatalf("caps after IMAP rejection: %+v", c)
	}
}

func TestWatchWithoutIMAPConsentFallsBackToPolling(t *testing.T) {
	// Mailbox connected before the IMAP scope was requested.
	ep := newFakeIMAPTokenEndpoint(t)
	ep.reject = "invalid_grant"
	a, _, _, p := newDoorbellAdapter(t, "imap-at-1", IMAPTokenSource(IMAPTokenConfig{TokenURL: ep.URL, ClientID: "c", RefreshToken: "rt-1"}))
	_, done := startWatch(t, a, p)
	select {
	case err := <-done:
		if !errors.Is(err, provider.ErrNotSupported) {
			t.Fatalf("missing consent: %v, want ErrNotSupported", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch kept retrying")
	}
	if p.acceptCount() != 0 || a.Caps().Watch {
		t.Fatalf("connections=%d caps=%+v", p.acceptCount(), a.Caps())
	}
}

func TestIMAPTokenSourceRequestsIMAPScope(t *testing.T) {
	ep := newFakeIMAPTokenEndpoint(t)
	var rotated []string
	ts := IMAPTokenSource(IMAPTokenConfig{TokenURL: ep.URL, ClientID: "client-1", RefreshToken: "rt-1",
		OnRefreshToken: func(rt string) { rotated = append(rotated, rt) }})
	tok, err := ts.Token()
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "imap-at-1" || tok.RefreshToken != "rt-2" || time.Until(tok.Expiry) < 50*time.Minute {
		t.Fatalf("token %+v", tok)
	}
	reqs := ep.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests %v", reqs)
	}
	r := reqs[0]
	if r["grant_type"] != "refresh_token" || r["refresh_token"] != "rt-1" || r["client_id"] != "client-1" || r["client_secret"] != "" {
		t.Fatalf("request %v", r)
	}
	if r["scope"] != "https://outlook.office.com/IMAP.AccessAsUser.All offline_access" || strings.Contains(r["scope"], "graph.microsoft.com") {
		t.Fatalf("scope %q", r["scope"])
	}
	if len(rotated) != 1 || rotated[0] != "rt-2" {
		t.Fatalf("rotation callback %v", rotated)
	}
	// Cached until shortly before expiry.
	if tok2, err := ts.Token(); err != nil || tok2.AccessToken != "imap-at-1" || len(ep.requests()) != 1 {
		t.Fatalf("cached token %+v %v (%d requests)", tok2, err, len(ep.requests()))
	}

	// Rejections are OAuth errors, which the doorbell treats as "no IMAP".
	ep2 := newFakeIMAPTokenEndpoint(t)
	ep2.reject = "invalid_grant"
	_, err = IMAPTokenSource(IMAPTokenConfig{TokenURL: ep2.URL, ClientID: "c", RefreshToken: "rt"}).Token()
	var re *oauth2.RetrieveError
	if !errors.As(err, &re) || re.ErrorCode != "invalid_grant" || strings.Contains(re.ErrorDescription, "Trace") {
		t.Fatalf("rejection: %v", err)
	}
	if _, err := restutil.AccessToken(IMAPTokenSource(IMAPTokenConfig{TokenURL: ep2.URL, ClientID: "c", RefreshToken: "rt"})); !provider.IsAuthError(err) {
		t.Fatalf("rejection should map to an auth error: %v", err)
	}
	// Network failures stay retryable.
	_, err = restutil.AccessToken(IMAPTokenSource(IMAPTokenConfig{TokenURL: "http://127.0.0.1:1/token", ClientID: "c", RefreshToken: "rt"}))
	if err == nil || provider.IsAuthError(err) {
		t.Fatalf("network failure: %v", err)
	}
}
