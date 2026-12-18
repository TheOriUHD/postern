package updates

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"postern/hub/internal/envx"
	"postern/hub/internal/winsvc"
)

// Helper is the root side of the systemd install: `postern-hub update-apply`,
// run by postern-hub-update.service when request.json appears. On Windows it
// is the PosternHubUpdate service (LocalSystem), which the Hub starts after
// writing request.json (docs/dev/WINDOWS-HUB-PLAN.md). It trusts
// nothing the Hub's user wrote: it reads the archive into memory and checks
// signature, size and sha512 itself, takes the binary from that copy, only
// moves forward in version, and replaces only its own executable (the root-
// owned binary the unit runs).
type Helper struct {
	StateDir  string // the Hub's update folder (/var/lib/postern/update)
	HelperDir string // its own folder (/var/lib/postern-update)
	Unit      string // the Hub's unit (postern-hub.service)
	Binary    string // the binary to replace (this executable)
	Current   string // this binary's version
	GOARCH    string
	GOOS      string        // linux, or windows
	Timeout   time.Duration // for the new Hub to report healthy
	Log       *slog.Logger
	// RequireRoot checks that Binary is root-owned and not writable by others
	// (Windows: owned by SYSTEM, Administrators or TrustedInstaller, and the
	// helper runs as LocalSystem).
	RequireRoot bool
	// Systemctl runs systemctl (tests replace it). On Windows "restart" and
	// "reset-failed" go to the Service Control Manager instead.
	Systemctl func(ctx context.Context, args ...string) error
	Now       func() time.Time
	Poll      time.Duration
}

// HelperFromFlags builds the helper as the unit runs it.
func HelperFromFlags(args []string, current string, log *slog.Logger) (*Helper, error) {
	h := &Helper{
		StateDir:    "/var/lib/postern/update",
		HelperDir:   DefaultHelperDir,
		Unit:        "postern-hub.service",
		Current:     current,
		GOARCH:      runtime.GOARCH,
		GOOS:        runtime.GOOS,
		Timeout:     2 * time.Minute,
		Log:         log,
		RequireRoot: true,
	}
	if h.GOOS == "windows" {
		// The layout of deploy/install.ps1; hub.env is already loaded.
		data := envx.Get("POSTERN_DATA_DIR")
		if data == "" {
			data = filepath.Join(winsvc.BaseDir(), "data")
		}
		h.StateDir = filepath.Join(data, "update")
		h.HelperDir = WindowsHelperDir()
		h.Unit = winsvc.HubService
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		if !hasVal {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("%s needs a value", a)
			}
			i++
			val = args[i]
		}
		switch name {
		case "--state-dir":
			h.StateDir = val
		case "--helper-dir":
			h.HelperDir = val
		case "--unit":
			h.Unit = val
		case "--timeout":
			// systemd's spelling ("2min") too: the shipped unit used it.
			d, err := time.ParseDuration(strings.Replace(val, "min", "m", 1))
			if err != nil || d <= 0 {
				return nil, fmt.Errorf("--timeout: %q isn't a duration", val)
			}
			h.Timeout = d
		default:
			return nil, fmt.Errorf("unknown flag %s", name)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if h.Binary, err = filepath.EvalSymlinks(exe); err != nil {
		return nil, err
	}
	return h, nil
}

func (h *Helper) defaults() {
	if h.Systemctl == nil && h.GOOS == "windows" {
		h.Systemctl = windowsServiceControl
	}
	if h.Systemctl == nil {
		h.Systemctl = func(ctx context.Context, args ...string) error {
			out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
			if err != nil {
				return fmt.Errorf("systemctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}
	if h.Now == nil {
		h.Now = time.Now
	}
	if h.Poll <= 0 {
		h.Poll = time.Second
	}
	if h.Log == nil {
		h.Log = slog.New(slog.DiscardHandler)
	}
	if h.GOARCH == "" {
		h.GOARCH = runtime.GOARCH
	}
	if h.GOOS == "" {
		h.GOOS = "linux"
	}
}

// windowsServiceControl does on Windows what the helper asks of systemctl.
func windowsServiceControl(ctx context.Context, args ...string) error {
	if len(args) != 2 {
		return fmt.Errorf("unexpected service command %v", args)
	}
	switch args[0] {
	case "reset-failed":
		return nil
	case "restart":
		if err := winsvc.StopWait(ctx, args[1], time.Minute); err != nil {
			return err
		}
		return winsvc.StartWait(ctx, args[1], 30*time.Second)
	}
	return fmt.Errorf("unexpected service command %v", args)
}

// Run handles one request. A request it refuses is answered with a failed
// result; an error is returned only when there was nothing to answer.
func (h *Helper) Run(ctx context.Context) error {
	h.defaults()
	if h.GOOS == "windows" {
		removeSetAside(h.Binary)
	}
	// The Hub's user can write to StateDir: hold it, so it can't be swapped
	// for a link to somewhere else while the helper reads and deletes in it.
	release, err := pinDir(h.StateDir)
	if errors.Is(err, os.ErrNotExist) {
		h.Log.Info("no update request")
		return nil
	}
	if err != nil {
		return err
	}
	defer release()
	reqPath := filepath.Join(h.StateDir, RequestFile)
	b, err := readSmall(reqPath)
	// Taken, whatever it says: the path unit must not start us again for it.
	_ = os.Remove(reqPath)
	if errors.Is(err, os.ErrNotExist) {
		h.Log.Info("no update request")
		return nil
	}
	if err != nil {
		return err
	}
	var req Request
	if err := json.Unmarshal(b, &req); err != nil {
		return fmt.Errorf("update request: %w", err)
	}
	res := Result{ID: req.ID, Version: req.Version, From: h.Current}
	if err := h.apply(ctx, &req); err != nil {
		res.Reason = err.Error()
		h.Log.Error("update not installed", "version", req.Version, "reason", res.Reason)
	} else {
		res.OK = true
		h.Log.Info("updated", "from", h.Current, "to", req.Version)
	}
	res.At = h.Now().UTC()
	// After a rollback the result is already written (before the restart).
	if r, err := ReadResult(h.HelperDir); err == nil && r.ID == res.ID && !r.OK && !res.OK {
		return nil
	}
	return h.writeResult(res)
}

func (h *Helper) writeResult(r Result) error {
	if r.At.IsZero() {
		r.At = h.Now().UTC()
	}
	if err := os.MkdirAll(h.HelperDir, 0o755); err != nil {
		return err
	}
	return writeJSONAtomic(filepath.Join(h.HelperDir, ResultFile), r, 0o644)
}

// CheckRequest is everything about a request that doesn't need the archive.
func CheckRequest(req *Request, current, goos, goarch string) error {
	cur, ok := ParseVersion(current)
	if !ok {
		return fmt.Errorf("this Hub's version %q isn't a release; it isn't updated automatically", current)
	}
	want, ok := ParseVersion(req.Version)
	if !ok {
		return fmt.Errorf("%q isn't a version", truncate(req.Version, 40))
	}
	if want.Compare(cur) <= 0 {
		return fmt.Errorf("version %s isn't newer than %s", want, cur)
	}
	if err := req.Entry.CheckHubArchive(req.Version, goos, goarch); err != nil {
		return err
	}
	return VerifyEntry(PublicKey(), req.Entry)
}

func (h *Helper) apply(ctx context.Context, req *Request) error {
	if err := CheckRequest(req, h.Current, h.GOOS, h.GOARCH); err != nil {
		return err
	}
	if err := h.checkBinary(); err != nil {
		return err
	}
	// Our own copy, checked whole: the Hub's user can't swap it after the check.
	data, err := readArchive(filepath.Join(h.StateDir, req.Entry.BaseName()), req.Entry.Size)
	if err != nil {
		return fmt.Errorf("the downloaded update can't be read: %w", err)
	}
	if err := VerifyBytes(PublicKey(), req.Entry, data); err != nil {
		return err
	}
	bin, err := ExtractBinary(data, BinaryName(h.GOOS))
	if err != nil {
		return err
	}
	if h.GOOS == "windows" {
		if err := CheckPEMachine(bin, h.GOARCH); err != nil {
			return err
		}
	}
	prev := filepath.Join(h.HelperDir, PrevBinary)
	if err := os.MkdirAll(h.HelperDir, 0o755); err != nil {
		return err
	}
	if err := copyFile(h.Binary, prev, 0o755); err != nil {
		return fmt.Errorf("the current binary can't be kept: %w", err)
	}
	if err := h.writeResult(Result{ID: req.ID, Version: req.Version, From: h.Current, Pending: true}); err != nil {
		return err
	}
	if err := replaceFile(h.Binary, bin); err != nil {
		return fmt.Errorf("the new binary can't be put in place: %w", err)
	}
	since := h.Now()
	h.Log.Info("restarting the Hub", "unit", h.Unit, "version", req.Version)
	err = h.Systemctl(ctx, "restart", h.Unit)
	if err == nil && WaitHealthy(ctx, func() (*Running, error) { return readRunning(h.StateDir) }, req.Version, since, h.Timeout, h.Poll, h.Now) {
		return nil
	}
	reason := fmt.Sprintf("Version %s didn't start within %s, so the Hub went back to %s.", req.Version, h.Timeout, h.Current)
	if err != nil {
		reason = fmt.Sprintf("Version %s couldn't be started (%v), so the Hub went back to %s.", req.Version, err, h.Current)
	}
	return h.rollback(ctx, req, prev, reason)
}

// rollback puts the previous binary back, notes why, and restarts the Hub.
func (h *Helper) rollback(ctx context.Context, req *Request, prev, reason string) error {
	h.Log.Warn("rolling back", "to", h.Current, "reason", reason)
	old, err := os.ReadFile(prev)
	if err == nil {
		err = replaceFile(h.Binary, old)
	}
	if err != nil {
		reason += " Putting the old version back failed too: " + err.Error()
	}
	// Written before the restart, so the Hub that starts reads it.
	_ = h.writeResult(Result{ID: req.ID, Version: req.Version, From: h.Current, Reason: reason})
	_ = h.Systemctl(ctx, "reset-failed", h.Unit)
	if rerr := h.Systemctl(ctx, "restart", h.Unit); rerr != nil {
		reason += " Restarting it failed: " + rerr.Error()
	}
	return errors.New(reason)
}

// checkBinary refuses to replace anything but a root-owned binary of a
// postern-hub install (never /usr/bin/mailclient-hub from before the rename).
func (h *Helper) checkBinary() error {
	if h.Binary == "" || !(filepath.IsAbs(h.Binary) || h.GOOS == "windows" && windowsAbs(h.Binary)) {
		return errors.New("the helper doesn't know which binary to replace")
	}
	if strings.Contains(strings.ToLower(filepath.Base(h.Binary)), "mailclient") {
		return fmt.Errorf("%s is from before the rename to Postern; update it by hand", h.Binary)
	}
	fi, err := os.Stat(h.Binary)
	if err != nil {
		return err
	}
	if h.RequireRoot && h.GOOS == "windows" {
		if ok, err := winsvc.TrustedOwner(h.Binary); err != nil || !ok {
			return fmt.Errorf("%s must belong to SYSTEM, Administrators or TrustedInstaller", h.Binary)
		}
		if !winsvc.RunningAsSystem() {
			return errors.New("the update helper must run as LocalSystem")
		}
		return nil
	}
	if h.RequireRoot {
		if !rootOwned(fi) || fi.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%s must belong to root and be writable only by root", h.Binary)
		}
		if os.Geteuid() != 0 {
			return errors.New("the update helper must run as root")
		}
	}
	return nil
}

// WaitHealthy waits until the Hub reports target as running after since
// (running.json from a start after the swap), or timeout passes.
func WaitHealthy(ctx context.Context, read func() (*Running, error), target string, since time.Time, timeout, poll time.Duration, now func() time.Time) bool {
	deadline := since.Add(timeout)
	for {
		if r, err := read(); err == nil && Healthy(r, target, since) {
			return true
		}
		if !now().Before(deadline) {
			return false
		}
		if !sleep(ctx, poll) {
			return false
		}
	}
}

// Healthy reports whether r says the Hub runs target and started after since.
func Healthy(r *Running, target string, since time.Time) bool {
	// A second of slack for coarse clocks; the old Hub's file is older.
	return r != nil && r.Version == target && !r.At.Before(since.Add(-time.Second))
}

func readRunning(dir string) (*Running, error) {
	b, err := readSmall(filepath.Join(dir, RunningFile))
	if err != nil {
		return nil, err
	}
	var r Running
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func readArchive(p string, size int64) ([]byte, error) {
	if err := refuseLink(p); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return io.ReadAll(io.LimitReader(f, size+1))
}

// maxBinaryBytes caps the binary taken from an archive.
const maxBinaryBytes = 512 << 20

// ExtractBinary returns the regular file name at the top of a .tar.gz, or
// of a .zip (the Windows archives).
func ExtractBinary(archive []byte, name string) ([]byte, error) {
	if bytes.HasPrefix(archive, []byte("PK\x03\x04")) {
		return extractZip(archive, name)
	}
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("the update isn't a .tar.gz: %w", err)
	}
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("the update doesn't contain %s", name)
		}
		if err != nil {
			return nil, fmt.Errorf("the update can't be unpacked: %w", err)
		}
		if path.Clean(strings.TrimPrefix(hdr.Name, "./")) != name {
			continue
		}
		if hdr.Typeflag != tar.TypeReg || hdr.Size <= 0 || hdr.Size > maxBinaryBytes {
			return nil, fmt.Errorf("%s in the update isn't a plain file", name)
		}
		b, err := io.ReadAll(io.LimitReader(tr, hdr.Size+1))
		if err != nil {
			return nil, err
		}
		if int64(len(b)) != hdr.Size {
			return nil, fmt.Errorf("%s in the update is cut short", name)
		}
		return b, nil
	}
}

// CheckPEMachine checks that bin is a Windows program for goarch, so a
// build for another processor is refused before the swap rather than when
// Windows won't start it.
func CheckPEMachine(bin []byte, goarch string) error {
	want := map[string]uint16{"amd64": 0x8664, "arm64": 0xaa64}[goarch]
	if len(bin) < 0x40 || bin[0] != 'M' || bin[1] != 'Z' {
		return errors.New("the update's program isn't a Windows program")
	}
	off := int(binary.LittleEndian.Uint32(bin[0x3c:]))
	if off < 0 || off+6 > len(bin) || string(bin[off:off+4]) != "PE\x00\x00" {
		return errors.New("the update's program isn't a Windows program")
	}
	if got := binary.LittleEndian.Uint16(bin[off+4:]); want == 0 || got != want {
		return fmt.Errorf("the update's program is for another processor (machine 0x%04x), not %s", got, goarch)
	}
	return nil
}

func extractZip(archive []byte, name string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("the update can't be unpacked: %w", err)
	}
	for _, f := range zr.File {
		if path.Clean(strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")) != name {
			continue
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > maxBinaryBytes {
			return nil, fmt.Errorf("%s in the update isn't a plain file", name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("the update can't be unpacked: %w", err)
		}
		b, err := io.ReadAll(io.LimitReader(rc, int64(f.UncompressedSize64)+1))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("the update can't be unpacked: %w", err)
		}
		if uint64(len(b)) != f.UncompressedSize64 {
			return nil, fmt.Errorf("%s in the update is cut short", name)
		}
		return b, nil
	}
	return nil, fmt.Errorf("the update doesn't contain %s", name)
}

func copyFile(src, dst string, mode os.FileMode) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeFileAtomic(dst, b, mode, false)
}

// replaceFile puts data at p atomically, keeping p's mode (0755 if new).
func replaceFile(p string, data []byte) error {
	mode := os.FileMode(0o755)
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	}
	return writeFileAtomic(p, data, mode, true)
}

// setAsideMark names a binary moved out of the way on Windows, where a
// running program can be renamed but not replaced.
const setAsideMark = ".old-"

// setAside moves p out of the way when it is a program that may be running
// (Windows), so a new file can take its name.
func setAside(p string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	if _, err := os.Stat(p); err != nil {
		return nil
	}
	return os.Rename(p, filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+setAsideMark+randomID()[:8]))
}

// removeSetAside deletes what setAside left next to p (those still running
// stay until the next time).
func removeSetAside(p string) {
	if p == "" {
		return
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "."+filepath.Base(p)+setAsideMark) {
			_ = os.Remove(filepath.Join(filepath.Dir(p), e.Name()))
		}
	}
}

// writeFileAtomic puts data at p. program: p may be a running program, which
// Windows can't overwrite: it is moved aside first.
func writeFileAtomic(p string, data []byte, mode os.FileMode, program bool) error {
	dir := filepath.Dir(p)
	tmp := filepath.Join(dir, "."+filepath.Base(p)+".new-"+randomID()[:8])
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|noFollow, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, mode)
	}
	if err == nil && program {
		err = setAside(p)
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}
