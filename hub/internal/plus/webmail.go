package plus

import (
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// One address for every customer's web app (POSTERN_PLUS_WEBMAIL_URL, webmail.posternmail.app).
//
// The browser carries a routing cookie that names the account's Hub; the service forwards each
// request to that Hub over its socket (or local port) with X-Forwarded-Host set to the webmail
// host, which the Hub accepts as an alias of its own address (POSTERN_PUBLIC_ALIASES). The Hub
// still signs the browser in itself, through OIDC with the Postern+ account, so the routing
// cookie only picks a Hub and grants nothing.
//
//   webmail/<path>, no routing cookie   → portal /webmail?next=<path> (sign in to Postern+ first)
//   portal /webmail                      → webmail/_postern/enter?t=<ticket>&next=<path>
//   webmail/_postern/enter               → routing cookie, then the Hub's OIDC sign-in → <path>
//   portal "Open web app"                → portal /webmail, so the route follows the signed-in account

const (
	webmailCookie    = "postern_webmail"
	webmailTicketTTL = 2 * time.Minute
	webmailRouteTTL  = 30 * 24 * time.Hour
	webmailEnterPath = "/_postern/enter"
)

func (c *Config) webmailHost() string {
	if c.WebmailURL == "" {
		return ""
	}
	u, err := url.Parse(c.WebmailURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// ─── signed values ───

// webmailSign makes "<payload>.<mac>" over hub, account and expiry (and a nonce for tickets).
func (s *Service) webmailSign(label string, parts ...string) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, "|")))
	return payload + "." + s.keys.mac("webmail-"+label, payload)
}

// webmailOpen checks a signed value and its expiry (the last part) and returns the parts.
func (s *Service) webmailOpen(label, v string, n int) ([]string, bool) {
	payload, mac, found := strings.Cut(v, ".")
	if !found || !constEq(mac, s.keys.mac("webmail-"+label, payload)) {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != n {
		return nil, false
	}
	exp, err := strconv.ParseInt(parts[n-1], 10, 64)
	if err != nil || s.now().Unix() > exp {
		return nil, false
	}
	return parts, true
}

// Tickets are single use: a used nonce is remembered until the ticket would have expired.
var (
	webmailUsedMu sync.Mutex
	webmailUsed   = map[string]time.Time{}
)

func (s *Service) webmailUseNonce(nonce string) bool {
	now := s.now()
	webmailUsedMu.Lock()
	defer webmailUsedMu.Unlock()
	for k, exp := range webmailUsed {
		if now.After(exp) {
			delete(webmailUsed, k)
		}
	}
	if _, used := webmailUsed[nonce]; used {
		return false
	}
	webmailUsed[nonce] = now.Add(webmailTicketTTL + time.Minute)
	return true
}

// webmailNext keeps only a path on the webmail host ("/mail/inbox"), never another site.
func webmailNext(next string) string {
	if next == "" || len(next) > 1024 || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") ||
		strings.ContainsAny(next, "\\\r\n\t") || strings.HasPrefix(next, "/api/") || strings.HasPrefix(next, "/_postern/") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	return next
}

// ─── portal side: GET /webmail ───

// hWebmailStart (portal, GET /webmail) hands the signed-in account's Hub to the webmail host.
func (s *Service) hWebmailStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.cfg.WebmailURL == "" {
		http.NotFound(w, r)
		return
	}
	next := webmailNext(r.URL.Query().Get("next"))
	self := "/webmail"
	if next != "/" {
		self += "?next=" + url.QueryEscape(next)
	}
	p, err := s.sessionFrom(r)
	if err != nil {
		http.Redirect(w, r, "/signin?next="+url.QueryEscape(self), http.StatusFound)
		return
	}
	h, _, err := s.hubOf(r.Context(), p.acct)
	if err != nil {
		if err == errNoHub {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		de := requestLang(r, p.acct.Lang) == "de"
		title, body := "Your Hub isn't running", "Your Hub isn't running right now. Try again in a minute."
		if de {
			title, body = "Dein Hub läuft gerade nicht", "Dein Hub läuft gerade nicht. Versuch es in einer Minute noch einmal."
		}
		s.errorPage(w, r, 503, title, body)
		return
	}
	exp := strconv.FormatInt(s.now().Add(webmailTicketTTL).Unix(), 10)
	t := s.webmailSign("ticket", h.ID, p.acct.ID, token(12), exp)
	http.Redirect(w, r, s.cfg.WebmailURL+webmailEnterPath+"?t="+url.QueryEscape(t)+"&next="+url.QueryEscape(next), http.StatusFound)
}

// ─── webmail host ───

func (s *Service) serveWebmail(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == webmailEnterPath {
		s.webmailEnter(w, r)
		return
	}
	h, ok := s.webmailRoute(r)
	if !ok && (r.Method == http.MethodGet || r.Method == http.MethodHead) && webmailShellFile(r.URL.Path) {
		// The web app's own files are the same public files on every Hub, and some fetches
		// (the service worker script and its update checks) don't carry the routing cookie.
		h, ok = s.webmailShellHub(r)
	}
	if !ok {
		if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") {
			s.webmailToPortal(w, r, r.URL.RequestURI())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"Sign in to continue."}}`))
		return
	}
	s.webmailProxy(h).ServeHTTP(w, r)
}

// webmailShellFile: the web app's static files (apps/web/dist), served without sign-in.
func webmailShellFile(p string) bool {
	switch p {
	case "/sw.js", "/manifest.webmanifest", "/favicon.svg", "/theme-boot.js":
		return true
	}
	return strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, "/icons/")
}

// webmailShellHub is any running Hub, to serve the web app's static files from.
func (s *Service) webmailShellHub(r *http.Request) (*hubRow, bool) {
	if h, ok := webmailCache.get("shell", s.now()); ok {
		return h, true
	}
	var id string
	if s.db.QueryRowContext(r.Context(), `SELECT id FROM hubs WHERE status = 'running' ORDER BY created_at LIMIT 1`).Scan(&id) != nil {
		return nil, false
	}
	h, err := s.getHub(r.Context(), id)
	if err != nil {
		return nil, false
	}
	webmailCache.put("shell", h, s.now().Add(time.Minute))
	return h, true
}

func (s *Service) webmailToPortal(w http.ResponseWriter, r *http.Request, next string) {
	w.Header().Set("Cache-Control", "no-store")
	u := s.cfg.URL + "/webmail"
	if n := webmailNext(next); n != "/" {
		u += "?next=" + url.QueryEscape(n)
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (s *Service) webmailEnter(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	parts, ok := s.webmailOpen("ticket", q.Get("t"), 4)
	if !ok || !s.webmailUseNonce(parts[2]) {
		s.webmailToPortal(w, r, q.Get("next"))
		return
	}
	exp := strconv.FormatInt(s.now().Add(webmailRouteTTL).Unix(), 10)
	http.SetCookie(w, &http.Cookie{
		Name: webmailCookie, Value: s.webmailSign("route", parts[0], parts[1], exp), Path: "/",
		MaxAge: int(webmailRouteTTL / time.Second), HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: strings.HasPrefix(s.cfg.WebmailURL, "https://"),
	})
	// The Hub signs the browser in with the Postern+ account (already signed in: no prompt).
	http.Redirect(w, r, "/api/v1/auth/oidc/start?returnTo="+url.QueryEscape(webmailNext(q.Get("next"))), http.StatusFound)
}

// webmailRoute is the Hub the routing cookie names, while the account still has it.
func (s *Service) webmailRoute(r *http.Request) (*hubRow, bool) {
	c, err := r.Cookie(webmailCookie)
	if err != nil {
		return nil, false
	}
	parts, ok := s.webmailOpen("route", c.Value, 3)
	if !ok {
		return nil, false
	}
	if h, ok := webmailCache.get(c.Value, s.now()); ok {
		return h, true
	}
	a, err := getAccount(r.Context(), s.db, parts[1])
	if err != nil || a.SuspendedAt.Valid || !a.HubID.Valid || a.HubID.String != parts[0] {
		return nil, false
	}
	h, err := s.getHub(r.Context(), parts[0])
	if err != nil || h.Status != "running" {
		return nil, false
	}
	webmailCache.put(c.Value, h, s.now().Add(30*time.Second))
	return h, true
}

// webmailProxy forwards to one Hub (one reverse proxy and connection pool per Hub).
func (s *Service) webmailProxy(h *hubRow) http.Handler {
	webmailProxies.mu.Lock()
	defer webmailProxies.mu.Unlock()
	if p, ok := webmailProxies.m[h.ID]; ok {
		return p
	}
	base, rt := s.prov.Transport(h)
	target, _ := url.Parse(base)
	host := s.cfg.webmailHost()
	scheme := "https"
	if strings.HasPrefix(s.cfg.WebmailURL, "http://") {
		scheme = "http"
	}
	trust := s.cfg.TrustProxy
	p := &httputil.ReverseProxy{
		Transport:     rt,
		FlushInterval: -1, // server-sent events and long polls
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = host
			pr.Out.Header.Set("X-Forwarded-Host", host)
			pr.Out.Header.Set("X-Forwarded-Proto", scheme)
			// Caddy in front set X-Forwarded-For to the client; pass it on, never a client's own.
			if xff := pr.In.Header.Get("X-Forwarded-For"); trust && xff != "" {
				pr.Out.Header.Set("X-Forwarded-For", xff)
			} else if ip, _, err := net.SplitHostPort(pr.In.RemoteAddr); err == nil {
				pr.Out.Header.Set("X-Forwarded-For", ip)
			}
			// The routing cookie is the service's, not the Hub's.
			if cs := pr.In.Cookies(); len(cs) > 0 {
				pr.Out.Header.Del("Cookie")
				var keep []string
				for _, c := range cs {
					if c.Name != webmailCookie {
						keep = append(keep, c.Name+"="+c.Value)
					}
				}
				if len(keep) > 0 {
					pr.Out.Header.Set("Cookie", strings.Join(keep, "; "))
				}
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.log.Warn("webmail: the Hub didn't answer", "hub", h.ID, "err", err)
			w.WriteHeader(http.StatusBadGateway)
		},
	}
	webmailProxies.m[h.ID] = p
	return p
}

var webmailProxies = struct {
	mu sync.Mutex
	m  map[string]*httputil.ReverseProxy
}{m: map[string]*httputil.ReverseProxy{}}

// forgetWebmailHub drops a Hub's proxy and cached routes (deleted, moved, restarted elsewhere).
func forgetWebmailHub(id string) {
	webmailProxies.mu.Lock()
	delete(webmailProxies.m, id)
	webmailProxies.mu.Unlock()
	webmailCache.dropHub(id)
}

type routeCache struct {
	mu sync.Mutex
	m  map[string]routeEntry
}

type routeEntry struct {
	h   *hubRow
	exp time.Time
}

var webmailCache = &routeCache{m: map[string]routeEntry{}}

func (c *routeCache) get(k string, now time.Time) (*hubRow, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok || now.After(e.exp) {
		delete(c.m, k)
		return nil, false
	}
	return e.h, true
}

func (c *routeCache) put(k string, h *hubRow, exp time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) > 10000 {
		c.m = map[string]routeEntry{}
	}
	c.m[k] = routeEntry{h: h, exp: exp}
}

func (c *routeCache) dropHub(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.m {
		if e.h.ID == id {
			delete(c.m, k)
		}
	}
}
