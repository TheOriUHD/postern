package smimesign

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"os"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func indefinite(tag byte, parts ...[]byte) []byte {
	return append(append([]byte{tag, 0x80}, bytes.Join(parts, nil)...), 0, 0)
}

// pieces is an octet string cut up the way Bouncy Castle does.
func pieces(tag byte, b []byte) []byte {
	var out [][]byte
	for len(b) > 0 {
		n := min(1000, len(b))
		out, b = append(out, tlv(tagOctets, b[:n])), b[n:]
	}
	return indefinite(tag, out...)
}

// javaP12 is a certificate file laid out like the ones Actalis hands out.
func javaP12(t *testing.T, password string) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ana@example.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), EmailAddresses: []string{"ana@example.com"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageEmailProtection}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	plain, err := pkcs12.LegacyDES.Encode(key, cert, []*x509.Certificate{cert}, password)
	if err != nil {
		t.Fatal(err)
	}
	root, err := parseWholeBER(plain)
	if err != nil {
		t.Fatal(err)
	}
	content, _ := root.kids[1].kids[1].kids[0].octets()
	mac := root.kids[2]
	salt, iterations := mac.kids[1].val, 1
	if len(mac.kids) > 2 {
		iterations = int(new(big.Int).SetBytes(mac.kids[2].val).Int64())
	}
	sum := func(b []byte) []byte {
		h := hmac.New(sha1.New, pkcs12Key(sha1.New, bmpPassword(password), salt, iterations))
		h.Write(b)
		return h.Sum(nil)
	}
	// The library's own file proves the key derivation used here.
	if !bytes.Equal(sum(content), mac.kids[0].kids[1].val) {
		t.Fatal("checksum differs from the library's")
	}
	inner, err := parseWholeBER(content)
	if err != nil {
		t.Fatal(err)
	}
	var infos [][]byte
	for _, info := range inner.kids {
		oid, body := info.kids[0], info.kids[1].kids[0]
		if b, ok := body.octets(); ok {
			infos = append(infos, indefinite(tagSequence, oid.der(), indefinite(tagContext0Nested, pieces(tagOctetPieces, b))))
			continue
		}
		enc := body.kids[1]
		infos = append(infos, indefinite(tagSequence, oid.der(), indefinite(tagContext0Nested, indefinite(tagSequence, body.kids[0].der(),
			indefinite(tagSequence, enc.kids[0].der(), enc.kids[1].der(), pieces(tagContext0Nested, enc.kids[2].val))))))
	}
	content = indefinite(tagSequence, infos...)
	mac.kids[0].kids[1].val = sum(content)
	return indefinite(tagSequence, root.kids[0].der(),
		indefinite(tagSequence, root.kids[1].kids[0].der(), indefinite(tagContext0Nested, pieces(tagOctetPieces, content))), mac.der())
}

func TestLoadJavaFile(t *testing.T) {
	data := javaP12(t, "Pä55 word")
	if p := os.Getenv("SMIME_TEST_OUT"); p != "" {
		os.WriteFile(p, data, 0o600)
	}
	if _, _, _, err := pkcs12.DecodeChain(data, "Pä55 word"); err == nil {
		t.Fatal("the library reads it now: berToDER can go")
	}
	id, info, err := Load(data, "Pä55 word", time.Now())
	if err != nil || len(id.Key) == 0 || len(info.Emails) != 1 || info.Emails[0] != "ana@example.com" {
		t.Fatalf("%+v %v", info, err)
	}
	if _, _, err := Load(data, "nope", time.Now()); !errors.Is(err, ErrPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	// Pasted from a mail, with the line's end.
	if _, _, err := Load(data, " Pä55 word\n", time.Now()); err != nil {
		t.Fatalf("pasted password: %v", err)
	}
	for i := range data {
		if _, _, err := Load(data[:i], "nope", time.Now()); err == nil {
			t.Fatalf("cut at %d was accepted", i)
		}
	}
}

func FuzzParseBER(f *testing.F) {
	f.Add([]byte{0x30, 0x80, 0x24, 0x80, 4, 1, 9, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		if n, _, err := parseBER(b, 0); err == nil {
			n.der()
		}
		berToDER(b, "x")
	})
}
