package discover

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// errBlocked is returned when a request would reach a non-public address.
var errBlocked = errors.New("discover: refusing to connect to a non-public address")

const maxRedirects = 3

// newHTTPClient wraps base (or a guarded default transport) so every request,
// including redirects, passes the SSRF checks.
func (d *Discoverer) newHTTPClient(base *http.Client) *http.Client {
	var rt http.RoundTripper
	if base != nil {
		rt = base.Transport
		if rt == nil {
			rt = http.DefaultTransport
		}
	} else {
		rt = d.guardedTransport()
	}
	return &http.Client{
		Transport: &guardRoundTripper{d: d, base: rt},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("discover: too many redirects")
			}
			if req.URL.Scheme != "https" {
				return errors.New("discover: redirect to a non-https URL refused")
			}
			return nil
		},
	}
}

// guardedTransport dials through a net.Dialer whose Control hook checks the
// address actually being connected to (after DNS resolution), which defeats
// DNS rebinding. Proxies are not used so the check sees the real peer.
func (d *Discoverer) guardedTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second, Control: d.dialControl}
	return &http.Transport{
		Proxy:                  nil,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           8,
		IdleConnTimeout:        30 * time.Second,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  5 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
}

// dialControl runs for every connection attempt with the resolved IP.
func (d *Discoverer) dialControl(network, address string, _ syscall.RawConn) error {
	if d.opts.AllowPrivate {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errBlocked
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !isPublicAddr(ip) {
		return errBlocked
	}
	return nil
}

// guardRoundTripper enforces https and pre-checks the destination host's
// addresses before handing the request to the underlying transport.
type guardRoundTripper struct {
	d    *Discoverer
	base http.RoundTripper
}

func (g *guardRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		return nil, errors.New("discover: only https URLs are fetched")
	}
	if err := g.d.checkHost(req.Context(), req.URL.Hostname()); err != nil {
		return nil, err
	}
	return g.base.RoundTrip(req)
}

// checkHost resolves host and refuses it if any address is not public.
func (d *Discoverer) checkHost(ctx context.Context, host string) error {
	if d.opts.AllowPrivate {
		return nil
	}
	if host == "" {
		return errBlocked
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !isPublicAddr(ip) {
			return errBlocked
		}
		return nil
	}
	addrs, err := d.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("discover: resolve %s: %w", host, err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("discover: %s has no addresses", host)
	}
	for _, a := range addrs {
		ip, ok := netip.AddrFromSlice(a.IP)
		if !ok || !isPublicAddr(ip) {
			return errBlocked
		}
	}
	return nil
}

var nonPublicPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8",         // "this network"
		"100.64.0.0/10",     // carrier-grade NAT
		"192.0.0.0/24",      // IETF protocol assignments
		"192.0.2.0/24",      // TEST-NET-1
		"198.18.0.0/15",     // benchmarking
		"198.51.100.0/24",   // TEST-NET-2
		"203.0.113.0/24",    // TEST-NET-3
		"240.0.0.0/4",       // reserved, incl. broadcast
		"100::/64",          // discard-only
		"2001:db8::/32",     // documentation
		"2001::/32",         // Teredo (embeds arbitrary IPv4)
		"fec0::/10",         // deprecated site-local
		"3fff::/20",         // documentation (RFC 9637)
		"5f00::/16",         // SRv6 SIDs
		"64:ff9b:1::/48",    // local-use NAT64
		"::ffff:0:0:0/96",   // IPv4-translated
		"2620:4f:8000::/48", // AS112 anycast sinks
		"192.88.99.0/24",    // deprecated 6to4 relay anycast
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// isPublicAddr reports whether ip is a globally routable unicast address.
func isPublicAddr(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range nonPublicPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	if ip.Is6() {
		b := ip.As16()
		// NAT64 (64:ff9b::/96) and 6to4 (2002::/16) embed an IPv4 address.
		if netip.MustParsePrefix("64:ff9b::/96").Contains(ip) {
			return isPublicAddr(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
		}
		if b[0] == 0x20 && b[1] == 0x02 {
			return isPublicAddr(netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}))
		}
	}
	return true
}

// get fetches rawURL and returns the body (at most maxBodyBytes).
func (d *Discoverer) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/xml, text/xml;q=0.9, */*;q=0.1")
	req.Header.Set("User-Agent", "Postern-Hub/autodiscovery")
	resp, err := d.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return nil, fmt.Errorf("discover: http %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBodyBytes {
		return nil, errors.New("discover: response too large")
	}
	return body, nil
}
