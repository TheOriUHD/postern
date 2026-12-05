// Package store keeps the relay's only state: registered Hubs. A Hub is
// identified by a random id and authenticated by a random secret, of which
// only the SHA-256 hash is stored. No device tokens, no payloads.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver ("sqlite")
)

// ErrNotFound is returned when a Hub does not exist.
var ErrNotFound = errors.New("hub not found")

const timeLayout = "2006-01-02T15:04:05.000Z"

// Hub is one registration.
type Hub struct {
	ID         string
	SecretHash string
	Name       string
	Version    string
	CreatedAt  time.Time
	LastPushAt time.Time // zero if never
	Pushes     int64     // messages accepted (approximate, flushed periodically)
	Disabled   bool
}

// Store is a SQLite-backed registry of Hubs.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) <dir>/relay.db.
func Open(ctx context.Context, dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	path := filepath.Join(dir, "relay.db")
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: one writer; the relay's load is tiny
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return &Store{db: db}, nil
}

const schema = `
CREATE TABLE IF NOT EXISTS hubs (
	id           TEXT PRIMARY KEY,
	secret_hash  TEXT NOT NULL,
	name         TEXT NOT NULL DEFAULT '',
	version      TEXT NOT NULL DEFAULT '',
	created_at   TEXT NOT NULL,
	last_push_at TEXT NOT NULL DEFAULT '',
	pushes       INTEGER NOT NULL DEFAULT 0,
	disabled     INTEGER NOT NULL DEFAULT 0
);
`

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping checks the database.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// HashSecret returns the stored form of a Hub secret.
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// SecretMatches compares a presented secret with a stored hash in constant time.
func SecretMatches(secret, hash string) bool {
	h := HashSecret(secret)
	return subtle.ConstantTimeCompare([]byte(h), []byte(hash)) == 1
}

var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "hub_" + strings.ToLower(idEncoding.EncodeToString(b)), nil
}

func newSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Register creates a Hub and returns it together with its plaintext secret,
// which is never stored and cannot be recovered.
func (s *Store) Register(ctx context.Context, name, version string, now time.Time) (*Hub, string, error) {
	id, err := newID()
	if err != nil {
		return nil, "", err
	}
	secret, err := newSecret()
	if err != nil {
		return nil, "", err
	}
	h := &Hub{ID: id, SecretHash: HashSecret(secret), Name: name, Version: version, CreatedAt: now.UTC()}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO hubs (id, secret_hash, name, version, created_at) VALUES (?, ?, ?, ?, ?)`,
		h.ID, h.SecretHash, h.Name, h.Version, h.CreatedAt.Format(timeLayout))
	if err != nil {
		return nil, "", err
	}
	return h, secret, nil
}

// Get returns a Hub by id.
func (s *Store) Get(ctx context.Context, id string) (*Hub, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, secret_hash, name, version, created_at, last_push_at, pushes, disabled FROM hubs WHERE id = ?`, id)
	h, err := scanHub(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return h, err
}

type scanner interface{ Scan(dest ...any) error }

func scanHub(r scanner) (*Hub, error) {
	var h Hub
	var created, last string
	var disabled int
	if err := r.Scan(&h.ID, &h.SecretHash, &h.Name, &h.Version, &created, &last, &h.Pushes, &disabled); err != nil {
		return nil, err
	}
	h.CreatedAt, _ = time.Parse(timeLayout, created)
	if last != "" {
		h.LastPushAt, _ = time.Parse(timeLayout, last)
	}
	h.Disabled = disabled != 0
	return &h, nil
}

// List returns every Hub, oldest first.
func (s *Store) List(ctx context.Context) ([]*Hub, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, secret_hash, name, version, created_at, last_push_at, pushes, disabled FROM hubs ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Hub
	for rows.Next() {
		h, err := scanHub(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// RecordPushes adds n accepted messages and updates last_push_at.
func (s *Store) RecordPushes(ctx context.Context, id string, n int64, at time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE hubs SET pushes = pushes + ?, last_push_at = ? WHERE id = ?`,
		n, at.UTC().Format(timeLayout), id)
	return err
}

// SetDisabled blocks or unblocks a Hub.
func (s *Store) SetDisabled(ctx context.Context, id string, disabled bool) error {
	v := 0
	if disabled {
		v = 1
	}
	res, err := s.db.ExecContext(ctx, `UPDATE hubs SET disabled = ? WHERE id = ?`, v, id)
	return notFoundIfNone(res, err)
}

// Delete removes a Hub; it has to register again.
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM hubs WHERE id = ?`, id)
	return notFoundIfNone(res, err)
}

func notFoundIfNone(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
