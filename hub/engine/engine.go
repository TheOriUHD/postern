// Package engine is the gomobile-friendly entry point to the device mail
// engine (docs/dev/DIRECT-MODE.md §9). It runs the same engine as `hub
// engine` in-process, listening on 127.0.0.1 (random port). Only simple
// types cross the boundary (gomobile bind: string, error).
//
//	url+token, err := engine.Start(`{"hubUrl":"https://hub.example","hubToken":"…","dataDir":"/…/engine","deviceName":"Pat's iPhone"}`)
//	engine.Status() // {"running":true,"url":"http://127.0.0.1:53411","signedOut":false,"hubOnline":true}
//	engine.Stop()
//
// After a sign-out by the Hub (revoked device, invalid token) the engine
// stops by itself, wipes dataDir and Status reports "signedOut": true.
package engine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"postern/hub/internal/clientmode"
)

// A signal that reaches an app's main thread while it waits for the window
// system hangs the app for good on iOS 27 and macOS 27 (the wait in libdispatch
// is interrupted and never woken again), and iOS then stops responding to
// gestures too. An answer written to a connection the app has already closed (a
// contact search cancelled by the next letter, connections that died while the
// app was suspended) raises SIGPIPE, which mostly lands on that thread. The
// write reports EPIPE anyway, so the signal is never wanted. The Go runtime's
// own signal, SIGURG, is switched off where the engine is built
// (apps/mobile/scripts/build-engine.sh, asyncpreemptoff).
func init() { signal.Ignore(syscall.SIGPIPE) }

type startConfig struct {
	HubURL     string `json:"hubUrl"`
	HubToken   string `json:"hubToken"`
	DataDir    string `json:"dataDir"`
	DeviceName string `json:"deviceName"`
	// Listen is optional (default 127.0.0.1:0).
	Listen string `json:"listen"`
	// LogLevel is optional: debug, info (default), warn, error.
	LogLevel string `json:"logLevel"`
	// EdgeHeaders is optional: headers for an access gateway in front of the
	// Hub (Cloudflare Access service token), sent on every Hub request.
	EdgeHeaders map[string]string `json:"edgeHeaders"`
	// AccountKey is optional (zero-access): the account key from the app's
	// secure storage, base64. Not part of the config identity: a new key goes
	// to the running engine (SetAccountKey).
	AccountKey string `json:"accountKey"`
}

var (
	mu         sync.Mutex
	current    *clientmode.Engine
	currentKey string // identity of the running engine's config
	lastErr    string
	signedOut  bool
)

// configKey identifies a configuration for idempotent Start calls.
func configKey(c startConfig) string {
	dir := c.DataDir
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	eh, _ := json.Marshal(c.EdgeHeaders) // map keys marshal sorted
	b, _ := json.Marshal([]string{strings.TrimRight(strings.TrimSpace(c.HubURL), "/"), dir, strings.TrimSpace(c.HubToken), c.Listen, string(eh)})
	return string(b)
}

func startResult(e *clientmode.Engine) string {
	b, _ := json.Marshal(map[string]string{"url": e.URL(), "token": e.Token()})
	return string(b)
}

// Start starts the engine. configJSON: {"hubUrl","hubToken","dataDir","deviceName"}
// plus optional "listen", "logLevel" and "edgeHeaders".
// Returns JSON {"url": "...", "token": "..."}. It is idempotent: while an
// engine with the same hubUrl, dataDir and hubToken runs, it returns that
// engine's url/token; a different config stops the running engine first.
// It returns quickly and works offline once the engine has run before (the
// Hub sync continues in the background). If the Hub rejects the token, the
// data directory is wiped and the error message is "signedOut".
func Start(configJSON string) (string, error) {
	var c startConfig
	if err := json.Unmarshal([]byte(configJSON), &c); err != nil {
		return "", errors.New("engine: invalid config JSON: " + err.Error())
	}
	key := configKey(c)
	mu.Lock()
	defer mu.Unlock()
	if current != nil && current.Running() {
		if currentKey == key {
			if k := decodeAccountKey(c.AccountKey); k != nil {
				current.SetAccountKey(k)
			}
			return startResult(current), nil
		}
		old := current
		current = nil
		mu.Unlock()
		old.Stop()
		mu.Lock()
		if current != nil && current.Running() { // a concurrent Start won
			if currentKey == key {
				return startResult(current), nil
			}
			return "", errors.New("engine: another configuration was started concurrently")
		}
	}
	current, currentKey, lastErr, signedOut = nil, "", "", false
	e, err := clientmode.Start(context.Background(), clientmode.Options{
		HubURL:      c.HubURL,
		HubToken:    c.HubToken,
		DataDir:     c.DataDir,
		Listen:      c.Listen,
		DeviceName:  c.DeviceName,
		EdgeHeaders: c.EdgeHeaders,
		AccountKey:  decodeAccountKey(c.AccountKey),
		Log:         newLogger(c.LogLevel),
	})
	if errors.Is(err, clientmode.ErrSignedOut) {
		signedOut, lastErr = true, "signedOut"
		return "", errors.New("signedOut")
	}
	if err != nil {
		lastErr = err.Error()
		return "", err
	}
	current, currentKey = e, key
	go watch(e)
	return startResult(e), nil
}

func decodeAccountKey(s string) []byte {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(k) != 32 {
		return nil
	}
	return k
}

// SetAccountKey gives the running engine the account key (base64, 32 bytes;
// "" forgets it), e.g. one the app just received at sign-in or pairing. If the
// Hub is locked, the engine unlocks it. Returns false for an invalid key.
func SetAccountKey(b64 string) bool {
	k := decodeAccountKey(b64)
	if k == nil && strings.TrimSpace(b64) != "" {
		return false
	}
	mu.Lock()
	e := current
	mu.Unlock()
	if e != nil {
		e.SetAccountKey(k)
	}
	return true
}

// watch records how an engine ended (sign-out or failure).
func watch(e *clientmode.Engine) {
	<-e.Done()
	mu.Lock()
	defer mu.Unlock()
	if current != e {
		return
	}
	if e.SignedOut() {
		signedOut, lastErr = true, "signedOut"
	} else if err := e.Err(); err != nil {
		lastErr = err.Error()
	}
}

// Stop stops the engine (safe to call when not running).
func Stop() {
	mu.Lock()
	e := current
	mu.Unlock()
	if e != nil {
		e.Stop()
	}
}

// Status returns a JSON status line:
// {"running": bool, "url": "...", "signedOut": bool, "hubOnline": bool, "locked": bool, "error": "..."}.
func Status() string {
	mu.Lock()
	defer mu.Unlock()
	st := struct {
		Running   bool   `json:"running"`
		URL       string `json:"url,omitempty"`
		SignedOut bool   `json:"signedOut"`
		HubOnline bool   `json:"hubOnline"`
		Pending   int    `json:"pendingChanges"`
		// Locked (zero-access): the Hub is locked and the engine has no key
		// that unlocks it; the app asks for the password (POST /api/v1/engine/unlock).
		Locked bool   `json:"locked"`
		Error  string `json:"error,omitempty"`
	}{SignedOut: signedOut, Error: lastErr}
	if current != nil && current.Running() {
		st.Running, st.URL, st.HubOnline, st.Pending = true, current.URL(), current.HubOnline(), current.PendingChanges()
		st.Locked = current.HubLocked()
	}
	b, _ := json.Marshal(st)
	return string(b)
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	switch strings.ToLower(level) {
	case "debug":
		l = slog.LevelDebug
	case "warn", "warning":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: l}))
}
