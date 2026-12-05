package clientmode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/app"
	"postern/hub/internal/config"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/devmail"
)

// hubAPI is a tiny client for the real Hub / engine API.
type hubAPI struct {
	t     *testing.T
	base  string
	token string
}

func (c hubAPI) do(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	req.Header.Set("X-MC-Client", "ios")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func (c hubAPI) must(method, path string, body, out any) {
	c.t.Helper()
	code, b := c.do(method, path, body)
	if code >= 300 {
		c.t.Fatalf("%s %s: %d %s", method, path, code, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			c.t.Fatalf("%s %s: decode %s: %v", method, path, b, err)
		}
	}
}

// TestIntegrationRealHubEngineDevmail runs the real Hub (app.Build), the real
// engine and the in-process devmail server: the engine gets the mailbox
// credentials from the Hub vault and syncs mail directly from devmail; a mark
// set through the engine lands on the Hub; a tag created through the proxy
// comes back in the engine feed; revoking the device signs the engine out.
func TestIntegrationRealHubEngineDevmail(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// devmail (IMAP + SMTP).
	dst := devmail.NewStore()
	devmail.Seed(dst, devmail.SeedOptions{PerAccount: 40})
	iln, isrv, err := devmail.ServeIMAP(dst, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer isrv.Close()
	sln, ssrv, err := devmail.ServeSMTP(dst, "127.0.0.1:0", devmail.SMTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer ssrv.Close()
	port := func(l net.Listener) int {
		_, p, _ := net.SplitHostPort(l.Addr().String())
		n, _ := strconv.Atoi(p)
		return n
	}

	// The real Hub.
	cfg, _, err := config.Load([]string{"--data-dir", t.TempDir(), "--dev", "--log-level", "error"})
	if err != nil {
		t.Fatal(err)
	}
	h, err := app.Build(ctx, cfg, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, fn := range []func(context.Context) error{h.Platform.Run, h.Mail.Run} {
		wg.Add(1)
		go func(fn func(context.Context) error) { defer wg.Done(); _ = fn(ctx) }(fn)
	}
	hubSrv := httptest.NewServer(h.Server.Handler())
	defer func() {
		hubSrv.CloseClientConnections()
		hubSrv.Close()
		cancel()
		wg.Wait()
		h.Close()
	}()

	hub := hubAPI{t: t, base: hubSrv.URL}
	var auth struct {
		Token string `json:"token"`
	}
	hub.must("POST", "/api/v1/setup", map[string]any{"hubName": "Integration Hub", "name": "Pat", "email": "pat@example.test",
		"password": "correct-horse-battery-staple", "client": "ios", "deviceName": "Setup phone"}, &auth)
	hub.token = auth.Token
	email := devmail.DefaultAccounts[0]
	var mbx struct {
		ID string `json:"id"`
	}
	hub.must("POST", "/api/v1/mailboxes", map[string]any{"kind": "password", "email": email, "displayName": "You",
		"username": email, "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": "127.0.0.1", "port": port(iln), "security": "none"},
		"smtp": map[string]any{"host": "127.0.0.1", "port": port(sln), "security": "none"}}, &mbx)

	// A dedicated bearer device session for the engine.
	var login struct {
		Token  string `json:"token"`
		Device struct {
			ID string `json:"id"`
		} `json:"device"`
	}
	hub.must("POST", "/api/v1/auth/login", map[string]any{"email": "pat@example.test", "password": "correct-horse-battery-staple",
		"client": "ios", "deviceName": "Engine laptop"}, &login)

	dir := t.TempDir()
	e, err := Start(ctx, Options{HubURL: hubSrv.URL, HubToken: login.Token, DataDir: dir, Log: testLogger()})
	if err != nil {
		t.Fatalf("start engine: %v", err)
	}
	defer func() { e.cancel(); <-e.Done() }()
	if err := e.mirror.ReplaceControl(ctx, e.principal.Load().UserID, map[string]json.RawMessage{}); errors.Is(err, provider.ErrNotSupported) {
		t.Skip("mail-core client mode (mail.NewWithOptions / mailapi.Mirror) is not implemented yet")
	}
	select {
	case <-e.Synced():
	case <-time.After(20 * time.Second):
		t.Fatal("engine did not sync from the Hub")
	}
	eng := hubAPI{t: t, base: e.URL(), token: e.Token()}

	var info map[string]any
	eng.must("GET", "/api/v1/info", nil, &info)
	if info["mode"] != "engine" || info["hubUrl"] != hubSrv.URL || info["name"] != "Integration Hub" {
		t.Fatalf("engine info: %v", info)
	}

	// Mail syncs directly from devmail into the engine.
	type thread struct {
		ID      string `json:"id"`
		Subject string `json:"subject"`
		Pinned  bool   `json:"pinned"`
	}
	var inbox []thread
	waitFor(t, "engine inbox synced from devmail", 90*time.Second, func() bool {
		var p struct {
			Threads []thread `json:"threads"`
		}
		code, b := eng.do("GET", "/api/v1/threads?view=inbox&limit=200", nil)
		if code != 200 || json.Unmarshal(b, &p) != nil {
			return false
		}
		inbox = p.Threads
		return len(inbox) >= 5
	})
	var mbs struct {
		Mailboxes []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"mailboxes"`
	}
	eng.must("GET", "/api/v1/mailboxes", nil, &mbs)
	if len(mbs.Mailboxes) != 1 || mbs.Mailboxes[0].ID != mbx.ID {
		t.Fatalf("engine mailboxes: %+v", mbs)
	}

	// A mark set through the engine is stored on the Hub.
	var res struct {
		Results []struct {
			OK    bool            `json:"ok"`
			Error json.RawMessage `json:"error"`
		} `json:"results"`
	}
	eng.must("POST", "/api/v1/commands", map[string]any{"commands": []map[string]any{
		{"id": "cmd-pin-1", "type": "thread.pin", "threadIds": []string{inbox[0].ID}, "pinned": true}}}, &res)
	if len(res.Results) != 1 || !res.Results[0].OK {
		t.Fatalf("pin via engine: %+v", res)
	}
	waitFor(t, "mark on the Hub", 15*time.Second, func() bool {
		var m struct {
			Marks []struct {
				Pinned bool `json:"pinned"`
			} `json:"marks"`
		}
		code, b := hub.do("GET", "/api/v1/marks", nil)
		if code != 200 || json.Unmarshal(b, &m) != nil {
			return false
		}
		for _, mk := range m.Marks {
			if mk.Pinned {
				return true
			}
		}
		return false
	})

	// A Hub tag created through the engine's proxy appears in the engine feed.
	var boot struct {
		Cursor int64 `json:"cursor"`
	}
	eng.must("GET", "/api/v1/sync/bootstrap", nil, &boot)
	var tag struct {
		ID string `json:"id"`
	}
	eng.must("POST", "/api/v1/tags", map[string]any{"name": "Invoices", "color": "#cc8800"}, &tag)
	if tag.ID == "" {
		t.Fatal("tag not created")
	}
	var hubTags struct {
		Tags []struct {
			ID string `json:"id"`
		} `json:"tags"`
	}
	hub.must("GET", "/api/v1/tags", nil, &hubTags)
	if len(hubTags.Tags) != 1 || hubTags.Tags[0].ID != tag.ID {
		t.Fatalf("tag on the Hub: %+v", hubTags)
	}
	waitFor(t, "tag in the engine feed", 15*time.Second, func() bool {
		var p struct {
			Changes []localChange `json:"changes"`
		}
		code, b := eng.do("GET", fmt.Sprintf("/api/v1/sync/changes?cursor=%d", boot.Cursor), nil)
		if code != 200 || json.Unmarshal(b, &p) != nil {
			return false
		}
		for _, c := range p.Changes {
			if c.Entity == "tag" && c.ID == tag.ID && strings.Contains(string(c.Data), "Invoices") {
				return true
			}
		}
		return false
	})

	// Revoking the device on the Hub signs the engine out and wipes it.
	hub.must("DELETE", "/api/v1/devices/"+login.Device.ID, nil, nil)
	select {
	case <-e.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("engine did not sign out after device revocation")
	}
	if !e.SignedOut() || !dirEmpty(t, dir) {
		t.Fatalf("signed out %v, dir empty %v", e.SignedOut(), dirEmpty(t, dir))
	}
}
