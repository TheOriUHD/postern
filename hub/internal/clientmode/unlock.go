package clientmode

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/zakeys"
)

// Zero-access (docs/dev/ZERO-ACCESS.md): after a restart the Hub keeps a
// user's data locked until a device unlocks it. The engine holds the account
// key the app keeps in secure storage and unlocks the Hub by itself; without
// the key it tells the app ("account.locked"), which asks the user.

var errNoPrincipal = errors.New("clientmode: no session yet")

type unlocker struct {
	mu     sync.Mutex
	key    []byte // the account key K, nil when the app has none
	locked atomic.Bool
	kick   chan struct{}
	// announced: account.locked went out for this locked period (sent once; new
	// connections see the lock in the engine's hello).
	announced atomic.Bool
}

// SetAccountKey gives the engine the account key (32 bytes, nil to forget
// it). If the Hub is locked, the engine unlocks it.
func (e *Engine) SetAccountKey(k []byte) {
	e.za.mu.Lock()
	if len(k) == 32 {
		e.za.key = append([]byte(nil), k...)
	} else {
		e.za.key = nil
	}
	e.za.mu.Unlock()
	if e.za.locked.Load() {
		e.kickUnlock()
	}
}

func (e *Engine) accountKey() []byte {
	e.za.mu.Lock()
	defer e.za.mu.Unlock()
	return e.za.key
}

// HubLocked reports whether the Hub said this user's data is locked and the
// engine hasn't unlocked it yet.
func (e *Engine) HubLocked() bool { return e.za.locked.Load() }

// noteHubLocked records a "locked" from the Hub (hello flag or a 423) and
// starts an unlock.
func (e *Engine) noteHubLocked() {
	e.za.locked.Store(true)
	e.kickUnlock()
}

func (e *Engine) kickUnlock() {
	select {
	case e.za.kick <- struct{}{}:
	default:
	}
}

// unlockLoop unlocks the Hub whenever it is locked and the engine holds K.
func (e *Engine) unlockLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.za.kick:
		}
		if !e.za.locked.Load() {
			continue
		}
		k := e.accountKey()
		if k == nil {
			// Another device may unlock the Hub meanwhile: look again while locked.
			if still, err := e.hubStillLocked(ctx); err == nil && !still {
				e.unlockedElsewhere()
				continue
			}
			e.announceLocked()
			e.recheckUnlockIn(ctx, 30*time.Second)
			continue
		}
		err := e.unlockHub(ctx, k)
		switch {
		case err == nil:
			e.za.locked.Store(false)
			e.log.Info("unlocked the Hub with the account key")
			e.announceUnlocked()
			e.kickPull()
			e.scheduleVaultRefresh()
		case ctx.Err() != nil:
			return
		default:
			e.log.Warn("unlock the Hub", "err", err)
			// The key is wrong (the password was changed elsewhere) or the Hub
			// didn't answer: the app asks; try again in a minute or with a new key.
			e.announceLocked()
			e.recheckUnlockIn(ctx, time.Minute)
		}
	}
}

func (e *Engine) announceLocked() {
	if !e.za.announced.Swap(true) {
		e.ws.broadcast([]byte(`{"type":"account.locked"}`))
	}
}

func (e *Engine) announceUnlocked() {
	e.za.announced.Store(false)
	e.ws.broadcast([]byte(`{"type":"account.unlocked"}`))
}

// recheckUnlockIn runs the unlock loop again after d (one pending timer is enough: kicks merge).
func (e *Engine) recheckUnlockIn(ctx context.Context, d time.Duration) {
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(d):
			e.kickUnlock()
		}
	}()
}

// hubStillLocked asks the Hub whether this user's data is still locked.
func (e *Engine) hubStillLocked(ctx context.Context) (bool, error) {
	var enc struct {
		Locked bool `json:"locked"`
	}
	if err := e.hub.doJSON(ctx, http.MethodGet, "/api/v1/account/encryption", nil, &enc); err != nil {
		return true, err
	}
	return enc.Locked, nil
}

// unlockedElsewhere: another device unlocked the Hub.
func (e *Engine) unlockedElsewhere() {
	e.za.locked.Store(false)
	e.announceUnlocked()
	e.kickPull()
	e.scheduleVaultRefresh()
}

// unlockHub sends the Hub the user's data key, unwrapped with K.
func (e *Engine) unlockHub(ctx context.Context, k []byte) error {
	var enc struct {
		Enabled    bool   `json:"enabled"`
		Locked     bool   `json:"locked"`
		WrappedDEK string `json:"wrappedDek"`
	}
	if err := e.hub.doJSON(ctx, http.MethodGet, "/api/v1/account/encryption", nil, &enc); err != nil {
		return err
	}
	if !enc.Enabled || !enc.Locked {
		return nil
	}
	p := e.principal.Load()
	if p == nil {
		return errNoPrincipal
	}
	wrapped, err := base64.StdEncoding.DecodeString(enc.WrappedDEK)
	if err != nil {
		return err
	}
	dek, err := zakeys.Open(k, wrapped, zakeys.AADDataKey(p.UserID))
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"key": base64.StdEncoding.EncodeToString(dek)})
	return e.hub.doJSON(ctx, http.MethodPost, "/api/v1/account/unlock", json.RawMessage(body), nil)
}

// handleSetAccountKey (local, PUT /api/v1/engine/account-key {key}): the app
// hands the engine the account key from its secure storage (or one it just
// received at sign-in or pairing). An empty key forgets it.
func (e *Engine) handleSetAccountKey(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Key string `json:"key"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Key == "" {
		e.SetAccountKey(nil)
		return httpx.NoContent(w)
	}
	k, err := base64.StdEncoding.DecodeString(req.Key)
	if err != nil || len(k) != 32 {
		return httpx.BadRequest("key must be 32 bytes, base64")
	}
	e.SetAccountKey(k)
	return httpx.NoContent(w)
}

// handleUnlockWithPassword (local, POST /api/v1/engine/unlock {password}):
// the app asked the user for the password (it holds no account key). The
// engine derives the keys, takes K from the Hub's wrapped copy, unlocks the
// Hub and returns K for the app to keep in secure storage.
func (e *Engine) handleUnlockWithPassword(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	p := e.principal.Load()
	if p == nil {
		return httpx.E(http.StatusServiceUnavailable, httpx.CodeProviderError, "Not connected to your Hub yet.")
	}
	var enc struct {
		Enabled bool `json:"enabled"`
		KDF     *struct {
			Salt string `json:"salt"`
			T    uint32 `json:"t"`
			M    uint32 `json:"m"`
			P    uint32 `json:"p"`
		} `json:"kdf"`
		WrappedK string `json:"wrappedK"`
	}
	if err := e.hub.doJSON(ctx, http.MethodGet, "/api/v1/account/encryption", nil, &enc); err != nil {
		return err
	}
	if !enc.Enabled || enc.KDF == nil {
		return httpx.Conflict("This account has no encryption password.", nil)
	}
	salt, err := base64.StdEncoding.DecodeString(enc.KDF.Salt)
	if err != nil {
		return httpx.Internal(err)
	}
	prm := zakeys.Params{Salt: salt, T: enc.KDF.T, M: enc.KDF.M, P: enc.KDF.P}
	if err := zakeys.CheckParams(prm); err != nil {
		return httpx.Internal(err)
	}
	keys := zakeys.Derive(req.Password, prm)
	wrapped, err := base64.StdEncoding.DecodeString(enc.WrappedK)
	if err != nil {
		return httpx.Internal(err)
	}
	k, err := zakeys.Open(keys.PwKey, wrapped, zakeys.AADAccountKey(p.UserID))
	if err != nil {
		return httpx.E(http.StatusForbidden, httpx.CodeForbidden, "That password doesn't unlock your data.")
	}
	if err := e.unlockHub(ctx, k); err != nil {
		return err
	}
	e.SetAccountKey(k)
	e.za.locked.Store(false)
	e.announceUnlocked()
	e.kickPull()
	e.scheduleVaultRefresh()
	return httpx.OK(w, map[string]string{"accountKey": base64.StdEncoding.EncodeToString(k)})
}

// passwordFields are the request bodies whose "password" / "currentPassword"
// the Hub checks against the sign-in password (packages/core PASSWORD_PATHS).
var passwordPath = regexp.MustCompile(`^/api/v1/(account|account/totp/(setup|disable)|account/passkeys/register/begin|account/encryption(/key|/password)?|pairing/claims/[^/]+/approve)$`)

// withPasswordProof rewrites a typed password in r's JSON body into the
// derived sign-in key when the account has an encryption password (the Hub
// never sees that password). Apps send what the user typed, as before.
func (e *Engine) withPasswordProof(r *http.Request) error {
	if r.Method == http.MethodGet || !passwordPath.MatchString(r.URL.Path) || r.Body == nil {
		return nil
	}
	// The client (packages/core) already derived the proof itself.
	if r.Header.Get("X-Postern-Password-Proof") != "" {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	r.Body.Close()
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return nil
	}
	changed := false
	for _, f := range []string{"password", "currentPassword"} {
		var pw string
		if raw, ok := m[f]; !ok || json.Unmarshal(raw, &pw) != nil || pw == "" {
			continue
		}
		proof, err := e.passwordProof(r.Context(), pw)
		if err != nil {
			return err
		}
		if proof != pw {
			m[f], _ = json.Marshal(proof)
			changed = true
		}
	}
	if changed {
		body, _ = json.Marshal(m)
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		r.Header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	return nil
}

// passwordProof: the derived sign-in key for pw, or pw itself for an account
// without an encryption password.
func (e *Engine) passwordProof(ctx context.Context, pw string) (string, error) {
	var enc struct {
		Enabled bool `json:"enabled"`
		KDF     *struct {
			Salt string `json:"salt"`
			T    uint32 `json:"t"`
			M    uint32 `json:"m"`
			P    uint32 `json:"p"`
		} `json:"kdf"`
	}
	if err := e.hub.doJSON(ctx, http.MethodGet, "/api/v1/account/encryption", nil, &enc); err != nil {
		if he := (*httpx.Error)(nil); errors.As(err, &he) && he.Status == http.StatusNotFound {
			return pw, nil // a Hub without zero-access
		}
		return "", err
	}
	if !enc.Enabled || enc.KDF == nil {
		return pw, nil
	}
	salt, err := base64.StdEncoding.DecodeString(enc.KDF.Salt)
	if err != nil {
		return "", httpx.Internal(err)
	}
	prm := zakeys.Params{Salt: salt, T: enc.KDF.T, M: enc.KDF.M, P: enc.KDF.P}
	if err := zakeys.CheckParams(prm); err != nil {
		return "", httpx.Internal(err)
	}
	return zakeys.Derive(pw, prm).AuthKey, nil
}
