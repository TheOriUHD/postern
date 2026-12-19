//go:build linux

package keykeep

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// supported: started by systemd with a notification socket (NotifyAccess=main).
func supported() bool { return os.Getenv("NOTIFY_SOCKET") != "" }

// systemdStore keeps the blob in systemd's file descriptor store.
type systemdStore struct{}

func (systemdStore) Take(name string) ([]byte, error)   { return takeStored(name) }
func (systemdStore) Put(name string, data []byte) error { return store(name, data) }
func (systemdStore) Remove(name string) error           { return removeStored(name) }

// takeStored returns the content of the file systemd handed back under name
// (LISTEN_FDS / LISTEN_FDNAMES), or nil. The descriptor is closed afterwards;
// Save stores a fresh one.
func takeStored(name string) ([]byte, error) {
	if pid, _ := strconv.Atoi(os.Getenv("LISTEN_PID")); pid != os.Getpid() {
		return nil, nil
	}
	n, _ := strconv.Atoi(os.Getenv("LISTEN_FDS"))
	names := strings.Split(os.Getenv("LISTEN_FDNAMES"), ":")
	var out []byte
	var rerr error
	for i := 0; i < n; i++ {
		fd := 3 + i
		if i < len(names) && names[i] == name && out == nil && rerr == nil {
			f := os.NewFile(uintptr(fd), name)
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				rerr = err
			} else if b, err := io.ReadAll(io.LimitReader(f, 4<<20)); err != nil {
				rerr = err
			} else {
				out = b
			}
			f.Close()
			continue
		}
		// Not ours: leave it alone (nothing else here uses socket activation today).
		unix.CloseOnExec(fd)
	}
	return out, rerr
}

// store puts data into a sealed memfd and hands it to systemd under name,
// replacing whatever was stored under that name.
func store(name string, data []byte) error {
	fd, err := unix.MemfdCreate(name, unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
	if err != nil {
		return fmt.Errorf("memfd: %w", err)
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	// Nobody (this process included) can change it any more.
	_, _ = unix.FcntlInt(uintptr(fd), unix.F_ADD_SEALS, unix.F_SEAL_SHRINK|unix.F_SEAL_GROW|unix.F_SEAL_WRITE|unix.F_SEAL_SEAL)
	if err := notify("FDSTOREREMOVE=1\nFDNAME="+name, -1); err != nil {
		return err
	}
	return notify("FDSTORE=1\nFDNAME="+name, fd)
}

func removeStored(name string) error { return notify("FDSTOREREMOVE=1\nFDNAME="+name, -1) }

// notify sends one sd_notify message, with fd attached when fd >= 0.
func notify(state string, fd int) error {
	addr := os.Getenv("NOTIFY_SOCKET")
	if addr == "" {
		return errors.New("no NOTIFY_SOCKET")
	}
	if strings.HasPrefix(addr, "@") {
		addr = "\x00" + addr[1:]
	}
	s, err := unix.Socket(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(s)
	var oob []byte
	if fd >= 0 {
		oob = unix.UnixRights(fd)
	}
	return unix.Sendmsg(s, []byte(state), oob, &unix.SockaddrUnix{Name: addr}, 0)
}
