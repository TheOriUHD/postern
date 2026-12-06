package platform

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"postern/hub/internal/httpx"
)

// bucket is a token bucket.
type bucket struct {
	tokens float64
	last   time.Time
}

// limiter is an in-memory set of token buckets keyed by string (IP, account).
type limiter struct {
	mu      sync.Mutex
	burst   float64
	per     time.Duration // time to refill one token
	buckets map[string]*bucket
}

func newLimiter(burst int, per time.Duration) *limiter {
	return &limiter{burst: float64(burst), per: per, buckets: map[string]*bucket{}}
}

func (l *limiter) refill(key string, now time.Time) *bucket {
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) > 100_000 {
			l.sweepLocked(now)
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
		return b
	}
	if el := now.Sub(b.last); el > 0 {
		b.tokens += float64(el) / float64(l.per)
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
		b.last = now
	}
	return b
}

// allow consumes one token and reports whether one was available.
func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.refill(key, time.Now())
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// blocked reports whether the bucket is empty without consuming a token.
func (l *limiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refill(key, time.Now()).tokens < 1
}

// fail consumes a token (e.g. after a failed attempt), never going below zero.
func (l *limiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.refill(key, time.Now())
	if b.tokens >= 1 {
		b.tokens--
	} else {
		b.tokens = 0
	}
}

// reset forgets a key (e.g. after a successful sign-in).
func (l *limiter) reset(key string) {
	l.mu.Lock()
	delete(l.buckets, key)
	l.mu.Unlock()
}

// retryAfter estimates when the next token is available.
func (l *limiter) retryAfter(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.refill(key, time.Now())
	if b.tokens >= 1 {
		return 0
	}
	return time.Duration((1 - b.tokens) * float64(l.per))
}

func (l *limiter) sweep() {
	l.mu.Lock()
	l.sweepLocked(time.Now())
	l.mu.Unlock()
}

// sweepLocked drops buckets that have refilled completely.
func (l *limiter) sweepLocked(now time.Time) {
	for k, b := range l.buckets {
		if b.tokens+float64(now.Sub(b.last))/float64(l.per) >= l.burst {
			delete(l.buckets, k)
		}
	}
}

// limiters groups the Hub's rate limits.
type limiters struct {
	loginIP   *limiter // every sign-in attempt, per client IP
	account   *limiter // failed password / TOTP attempts, per account (lockout)
	pairingIP *limiter // pairing claims, per IP
	register  *limiter // registrations & setup, per IP
	publicIP  *limiter // other public auth endpoints (invite lookups, app-token, passkey finish)
	totpUser  *limiter // TOTP enable attempts, per user
	companion *limiter // companion devices (watch) connected, per user
}

// Rate-limit settings (variables so tests can tighten or relax them).
type limitSpec struct {
	burst int
	per   time.Duration
}

var (
	limitLoginIP   = limitSpec{20, 15 * time.Second}
	limitAccount   = limitSpec{5, time.Minute}
	limitPairingIP = limitSpec{10, 30 * time.Second}
	limitRegister  = limitSpec{5, time.Minute}
	limitPublicIP  = limitSpec{30, 5 * time.Second}
	limitTOTPUser  = limitSpec{5, time.Minute}
	limitCompanion = limitSpec{5, time.Minute}
)

func mk(s limitSpec) *limiter { return newLimiter(s.burst, s.per) }

func newLimiters() *limiters {
	return &limiters{
		loginIP:   mk(limitLoginIP),
		account:   mk(limitAccount),
		pairingIP: mk(limitPairingIP),
		register:  mk(limitRegister),
		publicIP:  mk(limitPublicIP),
		totpUser:  mk(limitTOTPUser),
		companion: mk(limitCompanion),
	}
}

func (ls *limiters) sweep() {
	for _, l := range []*limiter{ls.loginIP, ls.account, ls.pairingIP, ls.register, ls.publicIP, ls.totpUser, ls.companion} {
		l.sweep()
	}
}

// rateLimited builds the protocol 429 error and sets Retry-After.
func rateLimited(w http.ResponseWriter, wait time.Duration) error {
	secs := int(wait.Seconds() + 0.999)
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	return httpx.E(http.StatusTooManyRequests, httpx.CodeRateLimited, "Too many attempts. Please wait a moment and try again.")
}

// limitIP applies l to the request's client IP.
func (p *Platform) limitIP(w http.ResponseWriter, r *http.Request, l *limiter, scope string) error {
	key := scope + ":" + p.clientIP(r)
	if !l.allow(key) {
		return rateLimited(w, l.retryAfter(key))
	}
	return nil
}

func (p *Platform) clientIP(r *http.Request) string { return httpx.ClientIP(r, p.cfg) }
