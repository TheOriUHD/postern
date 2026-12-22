// Package server implements the relay HTTP API (docs/dev/CONTRACT.md, "Push
// relay API"): POST /v1/register, POST /v1/push and GET /healthz.
//
// Privacy rules, enforced here and in the senders: payload content and full
// device tokens are never logged, and nothing about devices is stored.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"postern/relay/internal/push"
	"postern/relay/internal/store"
)

// Limits of the push API.
const (
	MaxMessagesPerRequest = 100
	MaxTitleRunes         = 256
	MaxBodyRunes          = 1024
	MaxCollapseKeyBytes   = 64 // APNs apns-collapse-id limit
	MaxThreadIDBytes      = 128
	MaxTokenBytes         = 4096
	MaxPayloadBytes       = 4096
	maxPushBodyBytes      = 1 << 20
	maxRegisterBodyBytes  = 4 << 10
	sendConcurrency       = 16
	sendTimeout           = 20 * time.Second
	flushEvery            = time.Minute
)

// Options configures a Server.
type Options struct {
	Store              *store.Store
	Log                *slog.Logger
	Senders            map[string]push.Sender // keyed by push.PlatformIOS / PlatformAndroid; missing = not configured
	RegistrationOpen   bool
	MaxPushPerMinute   int
	MaxRegisterPerHour int
	TrustProxy         bool
	ClientIPHeader     string // with TrustProxy: a header that holds the client IP and wins over X-Forwarded-For
	Version            string
	Now                func() time.Time
}

// Server is the relay HTTP handler.
type Server struct {
	opt      Options
	log      *slog.Logger
	pushLim  *limiter
	regLim   *limiter
	now      func() time.Time
	mux      *http.ServeMux
	statsMu  sync.Mutex
	pending  map[string]int64 // accepted messages not yet flushed to the store
	lastSeen map[string]time.Time
}

// New builds a Server.
func New(opt Options) *Server {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opt.MaxPushPerMinute <= 0 {
		opt.MaxPushPerMinute = 120
	}
	if opt.MaxRegisterPerHour <= 0 {
		opt.MaxRegisterPerHour = 10
	}
	if opt.Senders == nil {
		opt.Senders = map[string]push.Sender{}
	}
	s := &Server{
		opt:      opt,
		log:      opt.Log,
		now:      opt.Now,
		pushLim:  newLimiter(opt.MaxPushPerMinute, time.Minute, opt.Now),
		regLim:   newLimiter(opt.MaxRegisterPerHour, time.Hour, opt.Now),
		mux:      http.NewServeMux(),
		pending:  make(map[string]int64),
		lastSeen: make(map[string]time.Time),
	}
	s.mux.HandleFunc("POST /v1/register", s.handleRegister)
	s.mux.HandleFunc("POST /v1/push", s.handlePush)
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "Not found")
	})
	return s
}

// Handler returns the HTTP handler with logging and panic recovery.
func (s *Server) Handler() http.Handler {
	return s.recoverer(s.logRequests(s.mux))
}

// Run flushes push statistics periodically until ctx is cancelled.
func (s *Server) Run(ctx context.Context) {
	t := time.NewTicker(flushEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.Flush(context.Background())
			return
		case <-t.C:
			s.Flush(ctx)
		}
	}
}

// Flush writes accumulated push counters to the store.
func (s *Server) Flush(ctx context.Context) {
	s.statsMu.Lock()
	pending, seen := s.pending, s.lastSeen
	s.pending, s.lastSeen = make(map[string]int64), make(map[string]time.Time)
	s.statsMu.Unlock()
	for id, n := range pending {
		if err := s.opt.Store.RecordPushes(ctx, id, n, seen[id]); err != nil {
			s.log.Warn("record pushes", "hubId", id, "err", err)
		}
	}
}

// ── API errors (same shape as the Hub's ApiErrorBody) ───────────────────

type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var e apiError
	e.Error.Code, e.Error.Message = code, msg
	writeJSON(w, status, e)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "invalid_request", "Content-Type must be application/json")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Request body too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_request", "Invalid JSON body")
		}
		return false
	}
	return true
}

// ── GET /healthz ────────────────────────────────────────────────────────

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.opt.Store.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false})
		return
	}
	_, apns := s.opt.Senders[push.PlatformIOS]
	_, fcm := s.opt.Senders[push.PlatformAndroid]
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "apns": apns, "fcm": fcm, "version": s.opt.Version})
}

// ── POST /v1/register ───────────────────────────────────────────────────

type registerRequest struct {
	HubName string `json:"hubName"`
	Version string `json:"version"`
}

type registerResponse struct {
	HubID     string `json:"hubId"`
	HubSecret string `json:"hubSecret"`
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.opt.RegistrationOpen {
		writeError(w, http.StatusForbidden, "forbidden", "Registration is closed on this relay")
		return
	}
	if n, retry := s.regLim.take(s.clientIP(r), 1); n == 0 {
		setRetryAfter(w, retry)
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Too many registrations, try again later")
		return
	}
	var req registerRequest
	if !decodeJSON(w, r, maxRegisterBodyBytes, &req) {
		return
	}
	name := clean(req.HubName, 100)
	ver := clean(req.Version, 64)
	h, secret, err := s.opt.Store.Register(r.Context(), name, ver, s.now())
	if err != nil {
		s.log.Error("register", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "Could not register")
		return
	}
	s.log.Info("hub registered", "hubId", h.ID, "hubVersion", ver)
	writeJSON(w, http.StatusOK, registerResponse{HubID: h.ID, HubSecret: secret})
}

// clean trims, drops control characters and caps a free-text field.
func clean(v string, maxRunes int) string {
	v = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, strings.TrimSpace(v))
	if utf8.RuneCountInString(v) > maxRunes {
		v = string([]rune(v)[:maxRunes])
	}
	return v
}

func setRetryAfter(w http.ResponseWriter, d time.Duration) {
	secs := int(d.Seconds() + 0.999)
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
}

// clientIP returns the caller's IP. Behind a trusted proxy it uses the header
// named in ClientIPHeader (CF-Connecting-IP behind Cloudflare, whose tunnel does
// not append to X-Forwarded-For the way a reverse proxy does), else the
// right-most X-Forwarded-For entry (the one the proxy appended).
func (s *Server) clientIP(r *http.Request) string {
	if s.opt.TrustProxy {
		if h := s.opt.ClientIPHeader; h != "" {
			if ip := strings.TrimSpace(r.Header.Get(h)); net.ParseIP(ip) != nil {
				return ip
			}
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				if ip := strings.TrimSpace(parts[i]); ip != "" {
					return ip
				}
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ── POST /v1/push ───────────────────────────────────────────────────────

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	secret := bearer(r)
	if secret == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Missing bearer secret")
		return
	}
	var req push.Request
	if !decodeJSON(w, r, maxPushBodyBytes, &req) {
		return
	}
	if req.HubID == "" || len(req.HubID) > 64 {
		writeError(w, http.StatusBadRequest, "invalid_request", "hubId is required")
		return
	}
	hub, err := s.opt.Store.Get(r.Context(), req.HubID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.log.Error("load hub", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "Internal error")
		return
	}
	if hub == nil || !store.SecretMatches(secret, hub.SecretHash) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Unknown hub or wrong secret")
		return
	}
	if hub.Disabled {
		writeError(w, http.StatusForbidden, "forbidden", "This hub is disabled on the relay")
		return
	}
	if len(req.Messages) == 0 {
		writeJSON(w, http.StatusOK, push.Response{Results: []push.Result{}})
		return
	}
	if len(req.Messages) > MaxMessagesPerRequest {
		writeError(w, http.StatusBadRequest, "invalid_request", "At most 100 messages per request")
		return
	}

	results := make([]push.Result, len(req.Messages))
	var toSend []int
	for i := range req.Messages {
		m := &req.Messages[i]
		results[i].Token = m.Token
		if errCode, unregistered := normalize(m); errCode != "" {
			results[i].Error, results[i].Unregistered = errCode, unregistered
			continue
		}
		toSend = append(toSend, i)
	}

	granted, retry := s.pushLim.take(hub.ID, len(toSend))
	if granted == 0 && len(toSend) > 0 {
		setRetryAfter(w, retry)
		s.log.Warn("push rate limited", "hubId", hub.ID, "messages", len(toSend))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Push rate limit exceeded")
		return
	}
	for _, i := range toSend[granted:] {
		results[i].Error = push.ErrRateLimited
	}
	toSend = toSend[:granted]

	start := s.now()
	s.deliver(r.Context(), hub.ID, req.Messages, toSend, results)

	var ok, unreg, failed int
	for _, res := range results {
		switch {
		case res.OK:
			ok++
		case res.Unregistered:
			unreg++
		default:
			failed++
		}
	}
	s.recordStats(hub.ID, int64(granted))
	s.log.Info("push", "hubId", hub.ID, "messages", len(req.Messages), "ok", ok,
		"unregistered", unreg, "failed", failed, "ms", s.now().Sub(start).Milliseconds())
	writeJSON(w, http.StatusOK, push.Response{Results: results})
}

// deliver sends the selected messages concurrently and fills results.
func (s *Server) deliver(ctx context.Context, hubID string, msgs []push.Message, idx []int, results []push.Result) {
	sem := make(chan struct{}, sendConcurrency)
	var wg sync.WaitGroup
	for _, i := range idx {
		m := msgs[i]
		sender := s.opt.Senders[m.Platform]
		if sender == nil {
			results[i].Error = push.ErrNotConfigured
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, m push.Message) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				if v := recover(); v != nil {
					s.log.Error("sender panic", "platform", m.Platform, "panic", v)
					results[i].Error = push.ErrInternal
				}
			}()
			sctx, cancel := context.WithTimeout(ctx, sendTimeout)
			defer cancel()
			out := sender.Send(sctx, hubID, m)
			results[i].OK = out.OK
			results[i].Unregistered = out.Unregistered
			if !out.OK {
				results[i].Error = out.Err
				if results[i].Error == "" {
					results[i].Error = push.ErrInternal
				}
				s.log.Debug("push failed", "hubId", hubID, "platform", m.Platform,
					"tok", push.TokenHint(m.Token), "status", out.Status, "reason", out.Err,
					"unregistered", out.Unregistered)
			}
		}(i, m)
	}
	wg.Wait()
}

func (s *Server) recordStats(hubID string, n int64) {
	if n == 0 {
		return
	}
	s.statsMu.Lock()
	s.pending[hubID] += n
	s.lastSeen[hubID] = s.now()
	s.statsMu.Unlock()
}

// normalize validates and trims one message in place. It returns an error
// code for invalid messages, and whether the token itself is unusable (the
// Hub should then delete the registration).
func normalize(m *push.Message) (code string, unregistered bool) {
	switch m.Platform {
	case push.PlatformIOS:
		if !validAPNsToken(m.Token) {
			return push.ErrInvalidToken, true
		}
	case push.PlatformAndroid:
		if !validFCMToken(m.Token) {
			return push.ErrInvalidToken, true
		}
	default:
		return push.ErrInvalid, false
	}
	switch m.Priority {
	case "", push.PriorityHigh, push.PriorityNormal:
	default:
		return push.ErrInvalid, false
	}
	p := &m.Payload
	if p.Type != push.TypeMail && p.Type != push.TypeWake && (p.Type != push.TypeBadge || p.Badge == nil || m.Platform != push.PlatformIOS) {
		return push.ErrInvalid, false
	}
	if len(m.CollapseKey) > MaxCollapseKeyBytes || len(p.ThreadID) > MaxThreadIDBytes ||
		len(p.MailboxID) > MaxThreadIDBytes || len(p.MessageID) > MaxThreadIDBytes || len(p.Sound) > 32 || p.Count < 0 {
		return push.ErrInvalid, false
	}
	if p.Badge != nil && (*p.Badge < 0 || *p.Badge > 99_999) {
		return push.ErrInvalid, false
	}
	p.Title = truncate(p.Title, MaxTitleRunes)
	p.Body = truncate(p.Body, MaxBodyRunes)
	if b, _ := json.Marshal(p); len(b) > MaxPayloadBytes {
		return push.ErrTooLarge, false
	}
	return "", false
}

func truncate(s string, maxRunes int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	return string([]rune(s)[:maxRunes-1]) + "…"
}

// APNs device tokens are hex strings (32 bytes today; Apple says the length
// may change, so accept up to 200 hex chars). Hex-only also keeps the token
// safe to put in the request path.
func validAPNsToken(t string) bool {
	if len(t) < 32 || len(t) > 200 || len(t)%2 != 0 {
		return false
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// FCM registration tokens are opaque printable ASCII (about 150-250 chars).
func validFCMToken(t string) bool {
	if len(t) < 16 || len(t) > MaxTokenBytes {
		return false
	}
	for i := 0; i < len(t); i++ {
		if c := t[i]; c <= 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
}

// ── middleware ──────────────────────────────────────────────────────────

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		// Path only: no query strings, no bodies, no IPs.
		level := slog.LevelDebug
		if rec.status >= 500 {
			level = slog.LevelWarn
		}
		s.log.Log(r.Context(), level, "request", "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "ms", time.Since(start).Milliseconds())
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.log.Error("panic", "path", r.URL.Path, "panic", v)
				writeError(w, http.StatusInternalServerError, "internal", "Internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
