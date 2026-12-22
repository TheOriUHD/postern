package compose

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/msgsig"
)

func testP12(t *testing.T, email string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Alice"}, EmailAddresses: []string{email},
		NotBefore: t0.Add(-time.Hour), NotAfter: t0.Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	out, err := pkcs12.Modern.Encode(key, cert, nil, "pw")
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(out)
}

// One upload, and everything from that address goes out signed until it is switched off.
func TestSMIMEUploadThenSignedSend(t *testing.T) {
	h := newHarness(t)
	stop := h.runScheduler()
	defer stop()

	if c := h.do(user1, "POST", "/api/v1/smime", map[string]any{"data": testP12(t, "alice@acme.test"), "password": "no"}, nil); c != 400 {
		t.Fatalf("wrong password: %d", c)
	}
	var added struct{ Certificate SMIMECertificate }
	if c := h.do(user1, "POST", "/api/v1/smime", map[string]any{"data": testP12(t, "alice@acme.test"), "password": "pw"}, &added); c != 200 {
		t.Fatalf("add: %d", c)
	}

	send := func(identity string, sign *bool) []byte {
		t.Helper()
		n := len(h.core.Adapter.Messages())
		d := h.createDraft(user1, mailapi.DraftInput{IdentityID: strp(identity), To: []mailapi.Address{{Email: "bo@example.com"}},
			Subject: "Hi", HTML: "<p>Hello</p>", AttachmentIDs: []string{}, Sign: sign})
		if c, _ := h.send(d.ID, map[string]any{"undoSeconds": 0}); c != 200 {
			t.Fatalf("send: %d", c)
		}
		waitFor(t, "send", func() bool { return len(h.core.Adapter.Messages()) == n+1 })
		return h.core.Adapter.Messages()[n].Raw
	}
	signed := func(raw []byte) bool {
		r := msgsig.Verify(raw, msgsig.Options{From: "alice@acme.test", Now: t0})
		if r != nil && r.Status != msgsig.Untrusted {
			t.Fatalf("bad signature: %+v", r)
		}
		return r != nil
	}
	off := false
	if !signed(send("idn_work", nil)) {
		t.Error("not signed by default")
	}
	if signed(send("idn_work", &off)) {
		t.Error("signed although switched off for the message")
	}
	if signed(send("idn_sales", nil)) {
		t.Error("another address was signed")
	}
	if c := h.do(user1, "PATCH", "/api/v1/smime/"+added.Certificate.ID, map[string]any{"signByDefault": false}, nil); c != 200 {
		t.Fatalf("patch: %d", c)
	}
	if signed(send("idn_work", nil)) {
		t.Error("signed although the default is off")
	}
	var list struct{ Certificates []SMIMECertificate }
	h.do(user2, "GET", "/api/v1/smime", nil, &list)
	if len(list.Certificates) != 0 {
		t.Error("another person sees the certificate")
	}
	// The browser never gets the key.
	if c := h.do(user1, "GET", "/api/v1/vault/smime", nil, nil); c != 403 {
		t.Errorf("vault from the web: %d", c)
	}
}
