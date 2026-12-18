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

// refuseLink: O_NOFOLLOW already refuses a symlinked file here.
func refuseLink(string) error { return nil }

// pinDir: nothing to do here (the folder belongs to the Hub's user, and
// every file in it is opened with O_NOFOLLOW).
func pinDir(string) (func(), error) { return func() {}, nil }
