// Package discover recommends how to connect an email address (autodiscovery).
//
// Lookup order (first match wins):
//
//  1. Dev mode (Options.AllowPrivate, i.e. POSTERN_DEV): "*.test" and "localhost"
//     domains map to the local devmail server (IMAP 127.0.0.1:1143, SMTP
//     127.0.0.1:1025, plaintext, password "devpass").
//  2. Built-in table by domain: Gmail, Outlook.com/Hotmail/Live/MSN, iCloud,
//     Yahoo, AOL, Fastmail (JMAP), GMX, WEB.DE, Posteo, mailbox.org, Zoho and
//     Proton (Bridge required). Source "builtin".
//  3. MX lookup: custom domains hosted by Google Workspace, Microsoft 365,
//     iCloud+, Fastmail, Zoho, mailbox.org or Proton. Source "mx".
//  4. In parallel (each with its own short timeout), picked in this order:
//     a. Mozilla ISPDB for the email domain (Source "ispdb"),
//     b. the domain's own autoconfig file at autoconfig.{domain} and
//     {domain}/.well-known/autoconfig (Source "autoconfig"),
//     c. Mozilla ISPDB for the registrable domain of the primary MX host
//     (the hoster), Source "ispdb",
//     d. DNS SRV records (RFC 6186 / RFC 8314), Source "srv".
//  5. MX-based guess: imap./smtp. on the MX host's registrable domain when
//     those resolve (Source "mx").
//  6. Final guess: imap.{domain} / smtp.{domain} (or mail.{domain}),
//     preferring names that resolve (Source "guess").
//
// Every HTTP request goes through an SSRF guard: only https URLs, the host must
// resolve to public addresses only (checked before the request via
// Options.Resolver and again at connect time against the address actually
// dialed, so DNS rebinding cannot bypass it), at most three redirects (https
// only), response bodies capped at 256 KiB. AllowPrivate disables the address
// check (development only).
//
// Results are cached per domain (successful lookups for CacheTTL, guesses for
// a shorter time); the username hint is computed per call from the cached
// template, so the cache never holds an individual address.
package discover

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/idna"

	"postern/hub/internal/envx"
	"postern/hub/internal/provider"
)

// ErrInvalidEmail is returned (wrapped) for addresses that cannot be parsed.
var ErrInvalidEmail = errors.New("discover: invalid email address")

// Resolver is the subset of *net.Resolver used for DNS lookups.
type Resolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

// Options configures a Discoverer. The zero value is usable.
type Options struct {
	// HTTPClient performs the HTTP lookups. When nil, a client with an
	// SSRF-guarded dialer is created. A supplied client is wrapped so every
	// request (including redirects) still passes the address pre-check; its
	// own dialer is used as-is (meant for tests).
	HTTPClient *http.Client
	// Resolver performs DNS lookups (default net.DefaultResolver).
	Resolver Resolver
	// AllowPrivate permits requests to loopback/private addresses and enables
	// the dev-mode mapping of *.test/localhost domains. Development only.
	AllowPrivate bool
	// Timeout bounds each network step (default 4s). The whole discovery is
	// bounded by three times this value.
	Timeout time.Duration
	// CacheTTL is how long a domain's result is cached (default 1h).
	CacheTTL time.Duration
	// Now is used for testability; nil means time.Now.
	Now func() time.Time
	// Logger receives debug-level diagnostics (domains only, never
	// addresses). nil discards.
	Logger *slog.Logger

	// ispdbBase overrides the ISPDB base URL (tests).
	ispdbBase string
}

const (
	defaultTimeout  = 4 * time.Second
	defaultCacheTTL = time.Hour
	guessCacheTTL   = 10 * time.Minute
	maxCacheEntries = 1024
	maxBodyBytes    = 256 << 10
	defaultISPDB    = "https://autoconfig.thunderbird.net/v1.1/"
)

// Discoverer performs autodiscovery. It is safe for concurrent use.
type Discoverer struct {
	opts     Options
	resolver Resolver
	http     *http.Client
	now      func() time.Time
	log      *slog.Logger

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	res     provider.DiscoverResult // domain-level: Email empty, UsernameHint is a template
	expires time.Time
}

// New creates a Discoverer.
func New(opts Options) *Discoverer {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.CacheTTL <= 0 {
		opts.CacheTTL = defaultCacheTTL
	}
	if opts.ispdbBase == "" {
		opts.ispdbBase = defaultISPDB
	}
	d := &Discoverer{
		opts:     opts,
		resolver: opts.Resolver,
		now:      opts.Now,
		log:      opts.Logger,
		cache:    make(map[string]cacheEntry),
	}
	if d.resolver == nil {
		d.resolver = net.DefaultResolver
	}
	if d.now == nil {
		d.now = time.Now
	}
	if d.log == nil {
		d.log = slog.New(slog.DiscardHandler)
	}
	d.http = d.newHTTPClient(opts.HTTPClient)
	return d
}

var (
	defaultOnce sync.Once
	defaultDisc *Discoverer
)

// Discover runs autodiscovery with a package-level Discoverer. Private
// addresses (and the dev-mode *.test mapping) are allowed when the POSTERN_DEV
// environment variable is 1/true/yes.
func Discover(ctx context.Context, email string) (provider.DiscoverResult, error) {
	defaultOnce.Do(func() {
		defaultDisc = New(Options{AllowPrivate: envBool("POSTERN_DEV")})
	})
	return defaultDisc.Discover(ctx, email)
}

func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(envx.Get(name))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// address is a parsed email address.
type address struct {
	email  string // local@domain with the domain lower-cased (ASCII/punycode)
	local  string
	domain string
}

func parseEmail(s string) (address, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 320 {
		return address{}, fmt.Errorf("%w: empty or too long", ErrInvalidEmail)
	}
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || at == len(s)-1 {
		return address{}, fmt.Errorf("%w: missing local part or domain", ErrInvalidEmail)
	}
	local, domain := s[:at], s[at+1:]
	if len(local) > 64 {
		return address{}, fmt.Errorf("%w: local part too long", ErrInvalidEmail)
	}
	for _, r := range local {
		if r <= ' ' || r == 0x7f || r == '<' || r == '>' || r == '(' || r == ')' || r == ',' || r == ';' || r == '\\' || r == '[' || r == ']' {
			return address{}, fmt.Errorf("%w: invalid character in local part", ErrInvalidEmail)
		}
	}
	if strings.Contains(local, "@") && !(strings.HasPrefix(local, `"`) && strings.HasSuffix(local, `"`)) {
		return address{}, fmt.Errorf("%w: unexpected '@'", ErrInvalidEmail)
	}
	domain = strings.TrimSuffix(strings.ToLower(domain), ".")
	ascii, err := idna.Lookup.ToASCII(domain)
	if err != nil {
		return address{}, fmt.Errorf("%w: invalid domain", ErrInvalidEmail)
	}
	if !validHostname(ascii) || (!strings.Contains(ascii, ".") && ascii != "localhost") {
		return address{}, fmt.Errorf("%w: invalid domain", ErrInvalidEmail)
	}
	return address{email: local + "@" + ascii, local: local, domain: ascii}, nil
}

// validHostname reports whether h is a syntactically valid DNS name (ASCII).
func validHostname(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

// validServerHost accepts a hostname or an IP literal.
func validServerHost(h string) bool {
	if net.ParseIP(h) != nil {
		return true
	}
	return validHostname(h)
}

// Discover inspects an email address and recommends how to connect it.
func (d *Discoverer) Discover(ctx context.Context, email string) (provider.DiscoverResult, error) {
	addr, err := parseEmail(email)
	if err != nil {
		return provider.DiscoverResult{}, err
	}
	if d.opts.AllowPrivate && isDevDomain(addr.domain) {
		return finalize(devResult(), addr), nil
	}
	if r, ok := builtinFor(addr.domain); ok {
		return finalize(r, addr), nil
	}
	if r, ok := d.cached(addr.domain); ok {
		return finalize(r, addr), nil
	}
	r, ttl, err := d.lookup(ctx, addr.domain)
	if err != nil {
		return provider.DiscoverResult{}, err
	}
	d.store(addr.domain, r, ttl)
	return finalize(r, addr), nil
}

// finalize copies a domain-level result and fills in the per-address fields.
func finalize(r provider.DiscoverResult, a address) provider.DiscoverResult {
	out := r
	out.Email = a.email
	out.UsernameHint = expandPlaceholders(r.UsernameHint, a)
	out.AuthMethods = append([]provider.AuthMethod(nil), r.AuthMethods...)
	if r.IMAP != nil {
		c := *r.IMAP
		out.IMAP = &c
	}
	if r.SMTP != nil {
		c := *r.SMTP
		out.SMTP = &c
	}
	return out
}

// Username templates (ISPDB placeholders).
const (
	phEmail  = "%EMAILADDRESS%"
	phLocal  = "%EMAILLOCALPART%"
	phDomain = "%EMAILDOMAIN%"
)

func expandPlaceholders(s string, a address) string {
	if s == "" {
		return ""
	}
	return strings.NewReplacer(phEmail, a.email, phLocal, a.local, phDomain, a.domain).Replace(s)
}

func (d *Discoverer) cached(domain string) (provider.DiscoverResult, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.cache[domain]
	if !ok {
		return provider.DiscoverResult{}, false
	}
	if !d.now().Before(e.expires) {
		delete(d.cache, domain)
		return provider.DiscoverResult{}, false
	}
	return e.res, true
}

func (d *Discoverer) store(domain string, r provider.DiscoverResult, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	if len(d.cache) >= maxCacheEntries {
		for k, e := range d.cache {
			if !now.Before(e.expires) {
				delete(d.cache, k)
			}
		}
		for k := range d.cache {
			if len(d.cache) < maxCacheEntries {
				break
			}
			delete(d.cache, k)
		}
	}
	d.cache[domain] = cacheEntry{res: r, expires: now.Add(ttl)}
}

// lookup runs the network steps for a domain and returns a domain-level
// result plus how long it may be cached.
func (d *Discoverer) lookup(parent context.Context, domain string) (provider.DiscoverResult, time.Duration, error) {
	ctx, cancel := context.WithTimeout(parent, 3*d.opts.Timeout)
	defer cancel()

	// MX first: it is fast and recognizes hosted custom domains without
	// sending anything to third-party web servers.
	mxHosts := d.lookupMX(ctx, domain)
	if r, ok := mxProvider(mxHosts); ok {
		return r, d.opts.CacheTTL, nil
	}
	mxDomain := ""
	if len(mxHosts) > 0 {
		if rd := registrableDomain(mxHosts[0]); rd != "" && rd != domain && !isFilterService(rd) {
			mxDomain = rd
		}
	}

	type outcome struct {
		res provider.DiscoverResult
		ok  bool
	}
	var (
		wg                                      sync.WaitGroup
		ispdbDom, autoconf, ispdbMX, srvOutcome outcome
	)
	run := func(dst *outcome, f func(context.Context) (provider.DiscoverResult, bool)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, ok := f(ctx)
			*dst = outcome{r, ok}
		}()
	}
	run(&ispdbDom, func(ctx context.Context) (provider.DiscoverResult, bool) {
		return d.fetchConfig(ctx, d.opts.ispdbBase+domain, domain, "ispdb")
	})
	run(&autoconf, func(ctx context.Context) (provider.DiscoverResult, bool) { return d.autoconfig(ctx, domain) })
	if mxDomain != "" {
		run(&ispdbMX, func(ctx context.Context) (provider.DiscoverResult, bool) {
			return d.fetchConfig(ctx, d.opts.ispdbBase+mxDomain, domain, "ispdb")
		})
	}
	run(&srvOutcome, func(ctx context.Context) (provider.DiscoverResult, bool) { return d.srv(ctx, domain) })
	wg.Wait()

	for _, o := range []outcome{ispdbDom, autoconf, ispdbMX, srvOutcome} {
		if o.ok {
			return o.res, d.opts.CacheTTL, nil
		}
	}
	if err := parent.Err(); err != nil {
		// The caller gave up; don't cache a degraded answer.
		return provider.DiscoverResult{}, 0, err
	}
	if mxDomain != "" {
		if r, ok := d.mxGuess(ctx, domain, mxDomain); ok {
			return r, guessTTL(d.opts.CacheTTL), nil
		}
	}
	return d.guess(ctx, domain), guessTTL(d.opts.CacheTTL), nil
}

func guessTTL(ttl time.Duration) time.Duration {
	if ttl < guessCacheTTL {
		return ttl
	}
	return guessCacheTTL
}

// stepContext bounds one network step.
func (d *Discoverer) stepContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d.opts.Timeout)
}

func (d *Discoverer) lookupMX(ctx context.Context, domain string) []string {
	ctx, cancel := d.stepContext(ctx)
	defer cancel()
	mxs, err := d.resolver.LookupMX(ctx, domain)
	if err != nil {
		d.log.Debug("discover: MX lookup failed", "domain", domain, "err", err)
		return nil
	}
	// net.Resolver sorts by preference; fake resolvers may not.
	sortMX(mxs)
	hosts := make([]string, 0, len(mxs))
	for _, mx := range mxs {
		h := strings.ToLower(strings.TrimSuffix(mx.Host, "."))
		if h != "" && validHostname(h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func sortMX(mxs []*net.MX) {
	for i := 1; i < len(mxs); i++ {
		for j := i; j > 0 && mxs[j].Pref < mxs[j-1].Pref; j-- {
			mxs[j], mxs[j-1] = mxs[j-1], mxs[j]
		}
	}
}

// resolves reports whether host has at least one address.
func (d *Discoverer) resolves(ctx context.Context, host string) bool {
	ctx, cancel := d.stepContext(ctx)
	defer cancel()
	ips, err := d.resolver.LookupIPAddr(ctx, host)
	return err == nil && len(ips) > 0
}

// guess returns imap.{domain}/smtp.{domain} (or mail.{domain}) settings.
func (d *Discoverer) guess(ctx context.Context, domain string) provider.DiscoverResult {
	pick := func(candidates ...string) string {
		type res struct {
			i  int
			ok bool
		}
		ch := make(chan res, len(candidates))
		for i, c := range candidates {
			go func() { ch <- res{i, d.resolves(ctx, c)} }()
		}
		ok := make([]bool, len(candidates))
		for range candidates {
			r := <-ch
			ok[r.i] = r.ok
		}
		for i, c := range candidates {
			if ok[i] {
				return c
			}
		}
		return candidates[0]
	}
	imapHost := pick("imap."+domain, "mail."+domain)
	smtpHost := pick("smtp."+domain, "mail."+domain)
	return provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "IMAP",
		AuthMethods:  []provider.AuthMethod{provider.AuthPassword},
		IMAP:         &provider.ServerConfig{Host: imapHost, Port: 993, Security: provider.SecurityTLS},
		SMTP:         &provider.ServerConfig{Host: smtpHost, Port: 587, Security: provider.SecurityStartTLS},
		UsernameHint: phEmail,
		Help:         "No published settings were found for this domain. These server names are a guess; check them with your mail provider.",
		Source:       "guess",
	}
}

// mxGuess tries imap./smtp. hosts on the MX host's registrable domain (the
// hoster), e.g. MX mx1.hoster.example → imap.hoster.example.
func (d *Discoverer) mxGuess(ctx context.Context, domain, mxDomain string) (provider.DiscoverResult, bool) {
	imapHost, smtpHost := "imap."+mxDomain, "smtp."+mxDomain
	var imapOK, smtpOK bool
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); imapOK = d.resolves(ctx, imapHost) }()
	go func() { defer wg.Done(); smtpOK = d.resolves(ctx, smtpHost) }()
	wg.Wait()
	if !imapOK {
		return provider.DiscoverResult{}, false
	}
	if !smtpOK {
		smtpHost = imapHost
	}
	return provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "IMAP",
		AuthMethods:  []provider.AuthMethod{provider.AuthPassword},
		IMAP:         &provider.ServerConfig{Host: imapHost, Port: 993, Security: provider.SecurityTLS},
		SMTP:         &provider.ServerConfig{Host: smtpHost, Port: 587, Security: provider.SecurityStartTLS},
		UsernameHint: phEmail,
		Help:         "Mail for " + domain + " is handled by " + mxDomain + ". These server names are a guess based on that; check them with your mail provider.",
		Source:       "mx",
	}, true
}

// registrableDomain approximates the registrable domain of host (the last two
// labels, or three for common second-level public suffixes like co.uk).
func registrableDomain(host string) string {
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	if len(labels) < 2 {
		return ""
	}
	n := 2
	if len(labels) >= 3 {
		tld, sld := labels[len(labels)-1], labels[len(labels)-2]
		if len(tld) == 2 {
			switch sld {
			case "co", "com", "net", "org", "ac", "gov", "edu", "or", "ne", "gr", "ltd", "plc", "me", "nom":
				n = 3
			}
		}
	}
	return strings.Join(labels[len(labels)-n:], ".")
}

// isFilterService reports MX hosts that belong to spam-filtering gateways,
// whose domains say nothing about the mailbox server.
func isFilterService(regDomain string) bool {
	switch regDomain {
	case "mimecast.com", "mimecast.co.za", "pphosted.com", "ppe-hosted.com", "barracudanetworks.com",
		"messagelabs.com", "iphmx.com", "mailcontrol.com", "spamexperts.com", "spamexperts.net",
		"antispamcloud.com", "hornetsecurity.com", "mx25.net", "trendmicro.com", "trendmicro.eu",
		"sophos.com", "cloudflare.net", "mailchannels.net", "forwardemail.net", "improvmx.com":
		return true
	}
	return false
}
