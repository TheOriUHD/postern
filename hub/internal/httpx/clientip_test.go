package httpx

import (
	"net/http/httptest"
	"testing"

	"postern/hub/internal/config"
)

func proxyCfg(t *testing.T, trust bool, proxies, header string) *config.Config {
	t.Helper()
	ps, err := config.ParseProxies(proxies)
	if err != nil {
		t.Fatal(err)
	}
	return &config.Config{TrustProxy: trust, TrustedProxies: ps, ClientIPHeader: header}
}

// HS-03: behind a proxy that appends to X-Forwarded-For, the client controls
// the left-most entries; the client IP is the right-most untrusted hop.
func TestClientIP(t *testing.T) {
	def := proxyCfg(t, true, config.DefaultTrustedProxies, "")
	cf := proxyCfg(t, true, "127.0.0.1", "CF-Connecting-IP")
	cases := []struct {
		name   string
		cfg    *config.Config
		remote string
		hdr    map[string]string
		want   string
	}{
		{"no proxy trust ignores headers", proxyCfg(t, false, config.DefaultTrustedProxies, ""), "127.0.0.1:1", map[string]string{"X-Forwarded-For": "1.2.3.4"}, "127.0.0.1"},
		{"spoofed left-most entry", def, "127.0.0.1:1", map[string]string{"X-Forwarded-For": "6.6.6.6, 203.0.113.5"}, "203.0.113.5"},
		{"skips trusted hops", def, "10.0.0.2:1", map[string]string{"X-Forwarded-For": "6.6.6.6, 203.0.113.5, 10.0.0.9"}, "203.0.113.5"},
		{"untrusted peer ignores headers", def, "198.51.100.7:1", map[string]string{"X-Forwarded-For": "1.2.3.4"}, "198.51.100.7"},
		{"garbage stops the walk", def, "127.0.0.1:1", map[string]string{"X-Forwarded-For": "1.2.3.4, nonsense, 10.0.0.3"}, "10.0.0.3"},
		{"all trusted: left-most", def, "127.0.0.1:1", map[string]string{"X-Forwarded-For": "192.168.1.20"}, "192.168.1.20"},
		{"X-Real-IP fallback", def, "127.0.0.1:1", map[string]string{"X-Real-Ip": "203.0.113.8"}, "203.0.113.8"},
		{"CF-Connecting-IP wins", cf, "127.0.0.1:1", map[string]string{"CF-Connecting-IP": "203.0.113.9", "X-Forwarded-For": "6.6.6.6, 203.0.113.9"}, "203.0.113.9"},
		{"CF header from untrusted peer ignored", cf, "10.1.1.1:1", map[string]string{"CF-Connecting-IP": "6.6.6.6"}, "10.1.1.1"},
		{"invalid CF header falls back to XFF", cf, "127.0.0.1:1", map[string]string{"CF-Connecting-IP": "x", "X-Forwarded-For": "203.0.113.4"}, "203.0.113.4"},
		{"unix socket peer is the local proxy", def, "@", map[string]string{"X-Forwarded-For": "6.6.6.6, 203.0.113.5"}, "203.0.113.5"},
		{"unix socket without proxy header", def, "", nil, ""},
		{"IPv6 and ports", def, "[::1]:1", map[string]string{"X-Forwarded-For": "[2001:db8::1]:443"}, "2001:db8::1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		if got := ClientIP(r, c.cfg); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// Several X-Forwarded-For header lines count as one list.
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Add("X-Forwarded-For", "6.6.6.6")
	r.Header.Add("X-Forwarded-For", "203.0.113.5")
	if got := ClientIP(r, def); got != "203.0.113.5" {
		t.Errorf("multiple header lines: %q", got)
	}
}
