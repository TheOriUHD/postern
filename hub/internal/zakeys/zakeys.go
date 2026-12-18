// Package zakeys is the device side of zero-access encryption
// (docs/dev/ZERO-ACCESS.md): it turns a password into what a device sends
// (the auth key) and what it keeps (the password key), and wraps keys in the
// vault's AES-GCM format. The web app has the same in TypeScript
// (packages/core/src/zeroaccess.ts); both must stay byte-for-byte equal.
package zakeys

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"io"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/hkdf"
)

// Default Argon2id parameters for new encryption passwords.
const (
	DefaultT = 3
	DefaultM = 64 << 10 // KiB
	DefaultP = 1
)

// Params are the Argon2id parameters and salt of one account.
type Params struct {
	Salt    []byte
	T, M, P uint32
}

// NewParams returns the default parameters with a fresh salt.
func NewParams() Params {
	return Params{Salt: Random(16), T: DefaultT, M: DefaultM, P: DefaultP}
}

// Keys derived from a password.
type Keys struct {
	AuthKey string // base64; sent instead of the password
	PwKey   []byte // wraps the account key; never leaves the device
}

// Derive turns a password into Keys.
func Derive(password string, p Params) Keys {
	m := argon2.IDKey([]byte(password), p.Salt, p.T, p.M, uint8(p.P), 32)
	return Keys{AuthKey: base64.StdEncoding.EncodeToString(expand(m, "postern-auth-v1")), PwKey: expand(m, "postern-enc-v1")}
}

// RecoveryAuth is what proves the recovery key to the Hub.
func RecoveryAuth(recoveryKey []byte) string {
	return base64.StdEncoding.EncodeToString(expand(recoveryKey, "postern-recovery-auth-v1"))
}

func expand(secret []byte, info string) []byte {
	out := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, secret, nil, []byte(info)), out); err != nil {
		panic(err)
	}
	return out
}

// KCV is the check value of a data key (vault.KCV).
func KCV(key []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("postern-kcv-v1"))
	return m.Sum(nil)
}

// Random returns n random bytes.
func Random(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// ErrDecrypt means a wrapped value didn't open with the key (wrong password).
var ErrDecrypt = errors.New("zakeys: wrong key")

// Seal wraps plaintext with key: version byte 1, 12-byte nonce, AES-256-GCM.
func Seal(key, plaintext []byte, aad string) []byte {
	g := gcm(key)
	out := make([]byte, 1+12, 1+12+len(plaintext)+16)
	out[0] = 1
	copy(out[1:], Random(12))
	return g.Seal(out, out[1:13], plaintext, []byte(aad))
}

// Open unwraps what Seal (or the Hub's vault) wrapped.
func Open(key, data []byte, aad string) ([]byte, error) {
	if len(data) < 1+12+16 || data[0] != 1 {
		return nil, ErrDecrypt
	}
	pt, err := gcm(key).Open(nil, data[1:13], data[13:], []byte(aad))
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}

func gcm(key []byte) cipher.AEAD {
	b, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		panic(err)
	}
	return g
}

// AAD strings, shared with the Hub.
func AADAccountKey(userID string) string         { return "account-key:" + userID }
func AADAccountKeyRecovery(userID string) string { return "account-key-recovery:" + userID }
func AADDataKey(userID string) string            { return "dek:" + userID }

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// FormatRecoveryKey shows a recovery key as 13 groups of 4 characters.
func FormatRecoveryKey(k []byte) string {
	s := b32.EncodeToString(k)
	var parts []string
	for len(s) > 0 {
		n := min(4, len(s))
		parts = append(parts, s[:n])
		s = s[n:]
	}
	return strings.Join(parts, "-")
}

// ParseRecoveryKey reads a recovery key as typed (case, spaces and dashes
// don't matter; 0/1/8 are read as O/I/B).
func ParseRecoveryKey(s string) ([]byte, error) {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "0", "O", "1", "I", "8", "B").Replace(s))
	k, err := b32.DecodeString(s)
	if err != nil || len(k) != 32 {
		return nil, errors.New("that isn't a recovery key")
	}
	return k, nil
}

// ── Sealing to a device (push previews, pairing) ──
//
// Devices hold a P-256 key pair (built into CryptoKit, Android, .NET and
// WebCrypto). Sealed box: 0x01 | ephemeral public key (65 bytes, uncompressed)
// | AES-256-GCM(key, nonce || ciphertext || tag) where key =
// HKDF-SHA256(ECDH(ephemeral, recipient), salt = eph || recipient, info).

// Sealing purposes, used as HKDF info so a box for one use can't be replayed as another.
const (
	PurposePush    = "postern-push-v1"
	PurposePairing = "postern-pairing-v1"
)

// ErrBadPublicKey is returned for a device key that isn't an uncompressed P-256 point.
var ErrBadPublicKey = errors.New("zakeys: not a P-256 public key")

// ParsePublicKey checks a device's public key (65-byte uncompressed P-256 point).
func ParsePublicKey(raw []byte) (*ecdh.PublicKey, error) {
	if len(raw) != 65 {
		return nil, ErrBadPublicKey
	}
	k, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, ErrBadPublicKey
	}
	return k, nil
}

// NewDeviceKey makes a P-256 key pair (tests and Go-based devices).
func NewDeviceKey() *ecdh.PrivateKey {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	return k
}

func boxKey(shared, eph, recipient []byte, purpose string) []byte {
	salt := append(append([]byte{}, eph...), recipient...)
	out := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, salt, []byte(purpose)), out); err != nil {
		panic(err)
	}
	return out
}

// SealTo encrypts plaintext so only the holder of recipient's private key can open it.
func SealTo(recipient *ecdh.PublicKey, plaintext []byte, purpose string) ([]byte, error) {
	eph, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := eph.ECDH(recipient)
	if err != nil {
		return nil, err
	}
	ephPub := eph.PublicKey().Bytes()
	key := boxKey(shared, ephPub, recipient.Bytes(), purpose)
	inner := Seal(key, plaintext, purpose) // 0x01 | nonce | ct
	out := make([]byte, 0, 1+65+len(inner)-1)
	out = append(out, 1)
	out = append(out, ephPub...)
	return append(out, inner[1:]...), nil
}

// OpenSealed reverses SealTo with the recipient's private key.
func OpenSealed(priv *ecdh.PrivateKey, box []byte, purpose string) ([]byte, error) {
	if len(box) < 1+65+12+16 || box[0] != 1 {
		return nil, ErrDecrypt
	}
	eph, err := ecdh.P256().NewPublicKey(box[1:66])
	if err != nil {
		return nil, ErrDecrypt
	}
	shared, err := priv.ECDH(eph)
	if err != nil {
		return nil, err
	}
	key := boxKey(shared, box[1:66], priv.PublicKey().Bytes(), purpose)
	return Open(key, append([]byte{1}, box[66:]...), purpose)
}

// Limits for Argon2id parameters a device accepts from a Hub (the Hub enforces
// the same when they are set): a device never spends more than 1 GiB or 10
// passes because a Hub said so.
const (
	MinT, MaxT = 2, 10
	MinM, MaxM = 32 << 10, 1 << 20 // KiB
	MinP, MaxP = 1, 4
)

// ErrBadParams is returned for key-derivation parameters outside the limits.
var ErrBadParams = errors.New("zakeys: unsupported key derivation parameters")

// CheckParams checks parameters received from a Hub before deriving with them.
func CheckParams(p Params) error {
	if len(p.Salt) != 16 || p.T < MinT || p.T > MaxT || p.M < MinM || p.M > MaxM || p.P < MinP || p.P > MaxP {
		return ErrBadParams
	}
	return nil
}
