package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"postern/hub/internal/config"
)

// A companion device (Apple Watch, POST /devices/current/companions) never gets
// mailbox credentials or the direct-mode mirror's inputs, whatever its phone may
// do: every vault route refuses its token, on the full Hub (platform + mail).
func TestCompanionRefusedByVault(t *testing.T) {
	dir := t.TempDir()
	cfg, _, err := config.Load([]string{"--data-dir", dir, "--listen", "127.0.0.1:0", "--log-level", "error"})
	if err != nil {
		t.Fatal(err)
	}
	cfg.KeyFile = filepath.Join(dir, "hub.key")
	ctx := context.Background()
	hub, err := Build(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hub.Close() })
	ts := httptest.NewServer(hub.Server.Handler())
	t.Cleanup(ts.Close)

	do := func(method, path, token, client string, body any) (int, map[string]any) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rd)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-MC-Client", client)
		// The Hub's own machine may run setup without a setup code.
		req.RemoteAddr = "127.0.0.1:1"
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}

	code, setup := do("POST", "/api/v1/setup", "", "ios", map[string]any{
		"name": "Pat", "email": "pat@example.test", "password": "correct horse battery", "client": "ios", "deviceName": "Pat's iPhone"})
	if code != 200 {
		t.Fatalf("setup: %d %v", code, setup)
	}
	phone, _ := setup["token"].(string)
	if code, _ := do("GET", "/api/v1/vault/mailboxes", phone, "ios", nil); code != 200 {
		t.Fatalf("the phone itself reads the vault: %d", code)
	}

	code, comp := do("POST", "/api/v1/devices/current/companions", phone, "ios", map[string]any{"client": "watchos", "deviceName": "Apple Watch"})
	watch, _ := comp["token"].(string)
	if code != 201 || watch == "" {
		t.Fatalf("companion: %d %v", code, comp)
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/vault/mailboxes"},
		{"PUT", "/api/v1/vault/mailboxes/mbx_x"},
	} {
		if code, body := do(c.method, c.path, watch, "watchos", map[string]any{"obtainedAt": "2026-01-01T00:00:00Z"}); code != http.StatusForbidden {
			t.Fatalf("%s %s with the watch's token: %d %v", c.method, c.path, code, body)
		}
	}
	// Adding a mailbox from a device token (the direct-mode OAuth path) is refused too.
	if code, body := do("POST", "/api/v1/mailboxes", watch, "watchos", map[string]any{"kind": "oauth", "provider": "microsoft", "email": "a@b.test", "refreshToken": "x"}); code != http.StatusForbidden {
		t.Fatalf("device mailbox from the watch: %d %v", code, body)
	}
	// Ordinary mail reading works.
	if code, body := do("GET", "/api/v1/threads?view=inbox", watch, "watchos", nil); code != 200 {
		t.Fatalf("watch reads its inbox: %d %v", code, body)
	}
}
