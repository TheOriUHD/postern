// Package plus is the Postern+ service: the customer portal's API, accounts,
// the OIDC provider for hosted Hubs, plans and billing, provisioning of one
// Hub per customer, transactional email and the operator console
// (docs/dev/plus/ARCHITECTURE.md, API.md, RUNBOOK.md).
package plus

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"postern/hub/internal/config"
)

// Config is the service configuration (environment variables, see
// deploy/plus/plus.env.example).
type Config struct {
	Env        string // POSTERN_PLUS_ENV: development | staging | production
	Listen     string // POSTERN_PLUS_LISTEN (default 127.0.0.1:8790)
	URL        string // POSTERN_PLUS_URL: the portal, e.g. https://plus.posternmail.app
	DataDir    string // POSTERN_PLUS_DATA_DIR (default ./data/plus)
	WebDir     string // POSTERN_PLUS_WEB_DIR: the built portal (apps/plus/dist)
	LogLevel   string // POSTERN_PLUS_LOG_LEVEL
	TrustProxy bool   // POSTERN_PLUS_TRUST_PROXY: behind Caddy, honour X-Forwarded-*
	// CookieDomain (POSTERN_PLUS_COOKIE_DOMAIN): Domain of the hint cookie
	// the website reads, e.g. ".posternmail.app"; empty = host only.
	CookieDomain string
	// ExtraOrigins (POSTERN_PLUS_EXTRA_ORIGINS): more origins accepted by the
	// CSRF check (the Vite dev server, http://localhost:5190).
	ExtraOrigins []string

	HubDomain string // POSTERN_PLUS_HUB_DOMAIN: hubs live at <id>.<HubDomain> (systemd)
	// WebmailURL (POSTERN_PLUS_WEBMAIL_URL, e.g. https://webmail.posternmail.app): one address
	// for every customer's web app. The service signs the browser in with the Postern+ account
	// and forwards it to that account's Hub. Empty: customers use their Hub's own address.
	WebmailURL string
	SiteURL    string // POSTERN_PLUS_SITE_URL: the public website

	Beta      bool     // POSTERN_PLUS_BETA: coupon BETA applies at checkout (sign-up always needs an access code)
	BetaCodes []string // POSTERN_PLUS_BETA_CODES: comma-separated codes (also in the ops console)

	Provisioner string // POSTERN_PLUS_PROVISIONER: local | systemd
	HubBin      string // POSTERN_PLUS_HUB_BIN: the postern-hub binary (local)
	HubsDir     string // POSTERN_PLUS_HUBS_DIR: Hub data folders (local; systemd uses /var/lib/postern-hubs)
	HubEnvDir   string // POSTERN_PLUS_HUB_ENV_DIR: per-Hub env files (systemd)
	SocketDir   string // POSTERN_PLUS_SOCKET_DIR: Hub sockets (systemd, /run/postern-hubs)
	LocalPorts  [2]int // POSTERN_PLUS_LOCAL_PORTS: "8800-8899" (local)
	LocalHost   string // POSTERN_PLUS_LOCAL_HOST: host name of local Hubs (default localhost)
	HubRelayURL string // POSTERN_PLUS_HUB_RELAY_URL: push relay for the Hubs (default the official one)
	HubWebDir   string // POSTERN_PLUS_HUB_WEB_DIR: web app folder for the Hubs (development)

	Mailer       string // POSTERN_PLUS_MAILER: log | smtp | cloudflare
	FromNoReply  string // POSTERN_PLUS_FROM_NOREPLY (no-reply@posternmail.app)
	FromBilling  string // POSTERN_PLUS_FROM_BILLING (billing@posternmail.app)
	ReplyTo      string // POSTERN_PLUS_REPLY_TO (plus@posternmail.app)
	SMTPHost     string // POSTERN_PLUS_SMTP_HOST
	SMTPPort     int    // POSTERN_PLUS_SMTP_PORT (587; 465 = implicit TLS)
	SMTPUser     string // POSTERN_PLUS_SMTP_USER
	SMTPPassword string // POSTERN_PLUS_SMTP_PASSWORD
	CFAccountID  string // POSTERN_PLUS_CF_ACCOUNT_ID (Cloudflare Email Service)
	CFToken      string // POSTERN_PLUS_CF_EMAIL_TOKEN

	Billing         string // POSTERN_PLUS_BILLING: off (default, everything free) | fake (test provider, never in production)
	billingIgnored  bool   // fake was asked for in production
	WebhookSecret   string // POSTERN_PLUS_WEBHOOK_SECRET (generated and stored when empty)
	WebhookURL      string // POSTERN_PLUS_WEBHOOK_URL: where the fake provider delivers (default the service itself)
	GoogleClientID  string // POSTERN_GOOGLE_CLIENT_ID: passed to every Hub
	GoogleSecret    string // POSTERN_GOOGLE_CLIENT_SECRET
	MicrosoftID     string // POSTERN_MICROSOFT_CLIENT_ID
	MicrosoftSecret string // POSTERN_MICROSOFT_CLIENT_SECRET

	TurnstileSiteKey string // POSTERN_PLUS_TURNSTILE_SITE_KEY
	TurnstileSecret  string // POSTERN_PLUS_TURNSTILE_SECRET

	Downloads map[string]string // POSTERN_PLUS_DOWNLOAD_<IOS|MAC|WINDOWS|ANDROID|LINUX>
	Legal     map[string]string // POSTERN_PLUS_LEGAL_<IMPRINT|PRIVACY>[_DE]
}

// Dev reports development mode (relaxed cookies, dev endpoints, no 2FA rule for operators).
func (c *Config) Dev() bool { return c.Env == "development" }

// LoadConfig reads the environment.
func LoadConfig() (*Config, error) {
	c := &Config{
		Env:              env("POSTERN_PLUS_ENV", "development"),
		Listen:           env("POSTERN_PLUS_LISTEN", "127.0.0.1:8790"),
		URL:              strings.TrimRight(env("POSTERN_PLUS_URL", "http://localhost:8790"), "/"),
		DataDir:          env("POSTERN_PLUS_DATA_DIR", "./data/plus"),
		WebDir:           env("POSTERN_PLUS_WEB_DIR", ""),
		LogLevel:         env("POSTERN_PLUS_LOG_LEVEL", "info"),
		TrustProxy:       envBool("POSTERN_PLUS_TRUST_PROXY"),
		CookieDomain:     env("POSTERN_PLUS_COOKIE_DOMAIN", ""),
		HubDomain:        env("POSTERN_PLUS_HUB_DOMAIN", "hub.posternmail.app"),
		WebmailURL:       strings.TrimRight(env("POSTERN_PLUS_WEBMAIL_URL", ""), "/"),
		SiteURL:          strings.TrimRight(env("POSTERN_PLUS_SITE_URL", "https://posternmail.app"), "/"),
		Beta:             envBool("POSTERN_PLUS_BETA"),
		Provisioner:      env("POSTERN_PLUS_PROVISIONER", "local"),
		HubBin:           env("POSTERN_PLUS_HUB_BIN", "postern-hub"),
		HubsDir:          env("POSTERN_PLUS_HUBS_DIR", ""),
		HubEnvDir:        env("POSTERN_PLUS_HUB_ENV_DIR", "/etc/postern-plus/hubs"),
		SocketDir:        env("POSTERN_PLUS_SOCKET_DIR", "/run/postern-hubs"),
		LocalHost:        env("POSTERN_PLUS_LOCAL_HOST", "localhost"),
		HubRelayURL:      env("POSTERN_PLUS_HUB_RELAY_URL", config.DefaultRelayURL),
		HubWebDir:        env("POSTERN_PLUS_HUB_WEB_DIR", ""),
		Mailer:           env("POSTERN_PLUS_MAILER", "log"),
		FromNoReply:      env("POSTERN_PLUS_FROM_NOREPLY", "no-reply@posternmail.app"),
		FromBilling:      env("POSTERN_PLUS_FROM_BILLING", "billing@posternmail.app"),
		ReplyTo:          env("POSTERN_PLUS_REPLY_TO", "plus@posternmail.app"),
		SMTPHost:         env("POSTERN_PLUS_SMTP_HOST", ""),
		SMTPUser:         env("POSTERN_PLUS_SMTP_USER", ""),
		SMTPPassword:     env("POSTERN_PLUS_SMTP_PASSWORD", ""),
		CFAccountID:      env("POSTERN_PLUS_CF_ACCOUNT_ID", ""),
		CFToken:          env("POSTERN_PLUS_CF_EMAIL_TOKEN", ""),
		Billing:          env("POSTERN_PLUS_BILLING", "off"),
		WebhookSecret:    env("POSTERN_PLUS_WEBHOOK_SECRET", ""),
		WebhookURL:       env("POSTERN_PLUS_WEBHOOK_URL", ""),
		GoogleClientID:   env("POSTERN_GOOGLE_CLIENT_ID", ""),
		GoogleSecret:     env("POSTERN_GOOGLE_CLIENT_SECRET", ""),
		MicrosoftID:      env("POSTERN_MICROSOFT_CLIENT_ID", ""),
		MicrosoftSecret:  env("POSTERN_MICROSOFT_CLIENT_SECRET", ""),
		TurnstileSiteKey: env("POSTERN_PLUS_TURNSTILE_SITE_KEY", ""),
		TurnstileSecret:  env("POSTERN_PLUS_TURNSTILE_SECRET", ""),
		Downloads:        map[string]string{},
		Legal:            map[string]string{},
	}
	for _, o := range strings.Split(env("POSTERN_PLUS_EXTRA_ORIGINS", ""), ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			c.ExtraOrigins = append(c.ExtraOrigins, o)
		}
	}
	for _, b := range strings.Split(env("POSTERN_PLUS_BETA_CODES", ""), ",") {
		if b = strings.TrimSpace(b); b != "" {
			c.BetaCodes = append(c.BetaCodes, normalizeCode(b))
		}
	}
	var err error
	if c.SMTPPort, err = strconv.Atoi(env("POSTERN_PLUS_SMTP_PORT", "587")); err != nil {
		return nil, fmt.Errorf("POSTERN_PLUS_SMTP_PORT: %w", err)
	}
	ports := env("POSTERN_PLUS_LOCAL_PORTS", "8800-8899")
	lo, hi, ok := strings.Cut(ports, "-")
	if c.LocalPorts[0], err = strconv.Atoi(lo); err != nil || !ok {
		return nil, fmt.Errorf("POSTERN_PLUS_LOCAL_PORTS must look like 8800-8899")
	}
	if c.LocalPorts[1], err = strconv.Atoi(hi); err != nil || c.LocalPorts[1] < c.LocalPorts[0] {
		return nil, fmt.Errorf("POSTERN_PLUS_LOCAL_PORTS must look like 8800-8899")
	}
	defaults := map[string]string{
		"ios":     "https://apps.apple.com/app/id6843372124",
		"mac":     c.SiteURL + "/download#mac",
		"windows": c.SiteURL + "/download#windows",
		"android": c.SiteURL + "/download#android",
		"linux":   c.SiteURL + "/download#linux",
	}
	for k, def := range defaults {
		c.Downloads[k] = env("POSTERN_PLUS_DOWNLOAD_"+strings.ToUpper(k), def)
	}
	// The website's legal pages, per language (there is no terms page).
	for _, l := range [][3]string{
		{"imprint", "IMPRINT", "/imprint/"}, {"privacy", "PRIVACY", "/privacy/"},
		{"imprintDe", "IMPRINT_DE", "/de/impressum/"}, {"privacyDe", "PRIVACY_DE", "/de/privacy/"},
	} {
		c.Legal[l[0]] = env("POSTERN_PLUS_LEGAL_"+l[1], c.SiteURL+l[2])
	}
	return c, c.finalize()
}

func (c *Config) finalize() error {
	switch c.Env {
	case "development", "staging", "production":
	default:
		return fmt.Errorf("POSTERN_PLUS_ENV must be development, staging or production")
	}
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("POSTERN_PLUS_URL must be an absolute URL, got %q", c.URL)
	}
	if !c.Dev() && u.Scheme != "https" {
		return fmt.Errorf("POSTERN_PLUS_URL must use https outside development")
	}
	if c.Dev() && !localHost(u.Hostname()) {
		return fmt.Errorf("POSTERN_PLUS_ENV=development is only for a local address; set staging or production for %s", u.Hostname())
	}
	if c.WebmailURL != "" {
		w, err := url.Parse(c.WebmailURL)
		if err != nil || (w.Scheme != "http" && w.Scheme != "https") || w.Host == "" || (w.Path != "" && w.Path != "/") {
			return fmt.Errorf("POSTERN_PLUS_WEBMAIL_URL must be an origin like https://webmail.posternmail.app, got %q", c.WebmailURL)
		}
		if !c.Dev() && w.Scheme != "https" {
			return fmt.Errorf("POSTERN_PLUS_WEBMAIL_URL must use https outside development")
		}
		if strings.EqualFold(w.Host, u.Host) {
			return fmt.Errorf("POSTERN_PLUS_WEBMAIL_URL needs its own host name, not the portal's")
		}
		c.WebmailURL = w.Scheme + "://" + strings.ToLower(w.Host)
	}
	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return err
	}
	c.DataDir = abs
	if c.HubsDir == "" {
		c.HubsDir = filepath.Join(c.DataDir, "hubs")
	}
	if c.WebDir != "" {
		if c.WebDir, err = filepath.Abs(c.WebDir); err != nil {
			return err
		}
	}
	switch c.Provisioner {
	case "local", "systemd":
	default:
		return fmt.Errorf("POSTERN_PLUS_PROVISIONER must be local or systemd")
	}
	switch c.Mailer {
	case "log":
		if !c.Dev() && c.Env == "production" {
			return fmt.Errorf("POSTERN_PLUS_MAILER=log is for development and staging only")
		}
	case "smtp":
		if c.SMTPHost == "" {
			return fmt.Errorf("POSTERN_PLUS_SMTP_HOST is required with POSTERN_PLUS_MAILER=smtp")
		}
	case "cloudflare":
		if c.CFAccountID == "" || c.CFToken == "" {
			return fmt.Errorf("POSTERN_PLUS_CF_ACCOUNT_ID and POSTERN_PLUS_CF_EMAIL_TOKEN are required with POSTERN_PLUS_MAILER=cloudflare")
		}
	default:
		return fmt.Errorf("POSTERN_PLUS_MAILER must be log, smtp or cloudflare")
	}
	switch c.Billing {
	case "", "off":
		c.Billing = "off"
	case "fake":
		// The test provider "charges" anyone who types a test card: never in production.
		if c.Env == "production" {
			c.Billing, c.billingIgnored = "off", true
		}
	default:
		return fmt.Errorf("POSTERN_PLUS_BILLING must be off or fake (no real provider exists yet)")
	}
	if (c.TurnstileSiteKey == "") != (c.TurnstileSecret == "") {
		return fmt.Errorf("POSTERN_PLUS_TURNSTILE_SITE_KEY and _SECRET must be set together")
	}
	return nil
}

// Free reports that nothing is sold: no checkout, trial or invoice, and no
// account is ever limited or deleted for not paying.
func (c *Config) Free() bool { return c.Billing != "fake" }

func localHost(h string) bool {
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".test")
}

// Secure reports whether cookies should be Secure.
func (c *Config) Secure() bool { return strings.HasPrefix(c.URL, "https://") }

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return def
}

func envBool(key string) bool {
	switch strings.ToLower(env(key, "")) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func normalizeCode(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}
