// Package store owns the Hub's SQLite database: connection pools, schema
// migrations, transactions and small shared helpers.
//
// Concurrency rules (read before writing code that uses the store):
//
//   - All writes go through Store.Tx. There is exactly ONE writer connection.
//   - Never call Store.Tx (or use Store.W) from inside a Tx callback: that
//     deadlocks. Pass the *Tx down instead.
//   - Never do network I/O (IMAP, HTTP, SMTP) inside a Tx. Fetch first, then
//     write in a short transaction.
//   - Reads outside a transaction use Store.R (a pool of read-only connections;
//     WAL mode lets them run while a write is in progress).
//   - The query planner needs statistics (sqlite_stat1) to pick good plans.
//     Open refreshes them, and whoever grows a table a lot (a mail backfill)
//     calls Store.Optimize when done. Queries on hot paths must still be
//     written so the right index is the only sensible one without statistics
//     (a new database has none until its first tables fill up): SQLite
//     assumes any equality on an index's first column matches about 10 rows,
//     so "user_id = ? AND thread_id = ?" may walk a user_id index over the
//     whole mailbox. Write "+user_id = ?" for the column that only filters;
//     the unary plus keeps the term out of index selection.
//
// Migrations are plain .sql files embedded from ./migrations and applied in
// lexical order. Number ranges are owned by different parts of the Hub:
//
//	0000-0999 core (this package, changelog, vault)
//	1000-1999 platform (auth, devices, settings, admin)
//	2000-2999 mail (mailboxes, messages, threads, ...)
//
// Those all run on hub.db. Since phase 3 of zero-access encryption the mail
// tables live in mail.db (see mail.go): new tables and changes to them go in
// migrations/mail/, qualified with "mail.". migrations/*.sql is for hub.db's
// own tables (users, sessions, devices, keys, kv).
//
// Never edit a migration that has been committed; add a new one.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	sqlitedriver "github.com/ncruces/go-sqlite3/driver"
)

//go:embed migrations
var migrationsFS embed.FS

// Store wraps the database.
type Store struct {
	Path string
	W    *sql.DB // single writer connection; use via Tx
	R    *sql.DB // read-only pool
	mail *mailState
}

// Tx is a write transaction. Register callbacks with OnCommit to run code
// (e.g. notify subscribers) only after a successful commit.
type Tx struct {
	*sql.Tx
	onCommit []func()
	depth    int
}

// OnCommit schedules f to run after the transaction commits successfully.
func (t *Tx) OnCommit(f func()) { t.onCommit = append(t.onCommit, f) }

// Nested runs fn inside a savepoint. When fn fails, only what fn wrote is
// undone (and the OnCommit callbacks it registered are dropped); the
// transaction itself goes on and Nested returns fn's error. Use it to run
// several independent units of work in one transaction, each of which may
// fail on its own.
func (t *Tx) Nested(fn func() error) error {
	callbacks := len(t.onCommit)
	t.depth++
	name := fmt.Sprintf("nested_%d", t.depth)
	defer func() { t.depth-- }()
	if _, err := t.Exec("SAVEPOINT " + name); err != nil {
		return fmt.Errorf("savepoint: %w", err)
	}
	if err := fn(); err != nil {
		t.onCommit = t.onCommit[:callbacks]
		if _, rerr := t.Exec("ROLLBACK TO " + name + "; RELEASE " + name); rerr != nil {
			return errors.Join(err, fmt.Errorf("rollback to savepoint: %w", rerr))
		}
		return err
	}
	if _, err := t.Exec("RELEASE " + name); err != nil {
		return fmt.Errorf("release savepoint: %w", err)
	}
	return nil
}

// ErrNotFound is returned by helpers when a row does not exist.
var ErrNotFound = errors.New("store: not found")

// Page cache per connection, in KiB (SQLite's default is 2 MiB, far below a
// mailbox's indexes). Kept modest: the same engine runs inside the phone app
// and every reader connection has its own cache. No mmap: on iOS a mapped
// database that becomes unreadable while the device is locked kills the
// process instead of returning an error.
const (
	writerCacheKiB = 16 << 10
	readerCacheKiB = 8 << 10
)

func dsn(path string, readOnly bool) string {
	q := url.Values{"_pragma": {
		"busy_timeout(15000)",
		"foreign_keys(1)",
		"temp_store(MEMORY)",
	}}
	if readOnly {
		q["_pragma"] = append(q["_pragma"], "query_only(1)", fmt.Sprintf("cache_size(-%d)", readerCacheKiB))
		q.Set("_txlock", "deferred")
	} else {
		q["_pragma"] = append(q["_pragma"], "journal_mode(WAL)", "synchronous(NORMAL)", fmt.Sprintf("cache_size(-%d)", writerCacheKiB))
		q.Set("_txlock", "immediate")
	}
	return fileURI(path, q)
}

// openPool opens a pool whose connections attach mail.db once it is open.
func (s *Store) openPool(path string, readOnly bool) (*sql.DB, error) {
	base, err := (&sqlitedriver.SQLite{}).OpenConnector(dsn(path, readOnly))
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(&connector{base: base, st: s, writer: !readOnly}), nil
}

// Open opens (creating if necessary) the database at path and applies pending
// migrations. If the database already existed and migrations are pending, a
// backup is written to backupDir first ("" disables the backup).
func Open(ctx context.Context, path, backupDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	_, statErr := os.Stat(path)
	isNew := errors.Is(statErr, os.ErrNotExist)

	s := &Store{Path: path, mail: newMailState()}
	w, err := s.openPool(path, false)
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	w.SetMaxIdleConns(1)
	w.SetConnMaxLifetime(0)
	if err := w.PingContext(ctx); err != nil {
		w.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	_ = os.Chmod(path, 0o600)

	r, err := s.openPool(path, true)
	if err != nil {
		w.Close()
		return nil, err
	}
	n := runtime.NumCPU()
	if n < 4 {
		n = 4
	}
	r.SetMaxOpenConns(n)
	r.SetMaxIdleConns(n)

	s.W, s.R = w, r
	if err := s.migrate(ctx, isNew, backupDir); err != nil {
		s.Close()
		return nil, err
	}
	// Statistics for the query planner: a database that grew without them
	// (every database written before this existed) gets them here.
	if err := s.Optimize(ctx); err != nil {
		s.Close()
		return nil, fmt.Errorf("optimize database: %w", err)
	}
	return s, nil
}

// analysisLimit bounds the rows ANALYZE samples per index, so refreshing the
// statistics of a large mailbox takes milliseconds, not seconds.
const analysisLimit = 1000

// Optimize refreshes the query planner's statistics for tables that have none
// or that changed size a lot since they were last analyzed (PRAGMA optimize).
// It is cheap when nothing changed, so call it freely: on open, after bulk
// writes, periodically. It takes the writer connection: never call it from
// inside a Tx callback.
func (s *Store) Optimize(ctx context.Context) error {
	// 0x10002: analyze where needed (0x2), looking at every table and not only
	// the ones this connection happened to query (0x10000).
	return s.refreshStats(ctx, "PRAGMA optimize=0x10002")
}

// Analyze re-samples the statistics of every table now, whatever their age.
// Use it after a table's contents changed shape (a backfill finished).
func (s *Store) Analyze(ctx context.Context) error {
	return s.refreshStats(ctx, "ANALYZE")
}

// refreshStats runs an analysis statement and, when it changed the
// statistics, makes every other connection load them: SQLite reads
// sqlite_stat1 only together with the schema, so a connection that is already
// open (the whole read pool) would otherwise keep planning with what it loaded
// at connect time. Changing the schema cookie forces that reload.
func (s *Store) refreshStats(ctx context.Context, stmt string) error {
	conn, err := s.W.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	before := statsFingerprint(ctx, conn)
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA analysis_limit=%d", analysisLimit)); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, stmt); err != nil {
		return err
	}
	if after := statsFingerprint(ctx, conn); after == before {
		return nil
	}
	for _, schema := range s.schemas() {
		if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS `+schema+`.store_stats_reload (x INTEGER); DROP TABLE `+schema+`.store_stats_reload`); err != nil {
			return fmt.Errorf("reload statistics: %w", err)
		}
	}
	return nil
}

// schemas lists the attached databases: main (hub.db) and, once open, mail.
func (s *Store) schemas() []string {
	if s.MailOpen() {
		return []string{"main", "mail"}
	}
	return []string{"main"}
}

// statsFingerprint summarizes sqlite_stat1 of main and mail ("" while there
// is none).
func statsFingerprint(ctx context.Context, conn *sql.Conn) string {
	var b strings.Builder
	for _, schema := range []string{"main", "mail"} {
		rows, err := conn.QueryContext(ctx, `SELECT COALESCE(tbl, ''), COALESCE(idx, ''), COALESCE(stat, '') FROM `+schema+`.sqlite_stat1 ORDER BY 1, 2`)
		if err != nil {
			continue // no statistics yet, or mail.db not attached
		}
		for rows.Next() {
			var t, i, st string
			if err := rows.Scan(&t, &i, &st); err != nil {
				break
			}
			b.WriteString(schema + "\x00" + t + "\x00" + i + "\x00" + st + "\n")
		}
		rows.Close()
	}
	return b.String()
}

// HasStats reports whether the planner has statistics for table.
func (s *Store) HasStats(ctx context.Context, table string) bool {
	for _, schema := range s.schemas() {
		var n int
		if err := s.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+schema+`.sqlite_stat1 WHERE tbl = ?`, table).Scan(&n); err == nil && n > 0 {
			return true
		}
	}
	return false
}

// Close closes both pools.
func (s *Store) Close() error {
	err1 := s.R.Close()
	err2 := s.W.Close()
	return errors.Join(err1, err2)
}

// Tx runs fn inside a write transaction. fn's error rolls back.
func (s *Store) Tx(ctx context.Context, fn func(tx *Tx) error) error {
	sqlTx, err := s.W.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	tx := &Tx{Tx: sqlTx}
	if err := fn(tx); err != nil {
		_ = sqlTx.Rollback()
		return err
	}
	if err := sqlTx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	for _, f := range tx.onCommit {
		f()
	}
	return nil
}

// BackupTo writes a consistent copy of the database to dest (VACUUM INTO)
// and, while it is open, of mail.db to MailPathFor(dest), encrypted with the
// same key. dest must not exist.
func (s *Store) BackupTo(ctx context.Context, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	conn, err := s.W.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "VACUUM main INTO ?", fileURI(dest, nil)); err != nil {
		return fmt.Errorf("backup database: %w", err)
	}
	if err := os.Chmod(dest, 0o600); err != nil {
		return err
	}
	if !s.MailOpen() {
		return nil
	}
	mdest := MailPathFor(dest)
	u, err := url.Parse(s.mail.attachURI())
	if err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "VACUUM mail INTO ?", fileURI(mdest, u.Query())); err != nil {
		return fmt.Errorf("backup mail.db: %w", err)
	}
	return os.Chmod(mdest, 0o600)
}

func (s *Store) migrate(ctx context.Context, isNew bool, backupDir string) error {
	return applyMigrations(ctx, s.W, "migrations", func() error {
		if isNew || backupDir == "" {
			return nil
		}
		dest := filepath.Join(backupDir, "pre-migrate-"+time.Now().UTC().Format("20060102-150405")+".db")
		if err := s.BackupTo(ctx, dest); err != nil {
			return fmt.Errorf("pre-migration backup: %w", err)
		}
		return nil
	})
}

// applyMigrations applies the pending .sql files of an embedded directory to
// db's main schema, in order. beforeFirst (may be nil) runs once before the
// first pending migration of a database that had some applied already.
func applyMigrations(ctx context.Context, db *sql.DB, dir string, beforeFirst func() error) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("migrations table: %w", err)
	}
	applied := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT name FROM schema_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		applied[n] = true
	}
	rows.Close()

	names, err := migrationNames(dir)
	if err != nil {
		return err
	}
	var pending []string
	for _, n := range names {
		if !applied[n] {
			pending = append(pending, n)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if len(applied) > 0 && beforeFirst != nil {
		if err := beforeFirst(); err != nil {
			return err
		}
	}
	for _, name := range pending {
		body, err := migrationsFS.ReadFile(dir + "/" + name)
		if err != nil {
			return err
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			// Its table already lives in mail.db: OpenMail runs it once that is attached.
			if applied[splitMarker] && strings.Contains(err.Error(), "no such table") {
				continue
			}
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(name, applied_at) VALUES (?, ?)`, name, Now()); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

// TimeLayout is the canonical timestamp format stored in the DB and sent over
// the API: RFC 3339, UTC, millisecond precision.
const TimeLayout = "2006-01-02T15:04:05.000Z"

// Now returns the current time formatted with TimeLayout.
func Now() string { return FormatTime(time.Now()) }

// FormatTime formats t with TimeLayout ("" for the zero time).
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(TimeLayout)
}

// ParseTime parses a TimeLayout (or any RFC 3339) string. "" yields zero time.
func ParseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(TimeLayout, s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

// GetKV reads a hub-wide key/value entry (ErrNotFound if missing).
func (s *Store) GetKV(ctx context.Context, key string) (string, error) {
	var v string
	err := s.R.QueryRowContext(ctx, `SELECT value FROM kv WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// SetKV writes a hub-wide key/value entry inside tx.
func SetKV(tx *Tx, key, value string) error {
	_, err := tx.Exec(`INSERT INTO kv(key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, value, Now())
	return err
}
