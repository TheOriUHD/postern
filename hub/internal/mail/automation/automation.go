// Package automation implements rules (CRUD, test, apply, evaluation of new
// mail), one-click unsubscribe, calendar invite replies and AI assist.
//
// OWNER: mail-compose. mail-core constructs it with automation.New(d, core),
// mounts Routes, runs Run, calls OnNewMessages for newly arrived mail and
// routes the "thread.unsubscribe" and "invite.respond" commands to
// HandleCommand.
package automation

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"postern/hub/internal/api"
	hubcore "postern/hub/internal/core"
	"postern/hub/internal/deps"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

// Service is the automation subsystem. It implements mailapi.Automation and
// mailapi.CommandHandler.
type Service struct {
	d    *deps.Deps
	core mailapi.Core
	log  *slog.Logger

	now          func() time.Time
	newID        func(prefix string) string
	newMessageID func(domain string) string
	userAgent    string

	// unsubscribeClient performs RFC 8058 one-click POSTs (SSRF-guarded).
	unsubscribeClient *http.Client
	// aiClient talks to the configured AI provider, aiPublic for users who may
	// not reach into the Hub's own network (aiMayUseLAN).
	aiClient, aiPublic *http.Client
	// anthropicBaseURL is the Messages API origin (overridable in tests).
	anthropicBaseURL string

	// control is set on device engines (client mode, DIRECT-MODE.md §3):
	// rules test/apply and AI run against local mail, rule definitions and
	// the AI provider stay on the Hub.
	control mailapi.ControlPlane

	// Rule executor (engine.go): step runners, compiled matchers, the
	// per-user time zone and the deferred body pass.
	rulesMu    sync.Mutex
	rulesCache map[string][]mailapi.Rule // userID → enabled rules (Hub)
	rulesGen   map[string]uint64
	stepMu     sync.RWMutex
	steps      map[string]StepRunner
	cacheMu    sync.Mutex
	ruleCache  map[string]cacheEntry
	tzMu       sync.Mutex
	tzCache    map[string]*time.Location
	pendingCh  chan struct{}
	// observeActivity sees every evaluated batch (tests).
	observeActivity func(b *evalBatch)
	// RestoreCustody undoes an action that kept a custody copy (installed
	// by New: restoreCustodyHook).
	RestoreCustody func(ctx context.Context, userID, custodyID string) error
	// RaiseAlert reports a condition the user should know about (sending
	// paused by a limit or the breaker, a queue item that needs attention,
	// a mailbox that needs sign-in while rule mail waits). A no-op until a
	// later phase connects alert channels.
	RaiseAlert func(ctx context.Context, userID, kind string, detail AlertDetail)

	// rm is the rule mail worker (rulemail.go).
	rm ruleMailState
	// jobs is the worker of webhooks, rule notifications and alert channel
	// deliveries (jobs.go); hookClient is its guarded HTTP client.
	jobs       jobState
	screen     screenState // AI screening of new mail (screen.go)
	jobHooks   JobHooks
	hookMu     sync.Mutex
	hookPol    hookPolicy
	hookClient *http.Client
}

var (
	_ mailapi.Automation     = (*Service)(nil)
	_ mailapi.CommandHandler = (*Service)(nil)
)

// New constructs the automation subsystem. mail-core passes itself as core.
func New(d *deps.Deps, core mailapi.Core) (*Service, error) {
	log := d.Log
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	dev := d.Config != nil && d.Config.Dev
	s := &Service{
		d:                 d,
		core:              core,
		log:               log.With("component", "automation"),
		now:               time.Now,
		newID:             ids.New,
		newMessageID:      func(domain string) string { return toLowerULID() + "@" + domain },
		userAgent:         version.ProductName + "/" + version.Version,
		unsubscribeClient: NewGuardedClient(dev, 15*time.Second),
		aiClient:          newAIClient(dev),
		aiPublic:          NewGuardedClient(dev, 90*time.Second),
		anthropicBaseURL:  "https://api.anthropic.com",
		steps:             map[string]StepRunner{},
		rulesCache:        map[string][]mailapi.Rule{},
		rulesGen:          map[string]uint64{},
		ruleCache:         map[string]cacheEntry{},
		tzCache:           map[string]*time.Location{},
		pendingCh:         make(chan struct{}, 1),
		rm:                newRuleMailState(),
		jobs:              newJobState(),
		screen:            newScreenState(),
	}
	s.RaiseAlert = s.RecordAlert
	s.SetHookPolicy(d.Config != nil && d.Config.RulesAllowLAN, dev)
	s.RestoreCustody = s.restoreCustodyHook
	s.registerBuiltinSteps()
	s.registerRuleMailSteps()
	s.registerJobSteps()
	if d.Hooks != nil {
		d.Hooks.OnUserDeleted(s.deleteUserData)
	}
	return s, nil
}

func toLowerULID() string {
	b := []byte(ulid.Make().String())
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// SetClientMode switches to device-engine mode: Routes registers only
// /rules/test, /rules/{id}/apply and the AI requests (rule CRUD and
// AI config are proxied to the Hub by clientmode), AI requests are sent to
// the Hub with the locally collected thread text. Rules run on the Hub;
// mail-core calls OnNewMessages on a device only while the Hub has been
// unreachable for a while (DIRECT-MODE.md §11.3), with the rules mirrored
// from the Hub (mailapi.RulesSource) and without recording match counts.
func (s *Service) SetClientMode(control mailapi.ControlPlane) { s.control = control }

func (s *Service) client() bool { return s.control != nil }

// Routes registers rules and AI routes and the "rules" bootstrap key.
func (s *Service) Routes(srv *api.Server) {
	s.inviteRoutes(srv) // invite_calendar.go (every engine)
	if s.client() {
		srv.Handle("POST /api/v1/rules/test", api.Authed, s.handleTestRule)
		srv.Handle("POST /api/v1/rules/{id}/apply", api.Authed, s.handleApplyRule)
		srv.Handle("POST /api/v1/rules/{id}/run", api.Authed, s.handleRunRule)
		srv.Handle("POST /api/v1/ai/summarize", api.Authed, s.handleSummarize)
		srv.Handle("POST /api/v1/ai/draft", api.Authed, s.handleAIDraft)
		srv.Handle("POST /api/v1/ai/translate", api.Authed, s.handleTranslate)
		srv.Handle("POST /api/v1/ai/check", api.Authed, s.handleAICheck)
		return
	}
	srv.Handle("GET /api/v1/rules", api.Authed, s.handleListRules)
	srv.Handle("POST /api/v1/rules", api.Authed, s.handleCreateRule)
	srv.Handle("POST /api/v1/rules/test", api.Authed, s.handleTestRule)
	srv.Handle("PATCH /api/v1/rules/{id}", api.Authed, s.handleUpdateRule)
	srv.Handle("DELETE /api/v1/rules/{id}", api.Authed, s.handleDeleteRule)
	srv.Handle("POST /api/v1/rules/{id}/apply", api.Authed, s.handleApplyRule)
	srv.Handle("POST /api/v1/rules/{id}/run", api.Authed, s.handleRunRule)
	srv.Handle("POST /api/v1/rules/import", api.Authed, s.handleImportRules)
	srv.Handle("GET /api/v1/rules/activity", api.Authed, s.handleListActivity)
	srv.Handle("POST /api/v1/rules/activity/{id}/undo", api.Authed, s.handleUndoActivity)
	srv.Handle("GET /api/v1/rules/settings", api.Authed, s.handleGetRuleSettings)
	srv.Handle("PUT /api/v1/rules/settings", api.Authed, s.handlePutRuleSettings)
	srv.Handle("GET /api/v1/rules/captured", api.Authed, s.handleListCaptured)
	srv.Handle("GET /api/v1/rules/captured/{id}", api.Authed, s.handleGetCaptured)
	srv.Handle("GET /api/v1/rules/captured/{id}/eml", api.Authed, s.handleCapturedEML)
	srv.Handle("POST /api/v1/rules/captured/{id}/restore", api.Authed, s.handleRestoreCaptured)
	srv.Handle("DELETE /api/v1/rules/captured/{id}", api.Authed, s.handleDeleteCaptured)
	srv.Handle("GET /api/v1/rules/queue", api.Authed, s.handleListQueue)
	srv.Handle("GET /api/v1/rules/queue/{id}/eml", api.Authed, s.handleQueueEML)
	srv.Handle("POST /api/v1/rules/queue/{id}/retry", api.Authed, s.handleRetryQueue)
	srv.Handle("POST /api/v1/rules/queue/{id}/recipients", api.Authed, s.handleQueueRecipients)
	srv.Handle("POST /api/v1/rules/queue/{id}/restore", api.Authed, s.handleQueueRestore)
	srv.Handle("GET /api/v1/alerts", api.Authed, s.handleListAlerts)
	srv.Handle("POST /api/v1/alerts/{id}/dismiss", api.Authed, s.handleDismissAlert)
	srv.Handle("GET /api/v1/alerts/channels", api.Authed, s.handleGetChannels)
	srv.Handle("PUT /api/v1/alerts/channels", api.Authed, s.handlePutChannels)
	srv.Handle("POST /api/v1/alerts/channels/test", api.Authed, s.handleTestChannel)

	srv.Handle("GET /api/v1/ai/config", api.Authed, s.handleGetAIConfig)
	srv.Handle("PUT /api/v1/ai/config", api.Authed, s.handlePutAIConfig)
	srv.Handle("POST /api/v1/ai/summarize", api.Authed, s.handleSummarize)
	srv.Handle("POST /api/v1/ai/draft", api.Authed, s.handleAIDraft)
	srv.Handle("POST /api/v1/ai/translate", api.Authed, s.handleTranslate)
	srv.Handle("POST /api/v1/ai/check", api.Authed, s.handleAICheck)

	srv.AddBootstrap("rules", func(ctx context.Context, p *hubcore.Principal) (any, error) {
		return s.listRules(ctx, p.UserID)
	})
}

// Run runs background work until ctx is cancelled: the deferred body pass
// of rules (rule_pending, resumed after a restart), activity retention and
// the rule mail worker (custody, removal, sending; resumed after a restart)
// and the sweep for rules with an age in their query (age.go).
func (s *Service) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	wg.Add(5)
	go func() {
		defer wg.Done()
		s.runScreenLoop(ctx)
	}()
	go func() {
		defer wg.Done()
		s.runRuleMailLoop(ctx)
	}()
	go func() {
		defer wg.Done()
		s.runAgeLoop(ctx)
	}()
	go func() {
		defer wg.Done()
		s.runTriggerLoop(ctx) // periodic and send rules (triggers.go)
	}()
	go func() {
		defer wg.Done()
		s.runJobsLoop(ctx)
	}()
	s.runPendingLoop(ctx)
	wg.Wait()
	return nil
}

// HandleCommand implements mailapi.CommandHandler for "thread.unsubscribe"
// and "invite.respond". Errors are *httpx.Error values carrying a protocol
// error code.
func (s *Service) HandleCommand(ctx context.Context, userID string, cmd mailapi.Command) (any, error) {
	switch cmd.Type {
	case "thread.unsubscribe":
		return s.unsubscribe(ctx, userID, cmd.ThreadID)
	case "invite.respond":
		return s.respondInvite(ctx, userID, cmd)
	case "invite.propose":
		return s.proposeInvite(ctx, userID, cmd)
	case "invite.removeEvent":
		return s.removeInviteEvent(ctx, userID, cmd)
	default:
		return nil, httpx.BadRequest("Unsupported command type %q", cmd.Type)
	}
}

func (s *Service) deleteUserData(ctx context.Context, userID string) error {
	defer s.invalidateRules(userID)
	defer func() { _ = os.RemoveAll(filepath.Join(s.blobDir(), "custody", userID)) }()
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		for _, q := range []string{
			`DELETE FROM mail_custody WHERE user_id = ?`,
			`DELETE FROM rule_outbound WHERE user_id = ?`,
			`DELETE FROM rule_send_pause WHERE user_id = ?`,
			`DELETE FROM rule_bounce_checks WHERE user_id = ?`,
			`DELETE FROM automation_rules WHERE user_id = ?`,
			`DELETE FROM rule_activity WHERE user_id = ?`,
			`DELETE FROM rule_pending WHERE user_id = ?`,
			`DELETE FROM rule_settings WHERE user_id = ?`,
			`DELETE FROM rule_jobs WHERE user_id = ?`,
			`DELETE FROM rule_alerts WHERE user_id = ?`,
			`DELETE FROM rule_alert_channels WHERE user_id = ?`,
			`DELETE FROM rule_trigger_state WHERE user_id = ?`,
		} {
			if _, err := tx.Exec(q, userID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`DELETE FROM automation_ai_config WHERE user_id = ?`, userID)
		return err
	})
}
