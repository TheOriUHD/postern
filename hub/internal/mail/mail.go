// Package mail implements the mail domain (mail-core): mailboxes and OAuth,
// the per-mailbox sync engine and Sink, storage, threading, bodies and
// attachments, sanitizing and the image proxy, search, thread lists and
// counts, commands and the provider action pipeline, the snooze/follow-up
// scheduler, categories, splits, the screener, contacts, identities, spaces,
// tags and notification decisions. It implements mailapi.Core for
// mail/compose and mail/automation and wires both of them in.
package mail

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"postern/hub/internal/mail/bimi"
	"sync"
	"sync/atomic"
	"time"

	"postern/hub/internal/api"
	"postern/hub/internal/deps"
	"postern/hub/internal/mail/automation"
	"postern/hub/internal/mail/compose"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/proxy"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

// Service is the mail subsystem.
type Service struct {
	d         *deps.Deps
	log       *slog.Logger
	providers provider.Registry
	opts      mailapi.Options

	compose    *compose.Service
	automation *automation.Service
	// auto and cmds are the automation hooks (the automation service unless a
	// test replaces them).
	auto mailapi.Automation
	cmds mailapi.CommandHandler
	// noRecount turns off the self-repairing folder recount at the end of a
	// backfill, so a test sees what the triggers alone maintain.
	noRecount bool
	// stopBeforeAnnounce simulates a Hub that stops right after storing new
	// mail (tests only): settleNewMail does nothing.
	stopBeforeAnnounce bool

	signer *proxy.Signer
	proxy  *proxy.Handler
	urlKey []byte // HMAC key for signed attachment URLs

	// Overridable for tests.
	now          func() time.Time
	discover     func(ctx context.Context, email string) (provider.DiscoverResult, error)
	httpClient   *http.Client
	oauthEP      oauthEndpoints
	checkTimeout time.Duration

	mu      sync.Mutex
	workers map[string]*worker
	runCtx  context.Context
	runWG   sync.WaitGroup

	sched   *scheduler
	bodySem chan struct{}

	// Background work that outlives a request (body downloads): bgCtx ends
	// when the service stops (guarded by mu), bgWG waits for it.
	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     bgGroup
	movesMu  sync.Mutex // one runner of the queued moves (crossmove.go)
	// BIMI lookups in progress by domain (brand.go).
	brandMu      sync.Mutex
	brandFlights map[string]bool
	brandLookup  *bimi.Lookup // tests replace the network side
	// Body downloads in progress by user+message (bodies.go).
	flightMu sync.Mutex
	flights  map[string]*bodyFlight
	// Messages handed out before their body was stored (bodies.go, noteBare).
	bareMu    sync.Mutex
	bare      map[string]struct{}
	bareOrder []string
	// Sanitized bodies and decrypted raw messages served recently.
	bodyCache *bodyCache
	// pgpGen counts the OpenPGP keys learned (signatures.go): a cached body
	// whose signature was checked before a new key arrived is checked again.
	pgpGen atomic.Int64

	authMu    sync.Mutex
	authUsual map[string]authName // mailbox id → who signs its sender checks (authresults.go)
	// authServers are names whose sender checks count without a history (tests).
	authServers []string
	// smimeRoots are the trusted S/MIME roots (nil: the system's; tests).
	smimeRoots *x509.CertPool
	// imports are the import jobs (importexport.go).
	imports importJobs

	modeMu sync.Mutex
	modes  map[string]modeEntry // watch/full mode per user (syncmode.go)

	// reactionsHook adds provider reactions (Outlook) to messages
	// (sendextras.go, SetReactionsHook).
	hookMu        sync.Mutex
	reactionsHook ReactionsHook
	// contactKick asks the address-book loop to read a mailbox now (provcontacts.go).
	contactKick chan string
}

var _ mailapi.Core = (*Service)(nil)

// New constructs the mail subsystem in Hub mode.
func New(d *deps.Deps, registry provider.Registry) (*Service, error) {
	return NewWithOptions(d, registry, mailapi.Options{Mode: mailapi.ModeHub})
}

// NewWithOptions constructs the mail subsystem in Hub or client mode
// (DIRECT-MODE.md §2, §9). In client mode (a device engine) it serves only
// mail-plane routes, builds adapters from opts.Credentials, writes Hub-owned
// state through opts.Control and runs no rules, notifications, scheduler or
// send loop; clientmode feeds it control-plane changes via mailapi.Mirror.
func NewWithOptions(d *deps.Deps, registry provider.Registry, opts mailapi.Options) (*Service, error) {
	if opts.Mode == mailapi.ModeClient && (opts.Control == nil || opts.Credentials == nil) {
		return nil, errors.New("mail: client mode needs Control and Credentials")
	}
	log := d.Log
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s := &Service{
		d:            d,
		log:          log.With("subsystem", "mail"),
		providers:    registry,
		opts:         opts,
		now:          time.Now,
		discover:     providers.Discover,
		httpClient:   &http.Client{Timeout: 30 * time.Second},
		oauthEP:      defaultOAuthEndpoints(),
		checkTimeout: 30 * time.Second,
		workers:      map[string]*worker{},
		bodySem:      make(chan struct{}, 3),
		modes:        map[string]modeEntry{},
		flights:      map[string]*bodyFlight{},
		bodyCache:    newBodyCache(),
		contactKick:  make(chan string, 16),
	}
	s.bgCtx, s.bgCancel = context.WithCancel(context.Background())
	s.sched = newScheduler(s.nowUTC)
	s.cleanImportSpool()

	key, err := s.proxyKey(context.Background())
	if err != nil {
		return nil, err
	}
	s.signer, s.urlKey = proxy.NewSigner(key), key
	s.proxy = proxy.New(s.signer, proxy.Options{AllowPrivate: d.Config != nil && d.Config.Dev, Now: func() time.Time { return s.now() }})

	cs, err := compose.New(d, s)
	if err != nil {
		return nil, err
	}
	as, err := automation.New(d, s)
	if err != nil {
		return nil, err
	}
	s.compose, s.automation = cs, as
	s.auto, s.cmds = as, as
	if s.client() {
		cs.SetClientMode(opts.Control)
		as.SetClientMode(opts.Control)
		s.auto = nil // rules run on the Hub (a device runs them only while it is away: processNewMailClient)
	}

	if d.Hooks != nil {
		d.Hooks.OnUserDeleted(s.deleteUser)
	}
	return s, nil
}

// client reports client mode (a device engine).
func (s *Service) client() bool { return s.opts.Mode == mailapi.ModeClient }

// Routes registers the mail HTTP routes (mail-core, compose and automation).
func (s *Service) Routes(srv *api.Server) {
	s.routes(srv)
	s.compose.Routes(srv)
	s.automation.Routes(srv)
}

// Run runs the sync engine, the scheduler and the compose/automation
// background work until ctx is cancelled. Device engines only sync.
func (s *Service) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if st := s.d.Store; st != nil && !st.MailOpen() {
		// mail.db opens when a user with an encryption password unlocks it.
		select {
		case <-st.MailReady():
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	var wg sync.WaitGroup
	errc := make(chan error, 2)
	if s.client() {
		// Device engine: the local outbox (sending from the device) and the
		// reminders it fires while the Hub is away (DIRECT-MODE.md §11).
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := s.compose.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				s.log.Error("mail component stopped", "component", "compose", "err", err)
				errc <- err
			}
		}()
		go func() {
			defer wg.Done()
			s.clientTimersLoop(ctx)
		}()
	} else {
		if err := s.adoptAllSignatures(ctx); err != nil {
			// Not fatal: each person's move is tried again when they are next read.
			s.log.Error("move signatures into the library", "err", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.badgeLoop(ctx)
		}()
		for name, fn := range map[string]func(context.Context) error{
			"compose":    s.compose.Run,
			"automation": s.automation.Run,
		} {
			wg.Add(1)
			go func(name string, fn func(context.Context) error) {
				defer wg.Done()
				if err := fn(ctx); err != nil && !errors.Is(err, context.Canceled) {
					s.log.Error("mail component stopped", "component", name, "err", err)
					errc <- err
				}
			}(name, fn)
		}

		if err := s.loadSchedule(ctx); err != nil {
			s.log.Error("load scheduler", "err", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.sched.run(ctx, s.fireTimer)
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.modeLoop(ctx)
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.outOfOfficeLoop(ctx) // Sieve range edges (outofoffice.go)
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.contactsLoop(ctx) // address books (provcontacts.go)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.maintenanceLoop(ctx)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.reindexLoop(ctx) // attachment text of older mail (reindex.go)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := s.healCopies(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("show mails that share a Message-ID", "err", err)
		}
		s.movesLoop(ctx) // moves into another mailbox (crossmove.go)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.recheckLoop(ctx) // fake-mail checks on recent mail (scamcheck.go)
	}()

	s.mu.Lock()
	s.runCtx = ctx
	s.mu.Unlock()
	// A user whose data was locked (zero-access) syncs again once a device
	// unlocks it.
	if s.d.Vault != nil && !s.client() {
		s.d.Vault.OnUnlock(func(userID string) { s.wakeUser(ctx, userID) })
	}
	if err := s.startAllWorkers(ctx); err != nil {
		s.log.Error("start sync workers", "err", err)
	}

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errc:
	}
	cancel()
	s.stopAllWorkers()
	wg.Wait()
	return runErr
}

// maintenanceLoop prunes old idempotency records, expired OAuth flows and
// dormant threads.
func (s *Service) maintenanceLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.maintenance(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) maintenance(ctx context.Context) {
	now := s.nowUTC()
	_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, _ = tx.Exec(`DELETE FROM mail_commands WHERE created_at < ?`, store.FormatTime(now.Add(-7*24*time.Hour)))
		_, _ = tx.Exec(`DELETE FROM mail_oauth_flows WHERE expires_at < ?`, store.FormatTime(now.Add(-24*time.Hour)))
		_, _ = tx.Exec(`DELETE FROM mail_sent_log WHERE created_at < ?`, store.FormatTime(now.Add(-60*24*time.Hour)))
		_, _ = tx.Exec(`DELETE FROM mail_pending_followups WHERE created_at < ?`, store.FormatTime(now.Add(-30*24*time.Hour)))
		_, _ = tx.Exec(`DELETE FROM mail_threads WHERE message_count = 0 AND draft_count = 0 AND updated_at < ?`,
			store.FormatTime(now.Add(-14*24*time.Hour)))
		return nil
	})
	// Planner statistics follow the data (a no-op while nothing changed much).
	if err := s.d.Store.Optimize(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("refresh query statistics", "err", err)
	}
}

func (s *Service) nowUTC() time.Time { return s.now().UTC() }

// proxyKey loads (or creates) the image proxy HMAC key (kv secret:proxy_key).
func (s *Service) proxyKey(ctx context.Context) ([]byte, error) {
	const name = "proxy_key"
	if v, err := s.d.Store.GetKV(ctx, "secret:"+name); err == nil {
		if b, err := base64.StdEncoding.DecodeString(v); err == nil {
			if key, err := s.d.Vault.OpenHub(b, name); err == nil && len(key) >= 32 {
				return key, nil
			}
		}
		s.log.Warn("image proxy key unreadable; generating a new one")
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	key := vault.NewKey()
	sealed, err := s.d.Vault.SealHub(key, name)
	if err != nil {
		return nil, err
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		return store.SetKV(tx, "secret:"+name, base64.StdEncoding.EncodeToString(sealed))
	})
	return key, err
}

// accountSetting reads a user's account setting into dst (left untouched when
// no settings reader is configured or the key is unknown).
func (s *Service) accountSetting(ctx context.Context, userID, key string, dst any) {
	if s.d.Settings == nil {
		return
	}
	if _, err := s.d.Settings.AccountSetting(ctx, userID, key, dst); err != nil {
		s.log.Debug("read setting", "key", key, "err", err)
	}
}

type quietHours struct {
	Enabled bool   `json:"enabled"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

// userPrefs are the account settings mail-core acts on.
type userPrefs struct {
	RemoteImages string
	Screener     bool
	NotifyMode   string
	QuietHours   quietHours
	// Location is the user's time zone (account setting timeZone; the
	// Hub's when the apps haven't said).
	Location *time.Location
}

func (s *Service) prefs(ctx context.Context, userID string) userPrefs {
	p := userPrefs{RemoteImages: "known", NotifyMode: "all", QuietHours: quietHours{Start: "22:00", End: "07:00"}}
	s.accountSetting(ctx, userID, "remoteImages", &p.RemoteImages)
	s.accountSetting(ctx, userID, "screener", &p.Screener)
	s.accountSetting(ctx, userID, "notifyMode", &p.NotifyMode)
	s.accountSetting(ctx, userID, "quietHours", &p.QuietHours)
	p.Location = time.Local
	var tz string
	s.accountSetting(ctx, userID, "timeZone", &tz)
	if tz != "" && tz != "Local" {
		if loc, err := time.LoadLocation(tz); err == nil {
			p.Location = loc
		}
	}
	return p
}

// Automation is the automation subsystem (rules; used by the
// import-mailmanager command).
func (s *Service) Automation() *automation.Service { return s.automation }
