package clientmode

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"postern/hub/internal/api"
	"postern/hub/internal/changelog"
	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/deps"
	"postern/hub/internal/edge"
	"postern/hub/internal/mail"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
	"postern/hub/internal/version"
)

// ErrSignedOut means the Hub rejected the device token (revoked, expired or
// invalid). The engine has wiped its data directory.
var ErrSignedOut = errors.New("clientmode: signed out by the Hub")

// Files in the engine data directory.
const (
	dbFile  = "engine.db"
	keyFile = "engine.key"
)

// Options configure an engine.
type Options struct {
	HubURL     string // required: http(s) base URL of the Hub
	HubToken   string // required: the device's Hub bearer token
	DataDir    string // required: engine-private directory (wiped on sign-out)
	Listen     string // default 127.0.0.1:0
	DeviceName string // informational (User-Agent)

	// Config is the base configuration (env-derived; nil = defaults). DataDir,
	// KeyFile and Listen are overridden from the fields above. KeyFile is kept
	// only when it is set and is not the Hub default <data-dir>/hub.key.
	Config *config.Config
	Log    *slog.Logger
	// Registry overrides the provider adapters (tests); nil = providers.Registry().
	Registry provider.Registry
	// Transport overrides the HTTP transport used for Hub calls (tests).
	Transport http.RoundTripper
	// EdgeHeaders are sent on every request to the Hub (a Cloudflare Access
	// service token in front of it; see internal/edge). nil = none.
	EdgeHeaders map[string]string
	// AccountKey (zero-access): the user's account key from the app's secure
	// storage; the engine unlocks the Hub with it after a Hub restart. nil = none.
	AccountKey []byte
	// CacheKey encrypts this device's copy of the mail index (mail.db) when
	// set (32 bytes; the app keeps it in the device's secure storage). nil =
	// a plain file, covered by the device's storage encryption.
	// CachePreviousKeys are keys mail.db may still be encrypted with: a
	// mail.db that opens with one of them is written again under CacheKey
	// (turning the option on or off). One that opens with neither starts
	// empty and is fetched again from the Hub.
	CacheKey          []byte
	CachePreviousKeys [][]byte

	// Offline-first (tests): the clock for Hub-down durations, how often an
	// unreachable Hub is probed (default 15 s), the Microsoft Graph /me URL
	// and autodiscovery used without the Hub.
	Now           func() time.Time
	ProbeInterval time.Duration
	GraphMeURL    string
	Discover      func(ctx context.Context, email string) (provider.DiscoverResult, error)
}

// Engine is a running device mail engine.
type Engine struct {
	opts    Options
	cfg     *config.Config
	log     *slog.Logger
	hubURL  string // as configured, without trailing slash
	hub     *hubClient
	st      *store.Store
	vault   *vault.Vault
	changes *changelog.Log
	deps    *deps.Deps
	mail    *mail.Service
	mirror  mailapi.Mirror
	srv     *api.Server // local routes + mail-core
	psrv    *api.Server // control plane: reverse proxy to the Hub / write-behind
	proxy   http.Handler
	ws      *wsHub
	httpSrv *http.Server
	ln      net.Listener
	url     string

	localToken atomic.Pointer[string]
	principal  atomic.Pointer[core.Principal]

	bootOverrides map[string]api.BootstrapFunc

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	done   chan struct{}

	signedOut atomic.Bool
	errMu     sync.Mutex
	err       error

	kick       chan struct{}
	syncMu     sync.Mutex // serializes Hub bootstrap / changes application
	verifyMu   sync.Mutex
	lastVerify time.Time
	// verifyAfterStart: the start used the cached session without asking
	// the Hub (establishSession); it is verified once serving.
	verifyAfterStart bool

	credMu    sync.Mutex
	sources   map[string]*cachedCreds // mailbox ID → token sources built from the cache
	vaultMu   sync.Mutex              // serializes vault fetches; guards lastVault
	lastVault time.Time
	vaultKick chan struct{}

	hubOnline atomic.Bool
	// hubRestartAt: when the Hub last said it is about to restart (UnixNano).
	hubRestartAt atomic.Int64
	// hubInfoGen counts writes of the mirrored HubInfo from the feed and the
	// bootstrap: an /info answer older than one of them is not stored.
	hubInfoGen atomic.Int64
	ready      atomic.Bool

	notSupportedOnce sync.Once
	synced           chan struct{} // closed after the first successful Hub sync
	syncedOnce       sync.Once

	// Zero-access (unlock.go).
	za unlocker

	// Offline-first (offline.go, DIRECT-MODE.md §11).
	statusMu      sync.Mutex
	downSince     time.Time // when the Hub became unreachable
	lastSyncAt    time.Time
	pendingN      atomic.Int64 // queued Hub writes (client_outbox)
	replayKick    chan struct{}
	wsKick        chan struct{}
	replayMu      sync.Mutex      // one replayer; guards handoffFailed
	handoffFailed map[string]bool // scheduled sends the Hub refused to adopt
	flowsMu       sync.Mutex
	flows         map[string]*localFlow // Microsoft device code flows run by the engine
}

// Start opens (or creates) the engine in opts.DataDir, verifies the Hub
// session, mirrors the control plane and starts serving. It returns once the
// HTTP listener is up. ErrSignedOut means the token was rejected and the data
// directory has been wiped.
func Start(ctx context.Context, opts Options) (*Engine, error) {
	if err := normalizeOptions(&opts); err != nil {
		return nil, err
	}
	e := &Engine{
		opts:      opts,
		hubURL:    opts.HubURL,
		ws:        newWSHub(),
		done:      make(chan struct{}),
		kick:      make(chan struct{}, 1),
		vaultKick: make(chan struct{}, 1),
		sources:   map[string]*cachedCreds{},
		synced:    make(chan struct{}),

		replayKick:    make(chan struct{}, 1),
		wsKick:        make(chan struct{}, 1),
		handoffFailed: map[string]bool{},
		flows:         map[string]*localFlow{},
	}
	e.log = opts.Log
	if e.log == nil {
		e.log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	e.log = e.log.With("subsystem", "engine")
	e.cfg = engineConfig(opts)
	base, _ := url.Parse(opts.HubURL)
	tr := opts.Transport
	if tr == nil {
		tr = newHubTransport()
	}
	if err := edge.Valid(opts.EdgeHeaders); err != nil {
		return nil, fmt.Errorf("engine: %w", err)
	}
	// Always wrapped: also turns a gateway's sign-in redirect into "unreachable".
	tr = edge.Transport(tr, base.Host, opts.EdgeHeaders)
	ua := "Postern-Engine/" + version.Version
	if opts.DeviceName != "" {
		ua += " (" + strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f || r == '(' || r == ')' {
				return -1
			}
			return r
		}, opts.DeviceName) + ")"
	}
	e.hub = &hubClient{base: base, token: opts.HubToken, http: &http.Client{Transport: tr}, ua: ua}
	e.hub.onUnauthorized = func() { e.verifySessionAsync() }
	e.hub.onLocked = e.noteHubLocked
	e.za.kick = make(chan struct{}, 1)
	if len(opts.AccountKey) == 32 {
		e.za.key = append([]byte(nil), opts.AccountKey...)
	}

	e.ctx, e.cancel = context.WithCancel(context.Background())
	abort := func(err error) (*Engine, error) {
		e.cancel()
		if e.st != nil {
			e.st.Close()
		}
		if errors.Is(err, ErrSignedOut) {
			if werr := wipeDir(opts.DataDir); werr != nil {
				e.log.Error("wipe data dir", "err", werr)
			}
		}
		return nil, err
	}
	if err := e.open(ctx); err != nil {
		return abort(err)
	}
	e.loadPendingCount(ctx)
	if err := e.establishSession(ctx); err != nil {
		return abort(err)
	}
	if err := e.build(); err != nil {
		return abort(err)
	}

	ln, err := net.Listen("tcp", opts.Listen)
	if err != nil {
		return abort(fmt.Errorf("listen %s: %w", opts.Listen, err))
	}
	e.ln = ln
	e.url = "http://" + publicAddr(ln.Addr())
	e.httpSrv = &http.Server{
		Handler:           e.rootHandler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(e.log.Handler(), slog.LevelWarn),
		BaseContext:       func(net.Listener) context.Context { return e.ctx },
	}
	if !isLoopbackAddr(ln.Addr()) {
		e.log.Warn("the engine is listening on a non-loopback address; its API is only protected by the local token", "addr", ln.Addr().String())
	}
	e.runBG("http", func(ctx context.Context) error {
		err := e.httpSrv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	})
	e.runBG("mail", e.mail.Run)
	// The Hub bootstrap / changes and vault fetches run in the background: the
	// engine serves its cached mirror meanwhile (fast and offline start).
	e.kickPull()
	e.runBG("hub-link", func(ctx context.Context) error { e.runLink(ctx); return nil })
	e.runBG("replay", func(ctx context.Context) error { e.replayLoop(ctx); return nil })
	e.runBG("unlock", func(ctx context.Context) error { e.unlockLoop(ctx); return nil })
	if e.pendingN.Load() > 0 {
		e.kickReplay()
	}
	e.ready.Store(true)
	if e.verifyAfterStart {
		e.runBG("verify-session", func(ctx context.Context) error { e.verifySession(ctx); return nil })
	}
	go e.lifecycle()
	e.log.Info("engine ready", "url", e.url, "hub", e.hubURL, "online", e.hubOnline.Load())
	return e, nil
}

func normalizeOptions(o *Options) error {
	o.HubURL = strings.TrimRight(strings.TrimSpace(o.HubURL), "/")
	u, err := url.Parse(o.HubURL)
	if o.HubURL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("the Hub URL must be an absolute http(s) URL, got %q", o.HubURL)
	}
	o.HubToken = strings.TrimSpace(o.HubToken)
	if o.HubToken == "" {
		return errors.New("no Hub token (set POSTERN_HUB_TOKEN or --token-file)")
	}
	if strings.ContainsAny(o.HubToken, " \t\r\n") {
		return errors.New("the Hub token must not contain whitespace")
	}
	if strings.TrimSpace(o.DataDir) == "" {
		return errors.New("a data directory is required (--data-dir)")
	}
	abs, err := filepath.Abs(o.DataDir)
	if err != nil {
		return fmt.Errorf("data dir: %w", err)
	}
	o.DataDir = abs
	if o.Listen == "" {
		o.Listen = "127.0.0.1:0"
	}
	return nil
}

// engineConfig derives the engine's configuration from the base config.
func engineConfig(o Options) *config.Config {
	var c config.Config
	if o.Config != nil {
		c = *o.Config
	} else {
		c.LogLevel, c.LogFormat = "info", "text"
		c.MaxUploadMB, c.BodyCacheDays = 25, 30
		c.Microsoft.Tenant = "common"
	}
	hubDefaultKey := filepath.Join(c.DataDir, "hub.key")
	c.DataDir = o.DataDir
	if c.KeyFile == "" || c.KeyFile == hubDefaultKey {
		c.KeyFile = filepath.Join(o.DataDir, keyFile)
	}
	c.Listen = o.Listen
	c.Backup.Interval = 0
	c.Backup.Dir = ""
	c.PublicURL = ""
	c.TLS.Domain, c.TLS.CertFile, c.TLS.KeyFile = "", "", ""
	c.RelayURL = ""
	return &c
}

// open creates the data directory and opens the store, vault and change log.
func (e *Engine) open(ctx context.Context) error {
	dir := e.opts.DataDir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	// Refuse a Hub data directory: the engine wipes its directory on sign-out.
	if _, err := os.Stat(filepath.Join(dir, "hub.db")); err == nil {
		return fmt.Errorf("%s looks like a Hub data directory (hub.db); use a separate --data-dir for the engine", dir)
	}
	st, err := store.Open(ctx, filepath.Join(dir, dbFile), "")
	if err != nil {
		return err
	}
	// The device's own storage encryption covers the engine's mail.db, unless
	// the app asks for it to be encrypted (CacheKey).
	key := e.opts.CacheKey
	if len(key) != 32 {
		key = nil
	}
	rekeyed, reset, err := st.OpenMailRekey(ctx, key, append([][]byte{nil}, e.opts.CachePreviousKeys...)...)
	if err != nil {
		st.Close()
		return err
	}
	switch {
	case rekeyed:
		e.log.Info("the local mail index was written again", "encrypted", key != nil)
	case reset:
		e.log.Warn("the local mail index didn't open with the key given; it starts again from the Hub", "encrypted", key != nil)
	}
	v, err := vault.Open(e.cfg.KeyFile, e.cfg.KeyPassphrase, st)
	if err != nil {
		st.Close()
		return err
	}
	e.st, e.vault, e.changes = st, v, changelog.New(st)
	return nil
}

// establishSession resolves the principal: from the Hub when reachable,
// otherwise from the cached session (offline start).
func (e *Engine) establishSession(ctx context.Context) error {
	cached, hasCached := e.cachedPrincipal(ctx)
	if hasCached && e.cachedTokenHash(ctx) == e.tokenHash() {
		// The session was established with this very token at this Hub: it
		// belongs to the same user and device, so the local copy is theirs.
		// Start at once (D-017); the session is checked right after the
		// start, and a 401 then signs the engine out as usual.
		e.principal.Store(cached)
		e.verifyAfterStart = true
		return e.ensureLocalToken(ctx)
	}
	// With a cached session, do not hold up the start for a slow network: a
	// 401 found later still signs the engine out.
	timeout := 10 * time.Second
	if hasCached {
		timeout = 3 * time.Second
	}
	sctx, cancel := context.WithTimeout(ctx, timeout)
	si, err := e.hub.session(sctx)
	cancel()
	switch {
	case err == nil:
		e.setHubOnline(true)
	case isUnauthorized(err):
		return ErrSignedOut
	case hasCached:
		e.setHubOnline(false)
		e.log.Warn("Hub unreachable; starting offline from the local copy", "err", err)
		e.principal.Store(cached)
		return e.ensureLocalToken(ctx)
	default:
		return fmt.Errorf("cannot reach the Hub at %s (the first start needs it): %w", e.hubURL, err)
	}
	sid, err := si.ids()
	if err != nil {
		return err
	}
	if hasCached && cached.UserID != sid.UserID {
		// Another account: start from scratch.
		e.log.Warn("the Hub token belongs to a different user; discarding the local copy")
		e.st.Close()
		if err := wipeDir(e.opts.DataDir); err != nil {
			return err
		}
		if err := e.open(ctx); err != nil {
			return err
		}
	}
	p := &core.Principal{UserID: sid.UserID, DeviceID: sid.DeviceID, SessionID: "ses_engine", Role: sid.Role, Client: sid.Client}
	if p.Role == "" {
		p.Role = core.RoleMember
	}
	if err := e.saveSession(ctx, p, si); err != nil {
		return err
	}
	e.principal.Store(p)
	if _, ok := e.getState(ctx, stHubInfo); !ok {
		// First start: have the Hub's info (name, capabilities) right away;
		// the full bootstrap follows in the background.
		ictx, icancel := context.WithTimeout(ctx, 5*time.Second)
		e.refreshHubInfo(ictx)
		icancel()
	}
	return e.ensureLocalToken(ctx)
}

type storedPrincipal struct {
	UserID   string `json:"userId"`
	DeviceID string `json:"deviceId"`
	Role     string `json:"role"`
	Client   string `json:"client"`
	// TokenHash identifies the Hub URL and device token the session was
	// confirmed with (tokenHash); "" in sessions saved before it existed.
	TokenHash string `json:"tokenHash,omitempty"`
}

// tokenHash fingerprints the Hub URL and device token (never stored in clear).
func (e *Engine) tokenHash() string {
	sum := sha256.Sum256([]byte("mc-engine-session\x00" + e.hubURL + "\x00" + e.opts.HubToken))
	return hex.EncodeToString(sum[:])
}

func (e *Engine) cachedTokenHash(ctx context.Context) string {
	raw, ok := e.getState(ctx, stPrincipal)
	if !ok {
		return ""
	}
	var sp storedPrincipal
	if json.Unmarshal([]byte(raw), &sp) != nil {
		return ""
	}
	return sp.TokenHash
}

func (e *Engine) cachedPrincipal(ctx context.Context) (*core.Principal, bool) {
	raw, ok := e.getState(ctx, stPrincipal)
	if !ok {
		return nil, false
	}
	var sp storedPrincipal
	if json.Unmarshal([]byte(raw), &sp) != nil || sp.UserID == "" || sp.DeviceID == "" {
		return nil, false
	}
	return &core.Principal{UserID: sp.UserID, DeviceID: sp.DeviceID, SessionID: "ses_engine", Role: sp.Role, Client: sp.Client}, true
}

// saveSession persists the principal, the user and device JSON, and makes
// sure the user has a local data key.
func (e *Engine) saveSession(ctx context.Context, p *core.Principal, si sessionInfo) error {
	sp, _ := json.Marshal(storedPrincipal{UserID: p.UserID, DeviceID: p.DeviceID, Role: p.Role, Client: p.Client, TokenHash: e.tokenHash()})
	var hasKey int
	_ = e.st.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_keys WHERE user_id = ?`, p.UserID).Scan(&hasKey)
	return e.st.Tx(ctx, func(tx *store.Tx) error {
		if hasKey == 0 {
			if err := e.vault.CreateUserKey(tx, p.UserID); err != nil {
				return err
			}
		}
		if err := setState(tx, stPrincipal, string(sp)); err != nil {
			return err
		}
		if err := setState(tx, stHubURL, e.hubURL); err != nil {
			return err
		}
		if err := e.mirrorUpsert(tx, p.UserID, entUser, p.UserID, si.User); err != nil {
			return err
		}
		return e.mirrorUpsert(tx, p.UserID, entDevice, p.DeviceID, si.Device)
	})
}

// ensureLocalToken loads the sealed local token or creates one.
func (e *Engine) ensureLocalToken(ctx context.Context) error {
	if raw, ok := e.getState(ctx, stLocalToken); ok {
		if b, err := base64.StdEncoding.DecodeString(raw); err == nil {
			if tok, err := e.vault.OpenHub(b, aadLocalToken); err == nil && len(tok) >= 32 {
				s := string(tok)
				e.localToken.Store(&s)
				return nil
			}
		}
		e.log.Warn("local token unreadable; generating a new one")
	}
	return e.rotateLocalToken(ctx)
}

// rotateLocalToken replaces the local token (existing clients must re-auth).
func (e *Engine) rotateLocalToken(ctx context.Context) error {
	tok := newLocalToken()
	sealed, err := e.vault.SealHub([]byte(tok), aadLocalToken)
	if err != nil {
		return err
	}
	if err := e.st.Tx(ctx, func(tx *store.Tx) error {
		return setState(tx, stLocalToken, base64.StdEncoding.EncodeToString(sealed))
	}); err != nil {
		return err
	}
	e.localToken.Store(&tok)
	return nil
}

// build constructs deps, mail-core and both API servers.
func (e *Engine) build() error {
	e.deps = &deps.Deps{
		Config:    e.cfg,
		Log:       e.opts.Log,
		Store:     e.st,
		Vault:     e.vault,
		Changes:   e.changes,
		Hooks:     &core.Hooks{},
		StartedAt: time.Now(),
		Auth:      &localAuth{e: e},
		Notifier:  localNotifier{e: e},
		Settings:  &mirrorSettings{e: e},
	}
	if e.deps.Log == nil {
		e.deps.Log = e.log
	}
	reg := e.opts.Registry
	if reg == nil {
		reg = providers.Registry()
	}
	m, err := mail.NewWithOptions(e.deps, reg, mailapi.Options{Mode: mailapi.ModeClient, Control: e, Credentials: e})
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	e.mail, e.mirror = m, m
	m.SetImageUpstream(e.imageViaHub)

	e.srv = api.New(e.cfg, e.log, e.deps.Auth)
	m.Routes(e.srv) // mail-core first, then the engine's routes; the web UI last
	e.localRoutes(e.srv)

	e.proxy = e.newProxy()
	e.psrv = api.New(e.cfg, e.log, e.deps.Auth)
	e.psrv.HandleHTTP("/api/", api.Authed, http.HandlerFunc(e.serveControl))
	return nil
}

func (e *Engine) runBG(name string, fn func(context.Context) error) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		if err := fn(e.ctx); err != nil && !errors.Is(err, context.Canceled) {
			e.log.Error("engine component stopped", "component", name, "err", err)
			e.fail(fmt.Errorf("%s: %w", name, err))
		}
	}()
}

func (e *Engine) fail(err error) {
	e.errMu.Lock()
	if e.err == nil {
		e.err = err
	}
	e.errMu.Unlock()
	e.cancel()
}

// lifecycle waits for the engine to stop, then shuts everything down and,
// after a sign-out, wipes the data directory.
func (e *Engine) lifecycle() {
	<-e.ctx.Done()
	e.ready.Store(false)
	shCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	_ = e.httpSrv.Shutdown(shCtx)
	cancel()
	e.ws.closeAll()
	e.wg.Wait()
	if err := e.st.Close(); err != nil {
		e.log.Warn("close store", "err", err)
	}
	if e.signedOut.Load() {
		if err := wipeDir(e.opts.DataDir); err != nil {
			e.log.Error("wipe data dir after sign-out", "err", err)
		} else {
			e.log.Info("signed out: local data wiped")
		}
	}
	close(e.done)
}

// URL is the engine's base URL (http://127.0.0.1:PORT).
func (e *Engine) URL() string { return e.url }

// Token is the local token clients use (Authorization: Bearer).
func (e *Engine) Token() string {
	if p := e.localToken.Load(); p != nil {
		return *p
	}
	return ""
}

// Done is closed once the engine has fully stopped (and wiped its data after
// a sign-out).
func (e *Engine) Done() <-chan struct{} { return e.done }

// SignedOut reports whether the engine stopped because the Hub rejected the
// device token.
func (e *Engine) SignedOut() bool { return e.signedOut.Load() }

// Err is the error that stopped the engine (nil for a normal stop or sign-out).
func (e *Engine) Err() error {
	e.errMu.Lock()
	defer e.errMu.Unlock()
	return e.err
}

// Synced is closed once the engine has completed a Hub sync since it started.
func (e *Engine) Synced() <-chan struct{} { return e.synced }

// Running reports whether the engine is serving.
func (e *Engine) Running() bool { return e.ready.Load() }

// HubOnline reports whether the last Hub call succeeded.
func (e *Engine) HubOnline() bool { return e.hubOnline.Load() }

// Stop stops the engine and waits until it has shut down.
func (e *Engine) Stop() {
	e.cancel()
	<-e.done
}

// signOut stops the engine after the Hub rejected the device token. The data
// directory is wiped once everything is closed.
func (e *Engine) signOut(reason string) {
	if !e.signedOut.CompareAndSwap(false, true) {
		return
	}
	e.log.Warn("signed out by the Hub; stopping and wiping local data", "reason", reason)
	e.localToken.Store(new(string)) // reject every local request from now on
	e.ws.revokeAll()
	e.cancel()
}

// verifySession asks the Hub whether the device session is still valid and
// signs out on 401. Network errors leave the engine running.
func (e *Engine) verifySession(ctx context.Context) {
	e.verifyMu.Lock()
	defer e.verifyMu.Unlock()
	if e.signedOut.Load() || time.Since(e.lastVerify) < 2*time.Second {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	si, err := e.hub.session(ctx)
	if isUnauthorized(err) {
		e.signOut("the Hub rejected the device token")
		return
	}
	if err != nil {
		return
	}
	e.lastVerify = time.Now() // only successful checks throttle the next one
	e.setHubOnline(true)
	if sid, err := si.ids(); err == nil {
		if p := e.principal.Load(); p != nil && p.Role != sid.Role && sid.Role != "" {
			np := *p
			np.Role = sid.Role
			e.principal.Store(&np)
		}
	}
}

// verifySessionAsync is triggered by 401s from Hub calls once the engine is
// serving (during Start, 401s are handled synchronously).
func (e *Engine) verifySessionAsync() {
	if e.signedOut.Load() || !e.ready.Load() {
		return
	}
	go e.verifySession(e.ctx)
}

// kickPull schedules a Hub changes pull.
func (e *Engine) kickPull() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// wipeDir removes everything inside dir (the directory itself stays) except
// the engine's lock file.
func wipeDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, ent := range entries {
		if ent.Name() == engineLock {
			continue // held by this process (`hub engine`); removing it would let a second one in
		}
		if err := os.RemoveAll(filepath.Join(dir, ent.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// publicAddr turns a listener address into a host:port clients can reach.
func publicAddr(a net.Addr) string {
	ta, ok := a.(*net.TCPAddr)
	if !ok {
		return a.String()
	}
	if ta.IP == nil || ta.IP.IsUnspecified() {
		return net.JoinHostPort("127.0.0.1", fmt.Sprint(ta.Port))
	}
	return net.JoinHostPort(ta.IP.String(), fmt.Sprint(ta.Port))
}

func isLoopbackAddr(a net.Addr) bool {
	ta, ok := a.(*net.TCPAddr)
	return ok && ta.IP != nil && ta.IP.IsLoopback()
}

// ─── client_state ───

const (
	stPrincipal = "principal"
	stHubURL    = "hubUrl"
	stHubCursor = "hubCursor"
	stHubInfo   = "hubInfo"
	// stSignatureLibrary: a snapshot was taken by an engine that knows the
	// signature library (an older one skipped its changes).
	stSignatureLibrary = "signatureLibrary"
	stLocalToken       = "localToken"

	aadLocalToken = "engine-local-token"
)

func (e *Engine) getState(ctx context.Context, key string) (string, bool) {
	var v string
	err := e.st.R.QueryRowContext(ctx, `SELECT value FROM client_state WHERE key = ?`, key).Scan(&v)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			e.log.Debug("read engine state", "key", key, "err", err)
		}
		return "", false
	}
	return v, true
}

func setState(tx *store.Tx, key, value string) error {
	_, err := tx.Exec(`INSERT INTO client_state(key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, value, store.Now())
	return err
}
