package lifecycle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// ErrLocked means another process holds the lock on the data directory.
var ErrLocked = errors.New("the data directory is in use by another process")

// Lock is an exclusive lock on a data directory, held through an open lock
// file. The operating system releases it when the file is closed, so also
// when the process exits or crashes: a lock file left behind by a dead
// process never blocks the next start.
type Lock struct{ f *os.File }

// LockDir takes an exclusive, non-blocking lock on <dir>/<name>, creating the
// directory and the file when needed. It fails with ErrLocked when another
// process (or another LockDir in this one) holds it.
func LockDir(dir, name string) (*Lock, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, name)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	if err := lockFile(f); err != nil {
		f.Close()
		if errors.Is(err, ErrLocked) {
			return nil, fmt.Errorf("%w (%s)", ErrLocked, p)
		}
		return nil, fmt.Errorf("lock data directory: %w", err)
	}
	// For people looking at the folder; the lock itself is what counts.
	_ = f.Truncate(0)
	_, _ = f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	return &Lock{f: f}, nil
}

// Unlock releases the lock. It is safe on a nil Lock and more than once.
func (l *Lock) Unlock() {
	if l == nil || l.f == nil {
		return
	}
	unlockFile(l.f)
	_ = l.f.Close()
	l.f = nil
}

// Locked reports whether a process holds the lock on <dir>/<name>.
func Locked(dir, name string) bool {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := lockFile(f); err != nil {
		return true
	}
	unlockFile(f)
	return false
}
