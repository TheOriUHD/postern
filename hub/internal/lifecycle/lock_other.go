//go:build !(linux || darwin || windows)

package lifecycle

import "os"

// lockFile is a no-op where neither flock nor LockFileEx is wired up.
func lockFile(*os.File) error { return nil }

func unlockFile(*os.File) {}
