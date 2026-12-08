package platform

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/store"
)

// Web activity (core.ActivityReader): mail-core keeps a full copy of a
// user's mail on the Hub only while an app that reads it from the Hub is in
// use: the web app and the Apple Watch app (DIRECT-MODE.md §7). Requests with
// the browser session cookie or a watch's token count; the time is kept in
// memory and persisted at most every activityPersistEvery. The names say
// "web" from before the watch counted.

const activityPersistEvery = 5 * time.Minute

var _ core.ActivityReader = (*Platform)(nil)

// webAppPaths are the API paths only the running web app (reading mail)
// calls. Sign-in pages (the desktop/mobile app-login, pairing) use auth,
// info and settings endpoints with a browser session too; those must not
// count, or every app sign-in would turn on the full copy for a week.
var webAppPaths = []string{
	"/api/v1/sync/", "/api/v1/ws", "/api/v1/threads", "/api/v1/counts", "/api/v1/messages/", "/api/v1/search/",
	"/api/v1/commands",
}

// isWebAppUse reports whether a request path means "using the web app".
func isWebAppUse(path string) bool {
	for _, p := range webAppPaths {
		if path == p || strings.HasPrefix(path, p) && (strings.HasSuffix(p, "/") || path[len(p)] == '/' || path[len(p)] == '?') {
			return true
		}
	}
	return false
}

// noteWebActivity records a browser-session request of userID.
func (p *Platform) noteWebActivity(userID string) {
	if userID == "" {
		return
	}
	now := time.Now().UTC()
	p.activityMu.Lock()
	p.webSeen[userID] = now
	persist := now.Sub(p.webPersisted[userID]) >= activityPersistEvery
	if persist {
		p.webPersisted[userID] = now
	}
	p.activityMu.Unlock()
	if !persist || p.ctx.Err() != nil {
		return
	}
	p.bg.Add(1)
	go func() {
		defer p.bg.Done()
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`INSERT INTO user_web_activity(user_id, last_web_at) VALUES (?, ?)
				ON CONFLICT(user_id) DO UPDATE SET last_web_at = excluded.last_web_at
				WHERE excluded.last_web_at > user_web_activity.last_web_at`, userID, store.FormatTime(now))
			return err
		})
		if err != nil && p.ctx.Err() == nil {
			p.log.Debug("persist web activity", "err", err)
			p.activityMu.Lock()
			delete(p.webPersisted, userID) // retry on the next request
			p.activityMu.Unlock()
		}
	}()
}

// LastWebActivity implements core.ActivityReader.
func (p *Platform) LastWebActivity(ctx context.Context, userID string) (time.Time, error) {
	p.activityMu.Lock()
	t, ok := p.webSeen[userID]
	p.activityMu.Unlock()
	if ok {
		return t, nil
	}
	var v string
	err := p.d.Store.R.QueryRowContext(ctx, `SELECT last_web_at FROM user_web_activity WHERE user_id = ?`, userID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	t, err = store.ParseTime(v)
	if err != nil {
		return time.Time{}, nil
	}
	p.activityMu.Lock()
	if cur, ok := p.webSeen[userID]; !ok || cur.Before(t) {
		p.webSeen[userID] = t
		p.webPersisted[userID] = t
	}
	p.activityMu.Unlock()
	return t, nil
}
