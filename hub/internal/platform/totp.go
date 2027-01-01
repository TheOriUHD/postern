package platform

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
)

const (
	totpPeriod        = 30
	recoveryCodeCount = 10
)

var totpOpts = totp.ValidateOpts{Period: totpPeriod, Skew: 0, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}

func totpAAD(userID string) string { return "totp:" + userID }

// matchTOTP returns the time step that code matches (±1 step of clock skew).
func matchTOTP(secret, code string, now time.Time) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return 0, false
	}
	base := now.Unix() / totpPeriod
	var found int64
	for _, d := range []int64{-1, 0, 1} {
		step := base + d
		want, err := totp.GenerateCodeCustom(secret, time.Unix(step*totpPeriod, 0), totpOpts)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			found = step
		}
	}
	return found, found != 0
}

// checkTOTP validates code against the user's enabled secret. The returned
// step must be persisted (totp_last_step) to prevent replay.
func (p *Platform) checkTOTP(ctx context.Context, u *userRow, code string) (int64, bool, error) {
	if !u.totpEnabled() {
		return 0, false, nil
	}
	secret, err := p.d.Vault.OpenAuth(ctx, u.ID, u.TOTPSecret, totpAAD(u.ID))
	if err != nil {
		return 0, false, err
	}
	step, ok := matchTOTP(string(secret), code, time.Now())
	if !ok || step <= u.TOTPLastStep {
		return 0, false, nil
	}
	return step, true, nil
}

// normalizeRecoveryCode lowercases and strips separators so "ABCD-EFGH-JK"
// and "abcdefghjk" are the same code.
func normalizeRecoveryCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func recoveryHash(userID, code string) string {
	return ids.Hash("recovery:" + userID + ":" + normalizeRecoveryCode(code))
}

// useRecoveryCode marks a matching unused code as used (inside tx).
func useRecoveryCode(tx *store.Tx, userID, code string) (bool, error) {
	if normalizeRecoveryCode(code) == "" {
		return false, nil
	}
	res, err := tx.Exec(`UPDATE recovery_codes SET used_at = ? WHERE user_id = ? AND code_hash = ? AND used_at IS NULL`,
		store.Now(), userID, recoveryHash(userID, code))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func newRecoveryCodes() []string {
	out := make([]string, recoveryCodeCount)
	for i := range out {
		c := strings.ToLower(randomString(10))
		out[i] = c[:5] + "-" + c[5:]
	}
	return out
}

// ─── handlers ───

// TOTPSetup is the protocol TotpSetup.
type TOTPSetup struct {
	Secret     string `json:"secret"`
	OtpauthURL string `json:"otpauthUrl"`
}

func (p *Platform) handleTOTPSetup(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if u.totpEnabled() {
		return httpx.Conflict("Two-factor authentication is already enabled. Disable it first to set up a new authenticator.", nil)
	}
	// Whoever sets this up decides who can sign in from then on.
	if err := p.confirmFromBody(w, r, pr, u); err != nil {
		return err
	}
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      p.hubName(ctx),
		AccountName: u.Email,
		Period:      totpPeriod,
		SecretSize:  20,
		Digits:      otp.DigitsSix,
		Algorithm:   otp.AlgorithmSHA1,
	})
	if err != nil {
		return internal(err)
	}
	sealed, err := p.d.Vault.SealAuth(u.ID, []byte(key.Secret()), totpAAD(u.ID))
	if err != nil {
		return internal(err)
	}
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE users SET totp_pending = ?, updated_at = ? WHERE id = ?`, sealed, store.Now(), u.ID)
		return err
	})
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, TOTPSetup{Secret: key.Secret(), OtpauthURL: key.URL()})
}

func (p *Platform) handleTOTPEnable(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	key := "totp-enable:" + pr.UserID
	if !p.limits.totpUser.allow(key) {
		return rateLimited(w, p.limits.totpUser.retryAfter(key))
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if u.totpEnabled() {
		return httpx.Conflict("Two-factor authentication is already enabled", nil)
	}
	if len(u.TOTPPending) == 0 {
		return httpx.BadRequest("Start the authenticator setup first")
	}
	secret, err := p.d.Vault.OpenAuth(ctx, u.ID, u.TOTPPending, totpAAD(u.ID))
	if err != nil {
		return internal(err)
	}
	step, ok := matchTOTP(string(secret), req.Code, time.Now())
	if !ok {
		return httpx.BadRequest("That code is not correct. Check your authenticator app and try again.")
	}
	codes := newRecoveryCodes()
	devName := p.eventDeviceName(ctx, pr)
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE users SET totp_secret = totp_pending, totp_pending = NULL, totp_last_step = ?, updated_at = ?
			WHERE id = ? AND totp_pending IS NOT NULL AND totp_secret IS NULL`, step, store.Now(), u.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.Conflict("Two-factor setup changed; start again", nil)
		}
		if _, err := tx.Exec(`DELETE FROM recovery_codes WHERE user_id = ?`, u.ID); err != nil {
			return err
		}
		for _, c := range codes {
			if _, err := tx.Exec(`INSERT INTO recovery_codes(user_id, code_hash) VALUES (?, ?)`, u.ID, recoveryHash(u.ID, c)); err != nil {
				return err
			}
		}
		if err := p.recordEvent(tx, u.ID, "totp_enabled", devName, p.clientIP(r), ""); err != nil {
			return err
		}
		return p.emitUser(ctx, tx, u.ID)
	})
	if err != nil {
		return err
	}
	p.limits.totpUser.reset(key)
	return httpx.OK(w, map[string]any{"recoveryCodes": codes})
}

func (p *Platform) handleTOTPDisable(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"` // accepted for accounts without a password (SSO)
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if err := p.reauthenticate(ctx, w, pr, u, req.Password, req.Code); err != nil {
		return err
	}
	if !u.totpEnabled() && len(u.TOTPPending) == 0 {
		return httpx.NoContent(w)
	}
	devName := p.eventDeviceName(ctx, pr)
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE users SET totp_secret = NULL, totp_pending = NULL, updated_at = ? WHERE id = ?`, store.Now(), u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM recovery_codes WHERE user_id = ?`, u.ID); err != nil {
			return err
		}
		if u.totpEnabled() {
			if err := p.recordEvent(tx, u.ID, "totp_disabled", devName, p.clientIP(r), ""); err != nil {
				return err
			}
		}
		return p.emitUser(ctx, tx, u.ID)
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}
