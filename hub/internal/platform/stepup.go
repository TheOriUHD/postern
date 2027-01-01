package platform

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

// reauthWindow is how long a credential proof on a session (sign-in, or a
// password/TOTP confirmation) counts as recent for sensitive changes
// (hub-security audit HS-01/HS-02).
const reauthWindow = 10 * time.Minute

// Re-authentication errors. Details.password tells the client whether the
// password can confirm (otherwise: sign in again).
var (
	errReauthRequired = &httpx.Error{Status: http.StatusForbidden, Code: httpx.CodeReauthRequired,
		Message: "For your security, please confirm it's you: sign out, sign in again and retry within 10 minutes.",
		Details: map[string]bool{"password": false}}
	errIncorrectPassword = &httpx.Error{Status: http.StatusForbidden, Code: httpx.CodeReauthRequired,
		Message: "Incorrect password", Details: map[string]bool{"password": true}}
	errIncorrectCode = &httpx.Error{Status: http.StatusForbidden, Code: httpx.CodeReauthRequired,
		Message: "Incorrect verification code", Details: map[string]bool{"password": false}}
	errPasswordToConfirm = &httpx.Error{Status: http.StatusForbidden, Code: httpx.CodeReauthRequired,
		Message: "Enter your current password to confirm this change.",
		Details: map[string]bool{"password": true}}
)

// recentlyAuthenticated reports whether the user proved a credential on this
// session within reauthWindow.
func recentlyAuthenticated(pr *core.Principal) bool {
	return pr != nil && !pr.AuthAt.IsZero() && time.Since(pr.AuthAt) < reauthWindow
}

// markAuthenticated records a credential proof on the session (pr.AuthAt is
// updated too, so the rest of the request sees it).
func (p *Platform) markAuthenticated(ctx context.Context, pr *core.Principal) {
	if pr == nil || pr.SessionID == "" {
		return
	}
	now := time.Now()
	pr.AuthAt = now
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE sessions SET auth_at = ? WHERE id = ?`, store.FormatTime(now), pr.SessionID)
		return err
	})
	if err != nil {
		p.log.Warn("record re-authentication", "err", err)
	}
}

// reauthenticate confirms a sensitive action. Accounts with a password must
// give it; accounts without one (passkey or SSO only) confirm with a TOTP
// code when enabled, otherwise with a sign-in on this session within
// reauthWindow (a fresh passkey or SSO assertion).
func (p *Platform) reauthenticate(ctx context.Context, w http.ResponseWriter, pr *core.Principal, u *userRow, password, code string) error {
	key := "acct:" + u.Email
	if p.limits.account.blocked(key) {
		return rateLimited(w, p.limits.account.retryAfter(key))
	}
	if u.hasPassword() {
		if password == "" {
			return httpx.BadRequest("password is required")
		}
		if !verifyPassword(u.PasswordHash.String, password) {
			p.limits.account.fail(key)
			// 403, not 401: a typo must not look like a lost session to the
			// clients (they sign out on 401).
			return errIncorrectPassword
		}
		p.markAuthenticated(ctx, pr)
		return nil
	}
	if u.totpEnabled() {
		step, ok, err := p.checkTOTP(ctx, u, code)
		if err != nil {
			return internal(err)
		}
		if !ok {
			p.limits.account.fail(key)
			return errIncorrectCode
		}
		err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE users SET totp_last_step = ? WHERE id = ?`, step, u.ID)
			return err
		})
		if err != nil {
			return err
		}
		p.markAuthenticated(ctx, pr)
		return nil
	}
	if recentlyAuthenticated(pr) {
		return nil
	}
	return errReauthRequired
}

// confirmIdentity is reauthenticate that also accepts a recent sign-in on
// this session instead of the password (email change, first password): the
// password or TOTP code is checked when given, otherwise the session must
// have proved a credential within reauthWindow.
func (p *Platform) confirmIdentity(ctx context.Context, w http.ResponseWriter, pr *core.Principal, u *userRow, password, code string) error {
	if password != "" || code != "" {
		return p.reauthenticate(ctx, w, pr, u, password, code)
	}
	if recentlyAuthenticated(pr) {
		return nil
	}
	if u.hasPassword() {
		return errPasswordToConfirm
	}
	return errReauthRequired
}

// confirmFromBody is confirmIdentity with the password or code of an optional
// JSON body, for requests that had none before.
func (p *Platform) confirmFromBody(w http.ResponseWriter, r *http.Request, pr *core.Principal, u *userRow) error {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			return httpx.BadRequest("Invalid JSON")
		}
	}
	return p.confirmIdentity(r.Context(), w, pr, u, in.Password, in.Code)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
