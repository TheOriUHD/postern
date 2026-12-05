package clientmode

import (
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
)

// LocalCookie is the HttpOnly cookie set by GET /api/v1/auth/local.
const LocalCookie = "mc_local"

func newLocalToken() string { return "mcl_" + ids.Token(32) }

// checkLocalToken compares tok with the current local token in constant time.
func (e *Engine) checkLocalToken(tok string) bool {
	cur := e.Token()
	if cur == "" || tok == "" {
		return false
	}
	a := sha256.Sum256([]byte(tok))
	b := sha256.Sum256([]byte(cur))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// localAuth implements core.Authenticator with the engine's local token:
// "Authorization: Bearer <token>" (native clients) or the mc_local cookie
// (the desktop UI). The principal is the Hub user/device of the session.
type localAuth struct{ e *Engine }

var _ core.Authenticator = (*localAuth)(nil)

// lenientPaths ignore a stale token (anonymous instead of 401), so a client
// with an old cookie can still read /info or exchange a fresh token.
var lenientPaths = map[string]bool{
	"/api/v1/info":       true,
	"/api/v1/auth/local": true,
}

func (a *localAuth) Authenticate(r *http.Request) (*core.Principal, error) {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return nil, nil
	}
	tok, viaCookie := localTokenFrom(r)
	if tok == "" {
		return nil, nil
	}
	if !a.e.checkLocalToken(tok) {
		if lenientPaths[r.URL.Path] {
			return nil, nil
		}
		if a.e.signedOut.Load() {
			return nil, httpx.Unauthorized("This device was signed out of the Hub.")
		}
		return nil, httpx.Unauthorized("Invalid local engine token")
	}
	p := a.e.principal.Load()
	if p == nil {
		return nil, httpx.Unauthorized("The engine is not signed in")
	}
	cp := *p
	cp.ViaCookie = viaCookie
	return &cp, nil
}

func localTokenFrom(r *http.Request) (string, bool) {
	if h := r.Header.Get("Authorization"); h != "" {
		if scheme, tok, ok := strings.Cut(h, " "); ok && strings.EqualFold(scheme, "Bearer") {
			return strings.TrimSpace(tok), false
		}
	}
	if c, err := r.Cookie(LocalCookie); err == nil && c.Value != "" {
		return c.Value, true
	}
	return "", false
}

// handleAuthLocal serves GET /api/v1/auth/local?token=…: it sets the
// mc_local cookie for the engine origin and redirects to the web UI.
func (e *Engine) handleAuthLocal(w http.ResponseWriter, r *http.Request) error {
	tok := r.URL.Query().Get("token")
	if !e.checkLocalToken(tok) {
		return httpx.Unauthorized("Invalid local engine token")
	}
	http.SetCookie(w, &http.Cookie{
		Name:     LocalCookie,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/", http.StatusFound)
	return nil
}

// hostAllowed blocks DNS-rebinding: when the engine listens on loopback, the
// Host header must name a loopback host.
func (e *Engine) hostAllowed(r *http.Request) bool {
	if e.ln == nil || !isLoopbackAddr(e.ln.Addr()) {
		return true
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
