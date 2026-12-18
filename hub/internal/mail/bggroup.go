package mail

import "sync"

// bgGroup counts background goroutines like a sync.WaitGroup, but work may
// be added while someone waits: sync workers start read-ahead and prefetch
// at any time, also while the service is stopping (a WaitGroup forbids an
// Add from zero concurrent with Wait). Wait returns once the count is zero;
// work added after that sees its cancelled context and is waited for by the
// next Wait.
type bgGroup struct {
	mu   sync.Mutex
	n    int
	zero *sync.Cond
}

func (g *bgGroup) Add(delta int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.n += delta
	if g.n < 0 {
		panic("mail: negative background count")
	}
	if g.n == 0 && g.zero != nil {
		g.zero.Broadcast()
	}
}

func (g *bgGroup) Done() { g.Add(-1) }

func (g *bgGroup) Wait() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.zero == nil {
		g.zero = sync.NewCond(&g.mu)
	}
	for g.n > 0 {
		g.zero.Wait()
	}
}
