package smimesign_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"

	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/compose/smimesign"
	"postern/hub/internal/mail/msgsig"
)

func p12(t *testing.T, email string, until time.Time, password string) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Ana Test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: until, EmailAddresses: []string{email},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageEmailProtection},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	out, err := pkcs12.Modern.Encode(key, cert, nil, password)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestLoadErrors(t *testing.T) {
	now := time.Now()
	if _, _, err := smimesign.Load(p12(t, "ana@example.com", now.Add(time.Hour), "pw"), "nope", now); !errors.Is(err, smimesign.ErrPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, _, err := smimesign.Load([]byte("hello"), "pw", now); !errors.Is(err, smimesign.ErrFile) {
		t.Fatalf("not a file: %v", err)
	}
	if _, _, err := smimesign.Load(p12(t, "ana@example.com", now.Add(-time.Minute), "pw"), "pw", now); !errors.Is(err, smimesign.ErrExpired) {
		t.Fatalf("expired: %v", err)
	}
}

func TestSignedMessageVerifies(t *testing.T) {
	now := time.Now()
	identity, info, err := smimesign.Load(p12(t, "Ana@example.com", now.Add(time.Hour), "pw"), "pw", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Emails) != 1 || info.Emails[0] != "ana@example.com" || info.Name != "Ana Test" {
		t.Fatalf("info: %+v", info)
	}
	raw, err := mimebuild.Build(&mimebuild.Message{
		From: mimebuild.Address{Name: "Ana", Email: "ana@example.com"}, To: []mimebuild.Address{{Email: "bo@example.com"}},
		Subject: "Grüße", Date: now, MessageID: "a@example.com",
		HTML: "<p>Schöne Grüße — " + strings.Repeat("long ", 60) + "</p>", Text: "Schöne Grüße\n\ntrailing  \n",
		Attachments: []mimebuild.Part{{Filename: "a.bin", ContentType: "application/octet-stream", Data: []byte{0, 1, 2, 255}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := smimesign.Sign(raw, identity, "")
	if err != nil {
		t.Fatal(err)
	}
	s := string(signed)
	head, _, _ := strings.Cut(s, "\r\n\r\n")
	if !strings.Contains(head, "multipart/signed") || !strings.Contains(head, "Subject:") || strings.Count(head, "Content-Type:") != 1 {
		t.Fatalf("outer headers:\n%s", head)
	}
	// A self-made certificate is "untrusted"; anything else would mean the bytes don't verify.
	res := msgsig.Verify(signed, msgsig.Options{From: "ana@example.com", Now: now})
	if res == nil || res.Kind != "smime" || res.Status != msgsig.Untrusted {
		t.Fatalf("verify: %+v", res)
	}
	broken := msgsig.Verify([]byte(strings.Replace(s, "long long", "long wrong", 1)), msgsig.Options{From: "ana@example.com", Now: now})
	if broken == nil || broken.Status != msgsig.Invalid {
		t.Fatalf("tampered: %+v", broken)
	}
}
