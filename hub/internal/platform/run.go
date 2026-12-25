package platform

import (
	"context"
	"time"

	"postern/hub/internal/store"
)

const (
	kvLastCompaction = "platform:last_compaction"
	changeLogMaxAge  = 30 * 24 * time.Hour
)

// Run runs background work until ctx is cancelled: expiring sessions and
// short-lived auth state, finishing CLI-requested deletions, daily change-log
// compaction and security-log pruning, relay health checks and scheduled
// backups. On return all WebSocket connections are closed.
func (p *Platform) Run(ctx context.Context) error {
	defer p.ws.closeAll()
	defer p.cancel()

	p.cleanup(ctx)
	p.processDeletionRequests(ctx)
	p.maybeCompact(ctx)
	if p.d.Store.MailOpen() {
		p.resendSettings(ctx)
	} else {
		// mail.db opens when a user unlocks (POSTERN_INDEX_LOCK): tell every
		// app, which then loads what it couldn't while it was locked.
		go func() {
			select {
			case <-p.d.Store.MailReady():
				p.log.Info("the mail index is unlocked")
				p.resendSettings(ctx)
				data := marshalWS(map[string]string{"type": "account.unlocked"})
				p.ws.each(func(c *wsConn) { c.enqueue(wsOut{data: data}) })
			case <-ctx.Done():
			}
		}()
	}

	minute := time.NewTicker(time.Minute)
	defer minute.Stop()
	nextBackup := p.nextBackupTime()
	var ticks int
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-p.ctx.Done():
			return nil
		case now := <-minute.C:
			ticks++
			p.cleanup(ctx)
			p.processDeletionRequests(ctx)
			if p.hostedOn() && ticks%15 == 1 {
				p.reportUsage(ctx)
			}
			if ticks%10 == 0 {
				p.limits.sweep()
				p.sweepTouched()
				if p.cfg.RelayURL != "" {
					p.relayHealthy(ctx, 9*time.Minute)
				}
			}
			if ticks%60 == 0 {
				p.maybeCompact(ctx)
			}
			// Zero-access users still locked after a restart: wake their phones so
			// one unlocks (ZERO-ACCESS.md). Soon after start, then less and less often.
			if ticks == 1 || ticks == 5 || ticks == 30 || ticks%360 == 0 {
				p.wakeLockedUsers(ctx)
			}
			if !nextBackup.IsZero() && now.After(nextBackup) {
				p.bg.Add(1)
				go func() {
					defer p.bg.Done()
					p.runScheduledBackup(ctx)
				}()
				nextBackup = now.Add(p.cfg.Backup.Interval)
			}
		}
	}
}

// nextBackupTime schedules the next backup from the newest existing one
// (zero when scheduled backups are disabled).
func (p *Platform) nextBackupTime() time.Time {
	if p.cfg.Backup.Interval <= 0 {
		return time.Time{}
	}
	last, ok := lastBackupTime(p.cfg.Backup.Dir)
	if !ok {
		return time.Now().Add(5 * time.Minute) // first backup shortly after the first start
	}
	next := last.Add(p.cfg.Backup.Interval)
	if min := time.Now().Add(2 * time.Minute); next.Before(min) {
		next = min
	}
	return next
}

// cleanup deletes expired sessions (and the devices they belonged to), auth
// flows, pairing codes and claims, and unused expired invites.
func (p *Platform) cleanup(ctx context.Context) {
	now := time.Now()
	ts := store.FormatTime(now)
	var kicked []string
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		for _, q := range []string{
			`DELETE FROM sessions WHERE expires_at < ?`,
			`DELETE FROM auth_flows WHERE expires_at < ?`,
			`DELETE FROM pairing_codes WHERE expires_at < ?`,
			`DELETE FROM invites WHERE used_at IS NULL AND expires_at < ?`,
		} {
			if _, err := tx.Exec(q, ts); err != nil {
				return err
			}
		}
		// A watch whose phone is no longer signed in goes with it (below).
		var err error
		if kicked, err = orphanedCompanionSessionsTx(ctx, tx); err != nil {
			return err
		}
		// Keep finished claims a while so late polls still read "expired".
		if _, err := tx.Exec(`DELETE FROM pairing_claims WHERE expires_at < ?`, store.FormatTime(now.Add(-time.Hour))); err != nil {
			return err
		}
		// A device without a session is no longer signed in.
		rows, err := tx.QueryContext(ctx, `SELECT id, user_id FROM devices d
			WHERE NOT EXISTS (SELECT 1 FROM sessions s WHERE s.device_id = d.id)`)
		if err != nil {
			return err
		}
		type dev struct{ id, user string }
		var stale []dev
		for rows.Next() {
			var d dev
			if err := rows.Scan(&d.id, &d.user); err != nil {
				rows.Close()
				return err
			}
			stale = append(stale, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, d := range stale {
			if _, err := tx.Exec(`DELETE FROM devices WHERE id = ?`, d.id); err != nil {
				return err
			}
			if err := p.d.Changes.Delete(tx, d.user, "device", d.id); err != nil {
				return err
			}
			if err := p.d.Changes.Delete(tx, d.user, "deviceSettings", d.id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		p.log.Warn("cleanup failed", "err", err)
	}
	if err == nil {
		p.kickSessions(kicked)
	}
}

// maybeCompact compacts the change log and prunes old security events once a day.
func (p *Platform) maybeCompact(ctx context.Context) {
	if !p.d.Store.MailOpen() {
		return
	}
	if v, err := p.d.Store.GetKV(ctx, kvLastCompaction); err == nil {
		if t, err := store.ParseTime(v); err == nil && time.Since(t) < 24*time.Hour {
			return
		}
	}
	n, err := p.d.Changes.Compact(ctx, changeLogMaxAge)
	if err != nil {
		if ctx.Err() == nil {
			p.log.Warn("change log compaction failed", "err", err)
		}
		return
	}
	if err := p.pruneEvents(ctx); err != nil && ctx.Err() == nil {
		p.log.Warn("prune security events", "err", err)
	}
	_ = p.d.Store.Tx(ctx, func(tx *store.Tx) error { return store.SetKV(tx, kvLastCompaction, store.Now()) })
	if n > 0 {
		p.log.Info("change log compacted", "deleted", n)
	}
}
