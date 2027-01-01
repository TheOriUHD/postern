package mail

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/i18n"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/imap"
)

// server listens on the loopback address and runs handle for every connection.
func connectServer(t *testing.T, handle func(net.Conn)) *provider.ServerConfig {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); handle(c) }()
		}
	}()
	return &provider.ServerConfig{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Security: provider.SecurityNone}
}

// fakeIMAP greets and answers LOGIN with reply ("OK" signs in).
func fakeIMAP(reply string) func(net.Conn) {
	return func(c net.Conn) {
		c.Write([]byte("* OK [CAPABILITY IMAP4rev1 AUTH=PLAIN SASL-IR] ready\r\n"))
		r := bufio.NewScanner(c)
		for r.Scan() {
			f := strings.Fields(r.Text())
			if len(f) < 2 {
				continue
			}
			switch strings.ToUpper(f[1]) {
			case "LOGIN", "AUTHENTICATE":
				c.Write([]byte(f[0] + " " + reply + "\r\n"))
			case "LIST":
				c.Write([]byte("* LIST () \"/\" INBOX\r\n" + f[0] + " OK\r\n"))
			case "STARTTLS":
				c.Write([]byte(f[0] + " NO STARTTLS not supported\r\n"))
			default:
				c.Write([]byte(f[0] + " OK\r\n"))
			}
		}
	}
}

func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "other.example"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"other.example"}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
}

func TestConnectMessages(t *testing.T) {
	good := func() *provider.ServerConfig { return connectServer(t, fakeIMAP("OK done")) }
	closed := func() *provider.ServerConfig {
		l, _ := net.Listen("tcp", "127.0.0.1:0")
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		return &provider.ServerConfig{Host: "127.0.0.1", Port: port, Security: provider.SecurityNone}
	}
	no := func(reply string) *provider.ServerConfig { return connectServer(t, fakeIMAP(reply)) }
	with := func(c *provider.ServerConfig, s provider.Security) *provider.ServerConfig { c.Security = s; return c }
	cert := selfSigned(t)
	tlsServer := connectServer(t, func(c net.Conn) {
		tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}}).Handshake()
	})
	tlsServer.Security = provider.SecurityTLS
	missing := &provider.ServerConfig{Host: "imap.nothing-here.invalid", Port: 993, Security: provider.SecurityTLS}

	cases := []struct {
		name     string
		in, out  *provider.ServerConfig
		code     string
		contains string
	}{
		{"name not found", missing, nil, "provider_error", "incoming mail server imap.nothing-here.invalid was not found"},
		{"refused", closed(), nil, "provider_error", "incoming mail server 127.0.0.1 refused the connection on port"},
		{"outgoing refused", good(), closed(), "provider_error", "outgoing mail server 127.0.0.1 refused"},
		{"certificate", tlsServer, nil, "provider_error", "certificate of the incoming mail server"},
		{"no TLS", with(good(), provider.SecurityTLS), nil, "provider_error", "doesn't use TLS on port"},
		{"no STARTTLS", with(no("OK"), provider.SecurityStartTLS), nil, "provider_error", "doesn't offer STARTTLS"},
		{"wrong password", no("NO [AUTHENTICATIONFAILED] nope"), nil, "auth_failed", "incoming mail server 127.0.0.1 rejected the sign-in"},
		{"app password", no("NO [ALERT] Application-specific password required: https://example.com (Failure)"), nil, "auth_failed", "needs an app password"},
		{"IMAP off", no("NO [ALERT] Your account is not enabled for IMAP use. (Failure)"), nil, "auth_failed", "IMAP access is switched off"},
		{"busy", no("NO [UNAVAILABLE] Temporary authentication failure"), nil, "provider_error", "is busy"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := provider.Config{Kind: provider.KindIMAP, Email: "a@example.com", IMAP: c.in, SMTP: c.out,
				Creds: provider.Credentials{Username: "a@example.com", Password: "secret"}}
			a, err := imap.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err = a.Check(ctx)
			if err == nil {
				t.Fatal("the check succeeded")
			}
			code, msg := connectMessage(err, cfg, "")
			if code != c.code || !strings.Contains(msg, c.contains) {
				t.Errorf("%s %q\nfrom %v", code, msg, err)
			}
			if de := i18n.Translate(i18n.DE, msg); de == msg {
				t.Errorf("no German for %q", msg)
			}
			for _, raw := range []string{"imap:", "smtp:", "dial tcp", "x509", "tls:"} {
				if strings.Contains(msg, raw) {
					t.Errorf("technical text in %q", msg)
				}
			}
		})
	}
}

func TestEverySentenceHasGerman(t *testing.T) {
	var all []string
	for _, s := range connectSentences {
		for _, f := range s {
			all = append(all, strings.NewReplacer("%s", "mail.example.com", "%d", "993").Replace(f))
		}
	}
	for _, h := range []string{"imap.gmail.com", "imap.mail.me.com", "imap.mail.yahoo.com", "imap.aol.com", "outlook.office365.com", "imap.web.de", "imap.gmx.net"} {
		all = append(all, providerSteps(h))
	}
	all = append(all, msgSignInNoServer, msgNoServer, msgIMAPOff, msgAppPassword)
	for what := range providerFailures {
		all = append(all, providerErr(errors.New("imap: boom"), what).Error())
	}
	for _, s := range all {
		s = strings.TrimPrefix(s, "provider_error: ")
		if i := strings.Index(s, ": imap: boom"); i >= 0 {
			s = s[:i]
		}
		if de := i18n.Translate(i18n.DE, s); de == s {
			t.Errorf("no German for %q", s)
		}
	}
}
