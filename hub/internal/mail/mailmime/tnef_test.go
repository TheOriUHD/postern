package mailmime

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/smallstep/pkcs7"

	"postern/hub/internal/mail/tnef"
)

func b64lines(b []byte) string {
	s := base64.StdEncoding.EncodeToString(b)
	var out strings.Builder
	for i := 0; i < len(s); i += 76 {
		out.WriteString(s[i:min(i+76, len(s))] + "\r\n")
	}
	return out.String()
}

func withWinmail(body string, dat []byte) []byte {
	return []byte("From: a@x.com\r\nSubject: Report\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n" + body +
		"--b\r\nContent-Type: application/ms-tnef; name=winmail.dat\r\nContent-Disposition: attachment; filename=winmail.dat\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + b64lines(dat) + "--b--\r\n")
}

func TestTNEFExpanded(t *testing.T) {
	dat := tnef.NewBuilder().
		File("REPORT~1.PDF", "Quarterly report.pdf", "application/pdf", []byte("%PDF-1.4 q")).
		File("DATA.CSV", "data.csv", "", []byte("a,b")).
		Bytes()
	raw := withWinmail("--b\r\nContent-Type: text/plain\r\n\r\nSee the files.\r\n", dat)
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Attachments) != 2 {
		t.Fatalf("attachments: %+v", p.Attachments)
	}
	if a := p.Attachments[0]; a.Filename != "Quarterly report.pdf" || a.ContentType != "application/pdf" || a.Size != 10 || a.Index < TNEFBase {
		t.Errorf("first: %+v", a)
	}
	if a := p.Attachments[1]; a.Filename != "data.csv" || !strings.HasPrefix(a.ContentType, "text/csv") {
		t.Errorf("second: %+v", a)
	}
	for i, want := range []string{"%PDF-1.4 q", "a,b"} {
		_, data, err := OpenPart(raw, p.Attachments[i].Index)
		if err != nil || string(data) != want {
			t.Errorf("open %d: %q %v", i, data, err)
		}
	}
	if p.Text != "See the files." {
		t.Errorf("text %q", p.Text)
	}
}

func TestTNEFHoldsTheBody(t *testing.T) {
	dat := tnef.NewBuilder().RTF(`{\rtf1\ansi\pard Only in RTF.\par}`).Bytes()
	p, err := Parse(withWinmail("", dat))
	if err != nil {
		t.Fatal(err)
	}
	if p.Text != "Only in RTF." || len(p.Attachments) != 0 {
		t.Errorf("text %q attachments %+v", p.Text, p.Attachments)
	}
	// Broken TNEF stays an attachment.
	p, _ = Parse(withWinmail("--b\r\nContent-Type: text/plain\r\n\r\nx\r\n", []byte("garbage")))
	if len(p.Attachments) != 1 || p.Attachments[0].Filename != "winmail.dat" {
		t.Errorf("broken: %+v", p.Attachments)
	}
}

func TestOpaqueSMIMEShowsItsContent(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Ann"}, EmailAddresses: []string{"a@x.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	cert, _ := x509.ParseCertificate(der)
	inner := "Content-Type: multipart/mixed; boundary=i\r\n\r\n--i\r\nContent-Type: text/plain\r\n\r\nSigned hello\r\n--i\r\n" +
		"Content-Type: application/pdf; name=a.pdf\r\nContent-Disposition: attachment; filename=a.pdf\r\n\r\n%PDF\r\n--i--\r\n"
	sd, _ := pkcs7.NewSignedData([]byte(inner))
	if err := sd.AddSigner(cert, key, pkcs7.SignerInfoConfig{}); err != nil {
		t.Fatal(err)
	}
	sig, _ := sd.Finish()
	raw := []byte("From: a@x.com\r\nMIME-Version: 1.0\r\nContent-Type: application/pkcs7-mime; smime-type=signed-data; name=smime.p7m\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + b64lines(sig))
	p, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Text != "Signed hello" || len(p.Attachments) != 1 || p.Attachments[0].Filename != "a.pdf" {
		t.Fatalf("text %q attachments %+v", p.Text, p.Attachments)
	}
	if _, data, err := OpenPart(raw, p.Attachments[0].Index); err != nil || string(data) != "%PDF" {
		t.Errorf("open: %q %v", data, err)
	}
}
