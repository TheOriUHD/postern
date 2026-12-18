package updates

import (
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"path"
	"strings"
)

// DefaultFeed is where Hubs look for updates (docs/dev/UPDATES.md). The
// environment variable POSTERN_UPDATE_FEED overrides it (tests, a mirror).
const DefaultFeed = "https://updates.posternmail.app"

// PublicKeyBase64 is the release signing key (raw Ed25519, base64). The same
// key is in deploy/updates/update-signing.pub and every app.
const PublicKeyBase64 = "B1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM="

// SignaturePrefix starts every signed message (UPDATES.md, "Signing").
const SignaturePrefix = "postern-update:v1"

// ManifestSchema is the manifest schema this Hub understands.
const ManifestSchema = 1

// maxManifestBytes caps what is read of latest.json.
const maxManifestBytes = 1 << 20

// testPublicKey replaces the release key in a test build only (an
// end-to-end update test against a feed signed with a throwaway key):
// -ldflags "-X postern/hub/internal/updates.testPublicKey=<base64>".
// Release builds never set it.
var testPublicKey string

// PublicKey is the built-in release key.
func PublicKey() ed25519.PublicKey {
	key := PublicKeyBase64
	if testPublicKey != "" {
		key = testPublicKey
	}
	b, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(b) != ed25519.PublicKeySize {
		panic("updates: bad built-in public key")
	}
	return ed25519.PublicKey(b)
}

// Manifest is <channel>/latest.json.
type Manifest struct {
	Schema  int                  `json:"schema"`
	Version string               `json:"version"`
	Date    string               `json:"date,omitempty"`
	Notes   string               `json:"notes,omitempty"`
	Files   map[string]FileEntry `json:"files"`
}

// FileEntry is one target of a release. Packages have File/Size/SHA512/Sig;
// the Docker image has Image/Tag.
type FileEntry struct {
	File   string `json:"file,omitempty"`
	Size   int64  `json:"size,omitempty"`
	SHA512 string `json:"sha512,omitempty"`
	Sig    string `json:"sig,omitempty"`
	Image  string `json:"image,omitempty"`
	Tag    string `json:"tag,omitempty"`
	// Digest is the image's multi-arch digest ("sha256:<64 hex>"), when the
	// release tooling added it; the updater then pulls exactly that image.
	Digest string `json:"digest,omitempty"`
}

// ValidDigest reports whether d is "sha256:" and 64 lowercase hex digits.
func ValidDigest(d string) bool {
	hex, ok := strings.CutPrefix(d, "sha256:")
	if !ok || len(hex) != 64 {
		return false
	}
	for _, c := range hex {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// ParseManifest reads a manifest and checks what every use relies on: the
// schema, a semver version and, for package targets, a file name without
// tricks. Unknown fields and targets are ignored.
func ParseManifest(b []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("the update feed's manifest isn't valid JSON: %w", err)
	}
	if m.Schema != ManifestSchema {
		return nil, fmt.Errorf("the update feed's manifest has schema %d; this Hub reads schema %d (update it by hand)", m.Schema, ManifestSchema)
	}
	if _, ok := ParseVersion(m.Version); !ok {
		return nil, fmt.Errorf("the update feed's manifest has no valid version (%q)", truncate(m.Version, 40))
	}
	if m.Files == nil {
		m.Files = map[string]FileEntry{}
	}
	return &m, nil
}

// ReadManifest is ParseManifest over at most 1 MiB of r.
func ReadManifest(r io.Reader) (*Manifest, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxManifestBytes {
		return nil, errors.New("the update feed's manifest is too large")
	}
	return ParseManifest(b)
}

// NotesURL is the release notes link if it is an https (or, for local
// tests, http) URL; anything else is dropped so the admin page never links
// to a javascript: URL from the feed.
func (m *Manifest) NotesURL() string {
	if strings.HasPrefix(m.Notes, "https://") || strings.HasPrefix(m.Notes, "http://") {
		return m.Notes
	}
	return ""
}

// HubTarget is the manifest target of this Hub's binary archive.
func HubTarget(goos, goarch string) string { return "hub-" + goos + "-" + goarch }

// ImageTarget is the manifest target of the Hub's Docker image.
const ImageTarget = "hub-image"

// ArchiveName is the file name of the Hub archive for version (GoReleaser's
// name_template in .goreleaser.yaml).
func ArchiveName(version, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return "postern-hub_" + version + "_" + goos + "_" + goarch + ext
}

// BinaryName is the Hub's executable in an archive for goos.
func BinaryName(goos string) string {
	if goos == "windows" {
		return "postern-hub.exe"
	}
	return "postern-hub"
}

// BaseName is the entry's file name without its folder.
func (e FileEntry) BaseName() string { return path.Base(e.File) }

// CheckHubArchive checks that e is the Hub archive of version for
// goos/goarch: the name the signature covers must be exactly that, so a
// signed package of another version or platform can't be passed off as it.
func (e FileEntry) CheckHubArchive(version, goos, goarch string) error {
	want := ArchiveName(version, goos, goarch)
	if e.File == "" || e.BaseName() != want {
		return fmt.Errorf("the update feed lists %q for this Hub, expected %s", truncate(e.BaseName(), 80), want)
	}
	if strings.Contains(e.File, "..") || strings.HasPrefix(e.File, "/") || strings.Contains(e.File, "\\") || strings.Contains(e.File, "//") {
		return errors.New("the update feed's file path is not allowed")
	}
	if e.Size <= 0 || e.Size > MaxArchiveBytes {
		return fmt.Errorf("the update feed gives an implausible size for %s (%d bytes)", want, e.Size)
	}
	return nil
}

// MaxArchiveBytes caps a Hub archive (they are about 20 MB).
const MaxArchiveBytes = 256 << 20

// SignedMessage is what a package's signature covers.
func SignedMessage(fileName, sha512Base64 string) []byte {
	return []byte(SignaturePrefix + "\n" + fileName + "\n" + sha512Base64)
}

// Signature errors.
var (
	ErrNoSignature  = errors.New("the update has no signature")
	ErrBadSignature = errors.New("the update's signature doesn't match the Postern release key")
	ErrBadContent   = errors.New("the downloaded update doesn't match its signed checksum")
)

// VerifyEntry checks the entry's signature over its file name and sha512
// with pub. It is checked before anything is downloaded.
func VerifyEntry(pub ed25519.PublicKey, e FileEntry) error {
	if e.Sig == "" || e.SHA512 == "" {
		return ErrNoSignature
	}
	sig, err := base64.StdEncoding.DecodeString(e.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrBadSignature
	}
	sum, err := base64.StdEncoding.DecodeString(e.SHA512)
	if err != nil || len(sum) != sha512.Size {
		return ErrBadSignature
	}
	if !ed25519.Verify(pub, SignedMessage(e.BaseName(), e.SHA512), sig) {
		return ErrBadSignature
	}
	return nil
}

// Hasher computes size and sha512 of what is written to it.
type Hasher struct {
	h hash.Hash
	n int64
}

// NewHasher returns an empty Hasher.
func NewHasher() *Hasher { return &Hasher{h: sha512.New()} }

func (h *Hasher) Write(p []byte) (int, error) {
	h.n += int64(len(p))
	return h.h.Write(p)
}

// Check compares what was written with the entry's size and sha512.
func (h *Hasher) Check(e FileEntry) error {
	if h.n != e.Size {
		return fmt.Errorf("%w (size %d, expected %d)", ErrBadContent, h.n, e.Size)
	}
	if base64.StdEncoding.EncodeToString(h.h.Sum(nil)) != e.SHA512 {
		return fmt.Errorf("%w (sha512 differs)", ErrBadContent)
	}
	return nil
}

// VerifyBytes is VerifyEntry plus the size and sha512 of data: the full
// check of a package already in memory (the root helper's).
func VerifyBytes(pub ed25519.PublicKey, e FileEntry, data []byte) error {
	if err := VerifyEntry(pub, e); err != nil {
		return err
	}
	h := NewHasher()
	_, _ = h.Write(data)
	return h.Check(e)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
