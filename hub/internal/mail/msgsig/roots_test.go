package msgsig

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"testing"
	"time"
)

// A real email authority (Actalis, "Client Authentication CA G3") must be
// trusted on every system: Apple's web server rules refuse it.
func TestEmailAuthorityTrusted(t *testing.T) {
	b, err := os.ReadFile("testdata/actalis-client-g3.pem")
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode(b)
	c, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	opts := x509.VerifyOptions{CurrentTime: time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}
	if err := verifyChain(c, opts); err != nil {
		t.Fatalf("not trusted: %v", err)
	}
	opts.Roots = x509.NewCertPool()
	if err := verifyChain(c, opts); err == nil {
		t.Fatal("trusted without a root")
	}
}
