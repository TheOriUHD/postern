package mail

import (
	"context"
	"testing"
	"time"
)

// TestRunReadsContactKicks: a running Hub picks up address-book kicks.
func TestRunReadsContactKicks(t *testing.T) {
	e := newTestEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.s.Run(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	e.s.kickContactSync("mb-none")
	deadline := time.Now().Add(5 * time.Second)
	for len(e.s.contactKick) > 0 {
		if time.Now().After(deadline) {
			t.Fatal("contacts loop never read the kick")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
