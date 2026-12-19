package automation

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"postern/hub/internal/store"
)

// REVIEW-B #13: the worker's due queries read the partial indexes on open
// rows, not the whole table (finished rows pile up for 30 days).
func TestDueRowsUseIndex(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "hub.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.OpenMail(ctx, nil); err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{"", "mailbox_id = ? AND stage IN ('queued', 'sent')"} {
		q := dueRowsSQL
		args := []any{"2026-01-01T00:00:00Z"}
		if where != "" {
			q += " AND " + where
			args = append(args, "mbx_1")
		}
		rows, err := st.R.QueryContext(ctx, "EXPLAIN QUERY PLAN "+q+" ORDER BY next_attempt_at, id LIMIT 200", args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		p := strings.Join(plan, "; ")
		want := "USING INDEX rule_outbound_open"
		if where != "" {
			want = "USING INDEX rule_outbound_lane"
		}
		if !strings.Contains(p, want) {
			t.Errorf("where %q: plan %s, want %s", where, p, want)
		}
	}
}
