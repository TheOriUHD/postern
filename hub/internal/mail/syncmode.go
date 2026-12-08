package mail

import (
	"context"
	"net/http"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

// Watch mode vs full mode (DIRECT-MODE.md §7). The Hub keeps a full copy of
// a user's mail (all folders, bodies, search) only while the web app needs
// it. Three stages follow a user's last web app use (a browser session), or
// the setting hubMailCopy "always", which pins the first:
//
//  1. full mode, for fullSyncWindow: every folder is synced, bodies are
//     prefetched. This is what the web app shows.
//  2. watch mode, copy kept: each mailbox syncs only its inbox (headers of
//     the last 7 days, no bodies). That is enough for notifications, rules,
//     mute, blocked senders, the Screener, follow-up reply detection and
//     snooze wake-ups. The full copy and the full-mode sync cursor stay as
//     they were, so opening the web app again catches up from that cursor
//     instead of starting a backfill.
//  3. watch mode, copy dropped: once copyRetention (POSTERN_HUB_MAIL_COPY_DAYS)
//     has passed since the last web use, everything outside the recent inbox
//     is pruned. The next web visit backfills again.
//
// Device engines (client mode) always sync fully.
//
// The user's mode is evaluated from the setting and core.ActivityReader; each
// mailbox remembers the mode its sync state belongs to (mail_mailboxes.
// sync_mode) and its worker switches it at the start of a step.

const (
	modeFull  = "full"
	modeWatch = "watch"

	// fullSyncWindow: how long after the last web use the full copy is kept
	// in sync (stage 1).
	fullSyncWindow = 7 * 24 * time.Hour
	// defaultCopyDays is copyRetention without configuration.
	defaultCopyDays = 30
	watchWindow     = 7 * 24 * time.Hour
	modeRecheck     = time.Minute
	modeLoopEvery   = 5 * time.Minute
	pruneBatch      = 2000
)

// copyRetention is how long after a user's last web use the Hub keeps the
// full copy of their mail (POSTERN_HUB_MAIL_COPY_DAYS).
func (s *Service) copyRetention() time.Duration {
	days := defaultCopyDays
	if s.d.Config != nil && s.d.Config.HubMailCopyDays > 0 {
		days = s.d.Config.HubMailCopyDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// fullWindow is stage 1: never longer than the copy is kept at all.
func (s *Service) fullWindow() time.Duration {
	return min(fullSyncWindow, s.copyRetention())
}

// copyExpired reports that the full copy of a user in watch mode has to go
// (stage 3). Unknown activity never deletes anything.
func (s *Service) copyExpired(ctx context.Context, userID string) bool {
	if s.d.Activity == nil {
		return false
	}
	last, err := s.d.Activity.LastWebActivity(ctx, userID)
	if err != nil {
		return false
	}
	// Never used the web app: there is no copy to keep.
	return last.IsZero() || s.nowUTC().Sub(last) >= s.copyRetention()
}

type modeEntry struct {
	mode    string
	checked time.Time
}

// desiredMode decides a user's mode now.
func (s *Service) desiredMode(ctx context.Context, userID string) string {
	if s.client() || s.d.Activity == nil {
		return modeFull
	}
	copyMode := "auto"
	s.accountSetting(ctx, userID, "hubMailCopy", &copyMode)
	if copyMode == "always" {
		return modeFull
	}
	last, err := s.d.Activity.LastWebActivity(ctx, userID)
	if err != nil {
		s.log.Debug("read web activity", "user", userID, "err", err)
		return modeFull
	}
	if !last.IsZero() && s.nowUTC().Sub(last) < s.fullWindow() {
		return modeFull
	}
	return modeWatch
}

// syncMode returns the user's mode (cached for a minute).
func (s *Service) syncMode(ctx context.Context, userID string) string {
	if s.client() || s.d.Activity == nil {
		return modeFull
	}
	now := s.nowUTC()
	s.modeMu.Lock()
	e, ok := s.modes[userID]
	s.modeMu.Unlock()
	if ok && now.Sub(e.checked) < modeRecheck && !now.Before(e.checked) {
		return e.mode
	}
	_, mode := s.evaluateMode(ctx, userID)
	return mode
}

// evaluateMode re-reads the user's mode; changed reports a switch since the
// last evaluation (the user's workers are woken to apply it).
func (s *Service) evaluateMode(ctx context.Context, userID string) (changed bool, mode string) {
	mode = s.desiredMode(ctx, userID)
	s.modeMu.Lock()
	prev, ok := s.modes[userID]
	s.modes[userID] = modeEntry{mode: mode, checked: s.nowUTC()}
	s.modeMu.Unlock()
	changed = ok && prev.mode != mode
	if changed {
		s.log.Info("mail copy mode changed", "user", userID, "mode", mode)
		if mode == modeFull {
			s.startFullCopy(ctx, userID)
		}
		s.wakeUser(ctx, userID)
	}
	return changed, mode
}

// startFullCopy says, at the moment the Hub decides to hold a full copy
// again, that the mailboxes without one are not done: from now on the
// history the Hub intends to hold is everything, and the lists it answers
// cover only the watch window until the backfill ends (backfill-done
// contract, CONTRACT.md). Without this, done stayed true from the watch
// window until the worker's next step applied the switch, and the web app's
// first answers (bootstrap, lists) said "complete" over a week of inbox.
// applyMode makes the same reset when it starts the backfill; a mailbox
// whose full copy was kept catches up from its cursor and stays done.
func (s *Service) startFullCopy(ctx context.Context, userID string) {
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		ids, err := queryStrings(ctx, tx, `SELECT id FROM mail_mailboxes WHERE user_id = ? AND sync_mode = ?
			AND full_sync_state IS NULL AND (backfill_done = 1 OR backfill_progress > 0 OR status = ?)`, userID, modeWatch, StatusLive)
		if err != nil || len(ids) == 0 {
			return err
		}
		now := store.FormatTime(s.nowUTC())
		for _, id := range ids {
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET backfill_done = 0, backfill_progress = 0,
				status = CASE WHEN status IN (?, ?) THEN ? ELSE status END, updated_at = ? WHERE id = ?`,
				StatusLive, StatusConnecting, StatusBackfilling, now, id); err != nil {
				return err
			}
			if err := s.emitMailbox(ctx, tx, userID, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		s.log.Warn("start full copy", "user", userID, "err", err)
	}
}

func (s *Service) wakeUser(ctx context.Context, userID string) {
	ms, err := s.listMailboxRows(ctx, s.d.Store.R, userID)
	if err != nil {
		return
	}
	for _, m := range ms {
		s.getWorker(m.ID, m.UserID).wake()
	}
}

// noteWebActivity re-evaluates a user in watch mode right away when the web
// app makes a request, so the full copy starts filling immediately.
func (s *Service) noteWebActivity(ctx context.Context, userID string) {
	if s.client() || s.d.Activity == nil || userID == "" {
		return
	}
	s.modeMu.Lock()
	e, ok := s.modes[userID]
	s.modeMu.Unlock()
	if ok && e.mode == modeFull {
		return
	}
	s.evaluateMode(ctx, userID)
}

// webActivity wraps a handler so requests of the web and watch apps count as use.
func (s *Service) webActivity(h httpx.HandlerFunc) httpx.HandlerFunc {
	if s.client() {
		return h
	}
	return func(w http.ResponseWriter, r *http.Request) error {
		if p := httpx.PrincipalFrom(r.Context()); p != nil && p.ReadsThroughHub() {
			s.noteWebActivity(r.Context(), p.UserID)
		}
		return h(w, r)
	}
}

// modeLoop re-evaluates every user with mailboxes periodically (web use
// expiring switches back to watch mode).
func (s *Service) modeLoop(ctx context.Context) {
	if s.client() || s.d.Activity == nil {
		return
	}
	t := time.NewTicker(modeLoopEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		users, err := queryStrings(ctx, s.d.Store.R, `SELECT DISTINCT user_id FROM mail_mailboxes`)
		if err != nil {
			continue
		}
		for _, u := range users {
			s.evaluateMode(ctx, u)
		}
	}
}

// applyMode switches a mailbox to mode (caller holds the worker's sem).
//
// To watch mode: the sync starts over for the inbox alone. When the mailbox
// holds a complete full copy, its sync cursor is put aside (full_sync_state)
// for as long as the copy is kept.
//
// To full mode: with that cursor still there (the copy was not pruned) the
// mailbox catches up from it, as after a long pause: it stays "live", nothing
// is fetched twice, the web app shows the copy at once. Without it the sync
// starts over and the backfill restarts (status backfilling, newest first).
func (w *worker) applyMode(ctx context.Context, m *mailboxRow, mode string) error {
	s := w.s
	now := store.FormatTime(s.nowUTC())
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var err error
		switch {
		case mode == modeWatch && m.SyncMode == modeFull && m.BackfillDone && !m.Resyncing && len(m.SyncState) > 0:
			_, err = tx.Exec(`UPDATE mail_mailboxes SET sync_mode = ?, full_sync_state = sync_state, sync_state = NULL, resyncing = 1,
				watch_since = ?, bulk_since = ?, updated_at = ? WHERE id = ?`, mode, now, now, now, m.ID)
		case mode == modeWatch:
			_, err = tx.Exec(`UPDATE mail_mailboxes SET sync_mode = ?, full_sync_state = NULL, sync_state = NULL, resyncing = 1,
				watch_since = ?, bulk_since = ?, updated_at = ? WHERE id = ?`, mode, now, now, now, m.ID)
		case m.FullStateKept:
			s.log.Info("mail copy still here: catching up instead of a new backfill", "mailbox", m.ID)
			_, err = tx.Exec(`UPDATE mail_mailboxes SET sync_mode = ?, sync_state = full_sync_state, full_sync_state = NULL, resyncing = 1,
				watch_since = NULL, bulk_since = ?, updated_at = ? WHERE id = ?`, mode, now, now, m.ID)
		default:
			_, err = tx.Exec(`UPDATE mail_mailboxes SET sync_mode = ?, sync_state = NULL, full_sync_state = NULL, resyncing = 1,
				backfill_done = 0, backfill_progress = 0, watch_since = NULL, bulk_since = ?, updated_at = ? WHERE id = ?`, mode, now, now, m.ID)
		}
		if err != nil {
			return err
		}
		return s.emitMailbox(ctx, tx, m.UserID, m.ID)
	})
}

// inboxRemoteID returns the inbox folder's remote id ("" while unknown).
func (s *Service) inboxRemoteID(ctx context.Context, mailboxID string) string {
	var remote string
	_ = s.d.Store.R.QueryRowContext(ctx, `SELECT remote_id FROM mail_folders WHERE mailbox_id = ? AND role = 'inbox' ORDER BY id LIMIT 1`,
		mailboxID).Scan(&remote)
	return remote
}

// pruneWatch removes what watch mode doesn't keep (anything outside the
// inbox and inbox mail older than the window) except messages with queued
// provider operations. more reports that another batch is left.
func (w *worker) pruneWatch(ctx context.Context) (more bool, err error) {
	s := w.s
	cutoff := store.FormatTime(s.nowUTC().Add(-watchWindow))
	pending, err := s.pendingOpMessages(ctx, w.id)
	if err != nil {
		return false, err
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		more = false
		// The copy is going: its cursor must not be used for a catch-up.
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET full_sync_state = NULL WHERE id = ? AND full_sync_state IS NOT NULL`, w.id); err != nil {
			return err
		}
		msgs, err := s.loadMessagesLite(ctx, tx, `m.mailbox_id = ? AND (m.in_inbox = 0 OR m.received_at < ?) LIMIT ?`,
			w.id, cutoff, pruneBatch+1)
		if err != nil {
			return err
		}
		if len(msgs) > pruneBatch {
			msgs, more = msgs[:pruneBatch], true
		}
		var gone []*msgRow
		for _, m := range msgs {
			if !pending[m.ID] {
				gone = append(gone, m)
			}
		}
		if len(gone) == 0 {
			more = false
			return nil
		}
		if err := s.deleteMessageRows(ctx, tx, w.userID, gone); err != nil {
			return err
		}
		if _, err := s.recomputeThreads(ctx, tx, w.userID, s.threadsOf(gone), s.prefs(ctx, w.userID).Screener); err != nil {
			return err
		}
		return s.emitInvalidate(tx, w.userID, w.id)
	})
	return more, err
}
