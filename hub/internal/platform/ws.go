package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

const (
	wsAuthTimeout   = 10 * time.Second
	wsIdleTimeout   = 2 * time.Minute // clients ping every 30 s
	wsWriteTimeout  = 10 * time.Second
	wsReadLimit     = 16 << 10
	wsSendQueue     = 64
	wsHintInterval  = 250 * time.Millisecond // ≤ 4 "changes" hints per second
	wsRecheckEvery  = time.Minute            // re-validate the session (revoked by the CLI, expired, ...)
	wsStatusRevoked = websocket.StatusCode(4001)
	wsStatusAuth    = websocket.StatusCode(4401)
)

// Server → client messages.
type wsHello struct {
	Type       string `json:"type"`
	Cursor     int64  `json:"cursor"`
	ServerTime string `json:"serverTime"`
	DeviceID   string `json:"deviceId"`
	// Zero-access: the user's data is locked until a device unlocks it (ZERO-ACCESS.md).
	Locked bool `json:"locked,omitempty"`
}

type wsChanges struct {
	Type   string `json:"type"`
	Cursor int64  `json:"cursor"`
}

type wsNotification struct {
	Type         string           `json:"type"`
	Notification MailNotification `json:"notification"`
}

// wsPairingOpen lists the pairing requests nobody has answered yet, so a
// question answered on one device goes away on the others.
type wsPairingOpen struct {
	Type     string   `json:"type"`
	ClaimIDs []string `json:"claimIds"`
}

type wsPairingRequest struct {
	Type       string `json:"type"`
	ClaimID    string `json:"claimId"`
	DeviceName string `json:"deviceName"`
	Client     string `json:"client"`
	ExpiresAt  string `json:"expiresAt"`
	// Code is the pairing code the new device used ("K7QF-2M9X"), so the
	// approving device can show it for comparison with the new device's screen.
	Code string `json:"code,omitempty"`
	// PublicKey: the new device's P-256 key (base64); an approving device that
	// holds the account key seals it to this (ZERO-ACCESS.md).
	PublicKey string `json:"publicKey,omitempty"`
}

type wsSimple struct {
	Type string `json:"type"`
}

type wsError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type wsOut struct {
	data       []byte
	closeAfter bool // close the connection after writing (session revoked)
}

// wsConn is one authenticated WebSocket connection.
type wsConn struct {
	userID, deviceID, sessionID string
	send                        chan wsOut
	cancel                      context.CancelFunc
}

// enqueue queues a message; a full queue (stuck client) drops the connection.
func (c *wsConn) enqueue(o wsOut) {
	select {
	case c.send <- o:
	default:
		c.cancel()
	}
}

// wsHub is the registry of live connections, used for notifications,
// pairing requests and session revocation.
type wsHub struct {
	mu     sync.Mutex
	byUser map[string]map[*wsConn]struct{}
	closed bool
}

func newWSHub() *wsHub { return &wsHub{byUser: map[string]map[*wsConn]struct{}{}} }

func (h *wsHub) add(c *wsConn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	if h.byUser[c.userID] == nil {
		h.byUser[c.userID] = map[*wsConn]struct{}{}
	}
	h.byUser[c.userID][c] = struct{}{}
	return true
}

func (h *wsHub) remove(c *wsConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.byUser[c.userID], c)
	if len(h.byUser[c.userID]) == 0 {
		delete(h.byUser, c.userID)
	}
}

func (h *wsHub) each(fn func(*wsConn)) {
	h.mu.Lock()
	var all []*wsConn
	for _, m := range h.byUser {
		for c := range m {
			all = append(all, c)
		}
	}
	h.mu.Unlock()
	for _, c := range all {
		fn(c)
	}
}

func (h *wsHub) userConns(userID string) []*wsConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*wsConn, 0, len(h.byUser[userID]))
	for c := range h.byUser[userID] {
		out = append(out, c)
	}
	return out
}

func marshalWS(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// sendUser sends msg to the user's connections (filter nil = all).
func (h *wsHub) sendUser(userID string, msg any, filter func(*wsConn) bool) {
	data := marshalWS(msg)
	for _, c := range h.userConns(userID) {
		if filter == nil || filter(c) {
			c.enqueue(wsOut{data: data})
		}
	}
}

func (h *wsHub) sendDevice(deviceID string, msg any) {
	data := marshalWS(msg)
	h.each(func(c *wsConn) {
		if c.deviceID == deviceID {
			c.enqueue(wsOut{data: data})
		}
	})
}

func (h *wsHub) deviceConnected(deviceID string) bool {
	found := false
	h.each(func(c *wsConn) {
		if c.deviceID == deviceID {
			found = true
		}
	})
	return found
}

var revokedMsg = marshalWS(wsSimple{Type: "session.revoked"})

func (h *wsHub) kick(match func(*wsConn) bool) {
	h.each(func(c *wsConn) {
		if match(c) {
			c.enqueue(wsOut{data: revokedMsg, closeAfter: true})
		}
	})
}

func (h *wsHub) revokeSession(sessionID string) {
	h.kick(func(c *wsConn) bool { return c.sessionID == sessionID })
}
func (h *wsHub) revokeDevice(deviceID string) {
	h.kick(func(c *wsConn) bool { return c.deviceID == deviceID })
}
func (h *wsHub) revokeUser(userID string) { h.kick(func(c *wsConn) bool { return c.userID == userID }) }

// closeAll disconnects everyone (shutdown) and refuses new connections.
func (h *wsHub) closeAll() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	h.each(func(c *wsConn) { c.cancel() })
}

// originPatterns authorizes the public URL host in addition to the request
// host (reverse proxies may rewrite Host).
func (p *Platform) originPatterns(r *http.Request) []string {
	var pats []string
	if p.cfg.PublicURL != "" {
		if u, err := url.Parse(p.cfg.PublicURL); err == nil && u.Host != "" {
			pats = append(pats, u.Host)
		}
	}
	if p.cfg.TrustProxy {
		if xh := r.Header.Get("X-Forwarded-Host"); xh != "" {
			pats = append(pats, strings.TrimSpace(strings.Split(xh, ",")[0]))
		}
	}
	return pats
}

// handleWS serves GET /api/v1/ws.
func (p *Platform) handleWS(w http.ResponseWriter, r *http.Request) {
	pr := httpx.PrincipalFrom(r.Context())
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: p.originPatterns(r)})
	if err != nil {
		return // Accept already wrote the HTTP error
	}
	defer c.CloseNow()
	c.SetReadLimit(wsReadLimit)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel) // platform shutdown
	defer stop()

	if pr == nil {
		pr, err = p.wsAuthenticate(ctx, c, p.clientIP(r))
		if err != nil {
			var he *httpx.Error
			msg := "Sign in required"
			if errors.As(err, &he) {
				msg = he.Message
			}
			wctx, wcancel := context.WithTimeout(context.Background(), wsWriteTimeout)
			_ = c.Write(wctx, websocket.MessageText, marshalWS(wsError{Type: "error", Code: httpx.CodeUnauthorized, Message: msg}))
			wcancel()
			c.Close(wsStatusAuth, "unauthorized")
			return
		}
	}

	conn := &wsConn{userID: pr.UserID, deviceID: pr.DeviceID, sessionID: pr.SessionID, send: make(chan wsOut, wsSendQueue), cancel: cancel}
	// Subscribe before reading the head so no change can slip between them.
	changes, unsubscribe := p.d.Changes.Subscribe(pr.UserID)
	defer unsubscribe()
	if !p.ws.add(conn) {
		c.Close(websocket.StatusGoingAway, "server shutting down")
		return
	}
	defer p.ws.remove(conn)

	// While mail.db is locked (POSTERN_INDEX_LOCK) there is no change feed
	// yet: cursor 0, and "account.unlocked" follows once it opens.
	var head int64
	if p.d.Store.MailOpen() {
		if head, err = p.d.Changes.Head(ctx); err != nil {
			c.Close(websocket.StatusInternalError, "internal error")
			return
		}
	}
	locked := !p.d.Store.MailOpen() || p.d.Vault.Locked(ctx, pr.UserID)
	// Written before the writer goroutine starts, so "hello" is always first.
	hctx, hcancel := context.WithTimeout(ctx, wsWriteTimeout)
	err = c.Write(hctx, websocket.MessageText, marshalWS(wsHello{Type: "hello", Cursor: head, ServerTime: store.Now(), DeviceID: pr.DeviceID, Locked: locked}))
	hcancel()
	if err != nil {
		return
	}
	if ids, err := p.openPairings(ctx, pr.UserID); err == nil {
		conn.enqueue(wsOut{data: marshalWS(wsPairingOpen{Type: "pairing.open", ClaimIDs: ids})})
	}

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		p.wsWriter(ctx, c, conn, changes)
	}()
	p.wsReader(ctx, c, conn)
	cancel()
	<-writerDone
}

// sessionAlive reports whether the session still exists and has not expired
// (errors count as alive so a busy database does not drop connections).
func (p *Platform) sessionAlive(ctx context.Context, sessionID string) bool {
	var expires string
	var disabled int
	err := p.d.Store.R.QueryRowContext(ctx, `SELECT s.expires_at, u.disabled + u.delete_requested FROM sessions s
		JOIN users u ON u.id = s.user_id WHERE s.id = ?`, sessionID).Scan(&expires, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		return true
	}
	exp, _ := store.ParseTime(expires)
	return disabled == 0 && (exp.IsZero() || time.Now().Before(exp))
}

// wsAuthenticate waits for {"type":"auth","token"} from native clients.
func (p *Platform) wsAuthenticate(ctx context.Context, c *websocket.Conn, ip string) (*core.Principal, error) {
	actx, cancel := context.WithTimeout(ctx, wsAuthTimeout)
	defer cancel()
	_, data, err := c.Read(actx)
	if err != nil {
		return nil, httpx.Unauthorized("Authentication timed out")
	}
	var msg struct {
		Type  string `json:"type"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &msg); err != nil || msg.Type != "auth" || msg.Token == "" {
		return nil, httpx.Unauthorized("The first message must be {\"type\":\"auth\",\"token\":…}")
	}
	return p.resolveToken(ctx, msg.Token, false, ip)
}

// wsWriter is the connection's only writer: queued messages plus coalesced
// "changes" hints.
func (p *Platform) wsWriter(ctx context.Context, c *websocket.Conn, conn *wsConn, changes <-chan int64) {
	defer conn.cancel()
	write := func(b []byte) bool {
		wctx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
		defer cancel()
		return c.Write(wctx, websocket.MessageText, b) == nil
	}
	var (
		pending   int64
		lastHint  time.Time
		timer     *time.Timer
		timerC    <-chan time.Time
		sentUntil int64
	)
	flush := func() bool {
		if pending <= sentUntil {
			return true
		}
		lastHint = time.Now()
		sentUntil = pending
		return write(marshalWS(wsChanges{Type: "changes", Cursor: pending}))
	}
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	recheck := time.NewTicker(wsRecheckEvery)
	defer recheck.Stop()
	for {
		select {
		case <-ctx.Done():
			c.Close(websocket.StatusGoingAway, "bye")
			return
		case <-recheck.C:
			if !p.sessionAlive(ctx, conn.sessionID) {
				if write(revokedMsg) {
					c.Close(wsStatusRevoked, "session revoked")
				}
				return
			}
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

// wsReader handles client messages (ping) and detects disconnects.
func (p *Platform) wsReader(ctx context.Context, c *websocket.Conn, conn *wsConn) {
	pong := marshalWS(wsSimple{Type: "pong"})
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
		switch msg.Type {
		case "ping":
			conn.enqueue(wsOut{data: pong})
		}
	}
}
