package server

import (
	"testing"
	"time"
)

func TestLimiterRefillsContinuously(t *testing.T) {
	now := time.Unix(0, 0)
	l := newLimiter(60, time.Minute, func() time.Time { return now })
	if got, _ := l.take("a", 100); got != 60 {
		t.Fatalf("first take granted %d, want 60", got)
	}
	got, retry := l.take("a", 1)
	if got != 0 || retry <= 0 || retry > time.Second {
		t.Fatalf("empty bucket: granted %d retry %v", got, retry)
	}
	now = now.Add(10 * time.Second)
	if got, _ := l.take("a", 100); got != 10 {
		t.Fatalf("after 10s granted %d, want 10", got)
	}
	if got, _ := l.take("b", 5); got != 5 {
		t.Fatalf("other key granted %d", got)
	}
	now = now.Add(time.Hour)
	if got, _ := l.take("a", 1000); got != 60 {
		t.Fatalf("refill is capped at capacity, got %d", got)
	}
}

func TestLimiterPrune(t *testing.T) {
	now := time.Unix(0, 0)
	l := newLimiter(1, time.Second, func() time.Time { return now })
	l.take("x", 1)
	now = now.Add(time.Minute)
	l.prune(now)
	if len(l.buckets) != 0 {
		t.Errorf("refilled buckets should be pruned, have %d", len(l.buckets))
	}
}
