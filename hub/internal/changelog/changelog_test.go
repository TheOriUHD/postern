package changelog

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"postern/hub/internal/store"
)

// Since returns each entity once, with its latest state, and reads the
// payload of that one change only.
func TestSinceCoalesces(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "hub.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.OpenMail(ctx, nil); err != nil {
		t.Fatal(err)
	}
	l := New(st)
	big := strings.Repeat("x", 4096)
	err = st.Tx(ctx, func(tx *store.Tx) error {
		for i := 0; i < 300; i++ {
			if err := l.Upsert(tx, "u1", "draft", "d1", map[string]any{"rev": i, "html": big}); err != nil {
				return err
			}
		}
		if err := l.Upsert(tx, "u1", "thread", "t1", map[string]string{"subject": "one"}); err != nil {
			return err
		}
		if err := l.Upsert(tx, "u1", "thread", "t2", map[string]string{"subject": "two"}); err != nil {
			return err
		}
		if err := l.Delete(tx, "u1", "thread", "t2"); err != nil {
			return err
		}
		return l.Upsert(tx, "u2", "thread", "other", map[string]string{"subject": "not yours"})
	})
	if err != nil {
		t.Fatal(err)
	}
	changes, next, more, err := l.Since(ctx, "u1", 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 3 || more {
		t.Fatalf("got %d changes (more=%v): %+v", len(changes), more, changes)
	}
	if c := changes[0]; c.Entity != "draft" || c.Op != OpUpsert || !strings.Contains(string(c.Data), `"rev":299`) {
		t.Fatalf("draft change: %s %s %.40s", c.Entity, c.Op, c.Data)
	}
	if c := changes[1]; c.ID != "t1" || !strings.Contains(string(c.Data), "one") {
		t.Fatalf("thread change: %+v", c)
	}
	if c := changes[2]; c.ID != "t2" || c.Op != OpDelete || c.Data != nil {
		t.Fatalf("delete change: %+v", c)
	}
	if head, _ := l.Head(ctx); next != head-1 {
		t.Fatalf("next cursor %d, head %d", next, head)
	}
	// Paging: a window cut in the middle keeps its own latest state.
	page, next2, more2, err := l.Since(ctx, "u1", 0, 100)
	if err != nil || len(page) != 1 || !more2 || next2 != 100 || !strings.Contains(string(page[0].Data), `"rev":99`) {
		t.Fatalf("first page: %d changes more=%v next=%d err=%v", len(page), more2, next2, err)
	}
	if rest, _, _, _ := l.Since(ctx, "u1", next, 100); len(rest) != 0 {
		t.Fatalf("nothing after the cursor, got %+v", rest)
	}
}
