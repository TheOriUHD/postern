package platform

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

var errBlockedAddress = errors.New("refusing to connect to a private, loopback or link-local address")

var cgnat = netip.MustParsePrefix("100.64.0.0/10") // carrier-grade NAT / Tailscale

// blockedIP reports addresses outbound push requests must never reach (SSRF).
// Loopback, link-local (cloud metadata) and multicast are always refused;
// private ranges only when allowPrivate is false.
func blockedIP(ip netip.Addr, allowPrivate bool) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	return !allowPrivate && (ip.IsPrivate() || cgnat.Contains(ip))
}

func guardedDialer(dev, allowPrivate bool) *net.Dialer {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !dev {
		d.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || blockedIP(ip, allowPrivate) {
				return errBlockedAddress
			}
			return nil
		}
	}
	return d
}

// pushHTTPClient is used for Web Push endpoints (public push services): it
// refuses internal addresses unless POSTERN_DEV is set, ignores proxy env vars and
// never follows redirects.
func (p *Platform) pushHTTPClient() *http.Client { return p.httpPush }

// lanPushHTTPClient is used for UnifiedPush endpoints, which are often
// self-hosted (ntfy) on the LAN or tailnet: private ranges are allowed, but
// loopback and link-local (cloud metadata) addresses are not.
func (p *Platform) lanPushHTTPClient() *http.Client { return p.httpLANPush }

func newGuardedClient(dev, allowPrivate bool) *http.Client {
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           guardedDialer(dev, allowPrivate).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		MaxIdleConns:          20,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// adminHTTPClient is used for operator-configured URLs (relay, OIDC, doctor).
var adminHTTPClient = &http.Client{Timeout: 15 * time.Second}
