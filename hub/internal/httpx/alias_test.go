package httpx

import (
	"net/http/httptest"
	"testing"

	"postern/hub/internal/config"
)

func TestBaseURLAliases(t *testing.T) {
	cfg := &config.Config{PublicURL: "https://abc.hub.example", TrustProxy: true, PublicAliases: []string{"webmail.example"}}
	r := httptest.NewRequest("GET", "/", nil)
	if got := BaseURL(r, cfg); got != "https://abc.hub.example" {
		t.Fatalf("no forwarded host: %q", got)
	}
	r.Header.Set("X-Forwarded-Host", "webmail.example")
	r.Header.Set("X-Forwarded-Proto", "https")
	if got := BaseURL(r, cfg); got != "https://webmail.example" {
		t.Fatalf("alias: %q", got)
	}
	r.Header.Set("X-Forwarded-Host", "evil.example")
	if got := BaseURL(r, cfg); got != "https://abc.hub.example" {
		t.Fatalf("unknown forwarded host: %q", got)
	}
	cfg.TrustProxy = false
	r.Header.Set("X-Forwarded-Host", "webmail.example")
	if got := BaseURL(r, cfg); got != "https://abc.hub.example" {
		t.Fatalf("untrusted proxy: %q", got)
	}
}
