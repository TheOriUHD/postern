// Package bimi looks up a sender domain's brand logo (BIMI, Brand Indicators
// for Message Identification): the "default._bimi" TXT record names an SVG
// Tiny PS logo (l=) and optionally a Verified Mark Certificate (a=). A logo is
// only shown for a domain whose DMARC policy enforces (quarantine or reject),
// and only on mail that passed DMARC (the caller checks that per message). A
// logo backed by a valid VMC is "verified".
package bimi

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"embed"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// MaxSVG is the largest logo accepted (BIMI asks for 32 KB).
const MaxSVG = 32 << 10

// Record is a parsed BIMI TXT record.
type Record struct {
	Logo string // l=, an https URL ("" when the domain declined BIMI)
	VMC  string // a=, an https URL of a PEM certificate chain
}

// ParseRecord reads "v=BIMI1; l=https://…/logo.svg; a=https://…/vmc.pem".
func ParseRecord(txt string) (Record, bool) {
	var r Record
	ok := false
	for _, part := range strings.Split(txt, ";") {
		k, v, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "v":
			ok = strings.EqualFold(v, "BIMI1")
		case "l":
			r.Logo = firstHTTPS(v)
		case "a":
			r.VMC = firstHTTPS(v)
		}
	}
	return r, ok
}

func firstHTTPS(v string) string {
	v = strings.TrimSpace(strings.Split(v, ",")[0])
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return u.String()
}

// DMARCEnforced reports whether a DMARC record ("v=DMARC1; p=reject; …")
// quarantines or rejects all failing mail, as BIMI requires.
func DMARCEnforced(txt string) bool {
	tags := map[string]string{}
	for _, part := range strings.Split(txt, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok {
			tags[strings.ToLower(strings.TrimSpace(k))] = strings.ToLower(strings.TrimSpace(v))
		}
	}
	if tags["v"] != "dmarc1" {
		return false
	}
	if p := tags["p"]; p != "quarantine" && p != "reject" {
		return false
	}
	if sp, ok := tags["sp"]; ok && sp == "none" {
		return false
	}
	return tags["pct"] == "" || tags["pct"] == "100"
}

var (
	reSVGOpen  = regexp.MustCompile(`(?is)<svg[\s>]`)
	reBadSVG   = regexp.MustCompile(`(?is)<\s*(script|foreignobject|iframe|object|embed|image|use|a)[\s>/]|\bon[a-z]+\s*=|javascript:|data:text|<!entity|xlink:href\s*=\s*["']?\s*(https?:|//)|\bhref\s*=\s*["']?\s*(https?:|//)|url\(\s*["']?\s*(https?:|//)`)
	reGzipMark = []byte{0x1f, 0x8b}
)

// CleanSVG returns the logo when it is a small, self-contained SVG: no
// scripts, event handlers, links, external references or embedded documents
// (SVG Tiny PS allows none of them). Gzipped logos (.svgz) are unpacked.
func CleanSVG(b []byte) ([]byte, error) {
	if bytes.HasPrefix(b, reGzipMark) {
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		b, err = io.ReadAll(io.LimitReader(zr, MaxSVG+1))
		if err != nil {
			return nil, err
		}
	}
	if len(b) == 0 || len(b) > MaxSVG {
		return nil, errors.New("bimi: logo missing or too large")
	}
	if !reSVGOpen.Match(b) {
		return nil, errors.New("bimi: not an SVG")
	}
	if reBadSVG.Match(b) {
		return nil, errors.New("bimi: the SVG has active or external content")
	}
	return bytes.TrimSpace(b), nil
}

// oidBIMI is the Extended Key Usage of Verified Mark Certificates.
var oidBIMI = []int{1, 3, 6, 1, 5, 5, 7, 3, 31}

//go:embed roots
var rootsFS embed.FS

// vmcRoots are the roots that issue Verified Mark Certificates (they are not
// in operating-system trust stores). PEM files in roots/; empty means no
// logo can be verified, only shown.
func vmcRoots() *x509.CertPool {
	pool := x509.NewCertPool()
	entries, _ := rootsFS.ReadDir("roots")
	for _, e := range entries {
		if b, err := rootsFS.ReadFile("roots/" + e.Name()); err == nil {
			pool.AppendCertsFromPEM(b)
		}
	}
	return pool
}

// VerifyVMC checks a PEM chain for domain at time now: it chains to a VMC
// root, the leaf is a mark certificate (EKU id-kp-BrandIndicatorforMessageIdentification)
// for domain, and it carries the logo. It returns the logo from the
// certificate, which is what may be shown with the check mark.
func VerifyVMC(chainPEM []byte, domain string, now time.Time) ([]byte, error) {
	var certs []*x509.Certificate
	for rest := chainPEM; ; {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			break
		}
		if blk.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(blk.Bytes)
		if err != nil {
			return nil, err
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return nil, errors.New("bimi: no certificate")
	}
	leaf := certs[0]
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: vmcRoots(), Intermediates: inter, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		return nil, err
	}
	hasEKU := false
	for _, u := range leaf.UnknownExtKeyUsage {
		if u.Equal(oidBIMI) {
			hasEKU = true
		}
	}
	if !hasEKU {
		return nil, errors.New("bimi: not a mark certificate")
	}
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	named := false
	for _, n := range leaf.DNSNames {
		n = strings.ToLower(strings.TrimSuffix(n, "."))
		if n == domain || strings.HasSuffix(n, "._bimi."+domain) {
			named = true
		}
	}
	if !named {
		return nil, errors.New("bimi: certificate for another domain")
	}
	logo := logotype(leaf.Raw)
	if logo == nil {
		return nil, errors.New("bimi: certificate without a logo")
	}
	return CleanSVG(logo)
}

// logotype finds the logo a VMC embeds (RFC 3709 logotype extension, a
// data: URL of a gzipped SVG) in the certificate's DER bytes.
func logotype(der []byte) []byte {
	const mark = "data:image/svg+xml;base64,"
	i := bytes.Index(der, []byte(mark))
	if i < 0 {
		return nil
	}
	// The URL is an IA5String (tag 0x16); its length says where the logo ends
	// (the bytes that follow can look like more base64).
	n := 0
	switch {
	case i >= 4 && der[i-4] == 0x16 && der[i-3] == 0x82:
		n = int(der[i-2])<<8 | int(der[i-1])
	case i >= 3 && der[i-3] == 0x16 && der[i-2] == 0x81:
		n = int(der[i-1])
	case i >= 2 && der[i-2] == 0x16 && der[i-1] < 0x80:
		n = int(der[i-1])
	}
	if n < len(mark) || i+n > len(der) {
		return nil
	}
	out, err := base64.StdEncoding.DecodeString(string(der[i+len(mark) : i+n]))
	if err != nil {
		return nil
	}
	return out
}

// Lookup is the network side of a BIMI lookup (DNS and HTTPS), injectable
// for tests.
type Lookup struct {
	TXT   func(ctx context.Context, name string) ([]string, error)
	Fetch func(ctx context.Context, url string, max int64) ([]byte, error)
	Now   func() time.Time
}

// Result is what a domain has: a logo ("" none) and whether it is verified.
type Result struct {
	SVG      []byte
	Verified bool
}

// Resolve looks up the BIMI logo of a sender domain (its organisational
// domain is tried when the domain itself has no record). An error means the
// answer is incomplete (no network, a server that did not answer): what was
// known before still counts.
func (l Lookup) Resolve(ctx context.Context, domain, orgDomain string) (Result, error) {
	var res Result
	policy := false
	var down error // a lookup that failed for now, not a missing record
	for _, d := range uniq(domain, orgDomain) {
		if txts, err := l.TXT(ctx, "_dmarc."+d); err == nil {
			for _, t := range txts {
				if strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), "v=dmarc1") {
					policy = DMARCEnforced(t)
					goto checked
				}
			}
		} else if !noRecord(err) {
			down = err
		}
	}
checked:
	if !policy {
		return res, down
	}
	var rec Record
	found := false
	for _, d := range uniq(domain, orgDomain) {
		txts, err := l.TXT(ctx, "default._bimi."+d)
		if err != nil {
			if !noRecord(err) {
				down = err
			}
			continue
		}
		for _, t := range txts {
			if r, ok := ParseRecord(t); ok {
				rec, found = r, true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return res, down
	}
	if rec.Logo == "" {
		return res, nil
	}
	var noCert error
	if rec.VMC != "" {
		chain, err := l.Fetch(ctx, rec.VMC, 64<<10)
		noCert = err
		if err == nil {
			if svg, err := VerifyVMC(chain, domain, l.Now()); err == nil {
				return Result{SVG: svg, Verified: true}, nil
			} else if orgDomain != domain {
				if svg, err := VerifyVMC(chain, orgDomain, l.Now()); err == nil {
					return Result{SVG: svg, Verified: true}, nil
				}
			}
		}
	}
	b, err := l.Fetch(ctx, rec.Logo, MaxSVG*4)
	if err != nil {
		return res, err
	}
	svg, err := CleanSVG(b)
	if err != nil {
		return res, nil // a bad logo is no logo
	}
	return Result{SVG: svg}, noCert
}

// noRecord reports whether a DNS error says the name has no such record.
func noRecord(err error) bool {
	var d *net.DNSError
	return errors.As(err, &d) && d.IsNotFound
}

func uniq(a, b string) []string {
	if b == "" || a == b {
		return []string{a}
	}
	return []string{a, b}
}
