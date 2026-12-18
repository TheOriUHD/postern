package updates

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"postern/hub/internal/winsvc"
)

// The systemd install (deploy/systemd/README.md):
//
//   - The Hub (user postern) downloads the archive into <data>/update/,
//     checks the signature before and size + sha512 after, and writes
//     request.json there.
//   - postern-hub-update.path sees request.json and starts
//     postern-hub-update.service, which runs `postern-hub update-apply` as
//     root (helper.go): it checks everything again on its own copy, swaps the
//     binary, restarts the Hub and waits for running.json from the new
//     version, or puts the old binary back.
//   - The helper writes its result to /var/lib/postern-update/result.json,
//     which the Hub reads (it can't write there).

// File names.
const (
	RequestFile = "request.json" // in the Hub's update dir, written by the Hub
	RunningFile = "running.json" // in the Hub's update dir, written by the Hub once it serves
	ResultFile  = "result.json"  // in the helper's dir, written by the helper
	PrevBinary  = "postern-hub.prev"
	// DefaultHelperDir is the helper's own state (StateDirectory=postern-update).
	DefaultHelperDir = "/var/lib/postern-update"
	maxSmallFile     = 64 << 10
)

// Request asks the helper to install a downloaded archive.
type Request struct {
	ID      string    `json:"id"`
	Version string    `json:"version"`
	Entry   FileEntry `json:"entry"`
	At      time.Time `json:"at"`
}

// Running is the health signal: the Hub that wrote it serves requests.
type Running struct {
	Version string    `json:"version"`
	PID     int       `json:"pid"`
	At      time.Time `json:"at"`
}

// Result is the helper's answer.
type Result struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	From    string `json:"from"`
	OK      bool   `json:"ok"`
	// Pending: the swap is under way (no outcome yet).
	Pending bool      `json:"pending,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	At      time.Time `json:"at"`
}

// SystemdInstaller is the Hub's side of the systemd install.
type SystemdInstaller struct {
	Dir       string // <data>/update
	HelperDir string // /var/lib/postern-update
	Feed      string
	Version   string
	HTTP      *http.Client
	Log       *slog.Logger
	GOARCH    string
	// GOOS is the target's system: linux, or windows for deploy/install.ps1.
	GOOS string
	// Trigger hands request.json to the helper (Windows: starts the
	// PosternHubUpdate service). Nil: a path unit watches the folder.
	Trigger func() error
	// PickupTimeout: how long request.json may wait for the helper;
	// InstallTimeout: how long this process may keep running after it.
	PickupTimeout, InstallTimeout time.Duration

	requestID string
}

// NewSystemdInstaller returns the installer for a Hub whose data dir is dataDir.
func NewSystemdInstaller(dataDir, feed, current string, log *slog.Logger) *SystemdInstaller {
	helper := os.Getenv(EnvHelperDir)
	if helper == "" {
		helper = DefaultHelperDir
	}
	return &SystemdInstaller{
		Dir:            filepath.Join(dataDir, "update"),
		HelperDir:      helper,
		Feed:           strings.TrimRight(feed, "/"),
		Version:        current,
		HTTP:           &http.Client{Timeout: 15 * time.Minute},
		Log:            log,
		GOARCH:         runtime.GOARCH,
		GOOS:           "linux",
		PickupTimeout:  time.Minute,
		InstallTimeout: 5 * time.Minute,
	}
}

// NewWindowsInstaller is the installer of the Windows service install
// (docs/dev/WINDOWS-HUB-PLAN.md): the same files, handed to the
// PosternHubUpdate service.
func NewWindowsInstaller(dataDir, feed, current string, log *slog.Logger) *SystemdInstaller {
	si := NewSystemdInstaller(dataDir, feed, current, log)
	si.GOOS = "windows"
	if os.Getenv(EnvHelperDir) == "" {
		si.HelperDir = WindowsHelperDir()
	}
	si.Trigger = func() error { return winsvc.Start(winsvc.UpdateService) }
	return si
}

// WindowsHelperDir is %ProgramData%\Postern\Hub\update-helper.
func WindowsHelperDir() string { return filepath.Join(winsvc.BaseDir(), "update-helper") }

func (si *SystemdInstaller) goos() string {
	if si.GOOS == "" {
		return "linux"
	}
	return si.GOOS
}

func (si *SystemdInstaller) entry(m *Manifest) (FileEntry, error) {
	target := HubTarget(si.goos(), si.GOARCH)
	e, ok := m.Files[target]
	if !ok {
		return FileEntry{}, fmt.Errorf("version %s has no Hub for %s/%s", m.Version, si.goos(), si.GOARCH)
	}
	if err := e.CheckHubArchive(m.Version, si.goos(), si.GOARCH); err != nil {
		return FileEntry{}, err
	}
	return e, nil
}

// Prepare checks the signature, then downloads and checks the archive
// (kept if it is already there and matches).
func (si *SystemdInstaller) Prepare(ctx context.Context, m *Manifest, channel string) error {
	e, err := si.entry(m)
	if err != nil {
		return err
	}
	if err := VerifyEntry(PublicKey(), e); err != nil {
		return err
	}
	if err := os.MkdirAll(si.Dir, 0o700); err != nil {
		return fmt.Errorf("the update folder can't be created: %w", err)
	}
	dst := filepath.Join(si.Dir, e.BaseName())
	if checkFile(dst, e) == nil {
		return nil
	}
	si.removeArchives("")
	url := si.Feed + "/" + channel + "/" + e.File
	if err := download(ctx, si.HTTP, url, dst, e); err != nil {
		return err
	}
	return nil
}

// removeArchives deletes downloaded archives except keep.
func (si *SystemdInstaller) removeArchives(keep string) {
	ents, _ := os.ReadDir(si.Dir)
	for _, d := range ents {
		n := d.Name()
		if n != keep && strings.HasPrefix(n, "postern-hub_") {
			_ = os.Remove(filepath.Join(si.Dir, n))
		}
	}
}

func checkFile(path string, e FileEntry) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := NewHasher()
	if _, err := io.Copy(h, io.LimitReader(f, e.Size+1)); err != nil {
		return err
	}
	return h.Check(e)
}

// download fetches url into dst, checking size and sha512 on the way.
func download(ctx context.Context, c *http.Client, url, dst string, e FileEntry) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("the update can't be downloaded: %w", unwrapURL(err))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the update feed answered %s for %s", res.Status, e.BaseName())
	}
	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	h := NewHasher()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(res.Body, e.Size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = h.Check(e)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// Install writes request.json; the helper takes it from there.
func (si *SystemdInstaller) Install(ctx context.Context, m *Manifest, _ string) error {
	e, err := si.entry(m)
	if err != nil {
		return err
	}
	si.removeArchives(e.BaseName())
	si.requestID = randomID()
	r := Request{ID: si.requestID, Version: m.Version, Entry: e, At: time.Now().UTC()}
	req := filepath.Join(si.Dir, RequestFile)
	if err := writeJSONAtomic(req, r, 0o600); err != nil {
		return err
	}
	if si.Trigger != nil {
		if err := si.Trigger(); err != nil {
			_ = os.Remove(req)
			return fmt.Errorf("the update helper can't be started (%v). Run the Windows installer again to repair it: %s", err, WindowsUpdateCommand)
		}
	}
	return nil
}

// Wait returns an error once the helper reported a failure, didn't pick the
// request up, or this process is still running long after.
func (si *SystemdInstaller) Wait(ctx context.Context, version string) error {
	start := time.Now()
	req := filepath.Join(si.Dir, RequestFile)
	for {
		if r, err := ReadResult(si.HelperDir); err == nil && r.ID == si.requestID && !r.OK && !r.Pending {
			return errors.New(r.Reason)
		}
		if _, err := os.Stat(req); err == nil && time.Since(start) > si.PickupTimeout {
			_ = os.Remove(req)
			if si.goos() == "windows" {
				return errors.New("the update helper didn't pick up the update. Is the PosternHubUpdate service there? Run the Windows installer again to repair it: " + WindowsUpdateCommand)
			}
			return errors.New("the update helper didn't pick up the update. Is postern-hub-update.path enabled? (systemctl enable --now postern-hub-update.path)")
		}
		if time.Since(start) > si.InstallTimeout {
			return errors.New("the update helper didn't finish the update in time")
		}
		if !sleep(ctx, time.Second) {
			return ctx.Err()
		}
	}
}

// FailureReason reads the helper's result for version.
func (si *SystemdInstaller) FailureReason(_ context.Context, version string) string {
	// The helper writes its result before it restarts the old Hub; allow a
	// moment anyway in case this start was a plain restart.
	for i := 0; i < 5; i++ {
		if r, err := ReadResult(si.HelperDir); err == nil && r.Version == version && !r.OK && !r.Pending {
			return r.Reason
		}
		time.Sleep(200 * time.Millisecond)
	}
	return ""
}

// Started writes running.json, the helper's health signal, and clears what
// a finished update left behind.
func (si *SystemdInstaller) Started(context.Context) {
	if err := os.MkdirAll(si.Dir, 0o700); err != nil {
		si.Log.Warn("update: folder", "err", err)
		return
	}
	_ = os.Remove(filepath.Join(si.Dir, RequestFile))
	si.removeArchives("")
	r := Running{Version: si.Version, PID: os.Getpid(), At: time.Now().UTC()}
	if err := writeJSONAtomic(filepath.Join(si.Dir, RunningFile), r, 0o644); err != nil {
		si.Log.Warn("update: write running.json", "err", err)
	}
}

// ReadResult reads the helper's last result.
func ReadResult(helperDir string) (*Result, error) {
	b, err := readSmall(filepath.Join(helperDir, ResultFile))
	if err != nil {
		return nil, err
	}
	var r Result
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func writeJSONAtomic(path string, v any, mode os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp-" + randomID()[:8]
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|noFollow, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, mode) // umask
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// readSmall reads a small file without following a symlink.
func readSmall(path string) ([]byte, error) {
	if err := refuseLink(path); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSmallFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSmallFile {
		return nil, fmt.Errorf("%s is too large", path)
	}
	return b, nil
}

func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
