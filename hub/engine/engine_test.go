package engine

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"os/signal"
	"postern/hub/internal/clientmode/fakehub"
	"syscall"
)

func status(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(Status()), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStartStopStatus(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	dir := t.TempDir()
	cfg, _ := json.Marshal(map[string]string{"hubUrl": hub.URL, "hubToken": hub.Token, "dataDir": dir, "deviceName": "Pat's iPhone", "logLevel": "error"})
	if s := status(t); s["running"] != false {
		t.Fatalf("initial status: %v", s)
	}
	out, err := Start(string(cfg))
	if err != nil {
		t.Fatal(err)
	}
	var res struct{ URL, Token string }
	if err := json.Unmarshal([]byte(out), &res); err != nil || !strings.HasPrefix(res.URL, "http://127.0.0.1:") || res.Token == "" {
		t.Fatalf("start result: %s %v", out, err)
	}
	// Idempotent: the same config returns the running engine.
	again, err := Start(string(cfg))
	if err != nil || again != out {
		t.Fatalf("second Start: %s %v (first %s)", again, err, out)
	}
	if s := status(t); s["running"] != true || s["url"] != res.URL || s["signedOut"] != false {
		t.Fatalf("running status: %v", s)
	}
	req, _ := http.NewRequest("GET", res.URL+"/api/v1/sync/bootstrap", nil)
	req.Header.Set("Authorization", "Bearer "+res.Token)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatalf("bootstrap via library engine: %d", r.StatusCode)
	}
	if !strings.Contains(r.Header.Get("Content-Type"), "json") {
		t.Fatalf("content type %q", r.Header.Get("Content-Type"))
	}
	Stop()
	Stop() // idempotent
	if s := status(t); s["running"] != false || s["signedOut"] != false {
		t.Fatalf("stopped status: %v", s)
	}
	// Restart on the same data dir works (same local token).
	out2, err := Start(string(cfg))
	if err != nil {
		t.Fatal(err)
	}
	var res2 struct{ URL, Token string }
	_ = json.Unmarshal([]byte(out2), &res2)
	if res2.Token != res.Token {
		t.Fatal("local token not persisted")
	}
	// A different config stops the running engine and starts a new one.
	dir2 := t.TempDir()
	cfg2, _ := json.Marshal(map[string]string{"hubUrl": hub.URL, "hubToken": hub.Token, "dataDir": dir2, "logLevel": "error"})
	out3, err := Start(string(cfg2))
	if err != nil {
		t.Fatal(err)
	}
	var res3 struct{ URL, Token string }
	_ = json.Unmarshal([]byte(out3), &res3)
	if res3.URL == res2.URL || res3.Token == res2.Token {
		t.Fatalf("new config must start a new engine: %s vs %s", out3, out2)
	}
	if r, err := http.Get(res2.URL + "/api/v1/info"); err == nil {
		r.Body.Close()
		t.Fatal("the previous engine is still serving")
	}
	if s := status(t); s["running"] != true || s["url"] != res3.URL {
		t.Fatalf("status after restart: %v", s)
	}
	dir = dir2

	// Revocation: the engine stops by itself and wipes its data.
	hub.Revoke(true)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) && status(t)["signedOut"] != true {
		time.Sleep(20 * time.Millisecond)
	}
	if s := status(t); s["signedOut"] != true || s["running"] != false {
		t.Fatalf("after revoke: %v", s)
	}
	waitEmpty(t, dir)
}

func TestStartSignedOut(t *testing.T) {
	hub := fakehub.New()
	defer hub.Close()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "old"), []byte("x"), 0o600)
	cfg, _ := json.Marshal(map[string]string{"hubUrl": hub.URL, "hubToken": "invalid-token-0123456789abcdef", "dataDir": dir, "logLevel": "error"})
	if _, err := Start(string(cfg)); err == nil || err.Error() != "signedOut" {
		t.Fatalf("err %v", err)
	}
	if s := status(t); s["signedOut"] != true || s["running"] != false {
		t.Fatalf("status: %v", s)
	}
	waitEmpty(t, dir)
	if _, err := Start(`{"hubUrl":"ftp://x"}`); err == nil {
		t.Fatal("bad config accepted")
	}
	if _, err := Start(`not json`); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

func waitEmpty(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		ents, _ := os.ReadDir(dir)
		if len(ents) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("data dir not wiped")
}

// A SIGPIPE on the main thread can hang the whole app (see init).
func TestBrokenPipesRaiseNoSignal(t *testing.T) {
	if !signal.Ignored(syscall.SIGPIPE) {
		t.Fatal("SIGPIPE is not ignored in the app's process")
	}
}
