package platform

import (
	"context"
	"net/http"
	"sync"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/i18n"
	"postern/hub/internal/store"
)

// deviceLocales remembers what each device last sent as its language and time
// zone, so the database is written only when that changes.
type deviceLocales struct {
	mu   sync.Mutex
	seen map[string]i18n.Device // device id → last stored
}

// noteLocale stores the request's Accept-Language and time zone on its device
// (devices.locale / devices.time_zone) when they changed. Text the Hub writes
// without a request (notifications, warnings) uses them (i18n.ForUser).
func (p *Platform) noteLocale(deviceID string, r *http.Request) {
	dev := i18n.FromRequest(r)
	if deviceID == "" || (dev.Languages == "" && dev.TimeZone == "") || p.ctx.Err() != nil {
		return
	}
	if len(dev.Languages) > 200 {
		dev.Languages = dev.Languages[:200]
	}
	p.locales.mu.Lock()
	if p.locales.seen == nil {
		p.locales.seen = map[string]i18n.Device{}
	}
	old, ok := p.locales.seen[deviceID]
	merged := old
	if dev.Languages != "" {
		merged.Languages = dev.Languages
	}
	if dev.TimeZone != "" {
		merged.TimeZone = dev.TimeZone
	}
	if ok && merged == old {
		p.locales.mu.Unlock()
		return
	}
	p.locales.seen[deviceID] = merged
	p.locales.mu.Unlock()
	p.bg.Add(1)
	go func() {
		defer p.bg.Done()
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE devices SET
				locale = CASE WHEN ? != '' THEN ? ELSE locale END,
				time_zone = CASE WHEN ? != '' THEN ? ELSE time_zone END WHERE id = ?`,
				dev.Languages, dev.Languages, dev.TimeZone, dev.TimeZone, deviceID)
			return err
		})
		if err != nil && p.ctx.Err() == nil {
			p.log.Debug("note device locale", "err", err)
		}
	}()
}

// userLocale is the locale and time zone of text the Hub writes for a user
// on its own (pushes): the account's language, else the user's devices'.
func (p *Platform) userLocale(ctx context.Context, userID string) i18n.Locale {
	l, _ := i18n.ForUser(ctx, p, p.d.Store.R, userID, i18n.Device{})
	return l
}

// localizeNotification puts the text the Hub wrote into a notification (a
// reminder, a failed send, a sign-in problem) into the user's language. Mail
// notifications carry the message's own sender and subject and stay as they are.
func localizeNotification(l i18n.Lang, n core.Notification) core.Notification {
	if l == i18n.EN || n.Kind == core.NotifyMail || n.Kind == "" {
		return n
	}
	n.Title = i18n.Translate(l, n.Title)
	if n.Kind == core.NotifySystem {
		n.Subject = i18n.Translate(l, n.Subject)
		n.Snippet = i18n.Translate(l, n.Snippet)
	} else {
		// A reminder's subject and first words are the mail's own; only the
		// Hub's fixed texts ("(no subject)", "Nobody replied …") change.
		n.Subject = i18n.T(l, n.Subject)
		n.Snippet = i18n.T(l, n.Snippet)
	}
	return n
}
