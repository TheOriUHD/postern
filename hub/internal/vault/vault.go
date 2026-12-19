// Package vault encrypts secrets and user data at rest.
//
// A random 256-bit master key lives in a key file kept separate from the
// database (so a leaked DB or backup alone reveals nothing). Each user gets a
// random data encryption key (DEK) wrapped by the master key; deleting the
// wrapped DEK crypto-shreds everything encrypted for that user. Hub-wide
// secrets (OAuth client secrets, VAPID keys, relay tokens) are sealed with the
// master key directly.
//
// A key file can be "sealed" with a passphrase (Argon2id), which then must be
// supplied via POSTERN_KEY_PASSPHRASE when the Hub starts.
package vault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"

	"postern/hub/internal/fsperm"
	"postern/hub/internal/store"
)

const (
	headerPlain  = "mailclient-hub-key-v1:"
	headerSealed = "mailclient-hub-sealed-key-v1:"
	formatV1     = byte(1)
)

// ErrNoUserKey means the user has no data key (users get one at creation).
var ErrNoUserKey = errors.New("vault: user has no data key")

// ErrDecrypt means ciphertext could not be authenticated.
var ErrDecrypt = errors.New("vault: decryption failed")

// Vault performs authenticated encryption (AES-256-GCM).
type Vault struct {
	st     *store.Store
	master []byte

	mu       sync.RWMutex
	deks     map[string][]byte
	onUnlock []func(userID string)
	// prev: earlier data keys per user (rotation, account.go), loaded on demand.
	prev map[string][][]byte
	// pending: a fresh data key handed to a device turning zero-access on.
	pending map[string]pendingKey
	// index: the index key (mail.db) once known; indexLock: see OpenIndex.
	index     []byte
	indexLock bool
}

// Open loads (or, if missing, creates) the master key file and returns a Vault.
func Open(keyFile, passphrase string, st *store.Store) (*Vault, error) {
	master, err := LoadOrCreateKey(keyFile, passphrase)
	if err != nil {
		return nil, err
	}
	return &Vault{st: st, master: master, deks: map[string][]byte{}, prev: map[string][][]byte{}, pending: map[string]pendingKey{}}, nil
}

// LoadOrCreateKey reads the master key from path, creating a new plain key
// file (mode 0600) if it does not exist.
func LoadOrCreateKey(path, passphrase string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := WriteKeyFile(path, key, passphrase); err != nil {
			return nil, err
		}
		return key, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read key file: %w", err)
	}
	return ParseKeyFile(strings.TrimSpace(string(b)), passphrase)
}

// ParseKeyFile decodes key file contents.
func ParseKeyFile(s, passphrase string) ([]byte, error) {
	switch {
	case strings.HasPrefix(s, headerPlain):
		key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, headerPlain))
		if err != nil || len(key) != 32 {
			return nil, errors.New("vault: malformed key file")
		}
		return key, nil
	case strings.HasPrefix(s, headerSealed):
		if passphrase == "" {
			return nil, errors.New("vault: key file is sealed; set POSTERN_KEY_PASSPHRASE")
		}
		parts := strings.Split(strings.TrimPrefix(s, headerSealed), ":")
		if len(parts) != 2 {
			return nil, errors.New("vault: malformed sealed key file")
		}
		salt, err1 := base64.StdEncoding.DecodeString(parts[0])
		blob, err2 := base64.StdEncoding.DecodeString(parts[1])
		if err1 != nil || err2 != nil {
			return nil, errors.New("vault: malformed sealed key file")
		}
		kek := argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, 32)
		key, err := open(kek, blob, "master-key")
		if err != nil {
			return nil, errors.New("vault: wrong passphrase for sealed key file")
		}
		return key, nil
	default:
		return nil, errors.New("vault: unrecognized key file format")
	}
}

// WriteKeyFile writes key to path (0600). A non-empty passphrase seals it.
func WriteKeyFile(path string, key []byte, passphrase string) error {
	if len(key) != 32 {
		return errors.New("vault: key must be 32 bytes")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var content string
	if passphrase == "" {
		content = headerPlain + base64.StdEncoding.EncodeToString(key)
	} else {
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return err
		}
		kek := argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, 32)
		blob, err := seal(kek, key, "master-key")
		if err != nil {
			return err
		}
		content = headerSealed + base64.StdEncoding.EncodeToString(salt) + ":" + base64.StdEncoding.EncodeToString(blob)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content+"\n"), 0o600); err != nil {
		return err
	}
	// On Windows 0600 means nothing: set the access list.
	if err := fsperm.MakePrivate(tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// NewKey returns a fresh random 32-byte key.
func NewKey() []byte {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return k
}

// CreateUserKey creates and stores a DEK for userID inside tx. Call it in the
// same transaction that creates the user.
func (v *Vault) CreateUserKey(tx *store.Tx, userID string) error {
	dek := NewKey()
	wrapped, err := seal(v.master, dek, "dek:"+userID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO user_keys(user_id, wrapped_key, created_at) VALUES (?, ?, ?)`,
		userID, wrapped, store.Now()); err != nil {
		return fmt.Errorf("vault: store user key: %w", err)
	}
	tx.OnCommit(func() {
		v.mu.Lock()
		v.deks[userID] = dek
		v.mu.Unlock()
	})
	return nil
}

// DeleteUserKey removes the user's DEK inside tx (crypto-shredding all data
// sealed for them).
func (v *Vault) DeleteUserKey(tx *store.Tx, userID string) error {
	if _, err := tx.Exec(`DELETE FROM user_keys WHERE user_id = ?`, userID); err != nil {
		return err
	}
	tx.OnCommit(func() {
		v.mu.Lock()
		delete(v.deks, userID)
		delete(v.prev, userID)
		v.mu.Unlock()
		_ = v.syncIndexWraps(context.Background())
	})
	return nil
}

func (v *Vault) dek(ctx context.Context, userID string) ([]byte, error) {
	v.mu.RLock()
	k, ok := v.deks[userID]
	v.mu.RUnlock()
	if ok {
		return k, nil
	}
	var wrapped []byte
	var mode string
	err := v.st.R.QueryRowContext(ctx, `SELECT wrapped_key, wrap FROM user_keys WHERE user_id = ?`, userID).Scan(&wrapped, &mode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoUserKey
	}
	if err != nil {
		return nil, err
	}
	if mode == WrapAccount {
		return nil, ErrLocked
	}
	k, err = open(v.master, wrapped, "dek:"+userID)
	if err != nil {
		return nil, fmt.Errorf("vault: unwrap user key: %w", err)
	}
	v.mu.Lock()
	v.deks[userID] = k
	v.mu.Unlock()
	return k, nil
}

// Seal encrypts plaintext for userID. aad binds the ciphertext to its
// purpose/location (e.g. "mailbox-cred:mbx_123"); the same aad is required to
// open it.
func (v *Vault) Seal(ctx context.Context, userID string, plaintext []byte, aad string) ([]byte, error) {
	k, err := v.dek(ctx, userID)
	if err != nil {
		return nil, err
	}
	return seal(k, plaintext, aad)
}

// Open decrypts data sealed with Seal (with the current data key, or one the
// user had before a rotation).
func (v *Vault) Open(ctx context.Context, userID string, data []byte, aad string) ([]byte, error) {
	k, err := v.dek(ctx, userID)
	if err != nil {
		return nil, err
	}
	out, err := open(k, data, aad)
	if !errors.Is(err, ErrDecrypt) {
		return out, err
	}
	prev, perr := v.previous(ctx, userID, k)
	if perr != nil {
		return nil, err
	}
	for _, pk := range prev {
		if out, perr := open(pk, data, aad); perr == nil {
			return out, nil
		}
	}
	return nil, err
}

// SealJSON marshals v and seals it.
func (v *Vault) SealJSON(ctx context.Context, userID string, val any, aad string) ([]byte, error) {
	b, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	return v.Seal(ctx, userID, b, aad)
}

// OpenJSON opens data and unmarshals it into dst.
func (v *Vault) OpenJSON(ctx context.Context, userID string, data []byte, aad string, dst any) error {
	b, err := v.Open(ctx, userID, data, aad)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

// SealHub encrypts a Hub-wide secret with the master key.
func (v *Vault) SealHub(plaintext []byte, aad string) ([]byte, error) {
	return seal(v.master, plaintext, "hub:"+aad)
}

// OpenHub decrypts a Hub-wide secret.
func (v *Vault) OpenHub(data []byte, aad string) ([]byte, error) {
	return open(v.master, data, "hub:"+aad)
}

// Rewrap re-encrypts every user DEK with newMaster. Hub-wide secrets sealed
// with SealHub must be re-sealed by their owners (see RewrapHubSecret).
func (v *Vault) Rewrap(ctx context.Context, newMaster []byte) error {
	type row struct {
		user    string
		wrapped []byte
	}
	// Keys wrapped by an account key don't involve the master key.
	rows, err := v.st.R.QueryContext(ctx, `SELECT user_id, wrapped_key FROM user_keys WHERE wrap = 'hub'`)
	if err != nil {
		return err
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.user, &r.wrapped); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	rows.Close()
	return v.st.Tx(ctx, func(tx *store.Tx) error {
		for _, r := range all {
			dek, err := open(v.master, r.wrapped, "dek:"+r.user)
			if err != nil {
				return fmt.Errorf("unwrap %s: %w", r.user, err)
			}
			nw, err := seal(newMaster, dek, "dek:"+r.user)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE user_keys SET wrapped_key = ? WHERE user_id = ?`, nw, r.user); err != nil {
				return err
			}
		}
		// The index key (mail.db), when the master key holds it.
		var w []byte
		err := tx.QueryRow(`SELECT wrapped FROM index_keys WHERE holder = ?`, indexHolderHub).Scan(&w)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		s, err := open(v.master, w, indexAAD(indexHolderHub))
		if err != nil {
			return fmt.Errorf("unwrap the index key: %w", err)
		}
		nw, err := seal(newMaster, s, indexAAD(indexHolderHub))
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE index_keys SET wrapped = ? WHERE holder = ?`, nw, indexHolderHub)
		return err
	})
}

// RewrapHubSecret re-seals a Hub secret from the current master to newMaster.
func (v *Vault) RewrapHubSecret(data []byte, aad string, newMaster []byte) ([]byte, error) {
	pt, err := v.OpenHub(data, aad)
	if err != nil {
		return nil, err
	}
	return seal(newMaster, pt, "hub:"+aad)
}

func seal(key, plaintext []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 1+gcm.NonceSize(), 1+gcm.NonceSize()+len(plaintext)+gcm.Overhead())
	out[0] = formatV1
	if _, err := rand.Read(out[1:]); err != nil {
		return nil, err
	}
	return gcm.Seal(out, out[1:1+gcm.NonceSize()], plaintext, []byte(aad)), nil
}

func open(key, data []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(data) < 1+gcm.NonceSize()+gcm.Overhead() || data[0] != formatV1 {
		return nil, ErrDecrypt
	}
	pt, err := gcm.Open(nil, data[1:1+gcm.NonceSize()], data[1+gcm.NonceSize():], []byte(aad))
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}
