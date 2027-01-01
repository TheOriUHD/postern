// Package compose implements uploads, drafts, compose prefill & Smart From,
// the outbox (undo send, send later), MIME building, sending and templates.
//
// OWNER: mail-compose. mail-core constructs it with compose.New(d, core),
// mounts Routes and runs Run.
package compose

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"postern/hub/internal/api"
	hubcore "postern/hub/internal/core"
	"postern/hub/internal/deps"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

// Clock abstracts time for the send scheduler (tests use a fake clock).
type Clock interface {
	Now() time.Time
	// Until returns a channel that receives once Now() >= t.
	Until(t time.Time) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) Until(t time.Time) <-chan time.Time {
	return time.After(time.Until(t))
}

// Service is the compose subsystem.
type Service struct {
	d    *deps.Deps
	core mailapi.Core
	log  *slog.Logger

	clock        Clock
	newID        func(prefix string) string
	newMessageID func(domain string) string
	boundary     func(n int) string // nil = random MIME boundaries
	userAgent    string

	sched        *scheduler
	sendTimeout  time.Duration
	maxAttempts  int
	retryBackoff []time.Duration
	sendWorkers  int

	// control is set on device engines (client mode, DIRECT-MODE.md §3):
	// only prefill and Smart From are served locally; drafts, uploads,
	// outbox and templates live on the Hub.
	control mailapi.ControlPlane

	// stop ends the scheduler; copies counts Sent copies still being stored.
	stop   <-chan struct{}
	copies sync.WaitGroup
}

// New constructs the compose subsystem. mail-core passes itself as core.
func New(d *deps.Deps, core mailapi.Core) (*Service, error) {
	log := d.Log
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s := &Service{
		d:            d,
		core:         core,
		log:          log.With("component", "compose"),
		clock:        realClock{},
		newID:        ids.New,
		newMessageID: defaultMessageID,
		userAgent:    version.ProductName + "/" + version.Version,
		sched:        newScheduler(),
		sendTimeout:  3 * time.Minute,
		maxAttempts:  5,
		retryBackoff: []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour},
		sendWorkers:  4,
	}
	if d.Hooks != nil {
		d.Hooks.OnUserDeleted(s.deleteUserData)
	}
	return s, nil
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(c Clock) { s.clock = c }

// SetClientMode switches to device-engine mode: Routes registers only
// /compose/prefill and /compose/identity, forwarding original attachments
// copies them into Hub uploads through control. Run sends the device's own
// outbox (QueueLocal; DIRECT-MODE.md §11.2); drafts, uploads and templates
// live on the Hub.
func (s *Service) SetClientMode(control mailapi.ControlPlane) { s.control = control }

func (s *Service) client() bool { return s.control != nil }

func defaultMessageID(domain string) string {
	return strings.ToLower(ulid.Make().String()) + "@" + domain
}

// Routes registers compose routes and the "templates", "drafts" and "outbox"
// bootstrap keys.
func (s *Service) Routes(srv *api.Server) {
	if s.client() {
		srv.Handle("POST /api/v1/compose/prefill", api.Authed, s.handlePrefill)
		srv.Handle("POST /api/v1/compose/identity", api.Authed, s.handleSuggestIdentity)
		s.messageRoutes(srv)
		srv.Handle("GET /api/v1/smime", api.Authed, s.handleListSMIME)
		return
	}
	s.messageRoutes(srv)
	s.smimeRoutes(srv)
	srv.Handle("POST /api/v1/uploads", api.Authed, s.handleUpload)
	srv.Handle("GET /api/v1/uploads/{id}", api.Authed, s.handleDownload)

	srv.Handle("POST /api/v1/compose/prefill", api.Authed, s.handlePrefill)
	srv.Handle("POST /api/v1/compose/identity", api.Authed, s.handleSuggestIdentity)

	srv.Handle("GET /api/v1/drafts", api.Authed, s.handleListDrafts)
	srv.Handle("POST /api/v1/drafts", api.Authed, s.handleCreateDraft)
	srv.Handle("PUT /api/v1/drafts/{id}", api.Authed, s.handleUpdateDraft)
	srv.Handle("DELETE /api/v1/drafts/{id}", api.Authed, s.handleDeleteDraft)
	srv.Handle("POST /api/v1/drafts/{id}/send", api.Authed, s.handleSend)

	srv.Handle("GET /api/v1/outbox", api.Authed, s.handleListOutbox)
	srv.Handle("POST /api/v1/outbox/adopt", api.Authed, s.handleAdopt)
	srv.Handle("POST /api/v1/outbox/{id}/cancel", api.Authed, s.handleCancel)
	srv.Handle("POST /api/v1/outbox/{id}/send-now", api.Authed, s.handleSendNow)

	srv.Handle("GET /api/v1/templates", api.Authed, s.handleListTemplates)
	srv.Handle("POST /api/v1/templates", api.Authed, s.handleCreateTemplate)
	srv.Handle("PATCH /api/v1/templates/{id}", api.Authed, s.handleUpdateTemplate)
	srv.Handle("DELETE /api/v1/templates/{id}", api.Authed, s.handleDeleteTemplate)
	srv.Handle("POST /api/v1/templates/{id}/use", api.Authed, s.handleUseTemplate)

	srv.AddBootstrap("templates", func(ctx context.Context, p *hubcore.Principal) (any, error) {
		return s.listTemplates(ctx, p.UserID)
	})
	srv.AddBootstrap("drafts", func(ctx context.Context, p *hubcore.Principal) (any, error) {
		return s.listDrafts(ctx, p.UserID)
	})
	srv.AddBootstrap("outbox", func(ctx context.Context, p *hubcore.Principal) (any, error) {
		return s.listOutbox(ctx, p.UserID)
	})
}

// messageRoutes are the mail-plane routes compose serves on every engine:
// they send from the engine's own outbox (a device sends with its own
// adapters, like any send).
func (s *Service) messageRoutes(srv *api.Server) {
	srv.Handle("POST /api/v1/messages/{id}/react", api.Authed, s.handleReact)
	srv.Handle("POST /api/v1/messages/{id}/read-receipt", api.Authed, s.handleReadReceipt)
}

// Run runs the send scheduler (and upload/outbox housekeeping) until ctx is
// cancelled. In-flight sends are allowed to finish before it returns.
func (s *Service) Run(ctx context.Context) error {
	if s.client() {
		go s.keepSMIME(ctx)
	}
	return s.runScheduler(ctx)
}

func (s *Service) uploadsDir(userID string) string {
	return filepath.Join(s.d.Config.BlobDir(), "uploads", userID)
}

// deleteUserData removes every compose row and upload blob of a user.
func (s *Service) deleteUserData(ctx context.Context, userID string) error {
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		for _, q := range []string{
			`DELETE FROM compose_draft_uploads WHERE draft_id IN (SELECT id FROM compose_drafts WHERE user_id = ?)`,
			`DELETE FROM compose_template_uploads WHERE template_id IN (SELECT id FROM compose_templates WHERE user_id = ?)`,
			`DELETE FROM compose_drafts WHERE user_id = ?`,
			`DELETE FROM compose_uploads WHERE user_id = ?`,
			`DELETE FROM compose_outbox WHERE user_id = ?`,
			`DELETE FROM compose_templates WHERE user_id = ?`,
			`DELETE FROM compose_sent_history WHERE user_id = ?`,
			`DELETE FROM smime_certs WHERE user_id = ?`,
		} {
			if _, err := tx.Exec(q, userID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.sched.removeUser(userID)
	if userID != "" && !strings.ContainsAny(userID, `/\.`) {
		_ = os.RemoveAll(s.uploadsDir(userID))
	}
	return nil
}
