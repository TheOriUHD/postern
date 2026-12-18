package updates

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestWindowsArchiveNames(t *testing.T) {
	if got := ArchiveName("1.2.3", "windows", "arm64"); got != "postern-hub_1.2.3_windows_arm64.zip" {
		t.Fatal(got)
	}
	if got := ArchiveName("1.2.3", "linux", "amd64"); got != "postern-hub_1.2.3_linux_amd64.tar.gz" {
		t.Fatal(got)
	}
	if BinaryName("windows") != "postern-hub.exe" || BinaryName("linux") != "postern-hub" {
		t.Fatal("binary names")
	}
}

func TestExtractBinaryZip(t *testing.T) {
	z := zipOf(t, map[string]string{"README.md": "r", "postern-hub.exe": "MZ new", "deploy/x": "y"})
	b, err := ExtractBinary(z, "postern-hub.exe")
	if err != nil || string(b) != "MZ new" {
		t.Fatalf("got %q, %v", b, err)
	}
	if _, err := ExtractBinary(z, "missing.exe"); err == nil {
		t.Fatal("found a missing file")
	}
	nested := zipOf(t, map[string]string{"sub/postern-hub.exe": "MZ"})
	if _, err := ExtractBinary(nested, "postern-hub.exe"); err == nil {
		t.Fatal("took a binary from a subfolder")
	}
}

func TestDetectMethodWindows(t *testing.T) {
	host := func(env map[string]string, service bool, exe string) Host {
		return Host{Getenv: func(k string) string { return env[k] }, Exists: func(string) bool { return false }, Exe: exe, GOOS: "windows", Service: service}
	}
	exe := `C:\Program Files\Postern Hub\postern-hub.exe`
	self := map[string]string{EnvSelfUpdate: "windows"}
	if m := DetectMethod(host(self, true, exe)); m != MethodWindows {
		t.Fatalf("installer service: %s", m)
	}
	if m := DetectMethod(host(self, false, exe)); m != MethodManual {
		t.Fatalf("in a console: %s", m)
	}
	if m := DetectMethod(host(nil, true, exe)); m != MethodManual {
		t.Fatalf("service without the setting: %s", m)
	}
	if m := DetectMethod(host(self, true, `postern-hub.exe`)); m != MethodManual {
		t.Fatalf("relative path: %s", m)
	}
	h := host(nil, false, exe)
	if got := HowToFor(h, MethodManual); !strings.Contains(got, WindowsInstallCommand) {
		t.Fatalf("manual Windows how-to: %q", got)
	}
	if got := HowTo(MethodWindows); !strings.Contains(got, WindowsUpdateCommand) {
		t.Fatalf("windows how-to: %q", got)
	}
	for p, want := range map[string]bool{`C:\x`: true, `d:/x`: true, `\\server\share\x`: true, `x\y`: false, `/usr/bin/x`: false, `C:x`: false} {
		if windowsAbs(p) != want {
			t.Errorf("windowsAbs(%q) != %v", p, want)
		}
	}
}

func TestWindowsInstallerRequest(t *testing.T) {
	dir := t.TempDir()
	si := NewSystemdInstaller(dir, "http://feed.invalid", "9.9.8", nil)
	si.GOOS, si.GOARCH = "windows", "amd64"
	e := FileEntry{File: "9.9.9/postern-hub_9.9.9_windows_amd64.zip", Size: 10, SHA512: "x", Sig: "y"}
	m := &Manifest{Version: "9.9.9", Files: map[string]FileEntry{
		"hub-windows-amd64": e,
		"hub-linux-amd64":   {File: "9.9.9/postern-hub_9.9.9_linux_amd64.tar.gz", Size: 10},
	}}
	got, err := si.entry(m)
	if err != nil || got.File != e.File {
		t.Fatalf("entry = %+v, %v", got, err)
	}
	os.MkdirAll(si.Dir, 0o700)
	called := 0
	si.Trigger = func() error { called++; return nil }
	if err := si.Install(context.Background(), m, "stable"); err != nil || called != 1 {
		t.Fatalf("Install = %v, trigger called %d times", err, called)
	}
	if _, err := os.Stat(filepath.Join(si.Dir, RequestFile)); err != nil {
		t.Fatal("no request.json")
	}
	si.Trigger = func() error { return errors.New("access denied") }
	err = si.Install(context.Background(), m, "stable")
	if err == nil || !strings.Contains(err.Error(), WindowsUpdateCommand) {
		t.Fatalf("a failed trigger: %v", err)
	}
	if _, err := os.Stat(filepath.Join(si.Dir, RequestFile)); err == nil {
		t.Fatal("request.json left behind after a failed trigger")
	}
	delete(m.Files, "hub-windows-amd64")
	if _, err := si.entry(m); err == nil || !strings.Contains(err.Error(), "windows/amd64") {
		t.Fatalf("no Windows Hub in the release: %v", err)
	}
}

func TestHelperRefusesWrongArchiveForWindows(t *testing.T) {
	// A Linux archive (validly signed) is not a Windows update.
	req := &Request{ID: "r", Version: "9.9.9", Entry: vectorEntry(), At: time.Now()}
	if err := CheckRequest(req, "9.9.8", "windows", "amd64"); err == nil {
		t.Fatal("took a Linux archive as a Windows update")
	}
	if err := CheckRequest(req, "9.9.8", "linux", "amd64"); err != nil {
		t.Fatalf("the Linux archive itself: %v", err)
	}
}

func TestWindowsServiceControlArgs(t *testing.T) {
	if err := windowsServiceControl(context.Background(), "reset-failed", "PosternHub"); err != nil {
		t.Fatal(err)
	}
	if err := windowsServiceControl(context.Background(), "enable", "PosternHub"); err == nil {
		t.Fatal("took an unknown command")
	}
}

func TestReleaseBuildsKeepTheReleaseKey(t *testing.T) {
	b, err := os.ReadFile("../../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("testPublicKey")) {
		t.Fatal(".goreleaser.yaml sets the test-only update key")
	}
	if testPublicKey != "" {
		t.Fatal("this build has a test update key")
	}
}

func TestCheckPEMachine(t *testing.T) {
	pe := func(machine uint16) []byte {
		b := make([]byte, 0x100)
		b[0], b[1] = 'M', 'Z'
		b[0x3c] = 0x80
		copy(b[0x80:], "PE\x00\x00")
		b[0x84], b[0x85] = byte(machine), byte(machine>>8)
		return b
	}
	if err := CheckPEMachine(pe(0x8664), "amd64"); err != nil {
		t.Fatal(err)
	}
	if err := CheckPEMachine(pe(0xaa64), "arm64"); err != nil {
		t.Fatal(err)
	}
	if err := CheckPEMachine(pe(0xaa64), "amd64"); err == nil {
		t.Fatal("took an ARM64 program on amd64")
	}
	if err := CheckPEMachine([]byte("#!/bin/sh\n"), "amd64"); err == nil {
		t.Fatal("took a script")
	}
	b := pe(0x8664)
	b[0x3c] = 0xff
	if err := CheckPEMachine(b, "amd64"); err == nil {
		t.Fatal("took a bad header offset")
	}
}
