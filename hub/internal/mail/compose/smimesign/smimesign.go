// Package smimesign reads a PKCS#12 certificate file and signs built messages with
// S/MIME (multipart/signed, detached signature). See docs/dev/SMIME.md.
package smimesign

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/smallstep/pkcs7"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// Identity is a certificate with its private key.
type Identity struct {
	Key   []byte   `json:"key"`   // PKCS#8
	Cert  []byte   `json:"cert"`  // DER
	Chain [][]byte `json:"chain"` // DER, the issuers
}

// Info is what may be shown about a certificate.
type Info struct {
	Emails      []string
	Name        string
	Issuer      string
	NotBefore   time.Time
	NotAfter    time.Time
	Fingerprint string
}

// Errors are worded for the person who picked the file.
var (
	ErrPassword = errors.New("That password doesn't open this certificate file.")
	ErrFile     = errors.New("This isn't a certificate file Postern can read. Choose the .p12 or .pfx file that contains your private key.")
	ErrNoEmail  = errors.New("This certificate has no email address, so it can't sign mail.")
	ErrUsage    = errors.New("This certificate isn't meant for signing email.")
	ErrExpired  = errors.New("This certificate has expired.")
)

var oidEmail = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 1}

// Load opens a .p12 / .pfx file.
func Load(data []byte, password string, now time.Time) (*Identity, Info, error) {
	key, cert, chain, err := decode(data, password)
	if trimmed := strings.TrimSpace(password); errors.Is(err, pkcs12.ErrIncorrectPassword) && trimmed != password {
		key, cert, chain, err = decode(data, trimmed) // pasted with a space or line break
	}
	if errors.Is(err, pkcs12.ErrIncorrectPassword) {
		return nil, Info{}, ErrPassword
	}
	if err != nil {
		return nil, Info{}, ErrFile
	}
	// Some exporters list an issuer first: take the certificate that belongs to the key.
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, Info{}, ErrFile
	}
	switch signer.(type) {
	case *rsa.PrivateKey, *ecdsa.PrivateKey:
	default:
		return nil, Info{}, ErrUsage
	}
	pub, ok := signer.Public().(interface{ Equal(crypto.PublicKey) bool })
	if !ok {
		return nil, Info{}, ErrFile
	}
	all := append([]*x509.Certificate{cert}, chain...)
	i := slices.IndexFunc(all, func(c *x509.Certificate) bool { return pub.Equal(c.PublicKey) })
	if i < 0 {
		return nil, Info{}, ErrFile
	}
	cert, chain = all[i], slices.Delete(slices.Clone(all), i, i+1)

	info := describe(cert)
	if len(info.Emails) == 0 {
		return nil, Info{}, ErrNoEmail
	}
	if !canSignMail(cert) {
		return nil, Info{}, ErrUsage
	}
	if now.After(cert.NotAfter) {
		return nil, Info{}, ErrExpired
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, Info{}, ErrFile
	}
	id := &Identity{Key: der, Cert: cert.Raw, Chain: [][]byte{}}
	for _, c := range chain {
		id.Chain = append(id.Chain, c.Raw)
	}
	return id, info, nil
}

func decode(data []byte, password string) (any, *x509.Certificate, []*x509.Certificate, error) {
	key, cert, chain, err := pkcs12.DecodeChain(data, password)
	if err == nil || errors.Is(err, pkcs12.ErrIncorrectPassword) {
		return key, cert, chain, err
	}
	der, berErr := berToDER(data, password)
	if errors.Is(berErr, ErrPassword) {
		return nil, nil, nil, pkcs12.ErrIncorrectPassword
	}
	if berErr != nil {
		return nil, nil, nil, err
	}
	return pkcs12.DecodeChain(der, password)
}

func describe(c *x509.Certificate) Info {
	var emails []string
	add := func(e string) {
		e = strings.ToLower(strings.TrimSpace(e))
		if strings.Contains(e, "@") && !strings.ContainsAny(e, " \r\n") && !slices.Contains(emails, e) {
			emails = append(emails, e)
		}
	}
	for _, e := range c.EmailAddresses {
		add(e)
	}
	for _, n := range c.Subject.Names {
		if n.Type.Equal(oidEmail) {
			if s, ok := n.Value.(string); ok {
				add(s)
			}
		}
	}
	name := c.Subject.CommonName
	if name == "" && len(emails) > 0 {
		name = emails[0]
	}
	issuer := c.Issuer.CommonName
	if issuer == "" && len(c.Issuer.Organization) > 0 {
		issuer = c.Issuer.Organization[0]
	}
	sum := sha256.Sum256(c.Raw)
	return Info{Emails: emails, Name: name, Issuer: issuer, NotBefore: c.NotBefore, NotAfter: c.NotAfter, Fingerprint: hex.EncodeToString(sum[:])}
}

func canSignMail(c *x509.Certificate) bool {
	if c.KeyUsage != 0 && c.KeyUsage&(x509.KeyUsageDigitalSignature|x509.KeyUsageContentCommitment) == 0 {
		return false
	}
	if len(c.ExtKeyUsage) == 0 && len(c.UnknownExtKeyUsage) == 0 {
		return true
	}
	return slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageEmailProtection) || slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageAny)
}

// Sign wraps a message (RFC 5322, CRLF) into multipart/signed. The Content-* headers move
// into the signed part; the others stay on the message.
func Sign(raw []byte, id *Identity, boundary string) ([]byte, error) {
	head, body, ok := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !ok {
		return nil, errors.New("smime: message has no body")
	}
	var outer, inner bytes.Buffer
	dst := &outer
	for _, line := range strings.Split(string(head), "\r\n") {
		// A folded line stays with its header.
		if line != "" && line[0] != ' ' && line[0] != '\t' {
			dst = &outer
			if strings.HasPrefix(strings.ToLower(line), "content-") {
				dst = &inner
			}
		}
		dst.WriteString(line + "\r\n")
	}
	inner.WriteString("\r\n")
	inner.Write(body)

	key, err := x509.ParsePKCS8PrivateKey(id.Key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(id.Cert)
	if err != nil {
		return nil, err
	}
	chain := []*x509.Certificate{}
	for _, der := range id.Chain {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, err
		}
		chain = append(chain, c)
	}
	sd, err := pkcs7.NewSignedData(inner.Bytes())
	if err != nil {
		return nil, err
	}
	sd.SetDigestAlgorithm(pkcs7.OIDDigestAlgorithmSHA256)
	if err := sd.AddSigner(cert, key, pkcs7.SignerInfoConfig{}); err != nil {
		return nil, err
	}
	for _, c := range chain {
		sd.AddCertificate(c)
	}
	sd.Detach()
	sig, err := sd.Finish()
	if err != nil {
		return nil, err
	}

	if boundary == "" {
		var b [18]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, err
		}
		boundary = "sig-" + hex.EncodeToString(b[:])
	}
	out := &outer
	out.WriteString("Content-Type: multipart/signed; protocol=\"application/pkcs7-signature\";\r\n micalg=sha-256; boundary=\"" + boundary + "\"\r\n\r\n")
	out.WriteString("--" + boundary + "\r\n")
	out.Write(inner.Bytes())
	out.WriteString("\r\n--" + boundary + "\r\n")
	out.WriteString("Content-Type: application/pkcs7-signature; name=\"smime.p7s\"\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: attachment; filename=\"smime.p7s\"\r\n\r\n")
	enc := base64.StdEncoding.EncodeToString(sig)
	for len(enc) > 76 {
		out.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	out.WriteString(enc + "\r\n--" + boundary + "--\r\n")
	return out.Bytes(), nil
}
