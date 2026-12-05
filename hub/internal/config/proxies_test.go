package config

import (
	"net/netip"
	"testing"
)

func TestTrustedProxies(t *testing.T) {
	cfg, _, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{"127.0.0.1": true, "::1": true, "172.18.0.3": true, "192.168.1.1": true, "203.0.113.1": false, "::ffff:10.0.0.1": true} {
		if got := cfg.TrustedProxy(netip.MustParseAddr(ip)); got != want {
			t.Errorf("default %s: %v", ip, got)
		}
	}
	t.Setenv("POSTERN_TRUSTED_PROXIES", "127.0.0.1, 172.20.0.0/16")
	t.Setenv("MC_CLIENT_IP_HEADER", "CF-Connecting-IP")
	cfg, _, err = Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TrustedProxy(netip.MustParseAddr("192.168.1.1")) || !cfg.TrustedProxy(netip.MustParseAddr("172.20.9.9")) || cfg.ClientIPHeader != "CF-Connecting-IP" {
		t.Fatalf("configured: %v %q", cfg.TrustedProxies, cfg.ClientIPHeader)
	}
	t.Setenv("POSTERN_TRUSTED_PROXIES", "not-an-ip")
	if _, _, err := Load(nil); err == nil {
		t.Fatal("invalid POSTERN_TRUSTED_PROXIES accepted")
	}
}
