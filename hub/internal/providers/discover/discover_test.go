package discover

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"postern/hub/internal/provider"
)

// ---- fakes -----------------------------------------------------------------

var errNotFound = &net.DNSError{Err: "no such host", IsNotFound: true}

// fakeResolver answers from maps and counts calls.
type fakeResolver struct {
	mu    sync.Mutex
	mx    map[string][]*net.MX
	srv   map[string][]*net.SRV // key: "_service._proto.name"
	ips   map[string][]string
	calls atomic.Int64
	fail  func(kind, name string) // optional: called on every lookup (e.g. t.Fatal)
}

func newFakeResolver() *fakeResolver {
	return &fakeResolver{mx: map[string][]*net.MX{}, srv: map[string][]*net.SRV{}, ips: map[string][]string{}}
}

func (f *fakeResolver) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	f.calls.Add(1)
	if f.fail != nil {
		f.fail("mx", name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if mx, ok := f.mx[name]; ok {
		return mx, nil
	}
	return nil, errNotFound
}

func (f *fakeResolver) LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error) {
	f.calls.Add(1)
	if f.fail != nil {
		f.fail("srv", name)
	}
	key := "_" + service + "._" + proto + "." + name
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.srv[key]; ok {
		return key, s, nil
	}
	return "", nil, errNotFound
}

func (f *fakeResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	f.calls.Add(1)
	if f.fail != nil {
		f.fail("ip", host)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	list, ok := f.ips[host]
	if !ok {
		return nil, errNotFound
	}
	out := make([]net.IPAddr, 0, len(list))
	for _, s := range list {
		out = append(out, net.IPAddr{IP: net.ParseIP(s)})
	}
	return out, nil
}

func (f *fakeResolver) setIP(host string, ips ...string) {
	f.mu.Lock()
	f.ips[host] = ips
	f.mu.Unlock()
}

func (f *fakeResolver) setMX(domain string, hosts ...string) {
	var mx []*net.MX
	for i, h := range hosts {
		mx = append(mx, &net.MX{Host: h + ".", Pref: uint16(10 * (i + 1))})
	}
	f.mu.Lock()
	f.mx[domain] = mx
	f.mu.Unlock()
}

// fakeWeb is an HTTPS server that answers for any host name: requests are
// routed by Host header + path. The client dials every host to it.
type fakeWeb struct {
	srv    *httptest.Server
	mu     sync.Mutex
	routes map[string]http.HandlerFunc // "host/path"
	hits   atomic.Int64
	seen   []string
}

func newFakeWeb(t *testing.T) *fakeWeb {
	w := &fakeWeb{routes: map[string]http.HandlerFunc{}}
	w.srv = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.hits.Add(1)
		key := r.Host + r.URL.Path
		w.mu.Lock()
		w.seen = append(w.seen, r.Host+r.URL.RequestURI())
		h := w.routes[key]
		w.mu.Unlock()
		if h == nil {
			http.NotFound(rw, r)
			return
		}
		h(rw, r)
	}))
	t.Cleanup(w.srv.Close)
	return w
}

func (w *fakeWeb) handle(hostPath string, h http.HandlerFunc) {
	w.mu.Lock()
	w.routes[hostPath] = h
	w.mu.Unlock()
}

func (w *fakeWeb) xml(hostPath, body string) {
	w.handle(hostPath, func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/xml")
		_, _ = rw.Write([]byte(body))
	})
}

func (w *fakeWeb) client() *http.Client {
	addr := w.srv.Listener.Addr().String()
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // test server certificate
	}}
}

const publicIP = "93.184.215.14"

// env bundles a discoverer with its fakes. Every web host used by the
// discovery steps resolves to a public address so the SSRF pre-check passes.
type env struct {
	d   *Discoverer
	r   *fakeResolver
	web *fakeWeb
	now time.Time
}

func newEnv(t *testing.T, allowPrivate bool) *env {
	e := &env{r: newFakeResolver(), web: newFakeWeb(t), now: time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)}
	e.r.setIP("autoconfig.thunderbird.net", publicIP)
	e.d = New(Options{
		HTTPClient:   e.web.client(),
		Resolver:     e.r,
		AllowPrivate: allowPrivate,
		Timeout:      2 * time.Second,
		Now:          func() time.Time { return e.now },
	})
	return e
}

// webHost makes host resolvable (public) for the SSRF pre-check.
func (e *env) webHost(hosts ...string) {
	for _, h := range hosts {
		e.r.setIP(h, publicIP)
	}
}

func mustDiscover(t *testing.T, d *Discoverer, email string) provider.DiscoverResult {
	t.Helper()
	res, err := d.Discover(context.Background(), email)
	if err != nil {
		t.Fatalf("Discover(%q): %v", email, err)
	}
	return res
}

func checkServer(t *testing.T, what string, got *provider.ServerConfig, host string, port int, sec provider.Security) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: nil server config, want %s:%d %s", what, host, port, sec)
	}
	if got.Host != host || got.Port != port || got.Security != sec {
		t.Fatalf("%s: got %s:%d %s, want %s:%d %s", what, got.Host, got.Port, got.Security, host, port, sec)
	}
}

func methods(ms ...provider.AuthMethod) string {
	s := make([]string, len(ms))
	for i, m := range ms {
		s[i] = string(m)
	}
	return strings.Join(s, ",")
}

// ---- built-in table --------------------------------------------------------

func TestBuiltinProviders(t *testing.T) {
	type tc struct {
		email      string
		kind       provider.Kind
		label      string
		auth       []provider.AuthMethod
		imapHost   string
		imapPort   int
		imapSec    provider.Security
		smtpHost   string
		smtpPort   int
		smtpSec    provider.Security
		appPwdURL  string
		jmap       string
		helpSubstr string
	}
	pw := []provider.AuthMethod{provider.AuthPassword}
	tls_, stls := provider.SecurityTLS, provider.SecurityStartTLS
	cases := []tc{
		{"a@gmail.com", provider.KindGmail, "Gmail", []provider.AuthMethod{provider.AuthOAuth, provider.AuthPassword}, "imap.gmail.com", 993, tls_, "smtp.gmail.com", 465, tls_, "https://myaccount.google.com/apppasswords", "", "2-Step Verification"},
		{"a@GoogleMail.com", provider.KindGmail, "Gmail", []provider.AuthMethod{provider.AuthOAuth, provider.AuthPassword}, "imap.gmail.com", 993, tls_, "smtp.gmail.com", 465, tls_, "https://myaccount.google.com/apppasswords", "", "app password"},
		{"a@outlook.com", provider.KindMicrosoft, "Outlook.com", []provider.AuthMethod{provider.AuthOAuthDevice}, "outlook.office365.com", 993, tls_, "smtp-mail.outlook.com", 587, stls, "", "", "OAuth"},
		{"a@hotmail.co.uk", provider.KindMicrosoft, "Outlook.com", []provider.AuthMethod{provider.AuthOAuthDevice}, "outlook.office365.com", 993, tls_, "smtp-mail.outlook.com", 587, stls, "", "", "OAuth"},
		{"a@live.de", provider.KindMicrosoft, "Outlook.com", []provider.AuthMethod{provider.AuthOAuthDevice}, "outlook.office365.com", 993, tls_, "smtp-mail.outlook.com", 587, stls, "", "", ""},
		{"a@msn.com", provider.KindMicrosoft, "Outlook.com", []provider.AuthMethod{provider.AuthOAuthDevice}, "outlook.office365.com", 993, tls_, "smtp-mail.outlook.com", 587, stls, "", "", ""},
		{"a@icloud.com", provider.KindIMAP, "iCloud", pw, "imap.mail.me.com", 993, tls_, "smtp.mail.me.com", 587, stls, "https://account.apple.com", "", "app-specific password"},
		{"a@me.com", provider.KindIMAP, "iCloud", pw, "imap.mail.me.com", 993, tls_, "smtp.mail.me.com", 587, stls, "https://account.apple.com", "", ""},
		{"a@mac.com", provider.KindIMAP, "iCloud", pw, "imap.mail.me.com", 993, tls_, "smtp.mail.me.com", 587, stls, "https://account.apple.com", "", ""},
		{"a@yahoo.com", provider.KindIMAP, "Yahoo Mail", pw, "imap.mail.yahoo.com", 993, tls_, "smtp.mail.yahoo.com", 465, tls_, "https://login.yahoo.com/account/security/app-passwords", "", "app password"},
		{"a@yahoo.co.uk", provider.KindIMAP, "Yahoo Mail", pw, "imap.mail.yahoo.com", 993, tls_, "smtp.mail.yahoo.com", 465, tls_, "https://login.yahoo.com/account/security/app-passwords", "", ""},
		{"a@ymail.com", provider.KindIMAP, "Yahoo Mail", pw, "imap.mail.yahoo.com", 993, tls_, "smtp.mail.yahoo.com", 465, tls_, "https://login.yahoo.com/account/security/app-passwords", "", ""},
		{"a@aol.com", provider.KindIMAP, "AOL Mail", pw, "imap.aol.com", 993, tls_, "smtp.aol.com", 465, tls_, "https://login.aol.com/account/security/app-passwords", "", ""},
		{"a@fastmail.com", provider.KindJMAP, "Fastmail", []provider.AuthMethod{provider.AuthToken, provider.AuthPassword}, "imap.fastmail.com", 993, tls_, "smtp.fastmail.com", 465, tls_, "https://app.fastmail.com/settings/security/integrations", "https://api.fastmail.com/jmap/session", "API token"},
		{"a@fastmail.fm", provider.KindJMAP, "Fastmail", []provider.AuthMethod{provider.AuthToken, provider.AuthPassword}, "imap.fastmail.com", 993, tls_, "smtp.fastmail.com", 465, tls_, "https://app.fastmail.com/settings/security/integrations", "https://api.fastmail.com/jmap/session", ""},
		{"a@gmx.de", provider.KindIMAP, "GMX", pw, "imap.gmx.net", 993, tls_, "mail.gmx.net", 587, stls, "", "", "IMAP"},
		{"a@gmx.net", provider.KindIMAP, "GMX", pw, "imap.gmx.net", 993, tls_, "mail.gmx.net", 587, stls, "", "", ""},
		{"a@gmx.com", provider.KindIMAP, "GMX", pw, "imap.gmx.com", 993, tls_, "mail.gmx.com", 587, stls, "", "", ""},
		{"a@web.de", provider.KindIMAP, "WEB.DE", pw, "imap.web.de", 993, tls_, "smtp.web.de", 587, stls, "", "", "IMAP"},
		{"a@posteo.de", provider.KindIMAP, "Posteo", pw, "posteo.de", 993, tls_, "posteo.de", 465, tls_, "", "", ""},
		{"a@posteo.net", provider.KindIMAP, "Posteo", pw, "posteo.de", 993, tls_, "posteo.de", 465, tls_, "", "", ""},
		{"a@mailbox.org", provider.KindIMAP, "mailbox.org", pw, "imap.mailbox.org", 993, tls_, "smtp.mailbox.org", 465, tls_, "", "", ""},
		{"a@zoho.com", provider.KindIMAP, "Zoho Mail", pw, "imap.zoho.com", 993, tls_, "smtp.zoho.com", 465, tls_, "", "", "IMAP"},
		{"a@zohomail.eu", provider.KindIMAP, "Zoho Mail", pw, "imap.zoho.eu", 993, tls_, "smtp.zoho.eu", 465, tls_, "", "", ""},
		{"a@proton.me", provider.KindIMAP, "Proton Mail", pw, "127.0.0.1", 1143, stls, "127.0.0.1", 1025, stls, "", "", "Bridge"},
		{"a@protonmail.com", provider.KindIMAP, "Proton Mail", pw, "127.0.0.1", 1143, stls, "127.0.0.1", 1025, stls, "", "", "Bridge"},
		{"a@pm.me", provider.KindIMAP, "Proton Mail", pw, "127.0.0.1", 1143, stls, "127.0.0.1", 1025, stls, "", "", "Bridge"},
	}
	r := newFakeResolver()
	r.fail = func(kind, name string) { t.Errorf("built-in lookup must not use DNS (%s %s)", kind, name) }
	d := New(Options{Resolver: r, HTTPClient: &http.Client{Transport: failRT{t}}})
	for _, c := range cases {
		t.Run(c.email, func(t *testing.T) {
			res := mustDiscover(t, d, c.email)
			wantEmail := strings.ToLower(c.email)
			if res.Email != wantEmail || res.UsernameHint != wantEmail {
				t.Errorf("email/username: got %q/%q, want %q", res.Email, res.UsernameHint, wantEmail)
			}
			if res.Kind != c.kind || res.Label != c.label || res.Source != "builtin" {
				t.Errorf("kind/label/source: got %s/%s/%s", res.Kind, res.Label, res.Source)
			}
			if methods(res.AuthMethods...) != methods(c.auth...) {
				t.Errorf("auth: got %v, want %v", res.AuthMethods, c.auth)
			}
			checkServer(t, "imap", res.IMAP, c.imapHost, c.imapPort, c.imapSec)
			checkServer(t, "smtp", res.SMTP, c.smtpHost, c.smtpPort, c.smtpSec)
			if res.AppPasswordURL != c.appPwdURL {
				t.Errorf("appPasswordURL: got %q, want %q", res.AppPasswordURL, c.appPwdURL)
			}
			if res.JMAPSessionURL != c.jmap {
				t.Errorf("jmap: got %q, want %q", res.JMAPSessionURL, c.jmap)
			}
			if c.helpSubstr != "" && !strings.Contains(res.Help, c.helpSubstr) {
				t.Errorf("help %q does not mention %q", res.Help, c.helpSubstr)
			}
		})
	}
	t.Run("proton skips verification of the Bridge certificate", func(t *testing.T) {
		res := mustDiscover(t, d, "x@proton.me")
		if !res.IMAP.InsecureSkipVerify || !res.SMTP.InsecureSkipVerify {
			t.Fatal("Bridge config must set InsecureSkipVerify")
		}
	})
	t.Run("results are copies", func(t *testing.T) {
		res := mustDiscover(t, d, "x@gmail.com")
		res.IMAP.Host = "mutated"
		res.AuthMethods[0] = "mutated"
		again := mustDiscover(t, d, "y@gmail.com")
		if again.IMAP.Host != "imap.gmail.com" || again.AuthMethods[0] != provider.AuthOAuth {
			t.Fatal("caller mutation leaked into the built-in table")
		}
	})
}

type failRT struct{ t *testing.T }

func (f failRT) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Errorf("unexpected HTTP request to %s", r.URL.Host)
	return nil, errors.New("no network in this test")
}

func TestBuiltinPrefixNeedsPublicSuffix(t *testing.T) {
	for _, dom := range []string{"live.example.org", "yahoo.mycompany.com", "outlook.internal.corp.net", "yahoo.co.jp"} {
		if r, ok := builtinFor(dom); ok {
			t.Errorf("%s matched built-in %s", dom, r.Label)
		}
	}
	for _, dom := range []string{"live.com", "hotmail.de", "yahoo.com.au", "outlook.fr"} {
		if _, ok := builtinFor(dom); !ok {
			t.Errorf("%s should match a built-in entry", dom)
		}
	}
}

// ---- dev mode --------------------------------------------------------------

func TestDevDomains(t *testing.T) {
	e := newEnv(t, true)
	for _, email := range []string{"you@work.test", "you@personal.test", "me@localhost"} {
		res := mustDiscover(t, e.d, email)
		if res.Label != "Dev mail" || res.Kind != provider.KindIMAP || !strings.Contains(res.Help, "devpass") {
			t.Fatalf("%s: got %+v", email, res)
		}
		checkServer(t, "imap", res.IMAP, "127.0.0.1", 1143, provider.SecurityNone)
		checkServer(t, "smtp", res.SMTP, "127.0.0.1", 1025, provider.SecurityNone)
		if res.UsernameHint != email {
			t.Fatalf("username hint %q", res.UsernameHint)
		}
	}
	// Without AllowPrivate the .test mapping is off and normal discovery runs.
	prod := newEnv(t, false)
	res := mustDiscover(t, prod.d, "you@work.test")
	if res.Label == "Dev mail" || res.Source != "guess" {
		t.Fatalf("dev mapping must require AllowPrivate, got %s/%s", res.Label, res.Source)
	}
	checkServer(t, "imap", res.IMAP, "imap.work.test", 993, provider.SecurityTLS)
}

// ---- MX --------------------------------------------------------------------

func TestMXProviders(t *testing.T) {
	cases := []struct {
		mx       []string
		kind     provider.Kind
		label    string
		imapHost string
		smtpHost string
	}{
		{[]string{"aspmx.l.google.com", "alt1.aspmx.l.google.com"}, provider.KindGmail, "Google Workspace", "imap.gmail.com", "smtp.gmail.com"},
		{[]string{"smtp.google.com"}, provider.KindGmail, "Google Workspace", "imap.gmail.com", "smtp.gmail.com"},
		{[]string{"aspmx2.googlemail.com"}, provider.KindGmail, "Google Workspace", "imap.gmail.com", "smtp.gmail.com"},
		{[]string{"contoso-com.mail.protection.outlook.com"}, provider.KindMicrosoft, "Microsoft 365", "outlook.office365.com", "smtp.office365.com"},
		{[]string{"mx01.mail.icloud.com", "mx02.mail.icloud.com"}, provider.KindIMAP, "iCloud", "imap.mail.me.com", "smtp.mail.me.com"},
		{[]string{"in1-smtp.messagingengine.com", "in2-smtp.messagingengine.com"}, provider.KindJMAP, "Fastmail", "imap.fastmail.com", "smtp.fastmail.com"},
		{[]string{"mx.zoho.eu", "mx2.zoho.eu"}, provider.KindIMAP, "Zoho Mail", "imappro.zoho.eu", "smtppro.zoho.eu"},
		{[]string{"mx.zoho.com"}, provider.KindIMAP, "Zoho Mail", "imappro.zoho.com", "smtppro.zoho.com"},
		{[]string{"mxext1.mailbox.org", "mxext2.mailbox.org"}, provider.KindIMAP, "mailbox.org", "imap.mailbox.org", "smtp.mailbox.org"},
		{[]string{"mail.protonmail.ch", "mailsec.protonmail.ch"}, provider.KindIMAP, "Proton Mail", "127.0.0.1", "127.0.0.1"},
	}
	for _, c := range cases {
		t.Run(c.mx[0], func(t *testing.T) {
			e := newEnv(t, false)
			e.r.setMX("acme.example", c.mx...)
			res := mustDiscover(t, e.d, "jane@acme.example")
			if res.Kind != c.kind || res.Label != c.label || res.Source != "mx" {
				t.Fatalf("got %s/%s/%s, want %s/%s/mx", res.Kind, res.Label, res.Source, c.kind, c.label)
			}
			if res.IMAP.Host != c.imapHost || res.SMTP.Host != c.smtpHost {
				t.Fatalf("servers: %s / %s", res.IMAP.Host, res.SMTP.Host)
			}
			if res.Email != "jane@acme.example" || res.UsernameHint != "jane@acme.example" {
				t.Fatalf("email/username: %q %q", res.Email, res.UsernameHint)
			}
			if n := e.web.hits.Load(); n != 0 {
				t.Fatalf("MX match must not trigger HTTP lookups, got %d", n)
			}
		})
	}
	t.Run("workspace keeps password path", func(t *testing.T) {
		e := newEnv(t, false)
		e.r.setMX("acme.example", "aspmx.l.google.com")
		res := mustDiscover(t, e.d, "jane@acme.example")
		if methods(res.AuthMethods...) != "oauth,password" || res.AppPasswordURL == "" {
			t.Fatalf("auth %v app %q", res.AuthMethods, res.AppPasswordURL)
		}
	})
	t.Run("m365 is oauth only", func(t *testing.T) {
		e := newEnv(t, false)
		e.r.setMX("contoso.example", "contoso-example.mail.protection.outlook.com")
		res := mustDiscover(t, e.d, "jane@contoso.example")
		if methods(res.AuthMethods...) != "oauth_device" {
			t.Fatalf("auth %v", res.AuthMethods)
		}
	})
}

// ---- ISPDB / autoconfig ----------------------------------------------------

const ispdbSSL = `<?xml version="1.0" encoding="UTF-8"?>
<clientConfig version="1.1">
  <emailProvider id="example-isp.com">
    <domain>example-isp.com</domain>
    <displayName>Example ISP Mail Service</displayName>
    <displayShortName>ExampleISP</displayShortName>
    <incomingServer type="pop3">
      <hostname>pop.example-isp.com</hostname>
      <port>995</port>
      <socketType>SSL</socketType>
      <authentication>password-cleartext</authentication>
      <username>%EMAILLOCALPART%</username>
    </incomingServer>
    <incomingServer type="imap">
      <hostname>imap.example-isp.com</hostname>
      <port>143</port>
      <socketType>STARTTLS</socketType>
      <authentication>password-cleartext</authentication>
      <username>%EMAILLOCALPART%</username>
    </incomingServer>
    <incomingServer type="imap">
      <hostname>imap.example-isp.com</hostname>
      <port>993</port>
      <socketType>SSL</socketType>
      <authentication>password-cleartext</authentication>
      <username>%EMAILLOCALPART%</username>
    </incomingServer>
    <outgoingServer type="smtp">
      <hostname>smtp.example-isp.com</hostname>
      <port>587</port>
      <socketType>STARTTLS</socketType>
      <authentication>password-cleartext</authentication>
      <username>%EMAILLOCALPART%</username>
    </outgoingServer>
    <documentation url="https://example-isp.com/help"><descr lang="en">Help</descr></documentation>
  </emailProvider>
</clientConfig>`

const ispdbSTARTTLS = `<clientConfig version="1.1">
  <emailProvider id="starttls.example">
    <domain>starttls.example</domain>
    <displayName>  StartTLS
	 Example  </displayName>
    <incomingServer type="imap">
      <hostname>mail.%EMAILDOMAIN%</hostname>
      <port>143</port>
      <socketType>STARTTLS</socketType>
      <authentication>password-encrypted</authentication>
      <username>%EMAILADDRESS%</username>
    </incomingServer>
    <incomingServer type="imap">
      <hostname>imap.starttls.example</hostname>
      <port>993</port>
      <socketType>SSL</socketType>
      <authentication>GSSAPI</authentication>
    </incomingServer>
    <outgoingServer type="smtp">
      <hostname>mail.%EMAILDOMAIN%</hostname>
      <port>465</port>
      <socketType>SSL</socketType>
      <authentication>password-encrypted</authentication>
      <username>%EMAILADDRESS%</username>
    </outgoingServer>
  </emailProvider>
</clientConfig>`

const ispdbGoogle = `<clientConfig version="1.1">
  <emailProvider id="googlemail.com">
    <domain>hosted-by-google.example</domain>
    <displayName>Google Mail</displayName>
    <incomingServer type="imap">
      <hostname>imap.gmail.com</hostname>
      <port>993</port>
      <socketType>SSL</socketType>
      <username>%EMAILADDRESS%</username>
      <authentication>OAuth2</authentication>
      <authentication>password-cleartext</authentication>
    </incomingServer>
    <outgoingServer type="smtp">
      <hostname>smtp.gmail.com</hostname>
      <port>465</port>
      <socketType>SSL</socketType>
      <username>%EMAILADDRESS%</username>
      <authentication>OAuth2</authentication>
      <authentication>password-cleartext</authentication>
    </outgoingServer>
  </emailProvider>
</clientConfig>`

const ispdbIMAPOnly = `<clientConfig version="1.1"><emailProvider id="x">
  <incomingServer type="imap"><hostname>imap.nosmtp.example</hostname><port>993</port><socketType>SSL</socketType></incomingServer>
</emailProvider></clientConfig>`

func TestParseClientConfig(t *testing.T) {
	cases := []struct {
		name       string
		xml        string
		domain     string
		ok         bool
		label      string
		imap       provider.ServerConfig
		smtp       *provider.ServerConfig
		userTmpl   string
		kind       provider.Kind
		authMethod string
	}{
		{"ssl preferred over starttls, pop3 ignored", ispdbSSL, "example-isp.com", true, "ExampleISP",
			provider.ServerConfig{Host: "imap.example-isp.com", Port: 993, Security: provider.SecurityTLS},
			&provider.ServerConfig{Host: "smtp.example-isp.com", Port: 587, Security: provider.SecurityStartTLS},
			phLocal, provider.KindIMAP, "password"},
		{"domain placeholder, unsupported auth skipped", ispdbSTARTTLS, "starttls.example", true, "StartTLS Example",
			provider.ServerConfig{Host: "mail.starttls.example", Port: 143, Security: provider.SecurityStartTLS},
			&provider.ServerConfig{Host: "mail.starttls.example", Port: 465, Security: provider.SecurityTLS},
			phEmail, provider.KindIMAP, "password"},
		{"google host upgrades to gmail kind", ispdbGoogle, "hosted-by-google.example", true, "Google Mail",
			provider.ServerConfig{Host: "imap.gmail.com", Port: 993, Security: provider.SecurityTLS},
			&provider.ServerConfig{Host: "smtp.gmail.com", Port: 465, Security: provider.SecurityTLS},
			phEmail, provider.KindGmail, "oauth,password"},
		{"imap only", ispdbIMAPOnly, "nosmtp.example", true, "IMAP",
			provider.ServerConfig{Host: "imap.nosmtp.example", Port: 993, Security: provider.SecurityTLS},
			nil, phEmail, provider.KindIMAP, "password"},
		{"garbage", "<html>nope</html>", "x.example", false, "", provider.ServerConfig{}, nil, "", "", ""},
		{"pop3 only", `<clientConfig><emailProvider id="p"><incomingServer type="pop3"><hostname>pop.x.example</hostname><port>995</port><socketType>SSL</socketType></incomingServer></emailProvider></clientConfig>`, "x.example", false, "", provider.ServerConfig{}, nil, "", "", ""},
		{"invalid hostname", `<clientConfig><emailProvider id="p"><incomingServer type="imap"><hostname>bad host/x</hostname><port>993</port><socketType>SSL</socketType></incomingServer></emailProvider></clientConfig>`, "x.example", false, "", provider.ServerConfig{}, nil, "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, ok := parseClientConfig([]byte(c.xml), c.domain)
			if ok != c.ok {
				t.Fatalf("ok=%v, want %v", ok, c.ok)
			}
			if !ok {
				return
			}
			r = applyHostKind(r)
			if r.Label != c.label {
				t.Errorf("label %q, want %q", r.Label, c.label)
			}
			if *r.IMAP != c.imap {
				t.Errorf("imap %+v, want %+v", *r.IMAP, c.imap)
			}
			if (r.SMTP == nil) != (c.smtp == nil) || (r.SMTP != nil && *r.SMTP != *c.smtp) {
				t.Errorf("smtp %+v, want %+v", r.SMTP, c.smtp)
			}
			if r.UsernameHint != c.userTmpl {
				t.Errorf("username template %q, want %q", r.UsernameHint, c.userTmpl)
			}
			if r.Kind != c.kind || methods(r.AuthMethods...) != c.authMethod {
				t.Errorf("kind/auth %s/%v", r.Kind, r.AuthMethods)
			}
		})
	}
}

func TestISPDB(t *testing.T) {
	e := newEnv(t, false)
	e.web.xml("autoconfig.thunderbird.net/v1.1/example-isp.com", ispdbSSL)
	res := mustDiscover(t, e.d, "Alice.Smith@Example-ISP.com")
	if res.Source != "ispdb" || res.Kind != provider.KindIMAP || res.Label != "ExampleISP" {
		t.Fatalf("got %s/%s/%s", res.Source, res.Kind, res.Label)
	}
	checkServer(t, "imap", res.IMAP, "imap.example-isp.com", 993, provider.SecurityTLS)
	checkServer(t, "smtp", res.SMTP, "smtp.example-isp.com", 587, provider.SecurityStartTLS)
	if res.Email != "Alice.Smith@example-isp.com" || res.UsernameHint != "Alice.Smith" {
		t.Fatalf("email %q username %q", res.Email, res.UsernameHint)
	}

	// STARTTLS + %EMAILADDRESS% + %EMAILDOMAIN% hostname.
	e.web.xml("autoconfig.thunderbird.net/v1.1/starttls.example", ispdbSTARTTLS)
	res = mustDiscover(t, e.d, "bob@starttls.example")
	checkServer(t, "imap", res.IMAP, "mail.starttls.example", 143, provider.SecurityStartTLS)
	checkServer(t, "smtp", res.SMTP, "mail.starttls.example", 465, provider.SecurityTLS)
	if res.UsernameHint != "bob@starttls.example" || res.Source != "ispdb" {
		t.Fatalf("username %q source %s", res.UsernameHint, res.Source)
	}

	// IMAP without SMTP: SMTP is guessed and the help says so.
	e.web.xml("autoconfig.thunderbird.net/v1.1/nosmtp.example", ispdbIMAPOnly)
	res = mustDiscover(t, e.d, "c@nosmtp.example")
	checkServer(t, "smtp", res.SMTP, "smtp.nosmtp.example", 587, provider.SecurityStartTLS)
	if !strings.Contains(res.Help, "guess") {
		t.Fatalf("help %q", res.Help)
	}
}

func TestISPDBGoogleHostedDomain(t *testing.T) {
	e := newEnv(t, false)
	e.web.xml("autoconfig.thunderbird.net/v1.1/hosted-by-google.example", ispdbGoogle)
	res := mustDiscover(t, e.d, "x@hosted-by-google.example")
	if res.Kind != provider.KindGmail || methods(res.AuthMethods...) != "oauth,password" || res.AppPasswordURL == "" {
		t.Fatalf("got %s %v %q", res.Kind, res.AuthMethods, res.AppPasswordURL)
	}
}

func TestAutoconfigFallback(t *testing.T) {
	t.Run("autoconfig subdomain", func(t *testing.T) {
		e := newEnv(t, false)
		e.webHost("autoconfig.selfhosted.example", "selfhosted.example")
		var gotQuery string
		e.web.handle("autoconfig.selfhosted.example/mail/config-v1.1.xml", func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query().Get("emailaddress")
			_, _ = w.Write([]byte(strings.ReplaceAll(ispdbSSL, "example-isp.com", "selfhosted.example")))
		})
		res := mustDiscover(t, e.d, "secret.person@selfhosted.example")
		if res.Source != "autoconfig" {
			t.Fatalf("source %s", res.Source)
		}
		checkServer(t, "imap", res.IMAP, "imap.selfhosted.example", 993, provider.SecurityTLS)
		if gotQuery != "user@selfhosted.example" {
			t.Fatalf("autoconfig must not receive the real address, got %q", gotQuery)
		}
		if res.UsernameHint != "secret.person" {
			t.Fatalf("username %q", res.UsernameHint)
		}
	})
	t.Run("well-known on the domain", func(t *testing.T) {
		e := newEnv(t, false)
		e.webHost("wk.example")
		e.web.xml("wk.example/.well-known/autoconfig/mail/config-v1.1.xml", strings.ReplaceAll(ispdbSTARTTLS, "starttls.example", "wk.example"))
		res := mustDiscover(t, e.d, "u@wk.example")
		if res.Source != "autoconfig" || !strings.Contains(res.Help, "wk.example") {
			t.Fatalf("source %s help %q", res.Source, res.Help)
		}
		checkServer(t, "imap", res.IMAP, "mail.wk.example", 143, provider.SecurityStartTLS)
	})
	t.Run("literal placeholder username maps back", func(t *testing.T) {
		e := newEnv(t, false)
		e.webHost("autoconfig.lit.example")
		e.web.handle("autoconfig.lit.example/mail/config-v1.1.xml", func(w http.ResponseWriter, r *http.Request) {
			// A server that computes the username from the emailaddress parameter.
			body := strings.ReplaceAll(ispdbSSL, "%EMAILLOCALPART%", r.URL.Query().Get("emailaddress"))
			_, _ = w.Write([]byte(strings.ReplaceAll(body, "example-isp.com", "lit.example")))
		})
		res := mustDiscover(t, e.d, "real@lit.example")
		if res.UsernameHint != "real@lit.example" {
			t.Fatalf("username %q", res.UsernameHint)
		}
	})
	t.Run("ispdb preferred over autoconfig", func(t *testing.T) {
		e := newEnv(t, false)
		e.webHost("autoconfig.both.example")
		e.web.xml("autoconfig.thunderbird.net/v1.1/both.example", strings.ReplaceAll(ispdbSSL, "example-isp.com", "ispdb.both.example"))
		e.web.xml("autoconfig.both.example/mail/config-v1.1.xml", strings.ReplaceAll(ispdbSSL, "example-isp.com", "autoconfig.both.example"))
		res := mustDiscover(t, e.d, "u@both.example")
		if res.Source != "ispdb" || res.IMAP.Host != "imap.ispdb.both.example" {
			t.Fatalf("source %s host %s", res.Source, res.IMAP.Host)
		}
	})
}

func TestISPDBByMXDomain(t *testing.T) {
	e := newEnv(t, false)
	e.r.setMX("customer.example", "mx1.hoster.net", "mx2.hoster.net")
	e.web.xml("autoconfig.thunderbird.net/v1.1/hoster.net", strings.ReplaceAll(ispdbSSL, "example-isp.com", "hoster.net"))
	res := mustDiscover(t, e.d, "ann@customer.example")
	if res.Source != "ispdb" {
		t.Fatalf("source %s", res.Source)
	}
	checkServer(t, "imap", res.IMAP, "imap.hoster.net", 993, provider.SecurityTLS)
	if res.UsernameHint != "ann" {
		t.Fatalf("username %q", res.UsernameHint)
	}
}

// ---- SRV and guesses -------------------------------------------------------

func TestSRV(t *testing.T) {
	cases := []struct {
		name string
		srv  map[string][]*net.SRV
		imap provider.ServerConfig
		smtp provider.ServerConfig
		help string
	}{
		{"imaps + submission", map[string][]*net.SRV{
			"_imaps._tcp.srv.example":      {{Target: "mail.srv.example.", Port: 993, Priority: 10}},
			"_imap._tcp.srv.example":       {{Target: "mail.srv.example.", Port: 143, Priority: 10}},
			"_submission._tcp.srv.example": {{Target: "smtp.srv.example.", Port: 587, Priority: 0}},
		}, provider.ServerConfig{Host: "mail.srv.example", Port: 993, Security: provider.SecurityTLS},
			provider.ServerConfig{Host: "smtp.srv.example", Port: 587, Security: provider.SecurityStartTLS}, ""},
		{"imaps disabled with '.', imap + submissions", map[string][]*net.SRV{
			"_imaps._tcp.srv.example":       {{Target: ".", Port: 0}},
			"_imap._tcp.srv.example":        {{Target: "backup.srv.example.", Port: 143, Priority: 20}, {Target: "primary.srv.example.", Port: 143, Priority: 5}},
			"_submissions._tcp.srv.example": {{Target: "out.srv.example.", Port: 465}},
		}, provider.ServerConfig{Host: "primary.srv.example", Port: 143, Security: provider.SecurityStartTLS},
			provider.ServerConfig{Host: "out.srv.example", Port: 465, Security: provider.SecurityTLS}, ""},
		{"imap only", map[string][]*net.SRV{
			"_imaps._tcp.srv.example": {{Target: "mail.srv.example", Port: 993}},
		}, provider.ServerConfig{Host: "mail.srv.example", Port: 993, Security: provider.SecurityTLS},
			provider.ServerConfig{Host: "smtp.srv.example", Port: 587, Security: provider.SecurityStartTLS}, "guess"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, false)
			e.r.srv = c.srv
			res := mustDiscover(t, e.d, "u@srv.example")
			if res.Source != "srv" || res.Kind != provider.KindIMAP {
				t.Fatalf("source %s kind %s", res.Source, res.Kind)
			}
			checkServer(t, "imap", res.IMAP, c.imap.Host, c.imap.Port, c.imap.Security)
			checkServer(t, "smtp", res.SMTP, c.smtp.Host, c.smtp.Port, c.smtp.Security)
			if c.help != "" && !strings.Contains(res.Help, c.help) {
				t.Fatalf("help %q", res.Help)
			}
		})
	}
	t.Run("only '.' means not found", func(t *testing.T) {
		e := newEnv(t, false)
		e.r.srv = map[string][]*net.SRV{"_imaps._tcp.srv.example": {{Target: ".", Port: 0}}}
		res := mustDiscover(t, e.d, "u@srv.example")
		if res.Source != "guess" {
			t.Fatalf("source %s", res.Source)
		}
	})
}

func TestMXGuess(t *testing.T) {
	e := newEnv(t, false)
	e.r.setMX("shop.example", "mx.smallhoster.example")
	e.r.setIP("imap.smallhoster.example", publicIP)
	e.r.setIP("smtp.smallhoster.example", publicIP)
	res := mustDiscover(t, e.d, "u@shop.example")
	if res.Source != "mx" || !strings.Contains(res.Help, "smallhoster.example") {
		t.Fatalf("source %s help %q", res.Source, res.Help)
	}
	checkServer(t, "imap", res.IMAP, "imap.smallhoster.example", 993, provider.SecurityTLS)
	checkServer(t, "smtp", res.SMTP, "smtp.smallhoster.example", 587, provider.SecurityStartTLS)

	// Spam-filter gateways are not used for guesses.
	e2 := newEnv(t, false)
	e2.r.setMX("corp.example", "corp-example.mail.eo.pphosted.com")
	e2.r.setIP("imap.pphosted.com", publicIP)
	res = mustDiscover(t, e2.d, "u@corp.example")
	if res.Source != "guess" || res.IMAP.Host != "imap.corp.example" {
		t.Fatalf("source %s host %s", res.Source, res.IMAP.Host)
	}
}

func TestFinalGuess(t *testing.T) {
	cases := []struct {
		name     string
		resolve  []string
		imapHost string
		smtpHost string
	}{
		{"nothing resolves", nil, "imap.nowhere.example", "smtp.nowhere.example"},
		{"imap and smtp resolve", []string{"imap.nowhere.example", "smtp.nowhere.example", "mail.nowhere.example"}, "imap.nowhere.example", "smtp.nowhere.example"},
		{"only mail. resolves", []string{"mail.nowhere.example"}, "mail.nowhere.example", "mail.nowhere.example"},
		{"imap. and mail. resolve", []string{"imap.nowhere.example", "mail.nowhere.example"}, "imap.nowhere.example", "mail.nowhere.example"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, false)
			for _, h := range c.resolve {
				e.r.setIP(h, publicIP)
			}
			res := mustDiscover(t, e.d, "u@nowhere.example")
			if res.Source != "guess" || res.Label != "IMAP" || !strings.Contains(res.Help, "guess") {
				t.Fatalf("got %s %s %q", res.Source, res.Label, res.Help)
			}
			checkServer(t, "imap", res.IMAP, c.imapHost, 993, provider.SecurityTLS)
			checkServer(t, "smtp", res.SMTP, c.smtpHost, 587, provider.SecurityStartTLS)
		})
	}
}

// ---- input validation ------------------------------------------------------

func TestInvalidEmail(t *testing.T) {
	d := New(Options{Resolver: newFakeResolver(), HTTPClient: &http.Client{Transport: failRT{t}}})
	for _, s := range []string{"", "   ", "foo", "@example.com", "a@", "a@b", "a b@example.com", "a@-x.com",
		"a@x..com", "a@exa mple.com", "<a@example.com>", "a@example.com/x", strings.Repeat("x", 65) + "@example.com",
		"a@" + strings.Repeat("x", 64) + ".com"} {
		_, err := d.Discover(context.Background(), s)
		if !errors.Is(err, ErrInvalidEmail) {
			t.Errorf("%q: err %v, want ErrInvalidEmail", s, err)
		}
	}
	// Valid edge cases.
	for _, s := range []string{" a@gmail.com ", "first.last+tag@gmail.com", "A@GMAIL.COM", "x@gmail.com."} {
		if _, err := d.Discover(context.Background(), s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
}

func TestIDNDomain(t *testing.T) {
	a, err := parseEmail("Jörg@Bücher.example")
	if err != nil {
		t.Fatal(err)
	}
	if a.domain != "xn--bcher-kva.example" || a.local != "Jörg" {
		t.Fatalf("got %+v", a)
	}
}

// ---- caching ---------------------------------------------------------------

func TestCaching(t *testing.T) {
	e := newEnv(t, false)
	e.web.xml("autoconfig.thunderbird.net/v1.1/example-isp.com", ispdbSSL)
	first := mustDiscover(t, e.d, "one@example-isp.com")
	hits, dns := e.web.hits.Load(), e.r.calls.Load()
	if hits == 0 || dns == 0 {
		t.Fatal("first lookup should use the network")
	}
	second := mustDiscover(t, e.d, "two@example-isp.com")
	if e.web.hits.Load() != hits || e.r.calls.Load() != dns {
		t.Fatalf("second lookup hit the network (http %d→%d, dns %d→%d)", hits, e.web.hits.Load(), dns, e.r.calls.Load())
	}
	if first.UsernameHint != "one" || second.UsernameHint != "two" || second.Email != "two@example-isp.com" {
		t.Fatalf("per-address fields not substituted: %q %q %q", first.UsernameHint, second.UsernameHint, second.Email)
	}
	// After the TTL the domain is looked up again.
	e.now = e.now.Add(2 * time.Hour)
	mustDiscover(t, e.d, "three@example-isp.com")
	if e.web.hits.Load() == hits {
		t.Fatal("expired entry should trigger a new lookup")
	}

	// Negative results (guesses) are cached too, for a shorter time.
	g := newEnv(t, false)
	mustDiscover(t, g.d, "a@unknown.example")
	dns = g.r.calls.Load()
	mustDiscover(t, g.d, "b@unknown.example")
	if g.r.calls.Load() != dns {
		t.Fatal("guess result should be cached")
	}
	g.now = g.now.Add(11 * time.Minute)
	mustDiscover(t, g.d, "c@unknown.example")
	if g.r.calls.Load() == dns {
		t.Fatal("guess result should expire after ~10 minutes")
	}
}

func TestCanceledContextNotCached(t *testing.T) {
	e := newEnv(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.d.Discover(ctx, "a@cancel.example"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want context.Canceled", err)
	}
	if _, ok := e.d.cached("cancel.example"); ok {
		t.Fatal("canceled lookup must not be cached")
	}
}

func TestCacheBounded(t *testing.T) {
	d := New(Options{Resolver: newFakeResolver()})
	for i := 0; i < maxCacheEntries+50; i++ {
		d.store(fmt.Sprintf("d%d.example", i), provider.DiscoverResult{}, time.Hour)
	}
	if len(d.cache) > maxCacheEntries {
		t.Fatalf("cache grew to %d", len(d.cache))
	}
}

// ---- SSRF guard ------------------------------------------------------------

func TestIsPublicAddr(t *testing.T) {
	cases := map[string]bool{
		"93.184.215.14": true, "8.8.8.8": true, "2606:4700::1111": true, "1.1.1.1": true,
		"127.0.0.1": false, "127.8.9.10": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "255.255.255.255": false,
		"224.0.0.1": false, "192.0.2.10": false, "198.51.100.1": false, "203.0.113.5": false, "198.18.0.1": false,
		"::1": false, "::": false, "fe80::1": false, "fd00::1": false, "fc00::1": false, "ff02::1": false,
		"::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false, "::ffff:8.8.8.8": true,
		"64:ff9b::7f00:1": false, "64:ff9b::808:808": true, "2002:7f00:1::": false, "2002:808:808::": true,
		"2001:db8::1": false,
	}
	for s, want := range cases {
		if got := isPublicAddr(netip.MustParseAddr(s)); got != want {
			t.Errorf("isPublicAddr(%s) = %v, want %v", s, got, want)
		}
	}
}

func TestSSRFGuardRefusesPrivateTargets(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.7", "169.254.169.254", "::1", "fd12::1", "192.168.0.10", "100.64.1.1"} {
		t.Run(ip, func(t *testing.T) {
			e := newEnv(t, false)
			// The ISPDB host (as seen by this discoverer's resolver) points
			// at an internal address: the request must never be sent.
			e.r.setIP("autoconfig.thunderbird.net", ip)
			e.web.xml("autoconfig.thunderbird.net/v1.1/victim.example", ispdbSSL)
			res := mustDiscover(t, e.d, "u@victim.example")
			if res.Source == "ispdb" {
				t.Fatal("request to a private address was not blocked")
			}
			if n := e.web.hits.Load(); n != 0 {
				t.Fatalf("%d requests reached the server", n)
			}
			if err := e.d.checkHost(context.Background(), "autoconfig.thunderbird.net"); !errors.Is(err, errBlocked) {
				t.Fatalf("checkHost: %v", err)
			}
			if err := e.d.checkHost(context.Background(), strings.Trim(ip, "[]")); !errors.Is(err, errBlocked) {
				t.Fatalf("checkHost(IP literal): %v", err)
			}
		})
	}
	t.Run("a mix of public and private addresses is refused", func(t *testing.T) {
		e := newEnv(t, false)
		e.r.setIP("rebind.example", publicIP, "127.0.0.1")
		if err := e.d.checkHost(context.Background(), "rebind.example"); !errors.Is(err, errBlocked) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("allowed with AllowPrivate", func(t *testing.T) {
		e := newEnv(t, true)
		e.r.setIP("autoconfig.thunderbird.net", "127.0.0.1")
		e.web.xml("autoconfig.thunderbird.net/v1.1/victim.example", ispdbSSL)
		res := mustDiscover(t, e.d, "u@victim.example")
		if res.Source != "ispdb" {
			t.Fatalf("source %s", res.Source)
		}
	})
}

func TestGuardedDialerChecksConnectedAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	ctx := context.Background()

	d := New(Options{Resolver: newFakeResolver()})
	_, err = d.guardedTransport().DialContext(ctx, "tcp", ln.Addr().String())
	if !errors.Is(err, errBlocked) {
		t.Fatalf("dial to loopback: %v, want errBlocked", err)
	}
	// Even a request whose host name passes the pre-check is refused at
	// connect time (DNS rebinding): "localhost" resolves to 127.0.0.1 via
	// the system resolver while the fake resolver claims a public address.
	r := newFakeResolver()
	r.setIP("localhost", publicIP)
	d2 := New(Options{Resolver: r})
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_, err = d2.get(ctx, "https://localhost:"+port+"/x")
	if err == nil || !errors.Is(err, errBlocked) {
		t.Fatalf("rebinding request: %v, want errBlocked", err)
	}

	dev := New(Options{Resolver: newFakeResolver(), AllowPrivate: true})
	c, err := dev.guardedTransport().DialContext(ctx, "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("AllowPrivate dial: %v", err)
	}
	c.Close()
}

func TestHTTPRestrictions(t *testing.T) {
	e := newEnv(t, false)
	e.webHost("redirect.example", "big.example", "loop.example")
	ctx := context.Background()

	if _, err := e.d.get(ctx, "http://redirect.example/x"); err == nil {
		t.Fatal("plain http must be refused")
	}

	e.web.handle("redirect.example/to-http", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://redirect.example/target", http.StatusFound)
	})
	if _, err := e.d.get(ctx, "https://redirect.example/to-http"); err == nil {
		t.Fatal("redirect to http must be refused")
	}

	e.web.handle("loop.example/r", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://loop.example/r", http.StatusFound)
	})
	if _, err := e.d.get(ctx, "https://loop.example/r"); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("redirect loop: %v", err)
	}

	e.web.handle("redirect.example/to-private", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://169.254.169.254/latest/meta-data", http.StatusFound)
	})
	if _, err := e.d.get(ctx, "https://redirect.example/to-private"); !errors.Is(err, errBlocked) {
		t.Fatalf("redirect to private address: %v", err)
	}

	e.web.handle("redirect.example/ok", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://big.example/small", http.StatusFound)
	})
	e.web.handle("big.example/small", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("fine")) })
	if b, err := e.d.get(ctx, "https://redirect.example/ok"); err != nil || string(b) != "fine" {
		t.Fatalf("https redirect: %q %v", b, err)
	}

	e.web.handle("big.example/huge", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxBodyBytes+10)))
	})
	if _, err := e.d.get(ctx, "https://big.example/huge"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversized body: %v", err)
	}
}

func TestSlowServerTimesOut(t *testing.T) {
	e := newEnv(t, false)
	e.d.opts.Timeout = 200 * time.Millisecond
	block := make(chan struct{})
	defer close(block)
	e.web.handle("autoconfig.thunderbird.net/v1.1/slow.example", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	})
	start := time.Now()
	res := mustDiscover(t, e.d, "u@slow.example")
	if res.Source != "guess" {
		t.Fatalf("source %s", res.Source)
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("discovery took %s", el)
	}
}

// ---- package-level function ------------------------------------------------

func TestPackageDiscover(t *testing.T) {
	res, err := Discover(context.Background(), "someone@gmail.com")
	if err != nil || res.Kind != provider.KindGmail || res.Email != "someone@gmail.com" {
		t.Fatalf("got %+v %v", res, err)
	}
	if _, err := Discover(context.Background(), "nope"); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("err %v", err)
	}
}

func TestRegistrableDomain(t *testing.T) {
	for in, want := range map[string]string{
		"mx1.hoster.net": "hoster.net", "mx00.ionos.co.uk": "ionos.co.uk", "a.b.example.com.au": "example.com.au",
		"hoster.net": "hoster.net", "localhost": "", "mx.example.de": "example.de",
	} {
		if got := registrableDomain(in); got != want {
			t.Errorf("registrableDomain(%s) = %q, want %q", in, got, want)
		}
	}
}
