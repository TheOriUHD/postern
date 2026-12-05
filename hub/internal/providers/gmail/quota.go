package gmail

import (
	"context"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/envx"
)

// # Quota
//
// Gmail meters every call in quota units per Google user: 15,000 units per
// user per minute and 1,200,000 per API project per minute
// (https://developers.google.com/gmail/api/reference/quota). The Hub and
// every phone and desktop engine use the same OAuth client, so all of them
// draw on the same per-user budget when they sync the same mailbox.
//
// Each process therefore keeps one budget per Google user (userQuota, shared
// by every Adapter of that address: the sync and the fetch connection) that
// spends at most its share of the 15,000 units (provider.Config.QuotaShare:
// the Hub 60 %, a device engine 30 %), paced smoothly by a token bucket that
// holds only a few seconds of budget, so no burst can use up a minute's
// worth. Work someone waits for (opening a message, sending, a command) may
// borrow a few seconds of budget ahead and never queues behind sync work;
// background work (backfill, history, bodies fetched ahead) waits its turn
// in order. At most maxInFlight requests per user run at once.
//
// When Google still answers rateLimitExceeded (other engines use more than
// their share, or the project limit), the budget pauses for Retry-After or an
// exponential back-off with jitter starting at 2 s, halves its rate (back to
// 90 % of the throttled rate within a minute, to full over ten more), and
// the call is repeated. Only a throttle
// that lasts longer than a call may wait (maxThrottleWait) reaches the engine
// as a provider.RateLimitError.

const (
	userUnitsPerMinute = 15000 // Google's per-user limit
	defaultQuotaShare  = 0.3   // when provider.Config.QuotaShare is 0
	quotaShareEnv      = "POSTERN_GMAIL_QUOTA_SHARE"

	burstSeconds  = 2.0 // bucket capacity: this many seconds of budget
	borrowSeconds = 4.0 // interactive calls may run this far ahead
	maxInFlight   = 4   // concurrent requests per Google user
	throttleBase  = 2 * time.Second
	throttleMax   = time.Minute
	// After a throttle the rate is halved, climbs back to 90 % of where it
	// was throttled within quickRecover, then to full over slowRecover (the
	// others may stop using the quota, or not).
	quickRecover  = time.Minute
	slowRecover   = 10 * time.Minute
	minRateFactor = 0.2

	maxThrottleWaitBackground  = 3 * time.Minute
	maxThrottleWaitInteractive = 20 * time.Second

	// stepSeconds bounds the budget one backfill page may take, so a queued
	// command never waits long for the sync step to end.
	stepSeconds = 5.0
)

// priority of a call within the budget.
type priority int

const (
	prioInteractive priority = iota
	prioBackground
)

type prioKey struct{}

func withPriority(ctx context.Context, p priority) context.Context {
	return context.WithValue(ctx, prioKey{}, p)
}

// unitCost is the documented quota cost of one call. path is relative to
// users/me, or uploadSendPath.
func unitCost(method, path string) int {
	switch {
	case path == uploadSendPath, path == "/messages/send":
		return 100
	case path == "/messages/batchModify", path == "/messages/batchDelete":
		return 50
	case path == "/profile":
		return 1
	case path == "/labels" && method == http.MethodPost:
		return 5
	case path == "/labels", strings.HasPrefix(path, "/labels/"):
		return 1
	case path == "/history":
		return 2
	case strings.HasPrefix(path, "/threads"):
		return 10
	}
	return 5 // messages.list, messages.get, attachments.get, ...
}

// userQuota is the budget of one Google user in this process.
type userQuota struct {
	now   func() time.Time
	sleep func(context.Context, time.Duration) error
	slots chan struct{}

	mu           sync.Mutex
	rate         float64 // units per second at full speed
	tokens       float64
	last         time.Time
	pausedUntil  time.Time
	strikes      int
	cutFactor    float64 // rate factor right after the last throttle (1 = none)
	ceilFactor   float64 // 90 % of the factor the last throttle hit
	lastThrottle time.Time
	nextTicket   uint64 // background calls are served in order
	serving      uint64
	skipped      map[uint64]bool // tickets given up before their turn
	waitingInter int
	changed      chan struct{} // closed when a background waiter may proceed

	// statistics (tests, logs)
	spent     int
	throttles int
}

var (
	quotasMu sync.Mutex
	quotas   = map[string]*userQuota{}
)

// quotaFor returns the process-wide budget of a Google user.
func quotaFor(email string, share float64) *userQuota {
	share = effectiveShare(share)
	key := strings.ToLower(strings.TrimSpace(email))
	quotasMu.Lock()
	defer quotasMu.Unlock()
	q := quotas[key]
	if q == nil || key == "" {
		q = newUserQuota(share, time.Now, sleepCtx)
		if key != "" {
			quotas[key] = q
		}
		return q
	}
	q.setShare(share)
	return q
}

// effectiveShare applies the environment override and bounds.
func effectiveShare(share float64) float64 {
	if v := strings.TrimSpace(envx.Get(quotaShareEnv)); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			share = f
		}
	}
	if share <= 0 {
		share = defaultQuotaShare
	}
	return min(share, 1)
}

func newUserQuota(share float64, now func() time.Time, sleep func(context.Context, time.Duration) error) *userQuota {
	q := &userQuota{
		now:       now,
		sleep:     sleep,
		slots:     make(chan struct{}, maxInFlight),
		cutFactor: 1,
		changed:   make(chan struct{}),
	}
	q.rate = share * userUnitsPerMinute / 60
	q.tokens = q.capacity()
	q.last = now()
	return q
}

func (q *userQuota) setShare(share float64) {
	q.mu.Lock()
	q.rate = share * userUnitsPerMinute / 60
	q.mu.Unlock()
}

func (q *userQuota) capacity() float64 { return q.rate * burstSeconds }

// factor is the rate reduction left from the last throttle.
func (q *userQuota) factor(now time.Time) float64 {
	if q.cutFactor >= 1 {
		return 1
	}
	t := now.Sub(q.lastThrottle)
	if t < quickRecover {
		return q.cutFactor + (q.ceilFactor-q.cutFactor)*max(float64(t)/float64(quickRecover), 0)
	}
	p := float64(t-quickRecover) / float64(slowRecover)
	if p >= 1 {
		q.cutFactor = 1
		return 1
	}
	return q.ceilFactor + (1-q.ceilFactor)*p
}

func (q *userQuota) refill(now time.Time) {
	if d := now.Sub(q.last); d > 0 {
		q.tokens = min(q.capacity(), q.tokens+q.rate*q.factor(now)*d.Seconds())
		q.last = now
	}
}

// pageSize is the number of messages one backfill page may hold.
func (q *userQuota) pageSize(want int) int {
	q.mu.Lock()
	n := int(q.rate * stepSeconds / float64(unitCost(http.MethodGet, "/messages/x")))
	q.mu.Unlock()
	return min(want, max(n, 50))
}

func (q *userQuota) notify() {
	close(q.changed)
	q.changed = make(chan struct{})
}

// acquire takes cost units (waiting for them) and a request slot. The
// returned release frees the slot.
func (q *userQuota) acquire(ctx context.Context, cost int, p priority) (func(), error) {
	c := float64(cost)
	q.mu.Lock()
	var ticket uint64
	if p == prioBackground {
		ticket = q.nextTicket
		q.nextTicket++
	} else {
		q.waitingInter++
	}
	done := func() {
		if p == prioBackground {
			q.advanceServing()
		} else {
			q.waitingInter--
		}
		q.notify()
	}
	for {
		if err := ctx.Err(); err != nil {
			if p == prioBackground {
				// Give up the turn without blocking the ones behind.
				q.skipTicket(ticket)
			} else {
				q.waitingInter--
				q.notify()
			}
			q.mu.Unlock()
			return nil, err
		}
		now := q.now()
		q.refill(now)
		var wait time.Duration
		blocked := false
		switch {
		case now.Before(q.pausedUntil):
			wait = q.pausedUntil.Sub(now)
		case p == prioInteractive:
			need := min(c, q.capacity()) - q.rate*borrowSeconds
			if q.tokens < need {
				wait = q.tokenWait(need-q.tokens, now)
			}
		default:
			if ticket != q.serving || q.waitingInter > 0 {
				blocked = true
			} else if need := min(c, q.capacity()); q.tokens < need {
				wait = q.tokenWait(need-q.tokens, now)
			}
		}
		if !blocked && wait <= 0 {
			q.tokens -= c
			q.spent += cost
			done()
			q.mu.Unlock()
			break
		}
		ch := q.changed
		q.mu.Unlock()
		if blocked {
			select {
			case <-ch:
			case <-ctx.Done():
			}
		} else if err := q.sleep(ctx, wait); err != nil && ctx.Err() == nil {
			return nil, err
		}
		q.mu.Lock()
	}
	select {
	case q.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return func() { <-q.slots }, nil
}

// skipTicket lets the background queue move past an abandoned ticket.
func (q *userQuota) skipTicket(ticket uint64) {
	if q.serving == ticket {
		q.advanceServing()
	} else {
		if q.skipped == nil {
			q.skipped = map[uint64]bool{}
		}
		q.skipped[ticket] = true
	}
	q.notify()
}

func (q *userQuota) advanceServing() {
	q.serving++
	for q.skipped[q.serving] {
		delete(q.skipped, q.serving)
		q.serving++
	}
}

// tokenWait is how long missing units take to refill.
func (q *userQuota) tokenWait(missing float64, now time.Time) time.Duration {
	r := q.rate * q.factor(now)
	if r <= 0 {
		return time.Second
	}
	return max(time.Duration(missing/r*float64(time.Second)), time.Millisecond)
}

// throttled records a rate-limit answer from Google and returns how long the
// budget now pauses. retryAfter is Google's Retry-After (0 when absent).
func (q *userQuota) throttled(retryAfter time.Duration) time.Duration {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now()
	q.throttles++
	if !now.Before(q.pausedUntil) {
		// A new incident, not another answer to requests sent before the
		// pause began.
		q.strikes++
		f := q.factor(now)
		q.cutFactor = max(minRateFactor, f*0.5)
		q.ceilFactor = max(q.cutFactor, f*0.9)
		q.lastThrottle = now
	}
	d := throttleBase << min(q.strikes-1, 10)
	d = min(d, throttleMax)
	d = time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
	d = max(d, retryAfter)
	if until := now.Add(d); until.After(q.pausedUntil) {
		q.pausedUntil = until
	}
	q.tokens = min(q.tokens, 0)
	q.notify()
	return q.pausedUntil.Sub(now)
}

// succeeded ends a throttle incident.
func (q *userQuota) succeeded() {
	q.mu.Lock()
	if q.strikes > 0 && !q.now().Before(q.pausedUntil) {
		q.strikes = 0
	}
	q.mu.Unlock()
}

type quotaStatsSnapshot struct {
	spent, throttles int
}

func (q *userQuota) stats() quotaStatsSnapshot {
	q.mu.Lock()
	defer q.mu.Unlock()
	return quotaStatsSnapshot{spent: q.spent, throttles: q.throttles}
}
