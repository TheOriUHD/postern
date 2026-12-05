package platform

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
)

const inviteTTL = 7 * 24 * time.Hour

// Invite is the protocol Invite.
type Invite struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	URL       string `json:"url"`
	Email     string `json:"email,omitempty"`
	Role      string `json:"role"`
	ExpiresAt string `json:"expiresAt"`
	CreatedAt string `json:"createdAt"`
	UsedAt    string `json:"usedAt,omitempty"`
}

type inviteRow struct {
	Invite
	email sql.NullString
	used  sql.NullString
}

const inviteCols = `id, code, email, role, expires_at, created_at, used_at`

func scanInvite(s scanner) (*inviteRow, error) {
	var iv inviteRow
	err := s.Scan(&iv.ID, &iv.Code, &iv.email, &iv.Role, &iv.ExpiresAt, &iv.CreatedAt, &iv.used)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	iv.Email, iv.UsedAt = iv.email.String, iv.used.String
	return &iv, nil
}

func (iv *inviteRow) usable() bool {
	exp, _ := store.ParseTime(iv.ExpiresAt)
	return !iv.used.Valid && time.Now().Before(exp)
}

func inviteURL(base, code string) string { return base + "/invite/" + code }

// createInvite inserts an invite inside tx. base is the public base URL.
func createInvite(tx *store.Tx, base, email, role, createdBy string) (Invite, error) {
	now := time.Now()
	iv := Invite{
		ID:        ids.New(ids.Invite),
		Code:      ids.Token(15),
		Email:     email,
		Role:      role,
		CreatedAt: store.FormatTime(now),
		ExpiresAt: store.FormatTime(now.Add(inviteTTL)),
	}
	iv.URL = inviteURL(base, iv.Code)
	var em, by any
	if email != "" {
		em = email
	}
	if createdBy != "" {
		by = createdBy
	}
	_, err := tx.Exec(`INSERT INTO invites(id, code, email, role, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		iv.ID, iv.Code, em, iv.Role, by, iv.CreatedAt, iv.ExpiresAt)
	return iv, err
}

func (p *Platform) handleInviteInfo(w http.ResponseWriter, r *http.Request) error {
	if err := p.limitIP(w, r, p.limits.publicIP, "invite"); err != nil {
		return err
	}
	ctx := r.Context()
	out := map[string]any{"valid": false, "hubName": p.hubName(ctx)}
	code := r.PathValue("code")
	if code == "" || len(code) > 100 || p.registrationMode(ctx) == "closed" {
		return httpx.OK(w, out)
	}
	iv, err := scanInvite(p.d.Store.R.QueryRowContext(ctx, `SELECT `+inviteCols+` FROM invites WHERE code = ?`, code))
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return internal(err)
		}
		return httpx.OK(w, out)
	}
	if iv.usable() {
		out["valid"] = true
		if iv.Email != "" {
			out["email"] = iv.Email
		}
	}
	return httpx.OK(w, out)
}

func (p *Platform) handleRegister(w http.ResponseWriter, r *http.Request) error {
	if err := p.limitIP(w, r, p.limits.register, "register"); err != nil {
		return err
	}
	var req struct {
		InviteCode string `json:"inviteCode"`
		Name       string `json:"name"`
		Email      string `json:"email"`
		Password   string `json:"password"`
		Client     string `json:"client"`
		DeviceName string `json:"deviceName"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	if p.registrationMode(ctx) == "closed" {
		return httpx.Forbidden("Registration is closed on this Hub")
	}
	name, err := checkName(req.Name)
	if err != nil {
		return err
	}
	email, err := checkEmail(req.Email)
	if err != nil {
		return err
	}
	if err := checkPassword(req.Password); err != nil {
		return err
	}
	if err := checkClient(req.Client); err != nil {
		return err
	}
	if req.InviteCode == "" || len(req.InviteCode) > 100 {
		return httpx.Forbidden("A valid invite is required to create an account")
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		return internal(err)
	}
	si := p.signInFrom(r, req.Client, req.DeviceName, "registration")
	is, err := p.signIn(ctx, si, func(tx *store.Tx) (string, error) {
		iv, err := scanInvite(tx.QueryRowContext(ctx, `SELECT `+inviteCols+` FROM invites WHERE code = ?`, req.InviteCode))
		if errors.Is(err, store.ErrNotFound) || (err == nil && !iv.usable()) {
			return "", httpx.Forbidden("This invite is invalid, expired or already used")
		}
		if err != nil {
			return "", err
		}
		if iv.Email != "" && iv.Email != email {
			return "", httpx.Forbidden("This invite is for a different email address")
		}
		u, err := p.createUser(ctx, tx, newUser{Email: email, Name: name, Role: iv.Role, PasswordHash: hash})
		if err != nil {
			return "", err
		}
		res, err := tx.Exec(`UPDATE invites SET used_at = ?, used_by = ? WHERE id = ? AND used_at IS NULL`, store.Now(), u.ID, iv.ID)
		if err != nil {
			return "", err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", httpx.Forbidden("This invite was already used")
		}
		return u.ID, nil
	})
	if err != nil {
		return err
	}
	return p.writeAuth(w, r, req.Client, is, http.StatusOK)
}

// ─── admin ───

func listInvites(ctx context.Context, q queryer, base string) ([]Invite, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+inviteCols+` FROM invites ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Invite, 0)
	for rows.Next() {
		iv, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		iv.URL = inviteURL(base, iv.Code)
		out = append(out, iv.Invite)
	}
	return out, rows.Err()
}

func (p *Platform) handleAdminInvites(w http.ResponseWriter, r *http.Request) error {
	list, err := listInvites(r.Context(), p.d.Store.R, p.baseURL(r))
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, map[string]any{"invites": list})
}

func (p *Platform) handleAdminCreateInvite(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Role == "" {
		req.Role = core.RoleMember
	}
	if err := checkRole(req.Role); err != nil {
		return err
	}
	email := ""
	if req.Email != "" {
		var err error
		if email, err = checkEmail(req.Email); err != nil {
			return err
		}
	}
	var iv Invite
	err := p.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		if email != "" {
			if _, err := getUserByEmail(r.Context(), tx, email); err == nil {
				return httpx.Conflict("A user with this email address already exists", nil)
			}
		}
		var err error
		iv, err = createInvite(tx, p.baseURL(r), email, req.Role, pr.UserID)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, iv)
}

func (p *Platform) handleAdminDeleteInvite(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	err := p.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		res, err := tx.Exec(`DELETE FROM invites WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.NotFound("Invite")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}
