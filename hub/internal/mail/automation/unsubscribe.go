package automation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	netmail "net/mail"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/compose"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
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
//
//   - oneclick: the Hub posted the RFC 8058 request.
//   - url: nothing was sent; the client opens URL (the sender's https page).
//   - mailto_sent: the Hub sent the unsubscribe email to To from the mailbox
//     the list mail arrived at.
//
// Order: one-click POST, then the https page, then the email.
type UnsubscribeResult struct {
	Method string `json:"method"` // oneclick | url | mailto_sent
	URL    string `json:"url,omitempty"`
	To     string `json:"to,omitempty"`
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
	var src *mailapi.Message
	for i := len(td.Messages) - 1; i >= 0; i-- {
		if l := td.Messages[i].ListUnsubscribe; l != nil && (l.URL != "" || l.Mailto != "") {
			lu, src = l, &td.Messages[i]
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
	// A web page the user finishes comes before sending an email: the page
	// is what the sender asks for first (RFC 2369 lists it in order too),
	// and opening it sends nothing on the user's behalf.
	if webURL != "" {
		return UnsubscribeResult{Method: "url", URL: webURL}, nil
	}
	var mailErr error
	if req, ok := ParseUnsubscribeMailto(lu.Mailto); ok {
		if mailErr = s.sendUnsubscribeMail(ctx, userID, src, req); mailErr == nil {
			return UnsubscribeResult{Method: "mailto_sent", To: strings.Join(req.To, ", ")}, nil
		}
		s.log.Info("unsubscribe email failed", "thread", threadID, "err", mailErr)
	}
	if mailErr != nil {
		var he *httpx.Error
		if errors.As(mailErr, &he) {
			return nil, mailErr
		}
		return nil, httpx.E(http.StatusBadGateway, httpx.CodeProviderError, "The unsubscribe email could not be sent: "+truncate(mailErr.Error(), 300))
	}
	if oneClickErr != nil {
		return nil, httpx.E(http.StatusBadGateway, httpx.CodeProviderError, "The sender's unsubscribe service did not accept the request")
	}
	return nil, httpx.BadRequest("This conversation has no usable unsubscribe link")
}

// UnsubscribeMail is what a List-Unsubscribe mailto: URL asks for.
type UnsubscribeMail struct {
	To      []string
	Subject string
	Body    string
}

// ParseUnsubscribeMailto reads a mailto: URL (RFC 6068) from a
// List-Unsubscribe header: the addresses (path and "to"), subject and body.
// The subject defaults to "unsubscribe"; at most three plain addresses are
// accepted, so a header can't turn the Hub into a mass mailer.
func ParseUnsubscribeMailto(raw string) (UnsubscribeMail, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return UnsubscribeMail{}, false
	}
	if !strings.HasPrefix(strings.ToLower(raw), "mailto:") {
		raw = "mailto:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "mailto") {
		return UnsubscribeMail{}, false
	}
	q := u.Query()
	var addrs []string
	path := u.Opaque
	if p, err := url.PathUnescape(path); err == nil {
		path = p
	}
	addrs = append(addrs, strings.Split(path, ",")...)
	for _, v := range q["to"] {
		addrs = append(addrs, strings.Split(v, ",")...)
	}
	out := UnsubscribeMail{}
	seen := map[string]bool{}
	for _, a := range addrs {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		pa, err := netmail.ParseAddress(a)
		if err != nil || pa.Address != a || strings.ContainsAny(a, "\r\n") {
			return UnsubscribeMail{}, false
		}
		if k := strings.ToLower(a); !seen[k] {
			seen[k] = true
			out.To = append(out.To, a)
		}
	}
	if len(out.To) == 0 || len(out.To) > 3 {
		return UnsubscribeMail{}, false
	}
	out.Subject = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(q.Get("subject")))
	if out.Subject == "" {
		out.Subject = "unsubscribe"
	}
	if len(out.Subject) > 200 {
		out.Subject = out.Subject[:200]
	}
	out.Body = q.Get("body")
	if strings.TrimSpace(out.Body) == "" {
		out.Body = "unsubscribe"
	}
	if len(out.Body) > 2000 {
		out.Body = out.Body[:2000]
	}
	if !strings.HasSuffix(out.Body, "\n") {
		out.Body += "\n"
	}
	return out, true
}

// sendUnsubscribeMail sends the unsubscribe request by email, from the
// identity the list mail was addressed to (the mailbox it arrived at),
// through that mailbox's provider like any other mail.
func (s *Service) sendUnsubscribeMail(ctx context.Context, userID string, src *mailapi.Message, req UnsubscribeMail) error {
	ident, err := compose.PickIdentity(ctx, s.d.Store, s.core, userID, compose.SmartFromInput{Original: src, MailboxID: src.MailboxID})
	if err != nil {
		return httpx.Internal(err)
	}
	if ident == nil {
		return httpx.BadRequest("Add a mailbox before unsubscribing")
	}
	// PickIdentity prefers the address the list wrote to; it must belong to
	// the mailbox the mail arrived at, which is the one that sends.
	if ident.MailboxID != src.MailboxID {
		idents, err := s.core.Identities(ctx, userID)
		if err != nil {
			return httpx.Internal(err)
		}
		ident = nil
		for i := range idents {
			if idents[i].MailboxID == src.MailboxID && (ident == nil || idents[i].IsDefault) {
				ident = &idents[i]
			}
		}
		if ident == nil {
			email, err := s.core.MailboxEmail(ctx, userID, src.MailboxID)
			if err != nil || email == "" {
				return httpx.BadRequest("The mailbox this mail arrived at can't send")
			}
			ident = &mailapi.Identity{MailboxID: src.MailboxID, Email: email}
		}
	}
	idents, _ := s.core.Identities(ctx, userID)
	var to []mailapi.Address
	for _, a := range req.To {
		if compose.IsOwnAddress(a, idents, ident.Email) {
			return httpx.BadRequest("The unsubscribe address is one of your own")
		}
		to = append(to, mailapi.Address{Email: a})
	}
	from := mailapi.Address{Name: ident.Name, Email: ident.Email}
	raw, err := mimebuild.Build(&mimebuild.Message{
		From:      from,
		To:        to,
		Subject:   req.Subject,
		Date:      s.now(),
		MessageID: s.newMessageID(domainOf(ident.Email)),
		UserAgent: s.userAgent,
		// RFC 3834: an automatic response, so nobody answers it automatically.
		Headers: [][2]string{{"Auto-Submitted", "auto-generated"}},
		Text:    req.Body,
	})
	if err != nil {
		return httpx.Internal(err)
	}
	out := provider.OutgoingMessage{From: from, Recipients: req.To, Raw: raw}
	sctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	err = s.core.WithAdapter(sctx, userID, src.MailboxID, func(a provider.Adapter, _ provider.Caps) error {
		_, err := a.Send(sctx, out)
		return err
	})
	if err != nil {
		if provider.IsAuthError(err) {
			return httpx.E(422, httpx.CodeAuthFailed, "The mail provider rejected the mailbox credentials")
		}
		return err
	}
	return nil
}

// safeWebURL accepts https URLs without credentials (http too on dev Hubs).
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
		// Plain http only on dev Hubs (local test servers).
		if !s.devMode() {
			return ""
		}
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
