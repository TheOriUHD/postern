// Package app wires the Hub together and runs the HTTP server.
package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"postern/hub/internal/api"
	"postern/hub/internal/changelog"
	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/deps"
	"postern/hub/internal/envx"
	"postern/hub/internal/keykeep"
	"postern/hub/internal/lifecycle"
	"postern/hub/internal/logfile"
	"postern/hub/internal/mail"
	"postern/hub/internal/platform"
	"postern/hub/internal/providers"
	"postern/hub/internal/store"
	"postern/hub/internal/updates"
	"postern/hub/internal/vault"
	"postern/hub/internal/version"
)

// NewLogger builds the process logger from config.
func NewLogger(cfg *config.Config) *slog.Logger {
	var level slog.Level
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	if strings.ToLower(cfg.LogFormat) == "json" {
		return slog.New(slog.NewJSONHandler(logfile.Output, opts))
	}
	return slog.New(slog.NewTextHandler(logfile.Output, opts))
}

// Hub is a fully wired Hub instance (used by Run and by integration tests).
type Hub struct {
	Deps     *deps.Deps
	Platform *platform.Platform
	Mail     *mail.Service
	Server   *api.Server
	Updates  *updates.Service
}

// Build opens the data directory and constructs every subsystem.
func Build(ctx context.Context, cfg *config.Config, log *slog.Logger) (*Hub, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	st, err := store.Open(ctx, cfg.DBPath(), cfg.Backup.Dir)
	if err != nil {
		return nil, err
	}
	v, err := vault.Open(cfg.KeyFile, cfg.KeyPassphrase, st)
	if err != nil {
		st.Close()
		return nil, err
	}
	// mail.db: opens now, or (POSTERN_INDEX_LOCK) when a user unlocks.
	if err := v.OpenIndex(ctx, cfg.IndexLock); err != nil {
		st.Close()
		return nil, fmt.Errorf("open the mail index: %w", err)
	}
	if !st.MailOpen() {
		log.Info("the mail index is locked until someone with an encryption password signs in")
	}
	d := &deps.Deps{
		Config:    cfg,
		Log:       log,
		Store:     st,
		Vault:     v,
		Changes:   changelog.New(st),
		Hooks:     &core.Hooks{},
		StartedAt: time.Now(),
	}
	plat, err := platform.New(d)
	if err != nil {
		st.Close()
		return nil, fmt.Errorf("platform: %w", err)
	}
	d.Auth, d.Notifier, d.Settings = plat, plat, plat
	if a, ok := any(plat).(core.ActivityReader); ok {
		d.Activity = a
	}

	m, err := mail.New(d, providers.Registry())
	if err != nil {
		st.Close()
		return nil, fmt.Errorf("mail: %w", err)
	}
	srv := api.New(cfg, log, plat)
	srv.Compress(true) // the Hub is reached over a network (the device engine is not)
	upd := newUpdates(cfg, log, st, plat)
	// Mail routes first so the platform's web-app catch-all ("/") is registered last.
	m.Routes(srv)
	upd.Routes(srv)
	plat.Routes(srv)
	return &Hub{Deps: d, Platform: plat, Mail: m, Server: srv, Updates: upd}, nil
}

// Close releases resources.
func (h *Hub) Close() error { return h.Deps.Store.Close() }

// EnvExitOnStdinClose opts `hub serve` in to stopping when its stdin, a pipe
// held by the parent process, closes. Only the desktop app sets it (it runs
// the Hub as a child): a Hub under systemd, Docker, launchd or a shell
// pipeline must never stop because of its stdin.
const EnvExitOnStdinClose = "POSTERN_EXIT_ON_STDIN_CLOSE"

// stopWithParent is lifecycle.StopWithStdin when EnvExitOnStdinClose is "1",
// otherwise ctx unchanged.
func stopWithParent(ctx context.Context, getenv func(string) string, stdin *os.File) (context.Context, context.CancelFunc) {
	if getenv(EnvExitOnStdinClose) != "1" {
		return context.WithCancel(ctx)
	}
	return lifecycle.StopWithStdin(ctx, stdin)
}

// Run starts the Hub and blocks until ctx is cancelled (or, opted in with
// EnvExitOnStdinClose, until the parent closes the Hub's stdin).
func Run(ctx context.Context, cfg *config.Config) error {
	log := NewLogger(cfg)
	log.Info("starting", "version", version.String(), "data", cfg.DataDir, "listen", cfg.Listen)
	for _, k := range envx.Shadowed() {
		log.Warn("legacy setting ignored: the POSTERN_ name is set too, with another value", "ignored", k, "used", envx.Prefix+strings.TrimPrefix(k, envx.LegacyPrefix))
	}

	h, err := Build(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer h.Close()

	// Zero-access users a device unlocked before a restart stay unlocked (systemd keeps the
	// keys in memory for the Hub; see keykeep). Before the subsystems start, so they see it.
	kk := keykeep.New(h.Deps.Vault, log)
	kk.Restore(ctx)
	kk.Watch(ctx)

	ctx, cancel := stopWithParent(ctx, envx.Get, os.Stdin)
	defer cancel()

	var wg sync.WaitGroup
	errc := make(chan error, 4)
	runBG := func(name string, fn func(context.Context) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(ctx); err != nil && !errors.Is(err, context.Canceled) {
				log.Error("subsystem stopped", "subsystem", name, "err", err)
				errc <- fmt.Errorf("%s: %w", name, err)
			}
		}()
	}
	runBG("platform", h.Platform.Run)
	runBG("mail", h.Mail.Run)
	runBG("updates", h.Updates.Run)

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           h.Server.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	var redirect *http.Server
	switch {
	case cfg.TLS.Domain != "":
		m := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(cfg.TLS.Domain),
			Cache:      autocert.DirCache(cfg.DataDir + "/acme"),
			Email:      cfg.TLS.Email,
		}
		httpSrv.TLSConfig = m.TLSConfig()
		httpSrv.TLSConfig.MinVersion = tls.VersionTLS12
		if cfg.Listen == ":8080" {
			httpSrv.Addr = ":443"
		}
		redirect = &http.Server{Addr: ":80", Handler: m.HTTPHandler(nil), ReadHeaderTimeout: 10 * time.Second}
		go func() {
			if err := redirect.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Warn("http->https redirect listener failed", "err", err)
			}
		}()
	case cfg.TLS.CertFile != "":
		httpSrv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}

	addr := httpSrv.Addr
	if addr == "" {
		addr = ":http"
	}
	ln, err := listen(addr)
	if err != nil {
		cancel()
		wg.Wait()
		return fmt.Errorf("http: %w", err)
	}
	go func() {
		var err error
		if httpSrv.TLSConfig != nil {
			log.Info("listening (TLS)", "addr", httpSrv.Addr)
			err = httpSrv.ServeTLS(ln, cfg.TLS.CertFile, cfg.TLS.KeyFile)
		} else {
			log.Info("listening", "addr", httpSrv.Addr)
			err = httpSrv.Serve(ln)
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- fmt.Errorf("http: %w", err)
		}
	}()
	// Serving: the signal an update waits for before it keeps this version.
	h.Updates.Started(ctx)

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errc:
	}
	log.Info("shutting down")
	// Tell connected apps first, so a restart reads as one and not as a lost Hub.
	// The pause lets the message leave before the connections close.
	h.Platform.AnnounceUpdating(version.Version, true)
	time.Sleep(200 * time.Millisecond)
	cancel()
	shCtx, shCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shCancel()
	_ = httpSrv.Shutdown(shCtx)
	if redirect != nil {
		_ = redirect.Shutdown(shCtx)
	}
	wg.Wait()
	kk.Stopping(shCtx) // starts the time limit on the keys systemd keeps
	return runErr
}

// listen opens the HTTP listener: a TCP address, or "unix:<path>" for a Unix
// socket (hosted Hubs behind Caddy). A stale socket file is replaced; the
// socket is made group-accessible so the reverse proxy's group can connect.
func listen(addr string) (net.Listener, error) {
	path, ok := strings.CutPrefix(addr, "unix:")
	if !ok {
		return net.Listen("tcp", addr)
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
		_ = os.Remove(path)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o660); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}
