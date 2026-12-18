package updates

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// A real release signature, made once with the release key
// (~/.postern-release/update-signing.key, never in the repository) over
// testdata/postern-hub_9.9.9_linux_amd64.tar.gz.
const (
	vectorFile   = "postern-hub_9.9.9_linux_amd64.tar.gz"
	vectorSize   = 175
	vectorSHA512 = "HGWYGL2rwfQDqaRjsYN5BJ2qqxNL0v4LPr4bJdc14h8aDep3xYtLLL9EXmAIqvt14N7jLtfu8PCYeDxZ0MZzIA=="
	vectorSig    = "toq8gUtW3fa7aFx6VqeJFd6LGo1m/MWk/96zCFXQWF0BlYHQC6v8r8VrcH/wQ5jK930rdvC7kvjuvIgd6VC7DQ=="
)

func vectorEntry() FileEntry {
	return FileEntry{File: "9.9.9/" + vectorFile, Size: vectorSize, SHA512: vectorSHA512, Sig: vectorSig}
}

func vectorData(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + vectorFile)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// ─── semver and channels ───

func TestParseVersion(t *testing.T) {
	good := map[string]string{
		"0.9.0": "0.9.0", "v1.2.3": "1.2.3", "1.2.3-beta.1": "1.2.3-beta.1", "1.2.3+abc": "1.2.3",
		"10.20.30-rc.1+build.5": "10.20.30-rc.1", "0.0.0-docker": "0.0.0-docker",
	}
	for in, want := range good {
		v, ok := ParseVersion(in)
		if !ok || v.String() != want {
			t.Errorf("ParseVersion(%q) = %v %v, want %s", in, v, ok, want)
		}
	}
	for _, bad := range []string{"", "dev", "1.2", "1.2.3.4", "01.2.3", "1.2.3-", "1.2.3-be..ta", "1.2.x", "1.2.3-a_b", "-1.2.3"} {
		if _, ok := ParseVersion(bad); ok {
			t.Errorf("ParseVersion(%q) accepted", bad)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	// Ascending, semver.org §11.
	order := []string{"0.8.0", "0.9.0-alpha", "0.9.0-alpha.1", "0.9.0-alpha.beta", "0.9.0-beta", "0.9.0-beta.2", "0.9.0-beta.11", "0.9.0-rc.1", "0.9.0", "0.9.1", "0.10.0", "1.0.0"}
	for i := range order {
		for j := range order {
			a, _ := ParseVersion(order[i])
			b, _ := ParseVersion(order[j])
			want := sign(i - j)
			if got := a.Compare(b); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", order[i], order[j], got, want)
			}
		}
	}
}

func TestOfferedChannelRules(t *testing.T) {
	cases := []struct {
		channel, current, latest string
		want                     bool
	}{
		{ChannelStable, "0.8.0", "0.9.0", true},
		{ChannelStable, "0.9.0", "0.9.0", false},
		{ChannelStable, "0.9.1", "0.9.0", false},        // never a downgrade
		{ChannelStable, "0.9.0", "0.9.1-beta.1", false}, // prereleases only on beta
		{ChannelBeta, "0.9.0", "0.9.1-beta.1", true},
		{ChannelBeta, "0.9.1-beta.1", "0.9.1-beta.2", true},
		{ChannelBeta, "0.9.1-beta.2", "0.9.1", true},
		{ChannelStable, "0.9.1-beta.2", "0.9.1", true},  // off beta, onto the release
		{ChannelStable, "0.9.1-beta.2", "0.9.0", false}, // switching back never downgrades
		{ChannelStable, "dev", "0.9.0", false},          // built from source
		{ChannelStable, "0.8.0", "garbage", false},
	}
	for _, c := range cases {
		if got := Offered(c.channel, c.current, c.latest); got != c.want {
			t.Errorf("Offered(%s, %s, %s) = %v, want %v", c.channel, c.current, c.latest, got, c.want)
		}
	}
}

// ─── manifest ───

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest([]byte(`{
		"schema": 1, "version": "0.9.0", "date": "2026-12-08T10:00:00Z",
		"notes": "https://posternmail.app/changelog/#0.9.0",
		"unknownField": true,
		"files": {
			"hub-linux-amd64": {"file": "0.9.0/postern-hub_0.9.0_linux_amd64.tar.gz", "size": 12, "sha512": "x", "sig": "y", "extra": 1},
			"hub-image": {"image": "ghcr.io/theoriuhd/postern-hub", "tag": "0.9.0"},
			"some-future-target": {"file": "0.9.0/x"}
		}}`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "0.9.0" || m.NotesURL() == "" || m.Files["hub-linux-amd64"].Size != 12 || m.Files[ImageTarget].Tag != "0.9.0" {
		t.Fatalf("parsed %+v", m)
	}
	if got := m.Files["hub-linux-amd64"].BaseName(); got != "postern-hub_0.9.0_linux_amd64.tar.gz" {
		t.Fatalf("BaseName = %s", got)
	}
	for name, body := range map[string]string{
		"not json":    `{`,
		"schema 2":    `{"schema": 2, "version": "1.0.0", "files": {}}`,
		"no schema":   `{"version": "1.0.0", "files": {}}`,
		"bad version": `{"schema": 1, "version": "latest", "files": {}}`,
	} {
		if _, err := ParseManifest([]byte(body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	m, _ = ParseManifest([]byte(`{"schema": 1, "version": "1.0.0", "notes": "javascript:alert(1)"}`))
	if m.NotesURL() != "" || m.Files == nil {
		t.Errorf("notes %q, files %v", m.NotesURL(), m.Files)
	}
	if _, err := ReadManifest(strings.NewReader(`{"schema":1,"version":"1.0.0","notes":"` + strings.Repeat("a", maxManifestBytes) + `"}`)); err == nil {
		t.Error("an oversized manifest was read")
	}
}

func TestCheckHubArchive(t *testing.T) {
	e := vectorEntry()
	if err := e.CheckHubArchive("9.9.9", "linux", "amd64"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		e                   FileEntry
		version, goos, arch string
	}{
		"other version": {e, "9.9.8", "linux", "amd64"},
		"other arch":    {e, "9.9.9", "linux", "arm64"},
		"traversal":     {FileEntry{File: "../9.9.9/" + vectorFile, Size: 1}, "9.9.9", "linux", "amd64"},
		"absolute":      {FileEntry{File: "/" + vectorFile, Size: 1}, "9.9.9", "linux", "amd64"},
		"no size":       {FileEntry{File: vectorFile}, "9.9.9", "linux", "amd64"},
		"huge":          {FileEntry{File: vectorFile, Size: MaxArchiveBytes + 1}, "9.9.9", "linux", "amd64"},
		"no file":       {FileEntry{}, "9.9.9", "linux", "amd64"},
	} {
		if err := c.e.CheckHubArchive(c.version, c.goos, c.arch); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// ─── signatures ───

func TestSignatureGood(t *testing.T) {
	if err := VerifyEntry(PublicKey(), vectorEntry()); err != nil {
		t.Fatalf("real signature rejected: %v", err)
	}
	if err := VerifyBytes(PublicKey(), vectorEntry(), vectorData(t)); err != nil {
		t.Fatalf("real package rejected: %v", err)
	}
	if got := string(SignedMessage("a.tar.gz", "SUM")); got != "postern-update:v1\na.tar.gz\nSUM" {
		t.Fatalf("message %q", got)
	}
}

func TestSignatureWrongKey(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	e := vectorEntry()
	// Signed properly, but with another key: the built-in key refuses it.
	e.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, SignedMessage(e.BaseName(), e.SHA512)))
	if err := VerifyEntry(pub, e); err != nil {
		t.Fatalf("control: the other key's own check failed: %v", err)
	}
	if err := VerifyEntry(PublicKey(), e); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("a package signed with another key: %v", err)
	}
	// And the real signature doesn't verify with another key.
	if err := VerifyEntry(pub, vectorEntry()); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("the real signature verified with a random key: %v", err)
	}
}

func TestSignatureTampered(t *testing.T) {
	data := vectorData(t)
	// The package's bytes changed: size or sha512 differ from the signed ones.
	bad := append([]byte(nil), data...)
	bad[len(bad)-5] ^= 0xff
	if err := VerifyBytes(PublicKey(), vectorEntry(), bad); !errors.Is(err, ErrBadContent) {
		t.Errorf("tampered bytes: %v", err)
	}
	if err := VerifyBytes(PublicKey(), vectorEntry(), append(data, 0)); !errors.Is(err, ErrBadContent) {
		t.Errorf("extra byte: %v", err)
	}
	// The manifest's sha512 changed to match other bytes: the signature no longer covers it.
	e := vectorEntry()
	h := NewHasher()
	_, _ = h.Write(bad)
	e.SHA512 = base64.StdEncoding.EncodeToString(h.h.Sum(nil))
	if err := VerifyBytes(PublicKey(), e, bad); !errors.Is(err, ErrBadSignature) {
		t.Errorf("rewritten sha512: %v", err)
	}
	// Another file name (a different version or platform) with the same signature.
	e = vectorEntry()
	e.File = "9.9.9/postern-hub_9.9.9_linux_arm64.tar.gz"
	if err := VerifyEntry(PublicKey(), e); !errors.Is(err, ErrBadSignature) {
		t.Errorf("renamed file: %v", err)
	}
	// A flipped bit in the signature.
	e = vectorEntry()
	sig, _ := base64.StdEncoding.DecodeString(e.Sig)
	sig[0] ^= 1
	e.Sig = base64.StdEncoding.EncodeToString(sig)
	if err := VerifyEntry(PublicKey(), e); !errors.Is(err, ErrBadSignature) {
		t.Errorf("flipped signature: %v", err)
	}
}

func TestSignatureMissing(t *testing.T) {
	e := vectorEntry()
	e.Sig = ""
	if err := VerifyEntry(PublicKey(), e); !errors.Is(err, ErrNoSignature) {
		t.Errorf("no sig: %v", err)
	}
	e = vectorEntry()
	e.SHA512 = ""
	if err := VerifyEntry(PublicKey(), e); !errors.Is(err, ErrNoSignature) {
		t.Errorf("no sha512: %v", err)
	}
	e = vectorEntry()
	e.Sig = "not base64!"
	if err := VerifyEntry(PublicKey(), e); !errors.Is(err, ErrBadSignature) {
		t.Errorf("garbage sig: %v", err)
	}
}

func TestPublicKeyMatchesRepoFile(t *testing.T) {
	b, err := os.ReadFile("../../../deploy/updates/update-signing.pub")
	if err != nil {
		t.Skip("deploy/updates/update-signing.pub not found:", err)
	}
	if !strings.Contains(string(b), PublicKeyBase64) {
		t.Fatalf("deploy/updates/update-signing.pub doesn't contain the built-in key")
	}
}

// ─── backoff ───

func TestBackoff(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	f := RecordFailure(nil, "0.9.0", "boom", now)
	if f.Count != 1 || f.RetryAt != now.Add(5*time.Minute) {
		t.Fatalf("first: %+v", f)
	}
	if f.MayTry("0.9.0", now.Add(4*time.Minute)) || !f.MayTry("0.9.0", now.Add(5*time.Minute)) {
		t.Fatal("first pause is 5 minutes")
	}
	if !f.MayTry("0.9.1", now) {
		t.Fatal("a newer version is tried at once")
	}
	f = RecordFailure(f, "0.9.0", "boom", now)
	if f.Count != 2 || f.RetryAt != now.Add(15*time.Minute) {
		t.Fatalf("second: %+v", f)
	}
	for i := 3; i <= 6; i++ {
		f = RecordFailure(f, "0.9.0", "boom", now)
		if f.Count != i || f.RetryAt != now.Add(time.Hour) {
			t.Fatalf("failure %d: %+v", i, f)
		}
	}
	f = RecordFailure(f, "0.9.1", "other", now)
	if f.Count != 1 || f.Version != "0.9.1" {
		t.Fatalf("a new version starts afresh: %+v", f)
	}
	var none *Failure
	if !none.MayTry("0.9.0", now) {
		t.Fatal("nothing failed yet")
	}
}

// ─── rollback decision ───

func TestOutcome(t *testing.T) {
	if Outcome("0.9.0", "0.9.0") != OutcomeUpdated || Outcome("0.9.0", "0.8.0") != OutcomeRolledBack {
		t.Fatal("outcome")
	}
}

func TestHealthy(t *testing.T) {
	since := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		r    *Running
		want bool
	}{
		{nil, false},
		{&Running{Version: "0.9.0", At: since.Add(3 * time.Second)}, true},
		{&Running{Version: "0.8.0", At: since.Add(3 * time.Second)}, false},        // the old version came back
		{&Running{Version: "0.9.0", At: since.Add(-time.Minute)}, false},           // a file from before the swap
		{&Running{Version: "0.9.0", At: since.Add(-500 * time.Millisecond)}, true}, // clock slack
	}
	for i, c := range cases {
		if got := Healthy(c.r, "0.9.0", since); got != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}

func TestHowToFor(t *testing.T) {
	host := func(exe string, files ...string) Host {
		return Host{Getenv: func(string) string { return "" }, Exe: exe, GOOS: "linux",
			Exists: func(p string) bool {
				for _, f := range files {
					if f == p {
						return true
					}
				}
				return false
			}}
	}
	legacy := host("/usr/bin/mailclient-hub")
	if m := DetectMethod(legacy); m != MethodManual || HowToFor(legacy, m) != installerHowTo {
		t.Fatalf("legacy install: %s %q", m, HowToFor(legacy, m))
	}
	// Installed by an installer that didn't turn self-updates on yet.
	old := host("/usr/local/bin/postern-hub", "/etc/postern/install.conf")
	if m := DetectMethod(old); HowToFor(old, m) != installerHowTo {
		t.Fatalf("installer install without self-update: %q", HowToFor(old, m))
	}
	src := host("/home/me/postern/hub/bin/postern-hub")
	if m := DetectMethod(src); HowToFor(src, m) != HowTo(MethodManual) {
		t.Fatalf("built from source: %q", HowToFor(src, m))
	}
}
