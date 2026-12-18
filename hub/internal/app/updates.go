package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"postern/hub/internal/config"
	"postern/hub/internal/envx"
	"postern/hub/internal/platform"
	"postern/hub/internal/quiet"
	"postern/hub/internal/store"
	"postern/hub/internal/updates"
	"postern/hub/internal/version"
)

// storeKV keeps the update settings in the kv table.
type storeKV struct{ st *store.Store }

func (k storeKV) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := k.st.GetKV(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (k storeKV) Set(ctx context.Context, key, value string) error {
	return k.st.Tx(ctx, func(tx *store.Tx) error { return store.SetKV(tx, key, value) })
}

func (k storeKV) Delete(ctx context.Context, key string) error {
	return k.st.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`DELETE FROM kv WHERE key = ?`, key)
		return err
	})
}

// newUpdates sets up the update checks for this install (docs/dev/UPDATES.md).
func newUpdates(cfg *config.Config, log *slog.Logger, st *store.Store, plat *platform.Platform) *updates.Service {
	log = log.With("subsystem", "updates")
	feed := strings.TrimSpace(envx.Get(updates.EnvFeed))
	off := false
	switch strings.ToLower(feed) {
	case "":
		feed = updates.DefaultFeed
	case "off", "none", "false", "0":
		off, feed = true, updates.DefaultFeed
	}
	host := updates.HostFromOS(envx.Get)
	method := updates.DetectMethod(host)
	var inst updates.Installer
	switch method {
	case updates.MethodSystemd:
		inst = updates.NewSystemdInstaller(cfg.DataDir, feed, version.Version, log)
	case updates.MethodWindows:
		inst = updates.NewWindowsInstaller(cfg.DataDir, feed, version.Version, log)
	case updates.MethodDocker:
		inst = updates.NewDockerInstaller(envx.Get(updates.EnvUpdaterURL), envx.Get(updates.EnvUpdaterTokenFile))
	}
	every, _ := time.ParseDuration(envx.Get(updates.EnvCheckInterval))
	return updates.New(updates.Options{
		Current:   version.Version,
		Feed:      feed,
		Method:    method,
		Installer: inst,
		KV:        storeKV{st},
		Log:       log,
		Quiet:     quiet.IsQuiet,
		Busy:      quiet.Default.Busy,
		Announce:  plat.AnnounceUpdating,
		Every:     every,
		Off:       off,
		HowTo:     updates.HowToFor(host, method),
	})
}
