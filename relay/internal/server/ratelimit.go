package server

import (
	"math"
	"sync"
	"time"
)

// limiter is a keyed token bucket: each key may spend `capacity` units per
// `per`, refilled continuously.
type limiter struct {
	mu       sync.Mutex
	capacity float64
	rate     float64 // units per second
	buckets  map[string]*bucket
	now      func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newLimiter(capacity int, per time.Duration, now func() time.Time) *limiter {
	return &limiter{
		capacity: float64(capacity),
		rate:     float64(capacity) / per.Seconds(),
		buckets:  make(map[string]*bucket),
		now:      now,
	}
}

// take spends up to n units for key and returns how many were granted
// (0..n), plus how long until one more unit is available when none was.
func (l *limiter) take(key string, n int) (granted int, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= 50_000 {
			l.prune(now)
		}
		b = &bucket{tokens: l.capacity, last: now}
		l.buckets[key] = b
	} else {
		b.tokens = math.Min(l.capacity, b.tokens+now.Sub(b.last).Seconds()*l.rate)
		b.last = now
	}
	granted = int(math.Min(float64(n), math.Floor(b.tokens)))
	if granted < 0 {
		granted = 0
	}
	b.tokens -= float64(granted)
	if granted == 0 {
		missing := 1 - b.tokens
		retryAfter = time.Duration(missing / l.rate * float64(time.Second))
	}
	return granted, retryAfter
}

// prune drops buckets that have refilled completely (they carry no state).
func (l *limiter) prune(now time.Time) {
	for k, b := range l.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*l.rate >= l.capacity {
			delete(l.buckets, k)
		}
	}
}
