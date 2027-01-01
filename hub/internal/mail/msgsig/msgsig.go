// Package msgsig checks PGP (RFC 3156, inline clearsigned) and S/MIME
// (RFC 8551, detached and opaque) signatures of a raw message, and finds the
// OpenPGP public keys a message announces (Autocrypt header, attached
// application/pgp-keys parts), so later mail from that address verifies.
package msgsig

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
	pgperrors "github.com/ProtonMail/go-crypto/openpgp/errors"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/smallstep/pkcs7"
)

// Result is protocol MessageSignature.
type Result struct {
	Kind   string `json:"kind"`   // "pgp" | "smime"
	Status string `json:"status"` // "valid" | "invalid" | "untrusted" | "unknownKey"
	Signer string `json:"signer,omitempty"`
	Email  string `json:"email,omitempty"`
	KeyID  string `json:"keyId,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Statuses.
const (
	Valid      = "valid"
	Invalid    = "invalid"
	Untrusted  = "untrusted"
	UnknownKey = "unknownKey"
)

// Options are what a check needs besides the message.
type Options struct {
	// From is the address the message claims to come from.
	From string
	// Keys returns the OpenPGP public keys known to the user (nil: none).
	Keys func() openpgp.EntityList
	// Confirmed reports whether the key with this fingerprint is known to be the
	// sender's own (it came in a message whose sender was authenticated); nil:
	// every key of Keys is.
	Confirmed func(fingerprint string) bool
	// Roots are the trusted S/MIME roots; nil uses the built-in list of email
	// authorities, then the system's.
	Roots *x509.CertPool
	// Text is the message's decoded text body, for inline (clearsigned)
	// PGP when the message has no MIME signature.
	Text string
	// Now is the time of the check (zero: now).
	Now time.Time
}

func (o Options) now() time.Time {
	if o.Now.IsZero() {
		return time.Now()
	}
	return o.Now
}

// clockSkew is how far in the future a signature or key may have been made
// (the sender's clock runs ahead) and still count.
const clockSkew = time.Hour

// pgpConfig is the OpenPGP configuration of a check at opt's time.
func pgpConfig(opt Options) *packet.Config {
	now := opt.now()
	return &packet.Config{Time: func() time.Time { return now.Add(clockSkew) }}
}

// maxDepth bounds how deep a signed part is looked for (a list footer wraps
// the signed message in multipart/mixed).
const maxDepth = 3

// Verify checks the signature of raw. nil when the message is not signed.
func Verify(raw []byte, opt Options) (res *Result) {
	defer func() {
		if r := recover(); r != nil {
			res = &Result{Kind: "pgp", Status: Invalid, Detail: "the signature could not be read"}
		}
	}()
	root := parseEntity(raw)
	if r := findSigned(root, opt, 0); r != nil {
		return r
	}
	if strings.Contains(opt.Text, clearsignedStart) {
		return verifyClearsigned(root, opt)
	}
	return nil
}

const clearsignedStart = "-----BEGIN PGP SIGNED MESSAGE-----"

// partly is the result for a good signature that doesn't cover everything the
// reader shows: a list's footer, or somebody's own text beside a signed message
// of someone else's. It must not look like a signature of the whole.
func partly(r *Result) *Result {
	if r != nil && r.Status == Valid {
		r.Status, r.Detail = Untrusted, "only a part of this message is signed"
	}
	return r
}

func findSigned(e *entity, opt Options, depth int) *Result {
	switch e.mediaType {
	case "multipart/signed":
		ps := parts(e.body, e.params["boundary"])
		if len(ps) != 2 {
			return &Result{Kind: kindOf(e.params["protocol"]), Status: Invalid, Detail: "the signed message is malformed"}
		}
		sig := parseEntity(ps[1])
		// By the part's own type, not the protocol parameter: a reader would show
		// a text part, which the signature does not cover.
		switch sig.mediaType {
		case "application/pgp-signature":
			return verifyPGP(canonical(ps[0]), sig.decodedBody(), opt)
		case "application/pkcs7-signature", "application/x-pkcs7-signature":
			return verifySMIME(canonical(ps[0]), sig.decodedBody(), false, opt)
		}
		return &Result{Kind: kindOf(e.params["protocol"]), Status: Invalid, Detail: "the signed message is malformed"}
	case "application/pkcs7-mime", "application/x-pkcs7-mime":
		if t := strings.ToLower(e.params["smime-type"]); t == "signed-data" || t == "" && !strings.Contains(strings.ToLower(e.params["name"]), "enveloped") {
			return verifySMIME(nil, e.decodedBody(), true, opt)
		}
		return nil
	}
	if strings.HasPrefix(e.mediaType, "multipart/") && depth < maxDepth {
		for _, p := range parts(e.body, e.params["boundary"]) {
			if r := findSigned(parseEntity(p), opt, depth+1); r != nil {
				return partly(r)
			}
		}
	}
	return nil
}

func kindOf(protocol string) string {
	if strings.Contains(strings.ToLower(protocol), "pkcs7") {
		return "smime"
	}
	return "pgp"
}

// ── OpenPGP ──────────────────────────────────────────────────────────────────

func keyring(opt Options) openpgp.EntityList {
	if opt.Keys == nil {
		return nil
	}
	return opt.Keys()
}

func verifyPGP(signed, sigData []byte, opt Options) *Result {
	res := &Result{Kind: "pgp"}
	body := sigData
	if blk, err := armor.Decode(bytes.NewReader(sigData)); err == nil {
		if body, err = io.ReadAll(blk.Body); err != nil {
			return &Result{Kind: "pgp", Status: Invalid, Detail: "the signature is malformed"}
		}
	}
	res.KeyID = issuer(body)
	cfg := pgpConfig(opt)
	sig, signer, err := openpgp.VerifyDetachedSignature(keyring(opt), bytes.NewReader(signed), bytes.NewReader(body), cfg)
	return pgpResult(res, sig, signer, err, opt)
}

func verifyClearsigned(root *entity, opt Options) *Result {
	res := &Result{Kind: "pgp"}
	text := strings.TrimSpace(opt.Text)
	b, rest := clearsign.Decode([]byte(text))
	if b == nil {
		return &Result{Kind: "pgp", Status: Invalid, Detail: "the signed text is malformed"}
	}
	// The signature covers the text inside the block only: nothing around it, no
	// header line of the block, no HTML version beside it.
	whole := root.mediaType == "text/plain" && strings.HasPrefix(text, clearsignedStart) && len(bytes.TrimSpace(rest)) == 0
	for k := range b.Headers {
		whole = whole && k == "Hash"
	}
	sigBody, err := io.ReadAll(b.ArmoredSignature.Body)
	if err != nil {
		return &Result{Kind: "pgp", Status: Invalid, Detail: "the signature is malformed"}
	}
	res.KeyID = issuer(sigBody)
	cfg := pgpConfig(opt)
	sig, signer, err := openpgp.VerifyDetachedSignature(keyring(opt), bytes.NewReader(b.Bytes), bytes.NewReader(sigBody), cfg)
	r := pgpResult(res, sig, signer, err, opt)
	if !whole {
		r = partly(r)
	}
	return r
}

// issuer returns the fingerprint (or key id) a signature names.
func issuer(sigBody []byte) string {
	p, err := packet.Read(bytes.NewReader(sigBody))
	if err != nil {
		return ""
	}
	sig, ok := p.(*packet.Signature)
	if !ok {
		return ""
	}
	if len(sig.IssuerFingerprint) > 0 {
		return strings.ToUpper(hex.EncodeToString(sig.IssuerFingerprint))
	}
	if sig.IssuerKeyId != nil {
		return fmt.Sprintf("%016X", *sig.IssuerKeyId)
	}
	return ""
}

func pgpResult(res *Result, sig *packet.Signature, signer *openpgp.Entity, err error, opt Options) *Result {
	if signer != nil {
		res.KeyID = strings.ToUpper(hex.EncodeToString(signer.PrimaryKey.Fingerprint))
		res.Signer, res.Email = identity(signer, opt.From)
	}
	switch {
	case err == nil:
	case errors.Is(err, pgperrors.ErrUnknownIssuer):
		res.Status = UnknownKey
		res.Detail = "no public key is known for this signature"
		return res
	case errors.Is(err, pgperrors.ErrKeyExpired):
		res.Status, res.Detail = Untrusted, "the signing key has expired"
		return res
	case errors.Is(err, pgperrors.ErrSignatureExpired):
		res.Status, res.Detail = Untrusted, "the signature has expired"
		return res
	case errors.Is(err, pgperrors.ErrKeyRevoked):
		res.Status, res.Detail = Untrusted, "the signing key was revoked"
		return res
	default:
		res.Status = Invalid
		res.Detail = "the signature does not match the message: it was altered or the signature is broken"
		var se pgperrors.StructuralError
		if errors.As(err, &se) {
			res.Detail = "the signature is malformed"
		}
		return res
	}
	if sig == nil || signer == nil {
		res.Status, res.Detail = Invalid, "the signature could not be checked"
		return res
	}
	from := strings.ToLower(addrOnly(opt.From))
	if from != "" && !entityHasEmail(signer, from) {
		res.Status = Untrusted
		res.Detail = fmt.Sprintf("the key belongs to %s, the message is from %s", res.Email, from)
		return res
	}
	if opt.Confirmed != nil && !opt.Confirmed(res.KeyID) {
		// Anyone can make a key with this address in it and mail it.
		res.Status = Untrusted
		res.Detail = fmt.Sprintf("it is not confirmed that this key belongs to %s", res.Email)
		return res
	}
	res.Status = Valid
	return res
}

func identity(e *openpgp.Entity, prefer string) (signer, email string) {
	prefer = strings.ToLower(addrOnly(prefer))
	for _, id := range e.Identities {
		if id.UserId == nil {
			continue
		}
		if prefer != "" && strings.EqualFold(id.UserId.Email, prefer) {
			return id.Name, strings.ToLower(id.UserId.Email)
		}
	}
	if id := e.PrimaryIdentity(); id != nil && id.UserId != nil {
		return id.Name, strings.ToLower(id.UserId.Email)
	}
	for _, id := range e.Identities {
		if id.UserId != nil {
			return id.Name, strings.ToLower(id.UserId.Email)
		}
	}
	return "", ""
}

func entityHasEmail(e *openpgp.Entity, email string) bool {
	for _, id := range e.Identities {
		if id.UserId != nil && strings.EqualFold(id.UserId.Email, email) && id.Revoked(time.Now()) == false {
			return true
		}
	}
	return false
}

func addrOnly(s string) string {
	if a, err := mail.ParseAddress(s); err == nil {
		return a.Address
	}
	return strings.TrimSpace(s)
}

// ── S/MIME ───────────────────────────────────────────────────────────────────

func verifySMIME(signed, der []byte, opaque bool, opt Options) *Result {
	res := &Result{Kind: "smime"}
	p7, err := pkcs7.Parse(der)
	if err != nil {
		res.Status, res.Detail = Invalid, "the signature is malformed"
		return res
	}
	if !opaque {
		p7.Content = signed
	}
	// The certificate of the one who signed, never just one that came along:
	// anyone can enclose somebody else's public certificate.
	cert := p7.GetOnlySigner()
	if cert == nil {
		res.Status, res.Detail = Invalid, "the signature has no certificate"
		if len(p7.Signers) > 1 {
			res.Status, res.Detail = Untrusted, "the message has more than one signature"
		}
		return res
	}
	sum := sha256.Sum256(cert.Raw)
	res.KeyID = strings.ToUpper(hex.EncodeToString(sum[:]))
	res.Email = certEmail(cert, opt.From)
	res.Signer = cert.Subject.CommonName
	switch {
	case res.Signer == "":
		res.Signer = res.Email
	case res.Email != "":
		res.Signer += " <" + res.Email + ">"
	}
	if err := p7.Verify(); err != nil {
		var st *pkcs7.SigningTimeNotValidError
		if errors.As(err, &st) {
			res.Status = Untrusted
			res.Detail = fmt.Sprintf("signed on %s, outside the certificate's validity (%s to %s)",
				st.SigningTime.UTC().Format("2006-01-02"), st.NotBefore.UTC().Format("2006-01-02"), st.NotAfter.UTC().Format("2006-01-02"))
			return res
		}
		res.Status = Invalid
		res.Detail = "the signature does not match the message: it was altered or the signature is broken"
		return res
	}
	now := opt.now()
	if now.After(cert.NotAfter) {
		res.Status, res.Detail = Untrusted, "certificate expired "+cert.NotAfter.UTC().Format("2006-01-02")
		return res
	}
	if now.Before(cert.NotBefore) {
		res.Status, res.Detail = Untrusted, "certificate not valid before "+cert.NotBefore.UTC().Format("2006-01-02")
		return res
	}
	inter := x509.NewCertPool()
	for _, c := range p7.Certificates {
		inter.AddCert(c)
	}
	if err := verifyChain(cert, x509.VerifyOptions{Roots: opt.Roots, Intermediates: inter, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		res.Status = Untrusted
		res.Detail = "the certificate is not issued by a trusted authority"
		if bytes.Equal(cert.RawIssuer, cert.RawSubject) {
			res.Detail = "the certificate is self-signed"
		}
		return res
	}
	from := strings.ToLower(addrOnly(opt.From))
	if from != "" && !certHasEmail(cert, from) {
		res.Status = Untrusted
		if res.Email != "" {
			res.Detail = fmt.Sprintf("the certificate is for %s, the message is from %s", res.Email, from)
		} else {
			res.Detail = "the certificate names no email address"
		}
		return res
	}
	res.Status = Valid
	return res
}

func certEmails(c *x509.Certificate) []string {
	out := append([]string(nil), c.EmailAddresses...)
	for _, n := range c.Subject.Names {
		// emailAddress (1.2.840.113549.1.9.1) in the subject, older certificates.
		if n.Type.String() == "1.2.840.113549.1.9.1" {
			if s, ok := n.Value.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func certHasEmail(c *x509.Certificate, email string) bool {
	for _, e := range certEmails(c) {
		if strings.EqualFold(e, email) {
			return true
		}
	}
	return false
}

func certEmail(c *x509.Certificate, prefer string) string {
	es := certEmails(c)
	prefer = addrOnly(prefer)
	for _, e := range es {
		if strings.EqualFold(e, prefer) {
			return strings.ToLower(e)
		}
	}
	if len(es) > 0 {
		return strings.ToLower(es[0])
	}
	return ""
}

// ── learning keys ────────────────────────────────────────────────────────────

// Key is a public key a message announces for its sender.
type Key struct {
	Fingerprint string   // hex, upper case
	Emails      []string // the key's user ids' addresses, lower case
	Data        []byte   // the serialized public key (binary)
	Source      string   // "autocrypt" | "attachment"
}

// maxKeyBytes bounds a key taken from a message.
const maxKeyBytes = 256 << 10

// FindKeys returns the public keys raw announces for from: the Autocrypt
// header (whose addr must be from) and attached application/pgp-keys parts.
// Only keys with a user id for from are returned.
func FindKeys(raw []byte, from string) (keys []Key) {
	defer func() {
		if recover() != nil {
			keys = nil
		}
	}()
	from = strings.ToLower(addrOnly(from))
	if from == "" {
		return nil
	}
	root := parseEntity(raw)
	for _, h := range root.header.Values("Autocrypt") {
		attrs := autocryptAttrs(h)
		if !strings.EqualFold(attrs["addr"], from) || attrs["keydata"] == "" {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(attrs["keydata"]), ""))
		if err != nil || len(data) > maxKeyBytes {
			continue
		}
		keys = append(keys, keysFrom(data, from, "autocrypt")...)
	}
	var walk func(e *entity, depth int)
	walk = func(e *entity, depth int) {
		switch {
		case e.mediaType == "application/pgp-keys":
			if data := e.decodedBody(); len(data) <= maxKeyBytes {
				keys = append(keys, keysFrom(data, from, "attachment")...)
			}
		case strings.HasPrefix(e.mediaType, "multipart/") && depth < 4:
			for _, p := range parts(e.body, e.params["boundary"]) {
				walk(parseEntity(p), depth+1)
			}
		}
	}
	walk(root, 0)
	return keys
}

func autocryptAttrs(h string) map[string]string {
	out := map[string]string{}
	for _, kv := range strings.Split(h, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(kv), "=")
		if ok {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return out
}

func keysFrom(data []byte, from, source string) []Key {
	var list openpgp.EntityList
	var err error
	if bytes.Contains(data, []byte("-----BEGIN PGP")) {
		list, err = openpgp.ReadArmoredKeyRing(bytes.NewReader(data))
	} else {
		list, err = openpgp.ReadKeyRing(bytes.NewReader(data))
	}
	if err != nil {
		return nil
	}
	var out []Key
	for _, e := range list {
		if e.PrivateKey != nil || !entityHasEmail(e, from) {
			continue
		}
		var buf bytes.Buffer
		if err := e.Serialize(&buf); err != nil {
			continue
		}
		k := Key{Fingerprint: strings.ToUpper(hex.EncodeToString(e.PrimaryKey.Fingerprint)), Data: buf.Bytes(), Source: source}
		for _, id := range e.Identities {
			if id.UserId != nil && id.UserId.Email != "" {
				k.Emails = append(k.Emails, strings.ToLower(id.UserId.Email))
			}
		}
		out = append(out, k)
	}
	return out
}

// ReadKeys parses stored public keys (Key.Data) into a key ring.
func ReadKeys(data ...[]byte) openpgp.EntityList {
	var out openpgp.EntityList
	for _, d := range data {
		if l, err := openpgp.ReadKeyRing(bytes.NewReader(d)); err == nil {
			out = append(out, l...)
		}
	}
	return out
}
