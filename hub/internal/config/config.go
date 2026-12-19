// Package config loads Hub configuration from environment variables
// (POSTERN_*, with the legacy MC_* names as a fallback; see internal/envx)
// and a small set of global command-line flags. Flags win over env vars.
package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/edge"
	"postern/hub/internal/envx"
)

// Config is the complete Hub configuration. Every field is documented in
// docs/configuration.md; keep both in sync.
type Config struct {
	DataDir       string // POSTERN_DATA_DIR (default ./data)
	Listen        string // POSTERN_LISTEN (default :8080)
	PublicURL     string // POSTERN_PUBLIC_URL, no trailing slash. Empty = derive from requests.
	KeyFile       string // POSTERN_KEY_FILE (default <DataDir>/hub.key)
	KeyPassphrase string // POSTERN_KEY_PASSPHRASE: unlocks a sealed key file
	LogLevel      string // POSTERN_LOG_LEVEL: debug|info|warn|error
	LogFormat     string // POSTERN_LOG_FORMAT: text|json
	Dev           bool   // POSTERN_DEV: development mode
	TrustProxy    bool   // POSTERN_TRUST_PROXY: honor X-Forwarded-For / X-Forwarded-Proto
	// TrustedProxies (POSTERN_TRUSTED_PROXIES, comma-separated IPs or CIDRs):
	// the reverse proxies allowed to set the client IP. Forwarding headers
	// are honored only from these peers, and X-Forwarded-For is read from
	// the right, skipping them (default: loopback and private networks).
	TrustedProxies []netip.Prefix
	// ClientIPHeader (POSTERN_CLIENT_IP_HEADER): a header set by the proxy
	// that holds the client IP and wins over X-Forwarded-For, e.g.
	// CF-Connecting-IP behind Cloudflare / cloudflared. Empty = none.
	ClientIPHeader string
	WebDir         string // POSTERN_WEB_DIR: serve the web app from disk instead of the embedded copy

	TLS struct {
		Domain   string // POSTERN_TLS_DOMAIN: obtain a certificate automatically (ACME / Let's Encrypt)
		Email    string // POSTERN_TLS_EMAIL: ACME account contact
		CertFile string // POSTERN_TLS_CERT: static certificate (PEM)
		KeyFile  string // POSTERN_TLS_KEY: static private key (PEM)
	}

	RelayURL string // POSTERN_RELAY_URL: push relay for mobile notifications ("" = disabled)

	// Access holds a Cloudflare Access service token that protects the Hub's
	// public address. The Hub hands it to signed-in apps (pairing QR, app
	// sign-in), which send it on every request (internal/edge).
	Access struct {
		ClientID     string // POSTERN_ACCESS_CLIENT_ID
		ClientSecret string // POSTERN_ACCESS_CLIENT_SECRET
	}
	// EdgeHeaders are the gateway headers derived from Access (nil = none).
	EdgeHeaders map[string]string

	OIDC struct {
		Issuer       string // POSTERN_OIDC_ISSUER
		ClientID     string // POSTERN_OIDC_CLIENT_ID
		ClientSecret string // POSTERN_OIDC_CLIENT_SECRET
		Name         string // POSTERN_OIDC_NAME: button label, e.g. "Authentik"
		AutoRegister bool   // POSTERN_OIDC_AUTO_REGISTER: create accounts for new OIDC users
		// LinkByEmail (POSTERN_OIDC_LINK_BY_EMAIL): link an SSO identity to an
		// existing account with the same verified email on its first SSO
		// sign-in. Off by default: only accounts already linked to the
		// identity (or created by SSO) can sign in with it.
		LinkByEmail bool
	}

	Google struct {
		ClientID     string // POSTERN_GOOGLE_CLIENT_ID (can also be set in the admin UI)
		ClientSecret string // POSTERN_GOOGLE_CLIENT_SECRET
	}
	Microsoft struct {
		ClientID string // POSTERN_MICROSOFT_CLIENT_ID (can also be set in the admin UI)
		Tenant   string // POSTERN_MICROSOFT_TENANT (default "common")
	}

	Backup struct {
		Interval time.Duration // POSTERN_BACKUP_INTERVAL (default 24h, 0 disables)
		Keep     int           // POSTERN_BACKUP_KEEP (default 7)
		Dir      string        // POSTERN_BACKUP_DIR (default <DataDir>/backups)
	}

	MaxUploadMB   int // POSTERN_MAX_UPLOAD_MB (default 25)
	BodyCacheDays int // POSTERN_BODY_CACHE_DAYS: prefetch bodies newer than N days (default 30)
	BackfillDays  int // POSTERN_BACKFILL_DAYS: how far back to sync history, 0 = everything (default 0)
	// POSTERN_HUB_MAIL_COPY_DAYS: how long after a user's last web app use the Hub
	// keeps its full copy of their mail (default 30, minimum 1).
	HubMailCopyDays int
	// POSTERN_RULES_ALLOW_LAN: rule webhooks and alert channels may reach
	// private networks (10/8, 172.16/12, 192.168/16, 100.64/10, fc00::/7).
	// Loopback and link-local addresses stay blocked. Default off.
	RulesAllowLAN bool
	// POSTERN_ZERO_ACCESS: users may turn on an encryption password
	// (docs/dev/ZERO-ACCESS.md). On by default; POSTERN_ZERO_ACCESS=0 turns
	// the option off (accounts that already use it keep working).
	ZeroAccess bool
	// POSTERN_INDEX_LOCK: the mail index (mail.db) opens only with the
	// encryption password of one of the Hub's users, not with the master key
	// (hosted Hubs of one customer; docs/dev/ZERO-ACCESS.md, phase 3).
	IndexLock bool
}

// Load reads env vars, then consumes known global flags from args. It returns
// the remaining (unconsumed) arguments in their original order so subcommands
// can parse their own flags.
func Load(args []string) (*Config, []string, error) {
	c := &Config{}
	c.DataDir = env("POSTERN_DATA_DIR", "./data")
	c.Listen = env("POSTERN_LISTEN", ":8080")
	c.PublicURL = env("POSTERN_PUBLIC_URL", "")
	c.KeyFile = env("POSTERN_KEY_FILE", "")
	c.KeyPassphrase = env("POSTERN_KEY_PASSPHRASE", "")
	c.LogLevel = env("POSTERN_LOG_LEVEL", "info")
	c.LogFormat = env("POSTERN_LOG_FORMAT", "text")
	c.Dev = envBool("POSTERN_DEV")
	c.TrustProxy = envBool("POSTERN_TRUST_PROXY")
	c.WebDir = env("POSTERN_WEB_DIR", "")
	c.ClientIPHeader = env("POSTERN_CLIENT_IP_HEADER", "")
	c.TLS.Domain = env("POSTERN_TLS_DOMAIN", "")
	c.TLS.Email = env("POSTERN_TLS_EMAIL", "")
	c.TLS.CertFile = env("POSTERN_TLS_CERT", "")
	c.TLS.KeyFile = env("POSTERN_TLS_KEY", "")
	c.RelayURL = env("POSTERN_RELAY_URL", "")
	c.Access.ClientID = env("POSTERN_ACCESS_CLIENT_ID", "")
	c.Access.ClientSecret = env("POSTERN_ACCESS_CLIENT_SECRET", "")
	c.OIDC.Issuer = env("POSTERN_OIDC_ISSUER", "")
	c.OIDC.ClientID = env("POSTERN_OIDC_CLIENT_ID", "")
	c.OIDC.ClientSecret = env("POSTERN_OIDC_CLIENT_SECRET", "")
	c.OIDC.Name = env("POSTERN_OIDC_NAME", "Single sign-on")
	c.OIDC.AutoRegister = envBool("POSTERN_OIDC_AUTO_REGISTER")
	c.OIDC.LinkByEmail = envBool("POSTERN_OIDC_LINK_BY_EMAIL")
	c.Google.ClientID = env("POSTERN_GOOGLE_CLIENT_ID", "")
	c.Google.ClientSecret = env("POSTERN_GOOGLE_CLIENT_SECRET", "")
	c.Microsoft.ClientID = env("POSTERN_MICROSOFT_CLIENT_ID", "")
	c.Microsoft.Tenant = env("POSTERN_MICROSOFT_TENANT", "common")
	c.Backup.Dir = env("POSTERN_BACKUP_DIR", "")
	c.RulesAllowLAN = envBool("POSTERN_RULES_ALLOW_LAN")
	c.ZeroAccess = !envFalse("POSTERN_ZERO_ACCESS")
	c.IndexLock = envBool("POSTERN_INDEX_LOCK")

	var err error
	if c.TrustedProxies, err = ParseProxies(env("POSTERN_TRUSTED_PROXIES", DefaultTrustedProxies)); err != nil {
		return nil, nil, fmt.Errorf("POSTERN_TRUSTED_PROXIES: %w", err)
	}
	if c.Backup.Interval, err = envDuration("POSTERN_BACKUP_INTERVAL", 24*time.Hour); err != nil {
		return nil, nil, err
	}
	if c.Backup.Keep, err = envInt("POSTERN_BACKUP_KEEP", 7); err != nil {
		return nil, nil, err
	}
	if c.MaxUploadMB, err = envInt("POSTERN_MAX_UPLOAD_MB", 25); err != nil {
		return nil, nil, err
	}
	if c.BodyCacheDays, err = envInt("POSTERN_BODY_CACHE_DAYS", 30); err != nil {
		return nil, nil, err
	}
	if c.BackfillDays, err = envInt("POSTERN_BACKFILL_DAYS", 0); err != nil {
		return nil, nil, err
	}
	if c.HubMailCopyDays, err = envInt("POSTERN_HUB_MAIL_COPY_DAYS", 30); err != nil {
		return nil, nil, err
	}
	if c.HubMailCopyDays < 1 {
		return nil, nil, fmt.Errorf("POSTERN_HUB_MAIL_COPY_DAYS must be at least 1, got %d", c.HubMailCopyDays)
	}

	rest, err := c.consumeFlags(args)
	if err != nil {
		return nil, nil, err
	}
	if err := c.finalize(); err != nil {
		return nil, nil, err
	}
	return c, rest, nil
}

func (c *Config) consumeFlags(args []string) ([]string, error) {
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") {
			rest = append(rest, a)
			continue
		}
		var target *string
		switch name {
		case "data-dir":
			target = &c.DataDir
		case "listen":
			target = &c.Listen
		case "public-url":
			target = &c.PublicURL
		case "key-file":
			target = &c.KeyFile
		case "log-level":
			target = &c.LogLevel
		case "dev":
			c.Dev = !hasVal || val == "true" || val == "1"
			continue
		default:
			rest = append(rest, a)
			continue
		}
		if !hasVal {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag --%s needs a value", name)
			}
			i++
			val = args[i]
		}
		*target = val
	}
	return rest, nil
}

func (c *Config) finalize() error {
	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return fmt.Errorf("data dir: %w", err)
	}
	c.DataDir = abs
	if c.KeyFile == "" {
		c.KeyFile = filepath.Join(c.DataDir, "hub.key")
	}
	if c.Backup.Dir == "" {
		c.Backup.Dir = filepath.Join(c.DataDir, "backups")
	}
	c.PublicURL = strings.TrimRight(strings.TrimSpace(c.PublicURL), "/")
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("POSTERN_PUBLIC_URL must be an absolute http(s) URL, got %q", c.PublicURL)
		}
	}
	if c.Dev && c.LogLevel == "info" {
		c.LogLevel = "debug"
	}
	if (c.TLS.CertFile == "") != (c.TLS.KeyFile == "") {
		return fmt.Errorf("POSTERN_TLS_CERT and POSTERN_TLS_KEY must be set together")
	}
	if (c.Access.ClientID == "") != (c.Access.ClientSecret == "") {
		return fmt.Errorf("POSTERN_ACCESS_CLIENT_ID and POSTERN_ACCESS_CLIENT_SECRET must be set together")
	}
	c.EdgeHeaders = edge.CloudflareAccess(c.Access.ClientID, c.Access.ClientSecret)
	if err := edge.Valid(c.EdgeHeaders); err != nil {
		return fmt.Errorf("POSTERN_ACCESS_CLIENT_ID / POSTERN_ACCESS_CLIENT_SECRET: %w", err)
	}
	return nil
}

// DBPath is the SQLite database file.
func (c *Config) DBPath() string { return filepath.Join(c.DataDir, "hub.db") }

// BlobDir holds encrypted message bodies, attachments and uploads.
func (c *Config) BlobDir() string { return filepath.Join(c.DataDir, "blobs") }

// TLSEnabled reports whether the Hub terminates TLS itself.
func (c *Config) TLSEnabled() bool { return c.TLS.Domain != "" || c.TLS.CertFile != "" }

func env(key, def string) string {
	if v, ok := envx.Lookup(key); ok {
		return strings.TrimSpace(v)
	}
	return def
}

func envBool(key string) bool {
	v := strings.ToLower(env(key, ""))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

// envFalse: the variable is set to an explicit "off" value.
func envFalse(key string) bool {
	v := strings.ToLower(env(key, ""))
	return v == "0" || v == "false" || v == "no" || v == "off"
}

func envInt(key string, def int) (int, error) {
	v := env(key, "")
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}

func envDuration(key string, def time.Duration) (time.Duration, error) {
	v := env(key, "")
	if v == "" {
		return def, nil
	}
	if v == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}

// DefaultTrustedProxies are the proxies trusted when POSTERN_TRUSTED_PROXIES
// is not set: loopback and private networks (a proxy on the same host or in
// the same Docker network).
const DefaultTrustedProxies = "127.0.0.0/8,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7"

// ParseProxies parses a comma-separated list of IP addresses and CIDR prefixes.
func ParseProxies(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if strings.Contains(f, "/") {
			p, err := netip.ParsePrefix(f)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q", f)
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, fmt.Errorf("invalid IP address %q", f)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

// TrustedProxy reports whether ip is one of TrustedProxies.
func (c *Config) TrustedProxy(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range c.TrustedProxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
