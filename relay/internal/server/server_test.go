package server_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/relay/internal/apns"
	"postern/relay/internal/push"
	"postern/relay/internal/server"
	"postern/relay/internal/store"
)

const iosToken = "00fc13adff785122b4ad28809a3420982341241421348097878e577c991de8f0"
const androidToken = "dGVzdC1mY20tdG9rZW4tMTIzNDU2Nzg5MA:APA91bExample"

// fakeSender records messages and answers from a per-token map.
type fakeSender struct {
	mu       sync.Mutex
	got      []push.Message
	outcomes map[string]push.Outcome
}

func (f *fakeSender) Send(ctx context.Context, hubID string, m push.Message) push.Outcome {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, m)
	if o, ok := f.outcomes[m.Token]; ok {
		return o
	}
	return push.Outcome{OK: true}
}

type env struct {
	t     *testing.T
	ts    *httptest.Server
	store *store.Store
	srv   *server.Server
	ios   *fakeSender
	and   *fakeSender
	logs  *bytes.Buffer
	now   *time.Time
}

func newEnv(t *testing.T, mutate func(*server.Options)) *env {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	e := &env{t: t, store: st, ios: &fakeSender{}, and: &fakeSender{}, logs: &bytes.Buffer{}, now: &now}
	opt := server.Options{
		Store:              st,
		Log:                slog.New(slog.NewJSONHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Senders:            map[string]push.Sender{"ios": e.ios, "android": e.and},
		RegistrationOpen:   true,
		MaxPushPerMinute:   120,
		MaxRegisterPerHour: 10,
		Version:            "test",
		Now:                func() time.Time { return *e.now },
	}
	if mutate != nil {
		mutate(&opt)
	}
	e.srv = server.New(opt)
	e.ts = httptest.NewServer(e.srv.Handler())
	t.Cleanup(e.ts.Close)
	return e
}

func (e *env) do(method, path, secret string, body any) (*http.Response, map[string]any) {
	e.t.Helper()
	var rd io.Reader
	if s, ok := body.(string); ok {
		rd = strings.NewReader(s)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func (e *env) register() (id, secret string) {
	e.t.Helper()
	resp, out := e.do("POST", "/v1/register", "", map[string]string{"hubName": "Smith Family Mail", "version": "1.0.0"})
	if resp.StatusCode != 200 {
		e.t.Fatalf("register: %d %v", resp.StatusCode, out)
	}
	return out["hubId"].(string), out["hubSecret"].(string)
}

func msg(platform, token string) push.Message {
	return push.Message{Platform: platform, Token: token, Payload: push.Payload{Type: "mail"}, Priority: "high"}
}

func results(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	raw, ok := out["results"].([]any)
	if !ok {
		t.Fatalf("no results in %v", out)
	}
	var rs []map[string]any
	for _, r := range raw {
		rs = append(rs, r.(map[string]any))
	}
	return rs
}

func TestHealthz(t *testing.T) {
	e := newEnv(t, nil)
	resp, out := e.do("GET", "/healthz", "", nil)
	if resp.StatusCode != 200 || out["ok"] != true || out["apns"] != true || out["fcm"] != true {
		t.Errorf("healthz %d %v", resp.StatusCode, out)
	}
}

func TestRegisterStoresOnlyHash(t *testing.T) {
	e := newEnv(t, nil)
	id, secret := e.register()
	if !strings.HasPrefix(id, "hub_") || len(secret) < 40 {
		t.Fatalf("id %q secret len %d", id, len(secret))
	}
	h, err := e.store.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if h.SecretHash == secret || h.SecretHash != store.HashSecret(secret) {
		t.Error("store must keep only the secret's hash")
	}
	if h.Name != "Smith Family Mail" || h.Version != "1.0.0" {
		t.Errorf("hub %+v", h)
	}
	if strings.Contains(e.logs.String(), secret) {
		t.Error("secret leaked into logs")
	}
}

func TestRegisterClosed(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.RegistrationOpen = false })
	resp, out := e.do("POST", "/v1/register", "", map[string]string{"hubName": "x"})
	if resp.StatusCode != 403 || out["error"].(map[string]any)["code"] != "forbidden" {
		t.Errorf("got %d %v", resp.StatusCode, out)
	}
}

func TestRegisterRateLimitedPerIP(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.MaxRegisterPerHour = 2 })
	e.register()
	e.register()
	resp, _ := e.do("POST", "/v1/register", "", map[string]string{"hubName": "x"})
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Errorf("third registration: %d retry-after %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	*e.now = e.now.Add(31 * time.Minute) // refills one registration
	if resp, _ := e.do("POST", "/v1/register", "", map[string]string{"hubName": "x"}); resp.StatusCode != 200 {
		t.Errorf("after refill: %d", resp.StatusCode)
	}
}

// Behind Cloudflare every request comes from cloudflared on the same host: the limit has to
// count the caller in CF-Connecting-IP, or all Hubs would share one bucket.
func TestRegisterRateLimitedPerClientIPHeader(t *testing.T) {
	e := newEnv(t, func(o *server.Options) {
		o.MaxRegisterPerHour = 1
		o.TrustProxy = true
		o.ClientIPHeader = "CF-Connecting-IP"
	})
	reg := func(ip string) int {
		req, _ := http.NewRequest("POST", e.ts.URL+"/v1/register", strings.NewReader(`{"hubName":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		if ip != "" {
			req.Header.Set("CF-Connecting-IP", ip)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if a, b := reg("203.0.113.1"), reg("203.0.113.2"); a != 200 || b != 200 {
		t.Errorf("two callers: %d %d, want both 200", a, b)
	}
	if got := reg("203.0.113.1"); got != 429 {
		t.Errorf("same caller again: %d, want 429", got)
	}
	// Not an IP (or missing): falls back to the connection's address.
	if got := reg("not-an-ip"); got != 200 {
		t.Errorf("bad header, first from the connection's address: %d", got)
	}
}

func TestPushAuth(t *testing.T) {
	e := newEnv(t, nil)
	id, secret := e.register()
	body := push.Request{HubID: id, Messages: []push.Message{msg("ios", iosToken)}}

	if resp, _ := e.do("POST", "/v1/push", "", body); resp.StatusCode != 401 {
		t.Errorf("no secret: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/v1/push", "wrong", body); resp.StatusCode != 401 {
		t.Errorf("wrong secret: %d", resp.StatusCode)
	}
	other := push.Request{HubID: "hub_doesnotexist", Messages: body.Messages}
	if resp, _ := e.do("POST", "/v1/push", secret, other); resp.StatusCode != 401 {
		t.Errorf("unknown hub: %d", resp.StatusCode)
	}
	if err := e.store.SetDisabled(context.Background(), id, true); err != nil {
		t.Fatal(err)
	}
	if resp, _ := e.do("POST", "/v1/push", secret, body); resp.StatusCode != 403 {
		t.Errorf("disabled hub: %d", resp.StatusCode)
	}
	if len(e.ios.got) != 0 {
		t.Error("nothing should have been sent")
	}
}

func TestPushFanOutAndResults(t *testing.T) {
	e := newEnv(t, nil)
	id, secret := e.register()
	deadIOS := strings.Repeat("ab", 32)
	e.ios.outcomes = map[string]push.Outcome{deadIOS: {Unregistered: true, Err: "Unregistered", Status: 410}}
	e.and.outcomes = map[string]push.Outcome{"broken-token-xxxxxxxx": {Err: "INVALID_ARGUMENT", Status: 400}}

	req := push.Request{HubID: id, Messages: []push.Message{
		msg("ios", iosToken),
		msg("ios", deadIOS),
		msg("android", androidToken),
		msg("android", "broken-token-xxxxxxxx"),
		msg("ios", "not-hex!"),
		msg("windows", androidToken),
		{Platform: "ios", Token: iosToken, Payload: push.Payload{Type: "spam"}},
		{Platform: "ios", Token: iosToken, Payload: push.Payload{Type: "wake"}, CollapseKey: strings.Repeat("k", 65)},
	}}
	resp, out := e.do("POST", "/v1/push", secret, req)
	if resp.StatusCode != 200 {
		t.Fatalf("push: %d %v", resp.StatusCode, out)
	}
	rs := results(t, out)
	if len(rs) != len(req.Messages) {
		t.Fatalf("%d results for %d messages", len(rs), len(req.Messages))
	}
	type want struct {
		ok           bool
		unregistered bool
		err          string
	}
	wants := []want{
		{true, false, ""},
		{false, true, "Unregistered"},
		{true, false, ""},
		{false, false, "INVALID_ARGUMENT"},
		{false, true, push.ErrInvalidToken},
		{false, false, push.ErrInvalid},
		{false, false, push.ErrInvalid},
		{false, false, push.ErrInvalid},
	}
	for i, w := range wants {
		r := rs[i]
		errStr, _ := r["error"].(string)
		if r["ok"] != w.ok || r["unregistered"] != w.unregistered || errStr != w.err {
			t.Errorf("result %d = %v, want %+v", i, r, w)
		}
		if r["token"] != req.Messages[i].Token {
			t.Errorf("result %d token mismatch", i)
		}
		if _, present := r["unregistered"]; !present {
			t.Errorf("result %d must always carry unregistered", i)
		}
	}
	if len(e.ios.got) != 2 || len(e.and.got) != 2 {
		t.Errorf("sent ios=%d android=%d", len(e.ios.got), len(e.and.got))
	}
}

func TestPushUnconfiguredPlatform(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.Senders = map[string]push.Sender{} })
	id, secret := e.register()
	_, out := e.do("POST", "/v1/push", secret, push.Request{HubID: id, Messages: []push.Message{msg("android", androidToken)}})
	if rs := results(t, out); rs[0]["error"] != push.ErrNotConfigured || rs[0]["unregistered"] != false {
		t.Errorf("result %v", rs[0])
	}
}

func TestPushValidation(t *testing.T) {
	e := newEnv(t, nil)
	id, secret := e.register()
	if resp, _ := e.do("POST", "/v1/push", secret, "{not json"); resp.StatusCode != 400 {
		t.Errorf("bad json: %d", resp.StatusCode)
	}
	many := push.Request{HubID: id}
	for i := 0; i < 101; i++ {
		many.Messages = append(many.Messages, msg("ios", iosToken))
	}
	if resp, _ := e.do("POST", "/v1/push", secret, many); resp.StatusCode != 400 {
		t.Errorf("101 messages: %d", resp.StatusCode)
	}
	resp, out := e.do("POST", "/v1/push", secret, push.Request{HubID: id})
	if resp.StatusCode != 200 || len(out["results"].([]any)) != 0 {
		t.Errorf("empty batch: %d %v", resp.StatusCode, out)
	}
	big := strings.Repeat("x", 2<<20)
	if resp, _ := e.do("POST", "/v1/push", secret, fmt.Sprintf(`{"hubId":%q,"messages":[]}`, big)); resp.StatusCode != 413 {
		t.Errorf("huge body: %d", resp.StatusCode)
	}
}

func TestPushTruncatesPreview(t *testing.T) {
	e := newEnv(t, nil)
	id, secret := e.register()
	m := msg("ios", iosToken)
	m.Payload.Title = strings.Repeat("t", 1000)
	m.Payload.Body = strings.Repeat("b", 5000)
	e.do("POST", "/v1/push", secret, push.Request{HubID: id, Messages: []push.Message{m}})
	got := e.ios.got[0].Payload
	if n := len([]rune(got.Title)); n != server.MaxTitleRunes {
		t.Errorf("title runes %d", n)
	}
	if n := len([]rune(got.Body)); n != server.MaxBodyRunes {
		t.Errorf("body runes %d", n)
	}
}

func TestPushRateLimitPerHub(t *testing.T) {
	e := newEnv(t, func(o *server.Options) { o.MaxPushPerMinute = 3 })
	id, secret := e.register()
	id2, secret2 := e.register()
	batch := func(n int) push.Request {
		r := push.Request{HubID: id}
		for i := 0; i < n; i++ {
			r.Messages = append(r.Messages, msg("ios", iosToken))
		}
		return r
	}
	_, out := e.do("POST", "/v1/push", secret, batch(5))
	rs := results(t, out)
	var ok, limited int
	for _, r := range rs {
		if r["ok"] == true {
			ok++
		} else if r["error"] == push.ErrRateLimited {
			limited++
		}
	}
	if ok != 3 || limited != 2 {
		t.Errorf("ok=%d limited=%d, want 3/2", ok, limited)
	}
	resp, _ := e.do("POST", "/v1/push", secret, batch(1))
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Errorf("exhausted bucket: %d", resp.StatusCode)
	}
	// Another hub has its own budget.
	other := batch(1)
	other.HubID = id2
	if resp, _ := e.do("POST", "/v1/push", secret2, other); resp.StatusCode != 200 {
		t.Errorf("other hub: %d", resp.StatusCode)
	}
	*e.now = e.now.Add(time.Minute)
	if resp, _ := e.do("POST", "/v1/push", secret, batch(3)); resp.StatusCode != 200 {
		t.Errorf("after refill: %d", resp.StatusCode)
	}
}

func TestStatsFlushed(t *testing.T) {
	e := newEnv(t, nil)
	id, secret := e.register()
	e.do("POST", "/v1/push", secret, push.Request{HubID: id, Messages: []push.Message{msg("ios", iosToken), msg("android", androidToken)}})
	e.srv.Flush(context.Background())
	h, _ := e.store.Get(context.Background(), id)
	if h.Pushes != 2 || h.LastPushAt.IsZero() {
		t.Errorf("hub stats %+v", h)
	}
}

func TestLogsNeverContainContentOrTokens(t *testing.T) {
	e := newEnv(t, nil)
	e.ios.outcomes = map[string]push.Outcome{iosToken: {Err: "BadDeviceToken", Unregistered: true, Status: 400}}
	id, secret := e.register()
	m := msg("ios", iosToken)
	m.Payload.Title = "Top Secret Sender"
	m.Payload.Body = "Quarterly numbers attached"
	m.Payload.ThreadID = "thr_private123"
	a := msg("android", androidToken)
	a.Payload = m.Payload
	e.do("POST", "/v1/push", secret, push.Request{HubID: id, Messages: []push.Message{m, a}})
	logs := e.logs.String()
	for _, secretText := range []string{"Top Secret Sender", "Quarterly numbers", "thr_private123", iosToken, androidToken, secret} {
		if strings.Contains(logs, secretText) {
			t.Errorf("logs contain %q:\n%s", secretText, logs)
		}
	}
	if !strings.Contains(logs, push.TokenHint(iosToken)) {
		t.Error("failed pushes should be logged with a token hint")
	}
}

func TestUnknownRoute(t *testing.T) {
	e := newEnv(t, nil)
	if resp, _ := e.do("GET", "/v1/push", "", nil); resp.StatusCode != 405 && resp.StatusCode != 404 {
		t.Errorf("GET /v1/push: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", "/nope", "", nil); resp.StatusCode != 404 {
		t.Errorf("unknown: %d", resp.StatusCode)
	}
}

// TestEndToEndWithAPNs runs the real APNs client against an HTTP/2 fake.
func TestEndToEndWithAPNs(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	var mu sync.Mutex
	var paths []string
	fake := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Errorf("APNs fake got HTTP/%d", r.ProtoMajor)
		}
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if strings.HasSuffix(r.URL.Path, strings.Repeat("ee", 32)) {
			w.WriteHeader(410)
			fmt.Fprint(w, `{"reason":"Unregistered","timestamp":1700000000000}`)
		}
	}))
	fake.EnableHTTP2 = true
	fake.StartTLS()
	defer fake.Close()
	client, err := apns.New(apns.Config{
		KeyPEM: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}),
		KeyID:  "ABC123DEFG", TeamID: "TEAM123456", Topic: "app.postern",
		BaseURL: fake.URL, HTTPClient: fake.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, func(o *server.Options) { o.Senders = map[string]push.Sender{"ios": client} })
	id, secret := e.register()
	_, out := e.do("POST", "/v1/push", secret, push.Request{HubID: id, Messages: []push.Message{
		msg("ios", iosToken), msg("ios", strings.Repeat("ee", 32)),
	}})
	rs := results(t, out)
	if rs[0]["ok"] != true || rs[1]["unregistered"] != true || rs[1]["error"] != "Unregistered" {
		t.Errorf("results %v", rs)
	}
	if len(paths) != 2 {
		t.Errorf("APNs requests %d", len(paths))
	}
}
