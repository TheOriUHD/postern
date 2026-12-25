package plus

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Doctor checks the configuration and the server and prints one line per
// check. It returns the exit code: 1 when something must be fixed.
func Doctor(w io.Writer) int {
	failed := false
	line := func(state, msg string, a ...any) {
		if state == "FAIL" {
			failed = true
		}
		fmt.Fprintf(w, "%-5s %s\n", state, fmt.Sprintf(msg, a...))
	}
	cfg, err := LoadConfig()
	if err != nil {
		line("FAIL", "configuration: %v", err)
		return 1
	}
	line("OK", "configuration loaded (%s, %s)", cfg.Env, cfg.URL)
	if cfg.Env == "production" && !strings.HasPrefix(cfg.URL, "https://") {
		line("FAIL", "POSTERN_PLUS_URL must use https in production")
	}
	if st, err := os.Stat(cfg.DataDir); err != nil {
		line("WARN", "data folder %s doesn't exist yet (created on start)", cfg.DataDir)
	} else if st.Mode().Perm()&0o077 != 0 {
		line("WARN", "data folder %s is readable by others (%v); use 0700", cfg.DataDir, st.Mode().Perm())
	} else {
		line("OK", "data folder %s", cfg.DataDir)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "plus.key")); err == nil {
		line("OK", "master key present; back up %s", filepath.Join(cfg.DataDir, "plus.key"))
	} else {
		line("WARN", "no master key yet; it's created on the first start. Back it up afterwards.")
	}
	if cfg.WebDir == "" {
		line("WARN", "POSTERN_PLUS_WEB_DIR is empty: the portal isn't served")
	} else if _, err := os.Stat(filepath.Join(cfg.WebDir, "index.html")); err != nil {
		line("FAIL", "the portal isn't built: %s/index.html is missing", cfg.WebDir)
	} else {
		line("OK", "portal at %s", cfg.WebDir)
	}
	switch cfg.Mailer {
	case "log":
		line("WARN", "POSTERN_PLUS_MAILER=log: emails are only logged")
	default:
		line("OK", "mailer %s, from %s and %s", cfg.Mailer, cfg.FromNoReply, cfg.FromBilling)
	}
	switch {
	case cfg.billingIgnored:
		line("WARN", "POSTERN_PLUS_BILLING=fake is ignored in production; set it to off")
	case cfg.Free():
		line("OK", "billing off: everything is free")
	default:
		line("WARN", "fake payment provider: test cards only, nobody is charged")
	}
	line("OK", "sign-up is invite-only (postern-plus access-code add)")
	if len(cfg.BetaCodes) > 0 {
		line("WARN", "POSTERN_PLUS_BETA_CODES are reusable without limit; prefer access-code add")
	}
	if cfg.GoogleClientID == "" {
		line("WARN", "POSTERN_GOOGLE_CLIENT_ID is empty: Gmail accounts can't be added with Google sign-in")
	}
	if cfg.MicrosoftID == "" {
		line("WARN", "POSTERN_MICROSOFT_CLIENT_ID is empty: Outlook accounts can't be added with Microsoft sign-in")
	} else if cfg.MicrosoftSecret == "" {
		line("WARN", "POSTERN_MICROSOFT_CLIENT_SECRET is empty: Microsoft rejects the sign-in (AADSTS70002) unless the redirect is registered under Mobile and desktop applications")
	}
	switch cfg.Provisioner {
	case "local":
		if p, err := exec.LookPath(cfg.HubBin); err != nil {
			line("FAIL", "Hub binary %q not found (POSTERN_PLUS_HUB_BIN)", cfg.HubBin)
		} else {
			line("OK", "local provisioner, Hub binary %s", p)
		}
	case "systemd":
		if _, err := exec.LookPath("systemctl"); err != nil {
			line("FAIL", "systemctl not found")
		}
		for _, f := range []string{"/etc/systemd/system/postern-hub@.service", "/etc/polkit-1/rules.d/50-postern-plus.rules"} {
			if _, err := os.Stat(f); err != nil {
				line("FAIL", "%s is missing (run deploy/plus/install.sh)", f)
			}
		}
		for _, d := range []string{cfg.HubEnvDir} {
			if err := writable(d); err != nil {
				line("FAIL", "%s isn't writable for this user: %v", d, err)
			} else {
				line("OK", "%s writable", d)
			}
		}
		if _, err := exec.LookPath("/usr/local/bin/postern-hub"); err != nil {
			line("FAIL", "/usr/local/bin/postern-hub is missing")
		}
		line("OK", "Hubs at https://<id>.%s", cfg.HubDomain)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	host, port, _ := net.SplitHostPort(cfg.Listen)
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if resp, err := http.DefaultClient.Do(req); err != nil {
		line("WARN", "the service isn't answering on %s (not running?)", cfg.Listen)
	} else {
		resp.Body.Close()
		if resp.StatusCode == 200 {
			line("OK", "the service answers on %s", cfg.Listen)
		} else {
			line("FAIL", "the service answers %d on /healthz", resp.StatusCode)
		}
	}
	if failed {
		return 1
	}
	return 0
}

func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}
