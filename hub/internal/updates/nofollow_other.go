//go:build !unix

package updates

import "os"

const noFollow = 0

func rootOwned(os.FileInfo) bool { return false }
