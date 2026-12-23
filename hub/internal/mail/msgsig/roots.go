package msgsig

import (
	"crypto/x509"
	_ "embed"
	"sync"
)

// emailRootsPEM are the authorities Mozilla trusts for email. To update:
// https://ccadb.my.salesforce-sites.com/mozilla/IncludedRootsPEMTxt?TrustBitsInclude=Email
//
//go:embed email-roots.pem
var emailRootsPEM []byte

// emailRoots is that list as a pool.
var emailRoots = sync.OnceValue(func() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(emailRootsPEM)
	return pool
})

// verifyChain checks that cert comes from an authority trusted for email.
//
// The system's own list alone does not do: on Apple devices Go asks the
// system with the rules for web servers, which refuse every email
// certificate, and a Linux list holds authorities for the web only. It stays
// as the second try, for authorities a company installed itself.
func verifyChain(cert *x509.Certificate, opts x509.VerifyOptions) error {
	if opts.Roots != nil {
		_, err := cert.Verify(opts)
		return err
	}
	opts.Roots = emailRoots()
	_, err := cert.Verify(opts)
	if err == nil {
		return nil
	}
	sys, sysErr := x509.SystemCertPool()
	if sysErr != nil {
		return err
	}
	opts.Roots = sys
	_, err = cert.Verify(opts)
	return err
}
