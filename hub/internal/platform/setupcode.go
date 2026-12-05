package platform

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"postern/hub/internal/config"
	"postern/hub/internal/ids"
)

// First-run setup code (hub-security audit HS-05). Until the first admin
// exists, POST /api/v1/setup from anywhere but this machine needs a one-time
// code. The Hub writes it to <DataDir>/setup-code and logs it on start;
// `postern-hub setup-code` and `postern-hub doctor` show it. It is deleted
// once setup is done.

const setupCodeFile = "setup-code"

func setupCodePath(cfg *config.Config) string { return filepath.Join(cfg.DataDir, setupCodeFile) }

// normalizeSetupCode uppercases and drops everything but letters and digits,
// so "k7qf 2m9x-abcd" matches "K7QF-2M9X-ABCD".
func normalizeSetupCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// readSetupCode returns the current setup code ("" when there is none).
func readSetupCode(cfg *config.Config) string {
	b, err := os.ReadFile(setupCodePath(cfg))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// ensureSetupCode returns the setup code, creating it when missing.
func ensureSetupCode(cfg *config.Config) (string, error) {
	if c := readSetupCode(cfg); c != "" {
		return c, nil
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return "", err
	}
	code := ids.HumanCode() + "-" + ids.HumanCode()[:4] // ~60 bits, e.g. K7QF-2M9X-H4TC
	f, err := os.OpenFile(setupCodePath(cfg), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		if c := readSetupCode(cfg); c != "" {
			return c, nil // created concurrently (CLI next to a starting Hub)
		}
		return "", errors.New("setup code file is empty: delete " + setupCodePath(cfg) + " and try again")
	}
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(code + "\n"); err != nil {
		f.Close()
		return "", err
	}
	return code, f.Close()
}

func removeSetupCode(cfg *config.Config) {
	_ = os.Remove(setupCodePath(cfg)) // a leftover is harmless: it only works while the Hub has no users
}

// announceSetupCode logs the setup code on start while the Hub has no
// users, and removes a stale one otherwise.
func (p *Platform) announceSetupCode(ctx context.Context) {
	n, err := countUsers(ctx, p.d.Store.R)
	if err != nil {
		return
	}
	if n > 0 {
		removeSetupCode(p.cfg)
		return
	}
	code, err := ensureSetupCode(p.cfg)
	if err != nil {
		p.log.Error("cannot create the first-run setup code", "err", err)
		return
	}
	p.log.Warn(fmt.Sprintf("This Hub is not set up yet. Open it in a browser and enter the setup code %s (also shown by 'postern-hub setup-code').", code),
		"setup_code", code)
}

// setupFromThisMachine reports whether r comes straight from this machine:
// a loopback peer with no proxy forwarding headers (a reverse proxy on the
// same host always adds them, so its requests do not count).
func (p *Platform) setupFromThisMachine(r *http.Request) bool {
	if r == nil {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	for _, h := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded", "CF-Connecting-IP", "True-Client-IP"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	if p.cfg.ClientIPHeader != "" && r.Header.Get(p.cfg.ClientIPHeader) != "" {
		return false
	}
	return true
}

// checkSetupCode verifies the setup code for requests not from this machine.
func (p *Platform) checkSetupCode(r *http.Request, given string) bool {
	if p.setupFromThisMachine(r) {
		return true
	}
	want := normalizeSetupCode(readSetupCode(p.cfg))
	got := normalizeSetupCode(given)
	return want != "" && got != "" && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// hubUserCount counts the users without migrating or locking anything
// (-1 when there is no database yet).
func hubUserCount(ctx context.Context, cfg *config.Config) (int, error) {
	if _, err := os.Stat(cfg.DBPath()); errors.Is(err, fs.ErrNotExist) {
		return -1, nil
	}
	db, err := sql.Open("sqlite", "file:"+cfg.DBPath()+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return -1, nil
		}
		return 0, err
	}
	return n, nil
}

// cliSetupCode prints the first-run setup code (creating it if needed).
func cliSetupCode(ctx context.Context, cfg *config.Config, args []string) error {
	if err := parseFlags(newFlagSet("setup-code"), args); err != nil {
		return err
	}
	n, err := hubUserCount(ctx, cfg)
	if err != nil {
		return err
	}
	if n > 0 {
		removeSetupCode(cfg)
		fmt.Fprintln(cliOut, "This Hub is already set up: no setup code is needed. Sign in, or create users with 'postern-hub admin create-user'.")
		return nil
	}
	code, err := ensureSetupCode(cfg)
	if err != nil {
		return err
	}
	fmt.Fprintln(cliOut, code)
	fmt.Fprintln(cliErr, "Enter this code on your Hub's setup page to create the administrator account.")
	return nil
}
