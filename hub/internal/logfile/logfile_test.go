package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hub.log")
	w, err := Open(p, 100, 2)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("x", 39) + "\n"
	for i := 0; i < 10; i++ {
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	for _, n := range []string{p, p + ".1", p + ".2"} {
		fi, err := os.Stat(n)
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if fi.Size() > 100 {
			t.Fatalf("%s is %d bytes", n, fi.Size())
		}
	}
	if _, err := os.Stat(p + ".3"); err == nil {
		t.Fatal("kept more than 2 old files")
	}
}
