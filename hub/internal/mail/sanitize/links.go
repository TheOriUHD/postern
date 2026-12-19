package sanitize

import (
	"net"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// Links carry where they really lead: data-host is the href's host (lower
// case, ASCII: an internationalized name stays in its xn-- form, so a
// homograph shows as what it is; the port only when it is not the scheme's
// default), and data-mismatch the domain the link's text shows when that text
// is itself an address or domain whose registrable domain differs from the
// href's ("paypal.com" leading to paypa1.example).

// linkHost returns the data-host value of an http(s) URL.
func linkHost(u *url.URL) string {
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil {
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	} else if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		host = ascii
	} else if ascii, err := idna.Punycode.ToASCII(host); err == nil {
		host = ascii
	}
	host = strings.ToLower(host)
	if p := u.Port(); p != "" && !(u.Scheme == "http" && p == "80") && !(u.Scheme == "https" && p == "443") {
		host += ":" + p
	}
	return host
}

// shownText matches link text that is an address or a bare domain.
var shownText = regexp.MustCompile(`(?i)^(?:https?://)?((?:[a-z0-9\p{L}](?:[a-z0-9\p{L}\-]*[a-z0-9\p{L}])?\.)+[a-z\p{L}]{2,}|xn--[a-z0-9\-]+(?:\.[a-z0-9\-]+)*)\.?(?::\d+)?(?:[/?#]\S*)?$`)

// shownDomain returns the domain a link's text shows, or "" when the text is
// not an address (words, an email address, a phone number).
func shownDomain(text string) string {
	t := strings.TrimSpace(text)
	t = strings.TrimRight(t, ".,;:!)")
	t = strings.TrimLeft(t, "(<")
	t = strings.TrimSuffix(t, ">")
	if t == "" || strings.ContainsAny(t, " \t\n") || strings.Contains(t, "@") {
		return ""
	}
	lt := strings.ToLower(t)
	if strings.HasPrefix(lt, "mailto:") || strings.HasPrefix(lt, "tel:") {
		return ""
	}
	m := shownText.FindStringSubmatch(t)
	if m == nil {
		return ""
	}
	host := strings.ToLower(m[1])
	ascii := host
	if a, err := idna.Lookup.ToASCII(host); err == nil {
		ascii = a
	}
	if _, icann := publicsuffix.PublicSuffix(ascii); !icann || !strings.Contains(ascii, ".") {
		return "" // "file.txt", "readme.md"-like text is not a domain
	}
	return host
}

// registrable returns the registrable domain (eTLD+1) of a host, in ASCII.
func registrable(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if net.ParseIP(strings.Trim(host, "[]")) != nil {
		return host
	}
	if a, err := idna.Lookup.ToASCII(host); err == nil {
		host = a
	}
	if d, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return d
	}
	return host
}
