package clientmode

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httputil"
	"strings"

	"postern/hub/internal/httpx"
)

// isProxied reports whether method+path is a control-plane route that the
// engine forwards to the Hub (DIRECT-MODE.md §3 route table). Everything else
// is served locally (mail-core, the engine's own routes, the web UI).
func isProxied(method, p string) bool {
	const prefix = "/api/v1/"
	if !strings.HasPrefix(p, prefix) {
		return false
	}
	segs := strings.Split(strings.TrimSuffix(p[len(prefix):], "/"), "/")
	n := len(segs)
	switch segs[0] {
	case "auth":
		// /api/v1/auth/* except the engine's own /auth/local.
		return !(n == 2 && segs[1] == "local")
	case "setup", "account", "devices", "pairing", "settings", "admin", "alerts",
		"identities", "signatures", "spaces", "tags", "splits", "templates", "drafts", "outbox", "uploads",
		"marks", "senders",
		"import", "exports": // imports run on the Hub, which holds the mailbox credentials
		return true
	case "smime":
		// Changes go to the Hub; the list is answered from the device's copy, so the
		// compose window knows about a certificate while the Hub is away.
		return method != http.MethodGet && method != http.MethodHead
	case "mailboxes":
		switch {
		case n == 1: // GET is local (config merged with local sync status); POST adds on the Hub
			return method != http.MethodGet && method != http.MethodHead
		case segs[1] == "discover" || segs[1] == "oauth":
			return true
		case n == 2: // /mailboxes/{id}
			return method == http.MethodPatch || method == http.MethodDelete
		case n == 3 && (segs[2] == "credentials" || segs[2] == "out-of-office" || segs[2] == "server-filters"):
			return true // out-of-office and server filters are Hub settings (provider calls, the Hub's responder)
		}
		return false // /mailboxes/{id}/resync
	case "rules":
		switch {
		case n == 1:
			return true
		case segs[1] == "test":
			return false
		case n == 2: // /rules/{id} CRUD, /rules/activity, /rules/settings, /rules/queue, /rules/captured
			return true
		case n == 3 && (segs[2] == "apply" || segs[2] == "run"):
			return false // /rules/{id}/apply and /run (Quick Steps, Run on folder) run against local mail
		}
		return true // activity undo, captured and queue items (Hub-owned)
	case "ai":
		return n == 2 && segs[1] == "config"
	case "folders":
		switch n {
		case 1:
			return method == http.MethodPost // the Hub creates the folder at the provider
		case 2: // PATCH: folder prefs; PUT/DELETE: rename, move, delete at the provider
			return method == http.MethodPatch || method == http.MethodPut || method == http.MethodDelete
		case 3:
			return segs[2] == "export" // the Hub streams the whole folder
		}
		return false
	}
	return false
}

var errGatewayDown = errors.New("clientmode: the Hub's gateway reports it down")

// securityHeaders set by the engine's own middleware; the Hub's copies are
// dropped from proxied responses to avoid duplicates.
var securityHeaders = []string{
	"X-Content-Type-Options", "Referrer-Policy", "X-Frame-Options", "Cross-Origin-Opener-Policy",
	"Permissions-Policy", "Strict-Transport-Security",
}

// newProxy forwards a request to the Hub: same method, path, query and body;
// the local credentials are replaced by the device's Hub token, cookies are
// stripped both ways, and the response is streamed back.
func (e *Engine) newProxy() http.Handler {
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(e.hub.base)
			h := pr.Out.Header
			h.Del("Cookie")
			h.Del("Origin")
			h.Del("Referer")
			h.Set("Authorization", "Bearer "+e.hub.token)
			if h.Get("X-MC-Client") == "" {
				h.Set("X-MC-Client", "engine")
			}
			if h.Get("User-Agent") == "" {
				h.Set("User-Agent", e.hub.ua)
			}
		},
		Transport:     e.hub.http.Transport,
		FlushInterval: -1,
		ModifyResponse: func(res *http.Response) error {
			if gatewayDown(res) {
				return errGatewayDown // → ErrorHandler (local fallback / 503)
			}
			res.Header.Del("Set-Cookie")
			for _, k := range securityHeaders {
				res.Header.Del(k)
			}
			e.setHubOnline(true)
			if res.StatusCode < 300 && res.Request.Method == http.MethodPost && res.Request.URL.Path == "/api/v1/uploads" {
				// Remember the upload's metadata (optimistic drafts while offline).
				b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
				res.Body.Close()
				if err != nil {
					return err
				}
				e.rememberUpload(b)
				res.Body = io.NopCloser(bytes.NewReader(b))
			}
			if res.StatusCode < 300 && res.Request.Method == http.MethodPatch && res.Request.URL.Path == "/api/v1/settings" {
				// Take the saved settings at once: the app asks for the bodies on screen again
				// when "Pictures in messages" changes, before the Hub's feed would bring it.
				b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
				res.Body.Close()
				if err != nil {
					return err
				}
				e.rememberSettings(b)
				res.Body = io.NopCloser(bytes.NewReader(b))
			}
			switch {
			case res.StatusCode == http.StatusUnauthorized:
				// Maybe the device token was revoked; check (signs out on 401).
				e.verifySessionAsync()
			case res.StatusCode < 400 && res.Request.Method != http.MethodGet && res.Request.Method != http.MethodHead:
				// A control-plane write: pull the Hub feed right away so the
				// local feed reflects it without waiting for the WebSocket hint.
				e.kickPull()
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, r.Context().Err()) && r.Context().Err() != nil {
				return // client went away
			}
			e.setHubOnline(false)
			e.log.Debug("proxy to Hub failed", "method", r.Method, "path", r.URL.Path, "err", err)
			if fb, ok := r.Context().Value(fallbackKey{}).(func(http.ResponseWriter, *http.Request)); ok && fb != nil {
				fb(w, r) // the Hub is away: answer locally (write-behind)
				return
			}
			httpx.WriteError(w, r, nil, errUnreachable(err))
		},
	}
	return rp
}
