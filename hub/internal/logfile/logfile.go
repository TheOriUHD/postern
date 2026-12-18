// Package logfile is where the Hub's log goes: stderr, or a file that is
// rotated by size (POSTERN_LOG_FILE; the Windows service's default).
package logfile

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// Output is what the Hub's logger writes to.
var Output io.Writer = os.Stderr

// Writer appends to a file and rotates it at Max bytes, keeping Keep old
// files (name.1 is the newest).
type Writer struct {
	Path string
	Max  int64
	Keep int

	mu   sync.Mutex
	f    *os.File
	size int64
}

// Open opens (or creates) path for appending.
func Open(path string, max int64, keep int) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	w := &Writer{Path: path, Max: max, Keep: keep}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Writer) open() error {
	f, err := os.OpenFile(w.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	w.f, w.size = f, fi.Size()
	return nil
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.Max > 0 && w.size > 0 && w.size+int64(len(p)) > w.Max {
		w.rotate()
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

// rotate moves path to path.1 (and so on) and starts a new file. On an
// error it keeps writing to the file it has.
func (w *Writer) rotate() {
	if err := w.f.Close(); err != nil {
		return
	}
	for i := w.Keep; i >= 1; i-- {
		src := w.Path
		if i > 1 {
			src = fmt.Sprintf("%s.%d", w.Path, i-1)
		}
		_ = os.Remove(fmt.Sprintf("%s.%d", w.Path, i))
		_ = os.Rename(src, fmt.Sprintf("%s.%d", w.Path, i))
	}
	if err := w.open(); err != nil {
		// Last resort: the old name again, appending.
		w.f, _ = os.OpenFile(w.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
		w.size = 0
	}
}

// Close closes the file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}
