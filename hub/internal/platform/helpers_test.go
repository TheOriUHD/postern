package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/api"
	"postern/hub/internal/changelog"
	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/deps"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

func TestMain(m *testing.M) {
	// Fast password hashing for tests (production parameters are much higher).
	defaultArgon = argonParams{Time: 1, Memory: 64, Threads: 1, KeyLen: 32}
	os.Exit(m.Run())
}

type testHub struct {
	t   *testing.T
	cfg *config.Config
	st  *store.Store
	d   *deps.Deps
	p   *Platform
	srv *api.Server
	ts  *httptest.Server

	mu      sync.Mutex
	deleted []string // user ids passed to the UserDeleted hook
}

func testConfig(dir string) *config.Config {
	cfg := &config.Config{DataDir: dir, KeyFile: filepath.Join(dir, "hub.key"), Listen: "127.0.0.1:0", LogLevel: "error"}
	cfg.Backup.Dir = filepath.Join(dir, "backups")
	cfg.Backup.Keep = 3
	cfg.Microsoft.Tenant = "common"
	cfg.OIDC.Name = "Single sign-on"
	return cfg
}

func newTestHub(t *testing.T, mod func(*config.Config)) *testHub {
	t.Helper()
	cfg := testConfig(t.TempDir())
	if mod != nil {
		mod(cfg)
	}
	return newTestHubAt(t, cfg)
}

// newTestHubAt wires a real store, vault, change log, platform and API
// server on cfg's data directory and serves it with httptest.
func newTestHubAt(t *testing.T, cfg *config.Config) *testHub {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DBPath(), "")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	v, err := vault.Open(cfg.KeyFile, "", st)
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	if err := v.OpenIndex(ctx, cfg.IndexLock); err != nil {
		t.Fatalf("open the mail index: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if testing.Verbose() {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	}
	d := &deps.Deps{Config: cfg, Log: log, Store: st, Vault: v, Changes: changelog.New(st), Hooks: &core.Hooks{}, StartedAt: time.Now()}
	p, err := New(d)
	if err != nil {
		t.Fatalf("platform.New: %v", err)
	}
	d.Auth, d.Notifier, d.Settings = p, p, p
	h := &testHub{t: t, cfg: cfg, st: st, d: d, p: p}
	d.Hooks.OnUserDeleted(func(ctx context.Context, userID string) error {
		h.mu.Lock()
		h.deleted = append(h.deleted, userID)
		h.mu.Unlock()
		return nil
	})
	h.srv = api.New(cfg, log, p)
	p.Routes(h.srv)
	h.ts = httptest.NewServer(h.srv.Handler())
	// Passkeys need a domain RP ID; "localhost" resolves the same as 127.0.0.1.
	u, _ := url.Parse(h.ts.URL)
	cfg.PublicURL = "http://localhost:" + u.Port()
	t.Cleanup(func() {
		h.ts.Close()
		p.Close()
		st.Close()
		cfg.PublicURL = ""
	})
	return h
}

// client is an API client with its own cookie jar.
type client struct {
	t     *testing.T
	h     *testHub
	hc    *http.Client
	kind  string
	token string // bearer token (native clients)
}

func (h *testHub) client(kind string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: h.t, h: h, kind: kind, hc: &http.Client{Jar: jar, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type resp struct {
	*http.Response
	body []byte
}

func (r resp) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (r resp) errCode(t *testing.T) string {
	t.Helper()
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(r.body, &e)
	return e.Error.Code
}

func (c *client) raw(method, path string, body any, hdr map[string]string) resp {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.h.ts.URL+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:120.0) Gecko/20100101 Firefox/120.0")
	if method != http.MethodGet {
		req.Header.Set("X-MC-Client", c.kind)
	}
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	res, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{Response: res, body: b}
}

// call performs a request and fails the test unless the status matches.
func (c *client) call(want int, method, path string, body, out any) resp {
	c.t.Helper()
	r := c.raw(method, path, body, nil)
	if r.StatusCode != want {
		c.t.Fatalf("%s %s: status %d, want %d; body %s", method, path, r.StatusCode, want, r.body)
	}
	if out != nil {
		r.decode(c.t, out)
	}
	return r
}

const testPassword = "correct horse battery"

// setupAdmin runs POST /setup and returns the signed-in web client.
func (h *testHub) setupAdmin() (*client, AuthResult) {
	c := h.client("web")
	var res AuthResult
	c.call(200, "POST", "/api/v1/setup", map[string]any{
		"hubName": "Test Hub", "name": "Ada Admin", "email": "Ada@Example.com", "password": testPassword, "client": "web",
	}, &res)
	return c, res
}

// createMember creates a member through an invite and returns a signed-in client.
func (h *testHub) createMember(admin *client, email, kind string) (*client, AuthResult) {
	h.t.Helper()
	var iv Invite
	admin.call(200, "POST", "/api/v1/admin/invites", map[string]any{"role": "member"}, &iv)
	c := h.client(kind)
	var res AuthResult
	c.call(200, "POST", "/api/v1/auth/register", map[string]any{
		"inviteCode": iv.Code, "name": "Member " + email, "email": email, "password": testPassword, "client": kind,
	}, &res)
	if res.Token != "" {
		c.token = res.Token
	}
	return c, res
}

func (h *testHub) login(email, kind string) (*client, AuthResult) {
	h.t.Helper()
	c := h.client(kind)
	var res AuthResult
	c.call(200, "POST", "/api/v1/auth/login", map[string]any{"email": email, "password": testPassword, "client": kind}, &res)
	if res.Token != "" {
		c.token = res.Token
	}
	return c, res
}

func (c *client) cookieHeader() string {
	u, _ := url.Parse(c.h.ts.URL)
	var parts []string
	for _, ck := range c.hc.Jar.Cookies(u) {
		parts = append(parts, ck.Name+"="+ck.Value)
	}
	return strings.Join(parts, "; ")
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// newEchoServer records request bodies (a stand-in push endpoint).
func newEchoServer(t *testing.T, got chan<- []byte) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		select {
		case got <- b:
		default:
		}
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// form posts an HTML form the way a browser navigation does (Origin and
// Sec-Fetch-* headers, no X-MC-Client); hdr overrides headers ("" deletes).
func (c *client) form(path string, v url.Values, hdr map[string]string) resp {
	c.t.Helper()
	req, err := http.NewRequest(http.MethodPost, c.h.ts.URL+path, strings.NewReader(v.Encode()))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", c.h.ts.URL)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Dest", "document")
	for k, val := range hdr {
		if val == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, val)
		}
	}
	res, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatalf("POST %s: %v", path, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{Response: res, body: b}
}

// appLoginRedirect confirms an app sign-in from the browser client c (as the
// app-login page does) and returns the postern:// redirect with the code.
func (c *client) appLoginRedirect(body map[string]any) string {
	c.t.Helper()
	var ap struct{ Ticket, Action string }
	r := c.call(200, "POST", "/api/v1/auth/app-code", body, &ap)
	if ap.Ticket == "" || ap.Action != AppCodeRedirectPath || strings.Contains(string(r.body), "code=") {
		c.t.Fatalf("app-code answer: %s", r.body)
	}
	fr := c.form(ap.Action, url.Values{"ticket": {ap.Ticket}}, nil)
	if fr.StatusCode != http.StatusSeeOther {
		c.t.Fatalf("app-code redirect: %d %s", fr.StatusCode, fr.body)
	}
	return fr.Header.Get("Location")
}

// ageSessions makes every session's last credential proof older than the
// re-authentication window.
func (h *testHub) ageSessions() {
	h.t.Helper()
	old := store.FormatTime(time.Now().Add(-2 * reauthWindow))
	if err := h.st.Tx(context.Background(), func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE sessions SET auth_at = ?`, old)
		return err
	}); err != nil {
		h.t.Fatal(err)
	}
}

// sessionTrusted reports sessions.trusted for a bearer token.
func (h *testHub) sessionTrusted(token string) bool {
	h.t.Helper()
	var trusted bool
	if err := h.st.R.QueryRow(`SELECT trusted FROM sessions WHERE token_hash = ?`, ids.Hash(token)).Scan(&trusted); err != nil {
		h.t.Fatal(err)
	}
	return trusted
}
