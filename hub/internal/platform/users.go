package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
)

// queryer is satisfied by *sql.DB (Store.R) and *store.Tx, so read helpers
// can run inside or outside a transaction.
type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// User is the protocol User.
type User struct {
	ID           string `json:"id"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	TOTPEnabled  bool   `json:"totpEnabled"`
	PasskeyCount int    `json:"passkeyCount"`
	CreatedAt    string `json:"createdAt"`
	// ZeroAccess: the account has an encryption password (docs/dev/ZERO-ACCESS.md).
	ZeroAccess bool `json:"zeroAccess,omitempty"`
}

// userRow is a users table row.
type userRow struct {
	ID           string
	Email        string
	Name         string
	Role         string
	PasswordHash sql.NullString
	TOTPSecret   []byte
	TOTPPending  []byte
	TOTPLastStep int64
	OIDCSubject  sql.NullString
	WebAuthnID   []byte
	Disabled     bool
	DeleteReq    bool // deletion requested via the CLI; treated like disabled
	CreatedAt    string
}

func (u *userRow) totpEnabled() bool { return len(u.TOTPSecret) > 0 }
func (u *userRow) hasPassword() bool { return u.PasswordHash.Valid && u.PasswordHash.String != "" }

const userCols = `id, email, name, role, password_hash, totp_secret, totp_pending, totp_last_step,
	oidc_subject, webauthn_id, disabled, delete_requested, created_at`

type scanner interface{ Scan(dest ...any) error }

func scanUser(s scanner) (*userRow, error) {
	var u userRow
	var disabled, delReq int
	err := s.Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.PasswordHash, &u.TOTPSecret, &u.TOTPPending,
		&u.TOTPLastStep, &u.OIDCSubject, &u.WebAuthnID, &disabled, &delReq, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Disabled = disabled != 0 || delReq != 0
	u.DeleteReq = delReq != 0
	return &u, nil
}

func getUser(ctx context.Context, q queryer, id string) (*userRow, error) {
	return scanUser(q.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func getUserByEmail(ctx context.Context, q queryer, email string) (*userRow, error) {
	return scanUser(q.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE email = ?`, email))
}

func countUsers(ctx context.Context, q queryer) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func countAdmins(ctx context.Context, q queryer) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0 AND delete_requested = 0`).Scan(&n)
	return n, err
}

// userJSON converts a row to the protocol User.
func userJSON(ctx context.Context, q queryer, u *userRow) (User, error) {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM passkeys WHERE user_id = ?`, u.ID).Scan(&n); err != nil {
		return User{}, err
	}
	za, err := zeroAccessUser(ctx, q, u.ID)
	if err != nil {
		return User{}, err
	}
	return User{
		ZeroAccess:   za,
		ID:           u.ID,
		Email:        u.Email,
		Name:         u.Name,
		Role:         u.Role,
		TOTPEnabled:  u.totpEnabled(),
		PasskeyCount: n,
		CreatedAt:    u.CreatedAt,
	}, nil
}

// emitUser appends a `user` change with the current row state (inside tx).
func (p *Platform) emitUser(ctx context.Context, tx *store.Tx, userID string) error {
	u, err := getUser(ctx, tx, userID)
	if err != nil {
		return err
	}
	uj, err := userJSON(ctx, tx, u)
	if err != nil {
		return err
	}
	return p.d.Changes.Upsert(tx, userID, "user", userID, uj)
}

// newUser describes a user to create.
type newUser struct {
	Email        string
	Name         string
	Role         string
	PasswordHash string // "" for SSO-only users
	OIDCSubject  string
}

// createUser inserts the user, creates their vault key and appends the
// change, all inside tx.
func (p *Platform) createUser(ctx context.Context, tx *store.Tx, nu newUser) (*userRow, error) {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE email = ?`, nu.Email).Scan(&exists); err != nil {
		return nil, err
	}
	if exists > 0 {
		return nil, httpx.Conflict("An account with this email address already exists", nil)
	}
	if nu.Role != core.RoleAdmin {
		nu.Role = core.RoleMember
	}
	handle := make([]byte, 32)
	if _, err := rand.Read(handle); err != nil {
		return nil, err
	}
	id := ids.New(ids.User)
	now := store.Now()
	var pw, sub any
	if nu.PasswordHash != "" {
		pw = nu.PasswordHash
	}
	if nu.OIDCSubject != "" {
		sub = nu.OIDCSubject
	}
	if _, err := tx.Exec(`INSERT INTO users(id, email, name, role, password_hash, oidc_subject, webauthn_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, nu.Email, nu.Name, nu.Role, pw, sub, handle, now, now); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, httpx.Conflict("An account with this email address already exists", nil)
		}
		return nil, err
	}
	if err := p.d.Vault.CreateUserKey(tx, id); err != nil {
		return nil, err
	}
	if err := p.emitUser(ctx, tx, id); err != nil {
		return nil, err
	}
	return getUser(ctx, tx, id)
}

// ─── validation ───

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// validEmail checks a normalized address (no display name, one @, sane length).
func validEmail(s string) bool {
	if s == "" || len(s) > 254 || strings.ContainsAny(s, " \t\r\n<>") {
		return false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || !strings.EqualFold(a.Address, s) {
		return false
	}
	at := strings.LastIndexByte(s, '@')
	return at > 0 && at < len(s)-1
}

func checkEmail(raw string) (string, error) {
	e := normalizeEmail(raw)
	if !validEmail(e) {
		return "", httpx.BadRequest("Enter a valid email address")
	}
	return e, nil
}

func checkName(raw string) (string, error) {
	n := strings.TrimSpace(raw)
	if n == "" {
		return "", httpx.BadRequest("Name is required")
	}
	if utf8.RuneCountInString(n) > 100 {
		return "", httpx.BadRequest("Name is too long (max 100 characters)")
	}
	return n, nil
}

const minPasswordLen = 10

func checkPassword(pw string) error {
	if utf8.RuneCountInString(pw) < minPasswordLen {
		return httpx.BadRequest("Password must be at least %d characters", minPasswordLen)
	}
	if len(pw) > 1024 {
		return httpx.BadRequest("Password is too long")
	}
	return nil
}

func checkClient(c string) error {
	switch c {
	case core.ClientWeb, core.ClientDesktop, core.ClientIOS, core.ClientAndroid:
		return nil
	}
	return httpx.BadRequest("client must be one of web, desktop, ios, android")
}

func checkRole(r string) error {
	if r == core.RoleAdmin || r == core.RoleMember {
		return nil
	}
	return httpx.BadRequest("role must be admin or member")
}

func notFoundIfMissing(err error, what string) error {
	if errors.Is(err, store.ErrNotFound) {
		return httpx.NotFound(what)
	}
	return err
}

var errInvalidCredentials = httpx.E(http.StatusUnauthorized, httpx.CodeUnauthorized, "Incorrect email or password")
