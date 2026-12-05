//go:build linux || darwin

package lifecycle

import (
	"errors"
	"os"
	"syscall"
)

// lockFile takes an exclusive, non-blocking flock (per open file, released
// on close and on exit).
func lockFile(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return ErrLocked
	}
	return err
}

func unlockFile(f *os.File) { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
