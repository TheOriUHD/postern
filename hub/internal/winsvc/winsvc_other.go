//go:build !windows

package winsvc

import (
	"context"
	"time"
)

const isWindows = false

// IsService reports whether the Service Control Manager started this process.
func IsService() bool { return false }

// Run runs fn as the service name until it returns or the service is stopped.
func Run(string, func(context.Context) error) error { return ErrUnsupported }

// Start starts the service name, asking only for the right to start it.
func Start(string) error { return ErrUnsupported }

// StopWait stops the service name and waits until it has stopped.
func StopWait(context.Context, string, time.Duration) error { return ErrUnsupported }

// StartWait starts the service name and waits until it runs.
func StartWait(context.Context, string, time.Duration) error { return ErrUnsupported }

// RunningAsSystem reports whether this process runs as LocalSystem.
func RunningAsSystem() bool { return false }

// TrustedOwner reports whether path belongs to SYSTEM, Administrators or TrustedInstaller.
func TrustedOwner(string) (bool, error) { return false, ErrUnsupported }

// RedirectStderr sends this process's stderr to path.
func RedirectStderr(string) error { return ErrUnsupported }
