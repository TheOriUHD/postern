package pcontacts

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// knownHost is a provider whose CardDAV server is fixed.
type knownHost struct {
	url     string
	suffix  string // hosts below this name are trusted (redirect targets)
	domains []string
	imap    []string // IMAP host equal to, or ending in "."+, one of these
}

var knownHosts = []knownHost{
	{"https://contacts.icloud.com/", "icloud.com", []string{"icloud.com", "me.com", "mac.com"}, []string{"mail.me.com"}},
	{"https://carddav.fastmail.com/", "fastmail.com", []string{"fastmail.com", "fastmail.fm", "fastmail.net", "fastmail.org", "fastmail.us", "fastmail.cn", "fastmail.de", "messagingengine.com"}, []string{"fastmail.com"}},
	{"https://carddav.address.yahoo.com/", "yahoo.com", []string{"yahoo.com", "ymail.com", "rocketmail.com"}, []string{"mail.yahoo.com"}},
}

// twoLevelSLDs are generic second levels under two-letter ccTLDs (co.uk,
// com.au, …) where the registrable part has three labels.
var twoLevelSLDs = map[string]bool{"co": true, "com": true, "net": true, "org": true, "ac": true, "gov": true, "edu": true, "ne": true, "or": true, "go": true, "gv": true, "ltd": true, "plc": true}

// registrable approximates the registrable domain of host: the last two
// labels, or three under "co.uk"-style suffixes. IP addresses are returned as is.
func registrable(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if net.ParseIP(host) != nil {
		return host
	}
	l := strings.Split(host, ".")
	n := 2
	if len(l) >= 3 && len(l[len(l)-1]) == 2 && twoLevelSLDs[l[len(l)-2]] {
		n = 3
	}
	if len(l) <= n {
		return host
	}
	return strings.Join(l[len(l)-n:], ".")
}

func under(host, domain string) bool {
	return domain != "" && (host == domain || strings.HasSuffix(host, "."+domain))
}

// DiscoverCardDAV finds a CardDAV URL for the account and verifies it with an
// authenticated walk that finds at least one address book. The password is
// only sent over https, to known providers or to hosts under the registrable
// domain of the email address or IMAP host (see the package doc).
func DiscoverCardDAV(ctx context.Context, hc *http.Client, r Resolver, email, imapHost, username, password string) (string, error) {
	_, domain, _ := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
	domain = strings.TrimSuffix(domain, ".")
	imapHost = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(imapHost)), ".")
	if h, _, err := net.SplitHostPort(imapHost); err == nil {
		imapHost = h
	}

	var candidates []string
	trusted := []string{registrable(domain), registrable(imapHost)}
	for _, k := range knownHosts {
		match := false
		for _, d := range k.domains {
			match = match || domain == d
		}
		for _, h := range k.imap {
			match = match || under(imapHost, h)
		}
		if match {
			candidates = append(candidates, k.url)
		}
		trusted = append(trusted, k.suffix)
	}
	allow := func(u *url.URL) bool {
		if u.Scheme != "https" {
			return false
		}
		h := strings.ToLower(u.Hostname())
		for _, t := range trusted {
			if t != "" && under(h, t) {
				return true
			}
		}
		return false
	}
	if r != nil && domain != "" {
		if _, srvs, err := r.LookupSRV(ctx, "carddavs", "tcp", domain); err == nil {
			for _, s := range srvs {
				target := strings.TrimSuffix(s.Target, ".")
				if target == "" {
					continue
				}
				hostPort := target
				if s.Port != 0 && s.Port != 443 {
					hostPort = net.JoinHostPort(target, strconv.Itoa(int(s.Port)))
				}
				candidates = append(candidates, "https://"+hostPort+"/.well-known/carddav")
			}
		}
	}
	if domain != "" {
		candidates = append(candidates, "https://"+domain+"/.well-known/carddav")
	}
	if imapHost != "" && imapHost != domain {
		candidates = append(candidates, "https://"+imapHost+"/.well-known/carddav")
	}

	d := newDAV(hc, username, password, allow)
	var authErr error
	tried := map[string]bool{}
	for _, c := range candidates {
		if tried[c] {
			continue
		}
		tried[c] = true
		u, err := url.Parse(c)
		if err != nil || !allow(u) {
			continue
		}
		final, _, err := d.findAddressBooks(ctx, u)
		if err == nil {
			if final.Path == "" {
				final.Path = "/"
			}
			return final.String(), nil
		}
		var he *HTTPError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403) && authErr == nil {
			authErr = he
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	if authErr != nil {
		return "", authErr
	}
	return "", ErrNoAddressBook
}
