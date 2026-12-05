package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestOpenMigrateAndFeatures(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, filepath.Join(dir, "hub.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Multi-statement exec + FTS5 availability.
	err = s.Tx(ctx, func(tx *Tx) error {
		_, err := tx.Exec(`CREATE VIRTUAL TABLE t_fts USING fts5(subject, body, tokenize='unicode61 remove_diacritics 2');
			INSERT INTO t_fts(subject, body) VALUES ('Quarterly report', 'Numbers for Q3 are attached');
			INSERT INTO t_fts(subject, body) VALUES ('Lunch?', 'Café at noon');`)
		return err
	})
	if err != nil {
		t.Fatalf("fts5/multi-statement: %v", err)
	}
	var n int
	if err := s.R.QueryRow(`SELECT count(*) FROM t_fts WHERE t_fts MATCH 'cafe'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("fts match: n=%d err=%v", n, err)
	}

	// Concurrent writers serialize without SQLITE_BUSY.
	if err := s.Tx(ctx, func(tx *Tx) error {
		_, err := tx.Exec(`CREATE TABLE c (v INTEGER)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- s.Tx(ctx, func(tx *Tx) error {
				_, err := tx.Exec(`INSERT INTO c(v) VALUES (?)`, i)
				return err
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent tx: %v", err)
		}
	}
	committed := false
	if err := s.Tx(ctx, func(tx *Tx) error {
		tx.OnCommit(func() { committed = true })
		return nil
	}); err != nil || !committed {
		t.Fatalf("OnCommit: committed=%v err=%v", committed, err)
	}

	// Backup via VACUUM INTO with a bound parameter.
	dest := filepath.Join(dir, "backups", "b.db")
	if err := s.BackupTo(ctx, dest); err != nil {
		t.Fatal(err)
	}
	b, err := Open(ctx, dest, "")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.R.QueryRow(`SELECT count(*) FROM c`).Scan(&n); err != nil || n != 50 {
		t.Fatalf("backup content: n=%d err=%v", n, err)
	}
}

func queryPlan(t *testing.T, db interface {
	Query(string, ...any) (*sql.Rows, error)
}, q string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a, b, c int
		var d string
		if err := rows.Scan(&a, &b, &c, &d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return strings.Join(out, " | ")
}

// TestOptimizeReachesOpenReaders: statistics written by Optimize must change
// the plans of reader connections that were already open (they load
// sqlite_stat1 only with the schema), and a reopened database has them from
// the start.
func TestOptimizeReachesOpenReaders(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hub.db")
	s, err := Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// One owner with many groups: without statistics SQLite assumes
	// "owner = ?" matches about 10 rows and prefers its index.
	err = s.Tx(ctx, func(tx *Tx) error {
		if _, err := tx.Exec(`CREATE TABLE opt_items (id INTEGER PRIMARY KEY, owner TEXT NOT NULL, grp TEXT NOT NULL, tag TEXT NOT NULL);
			CREATE INDEX opt_items_owner ON opt_items(owner, tag);
			CREATE INDEX opt_items_grp ON opt_items(grp)`); err != nil {
			return err
		}
		for i := 0; i < 5000; i++ {
			if _, err := tx.Exec(`INSERT INTO opt_items(owner, grp, tag) VALUES ('u1', ?, ?)`, i/2, i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	const q = `SELECT id FROM opt_items WHERE owner = 'u1' AND grp IN ('1', '2', '3')`
	// Use every reader connection once so all of them have the schema loaded.
	conns := make([]*sql.Conn, 0, 4)
	for i := 0; i < 4; i++ {
		c, err := s.R.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err := c.QueryRowContext(ctx, `SELECT COUNT(*) FROM opt_items`).Scan(&n); err != nil || n != 5000 {
			t.Fatalf("count %d %v", n, err)
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Close()
	}
	if s.HasStats(ctx, "opt_items") {
		t.Fatal("statistics exist before Optimize")
	}
	if err := s.Optimize(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.HasStats(ctx, "opt_items") {
		t.Fatal("Optimize wrote no statistics")
	}
	for i := 0; i < 4; i++ {
		c, err := s.R.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		// A real statement notices the changed schema cookie and reloads.
		var n int
		if err := c.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		rows, err := c.QueryContext(ctx, "EXPLAIN QUERY PLAN "+q)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var a, b, x int
			var d string
			_ = rows.Scan(&a, &b, &x, &d)
			plan = append(plan, d)
		}
		rows.Close()
		conns[i] = c
		if p := strings.Join(plan, " | "); !strings.Contains(p, "opt_items_grp") {
			t.Fatalf("reader %d still plans without statistics: %s", i, p)
		}
	}
	for _, c := range conns {
		c.Close()
	}
	// A second call with unchanged tables is a no-op (no schema churn).
	var v1, v2 int
	_ = s.R.QueryRow(`PRAGMA schema_version`).Scan(&v1)
	if err := s.Optimize(ctx); err != nil {
		t.Fatal(err)
	}
	_ = s.R.QueryRow(`PRAGMA schema_version`).Scan(&v2)
	if v1 != v2 {
		t.Fatalf("Optimize without changes bumped the schema version (%d -> %d)", v1, v2)
	}
	// Analyze always re-samples.
	if err := s.Analyze(ctx); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2, err := Open(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if p := queryPlan(t, s2.R, q); !strings.Contains(p, "opt_items_grp") {
		t.Fatalf("reopened database plans without statistics: %s", p)
	}
}

// TestNested: a failing nested unit undoes only its own writes and callbacks.
func TestNested(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "hub.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var ran []string
	boom := errors.New("boom")
	err = s.Tx(ctx, func(tx *Tx) error {
		if _, err := tx.Exec(`CREATE TABLE n (v TEXT)`); err != nil {
			return err
		}
		for _, v := range []string{"a", "bad", "c"} {
			nerr := tx.Nested(func() error {
				if _, err := tx.Exec(`INSERT INTO n(v) VALUES (?)`, v); err != nil {
					return err
				}
				tx.OnCommit(func() { ran = append(ran, v) })
				if v == "bad" {
					return boom
				}
				// Nesting inside a unit works too.
				return tx.Nested(func() error {
					_, err := tx.Exec(`INSERT INTO n(v) VALUES (?)`, v+"-inner")
					return err
				})
			})
			if v == "bad" && !errors.Is(nerr, boom) {
				t.Fatalf("nested error = %v", nerr)
			}
			if v != "bad" && nerr != nil {
				return nerr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.R.Query(`SELECT v FROM n ORDER BY v`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var v string
		_ = rows.Scan(&v)
		got = append(got, v)
	}
	if strings.Join(got, ",") != "a,a-inner,c,c-inner" {
		t.Fatalf("rows after nested rollback: %v", got)
	}
	if strings.Join(ran, ",") != "a,c" {
		t.Fatalf("OnCommit callbacks: %v", ran)
	}
}
