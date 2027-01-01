// Package httpx contains HTTP helpers shared by all handlers: JSON encoding,
// the protocol error format, principal context and request metadata.
package httpx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
	"strings"

	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/i18n"
)

// HandlerFunc is an HTTP handler that may return an error. Returned errors
// are written in the protocol error format by the API server.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Error is an API error. Its JSON form is
//
//	{"error": {"code": "not_found", "message": "Thread not found", "details": ...}}
type Error struct {
	Status  int
	Code    string
	Message string
	Details any
	Err     error // internal cause, never sent to clients
	// Detail is the technical cause (a server's own words, a Go error), for a
	// "Details" disclosure. Never part of Message and never translated.
	Detail string
}

// WithDetail returns e carrying err's text as its technical detail.
func (e *Error) WithDetail(err error) *Error {
	if err != nil {
		e.Err, e.Detail = err, clipDetail(err.Error())
	}
	return e
}

func clipDetail(s string) string {
	const limit = 500
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Err }

// Protocol error codes (keep in sync with packages/protocol ErrorCode).
const (
	CodeInvalidRequest = "invalid_request"
	CodeUnauthorized   = "unauthorized"
	CodeForbidden      = "forbidden"
	CodeNotFound       = "not_found"
	CodeConflict       = "conflict"
	CodeGone           = "gone"
	CodeTooLarge       = "too_large"
	CodeRateLimited    = "rate_limited"
	CodeTOTPRequired   = "totp_required"
	CodeSetupRequired  = "setup_required"
	CodeAuthFailed     = "auth_failed"    // provider rejected credentials
	CodeProviderError  = "provider_error" // provider unreachable / failed
	CodeNotConfigured  = "not_configured" // e.g. Google OAuth client not set up
	CodeCSRF           = "csrf"
	CodeReauthRequired = "reauth_required" // confirm with the password or sign in again first
	CodeNotImplemented = "not_implemented" // endpoint reserved for a later version
	CodeInternal       = "internal"
	CodeLocked         = "locked" // zero-access: a device must unlock the user's data first
)

// E creates an Error.
func E(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Errorf creates an Error with a formatted message.
func Errorf(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// BadRequest is a 400 invalid_request error.
func BadRequest(format string, args ...any) *Error {
	return Errorf(http.StatusBadRequest, CodeInvalidRequest, format, args...)
}

// NotFound is a 404 error for the named thing ("Thread", "Mailbox", ...).
func NotFound(what string) *Error {
	return Errorf(http.StatusNotFound, CodeNotFound, "%s not found", what)
}

// Forbidden is a 403 error.
func Forbidden(msg string) *Error { return E(http.StatusForbidden, CodeForbidden, msg) }

// Unauthorized is a 401 error.
func Unauthorized(msg string) *Error { return E(http.StatusUnauthorized, CodeUnauthorized, msg) }

// Conflict is a 409 error carrying details (e.g. the current server version).
func Conflict(msg string, details any) *Error {
	return &Error{Status: http.StatusConflict, Code: CodeConflict, Message: msg, Details: details}
}

// Internal wraps an unexpected error as a 500 with a generic message.
func Internal(err error) *Error {
	return &Error{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "Internal server error", Err: err}
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// OK writes v with status 200.
func OK(w http.ResponseWriter, v any) error {
	WriteJSON(w, http.StatusOK, v)
	return nil
}

// OKRevalidated writes v with status 200 and an ETag, or 304 without a body
// when the client already holds exactly this response (If-None-Match).
//
// For responses clients ask for again and again and that often did not
// change (thread lists, counts): the unchanged case costs a few bytes on the
// wire and the client keeps the objects it has. Such responses are marked
// "private, no-cache": the client may keep them, but must ask every time.
func OKRevalidated(w http.ResponseWriter, r *http.Request, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return Internal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	// Weak: the same answer may travel compressed or not.
	etag := `"` + base64.RawURLEncoding.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	h.Set("ETag", "W/"+etag)
	h.Set("Cache-Control", "private, no-cache")
	for _, m := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		if m = strings.TrimPrefix(strings.TrimSpace(m), "W/"); m == etag || m == "*" {
			w.WriteHeader(http.StatusNotModified)
			return nil
		}
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
	return nil
}

// NoContent writes a 204.
func NoContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details any    `json:"details,omitempty"`
		// UserText says Message is a sentence written for the person, in
		// their language: the apps show it as it is, however long it is.
		// Without it (an older Hub, an internal error) they use their own words.
		UserText bool   `json:"userText,omitempty"`
		Detail   string `json:"detail,omitempty"`
	} `json:"error"`
}

// ErrIndexLocked answers API calls while mail.db waits for a user with an
// encryption password to unlock it (POSTERN_INDEX_LOCK, ZERO-ACCESS.md).
var ErrIndexLocked = E(http.StatusLocked, CodeLocked, "Your mail is locked. Unlock it with your encryption password.")

// WriteError writes err in the protocol error format. Non-*Error values
// become 500s and are logged.
func WriteError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	var e *Error
	switch {
	// First: handlers often wrap the cause in a provider error ("Couldn't download …"), but a
	// locked vault is the reason, and the apps ask for the password on this code.
	case errors.Is(err, vault.ErrLocked):
		e = E(http.StatusLocked, CodeLocked, "Your data is locked. Unlock it with your password.")
	case errors.Is(err, store.ErrMailLocked):
		e = ErrIndexLocked
	case errors.As(err, &e):
	default:
		e = Internal(err)
	}
	if e.Status >= 500 && log != nil {
		log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	}
	var body errorBody
	body.Error.Code = e.Code
	body.Error.Message = Localize(r, e.Message)
	body.Error.Details = e.Details
	body.Error.UserText = e.Code != CodeInternal
	body.Error.Detail = e.Detail
	WriteJSON(w, e.Status, body)
}

type languageKey struct{}

// WithLanguage returns ctx carrying the language of the signed-in user.
// resolve runs only when something has to be translated.
func WithLanguage(ctx context.Context, resolve func() i18n.Lang) context.Context {
	return context.WithValue(ctx, languageKey{}, resolve)
}

// LanguageFrom is the language of the request ctx belongs to, if known.
func LanguageFrom(ctx context.Context) (i18n.Lang, bool) {
	if fn, ok := ctx.Value(languageKey{}).(func() i18n.Lang); ok {
		return fn(), true
	}
	return i18n.EN, false
}

// Language is the language of text the Hub writes in the answer to r: the
// account's setting (WithLanguage), else the request's Accept-Language.
func Language(r *http.Request) i18n.Lang {
	if r == nil {
		return i18n.EN
	}
	if l, ok := LanguageFrom(r.Context()); ok {
		return l
	}
	return i18n.ParseAcceptLanguage(r.Header.Get("Accept-Language")).Lang
}

// Localize puts English text the Hub wrote (never a code or a value clients
// parse) into the language of r.
func Localize(r *http.Request, s string) string {
	if s == "" {
		return s
	}
	return i18n.Translate(Language(r), s)
}

// MaxJSONBody is the default request body limit for JSON endpoints.
const MaxJSONBody = 4 << 20

// DecodeJSON decodes the request body into v (unknown fields are ignored for
// forward compatibility). Errors are returned as 400 *Error values.
func DecodeJSON(r *http.Request, v any) error {
	body := http.MaxBytesReader(nil, r.Body, MaxJSONBody)
	dec := json.NewDecoder(body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return BadRequest("Request body is empty")
		}
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return E(http.StatusRequestEntityTooLarge, CodeTooLarge, "Request body too large")
		}
		return BadRequest("Invalid JSON: %v", err)
	}
	return nil
}

type principalKey struct{}

// WithPrincipal returns a context carrying p.
func WithPrincipal(ctx context.Context, p *core.Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the authenticated principal or nil.
func PrincipalFrom(ctx context.Context) *core.Principal {
	p, _ := ctx.Value(principalKey{}).(*core.Principal)
	return p
}

// MustPrincipal returns the principal; handlers registered with api.Authed
// or api.Admin can rely on it being non-nil.
func MustPrincipal(r *http.Request) *core.Principal {
	p := PrincipalFrom(r.Context())
	if p == nil {
		panic("httpx.MustPrincipal on unauthenticated request")
	}
	return p
}

// ClientIP returns the caller's IP. Forwarding headers count only when
// POSTERN_TRUST_PROXY is on and the direct peer is a trusted proxy
// (cfg.TrustedProxies). Then the configured client-IP header (e.g.
// CF-Connecting-IP) wins; otherwise X-Forwarded-For is read from the right,
// skipping trusted proxies, so entries a client adds on the left can't
// spoof its address (hub-security audit HS-03). X-Real-IP is the fallback.
func ClientIP(r *http.Request, cfg *config.Config) string {
	peer := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		peer = host
	}
	if cfg == nil || !cfg.TrustProxy {
		return peer
	}
	if pa, err := netip.ParseAddr(peer); err != nil {
		// A Unix socket (POSTERN_LISTEN=unix:…) has no peer address; only
		// local processes — the reverse proxy — can connect to it.
		if peer != "" && peer != "@" {
			return peer
		}
	} else if !cfg.TrustedProxy(pa) {
		return peer
	}
	if cfg.ClientIPHeader != "" {
		if ip, ok := parseIP(r.Header.Get(cfg.ClientIPHeader)); ok {
			return ip
		}
	}
	if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
		hops := strings.Split(strings.Join(xff, ","), ",")
		client := ""
		for i := len(hops) - 1; i >= 0; i-- {
			ip, ok := parseIP(hops[i])
			if !ok {
				break // garbage left of here came from the client
			}
			client = ip
			a, _ := netip.ParseAddr(ip)
			if !cfg.TrustedProxy(a) {
				break
			}
		}
		if client != "" {
			return client
		}
	}
	if ip, ok := parseIP(r.Header.Get("X-Real-Ip")); ok {
		return ip
	}
	return peer
}

// parseIP returns the canonical form of an IP address header value.
func parseIP(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		// "1.2.3.4:5678" / "[::1]:80" from some proxies.
		ap, err2 := netip.ParseAddrPort(s)
		if err2 != nil {
			return "", false
		}
		a = ap.Addr()
	}
	return a.Unmap().String(), true
}

// Scheme returns "https" or "http" for the original request.
func Scheme(r *http.Request, trustProxy bool) string {
	if r.TLS != nil {
		return "https"
	}
	if trustProxy {
		if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
			return strings.ToLower(strings.TrimSpace(strings.Split(p, ",")[0]))
		}
	}
	return "http"
}

// BaseURL returns the public base URL of the Hub (no trailing slash):
// POSTERN_PUBLIC_URL if set, otherwise derived from the request.
func BaseURL(r *http.Request, cfg *config.Config) string {
	if cfg.PublicURL != "" {
		if a := AliasHost(r, cfg); a != "" {
			return Scheme(r, cfg.TrustProxy) + "://" + a
		}
		return cfg.PublicURL
	}
	host := r.Host
	if cfg.TrustProxy {
		if xh := r.Header.Get("X-Forwarded-Host"); xh != "" {
			host = strings.TrimSpace(strings.Split(xh, ",")[0])
		}
	}
	return Scheme(r, cfg.TrustProxy) + "://" + host
}

// AliasHost is the host of POSTERN_PUBLIC_ALIASES the trusted proxy forwarded this request
// for, or "" (the request came to PublicURL).
func AliasHost(r *http.Request, cfg *config.Config) string {
	if !cfg.TrustProxy || len(cfg.PublicAliases) == 0 {
		return ""
	}
	xh := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]))
	for _, a := range cfg.PublicAliases {
		if xh != "" && xh == a {
			return a
		}
	}
	return ""
}
