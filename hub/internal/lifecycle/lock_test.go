package lifecycle

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The lock in one process (the cross-process case, including a killed
// holder, is clientmode.TestEngineProcessDataDirLock).
func TestLockDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data") // created by LockDir
	if Locked(dir, "x.lock") {
		t.Fatal("locked before anyone took it")
	}
	l, err := LockDir(dir, "x.lock")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LockDir(dir, "x.lock"); !errors.Is(err, ErrLocked) {
		t.Fatalf("second lock: %v, want ErrLocked", err)
	}
	if !Locked(dir, "x.lock") {
		t.Fatal("Locked should report the held lock")
	}
	if l2, err := LockDir(dir, "other.lock"); err != nil {
		t.Fatalf("another name is another lock: %v", err)
	} else {
		l2.Unlock()
	}
	l.Unlock()
	l.Unlock() // twice is fine
	var none *Lock
	none.Unlock()
	if Locked(dir, "x.lock") {
		t.Fatal("still locked after Unlock")
	}
	// A lock file left behind (as after a crash) does not block.
	if _, err := os.Stat(filepath.Join(dir, "x.lock")); err != nil {
		t.Fatal(err)
	}
	l, err = LockDir(dir, "x.lock")
	if err != nil {
		t.Fatalf("lock over a leftover file: %v", err)
	}
	l.Unlock()
}
