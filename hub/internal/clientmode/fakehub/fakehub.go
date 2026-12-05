// Package fakehub is an in-memory stand-in for the Hub API used by the
// device engine's tests: session, bootstrap, changes, WebSocket, vault,
// marks, senders, uploads, settings and tags (as a proxied route).
package fakehub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Change is one feed entry.
type Change struct {
	Seq    int64           `json:"seq"`
	Entity string          `json:"entity"`
	Op     string          `json:"op"`
	ID     string          `json:"id"`
	Data   json.RawMessage `json:"data,omitempty"`
}

// Request records a request the Hub received.
type Request struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   []byte
}

// Upload records a received upload.
type Upload struct {
	Filename    string
	ContentType string
	Data        []byte
}

// Hub is a fake Hub.
type Hub struct {
	Server *httptest.Server
	URL    string
	Token  string // the valid device token
	UserID string
	DevID  string

	mu          sync.Mutex
	revoked     bool
	down        bool
	seq         int64
	floor       int64
	feed        []Change
	account     map[string]any
	devSettings map[string]any
	tags        []map[string]any
	rules       []map[string]any
	mailboxes   []map[string]any
	vault       []map[string]any
	vaultCalls  int
	marks       []json.RawMessage
	senders     []json.RawMessage
	uploads     []Upload
	requests    []Request
	conns       map[*wsConn]struct{}
	handler     func(w http.ResponseWriter, r *http.Request, body []byte) bool
}

// Handle installs a handler consulted (for authenticated API requests)
// before the built-in routes; it returns false to fall through to them.
func (h *Hub) Handle(fn func(w http.ResponseWriter, r *http.Request, body []byte) bool) {
	h.mu.Lock()
	h.handler = fn
	h.mu.Unlock()
}

// WriteJSON writes a JSON response (for Handle).
func WriteJSON(w http.ResponseWriter, status int, v any) { writeJSON(w, status, v) }

// WriteError writes a protocol error response (for Handle).
func WriteError(w http.ResponseWriter, status int, code, msg string) { writeErr(w, status, code, msg) }

type wsConn struct {
	send   chan []byte
	cancel context.CancelFunc
}

// New starts a fake Hub.
func New() *Hub {
	h := &Hub{
		Token:       "hub-device-token-0123456789abcdef",
		UserID:      "usr_01fakeuser",
		DevID:       "dev_01fakedevice",
		account:     map[string]any{"theme": "system", "notifyMode": "all", "remoteImages": "known"},
		devSettings: map[string]any{"notifications": true, "sound": true, "cacheDays": 90, "appLock": false},
		tags:        []map[string]any{},
		rules:       []map[string]any{{"id": "rul_1", "name": "First rule", "enabled": true}},
		mailboxes:   []map[string]any{},
		vault:       []map[string]any{},
		conns:       map[*wsConn]struct{}{},
	}
	h.Server = httptest.NewServer(http.HandlerFunc(h.serve))
	h.URL = h.Server.URL
	return h
}

// Close stops the server.
func (h *Hub) Close() {
	h.mu.Lock()
	for c := range h.conns {
		c.cancel()
	}
	h.mu.Unlock()
	h.Server.CloseClientConnections()
	h.Server.Close()
}

// SetDown makes every request fail at the connection level (unreachable Hub).
func (h *Hub) SetDown(down bool) {
	h.mu.Lock()
	h.down = down
	var conns []*wsConn
	if down {
		for c := range h.conns {
			conns = append(conns, c)
		}
	}
	h.mu.Unlock()
	for _, c := range conns {
		c.cancel()
	}
	if down {
		h.Server.CloseClientConnections()
	}
}

// Revoke invalidates the token. With announce, connected WebSockets get
// {"type":"session.revoked"} (like a device revocation on the real Hub).
func (h *Hub) Revoke(announce bool) {
	h.mu.Lock()
	h.revoked = true
	h.mu.Unlock()
	if announce {
		h.broadcast([]byte(`{"type":"session.revoked"}`))
	}
}

// Append adds a change to the feed and sends a "changes" hint.
func (h *Hub) Append(entity, op, id string, data any) int64 {
	h.mu.Lock()
	seq := h.appendLocked(entity, op, id, data)
	h.mu.Unlock()
	h.hint(seq)
	return seq
}

func (h *Hub) appendLocked(entity, op, id string, data any) int64 {
	h.seq++
	c := Change{Seq: h.seq, Entity: entity, Op: op, ID: id}
	if data != nil {
		b, _ := json.Marshal(data)
		c.Data = b
	}
	h.feed = append(h.feed, c)
	return h.seq
}

func (h *Hub) hint(seq int64) {
	h.broadcast([]byte(fmt.Sprintf(`{"type":"changes","cursor":%d}`, seq)))
}

// SetAccountSetting changes an account setting (feed: settings/account).
func (h *Hub) SetAccountSetting(key string, val any) {
	h.mu.Lock()
	h.account[key] = val
	acct := copyMap(h.account)
	seq := h.appendLocked("settings", "upsert", "account", acct)
	h.mu.Unlock()
	h.hint(seq)
}

// ExpireCursors makes every cursor older than the current head expire (410).
func (h *Hub) ExpireCursors() {
	h.mu.Lock()
	seq := h.appendLocked("invalidate", "upsert", "threads", map[string]any{})
	h.floor = seq
	h.mu.Unlock()
	h.hint(seq)
}

// AddRuleSilently changes state without a feed entry (visible only in a bootstrap).
func (h *Hub) AddRuleSilently(rule map[string]any) {
	h.mu.Lock()
	h.rules = append(h.rules, rule)
	h.mu.Unlock()
}

// SetVault replaces the vault entries (VaultMailbox JSON objects).
func (h *Hub) SetVault(entries ...map[string]any) {
	h.mu.Lock()
	h.vault = entries
	h.mu.Unlock()
}

// AddMailbox adds a mailbox (bootstrap + feed) without a vault entry.
func (h *Hub) AddMailbox(mb map[string]any) {
	h.mu.Lock()
	h.mailboxes = append(h.mailboxes, mb)
	seq := h.appendLocked("mailbox", "upsert", mb["id"].(string), mb)
	h.mu.Unlock()
	h.hint(seq)
}

// Notify sends a WebSocket notification to connected engines.
func (h *Hub) Notify(n map[string]any) {
	b, _ := json.Marshal(map[string]any{"type": "notification", "notification": n})
	h.broadcast(b)
}

// Send sends a raw WebSocket message to connected engines.
func (h *Hub) Send(msg string) { h.broadcast([]byte(msg)) }

// WSConnections is the number of connected WebSockets.
func (h *Hub) WSConnections() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.conns)
}

// VaultCalls is the number of vault fetches.
func (h *Hub) VaultCalls() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.vaultCalls
}

// Marks returns the received POST /marks bodies.
func (h *Hub) Marks() []json.RawMessage {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]json.RawMessage(nil), h.marks...)
}

// Senders returns the received POST /senders bodies.
func (h *Hub) Senders() []json.RawMessage {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]json.RawMessage(nil), h.senders...)
}

// Uploads returns received uploads.
func (h *Hub) Uploads() []Upload {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Upload(nil), h.uploads...)
}

// Requests returns every request received for path (all paths if "").
func (h *Hub) Requests(path string) []Request {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Request
	for _, r := range h.requests {
		if path == "" || r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

func (h *Hub) broadcast(msg []byte) {
	h.mu.Lock()
	var conns []*wsConn
	for c := range h.conns {
		conns = append(conns, c)
	}
	h.mu.Unlock()
	for _, c := range conns {
		select {
		case c.send <- msg:
		default:
		}
	}
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Set-Cookie", "mc_session=should-be-stripped; Path=/")
	w.Header().Set("X-Frame-Options", "DENY")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func (h *Hub) authed(r *http.Request) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.revoked && r.Header.Get("Authorization") == "Bearer "+h.Token
}

func (h *Hub) user() map[string]any {
	return map[string]any{"id": h.UserID, "email": "pat@example.test", "name": "Pat", "role": "admin",
		"totpEnabled": false, "passkeyCount": 0, "createdAt": "2026-01-01T00:00:00.000Z"}
}

func (h *Hub) device() map[string]any {
	return map[string]any{"id": h.DevID, "name": "Engine laptop", "client": "desktop", "platform": "macOS",
		"createdAt": "2026-01-01T00:00:00.000Z", "lastSeenAt": "2026-01-01T00:00:00.000Z", "current": true, "pushEnabled": false}
}

func (h *Hub) info() map[string]any {
	return map[string]any{"name": "Fake Hub", "version": "test", "apiVersion": 1, "capabilities": []string{"search", "snooze"},
		"setupRequired": false, "publicUrl": nil, "auth": map[string]any{"password": true, "passkeys": false, "oidc": nil, "registration": "invite"},
		"webPushPublicKey": nil, "mode": "hub"}
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	down := h.down
	h.mu.Unlock()
	if down {
		if hj, ok := w.(http.Hijacker); ok {
			if c, _, err := hj.Hijack(); err == nil {
				c.Close()
				return
			}
		}
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	h.mu.Lock()
	h.requests = append(h.requests, Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone(), Body: body})
	h.mu.Unlock()

	if r.URL.Path == "/api/v1/info" {
		writeJSON(w, 200, h.info())
		return
	}
	if r.URL.Path == "/api/v1/ws" {
		h.serveWS(w, r)
		return
	}
	if !h.authed(r) {
		writeErr(w, 401, "unauthorized", "Your session has expired. Please sign in again.")
		return
	}
	if r.Method != http.MethodGet && r.Header.Get("X-MC-Client") == "" {
		writeErr(w, 403, "csrf", "Missing X-MC-Client header")
		return
	}
	h.mu.Lock()
	custom := h.handler
	h.mu.Unlock()
	if custom != nil && custom(w, r, body) {
		return
	}
	key := r.Method + " " + r.URL.Path
	switch {
	case key == "GET /api/v1/auth/session":
		writeJSON(w, 200, map[string]any{"user": h.user(), "device": h.device()})
	case key == "GET /api/v1/sync/bootstrap":
		h.mu.Lock()
		out := map[string]any{
			"cursor": h.seq, "serverTime": time.Now().UTC().Format(time.RFC3339),
			"hub": h.info(), "user": h.user(), "device": h.device(),
			"settings":  map[string]any{"account": copyMap(h.account), "device": copyMap(h.devSettings)},
			"mailboxes": h.mailboxes, "folders": []any{}, "identities": []any{}, "spaces": []any{},
			"tags": h.tags, "rules": h.rules, "splits": []any{}, "templates": []any{}, "drafts": []any{},
			"outbox": []any{}, "marks": []any{}, "senders": []any{}, "folderPrefs": []any{},
		}
		h.mu.Unlock()
		writeJSON(w, 200, out)
	case key == "GET /api/v1/sync/changes":
		cursor, err := strconv.ParseInt(r.URL.Query().Get("cursor"), 10, 64)
		if err != nil {
			writeErr(w, 400, "invalid_request", "bad cursor")
			return
		}
		h.mu.Lock()
		if cursor < h.floor {
			h.mu.Unlock()
			writeErr(w, 410, "gone", "Your sync cursor has expired. Please re-bootstrap.")
			return
		}
		changes := []Change{}
		next := cursor
		for _, c := range h.feed {
			if c.Seq > cursor {
				changes = append(changes, c)
				next = c.Seq
			}
		}
		h.mu.Unlock()
		writeJSON(w, 200, map[string]any{"cursor": next, "changes": changes, "hasMore": false})
	case key == "GET /api/v1/vault/mailboxes":
		h.mu.Lock()
		h.vaultCalls++
		v := append([]map[string]any{}, h.vault...)
		h.mu.Unlock()
		writeJSON(w, 200, map[string]any{"mailboxes": v})
	case key == "POST /api/v1/marks":
		var req struct {
			Updates []struct {
				MessageIDHeaders []string `json:"messageIdHeaders"`
				Pinned           *bool    `json:"pinned"`
			} `json:"updates"`
		}
		_ = json.Unmarshal(body, &req)
		h.mu.Lock()
		h.marks = append(h.marks, body)
		marks := []map[string]any{}
		var seq int64
		for _, u := range req.Updates {
			for _, mid := range u.MessageIDHeaders {
				m := map[string]any{"id": "mrk_" + mid, "messageIdHeader": mid, "pinned": u.Pinned != nil && *u.Pinned,
					"muted": false, "screened": false, "updatedAt": "2026-01-01T00:00:00.000Z"}
				marks = append(marks, m)
				seq = h.appendLocked("mark", "upsert", "mrk_"+mid, m)
			}
		}
		h.mu.Unlock()
		if seq > 0 {
			h.hint(seq)
		}
		writeJSON(w, 200, map[string]any{"marks": marks})
	case key == "POST /api/v1/senders":
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		h.mu.Lock()
		h.senders = append(h.senders, body)
		h.mu.Unlock()
		email, _ := req["email"].(string)
		vip, _ := req["vip"].(bool)
		writeJSON(w, 200, map[string]any{"id": "snd_" + email, "email": email, "vip": vip, "blocked": false,
			"allowImages": false, "screening": "none", "updatedAt": "2026-01-01T00:00:00.000Z"})
	case key == "POST /api/v1/uploads":
		f, fh, err := r.FormFile("file")
		if err != nil {
			writeErr(w, 400, "invalid_request", "file missing: "+err.Error())
			return
		}
		data, _ := io.ReadAll(f)
		h.mu.Lock()
		h.uploads = append(h.uploads, Upload{Filename: fh.Filename, ContentType: fh.Header.Get("Content-Type"), Data: data})
		n := len(h.uploads)
		h.mu.Unlock()
		writeJSON(w, 200, map[string]any{"id": fmt.Sprintf("upl_%d", n), "filename": fh.Filename,
			"contentType": fh.Header.Get("Content-Type"), "size": len(data)})
	case key == "GET /api/v1/settings":
		h.mu.Lock()
		out := map[string]any{"account": copyMap(h.account), "device": copyMap(h.devSettings)}
		h.mu.Unlock()
		writeJSON(w, 200, out)
	case key == "PATCH /api/v1/settings":
		var req struct {
			Account map[string]any `json:"account"`
		}
		_ = json.Unmarshal(body, &req)
		h.mu.Lock()
		for k, v := range req.Account {
			h.account[k] = v
		}
		acct := copyMap(h.account)
		seq := h.appendLocked("settings", "upsert", "account", acct)
		out := map[string]any{"account": acct, "device": copyMap(h.devSettings)}
		h.mu.Unlock()
		h.hint(seq)
		writeJSON(w, 200, out)
	case key == "POST /api/v1/tags":
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		h.mu.Lock()
		tag := map[string]any{"id": fmt.Sprintf("tag_%d", len(h.tags)+1), "name": req["name"], "color": req["color"]}
		h.tags = append(h.tags, tag)
		seq := h.appendLocked("tag", "upsert", tag["id"].(string), tag)
		h.mu.Unlock()
		h.hint(seq)
		writeJSON(w, 200, tag)
	case key == "GET /api/v1/tags":
		h.mu.Lock()
		out := map[string]any{"tags": h.tags}
		h.mu.Unlock()
		writeJSON(w, 200, out)
	case key == "GET /api/v1/stream":
		// A streamed response (proxy flushing).
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(200)
		for i := 0; i < 3; i++ {
			fmt.Fprintf(w, "chunk%d\n", i)
			w.(http.Flusher).Flush()
		}
	default:
		writeErr(w, 404, "not_found", "Endpoint not found")
	}
}

func (h *Hub) serveWS(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	actx, acancel := context.WithTimeout(ctx, 10*time.Second)
	_, data, err := c.Read(actx)
	acancel()
	if err != nil {
		return
	}
	var auth struct {
		Type  string `json:"type"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(data, &auth)
	h.mu.Lock()
	ok := auth.Type == "auth" && auth.Token == h.Token && !h.revoked
	seq := h.seq
	h.mu.Unlock()
	if !ok {
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"type":"error","code":"unauthorized","message":"Sign in required"}`))
		c.Close(4401, "unauthorized")
		return
	}
	conn := &wsConn{send: make(chan []byte, 64), cancel: cancel}
	h.mu.Lock()
	h.conns[conn] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.conns, conn)
		h.mu.Unlock()
	}()
	_ = c.Write(ctx, websocket.MessageText, []byte(fmt.Sprintf(`{"type":"hello","cursor":%d,"serverTime":"%s","deviceId":"%s"}`,
		seq, time.Now().UTC().Format(time.RFC3339), h.DevID)))
	go func() {
		defer cancel()
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if strings.Contains(string(data), `"ping"`) {
				select {
				case conn.send <- []byte(`{"type":"pong"}`):
				default:
				}
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			c.Close(websocket.StatusGoingAway, "bye")
			return
		case msg := <-conn.send:
			if err := c.Write(ctx, websocket.MessageText, msg); err != nil {
				return
			}
			if strings.Contains(string(msg), "session.revoked") {
				c.Close(4001, "session revoked")
				return
			}
		}
	}
}
