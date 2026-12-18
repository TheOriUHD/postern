package updates

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"postern/hub/internal/winsvc"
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
	// MethodWindows: the Windows service set up by deploy/install.ps1. The
	// Hub downloads and verifies the new binary; the PosternHubUpdate
	// service swaps it in and restarts the Hub.
	MethodWindows Method = "windows"
)

// Environment variables.
const (
	// EnvFeed overrides DefaultFeed.
	EnvFeed = "POSTERN_UPDATE_FEED"
	// EnvSelfUpdate=systemd is set by the drop-in that comes with the
	// self-update units (deploy/systemd/postern-hub.service.d/self-update.conf);
	// =windows by the Windows installer, in hub.env.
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
	// Service: started by the Windows Service Control Manager.
	Service bool
}

// HostFromOS describes the running process.
func HostFromOS(getenv func(string) string) Host {
	exe, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return Host{
		Getenv:  getenv,
		Exists:  func(p string) bool { _, err := os.Stat(p); return err == nil },
		Exe:     exe,
		GOOS:    runtime.GOOS,
		Service: winsvc.IsService(),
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
	case get(EnvSelfUpdate) == "systemd" && h.GOOS == "linux" && get("INVOCATION_ID") != "" && path.IsAbs(h.Exe):
		// Started by systemd with the drop-in that comes with the helper units.
		return MethodSystemd
	case get(EnvSelfUpdate) == "windows" && h.GOOS == "windows" && h.Service && windowsAbs(h.Exe):
		// The PosternHub service, set up by deploy/install.ps1.
		return MethodWindows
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

// WindowsInstallCommand installs or updates the Hub on Windows (PowerShell
// as administrator).
const WindowsInstallCommand = "irm https://updates.posternmail.app/install.ps1 | iex"

// WindowsUpdateCommand updates a Hub that the Windows installer set up.
const WindowsUpdateCommand = "& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Update"

const windowsInstallerHowTo = "Install the Hub as a Windows service with the installer, in PowerShell as administrator: " +
	WindowsInstallCommand + ". From then on your Hub updates itself."

// windowsAbs reports whether p is an absolute Windows path (C:\... or \\server\...).
func windowsAbs(p string) bool {
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		c := p[0] | 0x20
		return c >= 'a' && c <= 'z'
	}
	return strings.HasPrefix(p, `\\`)
}

// HowToFor is HowTo for this host: an install the installer can move to the
// self-updating layout is told to run it.
func HowToFor(h Host, m Method) string {
	if m == MethodManual && h.GOOS == "linux" && (h.LegacyInstall() || h.Exists("/etc/postern/install.conf")) {
		return installerHowTo
	}
	if m == MethodManual && h.GOOS == "windows" {
		return windowsInstallerHowTo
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
	case MethodWindows:
		return "Run the installer again, in PowerShell as administrator: " + WindowsUpdateCommand
	}
	return "Install the new release (or build it from source), replace the postern-hub binary and restart the Hub."
}
