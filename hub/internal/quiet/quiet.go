// Package quiet tracks work that must not be cut off by a restart: a message
// being sent, an outbox step, a write to a mail provider (move, flag, delete,
// label, import) and a backup being written. The Hub installs an update only
// while nothing of that is in flight (docs/dev/UPDATES.md, "Hub").
//
// Reads (sync, body fetches, search) don't count: they are repeated after a
// restart without anyone noticing. Neither do queued operations waiting for
// their turn: they are stored and run again after a restart.
package quiet

import (
	"sort"
	"sync"
)

// Tracker counts work in flight by kind. The zero value is ready to use.
type Tracker struct {
	mu     sync.Mutex
	counts map[string]int
}

// Begin marks one piece of work of kind as started; call the returned
// function (once) when it has finished.
func (t *Tracker) Begin(kind string) (done func()) {
	t.mu.Lock()
	if t.counts == nil {
		t.counts = map[string]int{}
	}
	t.counts[kind]++
	t.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			t.mu.Lock()
			if t.counts[kind]--; t.counts[kind] <= 0 {
				delete(t.counts, kind)
			}
			t.mu.Unlock()
		})
	}
}

// Quiet reports whether nothing is in flight.
func (t *Tracker) Quiet() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.counts) == 0
}

// Busy lists the kinds of work in flight, sorted ("send", "provider write").
func (t *Tracker) Busy() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(t.counts))
	for k := range t.counts {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Kinds of work.
const (
	Send          = "send"           // an outbox item from claim to its result
	ProviderWrite = "provider write" // a change written to a mail provider
	Backup        = "backup"         // a backup being written
)

// Default is the Hub's tracker. One process runs one Hub, so a package-level
// tracker is enough; tests that need isolation use their own Tracker.
var Default = &Tracker{}

// Begin is Default.Begin.
func Begin(kind string) func() { return Default.Begin(kind) }

// IsQuiet is Default.Quiet.
func IsQuiet() bool { return Default.Quiet() }
