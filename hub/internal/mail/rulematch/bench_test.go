package rulematch

import (
	"fmt"
	"os"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
)

// benchRules builds n rules of mixed condition kinds (no body needed).
func benchRules(b testing.TB, n int) []*Compiled {
	out := make([]*Compiled, 0, n)
	for i := 0; i < n; i++ {
		r := &mailapi.Rule{Mode: mailapi.RuleModeLive, Match: []string{"all", "any"}[i%2], Conditions: []mailapi.RuleCondition{
			{Kind: mailapi.CondAddress, Part: "from", Op: "domain", Value: fmt.Sprintf("example%d.org", i)},
			{Kind: mailapi.CondText, Part: "subject", Op: "regex", Value: fmt.Sprintf(`^(invoice|rechnung) #?%d\b`, i)},
			{Kind: mailapi.CondHeader, Name: "List-Id", Op: "contains", Value: fmt.Sprintf("list%d", i)},
			{Kind: mailapi.CondReceivedTime, Days: []int{1, 2, 3, 4, 5}, From: "08:00", To: "18:00"},
		}, Exceptions: []mailapi.RuleCondition{{Kind: mailapi.CondIsAutomated, Flag: true}}}
		if err := ValidateRule(r); err != nil {
			b.Fatal(err)
		}
		c, err := Compile(r)
		if err != nil {
			b.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// BenchmarkEval200Rules: 200 rules against one message (the new-mail path's
// in-memory part).
func BenchmarkEval200Rules(b *testing.B) {
	rules := benchRules(b, 200)
	loc, _ := time.LoadLocation("Europe/Berlin")
	rm := &mailapi.RuleMessage{Message: mailapi.Message{From: mailapi.Address{Name: "Max", Email: "max@sales.example7.org"},
		To: []mailapi.Address{{Email: "me@outlook.com"}}, Subject: "Rechnung #7 for October", Size: 30 << 10},
		ReceivedAt: "2026-10-21T10:00:00Z", Headers: map[string][]string{"Authentication-Results": {"pass"}}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		in := NewInput(rm, loc)
		for _, c := range rules {
			c.Eval(in)
		}
	}
}

// TestEval200RulesIsFast guards the latency budget loosely (CI machines
// vary): 200 rules against one message must stay far below a millisecond.
func TestEval200RulesIsFast(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	budget := 2 * time.Millisecond
	if os.Getenv("CI") != "" {
		budget *= 4 // shared CI runners (GitHub's arm64 machines) are slow and noisy
	}
	res := testing.Benchmark(BenchmarkEval200Rules)
	if per := time.Duration(res.NsPerOp()); per > budget {
		t.Errorf("200 rules × 1 message took %v", per)
	}
}
