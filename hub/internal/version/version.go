// Package version holds build information injected via -ldflags.
package version

import (
	"fmt"
	"runtime"
)

// Set at build time: -ldflags "-X postern/hub/internal/version.Version=1.0.0 ..."
var (
	Version = "dev"
	Commit  = ""
	Date    = ""
)

// APIVersion is the major version of the HTTP API (/api/v1).
const APIVersion = 1

// ProductName is the product name (also in packages/protocol PRODUCT_NAME).
const ProductName = "Postern"

// AppScheme is the app deep-link scheme (protocol APP_SCHEME).
const AppScheme = "postern"

// LegacyAppScheme is the scheme from before the rename to Postern; app-login
// still accepts it so apps built before the rename keep signing in
// (protocol LEGACY_APP_SCHEME).
const LegacyAppScheme = "mailclient"

// String returns a human readable version line.
func String() string {
	s := "Postern Hub " + Version
	if Commit != "" {
		c := Commit
		if len(c) > 12 {
			c = c[:12]
		}
		s += " (" + c + ")"
	}
	if Date != "" {
		s += " built " + Date
	}
	return fmt.Sprintf("%s %s/%s %s", s, runtime.GOOS, runtime.GOARCH, runtime.Version())
}
