package lifecycle

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A child stops when the parent closes the pipe it holds as the child's
// stdin (desktop K-051 / K-037), and only then.

func TestStopWithStdin(t *testing.T) {
	ended := func(ctx context.Context, within time.Duration) bool {
		select {
		case <-ctx.Done():
			return true
		case <-time.After(within):
			return false
		}
	}
	// A pipe the parent holds: running while it is open (whatever is written
	// to it), stopped when it closes.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, cancel := StopWithStdin(context.Background(), r)
	defer cancel()
	if _, err := w.Write([]byte("ignored\n")); err != nil {
		t.Fatal(err)
	}
	if ended(ctx, 200*time.Millisecond) {
		t.Fatal("stopped while the parent still holds the pipe")
	}
	w.Close()
	if !ended(ctx, 5*time.Second) {
		t.Fatal("not stopped after the parent closed the pipe")
	}

	// Not a parent's pipe: /dev/null and a file read as end-of-file at once,
	// and there may be no stdin at all. None of them stops the engine.
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	file, err := os.Create(filepath.Join(t.TempDir(), "empty"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	closed, _ := os.Open(os.DevNull)
	closed.Close()
	for name, f := range map[string]*os.File{"/dev/null": null, "a file": file, "no stdin": nil, "a closed stdin": closed} {
		ctx, cancel := StopWithStdin(context.Background(), f)
		if ended(ctx, 150*time.Millisecond) {
			t.Errorf("%s as stdin stopped the process", name)
		}
		cancel()
	}
}
