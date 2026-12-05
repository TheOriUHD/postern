//go:build !(linux || darwin)

package platform

// freeDiskBytes is not implemented on this platform.
func freeDiskBytes(string) int64 { return 0 }
