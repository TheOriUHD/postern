package config

import (
	"strings"
	"testing"
)

func lookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestDefaults(t *testing.T) {
	c, err := Load(lookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8090" || c.DataDir != "./relay-data" || c.Registration != "open" ||
		c.MaxPushPerMinute != 120 || c.MaxRegisterPerHour != 10 || c.LogFormat != "json" ||
		c.LogLevel != "info" || c.TrustProxy || c.APNsEnabled() || c.FCMEnabled() {
		t.Errorf("defaults: %+v", c)
	}
}

func TestFullConfig(t *testing.T) {
	c, err := Load(lookup(map[string]string{
		"RELAY_LISTEN": "127.0.0.1:9000", "RELAY_DATA_DIR": "/data", "RELAY_REGISTRATION": "Closed",
		"RELAY_MAX_PUSH_PER_MINUTE": "30", "RELAY_TRUST_PROXY": "yes",
		"APNS_KEY_FILE": "/k.p8", "APNS_KEY_ID": "K", "APNS_TEAM_ID": "T", "APNS_TOPIC": "app", "APNS_SANDBOX": "true",
		"FCM_CREDENTIALS_FILE": "/sa.json", "FCM_PROJECT_ID": "p",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Registration != "closed" || c.MaxPushPerMinute != 30 || !c.TrustProxy || !c.APNs.Sandbox ||
		!c.APNsEnabled() || !c.FCMEnabled() || c.FCM.ProjectID != "p" {
		t.Errorf("config: %+v", c)
	}
}

func TestInvalid(t *testing.T) {
	cases := map[string]map[string]string{
		"registration": {"RELAY_REGISTRATION": "maybe"},
		"rate":         {"RELAY_MAX_PUSH_PER_MINUTE": "0"},
		"bool":         {"APNS_SANDBOX": "perhaps"},
		"apns partial": {"APNS_KEY_FILE": "/k.p8", "APNS_KEY_ID": "K"},
		"apns no key":  {"APNS_TOPIC": "app"},
		"fcm project":  {"FCM_PROJECT_ID": "p"},
		"log format":   {"RELAY_LOG_FORMAT": "xml"},
		"log level":    {"RELAY_LOG_LEVEL": "loud"},
	}
	for name, env := range cases {
		if _, err := Load(lookup(env)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	_, err := Load(lookup(map[string]string{"APNS_KEY_FILE": "/k.p8"}))
	if err == nil || !strings.Contains(err.Error(), "APNS_KEY_ID") {
		t.Errorf("missing fields should be named: %v", err)
	}
}
