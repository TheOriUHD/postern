package plus

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

// ─── TOTP ───

const totpPeriod = 30

var totpOpts = totp.ValidateOpts{Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}

func totpAAD(id string) string { return "totp:" + id }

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

// checkTOTP checks a code and burns its time step (no replays).
func (s *Service) checkTOTP(ctx context.Context, a *account, code string) (bool, error) {
	if !a.totpOn() {
		return false, nil
	}
	secret, err := s.keys.open(a.TOTPSecret, totpAAD(a.ID))
	if err != nil {
		return false, err
	}
	step, good := matchTOTP(string(secret), code, s.now())
	if !good || step <= a.TOTPLastStep {
		return false, nil
	}
	res, err := s.db.ExecContext(ctx, `UPDATE accounts SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, step, a.ID, step)
	if err != nil {
		return false, err
	}
	a.TOTPLastStep = step
	return rowsAffected(res) == 1, nil
}

func (s *Service) hTOTPSetup(w http.ResponseWriter, r *http.Request, p *principal) error {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Postern+", AccountName: p.acct.Email, Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if err != nil {
		return err
	}
	sealed, err := s.keys.seal([]byte(key.Secret()), totpAAD(p.acct.ID))
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE accounts SET totp_pending = ? WHERE id = ?`, sealed, p.acct.ID); err != nil {
		return err
	}
	return ok(w, map[string]string{"secret": key.Secret(), "uri": key.URL()})
}

func (s *Service) hTOTPEnable(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Code string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if len(p.acct.TOTPPending) == 0 {
		return apiErr(409, "conflict", "Start setting up two-factor authentication first.")
	}
	if err := s.limit(s.limits.codes, "totp:"+p.acct.ID); err != nil {
		return err
	}
	secret, err := s.keys.open(p.acct.TOTPPending, totpAAD(p.acct.ID))
	if err != nil {
		return err
	}
	step, good := matchTOTP(string(secret), req.Code, s.now())
	if !good {
		return apiErr(400, "code_invalid", "That code isn't right. Enter the newest code from your app.")
	}
	codes, err := s.newRecoveryCodes(ctx, p.acct.ID)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE accounts SET totp_secret = totp_pending, totp_pending = NULL, totp_last_step = ?, updated_at = ? WHERE id = ?`,
		step, ts(s.now()), p.acct.ID); err != nil {
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "totp_enabled", "", s.clientIP(r))
	s.send(ctx, p.acct.Email, p.acct.Lang, "totp_enabled", nil)
	return ok(w, map[string]any{"recoveryCodes": codes})
}

func (s *Service) hTOTPDisable(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Password, Code string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if !p.acct.totpOn() {
		return ok(w, map[string]any{})
	}
	if err := s.stepUp(ctx, r, p, req.Password, ""); err != nil {
		return err
	}
	if good, err := s.checkTOTP(ctx, p.acct, req.Code); err != nil {
		return err
	} else if !good {
		if used, _ := s.useRecoveryCode(ctx, p.acct.ID, req.Code); !used {
			return apiErr(400, "code_invalid", "That code isn't right. Enter the newest code from your app, or a recovery code.")
		}
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE accounts SET totp_secret = NULL, totp_pending = NULL, updated_at = ? WHERE id = ?`, ts(s.now()), p.acct.ID); err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM recovery_codes WHERE account_id = ?`, p.acct.ID)
	s.audit(ctx, p.acct.ID, "self", "totp_disabled", "", s.clientIP(r))
	s.send(ctx, p.acct.Email, p.acct.Lang, "totp_disabled", nil)
	return ok(w, map[string]any{})
}

// ─── recovery codes ───

func (s *Service) newRecoveryCodes(ctx context.Context, accountID string) ([]string, error) {
	codes := make([]string, 10)
	err := s.db.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE account_id = ?`, accountID); err != nil {
			return err
		}
		for i := range codes {
			codes[i] = recoveryCode()
			if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes(account_id, code_hash) VALUES (?, ?)`, accountID, s.recoveryHash(accountID, codes[i])); err != nil {
				return err
			}
		}
		return nil
	})
	return codes, err
}

func (s *Service) recoveryHash(accountID, code string) string {
	return hashToken("recovery:" + accountID + ":" + normalizeRecoveryCode(code))
}

func (s *Service) useRecoveryCode(ctx context.Context, accountID, code string) (bool, error) {
	if normalizeRecoveryCode(code) == "" {
		return false, nil
	}
	res, err := s.db.ExecContext(ctx, `UPDATE recovery_codes SET used_at = ? WHERE account_id = ? AND code_hash = ? AND used_at IS NULL`,
		ts(s.now()), accountID, s.recoveryHash(accountID, code))
	if err != nil {
		return false, err
	}
	return rowsAffected(res) == 1, nil
}

func (s *Service) hRecoveryCodes(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var req struct{ Password, TOTP, Code string }
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.stepUp(ctx, r, p, req.Password, firstOf(req.TOTP, req.Code)); err != nil {
		return err
	}
	if !p.acct.totpOn() {
		return apiErr(409, "conflict", "Turn on two-factor authentication first.")
	}
	codes, err := s.newRecoveryCodes(ctx, p.acct.ID)
	if err != nil {
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "recovery_codes", "", s.clientIP(r))
	return ok(w, map[string]any{"recoveryCodes": codes})
}

// ─── passkeys ───

type waUser struct {
	a     *account
	creds []webauthn.Credential
	ids   []string
}

func (u *waUser) WebAuthnID() []byte                         { return u.a.WebAuthnID }
func (u *waUser) WebAuthnName() string                       { return u.a.Email }
func (u *waUser) WebAuthnDisplayName() string                { return u.a.Name }
func (u *waUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (u *waUser) rowID(credID []byte) string {
	for i, c := range u.creds {
		if bytes.Equal(c.ID, credID) {
			return u.ids[i]
		}
	}
	return ""
}

var errNoPasskeys = apiErr(404, "not_found", "Passkeys aren't available on this address.")

func (s *Service) loadWAUser(ctx context.Context, a *account) (*waUser, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, credential FROM passkeys WHERE account_id = ? ORDER BY created_at`, a.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	u := &waUser{a: a}
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var c webauthn.Credential
		if err := json.Unmarshal(raw, &c); err != nil {
			continue
		}
		u.creds = append(u.creds, c)
		u.ids = append(u.ids, id)
	}
	return u, rows.Err()
}

// Passkey is one row of GET /api/account/passkeys.
type Passkey struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	CreatedAt  string  `json:"createdAt"`
	LastUsedAt *string `json:"lastUsedAt"`
}

func (s *Service) hPasskeys(w http.ResponseWriter, r *http.Request, p *principal) error {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id, name, created_at, last_used_at FROM passkeys WHERE account_id = ? ORDER BY created_at`, p.acct.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Passkey{}
	for rows.Next() {
		var pk Passkey
		var last sql.NullString
		if err := rows.Scan(&pk.ID, &pk.Name, &pk.CreatedAt, &last); err != nil {
			return err
		}
		pk.LastUsedAt = nullTS(last)
		out = append(out, pk)
	}
	return ok(w, out)
}

func (s *Service) hPasskeyRegisterBegin(w http.ResponseWriter, r *http.Request, p *principal) error {
	if s.wa == nil {
		return errNoPasskeys
	}
	ctx := r.Context()
	u, err := s.loadWAUser(ctx, p.acct)
	if err != nil {
		return err
	}
	creation, session, err := s.wa.BeginRegistration(u,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationPreferred}),
		webauthn.WithExclusions(webauthn.Credentials(u.creds).CredentialDescriptors()))
	if err != nil {
		return err
	}
	tok := token(24)
	if err := s.putFlow(ctx, "pk_reg", tok, p.acct.ID, "", session, 5*time.Minute); err != nil {
		return err
	}
	return ok(w, map[string]any{"token": tok, "options": creation})
}

var errPasskey = apiErr(400, "invalid_request", "The passkey couldn't be verified. Try again.")

func (s *Service) hPasskeyRegisterFinish(w http.ResponseWriter, r *http.Request, p *principal) error {
	if s.wa == nil {
		return errNoPasskeys
	}
	ctx := r.Context()
	var req struct {
		Token      string          `json:"token"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	var session webauthn.SessionData
	f, err := s.takeFlow(ctx, "pk_reg", req.Token, &session)
	if err != nil {
		return err
	}
	if f.AccountID != p.acct.ID {
		return errFlowGone
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(req.Credential)
	if err != nil {
		return errPasskey
	}
	u, err := s.loadWAUser(ctx, p.acct)
	if err != nil {
		return err
	}
	cred, err := s.wa.CreateCredential(u, session, parsed)
	if err != nil {
		return errPasskey
	}
	raw, _ := json.Marshal(cred)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = deviceLabel(r.UserAgent())
	}
	if len([]rune(name)) > 60 {
		name = string([]rune(name)[:60])
	}
	pk := Passkey{ID: newID("pk"), Name: name, CreatedAt: ts(s.now())}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO passkeys(id, account_id, credential_id, credential, name, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		pk.ID, p.acct.ID, cred.ID, raw, pk.Name, pk.CreatedAt); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return apiErr(409, "conflict", "This passkey is already registered.")
		}
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "passkey_added", name, s.clientIP(r))
	return ok(w, pk)
}

func (s *Service) hPasskeyRename(w http.ResponseWriter, r *http.Request, p *principal) error {
	var req struct{ Name string }
	if err := decode(r, &req); err != nil {
		return err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 60 {
		return apiErr(400, "invalid_request", "Give the passkey a name of up to 60 characters.")
	}
	res, err := s.db.ExecContext(r.Context(), `UPDATE passkeys SET name = ? WHERE id = ? AND account_id = ?`, name, r.PathValue("id"), p.acct.ID)
	if err != nil {
		return err
	}
	if rowsAffected(res) == 0 {
		return apiErr(404, "not_found", "That passkey doesn't exist.")
	}
	return noContent(w)
}

func (s *Service) hPasskeyDelete(w http.ResponseWriter, r *http.Request, p *principal) error {
	ctx := r.Context()
	var name string
	if err := s.db.QueryRowContext(ctx, `SELECT name FROM passkeys WHERE id = ? AND account_id = ?`, r.PathValue("id"), p.acct.ID).Scan(&name); err != nil {
		return apiErr(404, "not_found", "That passkey doesn't exist.")
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM passkeys WHERE id = ? AND account_id = ?`, r.PathValue("id"), p.acct.ID); err != nil {
		return err
	}
	s.audit(ctx, p.acct.ID, "self", "passkey_removed", name, s.clientIP(r))
	return noContent(w)
}

// Passkey sign-in without a password (discoverable credentials).
func (s *Service) hPasskeySigninBegin(w http.ResponseWriter, r *http.Request) error {
	if s.wa == nil {
		return errNoPasskeys
	}
	ctx := r.Context()
	if err := s.limit(s.limits.signin, "ip:"+s.clientIP(r)); err != nil {
		return err
	}
	assertion, session, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		return err
	}
	tok := token(24)
	if err := s.putFlow(ctx, "pk_login", tok, "", "", session, 5*time.Minute); err != nil {
		return err
	}
	return ok(w, map[string]any{"token": tok, "options": assertion})
}

func (s *Service) hPasskeySigninFinish(w http.ResponseWriter, r *http.Request) error {
	if s.wa == nil {
		return errNoPasskeys
	}
	ctx := r.Context()
	var req struct {
		Token      string          `json:"token"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	var session webauthn.SessionData
	if _, err := s.takeFlow(ctx, "pk_login", req.Token, &session); err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(req.Credential)
	if err != nil {
		return errPasskey
	}
	var found *waUser
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		a, err := scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE webauthn_id = ? AND closed_at IS NULL`, userHandle))
		if err != nil {
			return nil, errors.New("unknown passkey")
		}
		u, err := s.loadWAUser(ctx, a)
		if err != nil {
			return nil, err
		}
		found = u
		return u, nil
	}
	_, cred, err := s.wa.ValidatePasskeyLogin(handler, session, parsed)
	if err != nil || found == nil {
		return apiErr(401, "unauthorized", "This passkey isn't registered with Postern+.")
	}
	return s.finishPasskey(ctx, w, r, found, cred)
}

func (s *Service) finishPasskey(ctx context.Context, w http.ResponseWriter, r *http.Request, u *waUser, cred *webauthn.Credential) error {
	if cred.Authenticator.CloneWarning {
		s.audit(ctx, u.a.ID, "self", "signin_failed", "passkey counter went backwards", s.clientIP(r))
		return apiErr(401, "unauthorized", "This passkey couldn't be verified. Remove it and add it again.")
	}
	if u.a.SuspendedAt.Valid {
		return apiErr(403, "suspended", "This account is suspended. Write to plus@posternmail.app.")
	}
	raw, _ := json.Marshal(cred)
	_, _ = s.db.ExecContext(ctx, `UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ?`, raw, ts(s.now()), u.rowID(cred.ID))
	if err := s.startSession(ctx, w, r, u.a, "hwk"); err != nil {
		return err
	}
	return s.writeSession(w, ctx, u.a, 200)
}

// Passkey as the second factor after the password.
func (s *Service) hMFAPasskeyBegin(w http.ResponseWriter, r *http.Request) error {
	if s.wa == nil {
		return errNoPasskeys
	}
	ctx := r.Context()
	var req struct{ Token string }
	if err := decode(r, &req); err != nil {
		return err
	}
	var f mfaFlow
	if _, err := s.getFlow(ctx, "mfa", req.Token, &f); err != nil {
		return err
	}
	a, err := getAccount(ctx, s.db, f.AccountID)
	if err != nil {
		return errFlowGone
	}
	u, err := s.loadWAUser(ctx, a)
	if err != nil {
		return err
	}
	if len(u.creds) == 0 {
		return apiErr(409, "conflict", "This account has no passkeys.")
	}
	assertion, session, err := s.wa.BeginLogin(u)
	if err != nil {
		return err
	}
	if err := s.putFlow(ctx, "pk_mfa", req.Token, a.ID, "", session, 5*time.Minute); err != nil {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM flows WHERE id = ? AND kind = 'pk_mfa'`, hashToken(req.Token))
		if err := s.putFlow(ctx, "pk_mfa", req.Token, a.ID, "", session, 5*time.Minute); err != nil {
			return err
		}
	}
	return ok(w, map[string]any{"token": req.Token, "options": assertion})
}

func (s *Service) hMFAPasskeyFinish(w http.ResponseWriter, r *http.Request) error {
	if s.wa == nil {
		return errNoPasskeys
	}
	ctx := r.Context()
	var req struct {
		Token      string          `json:"token"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	var session webauthn.SessionData
	f, err := s.takeFlow(ctx, "pk_mfa", req.Token, &session)
	if err != nil {
		return err
	}
	a, err := getAccount(ctx, s.db, f.AccountID)
	if err != nil {
		return errFlowGone
	}
	u, err := s.loadWAUser(ctx, a)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(req.Credential)
	if err != nil {
		return errPasskey
	}
	cred, err := s.wa.ValidateLogin(u, session, parsed)
	if err != nil {
		return apiErr(401, "unauthorized", "This passkey couldn't be verified.")
	}
	_, _ = s.takeFlow(ctx, "mfa", req.Token, nil)
	return s.finishPasskey(ctx, w, r, u, cred)
}
