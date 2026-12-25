// Package api hosts the Hub's HTTP router and global middleware. Subsystems
// register their routes on a *Server; see docs/dev/CONTRACT.md for which
// subsystem owns which path.
package api

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/i18n"
)

// Access controls who may call a route.
type Access int

const (
	Public Access = iota // anyone (principal may still be set)
	Authed               // any signed-in user
	Admin                // Hub administrators only
)

// BootstrapFunc contributes one top-level key to GET /api/v1/sync/bootstrap.
type BootstrapFunc func(ctx context.Context, p *core.Principal) (any, error)

// Server is the HTTP router plus middleware.
type Server struct {
	cfg  *config.Config
	log  *slog.Logger
	auth core.Authenticator
	mux  *http.ServeMux

	mu         sync.Mutex
	bootstrap  map[string]BootstrapFunc
	bootOrder  []string
	csrfExempt []string
	formPosts  map[string]bool // exact paths accepting top-level HTML form posts
	compressOn bool            // gzip text responses (compress.go)
	// While indexOpen is false (mail.db locked, ZERO-ACCESS.md) API calls
	// answer 423 unless indexFree allows them.
	indexOpen func() bool
	indexFree func(*http.Request) bool
	// gates run after authentication and may refuse a request (hosted
	// mode: routes managed by Postern+, read-only plans).
	gates []func(*http.Request) error
	// language resolves a signed-in user's language (SetLanguage).
	language func(*http.Request, *core.Principal) i18n.Lang
}

// SetLanguage sets how the language of a signed-in user's requests is found
// (error messages and other text the Hub writes). Without it, and for
// anonymous requests, the Accept-Language header decides.
func (s *Server) SetLanguage(fn func(*http.Request, *core.Principal) i18n.Lang) {
	s.mu.Lock()
	s.language = fn
	s.mu.Unlock()
}

// AddGate registers a check that runs for every request after
// authentication (the principal is in the context). A non-nil error is
// written as the response.
func (s *Server) AddGate(fn func(*http.Request) error) {
	s.mu.Lock()
	s.gates = append(s.gates, fn)
	s.mu.Unlock()
}

func (s *Server) runGates(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		gates := s.gates
		s.mu.Unlock()
		for _, g := range gates {
			if err := g(r); err != nil {
				httpx.WriteError(w, r, s.log, err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// IndexGate makes API calls answer 423 locked while open() is false, except
// those free(r) allows (signing in, devices, unlocking).
func (s *Server) IndexGate(open func() bool, free func(*http.Request) bool) {
	s.indexOpen, s.indexFree = open, free
}

func (s *Server) indexGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.indexOpen != nil && strings.HasPrefix(r.URL.Path, "/api/") && !s.indexOpen() && (s.indexFree == nil || !s.indexFree(r)) {
			httpx.WriteError(w, r, s.log, httpx.ErrIndexLocked)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// New creates a Server. auth may be nil in tests (everything is anonymous).
func New(cfg *config.Config, log *slog.Logger, auth core.Authenticator) *Server {
	return &Server{cfg: cfg, log: log, auth: auth, mux: http.NewServeMux(), bootstrap: map[string]BootstrapFunc{}}
}

// Config returns the Hub configuration.
func (s *Server) Config() *config.Config { return s.cfg }

// Handle registers an API route, e.g. s.Handle("GET /api/v1/threads/{id}", api.Authed, h).
func (s *Server) Handle(pattern string, access Access, h httpx.HandlerFunc) {
	s.mux.Handle(pattern, s.guard(access, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			httpx.WriteError(w, r, s.log, err)
		}
	})))
}

// HandleHTTP registers a plain http.Handler (WebSocket upgrades, file
// downloads, static files, OAuth redirects) with an access check.
func (s *Server) HandleHTTP(pattern string, access Access, h http.Handler) {
	s.mux.Handle(pattern, s.guard(access, h))
}

// CSRFExempt disables the X-MC-Client header requirement for paths with the
// given prefix (only for endpoints called by third parties, e.g. webhooks).
func (s *Server) CSRFExempt(prefix string) {
	s.mu.Lock()
	s.csrfExempt = append(s.csrfExempt, prefix)
	s.mu.Unlock()
}

// FormPost lets a top-level HTML form post reach path without the
// X-MC-Client header (forms can't set headers). Such requests must instead
// carry a same-origin Origin header (and, when the browser sends it,
// Sec-Fetch-Site: same-origin); the session cookie is SameSite=Lax, so
// cross-site posts don't carry it either. Used where the answer must be a
// browser navigation that page scripts can't read (app sign-in redirect).
func (s *Server) FormPost(path string) {
	s.mu.Lock()
	if s.formPosts == nil {
		s.formPosts = map[string]bool{}
	}
	s.formPosts[path] = true
	s.mu.Unlock()
}

// AddBootstrap registers a contributor for the bootstrap snapshot.
func (s *Server) AddBootstrap(key string, fn BootstrapFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.bootstrap[key]; dup {
		panic("api: duplicate bootstrap key " + key)
	}
	s.bootstrap[key] = fn
	s.bootOrder = append(s.bootOrder, key)
}

// Bootstrap runs every contributor and returns the merged snapshot.
func (s *Server) Bootstrap(ctx context.Context, p *core.Principal) (map[string]any, error) {
	return s.BootstrapWithout(ctx, p)
}

// BootstrapWithout is Bootstrap without the contributors named in skip.
func (s *Server) BootstrapWithout(ctx context.Context, p *core.Principal, skip ...string) (map[string]any, error) {
	s.mu.Lock()
	order := append([]string(nil), s.bootOrder...)
	fns := make(map[string]BootstrapFunc, len(s.bootstrap))
	for k, v := range s.bootstrap {
		fns[k] = v
	}
	s.mu.Unlock()
	out := make(map[string]any, len(order))
	for _, k := range order {
		if slices.Contains(skip, k) {
			continue
		}
		v, err := fns[k](ctx, p)
		if err != nil {
			return nil, fmt.Errorf("bootstrap %s: %w", k, err)
		}
		out[k] = v
	}
	return out, nil
}

// BootstrapKey runs one contributor (ok is false when the key is unknown).
func (s *Server) BootstrapKey(ctx context.Context, p *core.Principal, key string) (v any, ok bool, err error) {
	s.mu.Lock()
	fn, ok := s.bootstrap[key]
	s.mu.Unlock()
	if !ok {
		return nil, false, nil
	}
	v, err = fn(ctx, p)
	return v, true, err
}

func (s *Server) guard(access Access, h http.Handler) http.Handler {
	if access == Public {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := httpx.PrincipalFrom(r.Context())
		if p == nil {
			httpx.WriteError(w, r, s.log, httpx.Unauthorized("Sign in required"))
			return
		}
		if access == Admin && !p.IsAdmin() {
			httpx.WriteError(w, r, s.log, httpx.Forbidden("Administrator access required"))
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Handler returns the root handler with all global middleware applied.
func (s *Server) Handler() http.Handler {
	var h http.Handler = s.mux
	h = s.runGates(h)
	h = s.indexGate(h)
	h = s.csrf(h)
	h = s.authenticate(h)
	h = s.compress(h)
	h = s.securityHeaders(h)
	h = s.logRequests(h)
	h = s.recoverer(h)
	return h
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.auth != nil {
			p, err := s.auth.Authenticate(r)
			if err != nil {
				if strings.HasPrefix(r.URL.Path, "/api/") {
					var he *httpx.Error
					if !errors.As(err, &he) {
						he = httpx.Unauthorized("Your session has expired. Please sign in again.")
					}
					httpx.WriteError(w, r, s.log, he)
					return
				}
				p = nil // web pages: treat as anonymous, the app will show sign-in
			}
			if p != nil {
				r = r.WithContext(httpx.WithPrincipal(r.Context(), p))
				s.mu.Lock()
				lang := s.language
				s.mu.Unlock()
				if lang != nil {
					req := r
					r = r.WithContext(httpx.WithLanguage(r.Context(), sync.OnceValue(func() i18n.Lang { return lang(req, p) })))
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// csrf requires the X-MC-Client header on every state-changing /api/ request.
// Browsers cannot send custom headers cross-origin without a CORS preflight,
// which the Hub never grants. Requests carrying an Origin header must also be
// same-origin.
func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || isSafeMethod(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		s.mu.Lock()
		exempt := false
		for _, p := range s.csrfExempt {
			if strings.HasPrefix(r.URL.Path, p) {
				exempt = true
				break
			}
		}
		form := s.formPosts[r.URL.Path]
		s.mu.Unlock()
		if !exempt && form && r.Header.Get("X-MC-Client") == "" {
			origin := r.Header.Get("Origin")
			site := r.Header.Get("Sec-Fetch-Site")
			if origin == "" || origin == "null" || !s.sameOrigin(r, origin) || (site != "" && site != "same-origin") {
				httpx.WriteError(w, r, s.log, httpx.E(http.StatusForbidden, httpx.CodeCSRF, "Cross-origin request rejected"))
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if !exempt {
			if r.Header.Get("X-MC-Client") == "" {
				httpx.WriteError(w, r, s.log, httpx.E(http.StatusForbidden, httpx.CodeCSRF, "Missing X-MC-Client header"))
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" && origin != "null" {
				if !s.sameOrigin(r, origin) {
					httpx.WriteError(w, r, s.log, httpx.E(http.StatusForbidden, httpx.CodeCSRF, "Cross-origin request rejected"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) sameOrigin(r *http.Request, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if s.cfg.PublicURL != "" {
		if pu, err := url.Parse(s.cfg.PublicURL); err == nil && strings.EqualFold(pu.Host, u.Host) {
			return true
		}
	}
	host := r.Host
	if s.cfg.TrustProxy {
		if xh := r.Header.Get("X-Forwarded-Host"); xh != "" {
			host = strings.TrimSpace(strings.Split(xh, ",")[0])
		}
	}
	return strings.EqualFold(u.Host, host)
}

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		if httpx.Scheme(r, s.cfg.TrustProxy) == "https" {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.log.Error("panic in handler", "path", r.URL.Path, "panic", v, "stack", string(debug.Stack()))
				httpx.WriteError(w, r, nil, httpx.Internal(fmt.Errorf("panic: %v", v)))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		level := slog.LevelDebug
		if rec.status >= 500 {
			level = slog.LevelWarn
		}
		s.log.Log(r.Context(), level, "http", "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "dur", time.Since(start).Round(time.Microsecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wrote {
		r.status = code
		r.wrote = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wrote = true
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// Flush supports streaming responses.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack supports WebSocket upgrades.
func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijack not supported")
	}
	r.status = http.StatusSwitchingProtocols
	return h.Hijack()
}
