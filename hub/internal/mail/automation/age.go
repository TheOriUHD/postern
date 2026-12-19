package automation

import (
	"context"
	"strings"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/query"
	"postern/hub/internal/store"
)

// Rules with an age in their query ("older_than:30d", "-newer_than:1w") can't
// match mail when it arrives: it is new then. A sweep runs them on the mail
// that has grown old enough since the last sweep (or since the rule was last
// changed), so "archive newsletters older than 30 days" works from the day
// the rule exists. Every message is handled once per rule: the sweep only
// looks at mail whose age crossed the threshold in its window. Mail that was
// already old when the rule was made is what "Apply to mail I already have"
// is for.
//
// The sweep runs on the Hub only: in direct mode the mail is on the devices.

const ageSweepEvery = 10 * time.Minute

// triggerAged marks activity of the sweep.
const triggerAged = "aged"

// detailAged: inbox tab and notification choices only apply as mail arrives.
const detailAged = "Applies only when mail arrives"

func (s *Service) runAgeLoop(ctx context.Context) {
	tick := time.NewTicker(ageSweepEvery)
	defer tick.Stop()
	for {
		s.SweepAged(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type ageRule struct {
	userID, id string
	since      time.Time
}

// SweepAged runs every enabled rule with an age in its query on the mail
// that has grown old enough since its last sweep.
func (s *Service) SweepAged(ctx context.Context) {
	if s.client() {
		return
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT user_id, id, updated_at, COALESCE(age_swept_at, '') FROM automation_rules
		WHERE enabled = 1 AND query LIKE '%\_than:%' ESCAPE '\' AND trigger_kind IN ('', 'newMail')`)
	if err != nil {
		s.log.Warn("rules: age sweep", "err", err)
		return
	}
	var todo []ageRule
	for rows.Next() {
		var r ageRule
		var updated, swept string
		if err := rows.Scan(&r.userID, &r.id, &updated, &swept); err != nil {
			rows.Close()
			s.log.Warn("rules: age sweep", "err", err)
			return
		}
		r.since, _ = store.ParseTime(updated)
		if t, err := store.ParseTime(swept); err == nil && t.After(r.since) {
			r.since = t
		}
		todo = append(todo, r)
	}
	rows.Close()
	for _, r := range todo {
		if ctx.Err() != nil {
			return
		}
		if err := s.sweepRule(ctx, r); err != nil {
			s.log.Warn("rules: age sweep", "rule", r.id, "err", err)
		}
	}
}

func (s *Service) sweepRule(ctx context.Context, ar ageRule) error {
	rule, err := s.loadRule(ctx, s.d.Store.R, ar.userID, ar.id)
	if err != nil {
		return err
	}
	rule.Normalize()
	now := s.now()
	setMark := func(tx *store.Tx, at time.Time) error {
		_, err := tx.Exec(`UPDATE automation_rules SET age_swept_at = ? WHERE id = ? AND user_id = ?`,
			store.FormatTime(at), ar.id, ar.userID)
		return err
	}
	n, err := query.Parse(strings.TrimSpace(rule.Query))
	if err != nil {
		return err
	}
	to, ok := query.AgeCutoff(n, now)
	if !ok {
		return nil // "_than:" in a phrase, or a newer_than: rule (matches on arrival)
	}
	from, _ := query.AgeCutoff(n, ar.since)
	if !from.Before(to) {
		return s.d.Store.Tx(ctx, func(tx *store.Tx) error { return setMark(tx, now) })
	}
	// The query's matches, newest first: the ones that just grew old
	// enough are at the head.
	_, _, mids, err := s.core.SearchThreads(ctx, ar.userID, rule.Query, rule.MailboxIDs, 0)
	if err != nil {
		return err
	}
	var due []mailapi.RuleMessage
	done := false
	for i := 0; i < len(mids) && !done; i += 200 {
		rms, err := s.core.RuleMessages(ctx, ar.userID, mids[i:min(i+200, len(mids))])
		if err != nil {
			return err
		}
		byID := make(map[string]int, len(rms))
		for j := range rms {
			byID[rms[j].Message.ID] = j
		}
		for _, id := range mids[i:min(i+200, len(mids))] {
			j, ok := byID[id]
			if !ok {
				continue
			}
			at, err := store.ParseTime(rms[j].ReceivedAt)
			if err != nil {
				continue
			}
			if at.Before(from) {
				done = true
				break
			}
			if !at.Before(to) {
				continue
			}
			due = append(due, rms[j])
		}
	}
	crs := s.compileRules([]mailapi.Rule{*rule})
	if len(crs) == 0 {
		return s.d.Store.Tx(ctx, func(tx *store.Tx) error { return setMark(tx, now) })
	}
	loc := s.location(ctx, ar.userID)
	// Oldest first, in chunks; the last chunk moves the watermark in the
	// same transaction as its activity.
	for i := len(due); ; i -= applyChunk {
		lo := max(i-applyChunk, 0)
		b := s.newBatch(ar.userID)
		b.trigger, b.keyTag, b.late, b.lateDetail = triggerAged, "aged:", true, detailAged
		for j := i - 1; j >= lo; j-- {
			s.evalMessage(ctx, b, crs, &due[j], loc, evalOpts{fetchBody: true, final: true})
		}
		var extra func(tx *store.Tx) error
		if lo == 0 {
			extra = func(tx *store.Tx) error { return setMark(tx, now) }
		}
		s.commit(ctx, b, extra)
		if lo == 0 {
			return nil
		}
	}
}
