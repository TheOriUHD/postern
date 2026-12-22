package mail

import (
	"context"
	"testing"
)

type fakeBadger struct {
	users []string
	sent  []int
	fail  bool
}

func (f *fakeBadger) BadgeUsers(context.Context) ([]string, error) { return f.users, nil }
func (f *fakeBadger) PushBadge(_ context.Context, _ string, n int) bool {
	f.sent = append(f.sent, n)
	return !f.fail
}

// The icon's number goes out once per change, and again after a failed push.
func TestBadgesSentOnChange(t *testing.T) {
	e := newTestEnv(t)
	b := &fakeBadger{users: []string{userA}, fail: true}
	sent := map[string]int{}
	ctx := context.Background()
	e.s.sendBadges(ctx, b, sent)
	b.fail = false
	e.s.sendBadges(ctx, b, sent)
	e.s.sendBadges(ctx, b, sent)
	if len(b.sent) != 2 || b.sent[1] != 0 {
		t.Fatalf("sent %v, want one retry and nothing more", b.sent)
	}
}
