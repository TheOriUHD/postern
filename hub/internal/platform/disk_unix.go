//go:build linux || darwin

package platform

import "syscall"

// freeDiskBytes returns the space available to unprivileged users on the
// file system holding path (0 if unknown).
func freeDiskBytes(path string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0
	}
	return int64(uint64(st.Bavail) * uint64(st.Bsize))
}
