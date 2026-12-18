package clientmode

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"postern/hub/internal/app"
	"postern/hub/internal/config"
	"postern/hub/internal/zakeys"
)

// A real Hub with an encryption password restarts and locks; the engine
// learns it from the hello, can't unlock without the account key, and
// unlocks the Hub by itself once the app hands it the key.
func TestEngineUnlocksLockedHub(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	cfg, _, err := config.Load([]string{"--data-dir", t.TempDir(), "--dev", "--log-level", "error"})
	if err != nil {
		t.Fatal(err)
	}
	cfg.ZeroAccess = true

	// One URL for both runs of the Hub.
	var handler atomic.Pointer[http.Handler]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { (*handler.Load()).ServeHTTP(w, r) }))
	defer srv.Close()
	startHub := func() (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		h, err := app.Build(ctx, cfg, testLogger())
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for _, fn := range []func(context.Context) error{h.Platform.Run, h.Mail.Run} {
			wg.Add(1)
			go func(fn func(context.Context) error) { defer wg.Done(); _ = fn(ctx) }(fn)
		}
		hd := h.Server.Handler()
		handler.Store(&hd)
		return func() {
			srv.CloseClientConnections()
			cancel()
			wg.Wait()
			_ = h.Platform.Close()
			h.Close()
		}
	}
	stop := startHub()

	const pw = "correct-horse-battery-staple"
	hub := hubAPI{t: t, base: srv.URL}
	var auth struct {
		Token string `json:"token"`
		User  struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	hub.must("POST", "/api/v1/setup", map[string]any{"hubName": "ZA", "name": "Pat", "email": "pat@example.test",
		"password": pw, "client": "ios", "deviceName": "Setup phone"}, &auth)
	hub.token = auth.Token
	uid := auth.User.ID

	// Turn on the encryption password (what a device does).
	var dk struct{ Key string }
	hub.must("POST", "/api/v1/account/encryption/key", map[string]any{"password": pw}, &dk)
	dek, _ := base64.StdEncoding.DecodeString(dk.Key)
	prm := zakeys.Params{Salt: zakeys.Random(16), T: 2, M: 32 * 1024, P: 1}
	keys := zakeys.Derive(pw, prm)
	K, rec := zakeys.Random(32), zakeys.Random(32)
	enc := base64.StdEncoding.EncodeToString
	hub.must("POST", "/api/v1/account/encryption", map[string]any{
		"password": pw, "authKey": keys.AuthKey,
		"kdf":              map[string]any{"kdf": "argon2id", "salt": enc(prm.Salt), "t": prm.T, "m": prm.M, "p": prm.P},
		"wrappedK":         enc(zakeys.Seal(keys.PwKey, K, zakeys.AADAccountKey(uid))),
		"wrappedKRecovery": enc(zakeys.Seal(rec, K, zakeys.AADAccountKeyRecovery(uid))),
		"recoveryAuth":     zakeys.RecoveryAuth(rec),
		"wrappedDek":       enc(zakeys.Seal(K, dek, zakeys.AADDataKey(uid))),
		"kcv":              enc(zakeys.KCV(dek)),
	}, nil)
	var login struct {
		Token string `json:"token"`
	}
	hub.must("POST", "/api/v1/auth/login", map[string]any{"email": "pat@example.test", "password": keys.AuthKey,
		"client": "ios", "deviceName": "Engine phone"}, &login)

	// The Hub restarts: the user's data is locked.
	stop()
	stop = startHub()
	defer func() { stop() }()
	locked := func() bool {
		var st struct {
			Locked bool `json:"locked"`
		}
		hub.must("GET", "/api/v1/account/encryption", nil, &st)
		return st.Locked
	}
	if !locked() {
		t.Fatal("the Hub did not lock after the restart")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e, err := Start(ctx, Options{HubURL: srv.URL, HubToken: login.Token, DataDir: t.TempDir(), Log: testLogger()})
	if err != nil {
		t.Fatalf("start engine: %v", err)
	}
	defer func() { e.cancel(); <-e.Done() }()
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s", what)
	}
	// Without the key: it knows the Hub is locked, and tells the apps in its hello.
	waitFor("the engine to see the lock", e.HubLocked)
	var hello struct {
		Locked bool `json:"locked"`
	}
	if b := engineHello(t, e); json.Unmarshal(b, &hello) != nil || !hello.Locked {
		t.Fatalf("engine hello: %s", b)
	}
	if !locked() {
		t.Fatal("unlocked without the key")
	}

	// Another device unlocks the Hub (here: the data key directly): the engine notices.
	hub.must("POST", "/api/v1/account/unlock", map[string]any{"key": enc(dek)}, nil)
	e.kickUnlock()
	waitFor("the engine to notice the unlock elsewhere", func() bool { return !e.HubLocked() })
	stop()
	stop = startHub()
	waitFor("the engine to see the lock again", e.HubLocked)

	// A wrong key does nothing; the right one unlocks.
	e.SetAccountKey(zakeys.Random(32))
	time.Sleep(300 * time.Millisecond)
	if !locked() {
		t.Fatal("unlocked with a wrong key")
	}
	eng := hubAPI{t: t, base: e.URL(), token: e.Token()}
	if code, _ := eng.do("PUT", "/api/v1/engine/account-key", map[string]any{"key": "c2hvcnQ="}); code != 400 {
		t.Fatalf("short key: %d", code)
	}
	eng.must("PUT", "/api/v1/engine/account-key", map[string]any{"key": enc(K)}, nil)
	waitFor("the Hub to unlock", func() bool { return !locked() })
	waitFor("the engine to clear the lock", func() bool { return !e.HubLocked() })

	// Restart again, this time with no key on the device: the app asks for the
	// password and the engine unlocks with it, returning K to keep.
	eng.must("PUT", "/api/v1/engine/account-key", map[string]any{"key": ""}, nil)
	stop()
	stop = startHub()
	waitFor("the engine to see the second lock", e.HubLocked)
	if code, _ := eng.do("POST", "/api/v1/engine/unlock", map[string]any{"password": "wrong password"}); code != 403 {
		t.Fatalf("wrong password: %d", code)
	}
	var got struct {
		AccountKey string `json:"accountKey"`
	}
	eng.must("POST", "/api/v1/engine/unlock", map[string]any{"password": pw}, &got)
	if got.AccountKey != enc(K) || locked() || e.HubLocked() {
		t.Fatalf("password unlock: key ok %v, hub locked %v, engine locked %v", got.AccountKey == enc(K), locked(), e.HubLocked())
	}

	// A typed password on a password-checked route goes to the Hub as the
	// derived key (the Hub never sees the password itself).
	var key struct{ Key string }
	eng.must("POST", "/api/v1/account/encryption/key", map[string]any{"password": pw}, &key)
	if key.Key != enc(dek) {
		t.Fatal("data key via the engine differs")
	}
	if code, _ := eng.do("POST", "/api/v1/account/encryption/key", map[string]any{"password": "nope nope nope"}); code < 400 {
		t.Fatalf("wrong password via the engine: %d", code)
	}

	// A client that derived the proof itself marks it: the engine passes it on as is.
	req, _ := http.NewRequest("POST", e.URL()+"/api/v1/account/encryption/key", strings.NewReader(`{"password":"`+keys.AuthKey+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.Token())
	req.Header.Set("X-MC-Client", "ios")
	req.Header.Set("X-Postern-Password-Proof", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("pre-derived proof via the engine: %d", res.StatusCode)
	}
}

// engineHello connects to the engine's WebSocket like an app and returns its hello.
func engineHello(t *testing.T, e *Engine) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	hdr := http.Header{}
	hdr.Set("Cookie", LocalCookie+"="+e.Token())
	c, _, err := websocket.Dial(ctx, strings.Replace(e.URL(), "http", "ws", 1)+"/api/v1/ws", &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
