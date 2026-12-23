package bimi

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"time"
)

const logo = `<svg xmlns="http://www.w3.org/2000/svg" version="1.2" baseProfile="tiny-ps" viewBox="0 0 10 10"><title>Acme</title><rect width="10" height="10" fill="#c00"/></svg>`

func TestParse(t *testing.T) {
	r, ok := ParseRecord("v=BIMI1; l=https://acme.example/logo.svg; a=https://acme.example/vmc.pem")
	if !ok || r.Logo != "https://acme.example/logo.svg" || r.VMC != "https://acme.example/vmc.pem" {
		t.Fatalf("%+v %v", r, ok)
	}
	if r, _ := ParseRecord("v=BIMI1; l=http://acme.example/logo.svg"); r.Logo != "" {
		t.Fatal("http logo accepted")
	}
	for txt, want := range map[string]bool{
		"v=DMARC1; p=reject": true, "v=DMARC1; p=quarantine; pct=100": true, "v=DMARC1; p=none": false,
		"v=DMARC1; p=reject; pct=50": false, "v=DMARC1; p=reject; sp=none": false, "p=reject": false,
	} {
		if DMARCEnforced(txt) != want {
			t.Errorf("%q", txt)
		}
	}
}

func TestCleanSVG(t *testing.T) {
	if _, err := CleanSVG([]byte(logo)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`<svg><script>alert(1)</script></svg>`, `<svg onload="x()"></svg>`, `<svg><image href="https://t.example/p.png"/></svg>`,
		`<svg><rect style="fill:url(https://t.example/x)"/></svg>`, `<html>no</html>`,
	} {
		if _, err := CleanSVG([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestResolve(t *testing.T) {
	dns := map[string][]string{
		"_dmarc.acme.example":        {"v=DMARC1; p=reject"},
		"default._bimi.acme.example": {"v=BIMI1; l=https://acme.example/logo.svg"},
		"_dmarc.lax.example":         {"v=DMARC1; p=none"},
		"default._bimi.lax.example":  {"v=BIMI1; l=https://lax.example/logo.svg"},
	}
	l := Lookup{
		TXT: func(_ context.Context, n string) ([]string, error) {
			if v, ok := dns[n]; ok {
				return v, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: n, IsNotFound: true}
		},
		Fetch: func(_ context.Context, u string, _ int64) ([]byte, error) { return []byte(logo), nil },
		Now:   time.Now,
	}
	r, err := l.Resolve(context.Background(), "news.acme.example", "acme.example")
	if err != nil || len(r.SVG) == 0 || r.Verified {
		t.Fatalf("%v %+v", err, r)
	}
	if r, _ := l.Resolve(context.Background(), "lax.example", "lax.example"); r.SVG != nil {
		t.Fatal("logo without an enforcing DMARC policy")
	}
}

// A lookup that fails for now is an error, so a known logo is kept.
func TestResolveUnreachable(t *testing.T) {
	down := errors.New("no network")
	l := Lookup{
		TXT:   func(context.Context, string) ([]string, error) { return nil, down },
		Fetch: func(context.Context, string, int64) ([]byte, error) { return nil, down },
		Now:   time.Now,
	}
	if _, err := l.Resolve(context.Background(), "acme.example", "acme.example"); err == nil {
		t.Fatal("no error without DNS")
	}
	l.TXT = func(_ context.Context, n string) ([]string, error) {
		if n == "_dmarc.acme.example" {
			return []string{"v=DMARC1; p=reject"}, nil
		}
		return []string{"v=BIMI1; l=https://acme.example/logo.svg; a=https://acme.example/vmc.pem"}, nil
	}
	l.Fetch = func(_ context.Context, u string, _ int64) ([]byte, error) {
		if u == "https://acme.example/logo.svg" {
			return []byte(logo), nil
		}
		return nil, down
	}
	if r, err := l.Resolve(context.Background(), "acme.example", "acme.example"); err == nil || r.Verified || len(r.SVG) == 0 {
		t.Fatalf("%v %+v", err, r)
	}
}

// Amazon's published certificate, checked against the built-in issuers.
func TestVerifyVMC(t *testing.T) {
	chain, err := os.ReadFile("testdata/amazon.de.pem")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	if svg, err := VerifyVMC(chain, "amazon.de", at); err != nil || len(svg) == 0 {
		t.Fatalf("%v, %d bytes", err, len(svg))
	}
	if _, err := VerifyVMC(chain, "amaz0n.example", at); err == nil {
		t.Fatal("accepted for another domain")
	}
}
