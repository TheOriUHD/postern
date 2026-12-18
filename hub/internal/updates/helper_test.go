package updates

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// helperFixture is a systemd install in a temp dir: the root-owned binary,
// the Hub's update folder with a downloaded archive and request.json, and
// the helper's own folder. systemctl is faked: "restart" starts whatever
// binary is in place, which writes running.json if it is healthy.
type helperFixture struct {
	t         *testing.T
	h         *Helper
	binary    string
	stateDir  string
	helperDir string
	newBin    []byte

	mu    sync.Mutex
	calls []string
	// newIsHealthy: the new binary writes running.json when started.
	newIsHealthy bool
}

const oldBinary = "#!/bin/sh\necho old 9.9.8\n"

func newHelperFixture(t *testing.T) *helperFixture {
	t.Helper()
	root := t.TempDir()
	f := &helperFixture{
		t:         t,
		binary:    filepath.Join(root, "usr/local/bin/postern-hub"),
		stateDir:  filepath.Join(root, "var/lib/postern/update"),
		helperDir: filepath.Join(root, "var/lib/postern-update"),
	}
	for _, d := range []string{filepath.Dir(f.binary), f.stateDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(f.binary, []byte(oldBinary), 0o755); err != nil {
		t.Fatal(err)
	}
	data := vectorData(t)
	if err := os.WriteFile(filepath.Join(f.stateDir, vectorFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	if f.newBin, err = ExtractBinary(data, "postern-hub"); err != nil {
		t.Fatal(err)
	}
	f.writeRequest(Request{ID: "req1", Version: "9.9.9", Entry: vectorEntry(), At: time.Now()})
	f.h = &Helper{
		StateDir:  f.stateDir,
		HelperDir: f.helperDir,
		Unit:      "postern-hub.service",
		Binary:    f.binary,
		Current:   "9.9.8",
		GOARCH:    "amd64",
		Timeout:   300 * time.Millisecond,
		Poll:      10 * time.Millisecond,
		Systemctl: f.systemctl,
	}
	return f
}

func (f *helperFixture) writeRequest(r Request) {
	f.t.Helper()
	if err := writeJSONAtomic(filepath.Join(f.stateDir, RequestFile), r, 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *helperFixture) systemctl(_ context.Context, args ...string) error {
	f.mu.Lock()
	f.calls = append(f.calls, strings.Join(args, " "))
	healthy := f.newIsHealthy
	f.mu.Unlock()
	if args[0] != "restart" {
		return nil
	}
	cur, _ := os.ReadFile(f.binary)
	switch {
	case bytes.Equal(cur, f.newBin) && healthy:
		go func() {
			time.Sleep(30 * time.Millisecond) // starting up
			_ = writeJSONAtomic(filepath.Join(f.stateDir, RunningFile), Running{Version: "9.9.9", At: time.Now()}, 0o644)
		}()
	case string(cur) == oldBinary:
		_ = writeJSONAtomic(filepath.Join(f.stateDir, RunningFile), Running{Version: "9.9.8", At: time.Now()}, 0o644)
	}
	return nil
}

func (f *helperFixture) result() *Result {
	f.t.Helper()
	r, err := ReadResult(f.helperDir)
	if err != nil {
		f.t.Fatalf("no result: %v", err)
	}
	return r
}

func (f *helperFixture) binaryIs(want []byte) {
	f.t.Helper()
	got, _ := os.ReadFile(f.binary)
	if !bytes.Equal(got, want) {
		f.t.Fatalf("binary is %q, want %q", got, want)
	}
}

func TestHelperInstallsAndKeepsHealthyVersion(t *testing.T) {
	f := newHelperFixture(t)
	f.newIsHealthy = true
	if err := f.h.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.binaryIs(f.newBin)
	r := f.result()
	if !r.OK || r.Version != "9.9.9" || r.From != "9.9.8" || r.ID != "req1" || r.Pending {
		t.Fatalf("result %+v", r)
	}
	if prev, _ := os.ReadFile(filepath.Join(f.helperDir, PrevBinary)); string(prev) != oldBinary {
		t.Fatalf("previous binary not kept: %q", prev)
	}
	if _, err := os.Stat(filepath.Join(f.stateDir, RequestFile)); !os.IsNotExist(err) {
		t.Fatal("request.json left behind (the path unit would start the helper again)")
	}
	if fi, _ := os.Stat(f.binary); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if strings.Join(f.calls, ",") != "restart postern-hub.service" {
		t.Fatalf("systemctl calls %v", f.calls)
	}
}

func TestHelperRollsBackUnhealthyVersion(t *testing.T) {
	f := newHelperFixture(t)
	f.newIsHealthy = false // starts, never reports
	err := f.h.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f.binaryIs([]byte(oldBinary))
	r := f.result()
	if r.OK || r.Pending || !strings.Contains(r.Reason, "went back to 9.9.8") {
		t.Fatalf("result %+v", r)
	}
	if got := strings.Join(f.calls, ","); got != "restart postern-hub.service,reset-failed postern-hub.service,restart postern-hub.service" {
		t.Fatalf("systemctl calls %v", got)
	}
}

func TestHelperRefuses(t *testing.T) {
	cases := map[string]func(f *helperFixture){
		"not newer":  func(f *helperFixture) { f.h.Current = "9.9.9" },
		"downgrade":  func(f *helperFixture) { f.h.Current = "10.0.0" },
		"dev build":  func(f *helperFixture) { f.h.Current = "dev" },
		"other arch": func(f *helperFixture) { f.h.GOARCH = "arm64" },
		"tampered archive": func(f *helperFixture) {
			p := filepath.Join(f.stateDir, vectorFile)
			b, _ := os.ReadFile(p)
			b[len(b)-3] ^= 0xff
			_ = os.WriteFile(p, b, 0o600)
		},
		"wrong signature": func(f *helperFixture) {
			e := vectorEntry()
			e.Sig = vectorEntry().SHA512[:86] + "=="
			f.writeRequest(Request{ID: "req1", Version: "9.9.9", Entry: e})
		},
		"unsigned": func(f *helperFixture) {
			e := vectorEntry()
			e.Sig = ""
			f.writeRequest(Request{ID: "req1", Version: "9.9.9", Entry: e})
		},
		"symlinked archive": func(f *helperFixture) {
			p := filepath.Join(f.stateDir, vectorFile)
			real := filepath.Join(f.t.TempDir(), "real.tar.gz")
			b, _ := os.ReadFile(p)
			_ = os.WriteFile(real, b, 0o600)
			_ = os.Remove(p)
			_ = os.Symlink(real, p)
		},
		"legacy binary": func(f *helperFixture) {
			legacy := filepath.Join(filepath.Dir(f.binary), "mailclient-hub")
			_ = os.WriteFile(legacy, []byte(oldBinary), 0o755)
			f.h.Binary = legacy
			f.binary = legacy
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newHelperFixture(t)
			f.newIsHealthy = true
			mutate(f)
			if err := f.h.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			f.binaryIs([]byte(oldBinary))
			if r := f.result(); r.OK || r.Reason == "" {
				t.Fatalf("result %+v", r)
			}
			if len(f.calls) != 0 {
				t.Fatalf("restarted the Hub: %v", f.calls)
			}
		})
	}
}

func TestHelperIgnoresSymlinkedRequest(t *testing.T) {
	f := newHelperFixture(t)
	req := filepath.Join(f.stateDir, RequestFile)
	elsewhere := filepath.Join(t.TempDir(), "r.json")
	b, _ := os.ReadFile(req)
	_ = os.WriteFile(elsewhere, b, 0o600)
	_ = os.Remove(req)
	_ = os.Symlink(elsewhere, req)
	if err := f.h.Run(context.Background()); err == nil {
		t.Fatal("followed a symlinked request")
	}
	f.binaryIs([]byte(oldBinary))
	if _, err := os.Lstat(req); !os.IsNotExist(err) {
		t.Fatal("the symlink stays and would trigger the helper again")
	}
	if _, err := os.Stat(elsewhere); err != nil {
		t.Fatal("the symlink's target was removed")
	}
}

func TestHelperNoRequest(t *testing.T) {
	f := newHelperFixture(t)
	_ = os.Remove(filepath.Join(f.stateDir, RequestFile))
	if err := f.h.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadResult(f.helperDir); err == nil {
		t.Fatal("wrote a result without a request")
	}
}

func TestExtractBinary(t *testing.T) {
	b, err := ExtractBinary(vectorData(t), "postern-hub")
	if err != nil || !strings.Contains(string(b), "test vector 9.9.9") {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := ExtractBinary(vectorData(t), "missing"); err == nil {
		t.Fatal("found a missing file")
	}
	if _, err := ExtractBinary([]byte("not gzip"), "postern-hub"); err == nil {
		t.Fatal("unpacked garbage")
	}
}

func TestHelperFlags(t *testing.T) {
	h, err := HelperFromFlags([]string{"--state-dir", "/a", "--helper-dir=/b", "--unit", "x.service", "--timeout=30s"}, "1.0.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	if h.StateDir != "/a" || h.HelperDir != "/b" || h.Unit != "x.service" || h.Timeout != 30*time.Second || !h.RequireRoot || h.Binary == "" {
		t.Fatalf("%+v", h)
	}
	if _, err := HelperFromFlags([]string{"--bogus", "1"}, "1.0.0", nil); err == nil {
		t.Fatal("unknown flag accepted")
	}
	// systemd's spelling, as units installed before the fix have it.
	if h, err := HelperFromFlags([]string{"--timeout", "2min"}, "1.0.0", nil); err != nil || h.Timeout != 2*time.Minute {
		t.Fatalf("2min: %v %v", h, err)
	}
}

// The helper unit we ship must start the helper: its ExecStart flags have to parse.
func TestShippedHelperUnitParses(t *testing.T) {
	b, err := os.ReadFile("../../../deploy/systemd/postern-hub-update.service")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		args, ok := strings.CutPrefix(line, "ExecStart=")
		if !ok {
			continue
		}
		f := strings.Fields(args)
		if len(f) < 2 || f[1] != "update-apply" {
			t.Fatalf("ExecStart doesn't run update-apply: %q", line)
		}
		if _, err := HelperFromFlags(f[2:], "1.0.0", nil); err != nil {
			t.Fatalf("shipped unit: %v", err)
		}
		return
	}
	t.Fatal("no ExecStart in the helper unit")
}
