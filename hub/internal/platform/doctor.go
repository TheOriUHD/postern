package platform

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"postern/hub/internal/config"
	"postern/hub/internal/edge"
	"postern/hub/internal/envx"
	"postern/hub/internal/fsperm"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
	"postern/hub/internal/version"
)

type doctor struct {
	out          io.Writer
	fails, warns int
}

func (d *doctor) ok(f string, a ...any)   { fmt.Fprintf(d.out, "✓ "+f+"\n", a...) }
func (d *doctor) warn(f string, a ...any) { d.warns++; fmt.Fprintf(d.out, "! "+f+"\n", a...) }
func (d *doctor) fail(f string, a ...any) { d.fails++; fmt.Fprintf(d.out, "✗ "+f+"\n", a...) }
func (d *doctor) note(f string, a ...any) { fmt.Fprintf(d.out, "  "+f+"\n", a...) }
func (d *doctor) section(name string)     { fmt.Fprintf(d.out, "\n%s\n", name) }

func cliDoctor(ctx context.Context, cfg *config.Config, args []string) error {
	if err := parseFlags(newFlagSet("doctor"), args); err != nil {
		return err
	}
	d := &doctor{out: cliOut}
	fmt.Fprintln(d.out, version.String())
	for _, k := range envx.Shadowed() {
		d.warn("%s is ignored: %s%s is set too, with another value (rename the old MC_* lines in your env file)", k, envx.Prefix, strings.TrimPrefix(k, envx.LegacyPrefix))
	}
	d.checkDataDir(cfg)
	db := d.checkDatabase(ctx, cfg)
	d.checkKeyFile(ctx, cfg, db)
	d.checkSetup(ctx, cfg, db)
	if db != nil {
		db.Close()
	}
	d.checkNetwork(ctx, cfg)
	d.checkProviders(ctx, cfg)
	d.checkBackups(cfg)
	fmt.Fprintln(d.out)
	switch {
	case d.fails > 0:
		fmt.Fprintf(d.out, "%d problem(s), %d warning(s).\n", d.fails, d.warns)
		return fmt.Errorf("doctor found %d problem(s)", d.fails)
	case d.warns > 0:
		fmt.Fprintf(d.out, "No problems, %d warning(s).\n", d.warns)
	default:
		fmt.Fprintln(d.out, "Everything looks good.")
	}
	return nil
}

func (d *doctor) checkDataDir(cfg *config.Config) {
	d.section("Data directory")
	fi, err := os.Stat(cfg.DataDir)
	if err != nil {
		d.warn("%s does not exist yet (the Hub creates it on first start)", cfg.DataDir)
		return
	}
	if !fi.IsDir() {
		d.fail("%s is not a directory", cfg.DataDir)
		return
	}
	if private, desc, err := fsperm.Check(cfg.DataDir); err != nil {
		d.warn("can't read the permissions of %s: %v", cfg.DataDir, err)
	} else if !private {
		d.warn("%s is accessible by other users (%s); %s", cfg.DataDir, desc, fsperm.Fix(cfg.DataDir, true))
	} else {
		d.ok("%s (%s)", cfg.DataDir, desc)
	}
	probe := filepath.Join(cfg.DataDir, ".doctor-write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		d.fail("cannot write to %s: %v", cfg.DataDir, err)
	} else {
		os.Remove(probe)
	}
	if dataDirLocked(cfg.DataDir) {
		d.note("A Hub is currently running on this data directory.")
	} else {
		d.note("No Hub is running on this data directory.")
	}
	free := freeDiskBytes(cfg.DataDir)
	switch {
	case free == 0:
		d.note("Free disk space: unknown on this platform")
	case free < 512<<20:
		d.fail("only %s of free disk space left", humanBytes(free))
	case free < 2<<30:
		d.warn("only %s of free disk space left", humanBytes(free))
	default:
		d.ok("%s of free disk space", humanBytes(free))
	}
}

// checkDatabase opens the database read-only (nothing is migrated) and
// returns the handle for further checks (nil if unavailable).
func (d *doctor) checkDatabase(ctx context.Context, cfg *config.Config) *sql.DB {
	d.section("Database")
	path := cfg.DBPath()
	fi, err := os.Stat(path)
	if err != nil {
		d.warn("no database at %s yet (created on first start)", path)
		return nil
	}
	if private, desc, err := fsperm.Check(path); err == nil && !private {
		d.warn("%s is readable by other users (%s); %s", path, desc, fsperm.Fix(path, false))
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		d.fail("cannot open %s: %v", path, err)
		return nil
	}
	var res string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&res); err != nil {
		d.fail("integrity check failed: %v", err)
	} else if res != "ok" {
		d.fail("integrity check reported damage: %s (restore a backup with 'hub restore')", res)
	} else {
		d.ok("%s (%s), integrity check passed", path, humanBytes(fi.Size()+fileSize(path+"-wal")))
	}
	applied, err := appliedMigrations(ctx, db)
	if err != nil {
		d.fail("cannot read schema migrations: %v", err)
		return db
	}
	pending, err := pendingMigrations(ctx, db, fi.Size(), applied)
	switch {
	case err != nil:
		d.note("%d schema migrations applied (pending check skipped: %v)", len(applied), err)
	case len(pending) > 0:
		d.warn("%d schema migration(s) pending: %s (applied automatically on next start, after an automatic backup)",
			len(pending), strings.Join(pending, ", "))
	default:
		d.ok("schema up to date (%d migrations)", len(applied))
	}
	return db
}

// pendingMigrations applies the embedded migrations to a temporary copy of
// the database and reports which ones the real database does not have yet.
func pendingMigrations(ctx context.Context, db *sql.DB, size int64, applied []string) ([]string, error) {
	if size > 512<<20 {
		return nil, errors.New("database larger than 512 MB")
	}
	tmp, err := os.MkdirTemp("", "hub-doctor-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	cp := filepath.Join(tmp, "copy.db")
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, cp); err != nil {
		return nil, err
	}
	st, err := store.Open(ctx, cp, "")
	if err != nil {
		return nil, err
	}
	defer st.Close()
	after, err := appliedMigrations(ctx, st.R)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, m := range applied {
		have[m] = true
	}
	var out []string
	for _, m := range after {
		if !have[m] {
			out = append(out, m)
		}
	}
	return out, nil
}

func (d *doctor) checkKeyFile(ctx context.Context, cfg *config.Config, db *sql.DB) {
	d.section("Master key")
	_, err := os.Stat(cfg.KeyFile)
	if err != nil {
		if db != nil {
			d.fail("key file %s is missing but a database exists: restore the key file from your backup", cfg.KeyFile)
		} else {
			d.warn("no key file at %s yet (created on first start)", cfg.KeyFile)
		}
		return
	}
	if private, desc, err := fsperm.Check(cfg.KeyFile); err == nil && !private {
		d.fail("%s is readable by other users (%s); %s", cfg.KeyFile, desc, fsperm.Fix(cfg.KeyFile, false))
	}
	sealed := isSealedKeyFile(cfg.KeyFile)
	if sealed && cfg.KeyPassphrase == "" {
		d.warn("%s is sealed; set POSTERN_KEY_PASSPHRASE to let doctor (and the Hub) unlock it", cfg.KeyFile)
		return
	}
	raw, err := os.ReadFile(cfg.KeyFile)
	if err != nil {
		d.fail("cannot read %s: %v", cfg.KeyFile, err)
		return
	}
	if _, err := vault.ParseKeyFile(strings.TrimSpace(string(raw)), cfg.KeyPassphrase); err != nil {
		d.fail("%s: %v", cfg.KeyFile, err)
		return
	}
	kind := "plain"
	if sealed {
		kind = "sealed"
	}
	matched := ""
	if db != nil {
		// Verify the key actually decrypts this Hub's secrets.
		var k, v string
		err := db.QueryRowContext(ctx, `SELECT key, value FROM kv WHERE key LIKE 'secret:%' LIMIT 1`).Scan(&k, &v)
		if err == nil {
			vlt, verr := vault.Open(cfg.KeyFile, cfg.KeyPassphrase, &store.Store{})
			blob, berr := decodeB64(v)
			if verr == nil && berr == nil {
				if _, oerr := vlt.OpenHub(blob, strings.TrimPrefix(k, kvSecretPrefix)); oerr != nil {
					d.fail("%s does not match this database (cannot decrypt %s): wrong key file?", cfg.KeyFile, k)
					return
				}
				matched = ", matches the database"
			}
		}
	}
	d.ok("%s (%s%s)", cfg.KeyFile, kind, matched)
	if rel, err := filepath.Rel(cfg.DataDir, cfg.KeyFile); err == nil && !strings.HasPrefix(rel, "..") {
		d.note("The key file lives in the data directory. Backups exclude it: keep a separate copy somewhere safe.")
	}
}

func httpGetJSON(ctx context.Context, rawURL string, dst any) (*http.Response, error) {
	return httpGetJSONWith(ctx, adminHTTPClient, rawURL, dst)
}

func httpGetJSONWith(ctx context.Context, client *http.Client, rawURL string, dst any) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return resp, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if dst != nil {
		if err := json.Unmarshal(body, dst); err != nil {
			return resp, fmt.Errorf("unexpected response: %w", err)
		}
	}
	return resp, nil
}

func (d *doctor) checkClock(resp *http.Response, what string) {
	if resp == nil {
		return
	}
	t, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return
	}
	if skew := time.Since(t); skew > time.Minute || skew < -time.Minute {
		d.warn("the system clock differs from %s by %s: TOTP codes and TLS may fail (enable NTP)", what, skew.Round(time.Second))
	}
}

func (d *doctor) checkNetwork(ctx context.Context, cfg *config.Config) {
	d.section("Network")
	if cfg.PublicURL == "" {
		d.warn("POSTERN_PUBLIC_URL is not set: invite and pairing links use whatever address a browser used, and passkeys only work on localhost")
	} else {
		u, _ := url.Parse(cfg.PublicURL)
		if u.Scheme != "https" && !isLocalHost(u.Hostname()) {
			d.warn("POSTERN_PUBLIC_URL is not HTTPS: passkeys and Google sign-in are unavailable")
		}
		var info struct {
			APIVersion int    `json:"apiVersion"`
			Version    string `json:"version"`
		}
		// Same path as the apps: with the access gateway's token (Cloudflare
		// Access), and a gateway sign-in redirect reported as such.
		client := &http.Client{Timeout: adminHTTPClient.Timeout,
			Transport: edge.Transport(adminHTTPClient.Transport, u.Host, cfg.EdgeHeaders)}
		resp, err := httpGetJSONWith(ctx, client, cfg.PublicURL+"/api/v1/info", &info)
		switch {
		case errors.Is(err, edge.ErrBlocked) && len(cfg.EdgeHeaders) == 0:
			d.warn("%s is behind an access gateway (Cloudflare Access) that turned this check away: set POSTERN_ACCESS_CLIENT_ID and POSTERN_ACCESS_CLIENT_SECRET to a service token in its policy, or the apps cannot reach the Hub", cfg.PublicURL)
		case errors.Is(err, edge.ErrBlocked):
			d.fail("Cloudflare Access in front of %s rejected the configured service token (POSTERN_ACCESS_CLIENT_ID): check that it is in the application's Service Auth policy and not expired or revoked; until then the apps cannot reach the Hub", cfg.PublicURL)
		case err != nil:
			d.fail("%s is not reachable from this machine: %v (is the Hub running? DNS / firewall / reverse proxy?)", cfg.PublicURL, err)
		case info.APIVersion != version.APIVersion:
			d.fail("%s answered, but not with a compatible Postern Hub (apiVersion %d)", cfg.PublicURL, info.APIVersion)
		case len(cfg.EdgeHeaders) > 0:
			d.ok("%s is reachable through Cloudflare Access with the apps' service token (Hub %s)", cfg.PublicURL, info.Version)
		default:
			d.ok("%s is reachable (Hub %s)", cfg.PublicURL, info.Version)
		}
		d.checkClock(resp, cfg.PublicURL)
		if u != nil && u.Scheme == "https" {
			d.checkRemoteCert(u)
		}
	}
	if cfg.TLS.CertFile != "" {
		d.checkCertFile(cfg.TLS.CertFile)
	}
	if cfg.TLS.Domain != "" {
		d.ok("automatic TLS (ACME) for %s", cfg.TLS.Domain)
	}
	if cfg.RelayURL == "" {
		d.note("Push relay disabled (POSTERN_RELAY_URL not set): mobile apps rely on background refresh or UnifiedPush.")
	} else if checkRelayHealth(ctx, cfg.RelayURL) {
		d.ok("push relay %s is healthy", cfg.RelayURL)
	} else {
		d.fail("push relay %s is unreachable", cfg.RelayURL)
	}
}

func (d *doctor) certExpiry(what string, cert *x509.Certificate) {
	left := time.Until(cert.NotAfter)
	switch {
	case left <= 0:
		d.fail("TLS certificate for %s expired on %s", what, cert.NotAfter.Format("2006-01-02"))
	case left < 14*24*time.Hour:
		d.warn("TLS certificate for %s expires in %d days (%s)", what, int(left.Hours()/24), cert.NotAfter.Format("2006-01-02"))
	default:
		d.ok("TLS certificate for %s valid until %s", what, cert.NotAfter.Format("2006-01-02"))
	}
}

func (d *doctor) checkRemoteCert(u *url.URL) {
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "443")
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 8 * time.Second}, "tcp", host, &tls.Config{ServerName: u.Hostname()})
	if err != nil {
		d.fail("TLS connection to %s failed: %v", host, err)
		return
	}
	defer conn.Close()
	if certs := conn.ConnectionState().PeerCertificates; len(certs) > 0 {
		d.certExpiry(u.Hostname(), certs[0])
	}
}

func (d *doctor) checkCertFile(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		d.fail("cannot read POSTERN_TLS_CERT %s: %v", path, err)
		return
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		d.fail("POSTERN_TLS_CERT %s is not a PEM certificate", path)
		return
	}
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		d.fail("POSTERN_TLS_CERT %s: %v", path, err)
		return
	}
	d.certExpiry(path, cert)
}

func (d *doctor) checkProviders(ctx context.Context, cfg *config.Config) {
	d.section("Sign-in & providers")
	switch {
	case cfg.Google.ClientID != "" && cfg.Google.ClientSecret != "":
		d.ok("Google OAuth client configured (POSTERN_GOOGLE_CLIENT_ID)")
	case cfg.Google.ClientID != "" || cfg.Google.ClientSecret != "":
		d.warn("POSTERN_GOOGLE_CLIENT_ID and POSTERN_GOOGLE_CLIENT_SECRET must be set together")
	default:
		d.note("Google OAuth not configured via environment (can also be set in the admin UI)")
	}
	if cfg.Microsoft.ClientID != "" {
		d.ok("Microsoft client configured (tenant %s)", cfg.Microsoft.Tenant)
	} else {
		d.note("Microsoft client not configured via environment (can also be set in the admin UI)")
	}
	o := cfg.OIDC
	switch {
	case o.Issuer == "" && o.ClientID == "" && o.ClientSecret == "":
		d.note("Single sign-on (OIDC) not configured")
	case o.Issuer == "" || o.ClientID == "":
		d.fail("OIDC is partially configured: POSTERN_OIDC_ISSUER and POSTERN_OIDC_CLIENT_ID are required")
	default:
		var disc struct {
			Issuer string `json:"issuer"`
		}
		if _, err := httpGetJSON(ctx, strings.TrimRight(o.Issuer, "/")+"/.well-known/openid-configuration", &disc); err != nil {
			d.fail("OIDC issuer %s is not reachable: %v", o.Issuer, err)
		} else {
			d.ok("OIDC issuer %s reachable (%q)", o.Issuer, o.Name)
		}
	}
}

func (d *doctor) checkBackups(cfg *config.Config) {
	d.section("Backups")
	if cfg.Backup.Interval <= 0 {
		d.warn("scheduled backups are disabled (POSTERN_BACKUP_INTERVAL=0)")
	} else {
		d.ok("scheduled backups every %s, keeping %d, in %s", cfg.Backup.Interval, cfg.Backup.Keep, cfg.Backup.Dir)
	}
	last, ok := lastBackupTime(cfg.Backup.Dir)
	switch {
	case !ok:
		d.note("No backups yet (run: hub backup)")
	case cfg.Backup.Interval > 0 && time.Since(last) > 2*cfg.Backup.Interval+time.Hour:
		d.warn("the newest backup is from %s", last.Format(time.RFC1123))
	default:
		d.ok("newest backup: %s", last.Format(time.RFC1123))
	}
}

// checkSetup shows the first-run setup code while the Hub has no users.
func (d *doctor) checkSetup(ctx context.Context, cfg *config.Config, db *sql.DB) {
	n := -1
	if db != nil {
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
			n = -1
		}
	}
	if n > 0 {
		return
	}
	d.section("Setup")
	if code := readSetupCode(cfg); code != "" {
		d.warn("this Hub is not set up yet: open it in a browser and enter the setup code %s", code)
	} else {
		d.warn("this Hub is not set up yet: run 'postern-hub setup-code' (or start the Hub) for the setup code")
	}
}
