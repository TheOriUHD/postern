package clientmode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/app"
	"postern/hub/internal/clientmode/fakehub"
	"postern/hub/internal/config"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/devmail"
)

// TestIntegrationRemoteImagesSettingDirect follows "Pictures in messages" in
// direct mode: the setting is changed on the Hub (as in the web app), the
// phone's engine renders the next body with its pictures, and the picture
// links work for a web view without a session or an origin of its own.
func TestIntegrationRemoteImagesSettingDirect(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// The newsletter's picture host (loopback: the Hub and engine run with --dev).
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n0000000000000000000000000000"))
	}))
	defer img.Close()

	dst := devmail.NewStore()
	devmail.Seed(dst, devmail.SeedOptions{PerAccount: 5})
	email := devmail.DefaultAccounts[0]
	raw := fmt.Sprintf("From: Shop <news@shop.example>\r\nTo: %s\r\nSubject: Big sale\r\nMessage-ID: <sale1@shop.example>\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<html><body><table><tr><td><img src=\"%s/hero.jpeg\" style=\"display:block;width:100%%;max-width:600px;height:auto\" width=\"600\"></td></tr></table><p>Sale</p></body></html>\r\n",
		email, time.Now().Format(time.RFC1123Z), img.URL)
	inbox, _ := dst.User(email).Mailbox("INBOX")
	inbox.Append([]byte(raw), nil, time.Now())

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
	hub.must("POST", "/api/v1/setup", map[string]any{"hubName": "Pictures Hub", "name": "Pat", "email": "pat@example.test",
		"password": "correct-horse-battery-staple", "client": "ios", "deviceName": "Setup phone"}, &auth)
	hub.token = auth.Token
	hub.must("POST", "/api/v1/mailboxes", map[string]any{"kind": "password", "email": email, "displayName": "You",
		"username": email, "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": "127.0.0.1", "port": port(iln), "security": "none"},
		"smtp": map[string]any{"host": "127.0.0.1", "port": port(sln), "security": "none"}}, nil)
	var login struct {
		Token string `json:"token"`
	}
	hub.must("POST", "/api/v1/auth/login", map[string]any{"email": "pat@example.test", "password": "correct-horse-battery-staple",
		"client": "ios", "deviceName": "Phone"}, &login)
	ecfg := *cfg // --dev too, so the engine's proxy may fetch from the loopback picture host
	e, err := Start(ctx, Options{HubURL: hubSrv.URL, HubToken: login.Token, DataDir: t.TempDir(), Log: testLogger(), Config: &ecfg})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.cancel(); <-e.Done() }()
	if err := e.mirror.ReplaceControl(ctx, e.principal.Load().UserID, map[string]json.RawMessage{}); errors.Is(err, provider.ErrNotSupported) {
		t.Skip("mail-core client mode is not implemented yet")
	}
	select {
	case <-e.Synced():
	case <-time.After(20 * time.Second):
		t.Fatal("engine did not sync from the Hub")
	}
	eng := hubAPI{t: t, base: e.URL(), token: e.Token()}
	var threadID string
	waitFor(t, "newsletter in the engine inbox", 60*time.Second, func() bool {
		var p struct {
			Threads []struct{ ID, Subject string } `json:"threads"`
		}
		code, b := eng.do("GET", "/api/v1/threads?view=inbox&limit=200", nil)
		if code != 200 || json.Unmarshal(b, &p) != nil {
			return false
		}
		for _, th := range p.Threads {
			if th.Subject == "Big sale" {
				threadID = th.ID
				return true
			}
		}
		return false
	})
	type body struct {
		HTML          string `json:"html"`
		RemoteContent string `json:"remoteContent"`
	}
	var det struct {
		Messages   []struct{ ID string } `json:"messages"`
		NewestBody *body                 `json:"newestBody"`
	}
	eng.must("GET", "/api/v1/threads/"+threadID, nil, &det)
	mid := det.Messages[len(det.Messages)-1].ID
	var b1 body
	waitFor(t, "first body", 20*time.Second, func() bool { // the mailbox may still be connecting
		code, b := eng.do("GET", "/api/v1/messages/"+mid+"/body", nil)
		return code == 200 && json.Unmarshal(b, &b1) == nil
	})
	if b1.RemoteContent != "blocked" || strings.Contains(b1.HTML, "proxy/image") {
		t.Fatalf("unknown sender, default setting: %s %s", b1.RemoteContent, b1.HTML)
	}

	// "Always load", set on the Hub as the web app does.
	hub.must("PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"remoteImages": "allow"}}, nil)
	// The engine learns it from the Hub's feed (GET /settings would ask the Hub itself).
	waitFor(t, "setting in the engine's mirror", 20*time.Second, func() bool {
		raw, _ := e.mirrorGet(ctx, entSettings, "account")
		return strings.Contains(string(raw), `"remoteImages":"allow"`)
	})
	// The body cached under the old setting is not served again.
	var b2 body
	eng.must("GET", "/api/v1/messages/"+mid+"/body", nil, &b2)
	if b2.RemoteContent != "loaded" {
		t.Fatalf("after allow: %s %s", b2.RemoteContent, b2.HTML)
	}
	eng.must("GET", "/api/v1/threads/"+threadID, nil, &det)
	if det.NewestBody == nil || det.NewestBody.RemoteContent != "loaded" {
		t.Fatalf("thread detail's newest body after allow: %+v", det.NewestBody)
	}
	m := regexp.MustCompile(`src="(/api/v1/proxy/image[^"]+)"`).FindStringSubmatch(b2.HTML)
	if m == nil {
		t.Fatalf("no proxy link in %s", b2.HTML)
	}
	// As the web view asks: no session, no cookie.
	res, err := http.Get(e.URL() + html.UnescapeString(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(string(pb), "\x89PNG") {
		t.Fatalf("picture through the engine: %d %q", res.StatusCode, pb)
	}
	if corp := res.Header.Get("Cross-Origin-Resource-Policy"); corp != "cross-origin" {
		t.Fatalf("Cross-Origin-Resource-Policy %q: a web view at about:blank refuses the picture", corp)
	}
}

// TestSettingsPatchWritesThrough: a settings change made on this device is
// known to the engine's mail service when the PATCH answers, not only once the
// Hub's feed brings it back. The app asks for the bodies on screen again right
// after; until then the engine would render them under the old setting.
func TestSettingsPatchWritesThrough(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngine(t, hub, t.TempDir())
	// A Hub whose feed lags: the PATCH is answered, the change comes later.
	hub.Handle(func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/settings" {
			return false
		}
		fakehub.WriteJSON(w, 200, map[string]any{
			"account": map[string]any{"theme": "system", "notifyMode": "all", "remoteImages": "allow"},
			"device":  map[string]any{"notifications": true, "sound": true, "cacheDays": 90, "appLock": false}})
		return true
	})
	_, cursor := bootstrapCursor(t, e)
	r := call(t, e, "PATCH", "/api/v1/settings", e.Token(), map[string]any{"account": map[string]any{"remoteImages": "allow"}}, nil)
	if r.status != 200 {
		t.Fatalf("PATCH /settings: %d %s", r.status, r.body)
	}
	var v string
	if _, err := (&mirrorSettings{e: e}).AccountSetting(context.Background(), e.principal.Load().UserID, "remoteImages", &v); err != nil || v != "allow" {
		t.Fatalf("remoteImages right after the PATCH: %q %v", v, err)
	}
	// The app's store hears it through the local feed.
	found := false
	for _, c := range localChanges(t, e, cursor) {
		if c.Entity == entSettings && strings.Contains(string(c.Data), `"remoteImages":"allow"`) {
			found = true
		}
	}
	if !found {
		t.Fatal("settings change not in the local feed")
	}
}

func bootstrapCursor(t *testing.T, e *Engine) (map[string]json.RawMessage, int64) {
	t.Helper()
	b := bootstrap(t, e)
	var c int64
	_ = json.Unmarshal(b["cursor"], &c)
	return b, c
}
