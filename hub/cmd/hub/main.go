// Command hub is the Postern Hub: the self-hosted server that syncs all of
// a user's mailboxes and serves the web app and the API used by every client.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"postern/hub/internal/app"
	"postern/hub/internal/clientmode"
	"postern/hub/internal/config"
	"postern/hub/internal/envfile"
	"postern/hub/internal/envx"
	"postern/hub/internal/logfile"
	"postern/hub/internal/platform"
	"postern/hub/internal/updates"
	"postern/hub/internal/version"
	"postern/hub/internal/winsvc"
)

const usage = `Postern Hub — self-hosted, cross-provider mail sync server

Usage:
  postern-hub [serve] [flags]         Run the Hub (default command)
  postern-hub engine --hub URL        Run a device mail engine (direct mode; used by the
                                      desktop app). Token in POSTERN_HUB_TOKEN or --token-file.
  postern-hub admin <cmd> [flags]     User administration:
                                        create-user, list-users, reset-password,
                                        disable-2fa, delete-user, invite
  postern-hub backup [--out DIR]      Write a consistent backup of the data directory
  postern-hub restore --from PATH     Restore a backup (the Hub must be stopped)
  postern-hub doctor                  Check configuration, connectivity and data integrity
  postern-hub setup-code              Print the one-time code for first-run setup
  postern-hub keygen [--sealed]       Create a new master key file
  postern-hub rotate-key [--sealed]   Re-encrypt all data keys with a new master key
  postern-hub import-mailmanager <mailmanager.db> [--user EMAIL] [--dry-run]
                                      Import MailManager's rules (in Test mode; stop the Hub first)
  postern-hub version                 Print version information
  postern-hub updater                 Run the Docker updater service (compose.yaml's updater)
  postern-hub update-apply            Install a downloaded update (root or LocalSystem; run by
                                      postern-hub-update.service or the PosternHubUpdate
                                      Windows service)

Global flags (also available as environment variables; the legacy MC_* names
from before the rename to Postern are still read):
  --data-dir DIR      POSTERN_DATA_DIR      Data directory (default ./data)
  --listen ADDR       POSTERN_LISTEN        Listen address (default :8080)
  --public-url URL    POSTERN_PUBLIC_URL    Public URL of this Hub, e.g. https://mail.example.com
  --key-file PATH     POSTERN_KEY_FILE      Master key file (default <data-dir>/hub.key)
  --log-level LEVEL   POSTERN_LOG_LEVEL     debug, info, warn, error (default info)
  --dev               POSTERN_DEV           Development mode (relaxed checks, verbose logs)
  --env-file PATH     POSTERN_ENV_FILE      Read settings from a hub.env file first (on Windows:
                                            %ProgramData%\Postern\Hub\hub.env when it exists)
                      POSTERN_LOG_FILE      Write the log to this file (rotated at 20 MB) instead
                                            of stderr

See docs/configuration.md for every option.
`

func main() {
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	args, err := loadEnvFile(cmd, args)
	if err == nil && winsvc.IsService() {
		// Started by the Windows Service Control Manager (deploy/install.ps1).
		err = runService(cmd, args)
	} else if err == nil {
		err = openLogFile(cmd, "")
		if err == nil {
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			err = run(ctx, cmd, args)
			stop()
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// loadEnvFile reads the settings file named by --env-file or
// POSTERN_ENV_FILE, or on Windows the installer's hub.env, before anything
// else looks at the environment. It returns args without --env-file.
func loadEnvFile(cmd string, args []string) ([]string, error) {
	path := os.Getenv("POSTERN_ENV_FILE")
	explicit := path != ""
	rest := args[:0:0]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--env-file" || a == "-env-file":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("%s needs a value", a)
			}
			path, explicit = args[i+1], true
			i++
		case strings.HasPrefix(a, "--env-file=") || strings.HasPrefix(a, "-env-file="):
			_, path, _ = strings.Cut(a, "=")
			explicit = true
		default:
			rest = append(rest, a)
		}
	}
	if !explicit {
		path = defaultEnvFile(cmd)
		if path == "" {
			return rest, nil
		}
		if _, err := os.Stat(path); err != nil {
			return rest, nil
		}
	}
	if _, err := envfile.Load(path); err != nil {
		return nil, fmt.Errorf("the settings file can't be read: %w", err)
	}
	return rest, nil
}

// defaultEnvFile is the Windows installer's hub.env, for the commands that
// work on that Hub; "" elsewhere. Never for the desktop app's engine or its
// built-in Hub, which may run on the same computer.
func defaultEnvFile(cmd string) string {
	base := winsvc.BaseDir()
	if base == "" || os.Getenv("POSTERN_EXIT_ON_STDIN_CLOSE") == "1" {
		return ""
	}
	switch cmd {
	case "engine", "version", "help", "updater":
		return ""
	}
	return filepath.Join(base, "hub.env")
}

// openLogFile sends the log to POSTERN_LOG_FILE (or def) for the commands
// that run for long.
func openLogFile(cmd, def string) error {
	if cmd != "serve" && cmd != "update-apply" {
		return nil
	}
	path := envx.Get("POSTERN_LOG_FILE")
	if path == "" {
		path = def
	}
	if path == "" {
		return nil
	}
	w, err := logfile.Open(path, 20<<20, 3)
	if err != nil {
		return fmt.Errorf("the log file can't be opened: %w", err)
	}
	logfile.Output = w
	return nil
}

// runService runs cmd as the PosternHub service (serve) or the
// PosternHubUpdate service (update-apply). The log goes to
// %ProgramData%\Postern\Hub\logs.
func runService(cmd string, args []string) error {
	name, logName := winsvc.HubService, "hub.log"
	switch cmd {
	case "serve":
	case "update-apply":
		name, logName = winsvc.UpdateService, "update.log"
	default:
		return fmt.Errorf("%s doesn't run as a Windows service", cmd)
	}
	logs := filepath.Join(winsvc.BaseDir(), "logs")
	if err := openLogFile(cmd, filepath.Join(logs, logName)); err != nil {
		return err
	}
	_ = winsvc.RedirectStderr(filepath.Join(logs, strings.TrimSuffix(logName, ".log")+"-crash.log"))
	return winsvc.Run(name, func(ctx context.Context) error {
		err := run(ctx, cmd, args)
		if err != nil {
			fmt.Fprintln(logfile.Output, "error:", err)
		}
		return err
	})
}

func run(ctx context.Context, cmd string, args []string) error {
	switch cmd {
	case "version":
		fmt.Println(version.String())
		return nil
	case "help":
		fmt.Print(usage)
		return nil
	case "updater":
		// The compose updater: holds the Docker socket, recreates the Hub.
		return updates.RunUpdater(ctx, os.Getenv, slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	case "update-apply":
		// The systemd install's root helper (postern-hub-update.service).
		log := slog.New(slog.NewTextHandler(logfile.Output, nil))
		h, err := updates.HelperFromFlags(args, version.Version, log)
		if err != nil {
			return err
		}
		return h.Run(ctx)
	}
	for _, a := range args {
		if a == "-h" || a == "--help" {
			fmt.Print(usage)
			return nil
		}
	}
	cfg, rest, err := config.Load(args)
	if err != nil {
		return err
	}
	if cmd == "engine" {
		// Client-mode mail engine for desktop apps (docs/dev/DIRECT-MODE.md §9).
		return clientmode.Run(ctx, cfg, rest)
	}
	if cmd == "import-mailmanager" {
		return app.ImportMailManager(ctx, cfg, rest, os.Stdout)
	}
	if cmd == "serve" {
		if len(rest) > 0 {
			return fmt.Errorf("unexpected arguments: %v", rest)
		}
		return app.Run(ctx, cfg)
	}
	return platform.CLI(ctx, cfg, cmd, rest)
}
