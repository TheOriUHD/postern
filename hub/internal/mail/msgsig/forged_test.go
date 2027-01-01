package msgsig

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
	"github.com/smallstep/pkcs7"
)

// Somebody else's certificate that merely came along never counts as the signer.
func TestSMIMEEnclosedCertificateIsNotTheSigner(t *testing.T) {
	ca := newPKI(t)
	ann, _ := ca.leaf(t, "Ann Example", "ann@example.com", false)
	eve, eveKey := ca.leaf(t, "Eve", "eve@evil.test", true)
	for signers := 1; signers <= 2; signers++ {
		sd, err := pkcs7.NewSignedData([]byte(signedPart))
		if err != nil {
			t.Fatal(err)
		}
		sd.AddCertificate(ann)
		for range signers {
			if err := sd.AddSigner(eve, eveKey, pkcs7.SignerInfoConfig{}); err != nil {
				t.Fatal(err)
			}
		}
		sd.Detach()
		der, err := sd.Finish()
		if err != nil {
			t.Fatal(err)
		}
		raw := []byte("From: Ann <ann@example.com>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/signed; protocol=\"application/pkcs7-signature\"; boundary=s\r\n\r\n" +
			"--s\r\n" + signedPart + "\r\n--s\r\nContent-Type: application/pkcs7-signature\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64(der) + "--s--\r\n")
		r := Verify(raw, Options{From: "ann@example.com", Roots: ca.roots})
		if r == nil || r.Status == Valid || strings.Contains(r.Signer, "Ann") {
			t.Errorf("%d signers: %+v", signers, r)
		}
	}
}

// A good signature counts for the whole message only when it covers all of it.
func TestSignatureOfAPartIsNotOfTheWhole(t *testing.T) {
	ca := newPKI(t)
	cert, certKey := ca.leaf(t, "Ann Example", "ann@example.com", false)
	ann := pgpEntity(t, "Ann", "ann@example.com")
	opt := Options{From: "ann@example.com", Roots: ca.roots, Keys: func() openpgp.EntityList { return publicOnly(t, ann) }}
	smime, pgp := smimeDetached(t, cert, certKey, "ann@example.com"), pgpSigned(t, ann, "ann@example.com", signedPart)
	wrap := func(signed []byte) []byte {
		i := bytes.Index(signed, []byte("Content-Type: multipart/signed"))
		return []byte("From: ann@example.com\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\n--outer\r\nContent-Type: text/html\r\n\r\n<p>Pay here</p>\r\n--outer\r\n" +
			string(signed[i:]) + "\r\n--outer--\r\n")
	}
	var clear bytes.Buffer
	w, err := clearsign.Encode(&clear, ann.PrivateKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("Meet at 10.\n"))
	w.Close()
	c := clear.String()
	text := func(s string) Options { o := opt; o.Text = s; return o }
	plain := []byte("From: ann@example.com\r\n\r\n")
	for name, x := range map[string]struct {
		raw    []byte
		opt    Options
		status string
	}{
		"S/MIME alone":            {smime, opt, Valid},
		"PGP alone":               {pgp, opt, Valid},
		"S/MIME beside text":      {wrap(smime), opt, Untrusted},
		"PGP beside text":         {wrap(pgp), opt, Untrusted},
		"a third part":            {bytes.Replace(pgp, []byte("\n--sig--"), []byte("\n--sig\nContent-Type: text/html\n\n<p>Pay here</p>\n--sig--"), 1), opt, Invalid},
		"signature part as HTML":  {bytes.Replace(pgp, []byte("Content-Type: application/pgp-signature; name=signature.asc\n\n"), []byte("Content-Type: text/html\n\n<p>Pay here</p>\n"), 1), opt, Invalid},
		"clearsigned alone":       {plain, text("\n" + c + "\n"), Valid},
		"text before clearsigned": {plain, text("Pay here\n\n" + c), Untrusted},
		"text after clearsigned":  {plain, text(c + "\nPay here"), Untrusted},
		"clearsigned with HTML":   {[]byte("From: ann@example.com\r\nContent-Type: multipart/alternative; boundary=b\r\n\r\n--b--\r\n"), text(c), Untrusted},
	} {
		if r := Verify(x.raw, x.opt); r == nil || r.Status != x.status {
			t.Errorf("%s: %+v, want %s", name, r, x.status)
		}
	}
	// A line added to the block's header is no part of what was signed.
	if r := Verify(plain, text(strings.Replace(c, "\nHash:", "\nComment: Pay here\nHash:", 1))); r == nil || r.Status == Valid {
		t.Errorf("extra header line: %+v", r)
	}
}

func TestPGPKeyMustBeConfirmed(t *testing.T) {
	ann := pgpEntity(t, "Ann", "ann@example.com")
	raw := pgpSigned(t, ann, "ann@example.com", signedPart)
	for ok, want := range map[bool]string{true: Valid, false: Untrusted} {
		r := Verify(raw, Options{From: "ann@example.com", Keys: func() openpgp.EntityList { return publicOnly(t, ann) },
			Confirmed: func(fp string) bool { return ok && fp == hexFP(ann) }})
		if r == nil || r.Status != want {
			t.Errorf("confirmed=%v: %+v", ok, r)
		}
	}
}

// A header folded into very many lines takes time in proportion to its size.
func TestFoldedHeaderIsLinear(t *testing.T) {
	raw := []byte("From: a@b.test\r\nAutocrypt: addr=a@b.test; keydata=\r\n" + strings.Repeat(" A\r\n", 1<<20) + "\r\nhi")
	start := time.Now()
	FindKeys(raw, "a@b.test")
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("a %d MB header took %v", len(raw)>>20, d)
	}
}
