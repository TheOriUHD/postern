package clientmode

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	pkcs12 "software.sslmate.com/src/go-pkcs12"

	"postern/hub/internal/app"
	"postern/hub/internal/config"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/msgsig"
	"postern/hub/internal/providers/devmail"
)

// TestIntegrationSMIMEDeviceSignsWithHubDown: a certificate added on the Hub reaches the
// device, which then signs what it sends itself, also after the Hub has gone away.
func TestIntegrationSMIMEDeviceSignsWithHubDown(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dst := devmail.NewStore()
	devmail.Seed(dst, devmail.SeedOptions{PerAccount: 1})
	iln, isrv, err := devmail.ServeIMAP(dst, "127.0.0.1:0", devmail.IMAPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer isrv.Close()
	sln, ssrv, err := devmail.ServeSMTP(dst, "127.0.0.1:0", devmail.SMTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer ssrv.Close()
	port := func(l net.Listener) int {
		_, p, _ := net.SplitHostPort(l.Addr().String())
		n, _ := strconv.Atoi(p)
		return n
	}
	cfg, _, err := config.Load([]string{"--data-dir", t.TempDir(), "--dev", "--log-level", "error"})
	if err != nil {
		t.Fatal(err)
	}
	h, err := app.Build(ctx, cfg, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, fn := range []func(context.Context) error{h.Platform.Run, h.Mail.Run} {
		wg.Add(1)
		go func(fn func(context.Context) error) { defer wg.Done(); _ = fn(ctx) }(fn)
	}
	hubSrv := httptest.NewServer(h.Server.Handler())
	defer func() { hubSrv.CloseClientConnections(); hubSrv.Close(); cancel(); wg.Wait(); h.Close() }()
	hub := hubAPI{t: t, base: hubSrv.URL}
	var auth struct{ Token string }
	hub.must("POST", "/api/v1/setup", map[string]any{"hubName": "H", "name": "Pat", "email": "pat@example.test",
		"password": "correct-horse-battery-staple", "client": "ios", "deviceName": "Setup"}, &auth)
	hub.token = auth.Token
	me, other := devmail.DefaultAccounts[0], devmail.DefaultAccounts[1]
	hub.must("POST", "/api/v1/mailboxes", map[string]any{"kind": "password", "email": me, "displayName": "You",
		"username": me, "password": devmail.DefaultPassword,
		"imap": map[string]any{"host": "127.0.0.1", "port": port(iln), "security": "none"},
		"smtp": map[string]any{"host": "127.0.0.1", "port": port(sln), "security": "none"}}, nil)
	var login struct{ Token string }
	hub.must("POST", "/api/v1/auth/login", map[string]any{"email": "pat@example.test", "password": "correct-horse-battery-staple",
		"client": "ios", "deviceName": "Phone"}, &login)
	e, err := Start(ctx, Options{HubURL: hubSrv.URL, HubToken: login.Token, DataDir: t.TempDir(), Log: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.cancel(); <-e.Done() }()
	select {
	case <-e.Synced():
	case <-time.After(20 * time.Second):
		t.Fatal("engine did not sync from the Hub")
	}
	eng := hubAPI{t: t, base: e.URL(), token: e.Token()}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Pat"}, EmailAddresses: []string{me},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	p12, err := pkcs12.Modern.Encode(key, cert, nil, "pw")
	if err != nil {
		t.Fatal(err)
	}
	// Added on another device: straight to the Hub.
	hub.must("POST", "/api/v1/smime", map[string]any{"data": base64.StdEncoding.EncodeToString(p12), "password": "pw"}, nil)

	var idents struct {
		Identities []struct{ ID, Email string }
	}
	eng.must("GET", "/api/v1/identities", nil, &idents)
	idn := idents.Identities[0].ID

	send := func() {
		t.Helper()
		subject := "Cert " + ids.Token(4)
		did := ids.New(ids.Draft)
		eng.must("POST", "/api/v1/drafts", map[string]any{"id": did, "identityId": idn, "to": []any{map[string]any{"email": other}},
			"cc": []any{}, "bcc": []any{}, "subject": subject, "html": "<p>Héllo</p>", "attachmentIds": []any{}}, nil)
		eng.must("POST", "/api/v1/drafts/"+did+"/send", map[string]any{"undoSeconds": 0}, nil)
		waitFor(t, "delivered", 40*time.Second, func() bool {
			mb, err := dst.User(other).Mailbox("INBOX")
			if err != nil {
				return false
			}
			for _, m := range mb.Messages() {
				if m.Subject == subject {
					raw, _ := mb.Raw(imap.UID(m.UID))
					r := msgsig.Verify(raw, msgsig.Options{From: me, Now: time.Now()})
					if r == nil || r.Status != msgsig.Untrusted {
						t.Fatalf("signature: %+v\n%.2000s", r, raw)
					}
					return true
				}
			}
			return false
		})
	}
	send()
	hubSrv.CloseClientConnections()
	hubSrv.Listener.Close()
	var list struct {
		Certificates []struct{ Emails []string }
	}
	eng.must("GET", "/api/v1/smime", nil, &list)
	if len(list.Certificates) != 1 {
		t.Fatalf("the device doesn't list its copy with the Hub down: %+v", list)
	}
	send()
}
