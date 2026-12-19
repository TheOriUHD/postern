package clientmode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/oauth2"

	"postern/hub/internal/clientmode/fakehub"
	"postern/hub/internal/config"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/microsoft"
)

func testLogger() *slog.Logger {
	if os.Getenv("CLIENTMODE_TEST_LOG") != "" {
		return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func startEngine(t *testing.T, hub *fakehub.Hub, dir string) *Engine {
	t.Helper()
	e, err := Start(context.Background(), Options{HubURL: hub.URL, HubToken: hub.Token, DataDir: dir, Log: testLogger()})
	if err != nil {
		t.Fatalf("start engine: %v", err)
	}
	t.Cleanup(func() {
		e.cancel()
		<-e.Done()
	})
	if e.HubOnline() {
		select {
		case <-e.Synced():
		case <-time.After(10 * time.Second):
			t.Fatal("initial Hub sync did not complete")
		}
	}
	return e
}

type resp struct {
	status int
	header http.Header
	body   []byte
}

func (r resp) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

// call makes a request to the engine; token "" = anonymous.
func call(t *testing.T, e *Engine, method, path, token string, body any, hdr map[string]string) resp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.URL()+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if method != http.MethodGet {
		req.Header.Set("X-MC-Client", "desktop")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, header: res.Header, body: b}
}

func waitFor(t *testing.T, what string, timeout time.Duration, fn func() bool) {
	t.Helper()
	if os.Getenv("CI") != "" {
		timeout *= 3 // shared CI runners (GitHub's arm64 machines) are slow: waits only end early on success
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

type localChange struct {
	Seq    int64           `json:"seq"`
	Entity string          `json:"entity"`
	Op     string          `json:"op"`
	ID     string          `json:"id"`
	Data   json.RawMessage `json:"data"`
}

func localChanges(t *testing.T, e *Engine, cursor int64) []localChange {
	t.Helper()
	r := call(t, e, "GET", "/api/v1/sync/changes?cursor="+itoa(cursor), e.Token(), nil, nil)
	if r.status != 200 {
		t.Fatalf("changes: %d %s", r.status, r.body)
	}
	var p struct {
		Changes []localChange `json:"changes"`
	}
	r.json(t, &p)
	return p.Changes
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func bootstrap(t *testing.T, e *Engine) map[string]json.RawMessage {
	t.Helper()
	r := call(t, e, "GET", "/api/v1/sync/bootstrap", e.Token(), nil, nil)
	if r.status != 200 {
		t.Fatalf("bootstrap: %d %s", r.status, r.body)
	}
	var m map[string]json.RawMessage
	r.json(t, &m)
	return m
}

// dirEmpty: nothing left but the lock file of `hub engine` (it holds only a
// pid and must stay while the process runs, see wipeDir).
func dirEmpty(t *testing.T, dir string) bool {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.Name() != engineLock {
			return false
		}
	}
	return true
}

// ─── CLI ───

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(s.b.Bytes()))
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

func cliConfig(t *testing.T, dir string) *config.Config {
	t.Helper()
	cfg, rest, err := config.Load([]string{"--data-dir", dir, "--log-level", "error"})
	if err != nil || len(rest) != 0 {
		t.Fatalf("config: %v %v", err, rest)
	}
	return cfg
}

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

type cliRun struct {
	out  *syncBuffer
	done chan struct{}
	code int
	err  error
	stop context.CancelFunc
}

func startCLI(t *testing.T, cfg *config.Config, args []string, envm map[string]string) *cliRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &cliRun{out: &syncBuffer{}, done: make(chan struct{}), stop: cancel}
	go func() {
		defer close(r.done)
		r.code, r.err = runCLI(ctx, cfg, args, r.out, env(envm))
	}()
	t.Cleanup(func() {
		cancel()
		<-r.done
	})
	return r
}

func (r *cliRun) readyLine(t *testing.T) map[string]string {
	t.Helper()
	var ev map[string]string
	waitFor(t, "ready line", 20*time.Second, func() bool {
		select {
		case <-r.done:
			t.Fatalf("engine exited before ready: code %d err %v out %q", r.code, r.err, r.out.lines())
		default:
		}
		l := r.out.lines()
		return len(l) > 0 && json.Unmarshal([]byte(l[0]), &ev) == nil
	})
	return ev
}

func TestCLIReadyLineAndGracefulStop(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	dir := t.TempDir()
	run := startCLI(t, cliConfig(t, dir), []string{"--hub", hub.URL + "/"}, map[string]string{"POSTERN_HUB_TOKEN": hub.Token})
	ev := run.readyLine(t)
	if len(ev) != 3 || ev["event"] != "ready" || !strings.HasPrefix(ev["url"], "http://127.0.0.1:") || len(ev["token"]) < 40 {
		t.Fatalf("ready line: %q", run.out.lines()[0])
	}
	// Exactly the documented keys, in order.
	if l := run.out.lines()[0]; !strings.HasPrefix(l, `{"event":"ready","url":"http://127.0.0.1:`) || !strings.Contains(l, `","token":"`) {
		t.Fatalf("ready line format: %s", l)
	}
	res, err := http.Get(ev["url"] + "/api/v1/info")
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	_ = json.NewDecoder(res.Body).Decode(&info)
	res.Body.Close()
	if info["mode"] != "engine" || info["hubUrl"] != hub.URL || info["name"] != "Fake Hub" || info["engineVersion"] == "" {
		t.Fatalf("info: %v", info)
	}
	run.stop() // SIGTERM
	select {
	case <-run.done:
	case <-time.After(15 * time.Second):
		t.Fatal("engine did not stop")
	}
	if run.code != 0 || run.err != nil || len(run.out.lines()) != 1 {
		t.Fatalf("stop: code %d err %v out %q", run.code, run.err, run.out.lines())
	}
	if dirEmpty(t, dir) {
		t.Fatal("data dir must be kept after a normal stop")
	}
}

func TestCLIFlags(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	dir := t.TempDir()
	cfg := cliConfig(t, dir)
	for _, args := range [][]string{
		{"--hub", hub.URL, "--token", hub.Token},
		{"--hub", hub.URL, "--hub-token=" + hub.Token},
		{"--data-dir-typo", "x"},
		{},
	} {
		code, err := runCLI(context.Background(), cfg, args, io.Discard, env(map[string]string{"POSTERN_HUB_TOKEN": hub.Token}))
		if code != 1 || err == nil {
			t.Fatalf("%v: code %d err %v", args, code, err)
		}
	}
	if _, err := runCLI(context.Background(), cfg, []string{"--hub", hub.URL}, io.Discard, env(nil)); err == nil || !strings.Contains(err.Error(), "POSTERN_HUB_TOKEN") {
		t.Fatalf("missing token: %v", err)
	}
	// --token-file works.
	tf := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tf, []byte(hub.Token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := startCLI(t, cfg, []string{"--hub", hub.URL, "--token-file", tf}, nil)
	if ev := run.readyLine(t); ev["event"] != "ready" {
		t.Fatalf("token file: %v", ev)
	}
	run.stop()
	<-run.done
	// A Hub data directory is refused (the engine wipes its directory).
	hubDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(hubDir, "hub.db"), []byte("x"), 0o600)
	code, err := runCLI(context.Background(), cliConfig(t, hubDir), []string{"--hub", hub.URL}, io.Discard, env(map[string]string{"POSTERN_HUB_TOKEN": hub.Token}))
	if code != 1 || err == nil || !strings.Contains(err.Error(), "Hub data directory") {
		t.Fatalf("hub dir: %d %v", code, err)
	}
}

func TestCLISignedOutAtStartup(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "leftover"), []byte("x"), 0o600)
	var out syncBuffer
	code, err := runCLI(context.Background(), cliConfig(t, dir), []string{"--hub", hub.URL}, &out, env(map[string]string{"POSTERN_HUB_TOKEN": "wrong-token-0123456789abcdef"}))
	if code != ExitSignedOut || err != nil {
		t.Fatalf("code %d err %v", code, err)
	}
	if l := out.lines(); len(l) != 1 || l[0] != `{"event":"signedOut"}` {
		t.Fatalf("stdout: %q", l)
	}
	if !dirEmpty(t, dir) {
		t.Fatal("data dir not wiped")
	}
}

func TestCLISignedOutOn401WhileRunning(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	dir := t.TempDir()
	run := startCLI(t, cliConfig(t, dir), []string{"--hub", hub.URL}, map[string]string{"POSTERN_HUB_TOKEN": hub.Token})
	run.readyLine(t)
	waitFor(t, "hub ws", 10*time.Second, func() bool { return hub.WSConnections() == 1 })
	// The token stops working without any announcement; the next feed pull
	// (triggered by a hint) sees 401, the engine verifies and signs out.
	hub.Revoke(false)
	hub.SetAccountSetting("theme", "dark")
	select {
	case <-run.done:
	case <-time.After(20 * time.Second):
		t.Fatal("engine did not sign out")
	}
	if run.code != ExitSignedOut || run.err != nil {
		t.Fatalf("code %d err %v", run.code, run.err)
	}
	l := run.out.lines()
	if len(l) != 2 || l[1] != `{"event":"signedOut"}` {
		t.Fatalf("stdout: %q", l)
	}
	if !dirEmpty(t, dir) {
		t.Fatal("data dir not wiped")
	}
}

// ─── local auth ───

func TestLocalAuth(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngine(t, hub, t.TempDir())
	tok := e.Token()

	if r := call(t, e, "GET", "/api/v1/sync/bootstrap", "", nil, nil); r.status != 401 {
		t.Fatalf("anonymous: %d", r.status)
	}
	if r := call(t, e, "GET", "/api/v1/sync/bootstrap", "nope-"+tok, nil, nil); r.status != 401 {
		t.Fatalf("wrong token: %d", r.status)
	}
	if r := call(t, e, "GET", "/api/v1/sync/bootstrap", hub.Token, nil, nil); r.status != 401 {
		t.Fatalf("the Hub token must not work locally: %d", r.status)
	}
	if r := call(t, e, "GET", "/api/v1/sync/bootstrap", tok, nil, nil); r.status != 200 {
		t.Fatalf("bearer: %d %s", r.status, r.body)
	}
	// Proxied routes need the local token too.
	if r := call(t, e, "GET", "/api/v1/settings", "", nil, nil); r.status != 401 {
		t.Fatalf("anonymous proxy: %d", r.status)
	}
	// Cookie flow.
	if r := call(t, e, "GET", "/api/v1/auth/local?token=bad", "", nil, nil); r.status != 401 {
		t.Fatalf("auth/local bad: %d", r.status)
	}
	r := call(t, e, "GET", "/api/v1/auth/local?token="+url.QueryEscape(tok), "", nil, nil)
	if r.status != 302 || r.header.Get("Location") != "/" {
		t.Fatalf("auth/local: %d %v", r.status, r.header)
	}
	sc := r.header.Get("Set-Cookie")
	if !strings.HasPrefix(sc, LocalCookie+"="+tok) || !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Strict") || !strings.Contains(sc, "Path=/") {
		t.Fatalf("cookie: %q", sc)
	}
	cookie := map[string]string{"Cookie": LocalCookie + "=" + tok}
	if r := call(t, e, "GET", "/api/v1/sync/bootstrap", "", nil, cookie); r.status != 200 {
		t.Fatalf("cookie auth: %d %s", r.status, r.body)
	}
	if r := call(t, e, "GET", "/", "", nil, nil); r.status != 200 || !strings.HasPrefix(r.header.Get("Content-Type"), "text/html") {
		t.Fatalf("web UI: %d %s", r.status, r.header.Get("Content-Type"))
	}
	// CSRF: non-GET needs X-MC-Client; cross-origin is rejected.
	if r := call(t, e, "PATCH", "/api/v1/settings", "", map[string]any{}, map[string]string{"Cookie": cookie["Cookie"], "X-MC-Client": ""}); r.status != 403 || !strings.Contains(string(r.body), `"csrf"`) {
		t.Fatalf("csrf: %d %s", r.status, r.body)
	}
	if r := call(t, e, "PATCH", "/api/v1/settings", "", map[string]any{}, map[string]string{"Cookie": cookie["Cookie"], "Origin": "http://evil.test"}); r.status != 403 {
		t.Fatalf("cross-origin: %d %s", r.status, r.body)
	}
	// DNS rebinding: a non-loopback Host is refused.
	req, _ := http.NewRequest("GET", e.URL()+"/api/v1/info", nil)
	req.Host = "evil.test"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("rebinding host: %d", res.StatusCode)
	}
	// The token survives restarts (persisted sealed).
	dir := e.opts.DataDir
	e.Stop()
	e2 := startEngine(t, hub, dir)
	if e2.Token() != tok {
		t.Fatal("local token changed across restarts")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, dbFile))
	if bytes.Contains(raw, []byte(tok)) {
		t.Fatal("local token stored in plaintext")
	}
}

// ─── mirror + merged feed ───

func TestMirrorAndMergedFeed(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngine(t, hub, t.TempDir())

	b := bootstrap(t, e)
	var settings struct {
		Account map[string]any `json:"account"`
		Device  map[string]any `json:"device"`
	}
	_ = json.Unmarshal(b["settings"], &settings)
	if settings.Account["theme"] != "system" || settings.Device["cacheDays"] != float64(90) {
		t.Fatalf("settings: %s", b["settings"])
	}
	var user, device, hubInfo map[string]any
	_ = json.Unmarshal(b["user"], &user)
	_ = json.Unmarshal(b["device"], &device)
	_ = json.Unmarshal(b["hub"], &hubInfo)
	if user["id"] != hub.UserID || device["id"] != hub.DevID || device["current"] != true || hubInfo["mode"] != "engine" ||
		hubInfo["name"] != "Fake Hub" || hubInfo["hubUrl"] != hub.URL || hubInfo["engineVersion"] == nil {
		t.Fatalf("bootstrap user/device/hub: %s %s %s", b["user"], b["device"], b["hub"])
	}
	var direct map[string]any
	call(t, e, "GET", "/api/v1/info", "", nil, nil).json(t, &direct)
	if direct["mode"] != "engine" || direct["hubUrl"] != hub.URL || direct["engineVersion"] != hubInfo["engineVersion"] {
		t.Fatalf("/info vs bootstrap hub: %v %v", direct, hubInfo)
	}
	var rules []map[string]any
	_ = json.Unmarshal(b["rules"], &rules)
	if len(rules) != 1 || rules[0]["id"] != "rul_1" {
		t.Fatalf("rules: %s", b["rules"])
	}
	for _, k := range localArrayKeys {
		if string(b[k]) == "" || string(b[k]) == "null" {
			t.Fatalf("bootstrap key %s missing: %s", k, b[k])
		}
	}
	var cursor int64
	_ = json.Unmarshal(b["cursor"], &cursor)

	// Local WebSocket gets a "changes" hint for mirrored Hub changes.
	ws := dialLocalWS(t, e, e.Token())
	ws.expect(t, "hello")

	hub.SetAccountSetting("theme", "dark")
	hub.Append("rule", "upsert", "rul_9", map[string]any{"id": "rul_9", "name": "New"})
	hub.Append("rule", "delete", "rul_1", nil)
	hub.Append("thread", "upsert", "thr_hub", map[string]any{"id": "thr_hub"}) // mail plane: ignored
	hub.Append("hub", "upsert", "hub", map[string]any{"name": "Renamed Hub", "mode": "hub", "apiVersion": 1})
	ws.expect(t, "changes")

	var got []localChange
	waitFor(t, "mirrored changes in the local feed", 10*time.Second, func() bool {
		got = localChanges(t, e, cursor)
		return len(got) >= 3
	})
	byKey := map[string]localChange{}
	for _, c := range got {
		byKey[c.Entity+"/"+c.ID] = c
	}
	if c, ok := byKey["settings/account"]; !ok || !strings.Contains(string(c.Data), `"theme":"dark"`) || c.Op != "upsert" {
		t.Fatalf("settings change: %+v", got)
	}
	if c, ok := byKey["rule/rul_9"]; !ok || c.Op != "upsert" {
		t.Fatalf("rule upsert: %+v", got)
	}
	if c, ok := byKey["rule/rul_1"]; !ok || c.Op != "delete" {
		t.Fatalf("rule delete: %+v", got)
	}
	if _, ok := byKey["thread/thr_hub"]; ok {
		t.Fatal("Hub mail-plane changes must not reach the local feed")
	}
	waitFor(t, "hub info change", 10*time.Second, func() bool {
		for _, c := range localChanges(t, e, cursor) {
			if c.Entity == "hub" {
				byKey["hub/hub"] = c
				return true
			}
		}
		return false
	})
	if c := byKey["hub/hub"]; !strings.Contains(string(c.Data), `"mode":"engine"`) || !strings.Contains(string(c.Data), "Renamed Hub") {
		t.Fatalf("hub change re-emitted as: %s", c.Data)
	}
	var hb map[string]any
	_ = json.Unmarshal(bootstrap(t, e)["hub"], &hb)
	if hb["mode"] != "engine" || hb["name"] != "Renamed Hub" || hb["hubUrl"] != hub.URL {
		t.Fatalf("bootstrap hub after a Hub hub change: %v", hb)
	}
	b = bootstrap(t, e)
	_ = json.Unmarshal(b["settings"], &settings)
	_ = json.Unmarshal(b["rules"], &rules)
	if settings.Account["theme"] != "dark" || len(rules) != 1 || rules[0]["id"] != "rul_9" {
		t.Fatalf("bootstrap after changes: %s %s", b["settings"], b["rules"])
	}
	// SettingsReader for mail-core reads the mirror (with protocol defaults).
	var theme, afterArchive string
	if ok, err := e.deps.Settings.AccountSetting(context.Background(), hub.UserID, "theme", &theme); !ok || err != nil || theme != "dark" {
		t.Fatalf("AccountSetting theme: %v %v %q", ok, err, theme)
	}
	if ok, _ := e.deps.Settings.AccountSetting(context.Background(), hub.UserID, "afterArchive", &afterArchive); !ok || afterArchive != "next" {
		t.Fatalf("AccountSetting default: %v %q", ok, afterArchive)
	}
	if ok, _ := e.deps.Settings.AccountSetting(context.Background(), hub.UserID, "noSuchKey", nil); ok {
		t.Fatal("unknown key reported as found")
	}

	// Replaying the same Hub state (restart from the saved cursor) emits nothing new.
	head, _ := e.changes.Head(context.Background())
	e.kickPull()
	time.Sleep(200 * time.Millisecond)
	if h2, _ := e.changes.Head(context.Background()); h2 != head {
		t.Fatalf("idle pull emitted changes: %d → %d", head, h2)
	}
}

func TestCursorExpiredRebootstraps(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngine(t, hub, t.TempDir())
	cursor := func() int64 { h, _ := e.changes.Head(context.Background()); return h }()
	hub.AddRuleSilently(map[string]any{"id": "rul_2", "name": "Only in a bootstrap"})
	hub.ExpireCursors()
	waitFor(t, "re-bootstrap after 410", 10*time.Second, func() bool {
		for _, c := range localChanges(t, e, cursor) {
			if c.Entity == "rule" && c.ID == "rul_2" {
				return true
			}
		}
		return false
	})
}

// ─── proxy ───

func TestProxy(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngine(t, hub, t.TempDir())
	tok := e.Token()

	r := call(t, e, "POST", "/api/v1/tags?x=1", tok, map[string]any{"name": "Invoices", "color": "#cc8800"},
		map[string]string{"Cookie": LocalCookie + "=" + tok + "; other=1", "Origin": e.URL(), "X-MC-Client": "web"})
	if r.status != 200 || !strings.Contains(string(r.body), `"name":"Invoices"`) {
		t.Fatalf("proxied POST: %d %s", r.status, r.body)
	}
	if r.header.Get("Set-Cookie") != "" {
		t.Fatalf("Hub cookies must be stripped: %q", r.header.Get("Set-Cookie"))
	}
	if v := r.header.Values("X-Frame-Options"); len(v) != 1 {
		t.Fatalf("duplicate security headers: %v", v)
	}
	reqs := hub.Requests("/api/v1/tags")
	if len(reqs) != 1 {
		t.Fatalf("hub saw %d tag requests", len(reqs))
	}
	got := reqs[0]
	if got.Method != "POST" || got.Query != "x=1" || !strings.Contains(string(got.Body), "Invoices") {
		t.Fatalf("forwarded request: %+v", got)
	}
	if got.Header.Get("Authorization") != "Bearer "+hub.Token || got.Header.Get("Cookie") != "" ||
		got.Header.Get("Origin") != "" || got.Header.Get("X-MC-Client") != "web" {
		t.Fatalf("forwarded headers: %v", got.Header)
	}
	for _, v := range got.Header {
		for _, s := range v {
			if strings.Contains(s, tok) {
				t.Fatal("the local token leaked to the Hub")
			}
		}
	}
	// GET without X-MC-Client still carries one to the Hub.
	if r := call(t, e, "GET", "/api/v1/settings", tok, nil, nil); r.status != 200 {
		t.Fatalf("proxied GET: %d %s", r.status, r.body)
	}
	if h := hub.Requests("/api/v1/settings"); len(h) != 1 || h[0].Header.Get("X-MC-Client") == "" {
		t.Fatalf("GET /settings forwarded: %+v", h)
	}
	// Local routes are not proxied.
	before := len(hub.Requests(""))
	for _, p := range []string{"/api/v1/mailboxes", "/api/v1/threads?view=inbox", "/api/v1/counts", "/api/v1/info"} {
		call(t, e, "GET", p, tok, nil, nil)
	}
	for _, rq := range hub.Requests("")[before:] {
		if rq.Path == "/api/v1/mailboxes" || rq.Path == "/api/v1/threads" || rq.Path == "/api/v1/counts" {
			t.Fatalf("local route proxied: %s", rq.Path)
		}
	}
	// Hub unreachable: Hub-only routes → 503 provider_error; control-plane
	// writes are applied locally and queued (offline_test.go).
	hub.SetDown(true)
	r = call(t, e, "POST", "/api/v1/account/password", tok, map[string]any{"current": "a", "new": "b"}, nil)
	var eb struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	r.json(t, &eb)
	if r.status != 503 || eb.Error.Code != "provider_error" || eb.Error.Message != "Your Hub is unreachable" {
		t.Fatalf("hub down: %d %s", r.status, r.body)
	}
	if r := call(t, e, "POST", "/api/v1/tags", tok, map[string]any{"name": "X"}, nil); r.status != 200 || e.PendingChanges() != 1 {
		t.Fatalf("offline tag: %d %s (pending %d)", r.status, r.body, e.PendingChanges())
	}
	// Local reads keep working.
	if r := call(t, e, "GET", "/api/v1/sync/bootstrap", tok, nil, nil); r.status != 200 {
		t.Fatalf("bootstrap while the Hub is down: %d", r.status)
	}
}

func TestProxyRouteTable(t *testing.T) {
	cases := []struct {
		method, path string
		want         bool
	}{
		{"GET", "/api/v1/auth/session", true},
		{"POST", "/api/v1/auth/logout", true},
		{"GET", "/api/v1/auth/local", false},
		{"POST", "/api/v1/setup", true},
		{"PATCH", "/api/v1/account", true},
		{"GET", "/api/v1/account/security-events", true},
		{"DELETE", "/api/v1/devices/dev_1", true},
		{"POST", "/api/v1/pairing/claims/c1/approve", true},
		{"PATCH", "/api/v1/settings", true},
		{"GET", "/api/v1/admin/users", true},
		{"GET", "/api/v1/mailboxes", false},
		{"POST", "/api/v1/mailboxes", true},
		{"PATCH", "/api/v1/mailboxes/mbx_1", true},
		{"DELETE", "/api/v1/mailboxes/mbx_1", true},
		{"PUT", "/api/v1/mailboxes/mbx_1/credentials", true},
		{"POST", "/api/v1/mailboxes/mbx_1/resync", false},
		{"POST", "/api/v1/mailboxes/check", false}, // pull to refresh: the device asks the providers itself
		{"POST", "/api/v1/mailboxes/discover", true},
		{"POST", "/api/v1/mailboxes/oauth/device/start", true},
		{"GET", "/api/v1/mailboxes/oauth/device/flw_1", true},
		{"GET", "/api/v1/identities", true},
		{"PATCH", "/api/v1/spaces/spc_1", true},
		{"POST", "/api/v1/tags", true},
		{"DELETE", "/api/v1/splits/spl_1", true},
		{"GET", "/api/v1/rules", true},
		{"PATCH", "/api/v1/rules/rul_1", true},
		{"POST", "/api/v1/rules/test", false},
		{"POST", "/api/v1/rules/rul_1/apply", false},
		{"POST", "/api/v1/rules/rul_1/run", false},
		{"POST", "/api/v1/rules/import", true},
		// Rule mail (phase B) runs on the Hub only: the device proxies it.
		{"GET", "/api/v1/rules/captured", true},
		{"GET", "/api/v1/rules/captured/cus_1/eml", true},
		{"POST", "/api/v1/rules/captured/cus_1/restore", true},
		{"DELETE", "/api/v1/rules/captured/cus_1", true},
		{"GET", "/api/v1/rules/queue", true},
		{"POST", "/api/v1/rules/queue/rob_1/retry", true},
		{"POST", "/api/v1/rules/queue/rob_1/recipients", true},
		{"POST", "/api/v1/rules/queue/rob_1/restore", true},
		{"GET", "/api/v1/rules/queue/rob_1/eml", true},
		{"POST", "/api/v1/rules/activity/rac_1/undo", true},
		{"GET", "/api/v1/templates", true},
		{"POST", "/api/v1/drafts/drf_1/send", true},
		{"POST", "/api/v1/outbox/obx_1/cancel", true},
		{"POST", "/api/v1/uploads", true},
		{"GET", "/api/v1/uploads/upl_1", true},
		{"POST", "/api/v1/marks", true},
		{"GET", "/api/v1/senders", true},
		{"PUT", "/api/v1/ai/config", true},
		{"POST", "/api/v1/ai/summarize", false},
		{"POST", "/api/v1/ai/draft", false},
		{"POST", "/api/v1/ai/translate", false}, // forwarded with the device's copy of the text
		{"GET", "/api/v1/folders", false},
		// Import and export run on the Hub (it holds the credentials and the jobs).
		{"POST", "/api/v1/import", true},
		{"PUT", "/api/v1/import/imp_1/data", true},
		{"DELETE", "/api/v1/import/imp_1", true},
		{"POST", "/api/v1/folders/fld_1/export", true},
		{"GET", "/api/v1/exports/fld_1", true},
		// Reading is local: the device holds the source.
		{"GET", "/api/v1/messages/msg_1/body", false},
		{"GET", "/api/v1/messages/msg_1/attachments.zip", false},
		{"GET", "/api/v1/attachments/att_1/message", false},
		{"POST", "/api/v1/folders", true},
		{"PATCH", "/api/v1/folders/fld_1", true},
		{"PUT", "/api/v1/folders/fld_1", true},
		{"DELETE", "/api/v1/folders/fld_1", true},
		{"GET", "/api/v1/threads", false},
		{"GET", "/api/v1/threads/lookup", false},
		{"POST", "/api/v1/commands", false},
		{"GET", "/api/v1/sync/bootstrap", false},
		{"GET", "/api/v1/ws", false},
		{"GET", "/api/v1/info", false},
		{"GET", "/api/v1/vault/mailboxes", false},
		{"POST", "/api/v1/compose/prefill", false},
		{"GET", "/api/v1/contacts", false},
		{"GET", "/api/v1/subscriptions", false},
		{"GET", "/mail/inbox", false},
		{"GET", "/api/v1/nudges", false},
		{"POST", "/api/v1/nudges/thr_1/dismiss", false},
		{"POST", "/api/v1/threads/thr_1/cleanup", false},
		{"POST", "/api/v1/messages/msg_1/react", false},
		{"POST", "/api/v1/messages/msg_1/read-receipt", false},
		{"POST", "/api/v1/templates/tpl_1/use", true},
	}
	for _, c := range cases {
		if got := isProxied(c.method, c.path); got != c.want {
			t.Errorf("%s %s: proxied=%v, want %v", c.method, c.path, got, c.want)
		}
	}
}

func TestProxyStreamsAndPathCleaning(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngine(t, hub, t.TempDir())
	// An unclean path is never proxied (the local mux redirects it instead).
	r := call(t, e, "GET", "/api/v1/tags/../vault/mailboxes", e.Token(), nil, nil)
	if r.status == 200 {
		t.Fatalf("unclean path served: %d %s", r.status, r.body)
	}
	if len(hub.Requests("/api/v1/vault/mailboxes")) != 1 { // only the engine's own bootstrap fetch
		t.Fatalf("vault reached through the proxy: %d", len(hub.Requests("/api/v1/vault/mailboxes")))
	}
}

// ─── WebSocket relay ───

type localWS struct {
	c   *websocket.Conn
	ctx context.Context
}

func dialLocalWS(t *testing.T, e *Engine, token string) *localWS {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	c, _, err := websocket.Dial(ctx, strings.Replace(e.URL(), "http", "ws", 1)+"/api/v1/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	if token != "" {
		if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"auth","token":"`+token+`"}`)); err != nil {
			t.Fatal(err)
		}
	}
	return &localWS{c: c, ctx: ctx}
}

func (w *localWS) next(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	_, data, err := w.c.Read(w.ctx)
	if err != nil {
		t.Fatalf("ws read: %v", err)
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal(data, &m)
	m["_raw"] = data
	return m
}

func (w *localWS) expect(t *testing.T, typ string) map[string]json.RawMessage {
	t.Helper()
	for {
		m := w.next(t)
		if string(m["type"]) == `"`+typ+`"` {
			return m
		}
	}
}

func TestWebSocketRelay(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngine(t, hub, t.TempDir())
	waitFor(t, "hub ws", 10*time.Second, func() bool { return hub.WSConnections() == 1 })

	// Bad auth → error + close.
	bad := dialLocalWS(t, e, "wrong")
	if m := bad.next(t); string(m["type"]) != `"error"` {
		t.Fatalf("bad auth: %s", m["_raw"])
	}

	ws := dialLocalWS(t, e, e.Token())
	hello := ws.expect(t, "hello")
	if string(hello["deviceId"]) != `"`+hub.DevID+`"` {
		t.Fatalf("hello: %s", hello["_raw"])
	}
	if err := ws.c.Write(ws.ctx, websocket.MessageText, []byte(`{"type":"ping"}`)); err != nil {
		t.Fatal(err)
	}
	ws.expect(t, "pong")

	n := map[string]any{"id": "ntf_1", "kind": "mail", "title": "Alex", "body": "Hello", "messageIdHeader": "abc@x.test", "at": "2026-01-01T00:00:00.000Z"}
	hub.Notify(n)
	got := ws.expect(t, "notification")
	var gn map[string]any
	_ = json.Unmarshal(got["notification"], &gn)
	if gn["id"] != "ntf_1" || gn["messageIdHeader"] != "abc@x.test" || gn["title"] != "Alex" {
		t.Fatalf("notification: %s", got["_raw"])
	}
	hub.Send(`{"type":"pairing.request","claimId":"clm_1","deviceName":"Phone","client":"ios","expiresAt":"2026-01-01T00:00:00.000Z"}`)
	if m := ws.expect(t, "pairing.request"); string(m["claimId"]) != `"clm_1"` {
		t.Fatalf("pairing: %s", m["_raw"])
	}

	// Browser-style: cookie on the upgrade request.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	hdr := http.Header{}
	hdr.Set("Cookie", LocalCookie+"="+e.Token())
	c2, _, err := websocket.Dial(ctx, strings.Replace(e.URL(), "http", "ws", 1)+"/api/v1/ws", &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.CloseNow()
	ws2 := &localWS{c: c2, ctx: ctx}
	ws2.expect(t, "hello")

	// session.revoked from the Hub is relayed, then the engine signs out.
	dir := e.opts.DataDir
	hub.Revoke(true)
	ws.expect(t, "session.revoked")
	ws2.expect(t, "session.revoked")
	select {
	case <-e.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("engine did not stop after session.revoked")
	}
	if !e.SignedOut() || !dirEmpty(t, dir) {
		t.Fatalf("signed out %v, dir empty %v", e.SignedOut(), dirEmpty(t, dir))
	}
}

// ─── vault caching ───

func TestVaultCachingOffline(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	hub.AddMailbox(map[string]any{"id": "mbx_1", "email": "you@work.test", "provider": "imap", "status": "live"})
	hub.SetVault(map[string]any{"mailboxId": "mbx_1", "provider": "imap", "email": "you@work.test",
		"imap":     map[string]any{"host": "imap.work.test", "port": 993, "security": "tls"},
		"smtp":     map[string]any{"host": "smtp.work.test", "port": 465, "security": "tls"},
		"username": "you@work.test", "password": "s3cret-devpass", "updatedAt": "2026-01-01T00:00:00.000Z"})
	dir := t.TempDir()
	e := startEngine(t, hub, dir)
	ctx := context.Background()
	check := func(e *Engine) {
		t.Helper()
		cfg, err := e.MailboxConfig(ctx, "mbx_1")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Kind != provider.KindIMAP || cfg.Email != "you@work.test" || cfg.Creds.Password != "s3cret-devpass" ||
			cfg.Creds.Username != "you@work.test" || cfg.IMAP == nil || cfg.IMAP.Host != "imap.work.test" || cfg.SMTP.Port != 465 {
			t.Fatalf("config: %+v", cfg)
		}
	}
	check(e)
	calls := hub.VaultCalls()
	if calls != 1 {
		t.Fatalf("vault calls after start: %d", calls)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, dbFile))
	wal, _ := os.ReadFile(filepath.Join(dir, dbFile+"-wal"))
	if bytes.Contains(raw, []byte("s3cret-devpass")) || bytes.Contains(wal, []byte("s3cret-devpass")) {
		t.Fatal("credentials stored in plaintext")
	}
	if _, err := e.MailboxConfig(ctx, "mbx_unknown"); err == nil {
		t.Fatal("unknown mailbox must fail")
	}

	hub.SetDown(true)
	check(e)
	e.Stop()

	// Offline restart: cached session, mirror and credentials.
	e2 := startEngine(t, hub, dir)
	if e2.HubOnline() {
		t.Fatal("engine thinks the Hub is online")
	}
	check(e2)
	r := call(t, e2, "GET", "/api/v1/info", "", nil, nil)
	var info map[string]any
	r.json(t, &info)
	if info["name"] != "Fake Hub" || info["mode"] != "engine" {
		t.Fatalf("offline info: %s", r.body)
	}
	b := bootstrap(t, e2)
	if !strings.Contains(string(b["rules"]), "rul_1") {
		t.Fatalf("offline bootstrap: %s", b["rules"])
	}
	// The Hub comes back: the engine reconnects on its own.
	hub.SetDown(false)
	waitFor(t, "reconnect", 40*time.Second, func() bool { return hub.WSConnections() == 1 && e2.HubOnline() })

	// Sync-status/progress updates of a mailbox do not hit the vault.
	before := hub.VaultCalls()
	seq := hub.Append("mailbox", "upsert", "mbx_1", map[string]any{"id": "mbx_1", "email": "you@work.test", "provider": "imap",
		"status": "live", "backfill": map[string]any{"done": false, "progress": 0.5}})
	waitFor(t, "progress change applied", 10*time.Second, func() bool { c, _ := e2.hubCursor(ctx); return c >= seq })
	time.Sleep(100 * time.Millisecond)
	if hub.VaultCalls() != before {
		t.Fatalf("progress update fetched the vault (%d → %d)", before, hub.VaultCalls())
	}

	// A mailbox change re-fetches the vault (throttled) and a new password is used.
	hub.SetVault(map[string]any{"mailboxId": "mbx_1", "provider": "imap", "email": "you@work.test",
		"imap":     map[string]any{"host": "imap.work.test", "port": 993, "security": "tls"},
		"username": "you@work.test", "password": "new-password", "updatedAt": "2026-02-01T00:00:00.000Z"})
	hub.AddMailbox(map[string]any{"id": "mbx_1", "email": "you@work.test", "provider": "imap", "status": "connecting"})
	waitFor(t, "vault re-fetch", 45*time.Second, func() bool {
		cfg, err := e2.MailboxConfig(ctx, "mbx_1")
		return err == nil && cfg.Creds.Password == "new-password"
	})
}

func TestNewMailboxFetchesVaultFirst(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngine(t, hub, t.TempDir())
	hub.SetVault(map[string]any{"mailboxId": "mbx_2", "provider": "jmap", "email": "me@fm.test",
		"jmapSessionUrl": "https://api.fm.test/jmap/session", "token": "jmap-token", "updatedAt": "2026-01-01T00:00:00.000Z"})
	hub.AddMailbox(map[string]any{"id": "mbx_2", "email": "me@fm.test", "provider": "jmap"})
	waitFor(t, "vault entry for the new mailbox", 10*time.Second, func() bool { return e.vaultCached(context.Background(), "mbx_2") })
	cfg, err := e.MailboxConfig(context.Background(), "mbx_2")
	if err != nil || cfg.Kind != provider.KindJMAP || cfg.Creds.Token != "jmap-token" || cfg.JMAPSessionURL == "" {
		t.Fatalf("jmap config: %+v %v", cfg, err)
	}
	// Removing the mailbox drops the cached credentials.
	hub.Append("mailbox", "delete", "mbx_2", nil)
	waitFor(t, "credentials dropped", 10*time.Second, func() bool { return !e.vaultCached(context.Background(), "mbx_2") })
}

// ─── OAuth ───

func TestOAuthTokenSourcesPersistRotation(t *testing.T) {
	var mu sync.Mutex
	var seen []url.Values
	n := 0
	tokSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		seen = append(seen, r.PostForm)
		n++
		k := n
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at" + itoa(int64(k)), "token_type": "Bearer",
			"expires_in": 3600, "refresh_token": "rt-rotated-" + itoa(int64(k))})
	}))
	defer tokSrv.Close()

	hub := fakehub.New()
	defer hub.Close()
	hub.AddMailbox(map[string]any{"id": "mbx_ms", "email": "pat@outlook.test", "provider": "microsoft"})
	hub.SetVault(map[string]any{"mailboxId": "mbx_ms", "provider": "microsoft", "email": "pat@outlook.test",
		"oauth": map[string]any{"tokenUrl": tokSrv.URL, "clientId": "cid", "refreshToken": "rt-hub",
			"scopes": []string{"offline_access", "Mail.ReadWrite"}, "imapScopes": []string{"https://outlook.office.com/IMAP.AccessAsUser.All"}},
		"updatedAt": "2026-01-01T00:00:00.000Z"})
	dir := t.TempDir()
	e := startEngine(t, hub, dir)
	cfg, err := e.MailboxConfig(context.Background(), "mbx_ms")
	if err != nil || cfg.Creds.OAuth == nil || cfg.Creds.IMAPOAuth == nil || cfg.Kind != provider.KindMicrosoft {
		t.Fatalf("oauth config: %+v %v", cfg, err)
	}
	tok, err := cfg.Creds.OAuth.Token()
	if err != nil || tok.AccessToken == "" {
		t.Fatalf("token: %v %v", tok, err)
	}
	mu.Lock()
	first := seen[0]
	mu.Unlock()
	if first.Get("refresh_token") != "rt-hub" || first.Get("grant_type") != "refresh_token" {
		t.Fatalf("token request: %v", first)
	}
	if _, err := cfg.Creds.IMAPOAuth.Token(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	imapReq := seen[1]
	mu.Unlock()
	if imapReq.Get("scope") != strings.Join(microsoft.IMAPScopes, " ") || imapReq.Get("refresh_token") != "rt-hub" {
		t.Fatalf("imap token request: %v", imapReq)
	}
	// Same config again reuses the token source (no new refresh).
	cfg2, _ := e.MailboxConfig(context.Background(), "mbx_ms")
	if _, err := cfg2.Creds.OAuth.Token(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(seen) != 2 {
		t.Fatalf("token reused? %d refreshes", len(seen))
	}
	mu.Unlock()
	// The rotated refresh token is persisted and used after a restart.
	waitFor(t, "rotated refresh token stored", 5*time.Second, func() bool {
		_, rt, ok, _ := e.loadVault(context.Background(), "mbx_ms")
		return ok && strings.HasPrefix(rt, "rt-rotated-")
	})
	e.Stop()
	e2 := startEngine(t, hub, dir)
	cfg3, err := e2.MailboxConfig(context.Background(), "mbx_ms")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg3.Creds.OAuth.Token(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	last := seen[len(seen)-1]
	mu.Unlock()
	if !strings.HasPrefix(last.Get("refresh_token"), "rt-rotated-") {
		t.Fatalf("after restart the rotated refresh token must be used: %v", last)
	}
	var _ oauth2.TokenSource = cfg3.Creds.OAuth
}

// ─── control plane ───

func TestControlPlane(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngine(t, hub, t.TempDir())
	ctx := context.Background()
	yes, clear, until := true, "", "2026-12-01T09:00:00.000Z"
	marks, err := e.PutMarks(ctx, []mailapi.MarkUpdate{
		{MessageIDHeaders: []string{"a@x.test"}, Pinned: &yes, SnoozedUntil: &clear},
		{MessageIDHeaders: []string{"b@x.test"}, FollowUpAt: &until},
	})
	if err != nil || len(marks) != 2 {
		t.Fatalf("PutMarks: %v %v", marks, err)
	}
	body := string(hub.Marks()[0])
	if !strings.Contains(body, `"snoozedUntil":null`) || !strings.Contains(body, `"pinned":true`) ||
		!strings.Contains(body, `"followUpAt":"2026-12-01T09:00:00.000Z"`) || strings.Contains(body, `"muted"`) {
		t.Fatalf("marks body: %s", body)
	}
	vip := true
	s, err := e.PutSender(ctx, mailapi.SenderUpdate{Email: "boss@x.test", VIP: &vip})
	if err != nil || s.Email != "boss@x.test" || !s.VIP {
		t.Fatalf("PutSender: %+v %v", s, err)
	}
	if b := string(hub.Senders()[0]); !strings.Contains(b, `"vip":true`) || strings.Contains(b, "blocked") {
		t.Fatalf("senders body: %s", b)
	}
	up, err := e.Upload(ctx, `re"port.pdf`, "application/pdf", strings.NewReader("%PDF-1.4 data"))
	if err != nil || up.ID == "" || up.Size != 13 {
		t.Fatalf("Upload: %+v %v", up, err)
	}
	if u := hub.Uploads()[0]; u.ContentType != "application/pdf" || string(u.Data) != "%PDF-1.4 data" || !strings.Contains(u.Filename, "port.pdf") {
		t.Fatalf("upload received: %+v", u)
	}
	var tags struct {
		Tags []any `json:"tags"`
	}
	if err := e.HubJSON(ctx, "GET", "/api/v1/tags", nil, &tags); err != nil || tags.Tags == nil {
		t.Fatalf("HubJSON: %v %v", tags, err)
	}
	for _, p := range []string{"/api/v1/marks", "/api/v1/senders", "/api/v1/uploads"} {
		for _, r := range hub.Requests(p) {
			if r.Header.Get("Authorization") != "Bearer "+hub.Token || r.Header.Get("X-MC-Client") == "" {
				t.Fatalf("%s headers: %v", p, r.Header)
			}
		}
	}
	// The Hub's mark changes come back through the feed (mail-owned → Mirror).
	waitFor(t, "mark changes pulled", 10*time.Second, func() bool {
		c, _ := e.hubCursor(ctx)
		return c >= 2
	})
	// Errors keep the protocol shape; unreachable maps to 503 provider_error.
	if err := e.HubJSON(ctx, "GET", "/api/v1/nope", nil, nil); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Fatalf("hub 404: %v", err)
	}
	// Unreachable: the write is queued (mail-core applies it locally).
	hub.SetDown(true)
	_, err = e.PutMarks(ctx, []mailapi.MarkUpdate{{MessageIDHeaders: []string{"c@x.test"}, Pinned: &yes}})
	if !errors.Is(err, mailapi.ErrQueued) || e.PendingChanges() != 1 {
		t.Fatalf("unreachable: %v (pending %d)", err, e.PendingChanges())
	}
}

func TestMailboxCredsMayHaveChanged(t *testing.T) {
	base := `{"id":"m","provider":"imap","email":"a@x.test","status":"live","imap":{"host":"h","port":993,"security":"tls"},"backfill":{"done":true,"progress":1}}`
	cases := []struct {
		next string
		want bool
	}{
		{`{"id":"m","provider":"imap","email":"a@x.test","status":"live","imap":{"host":"h","port":993,"security":"tls"},"backfill":{"done":false,"progress":0.2},"lastSyncAt":"x"}`, false},
		{`{"id":"m","provider":"imap","email":"a@x.test","status":"degraded","imap":{"host":"h","port":993,"security":"tls"}}`, false},
		{`{"id":"m","provider":"imap","email":"a@x.test","status":"connecting","imap":{"host":"h","port":993,"security":"tls"}}`, true},
		{`{"id":"m","provider":"imap","email":"a@x.test","status":"live","imap":{"host":"h2","port":993,"security":"tls"}}`, true},
		{`{"id":"m","provider":"imap","email":"a@x.test","status":"live","username":"other","imap":{"host":"h","port":993,"security":"tls"}}`, true},
	}
	for i, c := range cases {
		if got := mailboxCredsMayHaveChanged(json.RawMessage(base), json.RawMessage(c.next)); got != c.want {
			t.Errorf("case %d: %v, want %v", i, got, c.want)
		}
	}
	authErr := `{"id":"m","provider":"imap","email":"a@x.test","status":"auth_error","imap":{"host":"h","port":993,"security":"tls"}}`
	if !mailboxCredsMayHaveChanged(json.RawMessage(authErr), json.RawMessage(base)) {
		t.Error("leaving auth_error must re-fetch")
	}
}

// A Hub that accepts connections but never answers must not hold up a start
// with a cached session (the mobile splash waits ≤ 10 s).
func TestFastOfflineStartWithBlackHoleHub(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	dir := t.TempDir()
	e := startEngine(t, hub, dir)
	e.Stop()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var held []net.Conn
	var mu sync.Mutex
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c) // never answer
			mu.Unlock()
		}
	}()
	defer func() {
		mu.Lock()
		for _, c := range held {
			c.Close()
		}
		mu.Unlock()
	}()
	t0 := time.Now()
	e2, err := Start(context.Background(), Options{HubURL: "http://" + ln.Addr().String(), HubToken: hub.Token, DataDir: dir, Log: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e2.cancel(); <-e2.Done() }()
	if d := time.Since(t0); d > 6*time.Second {
		t.Fatalf("offline start took %v", d)
	}
	if r := call(t, e2, "GET", "/api/v1/sync/bootstrap", e2.Token(), nil, nil); r.status != 200 || !strings.Contains(string(r.body), "rul_1") {
		t.Fatalf("cached bootstrap: %d %s", r.status, r.body)
	}
}

// A Cloudflare Access-style gateway in front of the Hub: the engine sends the
// service-token headers on every Hub request (HTTP, proxy and WebSocket), and
// without them it stays offline but keeps its data (never "signed out").
func TestEdgeHeadersThroughGateway(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	target, _ := url.Parse(hub.URL)
	rp := httputil.NewSingleHostReverseProxy(target)
	var passed atomic.Int64
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("CF-Access-Client-Id") != "id.access" || r.Header.Get("CF-Access-Client-Secret") != "s3cret" {
			http.Redirect(w, r, "https://team.cloudflareaccess.com/cdn-cgi/access/login/mail.example?redirect_url=%2F", http.StatusFound)
			return
		}
		passed.Add(1)
		rp.ServeHTTP(w, r)
	}))
	defer gateway.Close()

	dir := t.TempDir()
	e, err := Start(context.Background(), Options{HubURL: gateway.URL, HubToken: hub.Token, DataDir: dir, Log: testLogger(),
		EdgeHeaders: map[string]string{"CF-Access-Client-Id": "id.access", "CF-Access-Client-Secret": "s3cret"}})
	if err != nil {
		t.Fatalf("start with gateway token: %v", err)
	}
	select {
	case <-e.Synced():
	case <-time.After(10 * time.Second):
		t.Fatal("initial Hub sync through the gateway did not complete")
	}
	if !e.HubOnline() || passed.Load() == 0 {
		t.Fatalf("online=%v passed=%d", e.HubOnline(), passed.Load())
	}
	// A proxied control-plane route goes through the gateway too.
	if r := call(t, e, "GET", "/api/v1/settings", e.Token(), nil, nil); r.status != 200 {
		t.Fatalf("proxied call through the gateway: %d %s", r.status, r.body)
	}
	e.Stop()

	// Same device without the token: the gateway turns it away. That is
	// "Hub unreachable" (offline-first), never a sign-out.
	e2, err := Start(context.Background(), Options{HubURL: gateway.URL, HubToken: hub.Token, DataDir: dir, Log: testLogger()})
	if err != nil {
		t.Fatalf("start without gateway token: %v", err)
	}
	defer func() { e2.cancel(); <-e2.Done() }()
	if e2.HubOnline() {
		t.Fatal("engine without the gateway token reports the Hub online")
	}
	if dirEmpty(t, dir) {
		t.Fatal("the engine wiped its data after a gateway block")
	}
	if r := call(t, e2, "GET", "/api/v1/sync/bootstrap", e2.Token(), nil, nil); r.status != 200 || !strings.Contains(string(r.body), "rul_1") {
		t.Fatalf("cached bootstrap: %d %s", r.status, r.body)
	}
	if _, err := Start(context.Background(), Options{HubURL: gateway.URL, HubToken: hub.Token, DataDir: t.TempDir(), Log: testLogger(),
		EdgeHeaders: map[string]string{"Cookie": "x"}}); err == nil {
		t.Fatal("reserved gateway header accepted")
	}
}

func TestEngineInfoDropsSendWithDraft(t *testing.T) {
	out := engineInfo(json.RawMessage(`{"capabilities":["search","sendWithDraft","mailboxSets","sendLater"]}`), "http://hub", 25<<20)
	// Mailbox sets are the engine's own (it serves the lists), listed once whatever the Hub says.
	if string(out["capabilities"]) != `["search","sendLater","mailboxSets","searchTop","searchServer","attachmentList"]` {
		t.Fatalf("capabilities: %s", out["capabilities"])
	}
	// Saved searches are stored on the Hub: listed only when the Hub has them.
	if out2 := engineInfo(json.RawMessage(`{"capabilities":["savedSearches"]}`), "http://hub", 0); !strings.Contains(string(out2["capabilities"]), "savedSearches") {
		t.Fatalf("savedSearches dropped: %s", out2["capabilities"])
	}
	if string(out["maxUploadBytes"]) != "26214400" {
		t.Fatalf("maxUploadBytes: %s", out["maxUploadBytes"])
	}
}
