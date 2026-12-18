package fsperm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMakePrivate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hub.key")
	if err := os.WriteFile(p, []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MakePrivate(p); err != nil {
		t.Fatal(err)
	}
	ok, desc, err := Check(p)
	if err != nil || !ok {
		t.Fatalf("after MakePrivate: private=%v %q %v", ok, desc, err)
	}
}
