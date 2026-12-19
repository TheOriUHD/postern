package plus

import (
	"context"
	"time"
)

// scheduler runs the lifecycle once a minute: the provider's renewals (fake
// provider), trial ends, grace and read-only periods, reminders, Hub health,
// and cleanup.
func (s *Service) scheduler(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	n := 0
	for {
		s.runOnce(ctx, n)
		n++
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) runOnce(ctx context.Context, n int) {
	defer func() {
		if v := recover(); v != nil {
			s.log.Error("scheduler panic", "panic", v)
		}
	}()
	s.billing.Tick(ctx)
	s.lifecycle(ctx)
	// Hubs started with the service need a moment: first check after a minute.
	if n%5 == 1 {
		s.checkHubs(ctx)
		s.repairHubs(ctx)
	}
	if n%15 == 0 {
		s.cleanup(ctx)
	}
}

func (s *Service) subsWhere(ctx context.Context, where string, args ...any) []*subscription {
	rows, err := s.db.QueryContext(ctx, `SELECT `+subCols+` FROM subscriptions WHERE `+where, args...)
	if err != nil {
		s.log.Warn("scheduler query failed", "err", err)
		return nil
	}
	defer rows.Close()
	var out []*subscription
	for rows.Next() {
		if sub, err := scanSub(rows); err == nil {
			out = append(out, sub)
		}
	}
	return out
}

// notice sends a lifecycle email once per subscription and kind.
func (s *Service) notice(ctx context.Context, sub *subscription, kind, tmpl string, data map[string]string) {
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO notices(subscription_id, kind, sent_at) VALUES (?, ?, ?)`, sub.ID, kind, ts(s.now()))
	if err != nil || rowsAffected(res) == 0 {
		return
	}
	if a, err := getAccount(ctx, s.db, sub.AccountID); err == nil {
		s.sendBilling(ctx, a, tmpl, data)
	}
}

func (s *Service) lifecycle(ctx context.Context) {
	if s.cfg.Free() {
		return // nothing ends, so nothing is ever limited or deleted
	}
	now := s.now()
	nowS := ts(now)
	// Trials: reminders, then read-only.
	for _, sub := range s.subsWhere(ctx, `status = 'trial' AND trial_ends_at IS NOT NULL`) {
		end := parseTS(sub.TrialEndsAt.String)
		switch left := end.Sub(now); {
		case left <= 0:
			if err := s.toReadOnly(ctx, sub, "trial ended", "trial_ended"); err != nil {
				s.log.Warn("ending a trial failed", "subscription", sub.ID, "err", err)
			}
		case left <= 24*time.Hour:
			s.notice(ctx, sub, "trial_1", "trial_ending", map[string]string{"Date": sub.TrialEndsAt.String, "Link": s.cfg.URL + "/plan"})
		case left <= 7*24*time.Hour:
			s.notice(ctx, sub, "trial_7", "trial_ending", map[string]string{"Date": sub.TrialEndsAt.String, "Link": s.cfg.URL + "/plan"})
		}
	}
	// Failed payments: read-only after the grace period; the provider stops retrying.
	for _, sub := range s.subsWhere(ctx, `status = 'past_due' AND grace_ends_at IS NOT NULL AND grace_ends_at <= ?`, nowS) {
		if sub.ProviderSubID.Valid {
			if err := s.billing.CancelNow(ctx, sub.ProviderSubID.String); err != nil {
				s.log.Warn("canceling at the provider failed", "subscription", sub.ID, "err", err)
			}
		}
		if cur, err := s.subscriptionByID(ctx, sub.ID); err == nil && cur.Status == "past_due" {
			_ = s.toReadOnly(ctx, cur, "payment failed", "read_only")
		}
	}
	// Canceled plans whose end the provider didn't report within an hour.
	for _, sub := range s.subsWhere(ctx, `status = 'canceled' AND period_ends_at IS NOT NULL AND period_ends_at <= ?`, ts(now.Add(-time.Hour))) {
		_ = s.toReadOnly(ctx, sub, "plan ended", "read_only")
	}
	// Read-only: a reminder 3 days before, then the Hub is deleted.
	for _, sub := range s.subsWhere(ctx, `status = 'read_only' AND read_only_ends_at IS NOT NULL`) {
		end := parseTS(sub.ReadOnlyEndsAt.String)
		switch left := end.Sub(now); {
		case left <= 0:
			s.endReadOnly(ctx, sub)
		case left <= 3*24*time.Hour:
			s.notice(ctx, sub, "read_only_3:"+sub.ReadOnlyEndsAt.String, "deletion_soon", map[string]string{"Date": sub.ReadOnlyEndsAt.String, "Link": s.cfg.URL + "/plan"})
		}
	}
}

// repairHubs finishes deletions that failed and marks stuck provisioning.
func (s *Service) repairHubs(ctx context.Context) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, status, updated_at FROM hubs WHERE status IN ('deleting', 'provisioning')`)
	if err != nil {
		return
	}
	type st struct{ id, status, updated string }
	var list []st
	for rows.Next() {
		var x st
		if rows.Scan(&x.id, &x.status, &x.updated) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	for _, x := range list {
		age := s.now().Sub(parseTS(x.updated))
		switch {
		case x.status == "deleting" && age > 5*time.Minute:
			if err := s.destroyHub(ctx, x.id); err != nil {
				s.log.Warn("retrying a Hub deletion failed", "hub", x.id, "err", err)
			}
		case x.status == "provisioning" && age > 10*time.Minute:
			s.setHubStatus(ctx, x.id, "failed", "provisioning took too long")
		}
	}
}

func (s *Service) cleanup(ctx context.Context) {
	now := ts(s.now())
	_, _ = s.db.ExecContext(ctx, `DELETE FROM flows WHERE expires_at <= ?`, now)
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now)
	_, _ = s.db.ExecContext(ctx, `DELETE FROM webhook_events WHERE received_at <= ?`, ts(s.now().AddDate(0, 0, -90)))
	_, _ = s.db.ExecContext(ctx, `DELETE FROM fake_checkouts WHERE expires_at <= ?`, ts(s.now().AddDate(0, 0, -30)))
	// The audit log keeps a year.
	_, _ = s.db.ExecContext(ctx, `DELETE FROM audit WHERE at <= ?`, ts(s.now().AddDate(-1, 0, 0)))
	s.expireExports(ctx)
	s.limits.sweep(s.now())
}
