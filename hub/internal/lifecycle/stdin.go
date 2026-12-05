// Package lifecycle holds what the long-running modes (`hub serve`, `hub
// engine`) share about their process: stopping with the parent that holds
// their stdin, and one process per data directory.
package lifecycle

import (
	"context"
	"io"
	"os"
)

// StopWithStdin returns a context that also ends when stdin reaches its end,
// provided stdin is a pipe (or socket pair) from the parent process.
//
// The desktop app starts its child processes with such a pipe and keeps its
// end open for as long as they should run. When the app quits, is killed or
// crashes, the operating system closes that end, the child reads end-of-file
// and stops cleanly. On Windows this is the only stop signal there is (no
// SIGTERM), and on every system it keeps a child from outliving an app that
// died.
//
// Anything else on stdin is left alone, because it says nothing about a
// parent: a terminal, /dev/null (how services and "stdio: ignore" start it;
// it reads as end-of-file at once), a file, or no stdin at all.
func StopWithStdin(ctx context.Context, stdin *os.File) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	if !parentPipe(stdin) {
		return ctx, cancel
	}
	go func() {
		// Whatever the parent writes is ignored; only the end matters. A read
		// error other than end-of-file tells nothing about the parent.
		if _, err := io.Copy(io.Discard, stdin); err == nil {
			cancel()
		}
	}()
	return ctx, cancel
}

// parentPipe reports whether f is a pipe or a socket (Node and Electron hand
// child processes socket pairs on Unix), as opposed to a terminal, a device
// or a file.
func parentPipe(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&(os.ModeNamedPipe|os.ModeSocket) != 0
}
