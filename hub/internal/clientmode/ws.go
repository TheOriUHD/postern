package clientmode

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

// The local WebSocket speaks the Hub's protocol (packages/protocol
// ServerWsMessage): "hello", "changes" hints from the LOCAL change log,
// "pong", plus Hub messages relayed verbatim ("notification",
// "pairing.request", "session.revoked").

const (
	wsAuthTimeout   = 10 * time.Second
	wsIdleTimeout   = 2 * time.Minute // clients ping every 30 s
	wsWriteTimeout  = 10 * time.Second
	wsReadLimit     = 16 << 10
	wsSendQueue     = 64
	wsHintInterval  = 250 * time.Millisecond // ≤ 4 "changes" hints per second
	wsStatusRevoked = websocket.StatusCode(4001)
	wsStatusAuth    = websocket.StatusCode(4401)
)

type wsOut struct {
	data       []byte
	closeAfter bool
}

type wsConn struct {
	send   chan wsOut
	cancel context.CancelFunc
	gone   chan struct{} // closed when the handler returns
}

func (c *wsConn) enqueue(o wsOut) {
	select {
	case c.send <- o:
	default:
		c.cancel() // stuck client
	}
}

// wsHub tracks local connections (all belong to the one signed-in user).
type wsHub struct {
	mu     sync.Mutex
	conns  map[*wsConn]struct{}
	closed bool
}

func newWSHub() *wsHub { return &wsHub{conns: map[*wsConn]struct{}{}} }

func (h *wsHub) add(c *wsConn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.conns[c] = struct{}{}
	return true
}

func (h *wsHub) remove(c *wsConn) {
	h.mu.Lock()
	delete(h.conns, c)
	h.mu.Unlock()
}

func (h *wsHub) all() []*wsConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*wsConn, 0, len(h.conns))
	for c := range h.conns {
		out = append(out, c)
	}
	return out
}

// broadcast sends a raw JSON message to every local connection.
func (h *wsHub) broadcast(data []byte) {
	for _, c := range h.all() {
		c.enqueue(wsOut{data: data})
	}
}

var revokedMsg = []byte(`{"type":"session.revoked"}`)

// revokeAll tells every client the session ended and disconnects them (it
// waits briefly so the message is written before the engine stops); new
// connections are refused.
func (h *wsHub) revokeAll() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	conns := h.all()
	for _, c := range conns {
		c.enqueue(wsOut{data: revokedMsg, closeAfter: true})
	}
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for _, c := range conns {
		select {
		case <-c.gone:
		case <-deadline.C:
			return
		}
	}
}

func (h *wsHub) closeAll() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	for _, c := range h.all() {
		c.cancel()
	}
}

func (h *wsHub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.conns)
}

func marshalWS(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// handleWS serves the local GET /api/v1/ws.
func (e *Engine) handleWS(w http.ResponseWriter, r *http.Request) {
	pr := httpx.PrincipalFrom(r.Context())
	c, err := websocket.Accept(w, r, nil) // same-origin only (the engine origin)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(wsReadLimit)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(e.ctx, cancel)
	defer stop()

	if pr == nil {
		if pr = e.wsAuthenticate(ctx, c); pr == nil {
			wctx, wcancel := context.WithTimeout(context.Background(), wsWriteTimeout)
			_ = c.Write(wctx, websocket.MessageText, marshalWS(map[string]string{
				"type": "error", "code": httpx.CodeUnauthorized, "message": "Sign in required"}))
			wcancel()
			c.Close(wsStatusAuth, "unauthorized")
			return
		}
	}

	conn := &wsConn{send: make(chan wsOut, wsSendQueue), cancel: cancel, gone: make(chan struct{})}
	defer close(conn.gone)
	// Subscribe before reading the head so no change slips between them.
	changes, unsubscribe := e.changes.Subscribe(pr.UserID)
	defer unsubscribe()
	if !e.ws.add(conn) {
		c.Close(websocket.StatusGoingAway, "engine stopping")
		return
	}
	defer e.ws.remove(conn)

	head, err := e.changes.Head(ctx)
	if err != nil {
		c.Close(websocket.StatusInternalError, "internal error")
		return
	}
	hctx, hcancel := context.WithTimeout(ctx, wsWriteTimeout)
	err = c.Write(hctx, websocket.MessageText, marshalWS(struct {
		Type       string `json:"type"`
		Cursor     int64  `json:"cursor"`
		ServerTime string `json:"serverTime"`
		DeviceID   string `json:"deviceId"`
		// Locked: the Hub is locked and the engine can't unlock it (no account key).
		Locked bool `json:"locked,omitempty"`
	}{"hello", head, store.Now(), pr.DeviceID, e.za.locked.Load() && e.accountKey() == nil}))
	if err == nil {
		err = c.Write(hctx, websocket.MessageText, e.statusMsg()) // engine.status (offline-first)
	}
	hcancel()
	if err != nil {
		return
	}

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		e.wsWriter(ctx, c, conn, changes)
	}()
	e.wsReader(ctx, c, conn)
	cancel()
	<-writerDone
}

// wsAuthenticate waits for {"type":"auth","token":<local token>}.
func (e *Engine) wsAuthenticate(ctx context.Context, c *websocket.Conn) *core.Principal {
	actx, cancel := context.WithTimeout(ctx, wsAuthTimeout)
	defer cancel()
	_, data, err := c.Read(actx)
	if err != nil {
		return nil
	}
	var msg struct {
		Type  string `json:"type"`
		Token string `json:"token"`
	}
	if json.Unmarshal(data, &msg) != nil || msg.Type != "auth" || !e.checkLocalToken(msg.Token) {
		return nil
	}
	p := e.principal.Load()
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

func (e *Engine) wsWriter(ctx context.Context, c *websocket.Conn, conn *wsConn, changes <-chan int64) {
	defer conn.cancel()
	write := func(b []byte) bool {
		wctx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
		defer cancel()
		return c.Write(wctx, websocket.MessageText, b) == nil
	}
	var (
		pending, sentUntil int64
		lastHint           time.Time
		timer              *time.Timer
		timerC             <-chan time.Time
	)
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	flush := func() bool {
		if pending <= sentUntil {
			return true
		}
		lastHint, sentUntil = time.Now(), pending
		return write(marshalWS(struct {
			Type   string `json:"type"`
			Cursor int64  `json:"cursor"`
		}{"changes", pending}))
	}
	for {
		select {
		case <-ctx.Done():
			c.Close(websocket.StatusGoingAway, "bye")
			return
		case o := <-conn.send:
			if !write(o.data) {
				return
			}
			if o.closeAfter {
				c.Close(wsStatusRevoked, "session revoked")
				return
			}
		case seq := <-changes:
			if seq > pending {
				pending = seq
			}
			if wait := wsHintInterval - time.Since(lastHint); wait > 0 {
				if timerC == nil {
					timer = time.NewTimer(wait)
					timerC = timer.C
				}
				continue
			}
			if !flush() {
				return
			}
		case <-timerC:
			timerC, timer = nil, nil
			if !flush() {
				return
			}
		}
	}
}

func (e *Engine) wsReader(ctx context.Context, c *websocket.Conn, conn *wsConn) {
	pong := []byte(`{"type":"pong"}`)
	for {
		rctx, cancel := context.WithTimeout(ctx, wsIdleTimeout)
		_, data, err := c.Read(rctx)
		cancel()
		if err != nil {
			return
		}
		var msg struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		if msg.Type == "ping" {
			conn.enqueue(wsOut{data: pong})
		}
	}
}
