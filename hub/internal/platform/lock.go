package platform

import (
	"errors"
	"fmt"
	"path/filepath"

	"postern/hub/internal/lifecycle"
)

// ErrLocked means another Hub process is using the data directory.
var ErrLocked = errors.New("the data directory is in use by a running Hub")

const lockName = "hub.lock"

// lockDataDir takes an exclusive, non-blocking lock on <data>/hub.lock
// (flock on Unix, LockFileEx on Windows). The lock is released when the
// process exits, also when it crashes.
func lockDataDir(dataDir string) (*lifecycle.Lock, error) {
	l, err := lifecycle.LockDir(dataDir, lockName)
	if errors.Is(err, lifecycle.ErrLocked) {
		return nil, fmt.Errorf("%w (%s)", ErrLocked, filepath.Join(dataDir, lockName))
	}
	return l, err
}

func unlockDataDir(l *lifecycle.Lock) { l.Unlock() }

// dataDirLocked reports whether a running Hub holds the lock.
func dataDirLocked(dataDir string) bool { return lifecycle.Locked(dataDir, lockName) }
