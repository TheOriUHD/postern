package mail

import (
	"sync"
	"testing"
	"time"
)

// Adds from zero while Wait runs are allowed (run with -race).
func TestBGGroupAddDuringWait(t *testing.T) {
	var g bgGroup
	for round := 0; round < 200; round++ {
		var start sync.WaitGroup
		start.Add(1)
		go func() {
			start.Done()
			for i := 0; i < 5; i++ {
				g.Add(1)
				go func() { time.Sleep(time.Microsecond); g.Done() }()
			}
		}()
		start.Wait()
		g.Wait()
	}
	g.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.n != 0 {
		t.Fatalf("count %d after the last Wait", g.n)
	}
}
