package updates

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Method is how this Hub was installed, which decides how it is updated.
type Method string

const (
	// MethodSystemd: installed with deploy/install.sh and its self-update
	// units (deploy/systemd/README.md). The Hub downloads and verifies the
	// new binary; a root helper swaps it in and restarts the Hub.
	MethodSystemd Method = "systemd"
	// MethodDocker: Docker Compose with the updater service.
	MethodDocker Method = "docker"
	// MethodDockerManual: in a container without the updater.
	MethodDockerManual Method = "docker-manual"
	// MethodPackage: the .deb or .rpm package (updated with the package manager).
	MethodPackage Method = "package"
	// MethodDesktop: the Hub built into the desktop app (updated with the app).
	MethodDesktop Method = "desktop"
	// MethodManual: built from source, an install from before the rename, or
	// run some other way.
	MethodManual Method = "manual"
)

// Environment variables.
const (
	// EnvFeed overrides DefaultFeed.
	EnvFeed = "POSTERN_UPDATE_FEED"
	// EnvSelfUpdate=systemd is set by the drop-in that comes with the
	// self-update units (deploy/systemd/postern-hub.service.d/self-update.conf).
	EnvSelfUpdate = "POSTERN_SELF_UPDATE"
	// EnvUpdaterURL is the compose updater's address (http://updater:7342).
	EnvUpdaterURL = "POSTERN_UPDATER_URL"
	// EnvUpdaterTokenFile is where the updater's token is (default /updater/token).
	EnvUpdaterTokenFile = "POSTERN_UPDATER_TOKEN_FILE"
	// EnvCheckInterval overrides the 10 minutes between checks (tests).
	EnvCheckInterval = "POSTERN_UPDATE_CHECK_INTERVAL"
	// EnvHelperDir overrides /var/lib/postern-update, where the root helper
	// writes its result (tests).
	EnvHelperDir = "POSTERN_UPDATE_HELPER_DIR"
	// envDesktop is set by the desktop app when it runs its built-in Hub.
	envDesktop = "POSTERN_EXIT_ON_STDIN_CLOSE"
)

// Host is what DetectMethod looks at; HostFromOS fills it from the process.
type Host struct {
	Getenv func(string) string
	Exists func(string) bool
	Exe    string // resolved path of the running binary
	GOOS   string
}

// HostFromOS describes the running process.
func HostFromOS(getenv func(string) string) Host {
	exe, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return Host{
		Getenv: getenv,
		Exists: func(p string) bool { _, err := os.Stat(p); return err == nil },
		Exe:    exe,
		GOOS:   runtime.GOOS,
	}
}

// LegacyInstall reports whether the binary is from before the rename
// (/usr/bin/mailclient-hub and friends). Such an install is never updated
// from here: its paths, unit and env file differ from the ones the helper
// knows.
func (h Host) LegacyInstall() bool {
	return strings.Contains(strings.ToLower(filepath.Base(h.Exe)), "mailclient")
}

// DetectMethod decides how this Hub is updated. It errs on the side of
// "manual": an install it doesn't recognize is only shown the newest
// version and how to update it.
func DetectMethod(h Host) Method {
	get := h.Getenv
	switch {
	case get(envDesktop) == "1":
		return MethodDesktop
	case h.LegacyInstall():
		return MethodManual
	case get(EnvUpdaterURL) != "":
		return MethodDocker
	case get(EnvSelfUpdate) == "systemd" && h.GOOS == "linux" && get("INVOCATION_ID") != "" && filepath.IsAbs(h.Exe):
		// Started by systemd with the drop-in that comes with the helper units.
		return MethodSystemd
	case h.Exists("/.dockerenv") || h.Exists("/run/.containerenv"):
		return MethodDockerManual
	case h.Exists("/var/lib/dpkg/info/postern-hub.list") || (h.Exe == "/usr/bin/postern-hub" && h.Exists("/usr/share/doc/postern-hub")):
		return MethodPackage
	}
	return MethodManual
}

// installerHowTo: a Hub the installer can bring to the layout that updates
// itself (an install from before the rename, or one from an installer that
// didn't yet turn self-updates on).
const installerHowTo = "Run the installer once on the Hub's machine: curl -fsSL https://updates.posternmail.app/install | sudo sh (logged in as root, leave out sudo). " +
	"It keeps your data and settings, and from then on your Hub updates itself."

// HowToFor is HowTo for this host: an install the installer can move to the
// self-updating layout is told to run it.
func HowToFor(h Host, m Method) string {
	if m == MethodManual && h.GOOS == "linux" && (h.LegacyInstall() || h.Exists("/etc/postern/install.conf")) {
		return installerHowTo
	}
	return HowTo(m)
}

// HowTo is how an admin updates a Hub of method m by hand ("" when the Hub
// does it).
func HowTo(m Method) string {
	switch m {
	case MethodDocker, MethodDockerManual:
		return "In the folder with compose.yaml: docker compose pull && docker compose up -d"
	case MethodPackage:
		return "Install the new postern-hub package with your package manager, the same way you installed this one. It restarts the Hub."
	case MethodDesktop:
		return "This Hub is part of the desktop app and is updated with it."
	case MethodSystemd:
		return "Run the installer again: sudo bash install.sh"
	}
	return "Install the new release (or build it from source), replace the postern-hub binary and restart the Hub."
}
