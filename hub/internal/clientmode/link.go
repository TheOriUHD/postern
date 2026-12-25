package clientmode

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

const (
	// pollInterval is the safety-net pull of the Hub feed (the WebSocket
	// hints make it instant normally).
	pollInterval    = 2 * time.Minute
	hubPingInterval = 30 * time.Second
	hubIdleTimeout  = 2 * time.Minute
	maxBackoff      = 30 * time.Second
	hubInfoEvery    = 10 * time.Minute
)

// runLink keeps the engine connected to the Hub until ctx ends: a puller
// applies the Hub feed, and a WebSocket session relays hints, notifications,
// pairing requests and session revocation.
func (e *Engine) runLink(ctx context.Context) {
	pullerDone := make(chan struct{})
	go func() {
		defer close(pullerDone)
		e.puller(ctx)
	}()
	e.wsLoop(ctx)
	<-pullerDone
}

func (e *Engine) puller(ctx context.Context) {
	poll := time.NewTicker(pollInterval)
	defer poll.Stop()
	info := time.NewTicker(hubInfoEvery)
	defer info.Stop()
	var vaultTimer *time.Timer
	var vaultC <-chan time.Time
	defer func() {
		if vaultTimer != nil {
			vaultTimer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.kick:
			e.pull(ctx)
		case <-poll.C:
			e.pull(ctx)
		case <-info.C:
			e.refreshHubInfo(ctx)
		case <-e.vaultKick:
			if vaultC == nil {
				vaultTimer = time.NewTimer(e.vaultRefreshWait())
				vaultC = vaultTimer.C
			}
		case <-vaultC:
			vaultC, vaultTimer = nil, nil
			e.refreshVaultAndReapply(ctx)
		}
	}
}

// pull applies pending Hub changes; a 401 triggers a session check. While
// local changes wait for the Hub they are replayed first (the Hub feed would
// otherwise overwrite them before they arrive).
func (e *Engine) pull(ctx context.Context) {
	if e.pendingN.Load() > 0 {
		e.kickReplay()
		return
	}
	e.pullErr(ctx, e.syncHub(ctx))
}

func (e *Engine) pullErr(ctx context.Context, err error) {
	switch {
	case err == nil, ctx.Err() != nil:
	case isUnauthorized(err):
		e.verifySession(ctx)
	case isUnreachable(err):
		e.log.Debug("Hub unreachable; will retry", "err", err)
	default:
		e.log.Warn("sync from the Hub failed", "err", err)
	}
}

// refreshHubInfo updates the mirrored HubInfo (public GET /api/v1/info).
func (e *Engine) refreshHubInfo(ctx context.Context) {
	gen := e.hubInfoGen.Load()
	raw, err := e.hub.info(ctx)
	if err != nil || len(raw) == 0 || raw[0] != '{' {
		return
	}
	_ = e.st.Tx(ctx, func(tx *store.Tx) error {
		if e.hubInfoGen.Load() != gen {
			return nil // the feed brought newer info while this was on its way
		}
		return setState(tx, stHubInfo, string(compactJSON(raw)))
	})
}

func (e *Engine) wsLoop(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil && !e.signedOut.Load() {
		start := time.Now()
		err := e.wsSession(ctx)
		if ctx.Err() != nil || e.signedOut.Load() {
			return
		}
		if time.Since(start) > time.Minute {
			backoff = time.Second
		}
		e.log.Debug("Hub WebSocket disconnected", "err", err, "retryIn", backoff)
		if e.hubOnline.Load() {
			// Lost the connection: is the Hub gone (offline-first status)?
			e.probe(ctx)
		}
		wait := backoff + time.Duration(rand.Int64N(int64(backoff/2)+1))
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-e.wsKick: // the probe found the Hub again: reconnect now
			t.Stop()
			backoff = time.Second
		case <-t.C:
		}
		backoff = min(backoff*2, maxBackoff)
		if time.Since(time.Unix(0, e.hubRestartAt.Load())) < 30*time.Second {
			backoff = time.Second
		}
	}
}

func (e *Engine) hubWSURL() string {
	u := *e.hub.base
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	default:
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/v1/ws"
	return u.String()
}

var errSessionRevoked = errors.New("clientmode: session revoked by the Hub")

// wsSession runs one Hub WebSocket connection until it fails.
func (e *Engine) wsSession(ctx context.Context) error {
	dctx, dcancel := context.WithTimeout(ctx, 20*time.Second)
	hdr := http.Header{}
	hdr.Set("User-Agent", e.hub.ua)
	c, resp, err := websocket.Dial(dctx, e.hubWSURL(), &websocket.DialOptions{HTTPClient: e.hub.http, HTTPHeader: hdr})
	dcancel()
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			e.verifySession(ctx)
		} else if resp == nil || gatewayDown(resp) {
			e.setHubOnline(false)
		}
		return err
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	wctx, wcancel := context.WithTimeout(sctx, wsWriteTimeout)
	err = c.Write(wctx, websocket.MessageText, marshalWS(map[string]string{"type": "auth", "token": e.hub.token}))
	wcancel()
	if err != nil {
		return err
	}
	e.setHubOnline(true)
	// Catch up on whatever happened while disconnected.
	e.kickPull()
	go e.refreshHubInfo(sctx)

	go func() {
		t := time.NewTicker(hubPingInterval)
		defer t.Stop()
		ping := []byte(`{"type":"ping"}`)
		for {
			select {
			case <-sctx.Done():
				return
			case <-t.C:
				pctx, pcancel := context.WithTimeout(sctx, wsWriteTimeout)
				err := c.Write(pctx, websocket.MessageText, ping)
				pcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	for {
		rctx, rcancel := context.WithTimeout(sctx, hubIdleTimeout)
		_, data, err := c.Read(rctx)
		rcancel()
		if err != nil {
			switch websocket.CloseStatus(err) {
			case wsStatusAuth:
				e.verifySession(ctx)
			case wsStatusRevoked:
				e.verifySession(ctx)
			}
			return err
		}
		var msg struct {
			Type   string `json:"type"`
			Code   string `json:"code"`
			Locked bool   `json:"locked"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "hello", "changes":
			if msg.Type == "hello" && msg.Locked {
				e.noteHubLocked()
			}
			e.kickPull()
		case "hub.updating":
			// The Hub restarts in a moment: the apps show that, and we come back quickly.
			e.hubRestartAt.Store(time.Now().UnixNano())
			e.ws.broadcast(data)
		case "notification", "pairing.request", "pairing.open":
			e.ws.broadcast(data)
		case "session.revoked":
			e.signOut("session revoked by the Hub")
			return errSessionRevoked
		case "error":
			if msg.Code == httpx.CodeUnauthorized {
				e.verifySession(ctx)
				return errors.New("hub websocket: unauthorized")
			}
		}
	}
}
