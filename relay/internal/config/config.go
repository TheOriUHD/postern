// Package config loads the relay configuration from environment variables.
// Every variable is documented in docs/relay.md; keep both in sync.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config is the complete relay configuration.
type Config struct {
	Listen  string // RELAY_LISTEN (default :8090)
	DataDir string // RELAY_DATA_DIR (default ./relay-data): holds relay.db

	Registration       string // RELAY_REGISTRATION: open | closed (default open)
	MaxPushPerMinute   int    // RELAY_MAX_PUSH_PER_MINUTE: messages per Hub per minute (default 120)
	MaxRegisterPerHour int    // RELAY_MAX_REGISTER_PER_HOUR: registrations per client IP per hour (default 10)
	TrustProxy         bool   // RELAY_TRUST_PROXY: take the client IP from X-Forwarded-For
	ClientIPHeader     string // RELAY_CLIENT_IP_HEADER: a header the proxy sets to the client IP (CF-Connecting-IP behind Cloudflare); needs RELAY_TRUST_PROXY
	LogLevel           string // RELAY_LOG_LEVEL: debug | info | warn | error (default info)
	LogFormat          string // RELAY_LOG_FORMAT: json | text (default json)

	APNs struct {
		KeyFile string // APNS_KEY_FILE: .p8 auth key
		KeyID   string // APNS_KEY_ID
		TeamID  string // APNS_TEAM_ID
		Topic   string // APNS_TOPIC: iOS bundle id
		Sandbox bool   // APNS_SANDBOX: use api.sandbox.push.apple.com
	}
	FCM struct {
		CredentialsFile string // FCM_CREDENTIALS_FILE: service-account JSON
		ProjectID       string // FCM_PROJECT_ID (default: project_id from the credentials)
	}
}

// APNsEnabled reports whether APNs is configured.
func (c *Config) APNsEnabled() bool { return c.APNs.KeyFile != "" }

// FCMEnabled reports whether FCM is configured.
func (c *Config) FCMEnabled() bool { return c.FCM.CredentialsFile != "" }

// Load reads the configuration from the environment (lookup is os.LookupEnv
// when nil) and validates it.
func Load(lookup func(string) (string, bool)) (*Config, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	get := func(key, def string) string {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return def
	}
	getBool := func(key string) (bool, error) {
		switch strings.ToLower(get(key, "")) {
		case "", "0", "false", "no", "off":
			return false, nil
		case "1", "true", "yes", "on":
			return true, nil
		default:
			return false, fmt.Errorf("%s: expected true or false", key)
		}
	}
	getInt := func(key string, def int) (int, error) {
		v := get(key, "")
		if v == "" {
			return def, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%s: expected a positive integer, got %q", key, v)
		}
		return n, nil
	}

	c := &Config{}
	c.Listen = get("RELAY_LISTEN", ":8090")
	c.DataDir = get("RELAY_DATA_DIR", "./relay-data")
	c.Registration = strings.ToLower(get("RELAY_REGISTRATION", "open"))
	c.LogLevel = strings.ToLower(get("RELAY_LOG_LEVEL", "info"))
	c.LogFormat = strings.ToLower(get("RELAY_LOG_FORMAT", "json"))
	c.APNs.KeyFile = get("APNS_KEY_FILE", "")
	c.APNs.KeyID = get("APNS_KEY_ID", "")
	c.APNs.TeamID = get("APNS_TEAM_ID", "")
	c.APNs.Topic = get("APNS_TOPIC", "")
	c.FCM.CredentialsFile = get("FCM_CREDENTIALS_FILE", "")
	c.FCM.ProjectID = get("FCM_PROJECT_ID", "")
	c.ClientIPHeader = strings.TrimSpace(get("RELAY_CLIENT_IP_HEADER", ""))

	var err error
	if c.APNs.Sandbox, err = getBool("APNS_SANDBOX"); err != nil {
		return nil, err
	}
	if c.TrustProxy, err = getBool("RELAY_TRUST_PROXY"); err != nil {
		return nil, err
	}
	if c.MaxPushPerMinute, err = getInt("RELAY_MAX_PUSH_PER_MINUTE", 120); err != nil {
		return nil, err
	}
	if c.MaxRegisterPerHour, err = getInt("RELAY_MAX_REGISTER_PER_HOUR", 10); err != nil {
		return nil, err
	}

	if c.Registration != "open" && c.Registration != "closed" {
		return nil, fmt.Errorf("RELAY_REGISTRATION must be open or closed, got %q", c.Registration)
	}
	if c.LogFormat != "json" && c.LogFormat != "text" {
		return nil, fmt.Errorf("RELAY_LOG_FORMAT must be json or text, got %q", c.LogFormat)
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "warning", "error":
	default:
		return nil, fmt.Errorf("RELAY_LOG_LEVEL must be debug, info, warn or error, got %q", c.LogLevel)
	}
	if c.APNsEnabled() {
		var missing []string
		if c.APNs.KeyID == "" {
			missing = append(missing, "APNS_KEY_ID")
		}
		if c.APNs.TeamID == "" {
			missing = append(missing, "APNS_TEAM_ID")
		}
		if c.APNs.Topic == "" {
			missing = append(missing, "APNS_TOPIC")
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("APNS_KEY_FILE is set but %s missing", strings.Join(missing, ", "))
		}
	} else if c.APNs.KeyID != "" || c.APNs.TeamID != "" || c.APNs.Topic != "" {
		return nil, fmt.Errorf("APNS_KEY_ID/APNS_TEAM_ID/APNS_TOPIC are set but APNS_KEY_FILE is not")
	}
	if !c.FCMEnabled() && c.FCM.ProjectID != "" {
		return nil, fmt.Errorf("FCM_PROJECT_ID is set but FCM_CREDENTIALS_FILE is not")
	}
	return c, nil
}
