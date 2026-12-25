package platform

import (
	"context"

	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

// kvSettingsSent is the Hub version that last sent everyone's settings.
const kvSettingsSent = "platform:settings_sent"

// resendSettings puts every user's effective settings on the change feed once
// after an update. Apps keep a copy of them (the mail engine inside the desktop
// and mobile apps mirrors the Hub), so a default that changed with this version
// would otherwise reach them only when the user next edits a setting.
func (p *Platform) resendSettings(ctx context.Context) {
	if v, err := p.d.Store.GetKV(ctx, kvSettingsSent); err == nil && v == version.Version {
		return
	}
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT id FROM users`)
	if err != nil {
		p.log.Warn("resend settings", "err", err)
		return
	}
	var users []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			users = append(users, id)
		}
	}
	err = rows.Err()
	rows.Close()
	if err == nil {
		err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
			for _, id := range users {
				ov, err := accountOverrides(ctx, tx, id)
				if err != nil {
					return err
				}
				acct := normalizeAccount(mergeOverrides(DefaultAccountSettings(), ov))
				if err := p.d.Changes.Upsert(tx, id, "settings", "account", acct); err != nil {
					return err
				}
			}
			return store.SetKV(tx, kvSettingsSent, version.Version)
		})
	}
	if err != nil {
		p.log.Warn("resend settings", "err", err)
	}
}
