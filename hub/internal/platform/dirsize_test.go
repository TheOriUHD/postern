package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirSizeFollowsALinkedFolder(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "private")
	if err := os.MkdirAll(filepath.Join(real, "blobs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "blobs", "a"), make([]byte, 1234), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "data")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if got := dirSize(link); got != 1234 {
		t.Fatalf("dirSize through a link = %d, want 1234", got)
	}
}
