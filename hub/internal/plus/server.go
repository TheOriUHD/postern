package plus

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"postern/hub/internal/httpx"
)

// Service is the Postern+ service.
type Service struct {
	cfg     *Config
	db      *DB
	keys    *keys
	log     *slog.Logger
	mailer  Mailer
	billing Billing
	prov    Provisioner
	oidc    *signer
	wa      *webauthn.WebAuthn
	limits  *limiters
	now     func() time.Time
	mux     *http.ServeMux

	ctx    context.Context
	cancel context.CancelFunc
	bg     sync.WaitGroup

	hubMu      sync.Mutex
	hubClients map[string]*hubClient
}

// Options lets tests replace parts.
type Options struct {
	Mailer      Mailer
	Provisioner Provisioner
	Now         func() time.Time
	Log         *slog.Logger
}

// New opens the database and keys and wires the service.
func New(ctx context.Context, cfg *Config, o Options) (*Service, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	log := o.Log
	if log == nil {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: parseLevel(cfg.LogLevel)}))
	}
	db, err := openDB(ctx, filepath.Join(cfg.DataDir, "plus.db"))
	if err != nil {
		return nil, err
	}
	k, err := loadKeys(filepath.Join(cfg.DataDir, "plus.key"))
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &Service{cfg: cfg, db: db, keys: k, log: log, limits: newLimiters(), now: time.Now, hubClients: map[string]*hubClient{}}
	if o.Now != nil {
		s.now = o.Now
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	if s.oidc, err = s.loadSigner(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.ensureWebhookSecret(ctx); err != nil {
		db.Close()
		return nil, err
	}
	// Passkeys need a domain name (not an IP address) as the relying party.
	if u, _ := url.Parse(cfg.URL); net.ParseIP(u.Hostname()) == nil {
		s.wa, err = webauthn.New(&webauthn.Config{RPDisplayName: "Postern+", RPID: u.Hostname(), RPOrigins: append([]string{cfg.URL}, cfg.ExtraOrigins...)})
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("webauthn: %w", err)
		}
	}
	s.mailer = o.Mailer
	if s.mailer == nil {
		s.mailer = newMailer(cfg, log)
	}
	s.prov = o.Provisioner
	if s.prov == nil {
		if s.prov, err = newProvisioner(cfg, log); err != nil {
			db.Close()
			return nil, err
		}
	}
	s.billing = newFakeBilling(s)
	if cfg.Free() {
		s.billing = noBilling{}
		if cfg.billingIgnored {
			log.Warn("POSTERN_PLUS_BILLING=fake is ignored in production: billing is off")
		}
		if err := s.liftBilling(ctx); err != nil {
			db.Close()
			return nil, err
		}
	}
	for _, c := range cfg.BetaCodes {
		_, _ = db.ExecContext(ctx, `INSERT OR IGNORE INTO beta_codes(code, note, max_uses, created_at) SELECT ?, 'from POSTERN_PLUS_BETA_CODES', 1000000, ?
			WHERE NOT EXISTS (SELECT 1 FROM kv WHERE key = ?)`, c, ts(s.now()), "revoked-code:"+c)
	}
	s.routes()
	return s, nil
}

// Close stops background work and closes the database. Hubs keep running
// (systemd) or are stopped (local provisioner).
func (s *Service) Close() error {
	s.cancel()
	s.bg.Wait()
	s.prov.Close()
	return s.db.Close()
}

func parseLevel(l string) slog.Level {
	switch strings.ToLower(l) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

// Handler is the service's HTTP handler.
func (s *Service) Handler() http.Handler {
	var h http.Handler = s.mux
	h = s.csrf(h)
	h = s.securityHeaders(h)
	portal := s.recoverer(h)
	if s.cfg.WebmailURL == "" {
		return portal
	}
	// webmail.<domain> is every customer's Hub, forwarded by account (webmail.go).
	webmail := s.recoverer(http.HandlerFunc(s.serveWebmail))
	host := s.cfg.webmailHost()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Host, host) {
			webmail.ServeHTTP(w, r)
			return
		}
		portal.ServeHTTP(w, r)
	})
}

// Run serves HTTP and runs the scheduler until ctx ends.
func (s *Service) Run(ctx context.Context) error {
	if err := s.prov.Start(ctx, s); err != nil {
		return err
	}
	srv := &http.Server{Addr: s.cfg.Listen, Handler: s.Handler(), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 120 * time.Second,
		ErrorLog: slog.NewLogLogger(s.log.Handler(), slog.LevelWarn)}
	ln, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		return err
	}
	s.log.Info("postern+ listening", "addr", s.cfg.Listen, "url", s.cfg.URL, "env", s.cfg.Env, "provisioner", s.cfg.Provisioner)
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		s.scheduler(s.ctx)
	}()
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// ─── errors and JSON ───

func apiErr(status int, code, msg string) *httpx.Error { return httpx.E(status, code, msg) }

var (
	errUnauthorized = apiErr(401, "unauthorized", "Sign in to continue.")
	errNotOwner     = apiErr(403, "forbidden", "Only the owner of this Postern+ account can do that.")
	errNoHub        = apiErr(409, "conflict", "This account has no Hub yet. Finish setting up in your Postern+ account.")
)

type handler func(w http.ResponseWriter, r *http.Request) error

func (s *Service) wrap(h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if err := h(w, r); err != nil {
			var he *httpx.Error
			if errors.As(err, &he) && he.Code == httpx.CodeRateLimited {
				if d, ok := he.Details.(map[string]int); ok {
					w.Header().Set("Retry-After", fmt.Sprint(d["retryAfter"]))
				}
			}
			httpx.WriteError(w, r, s.log, err)
		}
	})
}

func decode(r *http.Request, v any) error {
	if r.Body == nil || r.ContentLength == 0 {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return apiErr(400, "invalid_request", "The request isn't valid JSON.")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	httpx.WriteJSON(w, status, v)
	return nil
}

func ok(w http.ResponseWriter, v any) error { return writeJSON(w, 200, v) }

func noContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ─── middleware ───

func (s *Service) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(self)")
		if s.cfg.Secure() {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic", "path", r.URL.Path, "panic", v)
				httpx.WriteError(w, r, nil, apiErr(500, "internal", "Something went wrong on our side."))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// csrf: state-changing /api/ calls need the X-Postern-Plus header (browsers
// can't send it cross-site without a preflight we never allow) and, with an
// Origin header, the portal's origin.
func (s *Service) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("X-Postern-Plus") == "" {
				httpx.WriteError(w, r, nil, apiErr(403, "csrf", "Missing X-Postern-Plus header"))
				return
			}
			if o := r.Header.Get("Origin"); o != "" && o != "null" && !s.originOK(o) {
				httpx.WriteError(w, r, nil, apiErr(403, "csrf", "Cross-origin request rejected"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) originOK(o string) bool {
	o = strings.TrimRight(o, "/")
	if strings.EqualFold(o, s.cfg.URL) {
		return true
	}
	for _, e := range s.cfg.ExtraOrigins {
		if strings.EqualFold(o, e) {
			return true
		}
	}
	return false
}

func (s *Service) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if s.cfg.TrustProxy {
		if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
			if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
				parts := strings.Split(xf, ",")
				return strings.TrimSpace(parts[len(parts)-1])
			}
		}
	}
	return host
}

func loopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ─── rate limits ───

type bucket struct {
	tokens float64
	last   time.Time
}

type limiter struct {
	mu    sync.Mutex
	burst float64
	per   time.Duration
	m     map[string]*bucket
}

func newLimiter(burst int, per time.Duration) *limiter {
	return &limiter{burst: float64(burst), per: per, m: map[string]*bucket{}}
}

// take spends one token; it returns how long to wait when there is none.
func (l *limiter) take(key string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.m[key]
	if b == nil {
		b = &bucket{tokens: l.burst, last: now}
		l.m[key] = b
	}
	b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.last).Seconds()/l.per.Seconds())
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return 0
	}
	return time.Duration((1 - b.tokens) * float64(l.per))
}

func (l *limiter) sweep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, b := range l.m {
		if now.Sub(b.last) > time.Duration(l.burst)*l.per {
			delete(l.m, k)
		}
	}
}

type limiters struct {
	signin, signinAcct, signup, codes, mail, public *limiter
}

func newLimiters() *limiters {
	return &limiters{
		signin:     newLimiter(20, 30*time.Second), // per IP
		signinAcct: newLimiter(8, 2*time.Minute),   // per account
		signup:     newLimiter(6, 10*time.Minute),  // per IP
		codes:      newLimiter(5, 3*time.Minute),   // wrong codes per flow/account
		mail:       newLimiter(3, 2*time.Minute),   // emails per address
		public:     newLimiter(60, time.Second),    // anything else public, per IP
	}
}

func (l *limiters) sweep(now time.Time) {
	for _, x := range []*limiter{l.signin, l.signinAcct, l.signup, l.codes, l.mail, l.public} {
		x.sweep(now)
	}
}

func (s *Service) limit(l *limiter, key string) error {
	if wait := l.take(key, s.now()); wait > 0 {
		sec := int(math.Ceil(wait.Seconds()))
		e := apiErr(429, httpx.CodeRateLimited, fmt.Sprintf("Too many attempts. Try again in %d seconds.", sec))
		e.Details = map[string]int{"retryAfter": sec}
		return e
	}
	return nil
}

// ─── audit ───

func (s *Service) audit(ctx context.Context, accountID, actor, action, detail, ip string) {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO audit(at, account_id, actor, action, detail, ip) VALUES (?, ?, ?, ?, ?, ?)`,
		ts(s.now()), nullStr(accountID), actor, action, detail, ip); err != nil {
		s.log.Warn("audit write failed", "err", err)
	}
}

// AuditEntry is one audit log line.
type AuditEntry struct {
	At           string `json:"at"`
	Action       string `json:"action"`
	Detail       string `json:"detail"`
	IP           string `json:"ip"`
	Actor        string `json:"actor"`
	AccountEmail string `json:"accountEmail,omitempty"`
	ID           int64  `json:"id"`
}

func (s *Service) auditFor(ctx context.Context, accountID string, n int) ([]AuditEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, at, action, detail, ip, actor FROM audit WHERE account_id = ? ORDER BY id DESC LIMIT ?`, accountID, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var a AuditEntry
		if err := rows.Scan(&a.ID, &a.At, &a.Action, &a.Detail, &a.IP, &a.Actor); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ─── static portal ───

// servePortal serves the built portal with an SPA fallback to index.html.
func (s *Service) servePortal(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		httpx.WriteError(w, r, nil, apiErr(404, "not_found", "Not found"))
		return
	}
	dir := s.cfg.WebDir
	if dir == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>Postern+</title><p>The portal isn't built. Run <code>pnpm --filter @postern/plus build</code> and set POSTERN_PLUS_WEB_DIR.</p>`)
		return
	}
	clean := filepath.Clean("/" + r.URL.Path)
	p := filepath.Join(dir, filepath.FromSlash(clean))
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		if strings.HasPrefix(clean, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFile(w, r, p)
		return
	}
	if filepath.Ext(clean) != "" && !strings.HasSuffix(clean, ".html") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' https://challenges.cloudflare.com; "+
		"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; "+
		"frame-src https://challenges.cloudflare.com; form-action 'self' postern:; frame-ancestors 'none'; base-uri 'self'")
	http.ServeFile(w, r, filepath.Join(dir, "index.html"))
}

// rowsAffected is a helper for UPDATEs that must hit a row.
func rowsAffected(res sql.Result) int64 {
	n, _ := res.RowsAffected()
	return n
}

func firstOf(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// stepUpReq is the step-up part of a request body: the password, or a code
// from the authenticator app ("totp"; "code" is accepted too).
type stepUpReq struct {
	Password string `json:"password"`
	TOTP     string `json:"totp"`
	Code     string `json:"code"`
}

func (c stepUpReq) code() string { return firstOf(c.TOTP, c.Code) }
