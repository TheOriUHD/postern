package mail

import (
	"fmt"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// The performance test lives in perf_engine_test.go (TestEnginePerformance).
// It replaced a test that inserted rows by hand and ran ANALYZE itself, which
// is exactly what production did not do: its budgets held while every real
// mailbox planned its queries without statistics.

// BenchmarkBackfillUpsert measures Sink throughput for historical mail.
func BenchmarkBackfillUpsert(b *testing.B) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(b, acct)
	mbx := e.addMailbox(userA, acct)
	base := time.Now().Add(-1000 * time.Hour)
	for i := 0; i < b.N; i++ {
		acct.Deliver("INBOX", msg(fmt.Sprintf("b%d@x", i), fmt.Sprintf("Bench %d", i), addr("B", fmt.Sprintf("s%d@x.com", i%300)),
			base.Add(time.Duration(i)*time.Second), func(m *provider.Message) {
				if i > 0 && i%4 != 0 {
					m.InReplyTo = fmt.Sprintf("b%d@x", i-1)
				}
			}))
	}
	b.ResetTimer()
	e.sync(mbx.ID)
}
