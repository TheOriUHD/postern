//go:build unix

package updates

import (
	"os"
	"syscall"
)

// noFollow makes an open fail on a symlink (the helper, running as root,
// reads files in a folder the Hub's user controls).
const noFollow = syscall.O_NOFOLLOW

// rootOwned reports whether fi belongs to root.
func rootOwned(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0
}
