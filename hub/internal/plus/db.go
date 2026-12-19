package plus

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	sqlitedriver "github.com/ncruces/go-sqlite3/driver"
)

// The service's own SQLite database (plus.db). One writer connection: the
// load is a few requests a second at most, and serialising keeps SQLite
// simple. It holds no mail data and nothing that opens a customer's mail.

const schema = `
CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT NOT NULL);

CREATE TABLE IF NOT EXISTS accounts (
	id TEXT PRIMARY KEY,
	email TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	lang TEXT NOT NULL DEFAULT 'en',
	password_hash TEXT NOT NULL,
	totp_secret BLOB,            -- sealed with the service key
	totp_pending BLOB,
	totp_last_step INTEGER NOT NULL DEFAULT 0,
	webauthn_id BLOB NOT NULL,
	operator INTEGER NOT NULL DEFAULT 0,
	suspended_at TEXT,
	suspend_reason TEXT,
	pending_email TEXT,
	hub_id TEXT,                 -- the Hub this account uses (own or family)
	hub_user_id TEXT,            -- the account's user id on that Hub
	hub_role TEXT,               -- owner | member
	encryption_set_at TEXT,
	billing_customer_id TEXT,
	closed_at TEXT,
	last_seen_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS accounts_hub ON accounts(hub_id);

CREATE TABLE IF NOT EXISTS recovery_codes (
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	code_hash TEXT NOT NULL,
	used_at TEXT
);

CREATE TABLE IF NOT EXISTS passkeys (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	credential_id BLOB NOT NULL UNIQUE,
	credential BLOB NOT NULL,     -- JSON webauthn.Credential
	name TEXT NOT NULL,
	created_at TEXT NOT NULL,
	last_used_at TEXT
);

CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	token_hash TEXT NOT NULL UNIQUE,
	device TEXT NOT NULL,
	ip TEXT NOT NULL,
	amr TEXT NOT NULL,            -- how they signed in: pwd, pwd otp, hwk
	auth_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_account ON sessions(account_id);

-- Short-lived flows: sign-up and reset codes, MFA tokens, WebAuthn
-- challenges, OIDC codes. data is JSON; secrets are stored hashed.
CREATE TABLE IF NOT EXISTS flows (
	id TEXT PRIMARY KEY,          -- hash of the token
	kind TEXT NOT NULL,
	account_id TEXT,
	email TEXT,
	data TEXT NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS flows_expiry ON flows(expires_at);

CREATE TABLE IF NOT EXISTS hubs (
	id TEXT PRIMARY KEY,
	owner_account_id TEXT NOT NULL,
	status TEXT NOT NULL,         -- provisioning | running | stopped | failed | deleting | deleted
	secret BLOB NOT NULL,         -- sealed shared secret
	port INTEGER,                 -- local provisioner
	error TEXT,
	version TEXT,
	users INTEGER NOT NULL DEFAULT 0,
	mailboxes INTEGER NOT NULL DEFAULT 0,
	storage_bytes INTEGER NOT NULL DEFAULT 0,
	index_locked INTEGER NOT NULL DEFAULT 0,
	health_ok INTEGER NOT NULL DEFAULT 0,
	health_error TEXT,
	checked_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	deleted_at TEXT
);

CREATE TABLE IF NOT EXISTS subscriptions (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL,     -- the owner
	hub_id TEXT NOT NULL,
	plan TEXT NOT NULL,
	period TEXT NOT NULL,
	status TEXT NOT NULL,         -- trial | active | past_due | canceled | read_only | deleted
	trial_ends_at TEXT,
	period_ends_at TEXT,
	cancel_at_period_end INTEGER NOT NULL DEFAULT 0,
	grace_ends_at TEXT,
	read_only_ends_at TEXT,
	provider_subscription_id TEXT,
	coupon TEXT,
	pm_brand TEXT, pm_last4 TEXT, pm_exp_month INTEGER, pm_exp_year INTEGER,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS subscriptions_account ON subscriptions(account_id);

CREATE TABLE IF NOT EXISTS invoices (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL,
	subscription_id TEXT NOT NULL,
	number TEXT NOT NULL UNIQUE,
	provider_invoice_id TEXT UNIQUE,
	description TEXT NOT NULL,
	period_start TEXT, period_end TEXT,
	subtotal INTEGER NOT NULL, discount INTEGER NOT NULL, tax INTEGER NOT NULL, total INTEGER NOT NULL,
	currency TEXT NOT NULL,
	status TEXT NOT NULL,          -- paid | open | failed | refunded
	bill_name TEXT NOT NULL, bill_email TEXT NOT NULL,
	issued_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS invoices_account ON invoices(account_id);

CREATE TABLE IF NOT EXISTS family_invites (
	id TEXT PRIMARY KEY,
	hub_id TEXT NOT NULL,
	email TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	invited_by TEXT NOT NULL,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	accepted_at TEXT,
	revoked_at TEXT
);

CREATE TABLE IF NOT EXISTS beta_codes (
	code TEXT PRIMARY KEY,
	note TEXT NOT NULL DEFAULT '',
	max_uses INTEGER NOT NULL DEFAULT 1,
	uses INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	expires_at TEXT
);

CREATE TABLE IF NOT EXISTS exports (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL,
	status TEXT NOT NULL,          -- building | ready | failed | expired
	size INTEGER NOT NULL DEFAULT 0,
	error TEXT,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS audit (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	account_id TEXT,
	actor TEXT NOT NULL,           -- self | operator:<id> | system
	action TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS audit_account ON audit(account_id, id);

-- Lifecycle emails already sent (one per subscription, kind and date).
CREATE TABLE IF NOT EXISTS notices (
	subscription_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	sent_at TEXT NOT NULL,
	PRIMARY KEY (subscription_id, kind)
);

CREATE TABLE IF NOT EXISTS webhook_events (
	id TEXT PRIMARY KEY,
	type TEXT NOT NULL,
	received_at TEXT NOT NULL
);

-- The fake payment provider's own state (a real merchant of record keeps
-- this on its side).
CREATE TABLE IF NOT EXISTS fake_customers (
	id TEXT PRIMARY KEY, email TEXT NOT NULL, name TEXT NOT NULL,
	card_brand TEXT, card_last4 TEXT, card_exp_month INTEGER, card_exp_year INTEGER, card_fails_later INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS fake_subscriptions (
	id TEXT PRIMARY KEY, customer_id TEXT NOT NULL, reference TEXT NOT NULL,
	plan TEXT NOT NULL, period TEXT NOT NULL, coupon TEXT,
	status TEXT NOT NULL,           -- active | past_due | canceled
	period_start TEXT NOT NULL, period_end TEXT NOT NULL,
	cancel_at_period_end INTEGER NOT NULL DEFAULT 0,
	failed_attempts INTEGER NOT NULL DEFAULT 0, next_retry_at TEXT,
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS fake_checkouts (
	id TEXT PRIMARY KEY, mode TEXT NOT NULL, customer_id TEXT NOT NULL, reference TEXT NOT NULL,
	subscription_id TEXT, plan TEXT, period TEXT, coupon TEXT, anchor TEXT,
	status TEXT NOT NULL, return_url TEXT NOT NULL, created_at TEXT NOT NULL, expires_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS fake_outbox (
	id TEXT PRIMARY KEY, body TEXT NOT NULL, attempts INTEGER NOT NULL DEFAULT 0,
	next_at TEXT NOT NULL, delivered_at TEXT, created_at TEXT NOT NULL
);
`

// DB is the service database.
type DB struct{ *sql.DB }

func openDB(ctx context.Context, path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	q := url.Values{"_pragma": {"busy_timeout(10000)", "foreign_keys(1)", "journal_mode(WAL)", "synchronous(NORMAL)"}}
	q.Set("_txlock", "immediate")
	connector, err := (&sqlitedriver.SQLite{}).OpenConnector("file:" + (&url.URL{Path: path}).EscapedPath() + "?" + q.Encode())
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("plus: schema: %w", err)
	}
	// Columns added after the first release.
	if _, err := db.ExecContext(ctx, `ALTER TABLE accounts ADD COLUMN via_invite INTEGER NOT NULL DEFAULT 0`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("plus: migrate: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return &DB{db}, nil
}

// tx runs fn in a transaction.
func (db *DB) tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	t, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(t); err != nil {
		_ = t.Rollback()
		return err
	}
	return t.Commit()
}

func (db *DB) getKV(ctx context.Context, key string) (string, error) {
	var v string
	err := db.QueryRowContext(ctx, `SELECT value FROM kv WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (db *DB) setKV(ctx context.Context, key, value string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO kv(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Times are stored as RFC 3339 in UTC with milliseconds.
const timeFormat = "2006-01-02T15:04:05.000Z07:00"

func ts(t time.Time) string { return t.UTC().Format(timeFormat) }

func parseTS(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func nullTS(s sql.NullString) *string {
	if !s.Valid || s.String == "" {
		return nil
	}
	v := s.String
	return &v
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
