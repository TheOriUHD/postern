// Package deps carries the shared dependencies handed to each subsystem.
package deps

import (
	"log/slog"
	"time"

	"postern/hub/internal/changelog"
	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

// Deps is constructed by internal/app. Platform is created first and fills in
// Auth, Notifier and Settings before the mail service is created.
type Deps struct {
	Config    *config.Config
	Log       *slog.Logger
	Store     *store.Store
	Vault     *vault.Vault
	Changes   *changelog.Log
	Hooks     *core.Hooks
	StartedAt time.Time

	Auth     core.Authenticator
	Notifier core.Notifier
	Settings core.SettingsReader
	// Activity is nil in client mode (device engines have no web sessions).
	Activity core.ActivityReader
	// Hosted is the Postern+ plan policy (nil unless POSTERN_HOSTED=1).
	Hosted core.HostedPolicy
}
