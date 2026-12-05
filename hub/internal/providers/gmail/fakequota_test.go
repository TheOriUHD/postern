package gmail

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

// vclock is a virtual clock: sleeping advances it, and the fake server
// advances it by a modelled latency for every request. A backfill that takes
// half an hour of wall time runs in a second.
type vclock struct {
	mu sync.Mutex
	t  time.Time
}

func newVClock() *vclock { return &vclock{t: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)} }

func (c *vclock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *vclock) advance(d time.Duration) {
	if d <= 0 {
		return
	}
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func (c *vclock) sleep(ctx context.Context, d time.Duration) error {
	c.advance(d)
	return ctx.Err()
}

// googleQuotaBody is what Gmail answers when the per-user unit budget of the
// current minute is used up (403, reason rateLimitExceeded).
var googleQuotaBody = googleErr(403, "PERMISSION_DENIED", "rateLimitExceeded",
	"Quota exceeded for quota metric 'Total Query Cost' and limit 'Units per minute per user' of service 'gmail.googleapis.com' for consumer 'project_number:123456789012'.")

// googleConcurrentBody is Gmail's answer to too many parallel requests of
// one user (429).
var googleConcurrentBody = googleErr(429, "RESOURCE_EXHAUSTED", "rateLimitExceeded", "Too many concurrent requests for user.")

// fakeQuota models Gmail's per-user limits: quota units per sliding minute
// (https://developers.google.com/gmail/api/reference/quota, costs written
// out independently of the adapter's table) and a cap on parallel requests.
// It also models latency on the virtual clock.
type fakeQuota struct {
	clock       *vclock
	limit       int           // units per sliding 60 s
	latency     time.Duration // per HTTP request
	perPart     time.Duration // extra per inner call of a batch
	maxParallel int           // concurrent outer requests before 429 (0 = no cap)
	// external is what other engines of the same Google user (a phone, a
	// desktop) spend per minute, spread evenly: it counts against limit.
	external int

	mu          sync.Mutex
	events      []quotaEvent
	trips       int // requests (or batch parts) answered with the quota 403
	spent       int
	maxWindow   int // most units charged in any sliding minute (without external)
	inflight    int
	maxInflight int
	tripTimes   []time.Time
}

type quotaEvent struct {
	at    time.Time
	units int
}

// fakeCost is the documented cost of one Gmail call.
func fakeCost(method, path string) int {
	p := strings.TrimPrefix(path, apiPrefix)
	switch {
	case path == uploadSendPath || p == "/messages/send":
		return 100
	case p == "/profile":
		return 1
	case p == "/labels" && method == http.MethodGet:
		return 1
	case p == "/labels" && method == http.MethodPost:
		return 5
	case strings.HasPrefix(p, "/labels/"):
		return 1
	case p == "/history":
		return 2
	case p == "/messages/batchModify", p == "/messages/batchDelete":
		return 50
	case p == "/messages", strings.HasPrefix(p, "/messages/"):
		return 5
	case strings.HasPrefix(p, "/threads"):
		return 10
	}
	return 5
}

// charge books units at the current virtual time; false means the minute's
// budget is used up (the request is rejected and not charged, as Google does).
func (q *fakeQuota) charge(units int) bool {
	now := q.clock.now()
	q.mu.Lock()
	defer q.mu.Unlock()
	cut := now.Add(-time.Minute)
	keep := q.events[:0]
	sum := 0
	for _, e := range q.events {
		if e.at.After(cut) {
			keep = append(keep, e)
			sum += e.units
		}
	}
	q.events = keep
	if sum+q.external+units > q.limit {
		q.trips++
		q.tripTimes = append(q.tripTimes, now)
		return false
	}
	q.events = append(q.events, quotaEvent{at: now, units: units})
	q.spent += units
	if sum+units > q.maxWindow {
		q.maxWindow = sum + units
	}
	return true
}

func (q *fakeQuota) enter() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.maxParallel > 0 && q.inflight >= q.maxParallel {
		return false
	}
	q.inflight++
	q.maxInflight = max(q.maxInflight, q.inflight)
	return true
}

func (q *fakeQuota) leave() {
	q.mu.Lock()
	q.inflight--
	q.mu.Unlock()
}

type quotaStats struct {
	trips, spent, maxWindow, maxInflight int
}

func (q *fakeQuota) stats() quotaStats {
	q.mu.Lock()
	defer q.mu.Unlock()
	return quotaStats{trips: q.trips, spent: q.spent, maxWindow: q.maxWindow, maxInflight: q.maxInflight}
}

// withQuota turns Google's limits on for f.
func (f *fakeGmail) withQuota(limit int) *fakeQuota {
	q := &fakeQuota{clock: f.clock, limit: limit, latency: 100 * time.Millisecond, perPart: 15 * time.Millisecond}
	f.mu.Lock()
	f.quota = q
	f.mu.Unlock()
	return q
}
