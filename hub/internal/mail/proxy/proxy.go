// Package proxy implements the Hub's remote image proxy
// (GET /api/v1/proxy/image?url=…&sig=…).
//
// Sanitized message HTML references remote images only through signed proxy
// URLs, so the client never contacts third-party hosts (hiding its IP and
// cookies) and the Hub only fetches URLs it generated itself. The fetcher
// refuses private/loopback/link-local targets (SSRF guard, checked at dial
// time so DNS rebinding cannot bypass it), limits size and time, serves only
// sniffed image types and keeps a small in-memory LRU cache.
package proxy

import (
	"container/list"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Upstream fetches a remote image somewhere else (a device engine: through
// its Hub). used=false lets the handler fetch it itself; used with a nil body
// means it could not be had there (no direct fetch then: the point is to
// keep the device's address from the sender).
type Upstream func(ctx context.Context, remote string) (body []byte, contentType string, used bool)

// SetUpstream installs (or with nil removes) an Upstream.
func (h *Handler) SetUpstream(u Upstream) {
	if u == nil {
		h.upstream.Store(nil)
		return
	}
	h.upstream.Store(&u)
}

// Path is where the handler is mounted.
const Path = "/api/v1/proxy/image"

// Signer signs proxy URLs with HMAC-SHA256.
type Signer struct{ key []byte }

// NewSigner returns a Signer using key (copied).
func NewSigner(key []byte) *Signer {
	return &Signer{key: append([]byte(nil), key...)}
}

func (s *Signer) mac(remote string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte("image-proxy\x00"))
	m.Write([]byte(remote))
	return m.Sum(nil)
}

// URL returns the relative proxy URL for remote.
func (s *Signer) URL(remote string) string {
	return Path + "?url=" + url.QueryEscape(remote) + "&sig=" + base64.RawURLEncoding.EncodeToString(s.mac(remote))
}

// Valid reports whether sig is the signature of remote (constant time).
func (s *Signer) Valid(remote, sig string) bool {
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return false
	}
	return hmac.Equal(got, s.mac(remote))
}

func (s *Signer) userMAC(remote, userID string, exp int64) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte("image-proxy-user\x00"))
	m.Write([]byte(remote))
	m.Write([]byte{0})
	m.Write([]byte(userID))
	m.Write([]byte{0})
	m.Write([]byte(strconv.FormatInt(exp, 10)))
	return m.Sum(nil)
}

// UserURL returns a proxy URL bound to userID that expires at exp. It works
// without a session (native WebViews can't attach auth headers to <img>).
func (s *Signer) UserURL(remote, userID string, exp time.Time) string {
	e := exp.Unix()
	return Path + "?url=" + url.QueryEscape(remote) + "&u=" + url.QueryEscape(userID) + "&exp=" + strconv.FormatInt(e, 10) +
		"&sig=" + base64.RawURLEncoding.EncodeToString(s.userMAC(remote, userID, e))
}

// CheckUser verifies a UserURL query at time now and returns the user.
func (s *Signer) CheckUser(q url.Values, now time.Time) (string, bool) {
	userID, remote := q.Get("u"), q.Get("url")
	exp, err := strconv.ParseInt(q.Get("exp"), 10, 64)
	if err != nil || userID == "" || now.Unix() > exp {
		return "", false
	}
	got, err := base64.RawURLEncoding.DecodeString(q.Get("sig"))
	if err != nil || !hmac.Equal(got, s.userMAC(remote, userID, exp)) {
		return "", false
	}
	return userID, true
}

// Options configures the Handler.
type Options struct {
	AllowPrivate bool              // POSTERN_DEV: allow private/loopback targets
	Timeout      time.Duration     // default 15 s
	MaxBytes     int64             // default 10 MB
	CacheEntries int               // default 256
	CacheBytes   int64             // default 32 MB total
	Transport    http.RoundTripper // optional override (tests); default = SSRF-guarded transport
	Now          func() time.Time  // expiry checks of user-bound URLs (default time.Now)
}

// Handler serves proxied images.
type Handler struct {
	upstream atomic.Pointer[Upstream]
	signer   *Signer
	opt      Options
	client   *http.Client
	cache    *lru
	// allowAddr decides whether a resolved address may be dialed.
	allowAddr func(ip netip.Addr, port int) bool
}

// errBlocked marks a refused (private/loopback/...) destination.
var errBlocked = errors.New("proxy: destination address not allowed")

// New creates a Handler.
func New(s *Signer, opt Options) *Handler {
	if opt.Timeout <= 0 {
		opt.Timeout = 15 * time.Second
	}
	if opt.MaxBytes <= 0 {
		opt.MaxBytes = 10 << 20
	}
	if opt.CacheEntries <= 0 {
		opt.CacheEntries = 256
	}
	if opt.CacheBytes <= 0 {
		opt.CacheBytes = 32 << 20
	}
	h := &Handler{signer: s, opt: opt, cache: newLRU(opt.CacheEntries, opt.CacheBytes)}
	h.allowAddr = func(ip netip.Addr, port int) bool { return opt.AllowPrivate || PublicAddr(ip) }
	rt := opt.Transport
	if rt == nil {
		rt = h.guardedTransport()
	}
	h.client = &http.Client{
		Transport: rt,
		Timeout:   opt.Timeout,
		Jar:       nil, // never store or send cookies
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return errors.New("proxy: too many redirects")
			}
			if err := h.checkURL(req.URL); err != nil {
				return err
			}
			req.Header.Del("Referer")
			req.Header.Del("Cookie")
			req.Header.Del("Authorization")
			return nil
		},
	}
	return h
}

func (h *Handler) guardedTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy: nil, // never route through an environment proxy (it would bypass the guard)
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, portStr, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			port, _ := strconv.Atoi(portStr)
			var addrs []netip.Addr
			if ip, err := netip.ParseAddr(host); err == nil {
				addrs = []netip.Addr{ip}
			} else {
				ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
				if err != nil {
					return nil, err
				}
				addrs = ips
			}
			var lastErr error = errBlocked
			for _, ip := range addrs {
				ip = ip.Unmap()
				if !h.allowAddr(ip, port) {
					continue
				}
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), portStr))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
}

// PublicAddr reports whether ip is a globally routable unicast address
// (not loopback, private, link-local, CGNAT, unspecified, multicast, ...).
func PublicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4", "255.255.255.255/32",
		"::/128", "::1/128", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32",
		"2002::/16", "fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// checkURL validates scheme/host and refuses literal blocked IPs early.
func (h *Handler) checkURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("proxy: scheme %q not allowed", u.Scheme)
	}
	if u.Host == "" || u.User != nil {
		return errors.New("proxy: invalid host")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !h.allowAddr(ip.Unmap(), port) {
			return errBlocked
		}
	} else if !h.opt.AllowPrivate && (host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal")) {
		return errBlocked
	}
	return nil
}

type entry struct {
	key         string
	contentType string
	body        []byte
}

// ServeHTTP implements GET/HEAD /api/v1/proxy/image?url=…&sig=….
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed")
		return
	}
	raw := r.URL.Query().Get("url")
	sig := r.URL.Query().Get("sig")
	if raw == "" || sig == "" || len(raw) > 8192 {
		writeErr(w, http.StatusBadRequest, "invalid_request", "Missing url or sig")
		return
	}
	if r.URL.Query().Has("u") {
		now := time.Now
		if h.opt.Now != nil {
			now = h.opt.Now
		}
		if _, ok := h.signer.CheckUser(r.URL.Query(), now()); !ok {
			writeErr(w, http.StatusForbidden, "forbidden", "Invalid or expired signature")
			return
		}
	} else if !h.signer.Valid(raw, sig) {
		writeErr(w, http.StatusForbidden, "forbidden", "Invalid signature")
		return
	}
	h.serveRemote(w, r, raw, true)
}

// ServeRemote serves GET /api/v1/proxy/remote?url=…: a remote image for a
// signed-in device engine that keeps its own (signed) URLs and wants the
// image fetched from the Hub's address. The caller checks the session.
func (h *Handler) ServeRemote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "invalid_request", "Method not allowed")
		return
	}
	raw := r.URL.Query().Get("url")
	if raw == "" || len(raw) > 8192 {
		writeErr(w, http.StatusBadRequest, "invalid_request", "Missing url")
		return
	}
	h.serveRemote(w, r, raw, false)
}

func (h *Handler) serveRemote(w http.ResponseWriter, r *http.Request, raw string, upstream bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "Only http(s) URLs can be proxied")
		return
	}
	if err := h.checkURL(u); err != nil {
		writeErr(w, http.StatusForbidden, "forbidden", "Destination not allowed")
		return
	}
	if e, ok := h.cache.get(raw); ok {
		h.serve(w, r, e)
		return
	}
	if up := h.upstream.Load(); up != nil && upstream {
		if body, ct, used := (*up)(r.Context(), u.String()); used {
			if body == nil || !strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "image/svg") {
				writeErr(w, http.StatusBadGateway, "provider_error", "Could not fetch the image")
				return
			}
			e := &entry{key: raw, contentType: ct, body: body}
			h.cache.put(e)
			h.serve(w, r, e)
			return
		}
	}
	e, status, code, msg := h.fetch(r.Context(), u)
	if e == nil {
		writeErr(w, status, code, msg)
		return
	}
	e.key = raw
	h.cache.put(e)
	h.serve(w, r, e)
}

// FetchBytes fetches an https URL through the proxy's guarded client (no
// private addresses, no cookies) for other Hub lookups (BIMI logos and
// certificates), at most max bytes.
func (h *Handler) FetchBytes(ctx context.Context, raw string, max int64) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return nil, errors.New("proxy: https URL required")
	}
	if err := h.checkURL(u); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, h.opt.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Postern-ImageProxy/1.0")
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("proxy: upstream returned %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("proxy: too large")
	}
	return b, nil
}

func (h *Handler) fetch(ctx context.Context, u *url.URL) (*entry, int, string, string) {
	ctx, cancel := context.WithTimeout(ctx, h.opt.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, http.StatusBadRequest, "invalid_request", "Invalid URL"
	}
	req.Header.Set("User-Agent", "Postern-ImageProxy/1.0")
	req.Header.Set("Accept", "image/*")
	resp, err := h.client.Do(req)
	if err != nil {
		if errors.Is(err, errBlocked) {
			return nil, http.StatusForbidden, "forbidden", "Destination not allowed"
		}
		return nil, http.StatusBadGateway, "provider_error", "Could not fetch the image"
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, http.StatusBadGateway, "provider_error", fmt.Sprintf("Upstream returned %d", resp.StatusCode)
	}
	if resp.ContentLength > h.opt.MaxBytes {
		return nil, http.StatusRequestEntityTooLarge, "too_large", "Image too large"
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, h.opt.MaxBytes+1))
	if err != nil {
		return nil, http.StatusBadGateway, "provider_error", "Could not read the image"
	}
	if int64(len(body)) > h.opt.MaxBytes {
		return nil, http.StatusRequestEntityTooLarge, "too_large", "Image too large"
	}
	ct := http.DetectContentType(body)
	if !strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "image/svg") {
		return nil, http.StatusBadGateway, "provider_error", "Not an image"
	}
	return &entry{contentType: ct, body: body}, 0, "", ""
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, e *entry) {
	hd := w.Header()
	hd.Set("Content-Type", e.contentType)
	hd.Set("Content-Length", strconv.Itoa(len(e.body)))
	hd.Set("Cache-Control", "private, max-age=86400")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	hd.Set("Referrer-Policy", "no-referrer")
	// Mail is shown in documents without an origin of their own: the phone's web view
	// (about:blank) and the web app's sandboxed frame. "same-origin" made the browser
	// refuse every proxied picture there (WebKit draws a broken-image box). The URL is
	// signed and the body is a sniffed image; nothing in it is worth keeping from them.
	hd.Set("Cross-Origin-Resource-Policy", "cross-origin")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(e.body)
	}
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	body.Error.Code, body.Error.Message = code, msg
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// ── LRU cache ─────────────────────────────────────────────────────────────

type lru struct {
	mu         sync.Mutex
	maxEntries int
	maxBytes   int64
	bytes      int64
	ll         *list.List
	items      map[string]*list.Element
}

func newLRU(maxEntries int, maxBytes int64) *lru {
	return &lru{maxEntries: maxEntries, maxBytes: maxBytes, ll: list.New(), items: map[string]*list.Element{}}
}

func (c *lru) get(key string) (*entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.ll.MoveToFront(el)
	return el.Value.(*entry), true
}

func (c *lru) put(e *entry) {
	size := int64(len(e.body))
	if size > c.maxBytes/4 {
		return // don't let one image evict everything
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[e.key]; ok {
		c.bytes -= int64(len(el.Value.(*entry).body))
		el.Value = e
		c.bytes += size
		c.ll.MoveToFront(el)
	} else {
		c.items[e.key] = c.ll.PushFront(e)
		c.bytes += size
	}
	for c.ll.Len() > c.maxEntries || c.bytes > c.maxBytes {
		el := c.ll.Back()
		if el == nil {
			break
		}
		old := el.Value.(*entry)
		c.ll.Remove(el)
		delete(c.items, old.key)
		c.bytes -= int64(len(old.body))
	}
}
