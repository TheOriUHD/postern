package automation

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func (h *harness) makeAdmin(user string) {
	h.t.Helper()
	if _, err := h.env.Deps.Store.W.Exec(`INSERT INTO users(id, email, name, role, webauthn_id, created_at, updated_at)
		VALUES (?, ?, 'Admin', 'admin', ?, '', '')`, user, user+"@example.test", []byte(user)); err != nil {
		h.t.Fatal(err)
	}
}

// Only the Hub's admin may point AI assist at a server in the Hub's network.
func TestAIServerInTheHubsNetwork(t *testing.T) {
	h := newHarness(t, false)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer srv.Close()
	h.makeAdmin(user1)
	put := func(user, base string) int {
		return h.do(user, "PUT", "/api/v1/ai/config", map[string]any{"provider": "openai-compatible", "baseUrl": base, "model": "m"}, nil)
	}
	if c := put(user1, srv.URL); c != 200 {
		t.Errorf("admin: %d", c)
	}
	for _, base := range []string{srv.URL, "http://localhost:11434", "http://192.168.1.2", "http://[::1]:80", "http://169.254.169.254"} {
		if c := put(user2, base); c != 403 {
			t.Errorf("member, %s: %d", base, c)
		}
	}
	if c := put(user2, "https://ai.example.com/v1"); c != 200 {
		t.Errorf("member, a public server: %d", c)
	}
	// A name that leads inside is refused when connecting, and so is what was stored before.
	if _, err := h.env.Deps.Store.W.Exec(`UPDATE automation_ai_config SET base_url = ? WHERE user_id = ?`, srv.URL, user2); err != nil {
		t.Fatal(err)
	}
	c, err := h.svc.aiClientFor(context.Background(), user2, taskSummary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.complete(context.Background(), c, "s", "u"); err == nil || hits != 0 {
		t.Errorf("member reached an inner server: %v, %d requests", err, hits)
	}
	// Nobody reaches link-local addresses, and a hosted Hub has no inner network to offer.
	if _, err := h.svc.aiClient.Get("http://169.254.169.254/latest"); err == nil || !strings.Contains(err.Error(), ErrBlockedAddress.Error()) {
		t.Errorf("link-local: %v", err)
	}
	h.env.Deps.Config.Hosted.Enabled = true
	if h.svc.aiMayUseLAN(context.Background(), user1) {
		t.Error("hosted: allowed")
	}
}
