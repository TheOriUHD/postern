//go:build !windows

package fsperm

import (
	"fmt"
	"os"
)

// Check reports whether only the owner can read or open path, and
// describes what it found.
func Check(path string) (private bool, desc string, err error) {
	fi, err := os.Stat(path)
	if err != nil {
		return false, "", err
	}
	perm := fi.Mode().Perm()
	return perm&0o077 == 0, fmt.Sprintf("mode %04o", perm), nil
}

// MakePrivate makes path readable only by its owner (0600, or 0700 for a folder).
func MakePrivate(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return os.Chmod(path, 0o700)
	}
	return os.Chmod(path, 0o600)
}

// Fix is the command that makes path private.
func Fix(path string, dir bool) string {
	if dir {
		return "run: chmod 700 " + path
	}
	return "run: chmod 600 " + path
}
