package query

import (
	"testing"
	"time"
)

func TestRankMatchAndServerTerms(t *testing.T) {
	n, err := Parse(`invoice OR receipt body:"total due" from:alice -spam subject:march after:2026-01-01 newer_than:30d in:inbox`)
	if err != nil {
		t.Fatal(err)
	}
	if got := RankMatch(n); got != `"invoice"* OR "receipt"* OR body : "total due"` {
		t.Errorf("RankMatch = %q", got)
	}
	now := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	sq := ServerTerms(n, Env{Now: now})
	if len(sq.Text) != 1 || sq.Text[0] != "total due" || len(sq.From) != 1 || sq.From[0] != "alice" ||
		len(sq.Subject) != 1 || !sq.After.Equal(now.AddDate(0, 0, -30)) || !sq.Before.IsZero() {
		t.Errorf("ServerTerms = %+v", sq)
	}
	if RankMatch(mustParse(t, "from:bob is:unread")) != "" {
		t.Error("operators alone have no rank")
	}
}

func mustParse(t *testing.T, q string) Node {
	n, err := Parse(q)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
