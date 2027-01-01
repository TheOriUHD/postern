package store

// mail.db: the mail index in its own file (docs/dev/ZERO-ACCESS.md, phase 3).
//
// hub.db keeps what the Hub needs before anyone unlocked (users, sessions,
// devices, keys, Hub settings); mail.db holds everything else and is attached
// to every connection as schema "mail", so SQL finds its tables unqualified.
// On a Hub mail.db is encrypted with the index key (Adiantum VFS); in the
// device engine it is a plain file. Until OpenMail runs, mail.db is not
// attached: queries on mail tables fail, and MailReady stays open.
//
// Migrations for mail.db live in migrations/mail/ and must qualify what they
// create or change with "mail." (CREATE TABLE mail.x, CREATE INDEX mail.i ON
// x, ALTER TABLE mail.x): they run on a connection where hub.db is main.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ncruces/go-sqlite3"
	sqlitedriver "github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"

	_ "github.com/ncruces/go-sqlite3/vfs/adiantum" // registers the "adiantum" VFS
	"postern/hub/internal/textfold"
)

func init() {
	sqlite3.AutoExtension(fts5.Register)
	// fold(text): text without accents, for search filters.
	sqlite3.AutoExtension(func(c *sqlite3.Conn) error {
		return c.CreateFunction("fold", 1, sqlite3.DETERMINISTIC|sqlite3.INNOCUOUS, func(ctx sqlite3.Context, arg ...sqlite3.Value) {
			if arg[0].Type() == sqlite3.NULL {
				ctx.ResultNull()
				return
			}
			ctx.ResultText(textfold.Fold(arg[0].Text()))
		})
	})
	// "sqlite" for code that opens a database file directly (backups, doctor).
	sql.Register("sqlite", &sqlitedriver.SQLite{})
}

// MailFile is mail.db's name next to hub.db.
const MailFile = "mail.db"

// splitMarker is recorded in hub.db's schema_migrations once the mail tables
// live in mail.db. Without it mail.db is not trusted (a crash during the move,
// or hub.db restored from a backup made before phase 3) and is built again.
const splitMarker = "phase3:mail.db"

// hubTables stay in hub.db; every other table of the legacy migrations moves.
var hubTables = map[string]bool{
	"schema_migrations": true, "kv": true, "user_keys": true, "user_encryption": true, "index_keys": true,
	"users": true, "recovery_codes": true, "devices": true, "sessions": true, "push_registrations": true,
	"passkeys": true, "auth_flows": true, "pairing_codes": true, "pairing_claims": true, "invites": true,
	"security_events": true, "user_web_activity": true,
}

// ErrMailLocked means mail.db is not open yet: a user with an encryption
// password has to unlock it (POSTERN_INDEX_LOCK).
var ErrMailLocked = errors.New("store: the mail index is locked")

// ErrMailKey means mail.db can't be opened with the given key.
var ErrMailKey = errors.New("store: mail.db doesn't open with this key")

type mailState struct {
	mu     sync.Mutex // serializes OpenMail / ResetMail
	uriMu  sync.RWMutex
	uri    string // ATTACH filename; "" while mail.db is closed
	gen    atomic.Int64
	open   atomic.Bool
	ready  chan struct{}
	closer sync.Once
}

func newMailState() *mailState { return &mailState{ready: make(chan struct{})} }

func (m *mailState) attachURI() string {
	m.uriMu.RLock()
	defer m.uriMu.RUnlock()
	return m.uri
}

func (m *mailState) setURI(u string) {
	m.uriMu.Lock()
	m.uri = u
	m.uriMu.Unlock()
	m.gen.Add(1) // connections made before are dropped when next used
}

// MailPath is mail.db's path.
func (s *Store) MailPath() string { return MailPathFor(s.Path) }

// MailPathFor returns where the mail database of the database at dbPath
// lives: mail.db next to hub.db, or "<name>-mail.db" for other names
// (backups, pre-migration copies).
func MailPathFor(dbPath string) string {
	dir, base := filepath.Split(dbPath)
	if base == "hub.db" {
		return filepath.Join(dir, MailFile)
	}
	return filepath.Join(dir, strings.TrimSuffix(base, ".db")+"-mail.db")
}

// MailOpen reports whether mail.db is attached.
func (s *Store) MailOpen() bool { return s.mail.open.Load() }

// MailReady is closed once mail.db is attached.
func (s *Store) MailReady() <-chan struct{} { return s.mail.ready }

// fileURI turns a path into a "file:" URI with the given query.
func fileURI(path string, q url.Values) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	p := filepath.ToSlash(abs)
	rq := ""
	if len(q) > 0 {
		rq = "?" + q.Encode()
	}
	if !strings.HasPrefix(p, "/") {
		// Windows: file:C:/... The driver's VFS takes the path as SQLite hands it over, so
		// file:///C:/... would arrive as "/C:/..." (and file://///C:/... as a UNC path).
		return "file:" + (&url.URL{Path: p}).EscapedPath() + rq
	}
	// url.URL writes the empty authority itself: file:///home/...
	u := url.URL{Scheme: "file", Path: p, RawQuery: q.Encode()}
	return u.String()
}

// mailURIFor is the ATTACH filename of the mail database at path (key nil:
// not encrypted).
func mailURIFor(path string, key []byte) string {
	q := url.Values{}
	if key != nil {
		q.Set("vfs", "adiantum")
		q.Set("hexkey", hex.EncodeToString(key))
	}
	return fileURI(path, q)
}

// OpenMail attaches mail.db (creating it, or moving the mail tables out of
// hub.db the first time) and applies its migrations. key is the index key
// (32 bytes), or nil for a plain file (the device engine). A wrong key returns
// ErrMailKey. Calling it again once open does nothing.
func (s *Store) OpenMail(ctx context.Context, key []byte) error {
	s.mail.mu.Lock()
	defer s.mail.mu.Unlock()
	if s.mail.open.Load() {
		return nil
	}
	if key != nil && len(key) != 32 {
		return fmt.Errorf("store: index key must be 32 bytes")
	}
	split, err := s.hasMigration(ctx, splitMarker)
	if err != nil {
		return err
	}
	if !split {
		// Not trusted: built again from hub.db below.
		if err := removeDBFiles(s.MailPath()); err != nil {
			return err
		}
	}
	s.mail.setURI(mailURIFor(s.MailPath(), key))
	fail := func(err error) error {
		s.mail.setURI("")
		return err
	}
	conn, err := s.W.Conn(ctx)
	if err != nil {
		if isNotADatabase(err) {
			return fail(ErrMailKey)
		}
		return fail(err)
	}
	defer conn.Close()
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail.sqlite_master`).Scan(&n); err != nil {
		if isNotADatabase(err) {
			return fail(ErrMailKey)
		}
		return fail(fmt.Errorf("open mail.db: %w", err))
	}
	if _, err := conn.ExecContext(ctx, `PRAGMA mail.journal_mode=WAL`); err != nil {
		return fail(fmt.Errorf("mail.db journal: %w", err))
	}
	if !split {
		if err := s.splitMail(ctx, conn); err != nil {
			return fail(fmt.Errorf("move the mail tables to mail.db: %w", err))
		}
	}
	if ok, err := tableExists(ctx, conn, "mail", "mail_messages"); err != nil {
		return fail(err)
	} else if !ok {
		// An empty mail.db (its key was lost): the schema of the legacy migrations.
		if err := s.baselineMail(ctx, conn); err != nil {
			return fail(fmt.Errorf("create mail.db: %w", err))
		}
	}
	if err := s.migrateMoved(ctx, conn); err != nil {
		return fail(err)
	}
	if err := s.migrateMail(ctx, conn); err != nil {
		return fail(err)
	}
	conn.Close()
	_ = os.Chmod(s.MailPath(), 0o600)
	s.mail.open.Store(true)
	s.mail.closer.Do(func() { close(s.mail.ready) })
	return nil
}

// ResetMail deletes mail.db while it is closed: its key is lost. The next
// OpenMail creates an empty one.
func (s *Store) ResetMail() error {
	s.mail.mu.Lock()
	defer s.mail.mu.Unlock()
	if s.mail.open.Load() {
		return errors.New("store: mail.db is open")
	}
	return removeDBFiles(s.MailPath())
}

// MailExists reports whether mail.db exists on disk.
func (s *Store) MailExists() bool {
	_, err := os.Stat(s.MailPath())
	return err == nil
}

func removeDBFiles(path string) error {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func isNotADatabase(err error) bool {
	return err != nil && (errors.Is(err, sqlite3.NOTADB) || strings.Contains(err.Error(), "not a database"))
}

func (s *Store) hasMigration(ctx context.Context, name string) (bool, error) {
	var n int
	err := s.W.QueryRowContext(ctx, `SELECT COUNT(*) FROM main.schema_migrations WHERE name = ?`, name).Scan(&n)
	return n > 0, err
}

func tableExists(ctx context.Context, conn *sql.Conn, schema, name string) (bool, error) {
	var n int
	err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_list WHERE schema = ? AND name = ?`, schema, name).Scan(&n)
	return n > 0, err
}

type schemaObject struct {
	typ, name, table, sql string
}

// mailObjects lists the objects of schema src that belong in mail.db, in
// sqlite_master order: tables (and virtual tables), then indexes, then
// triggers. Shadow tables of virtual tables are left out (the virtual table
// creates them).
func mailObjects(ctx context.Context, conn *sql.Conn, src string) (tables, virtual, shadow, indexes, triggers []schemaObject, err error) {
	kinds := map[string]string{}
	rows, err := conn.QueryContext(ctx, `SELECT name, type FROM pragma_table_list WHERE schema = ?`, src)
	if err != nil {
		return
	}
	for rows.Next() {
		var n, t string
		if err = rows.Scan(&n, &t); err != nil {
			rows.Close()
			return
		}
		kinds[n] = t
	}
	rows.Close()
	rows, err = conn.QueryContext(ctx, `SELECT type, name, tbl_name, COALESCE(sql, '') FROM `+src+`.sqlite_master ORDER BY rowid`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var o schemaObject
		if err = rows.Scan(&o.typ, &o.name, &o.table, &o.sql); err != nil {
			return
		}
		if hubTables[o.table] || strings.HasPrefix(o.table, "sqlite_") || o.sql == "" {
			continue
		}
		switch o.typ {
		case "table":
			switch kinds[o.name] {
			case "shadow":
				shadow = append(shadow, o)
			case "virtual":
				virtual = append(virtual, o)
			default:
				tables = append(tables, o)
			}
		case "index":
			if kinds[o.table] != "shadow" {
				indexes = append(indexes, o)
			}
		case "trigger":
			triggers = append(triggers, o)
		}
	}
	err = rows.Err()
	return
}

var (
	createRe = regexp.MustCompile(`(?is)^\s*CREATE\s+((?:UNIQUE\s+|VIRTUAL\s+)?(?:TABLE|INDEX|TRIGGER))\s+(IF\s+NOT\s+EXISTS\s+)?`)
	// A moved table can't reference hub.db's users: SQLite has no foreign keys across files.
	userFKRe = regexp.MustCompile(`(?i)\s+REFERENCES\s+users\s*\(\s*id\s*\)(\s+ON\s+DELETE\s+CASCADE)?`)
)

// inSchema rewrites "CREATE TABLE x" as "CREATE TABLE mail.x" (also
// indexes, triggers and virtual tables).
func inSchema(sqlText, schema string) (string, error) {
	loc := createRe.FindStringSubmatchIndex(sqlText)
	if loc == nil {
		return "", fmt.Errorf("unexpected schema statement: %.60s", sqlText)
	}
	out := sqlText[:loc[1]] + schema + "." + strings.TrimLeft(sqlText[loc[1]:], " ")
	return userFKRe.ReplaceAllString(out, ""), nil
}

// copySchema creates src's mail objects in schema "mail"; with data, it
// copies their rows (shadow tables of virtual tables included, so a
// contentless full-text index moves as it is) and the AUTOINCREMENT counters.
func copySchema(ctx context.Context, conn *sql.Conn, src string, data bool) error {
	tables, virtual, shadow, indexes, triggers, err := mailObjects(ctx, conn, src)
	if err != nil {
		return err
	}
	for _, list := range [][]schemaObject{tables, virtual} {
		for _, o := range list {
			stmt, err := inSchema(o.sql, "mail")
			if err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", o.name, err)
			}
		}
	}
	if data {
		for _, list := range [][]schemaObject{tables, shadow} {
			for _, o := range list {
				q := `"` + strings.ReplaceAll(o.name, `"`, `""`) + `"`
				if _, err := conn.ExecContext(ctx, `DELETE FROM mail.`+q); err != nil {
					return fmt.Errorf("%s: %w", o.name, err)
				}
				if _, err := conn.ExecContext(ctx, `INSERT INTO mail.`+q+` SELECT * FROM `+src+`.`+q); err != nil {
					return fmt.Errorf("copy %s: %w", o.name, err)
				}
			}
		}
		if ok, err := tableExists(ctx, conn, src, "sqlite_sequence"); err != nil {
			return err
		} else if ok {
			if _, err := conn.ExecContext(ctx, `DELETE FROM mail.sqlite_sequence WHERE name IN (SELECT name FROM `+src+`.sqlite_sequence)`); err != nil && !strings.Contains(err.Error(), "no such table") {
				return err
			}
			rows, err := conn.QueryContext(ctx, `SELECT name, seq FROM `+src+`.sqlite_sequence`)
			if err != nil {
				return err
			}
			type seq struct {
				name string
				n    int64
			}
			var seqs []seq
			for rows.Next() {
				var q seq
				if err := rows.Scan(&q.name, &q.n); err != nil {
					rows.Close()
					return err
				}
				if !hubTables[q.name] {
					seqs = append(seqs, q)
				}
			}
			rows.Close()
			for _, q := range seqs {
				if _, err := conn.ExecContext(ctx, `INSERT INTO mail.sqlite_sequence(name, seq) VALUES (?, ?)`, q.name, q.n); err != nil {
					return fmt.Errorf("counter of %s: %w", q.name, err)
				}
			}
		}
	}
	for _, list := range [][]schemaObject{indexes, triggers} {
		for _, o := range list {
			stmt, err := inSchema(o.sql, "mail")
			if err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", o.name, err)
			}
		}
	}
	return nil
}

// splitMail moves the mail tables from hub.db into mail.db (once), then
// vacuums hub.db so none of their pages stay behind in plain text.
func (s *Store) splitMail(ctx context.Context, conn *sql.Conn) error {
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys=ON`)
	if err := inTx(ctx, conn, func() error { return copySchema(ctx, conn, "main", true) }); err != nil {
		return err
	}
	tables, virtual, _, _, _, err := mailObjects(ctx, conn, "main")
	if err != nil {
		return err
	}
	err = inTx(ctx, conn, func() error {
		for _, list := range [][]schemaObject{virtual, tables} {
			for _, o := range list {
				if _, err := conn.ExecContext(ctx, `DROP TABLE main."`+strings.ReplaceAll(o.name, `"`, `""`)+`"`); err != nil {
					return fmt.Errorf("drop %s: %w", o.name, err)
				}
			}
		}
		_, err := conn.ExecContext(ctx, `INSERT INTO main.schema_migrations(name, applied_at) VALUES (?, ?)`, splitMarker, Now())
		return err
	})
	if err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `VACUUM main`); err != nil {
		return fmt.Errorf("vacuum hub.db: %w", err)
	}
	_, err = conn.ExecContext(ctx, `PRAGMA main.wal_checkpoint(TRUNCATE)`)
	return err
}

// baselineMail creates the legacy mail schema in an empty mail.db: the
// legacy migrations run on a scratch file, whose mail objects are copied.
func (s *Store) baselineMail(ctx context.Context, conn *sql.Conn) error {
	scratch := filepath.Join(filepath.Dir(s.Path), ".mail-schema.tmp.db")
	_ = removeDBFiles(scratch)
	defer removeDBFiles(scratch)
	db, err := sql.Open("sqlite", fileURI(scratch, nil))
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	err = applyMigrations(ctx, db, "migrations", nil)
	db.Close()
	if err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS scratch`, fileURI(scratch, nil)); err != nil {
		return err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `DETACH DATABASE scratch`)
	return inTx(ctx, conn, func() error { return copySchema(ctx, conn, "scratch", false) })
}

// migrateMoved runs the hub.db migrations that found their table already
// moved: unqualified names now resolve to the attached mail.db.
func (s *Store) migrateMoved(ctx context.Context, conn *sql.Conn) error {
	names, err := migrationNames("migrations")
	if err != nil {
		return err
	}
	for _, name := range names {
		var n int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM main.schema_migrations WHERE name = ?`, name).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		err = inTx(ctx, conn, func() error {
			if _, err := conn.ExecContext(ctx, string(body)); err != nil {
				return err
			}
			_, err := conn.ExecContext(ctx, `INSERT INTO main.schema_migrations(name, applied_at) VALUES (?, ?)`, name, Now())
			return err
		})
		if err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

// migrateMail applies migrations/mail/*.sql to mail.db.
func (s *Store) migrateMail(ctx context.Context, conn *sql.Conn) error {
	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS mail.schema_migrations (name TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	applied := map[string]bool{}
	rows, err := conn.QueryContext(ctx, `SELECT name FROM mail.schema_migrations`)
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
	names, err := migrationNames("migrations/mail")
	if err != nil {
		return err
	}
	for _, name := range names {
		if applied[name] {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/mail/" + name)
		if err != nil {
			return err
		}
		err = inTx(ctx, conn, func() error {
			if _, err := conn.ExecContext(ctx, string(body)); err != nil {
				return err
			}
			_, err := conn.ExecContext(ctx, `INSERT INTO mail.schema_migrations(name, applied_at) VALUES (?, ?)`, name, Now())
			return err
		})
		if err != nil {
			return fmt.Errorf("mail migration %s: %w", name, err)
		}
	}
	return nil
}

// migrationNames lists the .sql files of an embedded migrations directory.
func migrationNames(dir string) ([]string, error) {
	entries, err := fs.ReadDir(migrationsFS, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func inTx(ctx context.Context, conn *sql.Conn, fn func() error) error {
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	if err := fn(); err != nil {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		return err
	}
	_, err := conn.ExecContext(ctx, `COMMIT`)
	return err
}

// ─── connections ───

// connector opens connections that attach mail.db when it is open.
type connector struct {
	base   driver.Connector
	st     *Store
	writer bool
}

func (c *connector) Driver() driver.Driver { return c.base.Driver() }

func (c *connector) Connect(ctx context.Context) (driver.Conn, error) {
	gen := c.st.mail.gen.Load() // before the URI: a race only drops this connection early
	uri := c.st.mail.attachURI()
	dc, err := c.base.Connect(ctx)
	if err != nil {
		return nil, err
	}
	sc, ok := dc.(sqlitedriver.Conn)
	if !ok {
		dc.Close()
		return nil, errors.New("store: unexpected driver connection")
	}
	if uri != "" {
		raw := sc.Raw()
		stmts := []string{
			`ATTACH DATABASE '` + strings.ReplaceAll(uri, `'`, `''`) + `' AS mail`,
			fmt.Sprintf(`PRAGMA mail.cache_size=-%d`, readerCacheKiB),
		}
		if c.writer {
			stmts[1] = fmt.Sprintf(`PRAGMA mail.cache_size=-%d`, writerCacheKiB)
			stmts = append(stmts, `PRAGMA mail.synchronous=NORMAL`)
		}
		for _, q := range stmts {
			if err := raw.Exec(q); err != nil {
				dc.Close()
				return nil, err
			}
		}
	}
	return &conn{Conn: sc, gen: gen, st: c.st}, nil
}

// conn drops itself from the pool once mail.db was attached or detached
// since it was made.
type conn struct {
	sqlitedriver.Conn
	gen int64
	st  *Store
}

func (c *conn) current() bool { return c.gen == c.st.mail.gen.Load() }

func (c *conn) IsValid() bool {
	if v, ok := c.Conn.(driver.Validator); ok && !v.IsValid() {
		return false
	}
	return c.current()
}

func (c *conn) ResetSession(ctx context.Context) error {
	if !c.current() {
		return driver.ErrBadConn
	}
	if r, ok := c.Conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if e, ok := c.Conn.(driver.ExecerContext); ok {
		return e.ExecContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

func (c *conn) CheckNamedValue(nv *driver.NamedValue) error {
	if ch, ok := c.Conn.(driver.NamedValueChecker); ok {
		return ch.CheckNamedValue(nv)
	}
	return driver.ErrSkip
}
