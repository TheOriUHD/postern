package clientmode

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"postern/hub/internal/app"
	"postern/hub/internal/config"
	"postern/hub/internal/ids"
	"postern/hub/internal/providers/devmail"
)

// TestIntegrationSignatureLibrary: the library reaches a device, an edit on
// the Hub changes the device's addresses, and what the device changes while
// the Hub is away arrives afterwards (a second device sees both).
func TestIntegrationSignatureLibrary(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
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
	var down atomic.Bool
	handler := h.Server.Handler()
	hubSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	tl := &trackingListener{Listener: hubSrv.Listener, conns: map[net.Conn]struct{}{}}
	hubSrv.Listener = tl
	hubSrv.Start()
	defer func() { tl.cutAll(); hubSrv.Close(); cancel(); wg.Wait(); h.Close() }()

	dst := devmail.NewStore()
	devmail.Seed(dst, devmail.SeedOptions{PerAccount: 1})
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
	me := devmail.DefaultAccounts[0]

	hub := hubAPI{t: t, base: hubSrv.URL}
	var auth struct{ Token string }
	hub.must("POST", "/api/v1/setup", map[string]any{"hubName": "H", "name": "Pat", "email": "pat@example.test",
		"password": "correct-horse-battery-staple", "client": "ios", "deviceName": "Setup"}, &auth)
	hub.token = auth.Token
	hub.must("POST", "/api/v1/mailboxes", map[string]any{"kind": "password", "email": me, "displayName": "You",
		"username": me, "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": "127.0.0.1", "port": port(iln), "security": "none"},
		"smtp": map[string]any{"host": "127.0.0.1", "port": port(sln), "security": "none"}}, nil)

	start := func(name string) (*Engine, hubAPI) {
		var login struct{ Token string }
		hub.must("POST", "/api/v1/auth/login", map[string]any{"email": "pat@example.test", "password": "correct-horse-battery-staple",
			"client": "ios", "deviceName": name}, &login)
		e, err := Start(ctx, Options{HubURL: hubSrv.URL, HubToken: login.Token, DataDir: t.TempDir(), Log: testLogger(),
			ProbeInterval: 200 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-e.Synced():
		case <-time.After(20 * time.Second):
			t.Fatal("engine did not sync from the Hub")
		}
		return e, hubAPI{t: t, base: e.URL(), token: e.Token()}
	}
	type identity struct{ ID, SignatureHTML, SignatureReplyHTML, SignatureNewID, SignaturePlacement string }
	read := func(a hubAPI) identity {
		var out struct{ Identities []identity }
		a.must("GET", "/api/v1/identities", nil, &out)
		if len(out.Identities) == 0 {
			return identity{}
		}
		return out.Identities[0]
	}
	names := func(a hubAPI) string {
		var out struct{ Signatures []struct{ Name string } }
		a.must("GET", "/api/v1/signatures", nil, &out)
		var n []string
		for _, s := range out.Signatures {
			n = append(n, s.Name)
		}
		return strings.Join(n, ",")
	}

	// While online the engine may answer reads from the Hub: look at its own copy.
	mirrored := func(e *Engine, want string) bool {
		list, err := e.localList(ctx, e.principal.Load(), "identity")
		if err != nil || len(list) == 0 {
			return false
		}
		var i identity
		return json.Unmarshal(list[0], &i) == nil && strings.Contains(i.SignatureHTML, want)
	}
	var sg struct{ ID string }
	hub.must("POST", "/api/v1/signatures", map[string]any{"name": "Company", "html": "<p>One</p>"}, &sg)
	first, a := start("Phone")
	defer func() { first.cancel(); <-first.Done() }()
	second, b := start("Laptop")
	defer func() { second.cancel(); <-second.Done() }()
	if names(a) != "Company" {
		t.Fatalf("first sync: %q", names(a))
	}
	idn := read(a).ID
	hub.must("PATCH", "/api/v1/identities/"+idn, map[string]any{"signatureNewId": sg.ID}, nil)
	waitFor(t, "assignment on both devices", 20*time.Second, func() bool {
		return mirrored(first, "One") && mirrored(second, "One")
	})
	hub.must("PATCH", "/api/v1/signatures/"+sg.ID, map[string]any{"html": "<p>Two</p>"}, nil)
	waitFor(t, "edit on both devices", 20*time.Second, func() bool {
		return mirrored(first, "Two") && mirrored(second, "Two")
	})

	// ── Away: the first device makes one, assigns it, edits the other. ──
	down.Store(true)
	tl.cutAll()
	waitFor(t, "engine offline", 15*time.Second, func() bool { return !first.HubOnline() })
	id := ids.New("sig")
	a.must("POST", "/api/v1/signatures", map[string]any{"id": id, "name": "Away", "html": "<p>Away</p>"}, nil)
	a.must("PATCH", "/api/v1/identities/"+idn, map[string]any{"signatureReplyId": id, "signaturePlacement": "below"}, nil)
	a.must("PATCH", "/api/v1/signatures/"+sg.ID, map[string]any{"html": "<p>Three</p>"}, nil)
	got := read(a)
	if !strings.Contains(got.SignatureHTML, "Three") || !strings.Contains(got.SignatureReplyHTML, "Away") ||
		got.SignaturePlacement != "below" || names(a) != "Company,Away" {
		t.Fatalf("offline: %+v %q", got, names(a))
	}
	down.Store(false)
	waitFor(t, "replayed to the Hub and the other device", 40*time.Second, func() bool {
		x := read(b)
		return names(hub) == "Company,Away" && strings.Contains(x.SignatureHTML, "Three") && strings.Contains(x.SignatureReplyHTML, "Away")
	})
	b.must("DELETE", "/api/v1/signatures/"+id, nil, nil)
	waitFor(t, "delete everywhere", 20*time.Second, func() bool {
		return names(a) == "Company" && names(hub) == "Company" && read(a).SignatureReplyHTML == ""
	})

	// The account export has the library; the Hub's files don't hold it in the
	// clear (mail.db is encrypted, like the addresses).
	hub.must("POST", "/api/v1/signatures", map[string]any{"name": "Marker", "html": "<p>zq9-signature-marker</p>"}, nil)
	code, export := hub.do("GET", "/api/v1/account/export", nil)
	if code != 200 || !strings.Contains(string(export), "zq9-signature-marker") || !strings.Contains(string(export), `"signatures"`) {
		t.Fatalf("export: %d", code)
	}
	_ = filepath.WalkDir(cfg.DataDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err == nil && bytes.Contains(b, []byte("zq9-signature-marker")) {
			t.Errorf("signature in the clear in %s", path)
		}
		return nil
	})
}
