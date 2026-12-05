package mail

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/compose"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Offline-first devices (docs/dev/DIRECT-MODE.md §11).
//
// Hub: PUT /api/v1/vault/mailboxes/{id} takes newer credentials a device
// obtained (re-authentication, rotated refresh tokens); MessageSent lets
// compose skip a send another executor already made.
//
// Client mode: Hub-owned writes that the engine queued (mailapi.ErrQueued)
// are applied to the local copy here; while the Hub is away the device runs
// rules (after 2 minutes), new-mail notifications and snooze/follow-up
// reminders itself.

// rulesFallbackAfter is how long the Hub must have been unreachable before a
// device runs rules on new mail itself (§11.3).
const rulesFallbackAfter = 2 * time.Minute

var _ mailapi.SentLookup = (*Service)(nil)

// MessageSent implements mailapi.SentLookup.
func (s *Service) MessageSent(ctx context.Context, userID, messageIDHeader string) bool {
	key := normMsgID(messageIDHeader)
	if key == "" {
		return false
	}
	var x int
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT 1 FROM mail_sent_log WHERE user_id = ? AND lower(message_id_header) = ?`,
		userID, key).Scan(&x); err == nil {
		return true
	}
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT 1 FROM mail_messages WHERE user_id = ? AND mark_key = ? AND draft = 0 LIMIT 1`,
		userID, key).Scan(&x)
	return err == nil
}

// Compose is the compose subsystem (the device engine drives its local outbox).
func (s *Service) Compose() *compose.Service { return s.compose }

// ─── Hub: credential upsync ───

// VaultCredentialsUpdate is protocol VaultCredentialsUpdate.
type VaultCredentialsUpdate struct {
	Password *string       `json:"password"`
	Token    *string       `json:"token"`
	Username *string       `json:"username"`
	IMAP     *ServerConfig `json:"imap"`
	SMTP     *ServerConfig `json:"smtp"`
	OAuth    *struct {
		RefreshToken string `json:"refreshToken"`
	} `json:"oauth"`
	ObtainedAt string `json:"obtainedAt"`
}

// hPutVaultMailbox serves PUT /api/v1/vault/mailboxes/{id}: a device uploads
// credentials it obtained. The newest (obtainedAt) wins; the Hub re-seals
// them, rebuilds its own adapter and emits a mailbox change (status
// "connecting") so every other device re-fetches its vault entry.
func (s *Service) hPutVaultMailbox(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	if !vaultClient(p) {
		return httpx.Forbidden("Mailbox credentials are only available to the desktop and mobile apps.")
	}
	var req VaultCredentialsUpdate
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	obtained, err := store.ParseTime(req.ObtainedAt)
	if err != nil || obtained.IsZero() {
		return httpx.BadRequest("obtainedAt is required")
	}
	ctx := r.Context()
	m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	var prev string
	_ = s.d.Store.R.QueryRowContext(ctx, `SELECT creds_obtained_at FROM mail_mailboxes WHERE id = ?`, m.ID).Scan(&prev)
	if pt, err := store.ParseTime(prev); err == nil && prev != "" && !obtained.After(pt) {
		return httpx.NoContent(w) // older than what the Hub has: keep the newest
	}
	creds, err := s.loadCreds(ctx, p.UserID, m.ID)
	if err != nil {
		return err
	}
	cfg := m.Config
	switch provider.Kind(m.Provider) {
	case provider.KindIMAP:
		if req.Username != nil && strings.TrimSpace(*req.Username) != "" {
			cfg.Username = strings.TrimSpace(*req.Username)
		}
		if req.IMAP != nil {
			if !validServer(req.IMAP) {
				return httpx.BadRequest("Invalid IMAP settings")
			}
			cfg.IMAP = req.IMAP
		}
		if req.SMTP != nil {
			if !validServer(req.SMTP) {
				return httpx.BadRequest("Invalid SMTP settings")
			}
			cfg.SMTP = req.SMTP
		}
		if req.Password != nil && *req.Password != "" {
			creds.Password = *req.Password
		}
	case provider.KindJMAP:
		if req.Token != nil && *req.Token != "" {
			creds.Token = *req.Token
		}
	}
	rotation := req.OAuth != nil && req.OAuth.RefreshToken != "" && req.Password == nil && req.Token == nil &&
		req.Username == nil && req.IMAP == nil && req.SMTP == nil
	if req.OAuth != nil && req.OAuth.RefreshToken != "" {
		creds.OAuth = &oauth2.Token{RefreshToken: req.OAuth.RefreshToken}
	}
	if rotation && m.Status != StatusAuthError {
		// A provider rotated the refresh token on a device: keep the newest,
		// but the Hub's own token source still works, and other devices'
		// older tokens stay valid — no adapter rebuild and no re-fetch storm
		// (every device would rotate again).
		sealed, err := s.d.Vault.SealJSON(ctx, m.UserID, creds, "mailbox-cred:"+m.ID)
		if err != nil {
			return err
		}
		err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE mail_mailboxes SET credentials = ?, creds_obtained_at = ? WHERE id = ?`, sealed, store.FormatTime(obtained), m.ID)
			return err
		})
		if err != nil {
			return err
		}
		return httpx.NoContent(w)
	}
	if err := s.saveCredentials(ctx, m, cfg, creds); err != nil {
		return err
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET creds_obtained_at = ?, status = CASE WHEN paused = 1 THEN status ELSE 'connecting' END
			WHERE id = ?`, store.FormatTime(obtained), m.ID); err != nil {
			return err
		}
		return s.emitMailbox(ctx, tx, p.UserID, m.ID)
	})
	if err != nil {
		return err
	}
	s.securityEvent(ctx, r, p.UserID, "vault_update", m.Email)
	return httpx.NoContent(w)
}

// ─── client mode: queued Hub writes, applied locally ───

// hubDownFor is how long the Hub has been unreachable (client mode; 0 while
// it is reachable or unknown).
func (s *Service) hubDownFor() time.Duration {
	if !s.client() {
		return 0
	}
	if hs, ok := s.opts.Control.(mailapi.HubStatus); ok {
		return hs.HubUnreachableFor()
	}
	return 0
}

// ApplyMarkUpdatesLocal applies mark updates to the local copy (a queued
// POST /marks, client mode) and returns the resulting marks.
func (s *Service) ApplyMarkUpdatesLocal(ctx context.Context, userID string, updates []mailapi.MarkUpdate) ([]mailapi.Mark, error) {
	ups := make([]markUpdate, 0, len(updates))
	for _, u := range updates {
		v, err := validateMarkUpdate(u)
		if err != nil {
			var ce *cmdError
			if errors.As(err, &ce) {
				return nil, httpx.BadRequest("%s", ce.msg)
			}
			return nil, err
		}
		ups = append(ups, v)
	}
	var out []mailapi.Mark
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var err error
		out, err = s.applyMarkUpdates(ctx, tx, userID, ups)
		return err
	})
	return nonNil(out), err
}

// ApplySenderUpdateLocal applies a sender update to the local copy (a
// queued POST /senders, client mode).
func (s *Service) ApplySenderUpdateLocal(ctx context.Context, userID string, u mailapi.SenderUpdate) (mailapi.Sender, error) {
	var out mailapi.Sender
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		r, err := s.applySenderUpdate(ctx, tx, userID, u)
		if err != nil {
			var ce *cmdError
			if errors.As(err, &ce) {
				return httpx.BadRequest("%s", ce.msg)
			}
			return err
		}
		out = r.api()
		return nil
	})
	return out, err
}

// putMarksClient writes mark updates through the Hub (client mode): the
// Hub's answer is mirrored; a queued write is applied locally.
func (s *Service) putMarksClient(ctx context.Context, userID string, ups []markUpdate) error {
	api := make([]mailapi.MarkUpdate, 0, len(ups))
	for _, u := range ups {
		api = append(api, u.api())
	}
	marks, err := s.opts.Control.PutMarks(ctx, api)
	if errors.Is(err, mailapi.ErrQueued) {
		return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := s.applyMarkUpdates(ctx, tx, userID, ups)
			return err
		})
	}
	if err != nil {
		return err
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var keys []string
		for _, mk := range marks {
			m := markFromAPI(mk)
			changed, err := s.replaceMark(ctx, tx, userID, m)
			if err != nil {
				return err
			}
			if changed {
				keys = append(keys, m.Key)
			}
		}
		return s.touchMarkThreads(ctx, tx, userID, keys)
	})
}

// ─── client mode: automation while the Hub is away (§11.3) ───

// processNewMailClient runs on a device engine for newly arrived mail. With
// the Hub reachable nothing happens (the Hub runs rules and notifies). While
// it is away the device notifies itself, and after rulesFallbackAfter it runs
// the mirrored rules (rule actions are idempotent, a later Hub run is harmless).
func (s *Service) processNewMailClient(ctx context.Context, w *worker, msgIDs []string) {
	down := s.hubDownFor()
	if down <= 0 {
		return
	}
	userID := w.userID
	outcomes := map[string]mailapi.RuleOutcome{}
	if down > rulesFallbackAfter && s.automation != nil {
		o, err := s.automation.OnNewMessages(ctx, userID, msgIDs)
		if err != nil {
			s.log.Warn("rules for new mail (Hub unreachable)", "err", err)
		} else if o != nil {
			outcomes = o
		}
		if err := s.applyRuleCategories(ctx, userID, outcomes); err != nil {
			s.log.Warn("rule categories", "err", err)
		}
	}
	s.notifyNewMail(ctx, userID, msgIDs, outcomes)
}

// clientTimersLoop fires snooze and follow-up reminders on a device while the
// Hub is unreachable (the Hub does it otherwise). Display is time-based on
// every engine anyway; this adds the notification, clears the due marks
// locally and queues the same clear for the Hub.
func (s *Service) clientTimersLoop(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if s.hubDownFor() <= 0 {
			continue
		}
		users, err := queryStrings(ctx, s.d.Store.R, `SELECT DISTINCT user_id FROM mail_mailboxes`)
		if err != nil {
			continue
		}
		for _, u := range users {
			s.fireClientTimers(ctx, u)
		}
	}
}

func (s *Service) fireClientTimers(ctx context.Context, userID string) {
	nowS := store.FormatTime(s.nowUTC())
	due, err := s.queryMarks(ctx, s.d.Store.R, `user_id = ? AND ((snoozed_until IS NOT NULL AND snoozed_until <= ?)
		OR (follow_up_at IS NOT NULL AND follow_up_at <= ?))`, userID, nowS, nowS)
	if err != nil || len(due) == 0 {
		return
	}
	var snoozed, follow []string
	for _, m := range due {
		if m.SnoozedUntil != "" && m.SnoozedUntil <= nowS {
			snoozed = append(snoozed, m.Key)
		}
		if m.FollowUpAt != "" && m.FollowUpAt <= nowS {
			follow = append(follow, m.Key)
		}
	}
	// The local wake-ups (clear, bump, notify) run like on the Hub ...
	if len(snoozed) > 0 {
		if err := s.wakeSnoozed(ctx, userID); err != nil {
			s.log.Warn("wake snoozed (Hub unreachable)", "err", err)
		}
	}
	if len(follow) > 0 {
		if err := s.fireFollowUps(ctx, userID); err != nil {
			s.log.Warn("follow-ups (Hub unreachable)", "err", err)
		}
	}
	// ... and the Hub learns about the cleared marks when it is back.
	empty := ""
	var api []mailapi.MarkUpdate
	if len(snoozed) > 0 {
		api = append(api, mailapi.MarkUpdate{MessageIDHeaders: snoozed, SnoozedUntil: &empty})
	}
	if len(follow) > 0 {
		api = append(api, mailapi.MarkUpdate{MessageIDHeaders: follow, FollowUpAt: &empty})
	}
	if _, err := s.opts.Control.PutMarks(ctx, api); err != nil && !errors.Is(err, mailapi.ErrQueued) {
		s.log.Debug("queue cleared marks", "err", err)
	}
}

var _ = core.NotifyMail
