package platform

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
	"postern/hub/internal/zakeys"
)

// Zero-access encryption: the user's data key is wrapped by an account key
// that only their devices hold (docs/dev/ZERO-ACCESS.md). The devices derive
// everything from the password; the Hub stores the wrapped values and gets
// the data key in memory when a device unlocks it.

// KDF parameters the Hub accepts from devices (Argon2id).
const (
	kdfMinT, kdfMaxT = zakeys.MinT, zakeys.MaxT
	kdfMinM, kdfMaxM = zakeys.MinM, zakeys.MaxM // KiB
	kdfMinP, kdfMaxP = zakeys.MinP, zakeys.MaxP
	recoveryTTL      = 10 * time.Minute
)

// KDF is protocol EncryptionKDF.
type KDF struct {
	Kdf  string `json:"kdf"` // "argon2id", or "none" for a normal password
	Salt string `json:"salt,omitempty"`
	T    int    `json:"t,omitempty"`
	M    int    `json:"m,omitempty"` // KiB
	P    int    `json:"p,omitempty"`
}

// Encryption is protocol AccountEncryption (GET /api/v1/account/encryption).
type Encryption struct {
	Enabled          bool   `json:"enabled"`
	Available        bool   `json:"available"` // the Hub lets users turn it on
	Locked           bool   `json:"locked"`
	KDF              *KDF   `json:"kdf,omitempty"`
	WrappedK         string `json:"wrappedK,omitempty"`
	WrappedKRecovery string `json:"wrappedKRecovery,omitempty"`
	WrappedDEK       string `json:"wrappedDek,omitempty"`
}

type encRow struct {
	KDF              KDF
	saltRaw          []byte
	WrappedK         []byte
	WrappedKRecovery []byte
	RecoveryAuthHash string
}

func getEncryption(ctx context.Context, q queryer, userID string) (*encRow, error) {
	var e encRow
	err := q.QueryRowContext(ctx, `SELECT kdf, salt, kdf_t, kdf_m, kdf_p, wrapped_k, wrapped_k_recovery, recovery_auth_hash
		FROM user_encryption WHERE user_id = ?`, userID).Scan(&e.KDF.Kdf, &e.saltRaw, &e.KDF.T, &e.KDF.M, &e.KDF.P,
		&e.WrappedK, &e.WrappedKRecovery, &e.RecoveryAuthHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	e.KDF.Salt = encB64(e.saltRaw)
	return &e, nil
}

func encB64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func unb64(field, s string, n int) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || (n > 0 && len(b) != n) || len(b) == 0 || len(b) > 4096 {
		return nil, httpx.BadRequest("%s is not valid", field)
	}
	return b, nil
}

func checkKDF(k KDF) ([]byte, error) {
	if k.Kdf != "argon2id" || k.T < kdfMinT || k.T > kdfMaxT || k.M < kdfMinM || k.M > kdfMaxM || k.P < kdfMinP || k.P > kdfMaxP {
		return nil, httpx.BadRequest("unsupported key derivation parameters")
	}
	return unb64("kdf.salt", k.Salt, 16)
}

// wrapped checks the AES-GCM format the vault uses (version byte, nonce, tag).
func wrapped(field, s string) ([]byte, error) {
	b, err := unb64(field, s, 0)
	if err != nil {
		return nil, err
	}
	if len(b) < 1+12+16 || b[0] != 1 {
		return nil, httpx.BadRequest("%s is not valid", field)
	}
	return b, nil
}

var errNotZeroAccess = httpx.E(http.StatusConflict, httpx.CodeConflict, "This account has no encryption password.")
var errZeroAccessOn = httpx.E(http.StatusConflict, httpx.CodeConflict, "This account already has an encryption password.")

// handlePrelogin tells a device how to turn the password into what it sends.
// Unknown addresses get the answer of a normal account.
func (p *Platform) handlePrelogin(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email string `json:"email"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := p.limitIP(w, r, p.limits.loginIP, "login"); err != nil {
		return err
	}
	u, err := getUserByEmail(r.Context(), p.d.Store.R, normalizeEmail(req.Email))
	if err == nil {
		e, err := getEncryption(r.Context(), p.d.Store.R, u.ID)
		if err != nil {
			return internal(err)
		}
		if e != nil {
			return httpx.OK(w, e.KDF)
		}
	}
	return httpx.OK(w, KDF{Kdf: "none"})
}

func (p *Platform) encryptionState(ctx context.Context, userID string) (Encryption, error) {
	st := Encryption{Available: p.cfg != nil && p.cfg.ZeroAccess}
	e, err := getEncryption(ctx, p.d.Store.R, userID)
	if err != nil || e == nil {
		return st, err
	}
	var wrappedDEK []byte
	if err := p.d.Store.R.QueryRowContext(ctx, `SELECT wrapped_key FROM user_keys WHERE user_id = ? AND wrap = 'account'`, userID).Scan(&wrappedDEK); err != nil {
		return st, err
	}
	kdf := e.KDF
	st.Enabled, st.Available = true, true
	st.Locked = p.d.Vault.Locked(ctx, userID)
	st.KDF = &kdf
	st.WrappedK, st.WrappedKRecovery, st.WrappedDEK = encB64(e.WrappedK), encB64(e.WrappedKRecovery), encB64(wrappedDEK)
	return st, nil
}

func (p *Platform) handleGetEncryption(w http.ResponseWriter, r *http.Request) error {
	st, err := p.encryptionState(r.Context(), httpx.MustPrincipal(r).UserID)
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, st)
}

// handleUnlock takes the user's data key from a device and keeps it in memory.
func (p *Platform) handleUnlock(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	var req struct {
		Key string `json:"key"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	key, err := unb64("key", req.Key, 32)
	if err != nil {
		return err
	}
	if err := p.d.Vault.Unlock(r.Context(), pr.UserID, key); err != nil {
		if errors.Is(err, vault.ErrDecrypt) {
			return httpx.E(http.StatusForbidden, httpx.CodeForbidden, "That key doesn't unlock this account.")
		}
		return internal(err)
	}
	p.log.Info("user data unlocked", "user", pr.UserID, "device", pr.DeviceID)
	return httpx.NoContent(w)
}

// handleEncryptionKey hands the (unlocked) data key to a device that is
// turning the encryption password on or off. Needs the password just now.
func (p *Platform) handleEncryptionKey(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	var req struct {
		Password string `json:"password"` // the password, or for a zero-access account its auth key
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	u, err := getUser(r.Context(), p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if !u.hasPassword() {
		return httpx.E(http.StatusConflict, httpx.CodeConflict, "Set a password for this account first.")
	}
	if err := p.reauthenticate(r.Context(), w, pr, u, req.Password, ""); err != nil {
		return err
	}
	// Turning it on: a fresh data key, so old backups (with the current key
	// wrapped by the master key) can't open what is written from now on.
	// The Hub switches to it when the device sends it back wrapped.
	if e, err := getEncryption(r.Context(), p.d.Store.R, pr.UserID); err != nil {
		return internal(err)
	} else if e == nil {
		if _, err := p.d.Vault.DataKey(r.Context(), pr.UserID); err != nil {
			return err
		}
		return httpx.OK(w, map[string]string{"key": encB64(p.d.Vault.NewDataKey(pr.UserID))})
	}
	k, err := p.d.Vault.DataKey(r.Context(), pr.UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]string{"key": encB64(k)})
}

type enableRequest struct {
	Password         string `json:"password"` // the current password
	AuthKey          string `json:"authKey"`  // from now on sent instead of the password
	KDF              KDF    `json:"kdf"`
	WrappedK         string `json:"wrappedK"`
	WrappedKRecovery string `json:"wrappedKRecovery"`
	RecoveryAuth     string `json:"recoveryAuth"`
	WrappedDEK       string `json:"wrappedDek"`
	KCV              string `json:"kcv"`
}

// handleEnableEncryption turns the encryption password on: the device sends
// everything wrapped; the Hub swaps the password hash and the key wrap in one
// transaction. Other devices are signed out (they must derive the new values).
func (p *Platform) handleEnableEncryption(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	if p.cfg == nil || !p.cfg.ZeroAccess {
		return httpx.E(http.StatusForbidden, httpx.CodeForbidden, "This Hub doesn't offer encryption passwords yet.")
	}
	var req enableRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if e, err := getEncryption(ctx, p.d.Store.R, u.ID); err != nil {
		return internal(err)
	} else if e != nil {
		return errZeroAccessOn
	}
	salt, err := checkKDF(req.KDF)
	if err != nil {
		return err
	}
	wk, err := wrapped("wrappedK", req.WrappedK)
	if err != nil {
		return err
	}
	wkr, err := wrapped("wrappedKRecovery", req.WrappedKRecovery)
	if err != nil {
		return err
	}
	wdek, err := wrapped("wrappedDek", req.WrappedDEK)
	if err != nil {
		return err
	}
	kcv, err := unb64("kcv", req.KCV, 32)
	if err != nil {
		return err
	}
	if len(req.AuthKey) < 40 || len(req.RecoveryAuth) < 40 {
		return httpx.BadRequest("authKey and recoveryAuth are required")
	}
	if !u.hasPassword() {
		return httpx.E(http.StatusConflict, httpx.CodeConflict, "Set a password for this account first.")
	}
	if err := p.reauthenticate(ctx, w, pr, u, req.Password, ""); err != nil {
		return err
	}
	authHash, err := hashPassword(req.AuthKey)
	if err != nil {
		return internal(err)
	}
	recHash, err := hashPassword(req.RecoveryAuth)
	if err != nil {
		return internal(err)
	}
	devName := p.eventDeviceName(ctx, pr)
	var revoked []string
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if err := p.d.Vault.WrapWithAccount(ctx, tx, u.ID, wdek, kcv); err != nil {
			return httpx.BadRequest("%v", err)
		}
		// Sign-in factors move to the master key: the Hub checks them while the data is locked.
		if err := p.resealAuthFactors(ctx, tx, u); err != nil {
			return err
		}
		now := store.Now()
		if _, err := tx.Exec(`INSERT INTO user_encryption(user_id, kdf, salt, kdf_t, kdf_m, kdf_p, wrapped_k, wrapped_k_recovery,
			recovery_auth_hash, created_at, updated_at) VALUES (?, 'argon2id', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			u.ID, salt, req.KDF.T, req.KDF.M, req.KDF.P, wk, wkr, recHash, now, now); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, authHash, now, u.ID); err != nil {
			return err
		}
		var err error
		if revoked, err = p.revokeOtherDevicesTx(ctx, tx, u.ID, pr.DeviceID); err != nil {
			return err
		}
		if err := p.emitUser(ctx, tx, u.ID); err != nil {
			return err
		}
		return p.recordEvent(tx, u.ID, "encryption_enabled", devName, p.clientIP(r), signedOutDetail(len(revoked)))
	})
	if err != nil {
		return err
	}
	for _, d := range revoked {
		p.ws.revokeDevice(d)
	}
	p.markAuthenticated(ctx, pr)
	return p.writeEncryption(w, ctx, u.ID)
}

func (p *Platform) writeEncryption(w http.ResponseWriter, ctx context.Context, userID string) error {
	st, err := p.encryptionState(ctx, userID)
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, st)
}

// resealAuthFactors re-seals the user's TOTP secrets and passkeys with the
// master key (vault.SealAuth); call it while the data key is available.
func (p *Platform) resealAuthFactors(ctx context.Context, tx *store.Tx, u *userRow) error {
	v := p.d.Vault
	for col, val := range map[string][]byte{"totp_secret": u.TOTPSecret, "totp_pending": u.TOTPPending} {
		if len(val) == 0 {
			continue
		}
		pt, err := v.OpenAuth(ctx, u.ID, val, totpAAD(u.ID))
		if err != nil {
			return err
		}
		sealed, err := v.SealAuth(u.ID, pt, totpAAD(u.ID))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE users SET `+col+` = ? WHERE id = ?`, sealed, u.ID); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, credential FROM passkeys WHERE user_id = ?`, u.ID)
	if err != nil {
		return err
	}
	type pk struct {
		id   string
		cred []byte
	}
	var pks []pk
	for rows.Next() {
		var k pk
		if err := rows.Scan(&k.id, &k.cred); err != nil {
			rows.Close()
			return err
		}
		pks = append(pks, k)
	}
	rows.Close()
	for _, k := range pks {
		pt, err := v.OpenAuth(ctx, u.ID, k.cred, passkeyAAD(k.id))
		if err != nil {
			return err
		}
		sealed, err := v.SealAuth(u.ID, pt, passkeyAAD(k.id))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE passkeys SET credential = ? WHERE id = ?`, sealed, k.id); err != nil {
			return err
		}
	}
	return nil
}

// handleChangeEncryptionPassword: the device unwrapped K with the old
// password and sends it wrapped with the new one, plus the new auth key.
func (p *Platform) handleChangeEncryptionPassword(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		Password string `json:"password"` // the current auth key
		AuthKey  string `json:"authKey"`
		KDF      KDF    `json:"kdf"`
		WrappedK string `json:"wrappedK"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	salt, err := checkKDF(req.KDF)
	if err != nil {
		return err
	}
	wk, err := wrapped("wrappedK", req.WrappedK)
	if err != nil {
		return err
	}
	if len(req.AuthKey) < 40 {
		return httpx.BadRequest("authKey is required")
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if e, err := getEncryption(ctx, p.d.Store.R, u.ID); err != nil {
		return internal(err)
	} else if e == nil {
		return errNotZeroAccess
	}
	if err := p.reauthenticate(ctx, w, pr, u, req.Password, ""); err != nil {
		return err
	}
	return p.setEncryptionPassword(w, r, u.ID, pr.DeviceID, req.AuthKey, req.KDF, salt, wk, "password_changed")
}

func (p *Platform) setEncryptionPassword(w http.ResponseWriter, r *http.Request, userID, keepDevice, authKey string, kdf KDF, salt, wk []byte, event string) error {
	ctx := r.Context()
	authHash, err := hashPassword(authKey)
	if err != nil {
		return internal(err)
	}
	var devName string
	if pr := httpx.PrincipalFrom(r.Context()); pr != nil {
		devName = p.eventDeviceName(ctx, pr)
	}
	var revoked []string
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		now := store.Now()
		if _, err := tx.Exec(`UPDATE user_encryption SET salt = ?, kdf_t = ?, kdf_m = ?, kdf_p = ?, wrapped_k = ?, updated_at = ? WHERE user_id = ?`,
			salt, kdf.T, kdf.M, kdf.P, wk, now, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, authHash, now, userID); err != nil {
			return err
		}
		var err error
		if revoked, err = p.revokeOtherDevicesTx(ctx, tx, userID, keepDevice); err != nil {
			return err
		}
		return p.recordEvent(tx, userID, event, devName, p.clientIP(r), signedOutDetail(len(revoked)))
	})
	if err != nil {
		return err
	}
	for _, d := range revoked {
		p.ws.revokeDevice(d)
	}
	if keepDevice == "" {
		return httpx.NoContent(w)
	}
	return p.writeEncryption(w, ctx, userID)
}

// handleDisableEncryption turns the encryption password off: the Hub wraps the
// (unlocked) data key with the master key again; the user picks a normal password.
func (p *Platform) handleDisableEncryption(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		Password    string `json:"password"` // the current auth key
		NewPassword string `json:"newPassword"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := checkPassword(req.NewPassword); err != nil {
		return err
	}
	u, err := getUser(ctx, p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	if e, err := getEncryption(ctx, p.d.Store.R, u.ID); err != nil {
		return internal(err)
	} else if e == nil {
		return errNotZeroAccess
	}
	if err := p.reauthenticate(ctx, w, pr, u, req.Password, ""); err != nil {
		return err
	}
	hash, err := hashPassword(req.NewPassword)
	if err != nil {
		return internal(err)
	}
	devName := p.eventDeviceName(ctx, pr)
	var revoked []string
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if err := p.d.Vault.WrapWithHub(ctx, tx, u.ID); err != nil {
			return err // locked: 423, unlock first
		}
		if _, err := tx.Exec(`DELETE FROM user_encryption WHERE user_id = ?`, u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, store.Now(), u.ID); err != nil {
			return err
		}
		var err error
		if revoked, err = p.revokeOtherDevicesTx(ctx, tx, u.ID, pr.DeviceID); err != nil {
			return err
		}
		if err := p.emitUser(ctx, tx, u.ID); err != nil {
			return err
		}
		return p.recordEvent(tx, u.ID, "encryption_disabled", devName, p.clientIP(r), signedOutDetail(len(revoked)))
	})
	if err != nil {
		return err
	}
	for _, d := range revoked {
		p.ws.revokeDevice(d)
	}
	return p.writeEncryption(w, ctx, u.ID)
}

// ─── recovery key ───

type recoveryGrant struct {
	userID  string
	expires time.Time
}

// handleRecoverBegin: a device that has the recovery key proves it and gets
// the account key wrapped with the recovery key, plus a short-lived token.
func (p *Platform) handleRecoverBegin(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email        string `json:"email"`
		RecoveryAuth string `json:"recoveryAuth"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if err := p.limitIP(w, r, p.limits.loginIP, "login"); err != nil {
		return err
	}
	ctx := r.Context()
	email := normalizeEmail(req.Email)
	acctKey := "acct:" + email
	if p.limits.account.blocked(acctKey) {
		return rateLimited(w, p.limits.account.retryAfter(acctKey))
	}
	bad := httpx.E(http.StatusUnauthorized, httpx.CodeUnauthorized, "Incorrect email or recovery key")
	u, err := getUserByEmail(ctx, p.d.Store.R, email)
	if err != nil {
		burnPasswordCheck(req.RecoveryAuth)
		p.limits.account.fail(acctKey)
		return bad
	}
	e, err := getEncryption(ctx, p.d.Store.R, u.ID)
	if err != nil {
		return internal(err)
	}
	if e == nil || u.Disabled || !verifyPassword(e.RecoveryAuthHash, req.RecoveryAuth) {
		if e == nil {
			burnPasswordCheck(req.RecoveryAuth)
		}
		p.limits.account.fail(acctKey)
		p.recordEventNow(ctx, u.ID, "recovery_failed", "", p.clientIP(r), "wrong recovery key")
		return bad
	}
	p.limits.account.reset(acctKey)
	tok := ids.Token(32)
	p.recoveryMu.Lock()
	if p.recoveries == nil {
		p.recoveries = map[string]recoveryGrant{}
	}
	now := time.Now()
	for k, g := range p.recoveries {
		if now.After(g.expires) {
			delete(p.recoveries, k)
		}
	}
	p.recoveries[tok] = recoveryGrant{userID: u.ID, expires: now.Add(recoveryTTL)}
	p.recoveryMu.Unlock()
	return httpx.OK(w, map[string]string{"token": tok, "userId": u.ID, "wrappedKRecovery": encB64(e.WrappedKRecovery)})
}

// handleRecoverFinish sets a new password with the account key the device
// unwrapped with the recovery key. Every device is signed out; sign in again.
func (p *Platform) handleRecoverFinish(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Token    string `json:"token"`
		AuthKey  string `json:"authKey"`
		KDF      KDF    `json:"kdf"`
		WrappedK string `json:"wrappedK"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	salt, err := checkKDF(req.KDF)
	if err != nil {
		return err
	}
	wk, err := wrapped("wrappedK", req.WrappedK)
	if err != nil {
		return err
	}
	if len(req.AuthKey) < 40 {
		return httpx.BadRequest("authKey is required")
	}
	p.recoveryMu.Lock()
	g, ok := p.recoveries[req.Token]
	delete(p.recoveries, req.Token)
	p.recoveryMu.Unlock()
	if !ok || time.Now().After(g.expires) {
		return httpx.E(http.StatusUnauthorized, httpx.CodeUnauthorized, "The recovery took too long. Start again.")
	}
	return p.setEncryptionPassword(w, r, g.userID, "", req.AuthKey, req.KDF, salt, wk, "password_recovered")
}

// zeroAccessUser reports whether the user has an encryption password.
func zeroAccessUser(ctx context.Context, q queryer, userID string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_encryption WHERE user_id = ?`, userID).Scan(&n)
	return n > 0, err
}

var errUseEncryptionPassword = httpx.E(http.StatusConflict, httpx.CodeConflict,
	"This account has an encryption password. Change it under Settings → Security → Encryption.")

var _ = core.Principal{}

// signedOutDetail is the security log's note on how many other devices were signed out.
func signedOutDetail(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "signed out 1 other device"
	}
	return fmt.Sprintf("signed out %d other devices", n)
}

// wakeLockedUsers sends a background "wake" push (reason "unlock") to the
// relay devices of every zero-access user whose data is still locked, so an
// app that holds the account key unlocks the Hub without being opened.
// Devices with an open connection already heard "locked" in their hello.
func (p *Platform) wakeLockedUsers(ctx context.Context) {
	if p.cfg.RelayURL == "" {
		return
	}
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT pr.user_id, pr.device_id, pr.platform, pr.endpoint
		FROM push_registrations pr JOIN user_keys k ON k.user_id = pr.user_id
		WHERE k.wrap = 'account' AND pr.kind = 'relay'`)
	if err != nil {
		p.log.Warn("wake locked users", "err", err)
		return
	}
	type target struct{ user, device, platform, token string }
	var targets []target
	for rows.Next() {
		var t target
		if rows.Scan(&t.user, &t.device, &t.platform, &t.token) == nil {
			targets = append(targets, t)
		}
	}
	rows.Close()
	var msgs []relayMessage
	devices := map[string]string{}
	locked := map[string]bool{}
	for _, t := range targets {
		l, seen := locked[t.user]
		if !seen {
			l = p.d.Vault.Locked(ctx, t.user)
			locked[t.user] = l
		}
		if !l || p.ws.deviceConnected(t.device) {
			continue
		}
		msgs = append(msgs, relayMessage{Platform: relayPlatform(t.platform), Token: t.token,
			Payload: RelayPushPayload{Type: "wake", Reason: "unlock"}, CollapseKey: "unlock", Priority: "normal"})
		devices[t.token] = t.device
	}
	if len(msgs) == 0 {
		return
	}
	results, err := p.relayPush(ctx, msgs)
	if err != nil {
		p.log.Warn("wake locked users: relay", "err", err)
		return
	}
	for _, res := range results {
		if res.Unregistered {
			p.dropRegistration(devices[res.Token], res.Token)
		}
	}
	p.log.Info("asked devices to unlock locked accounts", "devices", len(msgs))
}
