package query

import (
	"testing"
	"time"
)

func TestAgeCutoff(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		q    string
		want time.Time
		ok   bool
	}{
		{"older_than:7d", now.AddDate(0, 0, -7), true},
		{"from:news older_than:2w", now.AddDate(0, 0, -14), true},
		{"older_than:1m older_than:7d", now.AddDate(0, -1, 0), true},
		{"-newer_than:3d in:inbox", now.AddDate(0, 0, -3), true},
		{"older_than:12h", now.Add(-12 * time.Hour), true},
		{"newer_than:7d", time.Time{}, false},
		{"-older_than:7d", time.Time{}, false},
		{"older_than:7d OR from:x", time.Time{}, false},
		{"from:news", time.Time{}, false},
	}
	for _, c := range cases {
		n, err := Parse(c.q)
		if err != nil {
			t.Fatalf("%q: %v", c.q, err)
		}
		got, ok := AgeCutoff(n, now)
		if ok != c.ok || !got.Equal(c.want) {
			t.Errorf("%q: %v %v, want %v %v", c.q, got, ok, c.want, c.ok)
		}
	}
}
