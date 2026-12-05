package platform

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// argonParams are the Argon2id parameters for new hashes. Existing hashes keep
// the parameters encoded in them, so these can be raised later.
type argonParams struct {
	Time    uint32
	Memory  uint32 // KiB
	Threads uint8
	KeyLen  uint32
}

// defaultArgon follows the OWASP recommendation range while staying fast
// enough for a Raspberry Pi (~100-250 ms per hash). Tests lower it.
var defaultArgon = argonParams{Time: 3, Memory: 64 * 1024, Threads: 2, KeyLen: 32}

// hashSlots bounds concurrent Argon2 computations (each uses Memory KiB) so
// a burst of login attempts cannot exhaust RAM.
var hashSlots = make(chan struct{}, 4)

func argonKey(pw string, salt []byte, prm argonParams) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey([]byte(pw), salt, prm.Time, prm.Memory, prm.Threads, prm.KeyLen)
}

// hashPassword returns a PHC-format Argon2id hash:
// $argon2id$v=19$m=65536,t=3,p=2$<salt>$<hash>
func hashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	prm := defaultArgon
	key := argonKey(pw, salt, prm)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, prm.Memory, prm.Time, prm.Threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// verifyPassword checks pw against an encoded hash in constant time.
func verifyPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	var prm argonParams
	var threads int
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &prm.Memory, &prm.Time, &threads); err != nil {
		return false
	}
	if threads < 1 || threads > 255 || prm.Memory < 8 || prm.Memory > 1<<22 || prm.Time < 1 || prm.Time > 64 {
		return false
	}
	prm.Threads = uint8(threads)
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) < 16 || len(want) > 128 {
		return false
	}
	prm.KeyLen = uint32(len(want))
	got := argonKey(pw, salt, prm)
	return subtle.ConstantTimeCompare(got, want) == 1
}

var (
	dummyOnce sync.Once
	dummyHash string
)

// burnPasswordCheck spends the same time as a real verification, so the
// response time does not reveal whether an account exists.
func burnPasswordCheck(pw string) {
	dummyOnce.Do(func() { dummyHash, _ = hashPassword("not-a-real-password-" + randomString(8)) })
	verifyPassword(dummyHash, pw)
}

// randomString returns n characters from an unambiguous alphabet.
func randomString(n int) string {
	const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	limit := 256 - 256%len(alphabet) // rejection sampling: no modulo bias
	out := make([]byte, 0, n)
	buf := make([]byte, 2*n+8)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			panic(err)
		}
		for _, v := range buf {
			if int(v) < limit && len(out) < n {
				out = append(out, alphabet[int(v)%len(alphabet)])
			}
		}
	}
	return string(out)
}

// generatePassword returns a strong temporary password (e.g. for admin resets).
func generatePassword() string {
	return randomString(5) + "-" + randomString(5) + "-" + randomString(5) + "-" + randomString(5)
}
