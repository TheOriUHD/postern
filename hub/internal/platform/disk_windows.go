//go:build windows

package platform

import "golang.org/x/sys/windows"

// freeDiskBytes returns the space available to this user on the volume
// holding path (0 if unknown).
func freeDiskBytes(path string) int64 {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0
	}
	return int64(free)
}
