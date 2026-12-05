package automation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
)

// ErrBlockedAddress is returned when a request would reach a private,
// loopback, link-local or otherwise non-public address.
var ErrBlockedAddress = errors.New("refusing to connect to a non-public address")

var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"::/128", "::1/128", "100::/64", "2001:db8::/32", "fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// IsPublicAddr reports whether ip is a globally routable unicast address.
func IsPublicAddr(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()
	if nat64.Contains(ip) {
		b := ip.As16()
		return IsPublicAddr(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast())
}

// NewGuardedClient returns an HTTP client for fetching URLs taken from
// untrusted mail. Unless allowPrivate (POSTERN_DEV), every connection — including
// redirects and after DNS resolution, so DNS rebinding is covered — must go
// to a public address. No proxy, no cookies, at most 3 redirects.
func NewGuardedClient(allowPrivate bool, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			if allowPrivate {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || !IsPublicAddr(ip) {
				return fmt.Errorf("%w (%s)", ErrBlockedAddress, host)
			}
			return nil
		},
	}
	tr := &http.Transport{
		Proxy:                  nil,
		DialContext:            dialer.DialContext,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  timeout,
		MaxIdleConns:           10,
		IdleConnTimeout:        30 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" && !(allowPrivate && req.URL.Scheme == "http") {
				return errors.New("redirect to a non-HTTPS URL")
			}
			if err := checkHostLiteral(req.URL, allowPrivate); err != nil {
				return err
			}
			return nil
		},
	}
}

// checkHostLiteral refuses URLs whose host is a non-public IP literal or an
// obviously local name (the dialer re-checks resolved addresses).
func checkHostLiteral(u *url.URL, allowPrivate bool) error {
	if allowPrivate {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return ErrBlockedAddress
	}
	if ip, err := netip.ParseAddr(host); err == nil && !IsPublicAddr(ip) {
		return ErrBlockedAddress
	}
	return nil
}

// UnsubscribeResult is the command data for "thread.unsubscribe".
type UnsubscribeResult struct {
	Method string `json:"method"` // oneclick | mailto | url
	URL    string `json:"url,omitempty"`
}

func (s *Service) devMode() bool { return s.d.Config != nil && s.d.Config.Dev }

func (s *Service) unsubscribe(ctx context.Context, userID, threadID string) (any, error) {
	if threadID == "" {
		return nil, httpx.BadRequest("threadId is required")
	}
	td, err := s.core.ThreadDetail(ctx, userID, threadID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, httpx.NotFound("Thread")
		}
		return nil, httpx.Internal(err)
	}
	var lu *mailapi.ListUnsubscribe
	for i := len(td.Messages) - 1; i >= 0; i-- {
		if l := td.Messages[i].ListUnsubscribe; l != nil && (l.URL != "" || l.Mailto != "") {
			lu = l
			break
		}
	}
	if lu == nil {
		return nil, httpx.BadRequest("This conversation has no unsubscribe information")
	}
	webURL := s.safeWebURL(lu.URL)
	var oneClickErr error
	if lu.OneClick && webURL != "" {
		if oneClickErr = s.oneClick(ctx, webURL); oneClickErr == nil {
			return UnsubscribeResult{Method: "oneclick"}, nil
		}
		s.log.Info("one-click unsubscribe failed", "thread", threadID, "err", oneClickErr)
	}
	if m := strings.TrimSpace(lu.Mailto); m != "" {
		if !strings.HasPrefix(strings.ToLower(m), "mailto:") {
			m = "mailto:" + m
		}
		if u, err := url.Parse(m); err == nil && u.Scheme == "mailto" && u.Opaque != "" {
			return UnsubscribeResult{Method: "mailto", URL: m}, nil
		}
	}
	if webURL != "" {
		return UnsubscribeResult{Method: "url", URL: webURL}, nil
	}
	if oneClickErr != nil {
		return nil, httpx.E(http.StatusBadGateway, httpx.CodeProviderError, "The sender's unsubscribe service did not accept the request")
	}
	return nil, httpx.BadRequest("This conversation has no usable unsubscribe link")
}

// safeWebURL accepts http(s) URLs without credentials (https only outside dev).
func (s *Service) safeWebURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return ""
	}
	switch u.Scheme {
	case "https":
	case "http":
	default:
		return ""
	}
	return u.String()
}

// oneClick performs the RFC 8058 POST.
func (s *Service) oneClick(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "https" && !(s.devMode() && u.Scheme == "http") {
		return errors.New("one-click unsubscribe requires an HTTPS URL")
	}
	if err := checkHostLiteral(u, s.devMode()); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader("List-Unsubscribe=One-Click"))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", s.userAgent)
	res, err := s.unsubscribeClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("unsubscribe endpoint answered %d", res.StatusCode)
	}
	return nil
}
