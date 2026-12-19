// Package clientmode runs the mail engine on a device in direct mode: one
// user, mail synced directly from the providers, control plane mirrored from
// the Hub, Hub-owned routes reverse-proxied (docs/dev/DIRECT-MODE.md §2, §9).
//
// The engine owns: the Hub link (bootstrap + changes + WebSocket from the Hub,
// vault fetches), mirroring Hub changes into mail-core (mailapi.Mirror) and
// into its own client_mirror table (user, device, settings, deviceSettings,
// rules, templates, drafts, outbox, hub info), re-emitting every mirrored
// change into the LOCAL change log (one merged feed for UI clients), the
// reverse proxy for control-plane routes, local /sync/*, /ws, /info, local
// auth and the web UI.
//
// Offline-first (§11): while the Hub is unreachable, control-plane writes are
// applied locally and queued (client_outbox, offline.go / control.go),
// sending runs from the device's own outbox (send.go), and credentials are
// verified and stored locally and upsynced later (offcreds.go).
package clientmode

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"postern/hub/internal/config"
	"postern/hub/internal/envx"
	"postern/hub/internal/lifecycle"
)

// ExitSignedOut is the process exit code after a sign-out by the Hub.
const ExitSignedOut = 3

// ExitDataDirInUse is the process exit code when another engine process
// already runs on the data directory (engineLock).
const ExitDataDirInUse = 4

// engineLock is the lock file that keeps a second `hub engine` off a data
// directory (lifecycle.LockDir). Only the command takes it: the phone's
// in-process engine (package engine) runs one Engine per process anyway.
const engineLock = "engine.lock"

// Run is `hub engine`: it starts the engine, prints the ready line and serves
// until ctx is cancelled (SIGTERM/SIGINT) or the parent process closes the
// pipe it gave the engine as standard input (lifecycle.StopWithStdin). On a
// revoked/invalid Hub token it prints {"event":"signedOut"}, wipes the data
// directory and exits with code 3. When another engine runs on the data
// directory it exits at once with code 4.
func Run(ctx context.Context, cfg *config.Config, args []string) error {
	ctx, stop := lifecycle.StopWithStdin(ctx, os.Stdin)
	defer stop()
	code, err := runCLI(ctx, cfg, args, os.Stdout, os.LookupEnv)
	switch code {
	case ExitSignedOut:
		os.Exit(ExitSignedOut)
	case ExitDataDirInUse:
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(ExitDataDirInUse)
	}
	return err
}

type cliFlags struct {
	hub        string
	tokenFile  string
	deviceName string
}

func parseFlags(args []string) (cliFlags, error) {
	var f cliFlags
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			return f, fmt.Errorf("unexpected argument %q", a)
		}
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		var target *string
		switch name {
		case "hub":
			target = &f.hub
		case "token-file":
			target = &f.tokenFile
		case "device-name":
			target = &f.deviceName
		case "token", "hub-token":
			return f, errors.New("the Hub token is never accepted on the command line; set POSTERN_HUB_TOKEN or use --token-file")
		default:
			return f, fmt.Errorf("unknown flag --%s (usage: hub engine --hub URL --data-dir DIR [--listen 127.0.0.1:0] [--token-file PATH])", name)
		}
		if !hasVal {
			if i+1 >= len(args) {
				return f, fmt.Errorf("flag --%s needs a value", name)
			}
			i++
			val = args[i]
		}
		*target = val
	}
	if f.hub == "" {
		return f, errors.New("--hub URL is required")
	}
	return f, nil
}

// runCLI is Run without os.Exit (tests). It returns the process exit code.
func runCLI(ctx context.Context, cfg *config.Config, args []string, stdout io.Writer, lookupEnv func(string) (string, bool)) (int, error) {
	if getEnv := lookupEnv; getEnv != nil {
		// POSTERN_* first, legacy MC_* names as a fallback.
		lookupEnv = func(k string) (string, bool) { return envx.LookupWith(getEnv, k) }
	}
	f, err := parseFlags(args)
	if err != nil {
		return 1, err
	}
	token := ""
	if f.tokenFile != "" {
		b, err := os.ReadFile(f.tokenFile)
		if err != nil {
			return 1, fmt.Errorf("read --token-file: %w", err)
		}
		token = strings.TrimSpace(string(b))
	} else if v, ok := lookupEnv("POSTERN_HUB_TOKEN"); ok {
		token = strings.TrimSpace(v)
		envx.Unset("POSTERN_HUB_TOKEN")
	}
	if token == "" {
		return 1, errors.New("no Hub token: set POSTERN_HUB_TOKEN or use --token-file")
	}
	// Gateway headers (Cloudflare Access service token), a JSON object; like
	// the token, never on the command line.
	var edgeHeaders map[string]string
	if v, ok := lookupEnv("POSTERN_HUB_EDGE_HEADERS"); ok {
		envx.Unset("POSTERN_HUB_EDGE_HEADERS")
		if v = strings.TrimSpace(v); v != "" {
			if err := json.Unmarshal([]byte(v), &edgeHeaders); err != nil {
				return 1, errors.New("POSTERN_HUB_EDGE_HEADERS must be a JSON object of header names to values")
			}
		}
	}
	// Zero-access: the account key from the app's secure storage (base64),
	// like the token never on the command line. Apps may also send it later
	// (PUT /api/v1/engine/account-key).
	var accountKey []byte
	if v, ok := lookupEnv("POSTERN_ACCOUNT_KEY"); ok {
		envx.Unset("POSTERN_ACCOUNT_KEY")
		if v = strings.TrimSpace(v); v != "" {
			k, err := base64.StdEncoding.DecodeString(v)
			if err != nil || len(k) != 32 {
				return 1, errors.New("POSTERN_ACCOUNT_KEY must be 32 bytes, base64")
			}
			accountKey = k
		}
	}
	// The key for this device's copy of the mail index (base64, 32 bytes; empty
	// = a plain file) and the keys it may have been encrypted with before.
	cacheKey, err := envKey(lookupEnv, "POSTERN_CACHE_KEY")
	if err != nil {
		return 1, err
	}
	var previousKeys [][]byte
	if v, ok := lookupEnv("POSTERN_CACHE_KEY_PREVIOUS"); ok {
		envx.Unset("POSTERN_CACHE_KEY_PREVIOUS")
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part == "" {
				continue
			}
			k, err := base64.StdEncoding.DecodeString(part)
			if err != nil || len(k) != 32 {
				return 1, errors.New("POSTERN_CACHE_KEY_PREVIOUS must be 32-byte keys, base64, separated by commas")
			}
			previousKeys = append(previousKeys, k)
		}
	}
	// The global --data-dir defaults to ./data (the Hub's); the engine wipes
	// its directory on sign-out, so it must be given explicitly.
	if _, ok := lookupEnv("POSTERN_DATA_DIR"); !ok {
		if def, _ := filepath.Abs("./data"); cfg.DataDir == def && !argsHave(os.Args, "data-dir") {
			return 1, errors.New("--data-dir DIR is required for the engine")
		}
	}
	listen := cfg.Listen
	if _, ok := lookupEnv("POSTERN_LISTEN"); !ok && listen == ":8080" && !argsHave(os.Args, "listen") {
		listen = "127.0.0.1:0" // the Hub's default does not apply to engines
	}
	// One engine per data directory; released on every return below, and by
	// the operating system if the process dies.
	lock, err := lifecycle.LockDir(cfg.DataDir, engineLock)
	if errors.Is(err, lifecycle.ErrLocked) {
		return ExitDataDirInUse, fmt.Errorf("another mail engine is running on %s: %w", cfg.DataDir, err)
	}
	if err != nil {
		return 1, err
	}
	defer lock.Unlock()
	log := newLogger(cfg)
	eng, err := Start(ctx, Options{
		HubURL:      f.hub,
		HubToken:    token,
		DataDir:     cfg.DataDir,
		Listen:      listen,
		DeviceName:  f.deviceName,
		EdgeHeaders: edgeHeaders,
		AccountKey:  accountKey,
		Config:      cfg,

		CacheKey:          cacheKey,
		CachePreviousKeys: previousKeys,
		Log:               log,
	})
	if errors.Is(err, ErrSignedOut) {
		writeEvent(stdout, map[string]string{"event": "signedOut"})
		return ExitSignedOut, nil
	}
	if err != nil {
		return 1, err
	}
	writeEvent(stdout, struct {
		Event string `json:"event"`
		URL   string `json:"url"`
		Token string `json:"token"`
	}{"ready", eng.URL(), eng.Token()})

	select {
	case <-ctx.Done():
		eng.Stop()
	case <-eng.Done():
	}
	if eng.SignedOut() {
		writeEvent(stdout, map[string]string{"event": "signedOut"})
		return ExitSignedOut, nil
	}
	if err := eng.Err(); err != nil {
		return 1, err
	}
	return 0, nil
}

// argsHave reports whether a global flag was passed explicitly.
func argsHave(args []string, name string) bool {
	for _, a := range args {
		n, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if strings.HasPrefix(a, "-") && n == name {
			return true
		}
	}
	return false
}

func writeEvent(w io.Writer, v any) {
	b, _ := json.Marshal(v)
	_, _ = w.Write(append(b, '\n'))
}

// newLogger logs to stderr (stdout carries only the JSON event lines).
func newLogger(cfg *config.Config) *slog.Logger {
	var level slog.Level
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	if strings.ToLower(cfg.LogFormat) == "json" {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

// envKey reads a 32-byte base64 key from the environment and unsets it; an
// empty or missing value is nil.
func envKey(lookupEnv func(string) (string, bool), name string) ([]byte, error) {
	v, ok := lookupEnv(name)
	if !ok {
		return nil, nil
	}
	envx.Unset(name)
	if v = strings.TrimSpace(v); v == "" {
		return nil, nil
	}
	k, err := base64.StdEncoding.DecodeString(v)
	if err != nil || len(k) != 32 {
		return nil, errors.New(name + " must be 32 bytes, base64")
	}
	return k, nil
}
