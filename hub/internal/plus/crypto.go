package plus

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"postern/hub/internal/vault"
)

// keys holds the service's master key (<data>/plus.key, like the Hub's
// hub.key). It seals TOTP secrets, Hub secrets and the OIDC signing key.
type keys struct{ master []byte }

func loadKeys(path string) (*keys, error) {
	k, err := vault.LoadOrCreateKey(path, "")
	if err != nil {
		return nil, err
	}
	return &keys{master: k}, nil
}

func (k *keys) seal(plaintext []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(k.master)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{1}, nonce...)
	return g.Seal(out, nonce, plaintext, []byte(aad)), nil
}

var errDecrypt = errors.New("plus: can't decrypt")

func (k *keys) open(data []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(k.master)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(data) < 1+g.NonceSize()+g.Overhead() || data[0] != 1 {
		return nil, errDecrypt
	}
	pt, err := g.Open(nil, data[1:1+g.NonceSize()], data[1+g.NonceSize():], []byte(aad))
	if err != nil {
		return nil, errDecrypt
	}
	return pt, nil
}

// mac is an HMAC of the master key (stable tokens derived from ids).
func (k *keys) mac(label string, parts ...string) string {
	m := hmac.New(sha256.New, k.master)
	m.Write([]byte(label))
	for _, p := range parts {
		m.Write([]byte{0})
		m.Write([]byte(p))
	}
	return hex.EncodeToString(m.Sum(nil))
}

// ─── passwords (the Hub's Argon2id PHC format) ───

type argonParams struct {
	Time    uint32
	Memory  uint32
	Threads uint8
	KeyLen  uint32
}

var defaultArgon = argonParams{Time: 3, Memory: 64 * 1024, Threads: 2, KeyLen: 32}

var hashSlots = make(chan struct{}, 4)

func argonKey(pw string, salt []byte, p argonParams) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey([]byte(pw), salt, p.Time, p.Memory, p.Threads, p.KeyLen)
}

func hashPassword(pw string) (string, error) {
	salt := randomBytes(16)
	p := defaultArgon
	key := argonKey(pw, salt, p)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Time, p.Threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

func verifyPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	var p argonParams
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil {
		return false
	}
	if p.Memory > 1<<20 || p.Time > 20 || p.Threads == 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	p.KeyLen = uint32(len(want))
	return subtle.ConstantTimeCompare(argonKey(pw, salt, p), want) == 1
}

// burnPasswordCheck spends the time of a check for unknown accounts.
var burnHash, _ = hashPassword("postern-plus-timing")

func burnPasswordCheck(pw string) { verifyPassword(burnHash, pw) }

const minPasswordLen = 10

// common are passwords too common to accept even at 10+ characters.
var common = map[string]bool{
	"1234567890": true, "12345678910": true, "123456789012": true, "0123456789": true, "qwertyuiop": true,
	"password12": true, "password123": true, "password1234": true, "passwort123": true, "iloveyou12": true,
	"qwertzuiop": true, "1q2w3e4r5t": true, "abcdefghij": true, "aaaaaaaaaa": true, "1111111111": true,
	"letmein123": true, "welcome123": true, "postern123": true, "posternplus": true, "administrator": true,
}

func checkPassword(pw string) error {
	if utf8.RuneCountInString(pw) < minPasswordLen {
		return apiErr(400, "password_weak", fmt.Sprintf("Use at least %d characters.", minPasswordLen))
	}
	if len(pw) > 1024 {
		return apiErr(400, "password_weak", "That password is too long.")
	}
	if common[strings.ToLower(pw)] {
		return apiErr(400, "password_weak", "That password is too common. Pick another one.")
	}
	return nil
}

// ─── random values ───

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// token is a URL-safe secret with n bytes of entropy.
func token(n int) string { return base64.RawURLEncoding.EncodeToString(randomBytes(n)) }

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// newID returns "<prefix>_<20 base32 chars>".
func newID(prefix string) string {
	return prefix + "_" + strings.ToLower(b32.EncodeToString(randomBytes(13)))[:20]
}

// newHubID returns 10 lowercase base32 characters.
func newHubID() string { return strings.ToLower(b32.EncodeToString(randomBytes(7)))[:10] }

// sixDigits is a numeric one-time code.
func sixDigits() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

// recoveryCode is "xxxx-xxxx" from an unambiguous alphabet.
func recoveryCode() string {
	const alpha = "abcdefghjkmnpqrstuvwxyz23456789"
	var b strings.Builder
	for i := 0; i < 8; i++ {
		if i == 4 {
			b.WriteByte('-')
		}
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alpha))))
		b.WriteByte(alpha[n.Int64()])
	}
	return b.String()
}

// accessCode is a random sign-up code, XXXX-XXXX-XXXX (about 59 bits).
func accessCode() string {
	return strings.ToUpper(recoveryCode() + "-" + recoveryCode()[:4])
}

func normalizeRecoveryCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	if len(s) == 8 && !strings.Contains(s, "-") {
		s = s[:4] + "-" + s[4:]
	}
	return s
}

func constEq(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
