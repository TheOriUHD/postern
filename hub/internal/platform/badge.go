package platform

import (
	"context"

	"postern/hub/internal/core"
)

var _ core.Badger = (*Platform)(nil)

// BadgeUsers lists the users with an iPhone or iPad registered for push.
func (p *Platform) BadgeUsers(ctx context.Context) ([]string, error) {
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT DISTINCT user_id FROM push_registrations WHERE kind = 'relay' AND platform = 'ios'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// PushBadge sets the app icon's number on the user's iPhones and iPads that
// have notifications on. It reports whether the relay took it, so the caller
// can try again later.
func (p *Platform) PushBadge(ctx context.Context, userID string, n int) bool {
	if p.cfg.RelayURL == "" {
		return false
	}
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT d.id, d.settings, pr.endpoint FROM devices d
		JOIN push_registrations pr ON pr.device_id = d.id WHERE d.user_id = ? AND pr.kind = 'relay' AND pr.platform = 'ios'`, userID)
	if err != nil {
		p.log.Debug("badge: load devices", "err", err)
		return false
	}
	var msgs []relayMessage
	devices := map[string]string{}
	for rows.Next() {
		var id, settings, token string
		if err := rows.Scan(&id, &settings, &token); err != nil {
			continue
		}
		if !mergeOverrides(DefaultDeviceSettings(), parseOverrides(settings)).Notifications {
			continue
		}
		msgs = append(msgs, relayMessage{Platform: "ios", Token: token, Payload: RelayPushPayload{Type: "badge", Badge: &n}, CollapseKey: "badge", Priority: "normal"})
		devices[token] = id
	}
	rows.Close()
	if len(msgs) == 0 {
		return true
	}
	results, err := p.relayPush(ctx, msgs)
	if err != nil {
		p.log.Debug("badge push failed", "err", err)
		return false
	}
	ok := true
	for _, res := range results {
		if res.Unregistered {
			p.dropRegistration(devices[res.Token], res.Token)
		} else if !res.OK {
			p.log.Debug("badge push rejected", "error", res.Error)
			ok = false
		}
	}
	return ok
}
