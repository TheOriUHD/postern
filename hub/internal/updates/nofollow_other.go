//go:build !unix && !windows

package updates

import "os"

const noFollow = 0

func rootOwned(os.FileInfo) bool { return false }

func refuseLink(string) error { return nil }

func pinDir(string) (func(), error) { return func() {}, nil }
