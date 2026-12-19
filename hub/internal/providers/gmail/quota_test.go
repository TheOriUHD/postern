package gmail

import (
	"context"
	"fmt"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// backfillRun is what simulateBackfill measured.
type backfillRun struct {
	msgs        int
	wall        time.Duration // virtual time from first to last step
	steps       int
	engineErrs  int // steps that ended in a RateLimitError (the engine saw a problem)
	trips       int // calls (batch parts count one by one) Google answered with the quota 403
	throttles   int // rate-limit answers the adapter's budget reacted to
	spent       int
	maxWindow   int // most units in any sliding minute
	maxInflight int
}

func (r backfillRun) String() string {
	perMin := 0.0
	if r.wall > 0 {
		perMin = float64(r.msgs) / r.wall.Minutes()
	}
	return fmt.Sprintf("%d msgs in %s (%.0f msgs/min), %d steps, %d engine-visible rate-limit errors, %d quota 403s in %d throttle events, %d units (%.1f/msg), max %d units in a sliding minute, max %d parallel",
		r.msgs, r.wall.Round(time.Second), perMin, r.steps, r.engineErrs, r.trips, r.throttles, r.spent, float64(r.spent)/float64(max(r.msgs, 1)), r.maxWindow, r.maxInflight)
}

// simulateBackfill backfills n messages from a fake with Google's per-user
// quota, driving the adapter like the engine's worker loop does: steps of
// BatchSize 200, a RateLimitError waits its RetryAfter (2 s when none, the
// engine's first backoff) before the next step.
func simulateBackfill(t *testing.T, n, limit, external int, prepare func(a *Adapter, clock *vclock)) backfillRun {
	t.Helper()
	f := newFakeGmail(t)
	srv := f.server()
	f.seed(n)
	clock := f.clock
	q := f.withQuota(limit)
	q.external = external
	a := f.adapter(srv)
	a.now = clock.now
	a.sleep = clock.sleep
	prepare(a, clock)
	sink := &countSink{}
	var (
		state []byte
		run   backfillRun
	)
	start := clock.now()
	for i := 0; ; i++ {
		if i > 20000 {
			t.Fatal("backfill did not finish")
		}
		res, err := a.Sync(context.Background(), state, sink, provider.SyncOptions{BatchSize: 200})
		run.steps++
		if err != nil {
			ra, ok := provider.RetryAfter(err)
			if !ok {
				t.Fatalf("step %d: %v", i, err)
			}
			run.engineErrs++
			if ra <= 0 {
				ra = 2 * time.Second
			}
			clock.advance(ra)
			continue
		}
		state = res.State
		if !res.More {
			break
		}
	}
	run.wall = clock.now().Sub(start)
	run.msgs = sink.upserts
	st := q.stats()
	run.trips, run.spent, run.maxWindow, run.maxInflight = st.trips, st.spent, st.maxWindow, st.maxInflight
	run.throttles = a.quota.stats().throttles
	if run.msgs < n {
		t.Fatalf("backfill stored %d of %d messages", run.msgs, n)
	}
	return run
}

// countSink counts upserts without keeping the messages.
type countSink struct{ upserts int }

func (s *countSink) Folders(context.Context, []provider.Folder, bool) error { return nil }
func (s *countSink) Upsert(_ context.Context, m []provider.Message) error {
	s.upserts += len(m)
	return nil
}
func (s *countSink) Flags(context.Context, []provider.FlagUpdate) error  { return nil }
func (s *countSink) Delete(context.Context, []provider.MessageRef) error { return nil }
func (s *countSink) ResetFolder(context.Context, string) error           { return nil }

// TestGmailBackfillQuota backfills against a fake with Google's per-user
// limit of 15,000 units per sliding minute, alone and while other engines
// of the same Google user use part of it. Before the budget (Hub 0.5.0:
// unpaced batches of 50) the same fake measured, for 5,000 messages, 69
// quota 403s alone and 932 with a device using 4,500 units/min, 14,999
// units in the busiest minute, and two steps that failed into the engine's
// 30 s wait ("degraded").
func TestGmailBackfillQuota(t *testing.T) {
	const n = 25000
	share := func(s float64) func(*Adapter, *vclock) {
		return func(a *Adapter, c *vclock) { a.quota = newUserQuota(s, c.now, c.sleep) }
	}
	cases := []struct {
		name      string
		share     float64
		external  int // units per minute other engines of the user spend
		maxEvents int // throttle events
		maxWindow int
	}{
		{"hub alone", 0.6, 0, 0, 9900},
		{"hub with a device backfilling", 0.6, 4500, 0, 9900},
		{"device alone", 0.3, 0, 0, 4950},
		// Other engines take 9,000 units/min (more than their share): Google
		// throttles now and then; each time costs seconds, never a failed step.
		{"hub with greedy neighbours", 0.6, 9000, 15, 9900},
		// The Hub's share (internal/mail hubQuotaShare): faster than 60 % both
		// alone and with a device backfilling at its 30 % (a few throttles that cost
		// seconds, never a failed step); 85 % was slower with a device.
		{"hub at 75 % alone", 0.75, 0, 0, 14000},
		{"hub at 75 % with a device backfilling", 0.75, 4500, 15, 14000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := simulateBackfill(t, n, 15000, tc.external, share(tc.share))
			t.Logf("%s: %s", tc.name, run)
			if run.throttles > tc.maxEvents || (tc.maxEvents == 0 && run.trips > 0) || run.engineErrs > 0 || run.maxWindow > tc.maxWindow {
				t.Fatalf("over budget: %s", run)
			}
			// Budget-bound: the run takes about what the units cost at the share.
			ideal := time.Duration(float64(run.spent) / (tc.share * 15000) * float64(time.Minute))
			if tc.external == 0 && run.wall > ideal*12/10 {
				t.Fatalf("slower than the budget allows: %v, ideal %v", run.wall, ideal)
			}
		})
	}
}

// TestQuotaPacing: background work is paced to the share, not burst.
func TestQuotaPacing(t *testing.T) {
	c := newVClock()
	q := newUserQuota(0.6, c.now, c.sleep) // 150 units/s, bucket 300
	ctx := context.Background()
	t0 := c.now()
	for range 100 {
		release, err := q.acquire(ctx, 125, prioBackground)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	// 12,500 units: the first 300 from the bucket, the rest at 150/s.
	got, want := c.now().Sub(t0), time.Duration((12500-300)/150)*time.Second
	if got < want-time.Second || got > want+time.Second {
		t.Fatalf("100 batches took %v, want about %v", got, want)
	}
}

// TestQuotaBackoff: rate-limit answers pause the budget 2 s, 4 s, 8 s …
// (±20 %), never less than Retry-After; a success ends the incident.
func TestQuotaBackoff(t *testing.T) {
	c := newVClock()
	q := newUserQuota(0.6, c.now, c.sleep)
	for i, base := range []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second} {
		d := q.throttled(0)
		if d < base*8/10 || d > base*12/10 {
			t.Fatalf("throttle %d paused %v, want about %v", i+1, d, base)
		}
		c.advance(d)
	}
	if d := q.throttled(45 * time.Second); d < 45*time.Second {
		t.Fatalf("Retry-After 45s paused only %v", d)
	}
	c.advance(time.Minute)
	q.succeeded()
	if d := q.throttled(0); d > 3*time.Second {
		t.Fatalf("after a success the back-off starts small again, got %v", d)
	}
	// A paused budget holds background and interactive calls alike.
	t0 := c.now()
	release, _ := q.acquire(context.Background(), 5, prioInteractive)
	release()
	if c.now().Sub(t0) < time.Second {
		t.Fatal("call went out during the pause")
	}
}

// TestQuotaInteractiveFirst: with background work saturating the budget
// from several goroutines (real clock), calls a person waits for still go
// out at once, and the total stays within the share.
func TestQuotaInteractiveFirst(t *testing.T) {
	q := newUserQuota(0.2, time.Now, sleepCtx) // 50 units/s, bucket 100
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	done := make(chan int)
	start := time.Now()
	for range 3 {
		go func() {
			n := 0
			for {
				release, err := q.acquire(ctx, 25, prioBackground)
				if err != nil {
					done <- n
					return
				}
				n += 25
				release()
			}
		}()
	}
	time.Sleep(200 * time.Millisecond) // the bucket is empty now
	var worst time.Duration
	for range 8 {
		t0 := time.Now()
		release, err := q.acquire(context.Background(), 5, prioInteractive)
		if err != nil {
			t.Fatal(err)
		}
		release()
		worst = max(worst, time.Since(t0))
		time.Sleep(100 * time.Millisecond)
	}
	bg := 0
	for range 3 {
		bg += <-done
	}
	elapsed := time.Since(start)
	if worst > 50*time.Millisecond {
		t.Fatalf("an interactive call waited %v behind background work", worst)
	}
	if limit := 100 + 50*elapsed.Seconds() + 25; float64(bg) > limit {
		t.Fatalf("background took %d units in %v (limit %.0f)", bg, elapsed, limit)
	}
}

// TestGmailInteractiveAheadOfBackfill: while a backfill keeps the budget
// empty, opening a message (FetchRaw on the second adapter of the same
// user) goes out at once.
func TestGmailInteractiveAheadOfBackfill(t *testing.T) {
	f := newFakeGmail(t)
	srv := f.server()
	msgs := f.seed(3000)
	f.withQuota(15000)
	syncer, opener := f.adapter(srv), f.adapter(srv)
	syncer.sleep, opener.sleep = f.clock.sleep, f.clock.sleep
	var state []byte
	for range 3 {
		res, err := syncer.Sync(context.Background(), state, &countSink{}, provider.SyncOptions{BatchSize: 200})
		if err != nil {
			t.Fatal(err)
		}
		state = res.State
	}
	t0 := f.clock.now()
	if _, err := opener.FetchRaw(context.Background(), provider.MessageRef{RemoteID: msgs[10].ID}); err != nil {
		t.Fatal(err)
	}
	// One request's latency (100 ms in the fake), no wait for budget.
	if d := f.clock.now().Sub(t0); d > 150*time.Millisecond {
		t.Fatalf("opening a message during the backfill took %v", d)
	}
	if f.quota.stats().trips != 0 {
		t.Fatalf("tripped Google's limit: %+v", f.quota.stats())
	}
}
