package automation

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Bounces of rule mail (RULES-PLAN §3.5): new mail that looks like a
// delivery status notification is noted (cheap checks on the stored row, on
// the new-mail path) while the user sent rule mail recently. A background
// pass reads it, finds the rule mail by X-Postern-Id or Message-ID, attaches
// the bounce to the queue row (which then waits for the user) and moves the
// bounce to Trash.

const (
	bounceWatchDays   = 14
	bounceMaxAttempts = 5
	recentCacheFor    = time.Minute
)

var bounceSubjects = []string{"undeliverable", "undelivered mail", "delivery status notification", "mail delivery failed",
	"returned mail", "delivery failure", "failure notice", "unzustellbar", "nicht zustellbar", "delivery has failed",
	"message not delivered", "delivery notification: delivery has failed"}

func looksLikeBounce(rm *mailapi.RuleMessage) bool {
	from := strings.ToLower(rm.Message.From.Email)
	local, _, _ := strings.Cut(from, "@")
	if local == "mailer-daemon" || local == "postmaster" || strings.HasPrefix(local, "mailer-daemon") {
		return true
	}
	subj := strings.ToLower(rm.Message.Subject)
	for _, b := range bounceSubjects {
		if strings.Contains(subj, b) {
			return true
		}
	}
	for _, ct := range rm.Headers["Content-Type"] {
		if strings.Contains(strings.ToLower(ct), "multipart/report") {
			return true
		}
	}
	return false
}

// sentRecently reports whether the user sent rule mail in the bounce window
// (cached for a minute; a send clears the cache entry by itself expiring).
func (s *Service) sentRecently(ctx context.Context, userID string) bool {
	now := s.now()
	s.rm.mu.Lock()
	e, ok := s.rm.recent[userID]
	s.rm.mu.Unlock()
	if ok && now.Sub(e.at) < recentCacheFor {
		return e.yes
	}
	var x int
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT 1 FROM rule_outbound WHERE user_id = ? AND sent_at >= ? LIMIT 1`, userID,
		store.FormatTime(now.AddDate(0, 0, -bounceWatchDays))).Scan(&x)
	yes := err == nil
	s.rm.mu.Lock()
	s.rm.recent[userID] = recentEntry{yes: yes, at: now}
	s.rm.mu.Unlock()
	return yes
}

// noteBounces queues bounce checks for new mail that looks like a bounce.
func (s *Service) noteBounces(ctx context.Context, userID string, rms []mailapi.RuleMessage) {
	var ids []string
	for i := range rms {
		if !rms[i].Outgoing && looksLikeBounce(&rms[i]) {
			ids = append(ids, rms[i].Message.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	now := store.FormatTime(s.now())
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		for _, id := range ids {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO rule_bounce_checks(message_id, user_id, next_attempt_at, created_at) VALUES (?, ?, ?, ?)`,
				id, userID, now, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.log.Warn("rules: note bounces", "err", err)
		return
	}
	s.kickRuleMail()
}

func (s *Service) startBounceChecks(ctx context.Context) {
	s.rm.mu.Lock()
	if s.rm.bouncing {
		s.rm.mu.Unlock()
		return
	}
	s.rm.bouncing = true
	s.rm.mu.Unlock()
	s.rm.wg.Add(1)
	go func() {
		defer s.rm.wg.Done()
		defer func() {
			s.rm.mu.Lock()
			s.rm.bouncing = false
			s.rm.mu.Unlock()
		}()
		s.runBounceChecks(ctx)
	}()
}

type bounceCheck struct {
	messageID, userID string
	attempts          int
}

// runBounceChecks handles due checks and returns how many it handled.
func (s *Service) runBounceChecks(ctx context.Context) int {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT message_id, user_id, attempts FROM rule_bounce_checks WHERE next_attempt_at <= ?
		ORDER BY next_attempt_at LIMIT 50`, store.FormatTime(s.now()))
	if err != nil {
		return 0
	}
	var checks []bounceCheck
	for rows.Next() {
		var c bounceCheck
		if rows.Scan(&c.messageID, &c.userID, &c.attempts) == nil {
			checks = append(checks, c)
		}
	}
	rows.Close()
	for _, c := range checks {
		s.checkBounce(ctx, c)
	}
	return len(checks)
}

var (
	reHeaderPosternID = regexp.MustCompile(`(?im)^X-Postern-Id:[ \t]*<?([A-Za-z0-9._-]+/rob_[a-z0-9]+)>?`)
	reMessageIDs      = regexp.MustCompile(`<([^<>\s"]+@[^<>\s"]+)>`)
	reDiagnostic      = regexp.MustCompile(`(?im)^Diagnostic-Code:[ \t]*(.+(?:\r?\n[ \t]+.+)*)`)
	reStatus          = regexp.MustCompile(`(?im)^Status:[ \t]*([245]\.\d{1,3}\.\d{1,3}.*)$`)
)

func (s *Service) dropBounceCheck(ctx context.Context, id string) {
	_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`DELETE FROM rule_bounce_checks WHERE message_id = ?`, id)
		return err
	})
}

func (s *Service) checkBounce(ctx context.Context, c bounceCheck) {
	rm := s.ruleMailCore()
	if rm == nil {
		s.dropBounceCheck(ctx, c.messageID)
		return
	}
	raw, err := rm.MessageSource(ctx, c.userID, c.messageID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) || c.attempts+1 >= bounceMaxAttempts {
			s.dropBounceCheck(ctx, c.messageID)
			return
		}
		_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE rule_bounce_checks SET attempts = attempts + 1, next_attempt_at = ? WHERE message_id = ?`,
				store.FormatTime(s.now().Add(retryDelays[min(c.attempts, len(retryDelays)-1)])), c.messageID)
			return err
		})
		return
	}
	text := string(raw)
	row := s.matchBounce(ctx, c.userID, text)
	if row == nil {
		s.dropBounceCheck(ctx, c.messageID)
		return
	}
	reason := ""
	if m := reDiagnostic.FindStringSubmatch(text); m != nil {
		reason = strings.Join(strings.Fields(m[1]), " ")
	} else if m := reStatus.FindStringSubmatch(text); m != nil {
		reason = "Status " + strings.TrimSpace(m[1])
	}
	if reason == "" {
		if rms, err := s.core.RuleMessages(ctx, c.userID, []string{c.messageID}); err == nil && len(rms) > 0 {
			reason = rms[0].Message.Subject
		}
	}
	if reason == "" {
		reason = "The message was returned as undeliverable"
	}
	reason = clip(reason, 500)
	now := store.FormatTime(s.now())
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE rule_outbound SET bounce_at = ?, bounce_reason = ?, status = 'needs_attention', error_class = 'rejected',
			error = ?, updated_at = ? WHERE id = ? AND status != 'restored'`, now, reason, clip("Bounced: "+reason, 1000), now, row.ID); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM rule_bounce_checks WHERE message_id = ?`, c.messageID)
		return err
	})
	if err != nil {
		s.log.Warn("rules: record bounce", "err", err)
		return
	}
	s.raiseAlert(ctx, c.userID, AlertQueueNeedsAttention, AlertDetail{Message: "A rule mail bounced: " + clip(reason, 200),
		MailboxID: row.MailboxID, RuleID: row.RuleID, OutboundID: row.ID})
	// Take the bounce out of the inbox (to Trash: it stays recoverable).
	if _, err := s.core.Exec(ctx, c.userID, rulesDeviceID, []mailapi.Command{{ID: "rules-bounce:" + c.messageID, Type: "message.trash",
		MessageIDs: []string{c.messageID}}}); err != nil {
		s.log.Info("rules: move bounce to Trash", "err", err)
	}
}

// matchBounce finds the rule mail a bounce is about: by this Hub's
// X-Postern-Id in the returned headers, else by one of its Message-IDs.
func (s *Service) matchBounce(ctx context.Context, userID, text string) *obRow {
	tag := s.hubTag(ctx) + "/"
	for _, m := range reHeaderPosternID.FindAllStringSubmatch(text, -1) {
		if !strings.HasPrefix(m[1], tag) {
			continue
		}
		if r, err := s.loadOB(ctx, s.d.Store.R, userID, strings.TrimPrefix(m[1], tag)); err == nil && r.SentAt != "" {
			return r
		}
	}
	seen := map[string]bool{}
	for _, m := range reMessageIDs.FindAllStringSubmatch(text, 200) {
		id := strings.ToLower(m[1])
		if seen[id] || !strings.Contains(id, "."+strings.TrimSuffix(tag, "/")) {
			continue
		}
		seen[id] = true
		r, err := scanOB(s.d.Store.R.QueryRowContext(ctx, `SELECT `+obCols+` FROM rule_outbound WHERE user_id = ? AND out_message_id = ?
			AND sent_at IS NOT NULL`, userID, id))
		if err == nil {
			return r
		}
	}
	return nil
}
