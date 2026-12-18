//go:build windows

package winsvc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

const isWindows = true

// IsService reports whether the Service Control Manager started this process.
func IsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

type handler struct {
	fn  func(context.Context) error
	err error
}

func (h *handler) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.fn(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-done:
			h.err = err
			status <- svc.Status{State: svc.StopPending}
			if err != nil && !errors.Is(err, context.Canceled) {
				// A non-zero exit code makes Windows apply the recovery actions.
				return true, 1
			}
			return false, 0
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: 30000}
				cancel()
			}
		}
	}
}

// Run runs fn as the service name until it returns or the service is stopped.
func Run(name string, fn func(context.Context) error) error {
	h := &handler{fn: fn}
	if err := svc.Run(name, h); err != nil {
		return err
	}
	if errors.Is(h.err, context.Canceled) {
		return nil
	}
	return h.err
}

func open(name string, access uint32) (windows.Handle, windows.Handle, error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return 0, 0, fmt.Errorf("the service manager can't be reached: %w", err)
	}
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		windows.CloseServiceHandle(m)
		return 0, 0, err
	}
	s, err := windows.OpenService(m, n, access)
	if err != nil {
		windows.CloseServiceHandle(m)
		return 0, 0, fmt.Errorf("the service %s can't be opened: %w", name, err)
	}
	return m, s, nil
}

// Start starts the service name, asking only for the right to start it.
func Start(name string) error {
	m, s, err := open(name, windows.SERVICE_START)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(m)
	defer windows.CloseServiceHandle(s)
	if err := windows.StartService(s, 0, nil); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("the service %s can't be started: %w", name, err)
	}
	return nil
}

func state(s windows.Handle) (uint32, error) {
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(s, &st); err != nil {
		return 0, err
	}
	return st.CurrentState, nil
}

func waitState(ctx context.Context, s windows.Handle, want uint32, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		cur, err := state(s)
		if err != nil {
			return err
		}
		if cur == want {
			return nil
		}
		if want == windows.SERVICE_RUNNING && cur == windows.SERVICE_STOPPED {
			return errors.New("it stopped right after starting")
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("it didn't get there within %s", timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// StopWait stops the service name and waits until it has stopped.
func StopWait(ctx context.Context, name string, timeout time.Duration) error {
	m, s, err := open(name, windows.SERVICE_STOP|windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(m)
	defer windows.CloseServiceHandle(s)
	if cur, err := state(s); err == nil && cur == windows.SERVICE_STOPPED {
		return nil
	}
	var st windows.SERVICE_STATUS
	if err := windows.ControlService(s, windows.SERVICE_CONTROL_STOP, &st); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return fmt.Errorf("the service %s can't be stopped: %w", name, err)
	}
	if err := waitState(ctx, s, windows.SERVICE_STOPPED, timeout); err != nil {
		return fmt.Errorf("the service %s didn't stop: %w", name, err)
	}
	return nil
}

// StartWait starts the service name and waits until it runs.
func StartWait(ctx context.Context, name string, timeout time.Duration) error {
	m, s, err := open(name, windows.SERVICE_START|windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(m)
	defer windows.CloseServiceHandle(s)
	if err := windows.StartService(s, 0, nil); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("the service %s can't be started: %w", name, err)
	}
	if err := waitState(ctx, s, windows.SERVICE_RUNNING, timeout); err != nil {
		return fmt.Errorf("the service %s didn't start: %w", name, err)
	}
	return nil
}

// RunningAsSystem reports whether this process runs as LocalSystem.
func RunningAsSystem() bool {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	return u.User.Sid.IsWellKnown(windows.WinLocalSystemSid)
}

// trustedInstaller is NT SERVICE\TrustedInstaller.
const trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

// TrustedOwner reports whether path belongs to SYSTEM, Administrators or TrustedInstaller.
func TrustedOwner(path string) (bool, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false, err
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false, err
	}
	return owner.IsWellKnown(windows.WinLocalSystemSid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.String() == trustedInstaller, nil
}

// RedirectStderr sends this process's stderr, where Go writes a crash, to
// path (a service has no console).
func RedirectStderr(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	if err := windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd())); err != nil {
		f.Close()
		return err
	}
	os.Stderr = f
	return nil
}
