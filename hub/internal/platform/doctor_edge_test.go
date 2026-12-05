package platform

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"postern/hub/internal/config"
	"postern/hub/internal/edge"
	"postern/hub/internal/version"
)

// The doctor checks the public URL the way the apps reach it: through
// Cloudflare Access with the configured service token.
func TestDoctorNetworkThroughAccess(t *testing.T) {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("CF-Access-Client-Secret") != "good" {
			http.Redirect(w, r, "https://team.cloudflareaccess.com/cdn-cgi/access/login/hub", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"apiVersion":` + itoa(version.APIVersion) + `,"version":"9.9.9"}`))
	}))
	defer gateway.Close()

	run := func(h map[string]string) (string, int, int) {
		var out bytes.Buffer
		d := &doctor{out: &out}
		d.checkNetwork(context.Background(), &config.Config{PublicURL: gateway.URL, EdgeHeaders: h})
		return out.String(), d.fails, d.warns
	}
	if out, fails, _ := run(edge.CloudflareAccess("id", "good")); fails != 0 || !strings.Contains(out, "reachable through Cloudflare Access") {
		t.Fatalf("good token: fails=%d\n%s", fails, out)
	}
	if out, fails, _ := run(edge.CloudflareAccess("id", "revoked")); fails != 1 || !strings.Contains(out, "rejected the configured service token") {
		t.Fatalf("bad token: fails=%d\n%s", fails, out)
	}
	if out, fails, warns := run(nil); fails != 0 || warns == 0 || !strings.Contains(out, "POSTERN_ACCESS_CLIENT_ID") {
		t.Fatalf("no token: fails=%d warns=%d\n%s", fails, warns, out)
	}
}
