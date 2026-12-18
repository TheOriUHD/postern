package platform

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

type loginRequest struct {
	Email        string `json:"email"`
	Password     string `json:"password"`
	TOTP         string `json:"totp"`
	RecoveryCode string `json:"recoveryCode"`
	Client       string `json:"client"`
	DeviceName   string `json:"deviceName"`
}

var (
	errTOTPRequired = httpx.E(http.StatusUnauthorized, httpx.CodeTOTPRequired, "Enter the code from your authenticator app")
	errBadSecond    = httpx.E(http.StatusUnauthorized, httpx.CodeUnauthorized, "Incorrect verification code")
	errSetupNeeded  = httpx.E(http.StatusForbidden, httpx.CodeSetupRequired, "This Hub has no administrator yet. Complete the setup first.")
	errDisabled     = httpx.E(http.StatusForbidden, httpx.CodeForbidden, "This account has been disabled.")
)

func (p *Platform) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var req loginRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := checkClient(req.Client); err != nil {
		return err
	}
	if err := p.limitIP(w, r, p.limits.loginIP, "login"); err != nil {
		return err
	}
	ctx := r.Context()
	email := normalizeEmail(req.Email)
	if email == "" || req.Password == "" {
		return httpx.BadRequest("email and password are required")
	}
	if len(req.Password) > 1024 {
		return errInvalidCredentials
	}
	acctKey := "acct:" + email
	if p.limits.account.blocked(acctKey) {
		return rateLimited(w, p.limits.account.retryAfter(acctKey))
	}
	u, err := getUserByEmail(ctx, p.d.Store.R, email)
	if errors.Is(err, store.ErrNotFound) {
		if n, cerr := countUsers(ctx, p.d.Store.R); cerr == nil && n == 0 {
			return errSetupNeeded
		}
		burnPasswordCheck(req.Password)
		p.limits.account.fail(acctKey)
		return errInvalidCredentials
	}
	if err != nil {
		return internal(err)
	}
	ip := p.clientIP(r)
	devName := cleanDeviceName(req.DeviceName, req.Client, r.UserAgent())
	if !u.hasPassword() {
		burnPasswordCheck(req.Password)
		p.limits.account.fail(acctKey)
		p.recordEventNow(ctx, u.ID, "login_failed", devName, ip, "password sign-in is not set up for this account")
		return errInvalidCredentials
	}
	if !verifyPassword(u.PasswordHash.String, req.Password) {
		p.limits.account.fail(acctKey)
		p.recordEventNow(ctx, u.ID, "login_failed", devName, ip, "wrong password")
		return errInvalidCredentials
	}
	if u.Disabled {
		return errDisabled
	}
	method := "password"
	var totpStep int64
	if u.totpEnabled() {
		code := strings.TrimSpace(req.TOTP)
		rc := strings.TrimSpace(req.RecoveryCode)
		switch {
		case code == "" && rc == "":
			return errTOTPRequired
		case code != "":
			step, ok, err := p.checkTOTP(ctx, u, code)
			if err != nil {
				return internal(err)
			}
			if !ok {
				p.limits.account.fail(acctKey)
				p.recordEventNow(ctx, u.ID, "login_failed", devName, ip, "wrong authenticator code")
				return errBadSecond
			}
			totpStep, method = step, "password+totp"
		default:
			method = "password+recovery code"
		}
	}
	si := p.signInFrom(r, req.Client, req.DeviceName, method)
	is, err := p.signIn(ctx, si, func(tx *store.Tx) (string, error) {
		if totpStep > 0 {
			// Replay protection: each time step can be used once.
			res, err := tx.Exec(`UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, totpStep, u.ID, totpStep)
			if err != nil {
				return "", err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return "", errBadSecond
			}
		}
		if method == "password+recovery code" {
			ok, err := useRecoveryCode(tx, u.ID, req.RecoveryCode)
			if err != nil {
				return "", err
			}
			if !ok {
				return "", errBadSecond
			}
		}
		return u.ID, nil
	})
	if err != nil {
		if errors.Is(err, errBadSecond) {
			p.limits.account.fail(acctKey)
			p.recordEventNow(ctx, u.ID, "login_failed", devName, ip, "invalid or reused verification code")
		}
		return err
	}
	p.limits.account.reset(acctKey)
	return p.writeAuth(w, r, req.Client, is, http.StatusOK)
}

func (p *Platform) handleLogout(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	err := p.revokeDevice(r.Context(), pr.UserID, pr.DeviceID, "logout", "", p.clientIP(r))
	if he := asHTTPError(err); err != nil && (he == nil || he.Code != httpx.CodeNotFound) {
		return err
	}
	p.clearSessionCookie(w, r)
	return httpx.NoContent(w)
}

// SessionInfo is the protocol SessionInfo.
type SessionInfo struct {
	User   User   `json:"user"`
	Device Device `json:"device"`
	// Locked: the user's data is locked (zero-access); a device must unlock it.
	Locked bool `json:"locked,omitempty"`
}

func (p *Platform) sessionInfo(ctx context.Context, userID, deviceID string) (SessionInfo, error) {
	u, err := getUser(ctx, p.d.Store.R, userID)
	if err != nil {
		return SessionInfo{}, err
	}
	uj, err := userJSON(ctx, p.d.Store.R, u)
	if err != nil {
		return SessionInfo{}, err
	}
	d, err := getDevice(ctx, p.d.Store.R, userID, deviceID)
	if err != nil {
		return SessionInfo{}, err
	}
	return SessionInfo{User: uj, Device: d.json(deviceID), Locked: p.d.Vault.Locked(ctx, userID)}, nil
}

func (p *Platform) handleSession(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	si, err := p.sessionInfo(r.Context(), pr.UserID, pr.DeviceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errSessionExpired
		}
		return internal(err)
	}
	p.refreshCookie(w, r, pr)
	return httpx.OK(w, si)
}
