package automation

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

// The deferred body pass: rules that need the message body are finished
// here, off the new-mail path (engine.go). Rows live in rule_pending until
// the evaluation is committed, so a crash or restart resumes them.

const (
	pendingBatch       = 50
	pendingTick        = 30 * time.Second
	pendingMaxAttempts = 10
	pruneEvery         = time.Hour
)

// pendingBackoff is the wait after a failed attempt (body not fetchable:
// provider offline, mailbox needs sign-in, …). After pendingMaxAttempts
// (about two days) the rules are recorded as failed and the row dropped.
var pendingBackoff = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour,
	3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 12 * time.Hour}

func (s *Service) kickPending() {
	select {
	case s.pendingCh <- struct{}{}:
	default:
	}
}

func (s *Service) runPendingLoop(ctx context.Context) {
	tick := time.NewTicker(pendingTick)
	defer tick.Stop()
	lastPrune := time.Time{}
	for {
		s.runPending(ctx)
		if time.Since(lastPrune) > pruneEvery {
			lastPrune = time.Now()
			s.pruneActivity(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.pendingCh:
		case <-tick.C:
		}
	}
}

type pendingItem struct {
	messageID, userID string
	ruleIDs           []string
	attempts          int
}

// runPending finishes due rule_pending rows (all of them, in batches).
func (s *Service) runPending(ctx context.Context) {
	for ctx.Err() == nil {
		rows, err := s.d.Store.R.QueryContext(ctx, `SELECT message_id, user_id, rule_ids, attempts FROM rule_pending
			WHERE next_attempt_at <= ? ORDER BY next_attempt_at LIMIT ?`, store.FormatTime(s.now()), pendingBatch)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("rules: pending", "err", err)
			}
			return
		}
		var items []pendingItem
		for rows.Next() {
			var it pendingItem
			var ids string
			if err := rows.Scan(&it.messageID, &it.userID, &ids, &it.attempts); err == nil {
				_ = json.Unmarshal([]byte(ids), &it.ruleIDs)
				items = append(items, it)
			}
		}
		rows.Close()
		if len(items) == 0 {
			return
		}
		for _, it := range items {
			s.finishPending(ctx, it)
		}
		if len(items) < pendingBatch {
			return
		}
	}
}

func (s *Service) dropPending(tx *store.Tx, messageID string) error {
	_, err := tx.Exec(`DELETE FROM rule_pending WHERE message_id = ?`, messageID)
	return err
}

// finishPending loads the body and evaluates the deferred rules.
func (s *Service) finishPending(ctx context.Context, it pendingItem) {
	drop := func() {
		if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error { return s.dropPending(tx, it.messageID) }); err != nil {
			s.log.Warn("rules: drop pending", "err", err)
		}
	}
	rms, err := s.core.RuleMessages(ctx, it.userID, []string{it.messageID})
	if err != nil {
		s.retryPending(ctx, it, err)
		return
	}
	if len(rms) == 0 {
		drop() // the message is gone
		return
	}
	content, err := s.core.MessageContent(ctx, it.userID, it.messageID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			drop()
			return
		}
		s.retryPending(ctx, it, err)
		return
	}
	all, err := s.enabledRules(ctx, it.userID)
	if err != nil {
		s.retryPending(ctx, it, err)
		return
	}
	rules := sortedRuleIDs(all, it.ruleIDs) // deleted or disabled rules drop out
	b := s.newBatch(it.userID)
	b.late = true
	if len(rules) > 0 {
		s.evalMessage(ctx, b, s.compileRules(rules), &rms[0], s.location(ctx, it.userID), evalOpts{content: content, final: true})
	}
	b.pending = nil
	s.commit(ctx, b, func(tx *store.Tx) error { return s.dropPending(tx, it.messageID) })
}

func (s *Service) retryPending(ctx context.Context, it pendingItem, cause error) {
	if ctx.Err() != nil {
		return
	}
	if errors.Is(cause, vault.ErrLocked) {
		// Zero-access: wait for a device to unlock the user's data, without
		// using up an attempt.
		err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE rule_pending SET next_attempt_at = ?, last_error = ? WHERE message_id = ?`,
				store.FormatTime(s.now().Add(time.Minute)), clip(cause.Error(), 500), it.messageID)
			return err
		})
		if err != nil {
			s.log.Warn("rules: reschedule pending", "err", err)
		}
		return
	}
	it.attempts++
	if it.attempts >= pendingMaxAttempts {
		s.log.Warn("rules: giving up on a message whose body could not be loaded", "message", it.messageID, "err", cause)
		s.failPending(ctx, it, cause)
		return
	}
	wait := pendingBackoff[min(it.attempts-1, len(pendingBackoff)-1)]
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE rule_pending SET attempts = ?, next_attempt_at = ?, last_error = ? WHERE message_id = ?`,
			it.attempts, store.FormatTime(s.now().Add(wait)), clip(cause.Error(), 500), it.messageID)
		return err
	})
	if err != nil {
		s.log.Warn("rules: reschedule pending", "err", err)
	}
}

// failPending records the undecided rules as failed and drops the row.
func (s *Service) failPending(ctx context.Context, it pendingItem, cause error) {
	all, _ := s.enabledRules(ctx, it.userID)
	rules := sortedRuleIDs(all, it.ruleIDs)
	rms, _ := s.core.RuleMessages(ctx, it.userID, []string{it.messageID})
	b := s.newBatch(it.userID)
	for i := range rules {
		r := &rules[i]
		rm := &mailapi.RuleMessage{Message: mailapi.Message{ID: it.messageID}}
		if len(rms) > 0 {
			rm = &rms[0]
		}
		e := s.entry(b, r, rm, "match", "match", "Check the rule's conditions")
		e.row.Outcome, e.row.Detail = mailapi.OutcomeFailed, "The message body could not be loaded: "+cause.Error()
	}
	s.commit(ctx, b, func(tx *store.Tx) error { return s.dropPending(tx, it.messageID) })
}

// pruneActivity deletes activity older than each user's retention.
func (s *Service) pruneActivity(ctx context.Context) {
	def := mailapi.DefaultRuleSettings().ActivityRetentionDays
	custom := map[string]int{}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT user_id, settings FROM rule_settings`)
	if err == nil {
		for rows.Next() {
			var uid, raw string
			if rows.Scan(&uid, &raw) == nil {
				st := mailapi.DefaultRuleSettings()
				if json.Unmarshal([]byte(raw), &st) == nil && st.ActivityRetentionDays > 0 && st.ActivityRetentionDays != def {
					custom[uid] = st.ActivityRetentionDays
				}
			}
		}
		rows.Close()
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		q, args := `DELETE FROM rule_activity WHERE created_at < ?`, []any{store.FormatTime(s.now().AddDate(0, 0, -def))}
		if len(custom) > 0 {
			q += ` AND user_id NOT IN (` + placeholders(len(custom)) + `)`
			args = append(args, keys(custom)...)
		}
		if _, err := tx.Exec(q, args...); err != nil {
			return err
		}
		for uid, days := range custom {
			if _, err := tx.Exec(`DELETE FROM rule_activity WHERE user_id = ? AND created_at < ?`, uid,
				store.FormatTime(s.now().AddDate(0, 0, -days))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		s.log.Warn("rules: prune activity", "err", err)
	}
}

func placeholders(n int) string {
	b := make([]byte, 0, 2*n)
	for i := 0; i < n; i++ {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '?')
	}
	return string(b)
}

func keys(m map[string]int) []any {
	out := make([]any, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
