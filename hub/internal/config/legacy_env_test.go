package config

import "testing"

// An install from before the rename (e.g. /etc/mailclient/hub.env with MC_*
// names) must keep working with the new binary unchanged.
func TestLoadReadsLegacyMCNames(t *testing.T) {
	t.Setenv("MC_LISTEN", "127.0.0.1:9123")
	t.Setenv("MC_PUBLIC_URL", "https://mail.example.com")
	t.Setenv("MC_BACKUP_KEEP", "3")
	cfg, _, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:9123" || cfg.PublicURL != "https://mail.example.com" || cfg.Backup.Keep != 3 {
		t.Fatalf("legacy MC_* not applied: listen=%q url=%q keep=%d", cfg.Listen, cfg.PublicURL, cfg.Backup.Keep)
	}

	// The new name wins when both are set.
	t.Setenv("POSTERN_LISTEN", "127.0.0.1:9124")
	cfg, _, err = Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:9124" {
		t.Fatalf("POSTERN_LISTEN should win over MC_LISTEN, got %q", cfg.Listen)
	}
}
