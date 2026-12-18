//go:build windows

package updates

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The Hub's account can write to its update folder. If it replaced the
// folder with a junction, the helper (LocalSystem) must not read or delete
// anything at the junction's target.
func TestHelperRefusesJunctionedStateDir(t *testing.T) {
	root := t.TempDir()
	elsewhere := filepath.Join(root, "elsewhere")
	os.MkdirAll(elsewhere, 0o755)
	victim := filepath.Join(elsewhere, RequestFile)
	if err := os.WriteFile(victim, []byte(`{"id":"x","version":"9.9.9"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(root, "update")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", state, elsewhere).CombinedOutput(); err != nil {
		t.Skipf("can't make a junction here: %v %s", err, out)
	}
	h := &Helper{StateDir: state, HelperDir: filepath.Join(root, "helper"), Binary: filepath.Join(root, "postern-hub.exe"),
		Current: "9.9.8", GOOS: "windows", GOARCH: "amd64", Timeout: time.Second, Poll: 10 * time.Millisecond,
		Systemctl: func(context.Context, ...string) error { t.Fatal("touched the service"); return nil }}
	if err := h.Run(context.Background()); err == nil {
		t.Fatal("worked through a junction")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal("deleted a file through the junction")
	}
}

func TestPinDirHoldsTheFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "update")
	os.MkdirAll(dir, 0o755)
	release, err := pinDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-moved"); err == nil {
		t.Fatal("the pinned folder could be renamed")
	}
	if err := os.WriteFile(filepath.Join(dir, "running.json"), []byte("{}"), 0o644); err != nil {
		t.Fatalf("files in the pinned folder can't be written: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "running.json")); err != nil {
		t.Fatalf("files in the pinned folder can't be removed: %v", err)
	}
	release()
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatalf("still held after release: %v", err)
	}
	if _, err := pinDir(filepath.Join(t.TempDir(), "missing")); !os.IsNotExist(err) {
		t.Fatalf("missing folder: %v", err)
	}
}
