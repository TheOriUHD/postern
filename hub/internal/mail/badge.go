package mail

import (
	"context"
	"time"

	"postern/hub/internal/core"
)

// badgeEvery is how often the icon's number is compared with what was sent.
const badgeEvery = 15 * time.Second

// badgeLoop keeps the phones' app icon number current while the app is closed:
// mail read elsewhere, or new mail that notifies nobody, changes it too.
func (s *Service) badgeLoop(ctx context.Context) {
	b, ok := s.d.Notifier.(core.Badger)
	if !ok {
		return
	}
	sent := map[string]int{}
	t := time.NewTicker(badgeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sendBadges(ctx, b, sent)
		}
	}
}

// sendBadges pushes the numbers that changed since the last successful push.
func (s *Service) sendBadges(ctx context.Context, b core.Badger, sent map[string]int) {
	users, err := b.BadgeUsers(ctx)
	if err != nil {
		s.log.Debug("badge users", "err", err)
		return
	}
	for _, u := range users {
		// Nil while the Hub holds only recent mail: the number would be wrong.
		n := s.inboxBadge(ctx, u)
		if n == nil {
			continue
		}
		if last, ok := sent[u]; (!ok || last != *n) && b.PushBadge(ctx, u, min(*n, 99_999)) {
			sent[u] = *n
		}
	}
}
