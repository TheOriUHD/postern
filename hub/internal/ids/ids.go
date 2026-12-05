// Package ids generates prefixed, sortable identifiers and random tokens.
//
// IDs look like "thr_01jc3k5h2v8e9q1w2x3y4z5a6b": a short type prefix, an
// underscore and a lowercase ULID (time-sortable, 26 chars).
package ids

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

// Common prefixes. Packages may define more; keep them 3-4 lowercase letters.
const (
	User       = "usr"
	Device     = "dev"
	Session    = "ses"
	Mailbox    = "mbx"
	Folder     = "fld"
	Message    = "msg"
	Thread     = "thr"
	Identity   = "idn"
	Space      = "spc"
	Tag        = "tag"
	Rule       = "rul"
	Split      = "spl"
	Template   = "tpl"
	Draft      = "drf"
	Outbox     = "obx"
	Upload     = "upl"
	Attachment = "att"
	Contact    = "con"
	Invite     = "inv"
	Passkey    = "pky"
	Event      = "evt"
	Flow       = "flw"
	Push       = "psh"
)

var (
	mu      sync.Mutex
	entropy = ulid.Monotonic(rand.Reader, 0)
)

// New returns a new prefixed ID.
func New(prefix string) string {
	mu.Lock()
	id := ulid.MustNew(ulid.Timestamp(time.Now()), entropy)
	mu.Unlock()
	return prefix + "_" + strings.ToLower(id.String())
}

// HasPrefix reports whether id carries the given type prefix.
func HasPrefix(id, prefix string) bool { return strings.HasPrefix(id, prefix+"_") }

// Token returns a URL-safe random token with n bytes of entropy.
func Token(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Hash returns the hex SHA-256 of a token. Store hashes, never raw tokens.
func Hash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// HumanCode returns a short code like "K7QF-2M9X" from an unambiguous alphabet,
// for pairing and invites that people may type.
func HumanCode() string {
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, 0, 9)
	for i, v := range b {
		if i == 4 {
			out = append(out, '-')
		}
		out = append(out, alphabet[int(v)%len(alphabet)])
	}
	return string(out)
}

// Valid reports whether id looks like an ID of the given type created by New
// (prefix, "_", 26 lowercase base32/alphanumeric characters). Used to accept
// client-generated IDs on creates (offline-first devices, DIRECT-MODE.md §11).
func Valid(id, prefix string) bool {
	if !HasPrefix(id, prefix) || len(id) != len(prefix)+1+26 {
		return false
	}
	for _, r := range id[len(prefix)+1:] {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
