package clientmode

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"postern/hub/internal/clientmode/fakehub"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/fakeprovider"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

// Offline-first devices (DIRECT-MODE.md §11) against the fake Hub.

func startEngineOpts(t *testing.T, hub *fakehub.Hub, dir string, mod func(*Options)) *Engine {
	t.Helper()
	o := Options{HubURL: hub.URL, HubToken: hub.Token, DataDir: dir, Log: testLogger(), ProbeInterval: 100 * time.Millisecond}
	if mod != nil {
		mod(&o)
	}
	e, err := Start(context.Background(), o)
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

// clientID makes a valid client-generated id.
func clientID(prefix string) string { return ids.New(prefix) }

// echoHub answers control-plane writes like the Hub would (echoing the
// entity with its id) and records them.
type echoHub struct {
	mu     sync.Mutex
	writes []fakehub.Request
	reply  func(r *http.Request, body map[string]any) (int, any) // optional override
}

func (h *echoHub) handler(w http.ResponseWriter, r *http.Request, body []byte) bool {
	if r.Method == http.MethodGet || !strings.HasPrefix(r.URL.Path, "/api/v1/") ||
		r.URL.Path == "/api/v1/marks" || r.URL.Path == "/api/v1/senders" || r.URL.Path == "/api/v1/uploads" {
		return false
	}
	h.mu.Lock()
	h.writes = append(h.writes, fakehub.Request{Method: r.Method, Path: r.URL.Path, Body: body})
	reply := h.reply
	h.mu.Unlock()
	var in map[string]any
	_ = json.Unmarshal(body, &in)
	if reply != nil {
		if status, out := reply(r, in); status != 0 {
			if status == 204 {
				w.WriteHeader(204)
			} else {
				fakehub.WriteJSON(w, status, out)
			}
			return true
		}
	}
	switch {
	case r.Method == http.MethodDelete || strings.HasPrefix(r.URL.Path, "/api/v1/vault/"):
		w.WriteHeader(204)
	case r.URL.Path == "/api/v1/settings":
		return false // built in
	default:
		if in == nil {
			in = map[string]any{}
		}
		if _, ok := in["id"]; !ok {
			segs := strings.Split(r.URL.Path, "/")
			in["id"] = segs[len(segs)-1]
		}
		fakehub.WriteJSON(w, 200, in)
	}
	return true
}

func (h *echoHub) seen() []fakehub.Request {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]fakehub.Request(nil), h.writes...)
}

func goOffline(t *testing.T, hub *fakehub.Hub, e *Engine) {
	t.Helper()
	hub.SetDown(true)
	waitFor(t, "engine notices the Hub is gone", 10*time.Second, func() bool { return !e.HubOnline() })
}

func TestWriteBehindQueueAndReplay(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	eh := &echoHub{}
	hub.Handle(eh.handler)
	e := startEngineOpts(t, hub, t.TempDir(), nil)
	tok := e.Token()
	ws := dialLocalWS(t, e, tok)
	ws.expect(t, "hello")
	if st := ws.expect(t, "engine.status"); string(st["hubOnline"]) != "true" {
		t.Fatalf("initial status: %s", st["_raw"])
	}

	goOffline(t, hub, e)
	if st := ws.expect(t, "engine.status"); string(st["hubOnline"]) != "false" {
		t.Fatalf("offline status: %s", st["_raw"])
	}
	var info map[string]any
	call(t, e, "GET", "/api/v1/info", "", nil, nil).json(t, &info)
	if info["hubOnline"] != false || info["pendingChanges"] != float64(0) {
		t.Fatalf("offline info: %v", info)
	}
	// The app stays signed in: /auth/session answers from the mirror.
	if r := call(t, e, "GET", "/api/v1/auth/session", tok, nil, nil); r.status != 200 || !strings.Contains(string(r.body), hub.DevID) {
		t.Fatalf("offline session: %d %s", r.status, r.body)
	}

	// A create with a client id: applied locally, answered like the Hub.
	tagID := clientID("tag")
	r := call(t, e, "POST", "/api/v1/tags", tok, map[string]any{"id": tagID, "name": "Offline", "color": "#22aa66"}, nil)
	var tag map[string]any
	r.json(t, &tag)
	if r.status != 200 || tag["id"] != tagID || tag["name"] != "Offline" || tag["color"] != "#22aa66" {
		t.Fatalf("offline tag: %d %s", r.status, r.body)
	}
	// Repeated create → the existing entity, nothing queued twice.
	if r := call(t, e, "POST", "/api/v1/tags", tok, map[string]any{"id": tagID, "name": "Other"}, nil); r.status != 200 ||
		!strings.Contains(string(r.body), `"Offline"`) || e.PendingChanges() != 1 {
		t.Fatalf("repeated create: %d %s (pending %d)", r.status, r.body, e.PendingChanges())
	}
	if r := call(t, e, "POST", "/api/v1/tags", tok, map[string]any{"id": "tag_bad", "name": "x"}, nil); r.status != 400 {
		t.Fatalf("bad client id: %d", r.status)
	}
	if r := call(t, e, "GET", "/api/v1/tags", tok, nil, nil); !strings.Contains(string(r.body), tagID) {
		t.Fatalf("local tags: %s", r.body)
	}
	if r := call(t, e, "PATCH", "/api/v1/tags/"+tagID, tok, map[string]any{"name": "Offline 2"}, nil); r.status != 200 ||
		!strings.Contains(string(r.body), "Offline 2") {
		t.Fatalf("patch: %d %s", r.status, r.body)
	}
	r = call(t, e, "PATCH", "/api/v1/settings", tok, map[string]any{"account": map[string]any{"theme": "dark"}}, nil)
	if r.status != 200 || !strings.Contains(string(r.body), `"theme":"dark"`) || !strings.Contains(string(r.body), `"device"`) {
		t.Fatalf("settings: %d %s", r.status, r.body)
	}
	var rule map[string]any
	r = call(t, e, "POST", "/api/v1/rules", tok, map[string]any{"name": "Offline rule", "query": "subject:x", "actions": map[string]any{"archive": true}}, nil)
	r.json(t, &rule)
	if r.status != 200 || !ids.Valid(rule["id"].(string), ids.Rule) || rule["enabled"] != true || rule["matchCount"] != float64(0) {
		t.Fatalf("rule: %d %s", r.status, r.body)
	}
	// Create + delete while offline: the Hub never hears of it.
	gone := clientID("tag")
	call(t, e, "POST", "/api/v1/tags", tok, map[string]any{"id": gone, "name": "Gone"}, nil)
	if r := call(t, e, "DELETE", "/api/v1/tags/"+gone, tok, nil, nil); r.status != 204 {
		t.Fatalf("delete: %d", r.status)
	}
	// Draft create + edit fold into one create with the latest content.
	drf := clientID("drf")
	r = call(t, e, "POST", "/api/v1/drafts", tok, map[string]any{"id": drf, "identityId": nil, "to": []any{}, "cc": []any{}, "bcc": []any{},
		"subject": "First", "html": "<p>1</p>", "attachmentIds": []any{}}, nil)
	var d map[string]any
	r.json(t, &d)
	if r.status != 200 || d["id"] != drf || d["updatedAt"] == "" {
		t.Fatalf("draft: %d %s", r.status, r.body)
	}
	if r := call(t, e, "PUT", "/api/v1/drafts/"+drf, tok, map[string]any{"subject": "Second", "html": "<p>2</p>", "to": []any{},
		"cc": []any{}, "bcc": []any{}, "attachmentIds": []any{}, "identityId": nil, "baseUpdatedAt": d["updatedAt"]}, nil); r.status != 200 {
		t.Fatalf("draft edit: %d %s", r.status, r.body)
	}
	// A stale base is a conflict right away.
	if r := call(t, e, "PUT", "/api/v1/drafts/"+drf, tok, map[string]any{"subject": "X", "html": "", "to": []any{}, "cc": []any{},
		"bcc": []any{}, "attachmentIds": []any{}, "identityId": nil, "baseUpdatedAt": "2020-01-01T00:00:00.000Z"}, nil); r.status != 409 {
		t.Fatalf("stale draft edit: %d", r.status)
	}
	b := bootstrap(t, e)
	if !strings.Contains(string(b["tags"]), "Offline 2") || !strings.Contains(string(b["rules"]), "Offline rule") ||
		!strings.Contains(string(b["drafts"]), "Second") || !strings.Contains(string(b["settings"]), `"theme":"dark"`) {
		t.Fatalf("offline bootstrap: %s %s %s", b["tags"], b["rules"], b["drafts"])
	}
	call(t, e, "GET", "/api/v1/info", "", nil, nil).json(t, &info)
	if info["pendingChanges"] != float64(5) {
		t.Fatalf("pending: %v", info["pendingChanges"])
	}

	// The Hub comes back: the queue replays in order.
	hub.SetDown(false)
	waitFor(t, "queue drained", 20*time.Second, func() bool { return e.HubOnline() && e.PendingChanges() == 0 })
	var got []string
	for _, w := range eh.seen() {
		got = append(got, w.Method+" "+w.Path)
	}
	settings := hub.Requests("/api/v1/settings")
	want := []string{"POST /api/v1/tags", "PATCH /api/v1/tags/" + tagID, "PATCH /api/v1/settings", "POST /api/v1/rules", "POST /api/v1/drafts"}
	if strings.Join(got, ",") != strings.Join(want, ",") || len(settings) == 0 {
		t.Fatalf("replayed %v (settings %d), want %v", got, len(settings), want)
	}
	w := eh.seen()
	if !strings.Contains(string(w[0].Body), tagID) || !strings.Contains(string(w[4].Body), "Second") || !strings.Contains(string(w[4].Body), drf) {
		t.Fatalf("replayed bodies: %s / %s", w[0].Body, w[4].Body)
	}
	if !strings.Contains(string(settings[len(settings)-1].Body), "dark") {
		t.Fatalf("settings replay: %s", settings[len(settings)-1].Body)
	}
	for {
		st := ws.expect(t, "engine.status")
		if string(st["hubOnline"]) == "true" && string(st["pendingChanges"]) == "0" {
			break
		}
	}
}

func TestReplayDropsRejectedChange(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	eh := &echoHub{reply: func(r *http.Request, in map[string]any) (int, any) {
		if r.URL.Path == "/api/v1/tags" {
			return 409, map[string]any{"error": map[string]any{"code": "conflict", "message": "A tag with this name already exists"}}
		}
		return 0, nil
	}}
	hub.Handle(eh.handler)
	e := startEngineOpts(t, hub, t.TempDir(), nil)
	ws := dialLocalWS(t, e, e.Token())
	ws.expect(t, "hello")
	goOffline(t, hub, e)
	tagID := clientID("tag")
	call(t, e, "POST", "/api/v1/tags", e.Token(), map[string]any{"id": tagID, "name": "Dup"}, nil)
	hub.SetDown(false)
	n := ws.expect(t, "notification")
	var mn map[string]any
	_ = json.Unmarshal(n["notification"], &mn)
	if mn["kind"] != "system" || !strings.HasPrefix(mn["title"].(string), "A change couldn't be saved") || !strings.Contains(mn["body"].(string), "already exists") {
		t.Fatalf("notification: %s", n["_raw"])
	}
	// The Hub's version is restored (re-bootstrap: the tag is gone).
	waitFor(t, "local tag removed", 10*time.Second, func() bool {
		return e.PendingChanges() == 0 && !strings.Contains(string(bootstrap(t, e)["tags"]), tagID)
	})
}

func TestReplayDraftConflictKeepsBoth(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	eh := &echoHub{reply: func(r *http.Request, in map[string]any) (int, any) {
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/drafts/") {
			return 409, map[string]any{"error": map[string]any{"code": "conflict", "message": "The draft was changed on another device"}}
		}
		return 0, nil
	}}
	hub.Handle(eh.handler)
	e := startEngineOpts(t, hub, t.TempDir(), nil)
	hub.Append("draft", "upsert", "drf_01aaaaaaaaaaaaaaaaaaaaaaaa", map[string]any{"id": "drf_01aaaaaaaaaaaaaaaaaaaaaaaa", "identityId": nil,
		"to": []any{}, "cc": []any{}, "bcc": []any{}, "subject": "Plan", "html": "<p>v1</p>", "attachments": []any{},
		"createdAt": "2026-01-01T00:00:00.000Z", "updatedAt": "2026-01-01T00:00:00.000Z"})
	waitFor(t, "draft mirrored", 10*time.Second, func() bool {
		_, ok := e.mirrorGet(context.Background(), entDraft, "drf_01aaaaaaaaaaaaaaaaaaaaaaaa")
		return ok
	})
	goOffline(t, hub, e)
	r := call(t, e, "PUT", "/api/v1/drafts/drf_01aaaaaaaaaaaaaaaaaaaaaaaa", e.Token(), map[string]any{"subject": "Plan", "html": "<p>mine</p>",
		"to": []any{}, "cc": []any{}, "bcc": []any{}, "attachmentIds": []any{}, "identityId": nil, "baseUpdatedAt": "2026-01-01T00:00:00.000Z"}, nil)
	if r.status != 200 || !strings.Contains(string(r.body), "mine") {
		t.Fatalf("offline edit: %d %s", r.status, r.body)
	}
	hub.SetDown(false)
	waitFor(t, "conflict resolved", 10*time.Second, func() bool { return e.PendingChanges() == 0 && len(eh.seen()) >= 2 })
	w := eh.seen()
	if w[0].Method != "PUT" || w[1].Method != "POST" || w[1].Path != "/api/v1/drafts" {
		t.Fatalf("calls: %+v", w)
	}
	var copyDraft map[string]any
	_ = json.Unmarshal(w[1].Body, &copyDraft)
	if copyDraft["subject"] != "(conflict) Plan" || copyDraft["html"] != "<p>mine</p>" || copyDraft["id"] == "drf_01aaaaaaaaaaaaaaaaaaaaaaaa" ||
		!ids.Valid(copyDraft["id"].(string), ids.Draft) || copyDraft["baseUpdatedAt"] != nil {
		t.Fatalf("conflict copy: %s", w[1].Body)
	}
}

func TestCredentialUpsyncOnRotation(t *testing.T) {
	var mu sync.Mutex
	n := 0
	tokSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		k := n
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 3600,
			"refresh_token": "rt-rotated-" + itoa(int64(k))})
	}))
	defer tokSrv.Close()
	hub := fakehub.New()
	defer hub.Close()
	eh := &echoHub{}
	hub.Handle(eh.handler)
	hub.AddMailbox(map[string]any{"id": "mbx_ms", "email": "pat@outlook.test", "provider": "microsoft"})
	hub.SetVault(map[string]any{"mailboxId": "mbx_ms", "provider": "microsoft", "email": "pat@outlook.test",
		"oauth":     map[string]any{"tokenUrl": tokSrv.URL, "clientId": "cid", "refreshToken": "rt-hub", "scopes": []string{"offline_access"}},
		"updatedAt": "2026-01-01T00:00:00.000Z"})
	e := startEngineOpts(t, hub, t.TempDir(), nil)
	goOffline(t, hub, e)
	cfg, err := e.MailboxConfig(context.Background(), "mbx_ms")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Creds.OAuth.Token(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "upsync queued", 5*time.Second, func() bool { return e.PendingChanges() == 1 })
	hub.SetDown(false)
	waitFor(t, "upsync replayed", 10*time.Second, func() bool { return e.PendingChanges() == 0 && len(eh.seen()) >= 1 })
	seen := eh.seen() // two when the engine's own sync refreshed again
	w := seen[len(seen)-1]
	var body map[string]any
	_ = json.Unmarshal(w.Body, &body)
	oauth, _ := body["oauth"].(map[string]any)
	// The engine's own sync may refresh again (the fake Graph rejects the
	// token, so it gets a fresh one): the newest rotated token is upsynced.
	rt, _ := oauth["refreshToken"].(string)
	if w.Method != "PUT" || w.Path != "/api/v1/vault/mailboxes/mbx_ms" || !strings.HasPrefix(rt, "rt-rotated-") || body["obtainedAt"] == nil {
		t.Fatalf("upsync: %s %s %s", w.Method, w.Path, w.Body)
	}
}

func TestOfflineDiscover(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	e := startEngineOpts(t, hub, t.TempDir(), func(o *Options) {
		o.Discover = func(_ context.Context, email string) (provider.DiscoverResult, error) {
			return provider.DiscoverResult{Email: email, Kind: provider.KindGmail, Label: "Gmail",
				AuthMethods: []provider.AuthMethod{provider.AuthOAuth, provider.AuthPassword},
				IMAP:        &provider.ServerConfig{Host: "imap.gmail.com", Port: 993, Security: provider.SecurityTLS}}, nil
		}
	})
	goOffline(t, hub, e)
	r := call(t, e, "POST", "/api/v1/mailboxes/discover", e.Token(), map[string]any{"email": "me@gmail.test"}, nil)
	var out map[string]any
	r.json(t, &out)
	if r.status != 200 || out["provider"] != "imap" || len(out["authMethods"].([]any)) != 1 || out["authMethods"].([]any)[0] != "password" {
		t.Fatalf("offline discover: %d %s", r.status, r.body)
	}
	// Hub-only routes: exactly 503 provider_error.
	if r := call(t, e, "GET", "/api/v1/devices", e.Token(), nil, nil); r.status != 503 || !strings.Contains(string(r.body), "provider_error") {
		t.Fatalf("hub-only route offline: %d %s", r.status, r.body)
	}
	_ = url.Values{}
}

func TestOfflineMicrosoftDeviceFlow(t *testing.T) {
	var mu sync.Mutex
	polls := 0
	ms := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/devicecode":
			_ = json.NewEncoder(w).Encode(map[string]any{"device_code": "dc-" + r.PostForm.Get("client_id"), "user_code": "ABCD-EFGH",
				"verification_uri": "https://microsoft.test/devicelogin", "expires_in": 600, "interval": 1})
		case "/token":
			if r.PostForm.Get("grant_type") == "refresh_token" {
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at-refresh", "token_type": "Bearer", "expires_in": 3600})
				return
			}
			mu.Lock()
			polls++
			n := polls
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at-device-" + itoa(int64(n)), "token_type": "Bearer",
				"expires_in": 3600, "refresh_token": "rt-device-" + itoa(int64(n))})
		case "/me":
			email := "pat@outlook.test"
			if r.Header.Get("Authorization") == "Bearer at-device-2" {
				email = "new@outlook.test"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"mail": email})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ms.Close()
	hub := fakehub.New()
	defer hub.Close()
	hub.AddMailbox(map[string]any{"id": "mbx_ms", "email": "pat@outlook.test", "provider": "microsoft", "status": "auth_error"})
	hub.SetVault(map[string]any{"mailboxId": "mbx_ms", "provider": "microsoft", "email": "pat@outlook.test",
		"oauth": map[string]any{"tokenUrl": ms.URL + "/token", "clientId": "cid", "refreshToken": "rt-hub",
			"scopes": []string{"offline_access", "https://graph.microsoft.com/Mail.ReadWrite"}}, "updatedAt": "2026-01-01T00:00:00.000Z"})
	a1, a2 := fakeprovider.New("pat@outlook.test"), fakeprovider.New("new@outlook.test")
	a1.Kind, a2.Kind = provider.KindMicrosoft, provider.KindMicrosoft
	e := startEngineOpts(t, hub, t.TempDir(), func(o *Options) {
		o.GraphMeURL = ms.URL + "/me"
		o.Registry = fakeprovider.Registry(a1, a2)
	})
	goOffline(t, hub, e)
	tok := e.Token()
	runFlow := func(body map[string]any) map[string]any {
		t.Helper()
		r := call(t, e, "POST", "/api/v1/mailboxes/oauth/device/start", tok, body, nil)
		var start map[string]any
		r.json(t, &start)
		if r.status != 200 || start["userCode"] != "ABCD-EFGH" || start["flowId"] == nil {
			t.Fatalf("device start offline: %d %s", r.status, r.body)
		}
		var st map[string]any
		waitFor(t, "device flow complete", 10*time.Second, func() bool {
			call(t, e, "GET", "/api/v1/mailboxes/oauth/device/"+start["flowId"].(string), tok, nil, nil).json(t, &st)
			return st["status"] != "pending"
		})
		if st["status"] != "complete" || st["mailbox"] == nil {
			t.Fatalf("flow: %v", st)
		}
		return st["mailbox"].(map[string]any)
	}
	// Re-authenticate the existing mailbox.
	if mb := runFlow(map[string]any{"provider": "microsoft", "mailboxId": "mbx_ms"}); mb["id"] != "mbx_ms" {
		t.Fatalf("re-auth mailbox: %v", mb)
	}
	_, rt, _, _ := e.loadVault(context.Background(), "mbx_ms")
	if rt != "rt-device-1" || e.PendingChanges() != 1 {
		t.Fatalf("re-auth stored %q (pending %d)", rt, e.PendingChanges())
	}
	// Add a new mailbox.
	mb := runFlow(map[string]any{"provider": "microsoft"})
	if mb["email"] != "new@outlook.test" || !ids.Valid(mb["id"].(string), ids.Mailbox) {
		t.Fatalf("new mailbox: %v", mb)
	}
	eh := &echoHub{}
	hub.Handle(eh.handler)
	hub.SetDown(false)
	waitFor(t, "replayed", 10*time.Second, func() bool { return e.PendingChanges() == 0 && len(eh.seen()) == 2 })
	w := eh.seen()
	if w[0].Path != "/api/v1/vault/mailboxes/mbx_ms" || !strings.Contains(string(w[0].Body), "rt-device-1") ||
		w[1].Path != "/api/v1/mailboxes" || !strings.Contains(string(w[1].Body), `"kind":"oauth"`) || !strings.Contains(string(w[1].Body), "rt-device-2") {
		t.Fatalf("replayed: %s %s / %s %s", w[0].Path, w[0].Body, w[1].Path, w[1].Body)
	}
}

// A Hub behind Cloudflare whose tunnel or origin is down: Cloudflare itself
// answers, with its own status codes (530 "error code: 1033" for a dead
// tunnel, 520–527 for origin trouble) and no Hub JSON. For a device that is
// the same as an unreachable Hub: go offline, keep working, never show
// Cloudflare's error to the user.
func TestCloudflareOriginDownIsOffline(t *testing.T) {
	for _, status := range []int{530, 521, 522, 523, 524} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			hub := fakehub.New()
			defer hub.Close()
			target, _ := url.Parse(hub.URL)
			rp := httputil.NewSingleHostReverseProxy(target)
			var down atomic.Bool
			gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if down.Load() {
					w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
					w.WriteHeader(status)
					io.WriteString(w, "error code: 1033")
					return
				}
				rp.ServeHTTP(w, r)
			}))
			defer gw.Close()
			e, err := Start(context.Background(), Options{HubURL: gw.URL, HubToken: hub.Token, DataDir: t.TempDir(), Log: testLogger(), ProbeInterval: 100 * time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { e.cancel(); <-e.Done() }()
			select {
			case <-e.Synced():
			case <-time.After(10 * time.Second):
				t.Fatal("initial Hub sync did not complete")
			}

			down.Store(true)
			hub.SetDown(true) // also drops the open WebSocket
			waitFor(t, "engine notices the Hub is gone", 10*time.Second, func() bool { return !e.HubOnline() })
			// It must stay offline: Cloudflare's answer is not "the Hub is there".
			for i := 0; i < 20; i++ {
				time.Sleep(50 * time.Millisecond)
				if e.HubOnline() {
					t.Fatalf("engine flipped back online on a Cloudflare %d", status)
				}
			}
			// Account routes answer from the device's copy, not with Cloudflare's error.
			if r := call(t, e, "GET", "/api/v1/settings", e.Token(), nil, nil); r.status != 200 {
				t.Fatalf("settings while the tunnel is down: %d %s", r.status, r.body)
			}

			down.Store(false)
			hub.SetDown(false)
			waitFor(t, "engine reconnects", 10*time.Second, func() bool { return e.HubOnline() })
		})
	}
}

// A Hub that answers slowly must not hold up the app's command queue: a
// snooze (a Hub-owned write) gives up waiting after controlWait and goes
// write-behind, like when the Hub is away (D-032).
func TestSlowHubDoesNotBlockControlCommands(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	var slow atomic.Bool
	release := make(chan struct{})
	hub.Handle(func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		if slow.Load() && r.Method == http.MethodPost && r.URL.Path == "/api/v1/marks" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		return false
	})
	e := startEngineOpts(t, hub, t.TempDir(), nil)
	until := "2031-01-02T03:04:05.000Z"
	update := []mailapi.MarkUpdate{{MessageIDHeaders: []string{"slow@x"}, SnoozedUntil: &until}}

	// Fast Hub: answered directly.
	if marks, err := e.PutMarks(context.Background(), update); err != nil || len(marks) != 1 {
		t.Fatalf("direct write: %v %v", marks, err)
	}
	slow.Store(true)
	start := time.Now()
	_, err := e.PutMarks(context.Background(), update)
	took := time.Since(start)
	if !errors.Is(err, mailapi.ErrQueued) {
		t.Fatalf("slow Hub: err = %v, want the write queued", err)
	}
	if took > controlWait+2*time.Second {
		t.Fatalf("waited %v for a slow Hub (limit %v)", took, controlWait)
	}
	if e.PendingChanges() != 1 {
		t.Fatalf("pending changes = %d", e.PendingChanges())
	}
	// The Hub answers again: the queued write is replayed.
	slow.Store(false)
	close(release)
	waitFor(t, "queued mark replayed", 10*time.Second, func() bool { return e.PendingChanges() == 0 })
}

// D-017: with a session confirmed for this very Hub and token, the engine
// starts without waiting for the Hub, then checks the session: a revoked
// token still signs it out. Another token waits for the Hub as before.
func TestCachedSessionStartsWithoutWaiting(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	dir := t.TempDir()
	first, err := Start(context.Background(), Options{HubURL: hub.URL, HubToken: hub.Token, DataDir: dir, Log: testLogger(), ProbeInterval: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	first.cancel()
	<-first.Done()

	var slow atomic.Bool
	slow.Store(true)
	hub.Handle(func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		if r.URL.Path == "/api/v1/auth/session" && slow.Load() {
			select {
			case <-time.After(5 * time.Second):
			case <-r.Context().Done():
			}
		}
		return false
	})
	began := time.Now()
	e, err := Start(context.Background(), Options{HubURL: hub.URL, HubToken: hub.Token, DataDir: dir, Log: testLogger(), ProbeInterval: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(began); d > 1500*time.Millisecond {
		t.Fatalf("start with a confirmed session took %v", d)
	}
	e.cancel()
	<-e.Done()

	// Revoked meanwhile: starts, then signs out.
	slow.Store(false)
	hub.Revoke(false)
	e, err = Start(context.Background(), Options{HubURL: hub.URL, HubToken: hub.Token, DataDir: dir, Log: testLogger(), ProbeInterval: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-e.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("a revoked token did not sign the engine out")
	}
	if !e.SignedOut() {
		t.Fatal("stopped without signing out")
	}
}

func TestReplayKeepsChangeWhileHubBusyOrLocked(t *testing.T) {
	for _, status := range []int{http.StatusRequestTimeout, http.StatusLocked, http.StatusTooEarly, http.StatusTooManyRequests} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			hub := fakehub.New()
			defer hub.Close()
			var refusals atomic.Int32
			eh := &echoHub{reply: func(r *http.Request, in map[string]any) (int, any) {
				if r.URL.Path == "/api/v1/tags" && refusals.Add(1) <= 3 {
					return status, map[string]any{"error": map[string]any{"code": "busy", "message": "Try again later"}}
				}
				return 0, nil
			}}
			hub.Handle(eh.handler)
			e := startEngineOpts(t, hub, t.TempDir(), nil)
			goOffline(t, hub, e)
			tagID := clientID("tag")
			call(t, e, "POST", "/api/v1/tags", e.Token(), map[string]any{"id": tagID, "name": "Kept"}, nil)
			hub.SetDown(false)
			waitFor(t, "queued tag replayed", 15*time.Second, func() bool {
				return refusals.Load() > 0 && e.PendingChanges() == 0
			})
			if !strings.Contains(string(bootstrap(t, e)["tags"]), tagID) {
				t.Fatalf("the queued tag was dropped after a %d", status)
			}
		})
	}
}
