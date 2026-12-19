package vault

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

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
	// mail.db may be waiting for this user (POSTERN_INDEX_LOCK).
	if err := v.indexAfterUnlock(ctx, userID, key); err != nil {
		return fmt.Errorf("vault: open the mail index: %w", err)
	}
	if !was {
		for _, f := range hooks {
			go f(userID)
		}
	}
	return nil
}

// UnlockedKeys returns copies of the data keys devices sent since the Hub
// started (account-wrapped users only), by user.
func (v *Vault) UnlockedKeys() map[string][]byte {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make(map[string][]byte, len(v.deks))
	for id, k := range v.deks {
		out[id] = append([]byte(nil), k...)
	}
	return out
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

// pendingKey is a fresh data key handed to a device turning zero-access on;
// it becomes the user's key when the device sends it back wrapped.
type pendingKey struct {
	key     []byte
	expires time.Time
}

const pendingKeyTTL = 15 * time.Minute

// NewDataKey returns a fresh data key for a device turning zero-access on
// (WrapWithAccount then rotates to it). Until then nothing changes.
func (v *Vault) NewDataKey(userID string) []byte {
	k := NewKey()
	v.mu.Lock()
	for id, p := range v.pending {
		if time.Now().After(p.expires) {
			delete(v.pending, id)
		}
	}
	v.pending[userID] = pendingKey{key: k, expires: time.Now().Add(pendingKeyTTL)}
	v.mu.Unlock()
	return append([]byte(nil), k...)
}

// WrapWithAccount stores the user's data key as wrapped by their account key
// (wrapped was made by the device). kcv names the key: a fresh one from
// NewDataKey (the user's data key is rotated: the current key and any earlier
// ones are kept, sealed with the new key, for older data), or the current one.
func (v *Vault) WrapWithAccount(ctx context.Context, tx *store.Tx, userID string, wrapped, kcv []byte) error {
	k, err := v.dek(ctx, userID)
	if err != nil {
		return err
	}
	if len(wrapped) < 1+12+16 || wrapped[0] != formatV1 {
		return fmt.Errorf("vault: the wrapped key isn't in the expected format")
	}
	v.mu.RLock()
	p, havePending := v.pending[userID]
	v.mu.RUnlock()
	if havePending && time.Now().Before(p.expires) && hmac.Equal(KCV(p.key), kcv) {
		prev, err := v.previous(ctx, userID, k)
		if err != nil {
			return err
		}
		keys := append([][]byte{k}, prev...)
		sealedPrev, err := sealKeyList(p.key, keys, userID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE user_keys SET wrapped_key = ?, wrap = 'account', kcv = ?, previous_keys = ? WHERE user_id = ?`,
			wrapped, kcv, sealedPrev, userID); err != nil {
			return err
		}
		tx.OnCommit(func() {
			v.mu.Lock()
			v.deks[userID] = p.key
			v.prev[userID] = keys
			delete(v.pending, userID)
			v.mu.Unlock()
			_ = v.syncIndexWraps(context.Background())
		})
		return nil
	}
	if !hmac.Equal(KCV(k), kcv) {
		return fmt.Errorf("vault: the check value doesn't match the data key")
	}
	if _, err = tx.Exec(`UPDATE user_keys SET wrapped_key = ?, wrap = 'account', kcv = ? WHERE user_id = ?`, wrapped, kcv, userID); err != nil {
		return err
	}
	tx.OnCommit(func() { _ = v.syncIndexWraps(context.Background()) })
	return nil
}

// previous returns the user's earlier data keys (cur is the current one).
func (v *Vault) previous(ctx context.Context, userID string, cur []byte) ([][]byte, error) {
	v.mu.RLock()
	keys, ok := v.prev[userID]
	v.mu.RUnlock()
	if ok {
		return keys, nil
	}
	var sealed []byte
	err := v.st.R.QueryRowContext(ctx, `SELECT previous_keys FROM user_keys WHERE user_id = ?`, userID).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoUserKey
	}
	if err != nil {
		return nil, err
	}
	if len(sealed) > 0 {
		b, err := open(cur, sealed, "previous-keys:"+userID)
		if err != nil {
			return nil, fmt.Errorf("vault: open earlier keys: %w", err)
		}
		if err := json.Unmarshal(b, &keys); err != nil {
			return nil, err
		}
	}
	v.mu.Lock()
	v.prev[userID] = keys
	v.mu.Unlock()
	return keys, nil
}

func sealKeyList(key []byte, keys [][]byte, userID string) ([]byte, error) {
	b, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	return seal(key, b, "previous-keys:"+userID)
}

// AdoptAccountKey makes a data key the device created the user's key, wrapped
// by their account key (a new hosted user whose encryption password is set
// before anything was sealed for them: there is nothing to rotate from). The
// user is locked until a device unlocks.
func (v *Vault) AdoptAccountKey(tx *store.Tx, userID string, wrapped, kcv []byte) error {
	if len(wrapped) < 1+12+16 || wrapped[0] != formatV1 {
		return fmt.Errorf("vault: the wrapped key isn't in the expected format")
	}
	if len(kcv) != 32 {
		return fmt.Errorf("vault: the check value isn't valid")
	}
	res, err := tx.Exec(`UPDATE user_keys SET wrapped_key = ?, wrap = 'account', kcv = ?, previous_keys = NULL WHERE user_id = ?`, wrapped, kcv, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoUserKey
	}
	tx.OnCommit(func() {
		v.mu.Lock()
		delete(v.deks, userID)
		delete(v.prev, userID)
		delete(v.pending, userID)
		v.mu.Unlock()
		_ = v.syncIndexWraps(context.Background())
	})
	return nil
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
	if _, err = tx.Exec(`UPDATE user_keys SET wrapped_key = ?, wrap = 'hub', kcv = NULL WHERE user_id = ?`, w, userID); err != nil {
		return err
	}
	tx.OnCommit(func() { _ = v.syncIndexWraps(context.Background()) })
	return nil
}

// ReplaceUserKey gives the user a new, Hub-wrapped data key. Everything sealed
// with the old one becomes unreadable ("start over" after a lost password).
func (v *Vault) ReplaceUserKey(tx *store.Tx, userID string) error {
	dek := NewKey()
	w, err := seal(v.master, dek, "dek:"+userID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE user_keys SET wrapped_key = ?, wrap = 'hub', kcv = NULL, previous_keys = NULL WHERE user_id = ?`, w, userID); err != nil {
		return err
	}
	tx.OnCommit(func() {
		v.mu.Lock()
		v.deks[userID] = dek
		v.prev[userID] = nil
		v.mu.Unlock()
		_ = v.syncIndexWraps(context.Background())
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
