package automation

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// The outbound guard for webhooks and alert channels (SSRF): every
// connection, including each redirect hop and after DNS resolution (so DNS
// rebinding is covered), must go to a public address. With the admin
// setting POSTERN_RULES_ALLOW_LAN private networks (10/8, 172.16/12,
// 192.168/16, 100.64/10, fc00::/7) are allowed too; loopback, link-local
// (cloud metadata), unspecified and multicast addresses never are. No proxy,
// no cookies, at most 3 redirects, each to http(s).

// hookPolicy says which addresses webhooks and channels may reach.
type hookPolicy struct {
	allowLAN bool // admin setting POSTERN_RULES_ALLOW_LAN
	allowAll bool // development mode and tests: anything, loopback included
}

var lanPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "fc00::/7"} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// isLANAddr reports private-network addresses (not loopback or link-local).
func isLANAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range lanPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// allowed decides whether a resolved address may be dialed.
func (p hookPolicy) allowed(ip netip.Addr) bool {
	if p.allowAll {
		return true
	}
	if IsPublicAddr(ip) {
		return true
	}
	return p.allowLAN && isLANAddr(ip)
}

func (s *Service) hookPolicy() hookPolicy {
	s.hookMu.Lock()
	defer s.hookMu.Unlock()
	return s.hookPol
}

func (s *Service) hookClientFor() *http.Client {
	s.hookMu.Lock()
	defer s.hookMu.Unlock()
	return s.hookClient
}

// SetHookPolicy replaces the outbound guard (tests: allowAll for httptest
// servers on loopback; allowLAN as the admin setting would).
func (s *Service) SetHookPolicy(allowLAN, allowAll bool) {
	p := hookPolicy{allowLAN: allowLAN, allowAll: allowAll}
	s.hookMu.Lock()
	s.hookPol, s.hookClient = p, newHookClient(p.allowed, jobTimeout)
	s.hookMu.Unlock()
}

// newHookClient returns the guarded client; allow checks every address it
// connects to.
func newHookClient(allow func(netip.Addr) bool, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || !allow(ip) {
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
			if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
				return errors.New("redirect to a non-HTTP URL")
			}
			return nil // the dialer checks the address it connects to
		},
	}
}

// checkHookURL validates a webhook or channel URL before it is used: http(s),
// a host, no credentials, and no host that is obviously internal (an IP
// literal or a local name the policy refuses). The dialer checks the
// resolved address again.
func checkHookURL(raw string, p hookPolicy) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("enter an http(s) address")
	}
	if u.User != nil {
		return errors.New("the address must not contain a user name or password")
	}
	if p.allowAll {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return ErrBlockedAddress
	}
	if !p.allowLAN && (strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".lan") ||
		strings.HasSuffix(host, ".home.arpa") || !strings.Contains(host, ".") && net.ParseIP(host) == nil) {
		return ErrBlockedAddress
	}
	if ip, err := netip.ParseAddr(host); err == nil && !p.allowed(ip) {
		return ErrBlockedAddress
	}
	return nil
}
