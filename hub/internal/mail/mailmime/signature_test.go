package mailmime

import "testing"

// The detached signature is not a file; a file inside the signed part still is.
func TestSignatureIsNotAnAttachment(t *testing.T) {
	msg := func(inner, sigType string) []byte {
		return []byte("Subject: x\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=o\r\n\r\n--o\r\n" +
			"Content-Type: multipart/signed; protocol=\"" + sigType + "\"; boundary=s\r\n\r\n--s\r\n" + inner + "\r\n--s\r\n" +
			"Content-Type: " + sigType + "; name=smime.p7s\r\nContent-Disposition: attachment; filename=smime.p7s\r\n\r\nabc\r\n--s--\r\n--o--\r\n")
	}
	text := "Content-Type: text/plain\r\n\r\nHello"
	file := "Content-Type: multipart/mixed; boundary=m\r\n\r\n--m\r\n" + text + "\r\n--m\r\nContent-Type: application/pdf; name=a.pdf\r\n" +
		"Content-Disposition: attachment; filename=a.pdf\r\n\r\npdf\r\n--m--"
	for _, st := range []string{"application/pkcs7-signature", "application/x-pkcs7-signature", "application/pgp-signature"} {
		p, err := Parse(msg(text, st))
		if err != nil || !p.Signed || len(p.Attachments) != 0 || p.Text != "Hello" {
			t.Fatalf("%s: %v %+v", st, err, p)
		}
		p, err = Parse(msg(file, st))
		if err != nil || !p.Signed || len(p.Attachments) != 1 || p.Attachments[0].Filename != "a.pdf" {
			t.Fatalf("%s with a file: %v %+v", st, err, p)
		}
	}
	// Sent on its own (a signature for a download), it is a file.
	p, err := Parse([]byte("Subject: x\r\nContent-Type: multipart/mixed; boundary=m\r\n\r\n--m\r\n" + text +
		"\r\n--m\r\nContent-Type: application/pgp-signature; name=tool.asc\r\nContent-Disposition: attachment; filename=tool.asc\r\n\r\nabc\r\n--m--\r\n"))
	if err != nil || p.Signed || len(p.Attachments) != 1 {
		t.Fatalf("loose signature file: %v %+v", err, p)
	}
}
