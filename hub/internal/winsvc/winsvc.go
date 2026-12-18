// Package winsvc runs the Hub and its update helper as Windows services
// (docs/dev/WINDOWS-HUB-PLAN.md). On other systems IsService is false and
// the rest returns ErrUnsupported.
package winsvc

import (
	"errors"
	"os"
	"path/filepath"
)

// Service names the Windows installer (deploy/install.ps1) creates.
const (
	HubService    = "PosternHub"
	UpdateService = "PosternHubUpdate"
)

// ErrUnsupported is returned off Windows.
var ErrUnsupported = errors.New("Windows services are only available on Windows")

// BaseDir is %ProgramData%\Postern\Hub, the Windows install's settings,
// data and logs ("" off Windows).
func BaseDir() string {
	pd := os.Getenv("ProgramData")
	if pd == "" || !isWindows {
		return ""
	}
	return filepath.Join(pd, "Postern", "Hub")
}
