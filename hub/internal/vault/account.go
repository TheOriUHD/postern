package vault

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"postern/hub/internal/store"
)

// Zero-access encryption (docs/dev/ZERO-ACCESS.md). A user's data key can be
// wrapped by their account key instead of the master key. The Hub then has it
// only in memory, after one of the user's devices sent it (Unlock); until then
// everything sealed for that user fails with ErrLocked.

// ErrLocked means the user's data key is wrapped by their account key and no
// device has unlocked it since the Hub started.
var ErrLocked = errors.New("vault: the user's data is locked")

// Wrap modes of user_keys.wrap.
const (
	WrapHub     = "hub"
	WrapAccount = "account"
)

// KCV is the check value stored for an account-wrapped key.
func KCV(key []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("postern-kcv-v1"))
	return m.Sum(nil)
}

// OnUnlock registers f to run (in its own goroutine) after a user is unlocked.
func (v *Vault) OnUnlock(f func(userID string)) {
	v.mu.Lock()
	v.onUnlock = append(v.onUnlock, f)
	v.mu.Unlock()
}

// WrapMode returns how the user's data key is wrapped.
func (v *Vault) WrapMode(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, userID string) (string, error) {
	if q == nil {
		q = v.st.R
	}
	var mode string
	err := q.QueryRowContext(ctx, `SELECT wrap FROM user_keys WHERE user_id = ?`, userID).Scan(&mode)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoUserKey
	}
	return mode, err
}

// Locked reports whether the user's data is locked right now.
func (v *Vault) Locked(ctx context.Context, userID string) bool {
	_, err := v.dek(ctx, userID)
	return errors.Is(err, ErrLocked)
}

// Unlock takes the user's data key from a device. It must match the stored
// check value; the key is kept in memory only.
func (v *Vault) Unlock(ctx context.Context, userID string, key []byte) error {
	var mode string
	var kcv []byte
	err := v.st.R.QueryRowContext(ctx, `SELECT wrap, kcv FROM user_keys WHERE user_id = ?`, userID).Scan(&mode, &kcv)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoUserKey
	}
	if err != nil {
		return err
	}
	if mode != WrapAccount {
		return nil // nothing to unlock
	}
	if len(key) != 32 || !hmac.Equal(KCV(key), kcv) {
		return ErrDecrypt
	}
	v.mu.Lock()
	_, was := v.deks[userID]
	v.deks[userID] = append([]byte(nil), key...)
	hooks := append([]func(string){}, v.onUnlock...)
	v.mu.Unlock()
	if !was {
		for _, f := range hooks {
			go f(userID)
		}
	}
	return nil
}

// DataKey returns a copy of the user's data key (for a device turning
// zero-access on or off, after it confirmed the password).
func (v *Vault) DataKey(ctx context.Context, userID string) ([]byte, error) {
	k, err := v.dek(ctx, userID)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), k...), nil
}

// WrapWithAccount stores the user's data key as wrapped by their account key
// (wrapped was made by the device). The key in memory must match kcv.
func (v *Vault) WrapWithAccount(ctx context.Context, tx *store.Tx, userID string, wrapped, kcv []byte) error {
	k, err := v.dek(ctx, userID)
	if err != nil {
		return err
	}
	if !hmac.Equal(KCV(k), kcv) {
		return fmt.Errorf("vault: the check value doesn't match the data key")
	}
	if len(wrapped) < 1+12+16 || wrapped[0] != formatV1 {
		return fmt.Errorf("vault: the wrapped key isn't in the expected format")
	}
	_, err = tx.Exec(`UPDATE user_keys SET wrapped_key = ?, wrap = 'account', kcv = ? WHERE user_id = ?`, wrapped, kcv, userID)
	return err
}

// WrapWithHub wraps the user's (unlocked) data key with the master key again.
func (v *Vault) WrapWithHub(ctx context.Context, tx *store.Tx, userID string) error {
	k, err := v.dek(ctx, userID)
	if err != nil {
		return err
	}
	w, err := seal(v.master, k, "dek:"+userID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE user_keys SET wrapped_key = ?, wrap = 'hub', kcv = NULL WHERE user_id = ?`, w, userID)
	return err
}

// ReplaceUserKey gives the user a new, Hub-wrapped data key. Everything sealed
// with the old one becomes unreadable ("start over" after a lost password).
func (v *Vault) ReplaceUserKey(tx *store.Tx, userID string) error {
	dek := NewKey()
	w, err := seal(v.master, dek, "dek:"+userID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE user_keys SET wrapped_key = ?, wrap = 'hub', kcv = NULL WHERE user_id = ?`, w, userID); err != nil {
		return err
	}
	tx.OnCommit(func() {
		v.mu.Lock()
		v.deks[userID] = dek
		v.mu.Unlock()
	})
	return nil
}

// SealAuth seals a sign-in factor (TOTP secret, passkey) for userID with the
// master key: the Hub must check those while the user's data is locked.
func (v *Vault) SealAuth(userID string, plaintext []byte, aad string) ([]byte, error) {
	return seal(v.master, plaintext, "auth:"+userID+":"+aad)
}

// OpenAuth opens what SealAuth sealed. Factors sealed before (with the user's
// data key) still open while that key is available.
func (v *Vault) OpenAuth(ctx context.Context, userID string, data []byte, aad string) ([]byte, error) {
	if pt, err := open(v.master, data, "auth:"+userID+":"+aad); err == nil {
		return pt, nil
	}
	return v.Open(ctx, userID, data, aad)
}

// SealAuthJSON is SealAuth for a JSON value.
func (v *Vault) SealAuthJSON(userID string, val any, aad string) ([]byte, error) {
	b, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	return v.SealAuth(userID, b, aad)
}

// OpenAuthJSON is OpenAuth for a JSON value.
func (v *Vault) OpenAuthJSON(ctx context.Context, userID string, data []byte, aad string, dst any) error {
	b, err := v.OpenAuth(ctx, userID, data, aad)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}
