// Package platform implements accounts, authentication, devices, pairing,
// settings, admin, WebSocket, push delivery, the sync endpoints, the CLI and
// serving the embedded web app.
//
// OWNER: platform subsystem (see docs/dev/CONTRACT.md).
package platform

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"postern/hub/internal/api"
	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/deps"
	"postern/hub/internal/httpx"
	"postern/hub/internal/lifecycle"
	"postern/hub/internal/webui"
)

// Platform is the platform subsystem. It implements core.Authenticator,
// core.Notifier and core.SettingsReader.
type Platform struct {
	d   *deps.Deps
	cfg *config.Config
	log *slog.Logger
	srv *api.Server

	lock *lifecycle.Lock // exclusive lock on <data>/hub.lock (nil in CLI mode)

	// Background lifetime: cancelled by Close; WebSocket connections and
	// async deliveries derive from it.
	ctx    context.Context
	cancel context.CancelFunc
	bg     sync.WaitGroup

	ws     *wsHub
	limits *limiters

	pairingMu sync.Mutex // pairing.go: orders what devices hear about pairing requests

	touchMu sync.Mutex
	touched map[string]time.Time // session id → last persisted last-seen
	locales deviceLocales

	activityMu   sync.Mutex
	webSeen      map[string]time.Time // user id → last browser-session request (activity.go)
	webPersisted map[string]time.Time // user id → last persisted web activity

	recoveryMu sync.Mutex
	recoveries map[string]recoveryGrant // zeroaccess.go: recovery token → grant

	settingsMu    sync.Mutex
	settingsCache map[string]AccountSettings

	vapidMu      sync.RWMutex
	vapidPublic  string
	vapidPrivate string

	relayMu sync.Mutex
	relay   relayState

	oidcMu       sync.Mutex
	oidcProvider *oidcProvider

	capsMu    sync.Mutex
	extraCaps map[string]bool

	// updating: an update is being installed (AnnounceUpdating).
	updating atomic.Bool

	statusMu   sync.Mutex
	blobCache  cachedSize
	backupBusy sync.Mutex

	hosted *hostedState // hosted mode (Postern+); nil otherwise

	pushSem     chan struct{}
	httpPush    *http.Client
	httpLANPush *http.Client
}

type options struct {
	lock  bool // take the data-dir lock
	vapid bool // ensure Web Push keys exist
}

// New constructs the platform subsystem. It takes an exclusive lock on the
// data directory so two Hubs can never share one.
func New(d *deps.Deps) (*Platform, error) {
	return newPlatform(d, options{lock: true, vapid: true})
}

func newPlatform(d *deps.Deps, o options) (*Platform, error) {
	if d == nil || d.Config == nil || d.Store == nil || d.Vault == nil || d.Changes == nil {
		return nil, errors.New("platform: incomplete dependencies")
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Hooks == nil {
		d.Hooks = &core.Hooks{}
	}
	if d.StartedAt.IsZero() {
		d.StartedAt = time.Now()
	}
	p := &Platform{
		d:             d,
		cfg:           d.Config,
		log:           d.Log.With("subsystem", "platform"),
		ws:            newWSHub(),
		limits:        newLimiters(),
		touched:       map[string]time.Time{},
		webSeen:       map[string]time.Time{},
		webPersisted:  map[string]time.Time{},
		settingsCache: map[string]AccountSettings{},
		extraCaps:     map[string]bool{},
		pushSem:       make(chan struct{}, 16),
		httpPush:      newGuardedClient(d.Config.Dev, false),
		httpLANPush:   newGuardedClient(d.Config.Dev, true),
	}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	if o.lock {
		f, err := lockDataDir(d.Config.DataDir)
		if err != nil {
			p.cancel()
			return nil, err
		}
		p.lock = f
	}
	p.initHosted()
	if o.lock && !p.hostedOn() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		p.announceSetupCode(ctx)
		cancel()
	}
	if o.vapid {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := p.ensureVAPID(ctx)
		cancel()
		if err != nil {
			// Web Push is optional; everything else keeps working.
			p.log.Warn("web push unavailable", "err", err)
		}
	}
	return p, nil
}

// Close stops background work, closes WebSocket connections and releases the
// data-directory lock. It is safe to call more than once.
func (p *Platform) Close() error {
	p.cancel()
	p.ws.closeAll()
	p.bg.Wait()
	if p.lock != nil {
		unlockDataDir(p.lock)
		p.lock = nil
	}
	return nil
}

// RegisterCapabilities lets other subsystems advertise optional features in
// HubInfo.capabilities.
func (p *Platform) RegisterCapabilities(caps ...string) {
	p.capsMu.Lock()
	for _, c := range caps {
		p.extraCaps[c] = true
	}
	p.capsMu.Unlock()
}

// Routes registers the platform's HTTP routes. It must be called after every
// other subsystem's Routes because it registers the web-app catch-all.
func (p *Platform) Routes(s *api.Server) {
	p.srv = s
	pub, authed, admin := api.Public, api.Authed, api.Admin

	// Hub info & setup.
	// While mail.db waits for an unlock (POSTERN_INDEX_LOCK) only what lives in
	// hub.db answers: signing in, devices, pairing, the account and its keys.
	s.IndexGate(p.d.Store.MailOpen, indexFree)
	if p.hostedOn() {
		s.AddGate(p.hostedGate)
		p.hostedRoutes(func(pattern string, h httpx.HandlerFunc) {
			s.HandleHTTP(pattern, pub, p.hostedService(h))
		}, func(pattern string, h httpx.HandlerFunc) {
			s.Handle(pattern, authed, h)
		})
	}
	s.Handle("GET /api/v1/info", pub, p.handleInfo)
	s.Handle("POST /api/v1/setup", pub, p.handleSetup)

	// Sign-in.
	s.Handle("POST /api/v1/auth/login", pub, p.handleLogin)
	s.Handle("POST /api/v1/auth/prelogin", pub, p.handlePrelogin)
	s.Handle("POST /api/v1/auth/recover/begin", pub, p.handleRecoverBegin)
	s.Handle("POST /api/v1/auth/recover/finish", pub, p.handleRecoverFinish)
	s.Handle("POST /api/v1/auth/logout", authed, p.handleLogout)
	s.Handle("GET /api/v1/auth/session", authed, p.handleSession)
	s.Handle("POST /api/v1/auth/passkeys/login/begin", pub, p.handlePasskeyLoginBegin)
	s.Handle("POST /api/v1/auth/passkeys/login/finish", pub, p.handlePasskeyLoginFinish)
	s.Handle("GET /api/v1/auth/oidc/start", pub, p.handleOIDCStart)
	s.Handle("GET /api/v1/auth/oidc/callback", pub, p.handleOIDCCallback)
	s.Handle("POST /api/v1/auth/app-code", authed, p.handleAppCode)
	s.Handle("POST "+AppCodeRedirectPath, authed, p.handleAppCodeRedirect)
	s.FormPost(AppCodeRedirectPath)
	s.Handle("POST /api/v1/auth/app-token", pub, p.handleAppToken)
	s.Handle("GET /api/v1/auth/invites/{code}", pub, p.handleInviteInfo)
	s.Handle("POST /api/v1/auth/register", pub, p.handleRegister)

	// Pairing.
	s.Handle("POST /api/v1/pairing", authed, p.handlePairingCreate)
	s.Handle("POST /api/v1/pairing/claim", pub, p.handlePairingClaim)
	s.Handle("GET /api/v1/pairing/claims/{claimId}", pub, p.handlePairingPoll)
	s.Handle("POST /api/v1/pairing/claims/{claimId}/approve", authed, p.handlePairingApprove)
	s.Handle("POST /api/v1/pairing/claims/{claimId}/deny", authed, p.handlePairingDeny)

	// Account.
	s.Handle("PATCH /api/v1/account", authed, p.handleUpdateAccount)
	s.Handle("DELETE /api/v1/account", authed, p.handleDeleteAccount)
	s.Handle("POST /api/v1/account/password", authed, p.handleChangePassword)
	s.Handle("GET /api/v1/account/encryption", authed, p.handleGetEncryption)
	s.Handle("POST /api/v1/account/encryption", authed, p.handleEnableEncryption)
	s.Handle("POST /api/v1/account/encryption/key", authed, p.handleEncryptionKey)
	s.Handle("POST /api/v1/account/encryption/password", authed, p.handleChangeEncryptionPassword)
	s.Handle("DELETE /api/v1/account/encryption", authed, p.handleDisableEncryption)
	s.Handle("POST /api/v1/account/unlock", authed, p.handleUnlock)
	s.Handle("POST /api/v1/account/totp/setup", authed, p.handleTOTPSetup)
	s.Handle("POST /api/v1/account/totp/enable", authed, p.handleTOTPEnable)
	s.Handle("POST /api/v1/account/totp/disable", authed, p.handleTOTPDisable)
	s.Handle("GET /api/v1/account/passkeys", authed, p.handlePasskeyList)
	s.Handle("POST /api/v1/account/passkeys/register/begin", authed, p.handlePasskeyRegisterBegin)
	s.Handle("POST /api/v1/account/passkeys/register/finish", authed, p.handlePasskeyRegisterFinish)
	s.Handle("DELETE /api/v1/account/passkeys/{id}", authed, p.handlePasskeyDelete)
	s.Handle("GET /api/v1/account/security-events", authed, p.handleSecurityEvents)
	s.Handle("GET /api/v1/account/export", authed, p.handleExport)

	// Devices & push.
	s.Handle("GET /api/v1/devices", authed, p.handleDeviceList)
	s.Handle("PATCH /api/v1/devices/{id}", authed, p.handleDeviceRename)
	s.Handle("DELETE /api/v1/devices/{id}", authed, p.handleDeviceRevoke)
	s.Handle("POST /api/v1/devices/current/push", authed, p.handlePushRegister)
	s.Handle("PUT /api/v1/devices/current/key", authed, p.handleDeviceKey)
	s.Handle("POST /api/v1/devices/current/companions", authed, p.handleCompanionCreate)
	s.Handle("DELETE /api/v1/devices/current/push", authed, p.handlePushUnregister)

	// Settings.
	s.Handle("GET /api/v1/settings", authed, p.handleGetSettings)
	s.Handle("PATCH /api/v1/settings", authed, p.handlePatchSettings)

	// Sync & WebSocket.
	s.Handle("GET /api/v1/sync/bootstrap", authed, p.handleBootstrap)
	s.Handle("GET /api/v1/sync/changes", authed, p.handleChanges)
	s.HandleHTTP("GET /api/v1/ws", pub, http.HandlerFunc(p.handleWS))
	p.registerBootstrap(s)

	// Admin.
	s.Handle("GET /api/v1/admin/status", admin, p.handleAdminStatus)
	s.Handle("PATCH /api/v1/admin/settings", admin, p.handleAdminSettings)
	s.Handle("GET /api/v1/admin/users", admin, p.handleAdminUsers)
	s.Handle("PATCH /api/v1/admin/users/{id}", admin, p.handleAdminUpdateUser)
	s.Handle("DELETE /api/v1/admin/users/{id}", admin, p.handleAdminDeleteUser)
	s.Handle("POST /api/v1/admin/users/{id}/reset-password", admin, p.handleAdminResetPassword)
	s.Handle("GET /api/v1/admin/invites", admin, p.handleAdminInvites)
	s.Handle("POST /api/v1/admin/invites", admin, p.handleAdminCreateInvite)
	s.Handle("DELETE /api/v1/admin/invites/{id}", admin, p.handleAdminDeleteInvite)

	// Liveness probe for containers and load balancers.
	s.HandleHTTP("GET /healthz", pub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("ok\n"))
	}))

	// Web app: catch-all, registered last.
	s.HandleHTTP("GET /", pub, webui.Handler(p.cfg, p.log))
}

// Authenticate, Notify and AccountSetting are implemented in sessions.go,
// push.go and settings.go.
var (
	_ core.Authenticator  = (*Platform)(nil)
	_ core.Notifier       = (*Platform)(nil)
	_ core.SettingsReader = (*Platform)(nil)
)

// internal converts an unexpected error into a 500 *httpx.Error.
func internal(err error) *httpx.Error { return httpx.Internal(err) }

// indexFree reports whether r works while mail.db is locked: it needs only
// hub.db (docs/dev/ZERO-ACCESS.md, phase 3).
func indexFree(r *http.Request) bool {
	p := r.URL.Path
	switch {
	case p == "/api/v1/info", p == "/api/v1/setup", p == "/api/v1/ws", strings.HasPrefix(p, "/api/v1/plus"):
		return true
	case strings.HasPrefix(p, "/api/v1/auth/"):
		return p != "/api/v1/auth/register" // a new user gets settings and a change feed
	case strings.HasPrefix(p, "/api/v1/pairing"), strings.HasPrefix(p, "/api/v1/devices"):
		return true
	case p == "/api/v1/account":
		return r.Method == http.MethodPatch
	case strings.HasPrefix(p, "/api/v1/account/"):
		return p != "/api/v1/account/export"
	}
	return false
}
