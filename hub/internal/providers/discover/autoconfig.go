package discover

import (
	"context"
	"encoding/xml"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"postern/hub/internal/provider"
)

// clientConfig is the Thunderbird autoconfig format (config-v1.1.xml), used by
// both the Mozilla ISPDB and domain-hosted autoconfig files.
type clientConfig struct {
	XMLName       xml.Name        `xml:"clientConfig"`
	EmailProvider []emailProvider `xml:"emailProvider"`
}

type emailProvider struct {
	ID               string         `xml:"id,attr"`
	Domains          []string       `xml:"domain"`
	DisplayName      string         `xml:"displayName"`
	DisplayShortName string         `xml:"displayShortName"`
	Incoming         []serverConfig `xml:"incomingServer"`
	Outgoing         []serverConfig `xml:"outgoingServer"`
}

type serverConfig struct {
	Type           string   `xml:"type,attr"`
	Hostname       string   `xml:"hostname"`
	Port           string   `xml:"port"`
	SocketType     string   `xml:"socketType"`
	Username       string   `xml:"username"`
	Authentication []string `xml:"authentication"`
}

// autoconfig tries the domain's own autoconfig locations in order.
func (d *Discoverer) autoconfig(ctx context.Context, domain string) (provider.DiscoverResult, bool) {
	// The emailaddress parameter is part of the protocol, but the result is
	// cached per domain, so a fixed placeholder address is sent instead of
	// the user's.
	q := url.Values{"emailaddress": {"user@" + domain}}.Encode()
	urls := []string{
		"https://autoconfig." + domain + "/mail/config-v1.1.xml?" + q,
		"https://" + domain + "/.well-known/autoconfig/mail/config-v1.1.xml",
	}
	for _, u := range urls {
		if r, ok := d.fetchConfig(ctx, u, domain, "autoconfig"); ok {
			switch r.UsernameHint {
			case "user@" + domain:
				r.UsernameHint = phEmail
			case "user":
				r.UsernameHint = phLocal
			}
			return r, true
		}
		if ctx.Err() != nil {
			break
		}
	}
	return provider.DiscoverResult{}, false
}

// fetchConfig downloads and parses one config-v1.1.xml document.
func (d *Discoverer) fetchConfig(ctx context.Context, rawURL, domain, source string) (provider.DiscoverResult, bool) {
	ctx, cancel := d.stepContext(ctx)
	defer cancel()
	body, err := d.get(ctx, rawURL)
	if err != nil {
		d.log.Debug("discover: config lookup failed", "source", source, "host", hostOf(rawURL), "err", err)
		return provider.DiscoverResult{}, false
	}
	r, ok := parseClientConfig(body, domain)
	if !ok {
		d.log.Debug("discover: no usable IMAP config", "source", source, "host", hostOf(rawURL))
		return provider.DiscoverResult{}, false
	}
	r.Source = source
	switch source {
	case "ispdb":
		r.Help = "Settings from the Mozilla ISPDB provider database."
	case "autoconfig":
		r.Help = "Settings published by " + domain + "."
	}
	if r.SMTP == nil {
		r.SMTP = &provider.ServerConfig{Host: "smtp." + domain, Port: 587, Security: provider.SecurityStartTLS}
		r.Help += " No outgoing server was published; the SMTP server is a guess."
	}
	return applyHostKind(r), true
}

func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// parseClientConfig extracts the best IMAP and SMTP servers. domain replaces
// %EMAILDOMAIN% in host names; username placeholders are kept as templates.
func parseClientConfig(body []byte, domain string) (provider.DiscoverResult, bool) {
	var cfg clientConfig
	if err := xml.Unmarshal(body, &cfg); err != nil || len(cfg.EmailProvider) == 0 {
		return provider.DiscoverResult{}, false
	}
	ep := cfg.EmailProvider[0]
	imapSrv, imapUser, imapAuth, ok := bestServer(ep.Incoming, "imap", domain)
	if !ok {
		return provider.DiscoverResult{}, false
	}
	r := provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        cleanLabel(firstNonEmpty(ep.DisplayShortName, ep.DisplayName), "IMAP"),
		AuthMethods:  []provider.AuthMethod{provider.AuthPassword},
		IMAP:         imapSrv,
		UsernameHint: imapUser,
	}
	if imapAuth.oauthOnly {
		r.Help = "This provider only offers OAuth sign-in for IMAP."
	}
	if smtpSrv, _, _, ok := bestServer(ep.Outgoing, "smtp", domain); ok {
		r.SMTP = smtpSrv
	}
	if r.UsernameHint == "" {
		r.UsernameHint = phEmail
	}
	return r, true
}

type authInfo struct {
	password  bool
	oauth     bool
	oauthOnly bool
}

// bestServer picks the server of the given type with the best transport
// security that supports an authentication method we can use.
func bestServer(list []serverConfig, typ, domain string) (*provider.ServerConfig, string, authInfo, bool) {
	var (
		best      *provider.ServerConfig
		bestUser  string
		bestAuth  authInfo
		bestScore = -1
	)
	for _, s := range list {
		if !strings.EqualFold(strings.TrimSpace(s.Type), typ) {
			continue
		}
		host := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s.Hostname, phDomain, domain)))
		host = strings.TrimSuffix(host, ".")
		if !validServerHost(host) {
			continue
		}
		sec, secScore, ok := socketSecurity(s.SocketType)
		if !ok {
			continue
		}
		ai := authMethods(s.Authentication)
		if !ai.password && !ai.oauth {
			continue
		}
		port := defaultPort(typ, sec)
		if p, err := strconv.Atoi(strings.TrimSpace(s.Port)); err == nil && p > 0 && p < 65536 {
			port = p
		}
		score := secScore * 10
		if ai.password {
			score += 5
		}
		if score > bestScore {
			bestScore = score
			best = &provider.ServerConfig{Host: host, Port: port, Security: sec}
			bestUser = usernameTemplate(s.Username)
			bestAuth = ai
		}
	}
	return best, bestUser, bestAuth, best != nil
}

func socketSecurity(s string) (provider.Security, int, bool) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "SSL", "TLS":
		return provider.SecurityTLS, 3, true
	case "STARTTLS":
		return provider.SecurityStartTLS, 2, true
	case "PLAIN", "":
		return provider.SecurityNone, 0, true
	}
	return "", 0, false
}

func defaultPort(typ string, sec provider.Security) int {
	switch {
	case typ == "imap" && sec == provider.SecurityTLS:
		return 993
	case typ == "imap":
		return 143
	case sec == provider.SecurityTLS:
		return 465
	default:
		return 587
	}
}

func authMethods(list []string) authInfo {
	var ai authInfo
	if len(list) == 0 {
		ai.password = true // the format's default is password-cleartext
	}
	for _, a := range list {
		switch strings.ToLower(strings.TrimSpace(a)) {
		case "password-cleartext", "plain", "password-encrypted", "secure":
			ai.password = true
		case "oauth2":
			ai.oauth = true
		}
	}
	ai.oauthOnly = ai.oauth && !ai.password
	return ai
}

// usernameTemplate keeps known placeholders and literal usernames.
func usernameTemplate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return phEmail
	}
	if len(s) > 254 || strings.ContainsFunc(s, unicode.IsControl) {
		return phEmail
	}
	return s
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// cleanLabel sanitizes a provider-supplied display name.
func cleanLabel(s, def string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return def
	}
	if r := []rune(s); len(r) > 64 {
		s = string(r[:64])
	}
	return s
}

// applyHostKind upgrades configs that point at Google or Microsoft servers to
// the native API adapters (OAuth), keeping the IMAP settings for the
// password path.
func applyHostKind(r provider.DiscoverResult) provider.DiscoverResult {
	if r.IMAP == nil {
		return r
	}
	switch h := r.IMAP.Host; {
	case h == "imap.gmail.com" || h == "imap.googlemail.com":
		r.Kind = provider.KindGmail
		r.AuthMethods = []provider.AuthMethod{provider.AuthOAuth, provider.AuthPassword}
		r.AppPasswordURL = resultGmail.AppPasswordURL
		r.Help = resultWorkspace.Help
		if r.Label == "IMAP" {
			r.Label = "Google"
		}
	case h == "outlook.office365.com" || h == "imap-mail.outlook.com" || strings.HasSuffix(h, ".outlook.com") && strings.HasPrefix(h, "imap"):
		r.Kind = provider.KindMicrosoft
		r.AuthMethods = []provider.AuthMethod{provider.AuthOAuthDevice}
		r.Help = resultM365.Help
		if r.Label == "IMAP" {
			r.Label = "Microsoft"
		}
	}
	return r
}
